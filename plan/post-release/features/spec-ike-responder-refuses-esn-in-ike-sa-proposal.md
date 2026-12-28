# Spec: ike-responder-refuses-esn-in-ike-sa-proposal

<!-- DESIGN-TIME template: everything that must exist BEFORE code is written.
     The closure half (Implementation Summary, Audit, Goal Validation, Review
     Gate, Pre-Commit Verification, Mistake Log) lives in
     plan/templates/TEMPLATE-CLOSURE.md and is APPENDED by /ze-close at step 1.
     Do not copy it in advance: sections copied 300 lines ahead of their use
     reach closure untouched, the ones created when needed get filled. -->

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P3 |
| Subsystem | ipsec |
| Release reason | IPsec ships Experimental in the first release under the owner's scope rule, so this is post-release work. |
| Scope | protocol |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-28 |

<!-- Handoff: `verify` splits the work over two sessions -- the implementation session commits and stops at Status `verification`, a later session reviews that commit and closes, on Opus when the model is an Anthropic one. `-` closes in the same session. -->

<!-- Scope drives which optional blocks below apply. Say which one this is, so
     an absent section reads as "inapplicable" rather than "skipped".
     The file's DIRECTORY carries the release bucket: plan/immediate/ for a defect
     an operator meets, plan/pre-release/ for work the release cannot go out
     without, plan/ for everything else (plan/README.md). -->

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Disposition

| Item | Detail |
|------|--------|
| Date | 2026-12-27 |
| Checked at | 3b485fdeef (baseline `spec-ike-responder-refuses-esn-in-ike-sa-proposal.md` 2026-12-27) |
| Verdict | REWORK |
| Targets at HEAD | `internal/component/ike/engine/initiator.go` (`wireProposalsToIKE`, `appendIKECombinations`), `internal/component/ike/crypto/proposal.go` (`protocolTransformTypes`, `TransformTypeUnderstoodIKE`, `ikeProposalComplete`), `internal/component/ike/engine/responder.go` (`handleSAInitRequest`), and `internal/component/ike/engine/rekey.go` (`acceptIKERekeyOffer`) all exist and already enforce strict Transform Type 5 refusal for IKE proposals (`ErrTransformTypeNotUnderstood` wrapping `ErrNoProposalChosen`); unit tests cover `rfc7296_transformtype_test.go`, while `handleSAInitRequest` omits the refusal cause in its warning log and neither a `.ci` test nor a strongSwan interop scenario (`test/interop-ipsec/scenarios/`) exists yet |
| Solved check | Unit/proposal logic in `crypto` and `engine` is present, but (1) `handleSAInitRequest` drops the underlying `err` when logging `"ike: no acceptable proposal from initiator"`, (2) no end-to-end responder wire-exchange unit test proves `IKE_SA_INIT` + `IKE SA rekey` ESN refusal with Proposal 2 fallback, (3) no daemon `.ci` test or live `interop-ipsec` scenario against strongSwan `6.1.0` exists, and (4) `docs/architecture/ike/ipsec-7-ikev2-engine.md` / `ipsec-14-responder.md` / `rfc7296.md` omit this responder guarantee and scenario link |
| Ground shift | (1) Thomas's 2026-12-27 owner decision (`3b485fdeef`) settled the RFC interpretation: stay strict and refuse IKE_SA proposals carrying Transform Type 5 (ESN) per literal RFC 7296 Sections 3.3.2, 3.3.3, and 3.3.6, and prove it with a real peer interop scenario; (2) Primary-source verification of pinned `strongSwan 6.1.0` (`src/libstrongswan/crypto/proposal/proposal.c` `check_proposal` / `add_string_algo` and `src/libcharon/encoding/payloads/proposal_substructure.c` `set_from_proposal_v2` / `encode_transforms_v2`) confirms `swanctl.conf` `proposals = aes256gcm16-prfsha256-modp2048-esn` keeps `EXTENDED_SEQUENCE_NUMBERS` in `PROTO_IKE` and encodes Transform Type 5 on the wire without stripping it, so strongSwan acts directly as the real initiator without a crafted packet helper |
| Decisions check | Preserves `internal/component/ike` in-process-only engine contract (`docs/architecture/ike/ipsec-7-ikev2-engine.md`), `interop-ipsec` strongSwan 6.1.0 scoped-capability harness (`docs/architecture/testing/interop.md`), and RFC 7296 Sections 3.3.2/3.3.3/3.3.6 literal Transform Type table (`standards/rfc/short/rfc7296.md`) |

Reasoning: The strict refusal code is already implemented in `TransformTypeUnderstoodIKE`, `appendIKECombinations`, and `ikeProposalComplete`, and Thomas's 2026-12-27 ruling requires keeping strict refusal and proving it end-to-end with unit tests, a real-daemon `.ci` test (`test/ipsec/ike-proposal-esn-refused.ci`), and a live strongSwan 6.1.0 interop scenario under `test/interop-ipsec/scenarios/`. Adding responder refusal-reason logging, full end-to-end responder wire tests (`IKE_SA_INIT` and `CREATE_CHILD_SA` IKE rekey), the `.ci` test, the named strongSwan 6.1.0 `ike-proposal-esn-refused` scenario (with `ze-esn-only` negative refusal and `ze-esn-fallback` Proposal-2 recovery), and the documentation/RFC links completes the spec.

## Task

The IKEv2 responder refuses any IKE_SA proposal that carries an ESN transform
(Transform Type 5). When the initiator offers no other proposal, IKE_SA_INIT
fails with NO_PROPOSAL_CHOSEN and the tunnel never comes up, although the
encryption, PRF, integrity and D-H transforms on offer would have matched.

Found during an external defect-class review on 2026-10-03. Ze's behavior is CONFIRMED by reading the producer. The claim that
deployed initiators send Type 5 in an IKE_SA proposal is UNVERIFIED: no
implementation has been named and observed doing it.

The mechanism. `appendIKECombinations`, reached from `wireProposalsToIKE`
(`internal/component/ike/engine/initiator.go`), checks every transform against
`crypto.TransformTypeUnderstoodIKE`. That reads `protocolTransformTypes`
(`internal/component/ike/crypto/proposal.go`), whose IKE row holds ENCR, PRF,
INTEG and D-H only, so Type 5 sets `UnknownTransformType` on the proposal.
`ikeProposalComplete` then returns `ErrTransformTypeNotUnderstood`, which wraps
`ErrNoProposalChosen`. Other proposals in the same SA payload are still
considered.

What the RFC says. RFC 7296 Section 3.3.2, Transform Type table: "Extended
Sequence Numbers (ESN) 5       AH and ESP". Section 3.3.3: "A compliant
implementation MUST understand all mandatory and optional types for each
protocol it supports (though it need not accept proposals with unacceptable
suites)." with the IKE row reading "IKE         ENCR, PRF, INTEG*, D-H".
Section 3.3.6: "If the responder receives a proposal that contains a Transform
Type it does not understand, or a proposal that is missing a mandatory
Transform Type, it MUST consider this proposal unacceptable; however, other
proposals in the same SA payload are processed as usual." Ze's refusal is the
literal reading of 3.3.6: Type 5 is not a type IKE uses. Whether Type 5 is a
type Ze "does not understand" when Ze understands it for ESP is the
interpretation the owner has to settle.

Owner decision (2026-12-27): stay strict and refuse IKE_SA proposals carrying Transform Type 5 (ESN) per literal RFC 7296 Section 3.3.2/3.3.6, and add a test proving the refusal. Either way the behavior gets an interop scenario under
`test/interop-ipsec/scenarios/` with strongSwan as the initiator offering ESN in
its IKE proposal, asserting the chosen outcome. The design phase first confirms
strongSwan can be made to emit Type 5 in an IKE_SA proposal; if it cannot, the
scenario needs another peer or a crafted initiator, and that is named before the
spec leaves design.

The initiator side is CONFIRMED correct: `wireIKEOffer` builds ENCR, PRF, INTEG
(omitted for AEAD) and D-H transforms and never emits Type 5.

Overlap: closed `spec-ipsec-12-esn` (`docs/architecture/ike/ipsec-7-ikev2-engine.md`) covers ESN for ESP Child SAs
and requires IKE SA proposals to carry no ESN; it does not cover a responder
receiving one. Its old note saying `wireProposalsToIKE` "parses then discards ESN
for IKE" no longer matches the code, which refuses the proposal.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress.
     Capture what you learned as -> Decision: / -> Constraint: annotations, which
     survive compaction; track reading progress in the session state file. -->

### Architecture Docs
- [ ] `docs/architecture/ike/README.md` - IKE/IPsec architecture index and `ze_ike` compile gate boundary
  → Decision: Keep `crypto` and `engine` cleanly separated; proposal validation lives in `crypto` (`protocolTransformTypes`) and wire decoding/reply handling lives in `engine`.
  → Constraint: Do not introduce config or daemon coupling into `internal/component/ike/crypto`.
- [ ] `docs/architecture/ike/ipsec-6-ikev2-crypto.md` - proposal selection and `TransformTypeUnderstoodIKE` / `ikeProposalComplete` contract
  → Decision: `protocolTransformTypes` (`crypto/proposal.go`) is the single source of mandatory and optional transform types per protocol, returning `ErrTransformTypeNotUnderstood` wrapping `ErrNoProposalChosen` for types outside the protocol's row.
  → Constraint: Preserve `ErrTransformTypeNotUnderstood` and `protoIKE` = `{ENCR, PRF, INTEG, DH}` unchanged.
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - IKEv2 SA negotiation, ESN rules, and in-process-only engine ruling
  → Decision: Keep `ike` engine in-process-only; `wireIKEOffer` emits zero ESN transforms for IKE SAs (`RFC 7296 Sections 3.3.2, 3.3.3`).
  → Constraint: Document the responder's strict Type 5 refusal alongside initiator `wireIKEOffer` behavior.
- [ ] `docs/architecture/ike/ipsec-14-responder.md` - responder `handleSAInitRequest`, `acceptIKERekeyOffer`, and `NO_PROPOSAL_CHOSEN` guarantees
  → Decision: Responder rejects any proposal carrying a Transform Type foreign to its protocol while continuing to inspect later proposals in the same SA payload.
  → Constraint: Record both `IKE_SA_INIT` and IKE SA rekey refusal behavior for Transform Type 5 in IKE proposals and link the new tests.
- [ ] `docs/architecture/testing/interop.md` - strongSwan `6.1.0` interop lab design, directory naming, and vacuity rules
  → Decision: Name interop scenario directories without numbers (`test/interop-ipsec/scenarios/ike-proposal-esn-refused/`) and prove the checker fails on the pre-fix behavior or an accepted ESN offer.
  → Constraint: The verified strongSwan `6.1.0` `proposal.c` / `proposal_substructure.c` ESN-in-IKE encoding behavior is recorded in `docs/architecture/testing/interop.md` `## Facts`; confirm end-to-end execution live in `Rex Claude` Docker lab (`ike-proposal-esn-refused`).

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc7296.md` - RFC 7296 Section 3.3.2 (Transform Type 5 = AH & ESP only), Section 3.3.3 (`RFC7296-3.3.2-1` / `RFC7296-3.3.3-1` IKE valid types `{ENCR, PRF, INTEG*, D-H}`), Section 3.3.6 (`RFC7296-3.3.6-4` foreign transform type refusal with sibling proposal processing)
  → Constraint: Link unit, `.ci`, and interop evidence under `[RFC7296-3.3.2-1]` and `[RFC7296-3.3.6-4]` and add normative RFC comments above `handleSAInitRequest` refusal logging.

**Key insights:**
- `appendIKECombinations` (`internal/component/ike/engine/initiator.go`) and `ikeProposalComplete` (`internal/component/ike/crypto/proposal.go`) ALREADY refuse Transform Type 5 (ESN) inside any `ProtocolIKE` proposal (`ErrTransformTypeNotUnderstood` wrapping `ErrNoProposalChosen`), while passing over that proposal to consider subsequent clean proposals in the same SA payload.
- `handleSAInitRequest` (`internal/component/ike/engine/responder.go`) currently logs `log.Warn("ike: no acceptable proposal from initiator", "peer", sa.PeerName)` without logging `"error", err`, hiding why a peer's IKE proposal carrying Type 5 was rejected (`transform type this protocol does not use`) in daemon logs.
- Pinned `strongSwan 6.1.0` (`src/libstrongswan/crypto/proposal/proposal.c`: `check_proposal` does not strip `EXTENDED_SEQUENCE_NUMBERS` from `PROTO_IKE`; `src/libcharon/encoding/payloads/proposal_substructure.c`: `set_from_proposal_v2` calls `encode_transforms_v2(this, proposal, EXTENDED_SEQUENCE_NUMBERS)` unconditionally) encodes Type 5 onto the `IKE_SA_INIT` wire packet whenever `proposals = aes256gcm16-prfsha256-modp2048-esn` is configured in `swanctl.conf`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/ike/crypto/proposal.go` - `protocolTransformTypes[protoIKE]` lists `ENCR`, `PRF`, `INTEG`, `DH` only; `TransformTypeUnderstoodIKE` returns `false` for `TransformTypeESN` (`5`), and `ikeProposalComplete` returns `ErrTransformTypeNotUnderstood` (wrapping `ErrNoProposalChosen`) while letting `negotiateIKE` continue to the next proposal.
- [ ] `internal/component/ike/engine/initiator.go` - `wireProposalsToIKE` calls `appendIKECombinations`, which sets `base.UnknownTransformType = TransformTypeESN` when an IKE proposal contains Type 5 and emits one refusal entry for that proposal; subsequent proposals in `wireProps` still expand normally.
- [ ] `internal/component/ike/engine/responder.go` - `handleSAInitRequest` passes `wireProposalsToIKE(remoteSA.Proposals)` to `crypto.NegotiateIKE`; on error, logs `log.Warn("ike: no acceptable proposal from initiator", "peer", sa.PeerName)` (omitting `err`) and sends `wire.NotifyNoProposalChosen`, setting `sa.State = StateDead`.
- [ ] `internal/component/ike/engine/rekey.go` - `acceptIKERekeyOffer` filters `ProtocolIKE` proposals and calls `crypto.NegotiateIKE(wireProposalsToIKE(one), local)` per proposal, refusing Type 5 proposals while accepting later clean proposals in the payload.
- [ ] `internal/le/interoplab/ipsec/esn.go` & `checkers.go` - tests ESP (Child SA) ESN scenarios (`esn-extended-only-refused`, `esn-both-offered`, `esn-optional-*`, `esn-required-strongswan`) against strongSwan `6.1.0`; no scenario tests Transform Type 5 (ESN) inside an `IKE_SA_INIT` IKE SA proposal.

**Behavior to preserve:**
- Strict refusal (`ErrTransformTypeNotUnderstood` / `NotifyNoProposalChosen`) of any `ProtocolIKE` proposal containing Transform Type 5 (`ESN = 0` or `ESN = 1`) while still evaluating later proposals in the same SA payload (`TestTftUnknownTransformTypeMakesProposalUnacceptable`).
- Initiator `wireIKEOffer` emitting zero ESN transforms in IKE SA proposals and ESP Child SA ESN negotiation (`spec-ipsec-12-esn`).

**Behavior to change:**
- Log `"error", err` in `handleSAInitRequest` (`responder.go`) when `crypto.NegotiateIKE` refuses an initiator proposal so operator logs and interop assertions expose `ErrTransformTypeNotUnderstood` (`proposal carries a transform type this protocol does not use`), and document the RFC 7296 Section 3.3.2/3.3.3/3.3.6 obligation there.
- Add end-to-end wire responder unit tests (UDP `handleSAInitRequest` + `respondIKERekey`), real-daemon `.ci` test (`test/ipsec/ike-proposal-esn-refused.ci` with UDP relay fixture under `internal/test/fixture`), live strongSwan `6.1.0` interop scenario `ike-proposal-esn-refused`, and documentation/RFC links.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| RFC 7296 Section 3.3.3 transform table | `internal/component/ike/crypto/proposal.go` (`protocolTransformTypes`, `TransformTypeUnderstoodIKE`, `ikeProposalComplete`) | Rejects `TransformTypeESN` (`5`) in `protoIKE` with `ErrTransformTypeNotUnderstood` while accepting subsequent clean proposals | **does not apply (already enforces owner choice)**: core refusal mechanism stays unchanged and is exercised directly |
| Wire IKE SA proposal expander | `internal/component/ike/engine/initiator.go` (`wireProposalsToIKE`, `appendIKECombinations`) | Records foreign transform type in `base.UnknownTransformType` and expands later clean proposals | **does not apply (already conforms)**: reused as-is by responder `IKE_SA_INIT` and IKE rekey handlers |
| Responder `IKE_SA_INIT` & rekey handlers | `internal/component/ike/engine/responder.go` (`handleSAInitRequest`), `rekey.go` (`acceptIKERekeyOffer`) | Sends `NotifyNoProposalChosen` and logs warning without `err` on `handleSAInitRequest` rejection | **extends**: logs `"error", err` + RFC 7296 Sections 3.3.2/3.3.3/3.3.6 comment in `handleSAInitRequest` and adds end-to-end responder tests |
| Daemon IPsec tunnel relay fixture (`internal/test/fixture`) | `internal/test/fixture` (`Register`) & `test/ipsec/ike-auth-corrupt-response.ci` | Relays UDP IKE packets between two `ze` daemons in `.ci` tests with optional packet mutation and passthrough control | **extends**: adds `ipsec/ike-esn-offer` relay injecting Type 5 into `IKE_SA_INIT` Proposal 1 for `test/ipsec/ike-proposal-esn-refused.ci` |
| strongSwan `6.1.0` IPsec interop suite | `internal/le/interoplab/ipsec/` (`checkers.go`, `esn.go`), `test/interop-ipsec/scenarios/` | Discovers named scenario dirs under `test/interop-ipsec/scenarios/` and verifies real `charon` exchanges | **extends**: adds `ike-proposal-esn-refused` scenario and `checkIKEProposalESNRefused` checker + scripted unit tests |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/ike/engine` | "runs inside the daemon only, for now, and a process of its own" | agrees | Preserved intact: no separate process launcher or CLI handler change is added to `ike` |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/interoplab/ipsec` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | `ike-proposal-esn-refused` uses `interop-ipsec`'s scoped XFRM kernel capability checks cleanly without widening other suites |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/interoplab/ipsec` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Historical ExaBGP compat rule does not apply to IPsec strongSwan scenarios |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/interoplab/ipsec` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Historical ExaBGP helper rule does not apply to IPsec strongSwan scenarios |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/interoplab/ipsec` | "Publish development documentation" | agrees | No dev tooling or website publishing path changes |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/interoplab/ipsec` | "Use the feature catalogue" | agrees | Preserved intact |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/interoplab/ipsec` | "Validate rendered examples" | agrees | Preserved intact |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/interoplab/ipsec` | "For Codex CLI, use the in-process" | agrees | Preserved intact |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/interoplab/ipsec` | "are separate programs, and" | agrees | Uses existing `interop-ipsec` test runner directly |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/interoplab/ipsec` | "hands the building of an" | agrees | Uses existing Docker image build path directly |
| `docs/architecture/container/image-store.md` | Design decisions | `internal/test/fixture` | "warns when a container's writable layer or volume reaches 90%" | agrees | Container storage doctor rule does not apply to IKE test fixtures |
| `docs/architecture/container/image-store.md` | Design decisions | `internal/test/fixture` | "proposes a larger cap first, and" | agrees | Container storage fix ordering does not apply to IKE test fixtures |
| `docs/research/l2tpv2-ze-integration.md` | Design decisions | `internal/test/fixture` | "The rate of a subscriber has one setting for every backend." | agrees | L2TP rate config decision does not apply to IPsec fixtures |
| `docs/contributing/running-commands.md` | Design decisions | `internal/test/fixture` | "Every Go command le starts, a test run included, keeps its temp dirs" | agrees | Test fixtures use standard `le` test execution cleanly |
| `docs/contributing/running-commands.md` | Design decisions | `internal/test/fixture` | "The age floor below which the store trim and `./le scratch clean` never remove" | agrees | Preserved intact |
| `docs/contributing/running-commands.md` | Design decisions | `internal/test/fixture` | "The Go build cache budget (`ze.le.store.go-cache-budget`) is 40G by default" | agrees | Preserved intact |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | `internal/component/ike` | "[RFC7296-2.7-1] [MUST] The responder MUST accept a single proposal or reject them all and return an error. The error is given in a notification of type NO_PROPOSAL_CHOSEN. Each IPsec protocol proposal contains one or more transforms. Each transform contains a Transform Type. The accepted cryptographic suite MUST contain exactly one transform of each type included in the proposal. (§2.7)" | agrees | Responder sends `NOTIFY(NO_PROPOSAL_CHOSEN)` (`sendSAInitNotify`) when every offered IKE proposal carries ESN (Type 5) |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | `internal/component/ike` | "[RFC7296-3.3.2-1] [MUST] An SA payload proposing the establishment of an SA has the following mandatory and optional Transform Types. A compliant implementation MUST understand all mandatory and optional types for each protocol it supports (though it need not accept proposals with unacceptable suites). A proposal MAY omit the optional types if the only value for them it will accept is NONE. Protocol Mandatory Types Optional Types --------------------------------------------------- IKE ENCR, PRF, INTEG*, D-H (§3.3.3)" | agrees | Design relies on IKE's supported Transform Types being `{ENCR, PRF, INTEG*, D-H}` only (`protocolTransformTypes[protoIKE]`) |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | `internal/component/ike` | "[RFC7296-3.3.3-1] [MUST] A compliant implementation MUST understand all mandatory and optional types for each protocol it supports (§3.3.3)" | agrees | `TransformTypeUnderstoodIKE` accepts all mandatory/optional IKE types and rejects foreign Transform Type 5 (ESN) |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | `internal/component/ike` | "[RFC7296-3.3.6-4] [MUST] If the responder receives a proposal that contains a Transform Type it does not understand, or a proposal that is missing a mandatory Transform Type, it MUST consider this proposal unacceptable; however, other proposals in the same SA payload are processed as usual (§3.3.6)" | agrees | Design preserves and directly verifies literal RFC 7296 Section 3.3.2/3.3.3/3.3.6 refusal of Transform Type 5 in IKE proposals and acceptance of clean fallback proposals |
| `standards/rfc/full/rfc7296.txt` | 3.3.2 | RFC 7296 | "Extended Sequence Numbers (ESN) 5       AH and ESP" | agrees | Transform Type 5 (`ESN`) is assigned to AH and ESP only, not IKE; Ze therefore refuses IKE_SA proposals carrying Type 5 |
| `docs/architecture/testing/interop.md` | Facts | `strongSwan 6.1.0` | "strongSwan 6.1.0 parses hyphen-separated proposal strings into `PROTO_IKE` via `proposal_create_from_string` and `add_string_algo`; `check_proposal` removes only `KE_NONE` on `PROTO_IKE`, touches `EXTENDED_SEQUENCE_NUMBERS` only on `PROTO_AH` and `PROTO_ESP`, and `set_from_proposal_v2` calls `encode_transforms_v2` for `EXTENDED_SEQUENCE_NUMBERS` unconditionally, so an IKE `proposals` string ending in `-esn` encodes Transform Type 5 (`EXTENDED_SEQUENCE_NUMBERS`) onto `IKE_SA_INIT`." | agrees | `ike-proposal-esn-refused` uses `swanctl.conf` `proposals = ...-esn` against Ze directly without a crafted packet helper |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "we should use/store the hash of the yang" | agrees | Spec 2026-12-01 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A fresh download generates the built-in" | agrees | Spec 2026-12-01 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The interactive CLI and config editor fo" | agrees | Spec 2026-12-02 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The settings a client gives feature X (t" | agrees | Spec 2026-10-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "): Move them together with BGP BFD into" | agrees | Spec 2026-11-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "BFD client grammar across BGP, OSPFv2/OS" | agrees | Spec 2026-11-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A session editor (SSH, attached console)" | agrees | Spec 2026-12-08 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The adoption offer is by identity (accou" | agrees | Spec 2026-12-08 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Adopting requires the" | agrees | Spec 2026-12-08 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Only the sessions of the same user and t" | agrees | Spec 2026-12-08 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The config editor's session verbs are ve" | agrees | Spec 2026-12-09 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The allow and deny source lists of a ser" | agrees | Spec 2026-12-11 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "WireGuard, whose socket the kernel holds" | agrees | Spec 2026-12-11 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "policy { address-group <name> }" | agrees | Spec 2026-12-11 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Refuse the commit: a deny, drop or rejec" | agrees | Spec 2026-12-11 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | ", may stand alone in any address list an" | agrees | Spec 2026-12-11 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A deny, drop or reject rule whose own ad" | agrees | Spec 2026-12-11 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The row above that begins" | agrees | Spec 2026-12-11 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Every named definition a config referenc" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "An address group names each source of it" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A list may name a defined empty group al" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A nonempty group with no address of the" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The longest matching prefix wins across" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Equal-length matches on both service lis" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A management access change that would lo" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Protect the entire" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Investigate chained set lookups and XFRM" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "An address group has at most one members" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "accepts HTTP and HTTPS without a scheme" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Use the group-level" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | ". Refuse inversion on an empty placehold" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The 2026-12-12 row above is narrowed und" | agrees | Spec 2026-12-14 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "policy { address-pair-group <name> { pai" | agrees | Spec 2026-12-18 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "as a 6th mutually exclusive firewall-aug" | agrees | Spec 2026-12-18 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The two 2026-12-18 rows above are supers" | agrees | Spec 2026-12-20 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "When the same YANG structure or type is" | agrees | Spec 2026-12-21 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "for the fixed MSS in firewall and policy" | agrees | Spec 2026-12-21 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Every service that contacts a configured" | agrees | Spec 2026-12-22 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The source address of the row above is s" | agrees | Spec 2026-12-22 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Ze has no built-in server. It contacts n" | agrees | Spec 2026-12-22 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "An IPsec peer that Ze connects to follow" | agrees | Spec 2026-12-22 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Completion lists the well-known public D" | agrees | Spec 2026-12-22 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "On a service that binds its own listener" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "root protection row above stands with th" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The shared draft of the session editor k" | agrees | Spec 2026-12-27 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Pending changes carry no numbers: a chan" | agrees | Spec 2026-12-27 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "When Ze cannot tell what the operator me" | agrees | Spec 2026-12-27 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "An entry renamed, saved, and renamed aga" | agrees | Spec 2026-12-27 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "When you delete an entry in which a coll" | agrees | Spec 2026-12-27 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "clears a shared draft that Ze cannot rea" | agrees | Spec 2026-12-27 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "discard force <path>" | agrees | Spec 2026-12-27 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Resuming a session that clashes with the" | agrees | Spec 2026-12-27 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/process-protocol.md` | Design decisions | `spec subsystems` | "Every engine operation names the message" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/process-protocol.md` | Design decisions | `spec subsystems` | "Engine-to-plugin event delivery never dr" | agrees | Spec 2026-11-25 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/process-protocol.md` | Design decisions | `spec subsystems` | "At boot, a plugin that only an optional" | agrees | Spec 2026-11-28 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/process-protocol.md` | Design decisions | `spec subsystems` | "Narrow exception to the 2026-11-23 bus-f" | agrees | Spec 2026-12-06 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "A commit fails when it configures a feat" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "A configuration that holds such a mismat" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The VPP firewall verifier, not a YANG an" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Every data-plane selector names the plan" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "BGP egress next-hop rewriting belongs ex" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Egress export chains configure next-hop" | agrees | Spec 2026-12-04 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Within an export chain, explicit next-ho" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Explicit next-hop addresses in" | agrees | Spec 2026-12-04 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Auto-appended trailing" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Every automatic filter-chain member Ze i" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Ze always starts. The configuration of o" | agrees | Spec 2026-11-26 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The rule of 2026-11-23 above, that a con" | agrees | Spec 2026-11-26 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The two rows of 2026-11-26 above hold fo" | agrees | Spec 2026-11-29 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Each plugin registers its own implied en" | agrees | Spec 2026-11-30 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "When a plugin whose" | agrees | Spec 2026-11-30 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Keep existing plugin failure handling. T" | agrees | Spec 2026-12-14 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The reactor's subscriber of" | agrees | Spec 2026-11-30 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The two reactor commands that write to a" | agrees | Spec 2026-12-18 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "An incomplete BGP peer definition, an un" | agrees | Spec 2026-12-01 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "An accepted configuration commit retries" | agrees | Spec 2026-12-01 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "destination-address" | agrees | Spec 2026-12-04 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Table-0 MPLS ingress pushes flow through" | agrees | Spec 2026-11-28 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Ze provides the built-in" | agrees | Spec 2026-12-09 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "A BGP prefix-list entry may name an addr" | agrees | Spec 2026-12-11 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Ze accepts by default a second BGP sessi" | agrees | Spec 2026-12-22 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Ze never starts with a policy route (" | agrees | Spec 2026-12-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The two 2026-11-26 and 2026-11-29 rows a" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "By default a long-lived stale route is t" | agrees | Spec 2026-12-27 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `spec subsystems` | "Static policy groups hold values without" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `spec subsystems` | "All firewall tables referencing a dynami" | agrees | Spec 2026-12-13 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `spec subsystems` | "Refresh the shared expiry of a learned a" | agrees | Spec 2026-12-13 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `spec subsystems` | "The 2026-12-13 cross-table row above is" | agrees | Spec 2026-12-14 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `spec subsystems` | "group entries and remaining timeouts acr" | agrees | Spec 2026-12-14 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `spec subsystems` | "A RADIUS or TACACS+ server that stops an" | agrees | Spec 2026-12-22 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "modifies an existing config line (such a" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "Everything on the bus is a participant n" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "list written on a participant replaces t" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "list limits who may address a participan" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "A send and a receive allow-list of messa" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "What is written on the participant and w" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "The bus does not arbitrate between parti" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "One display shows every registered defau" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "Keep allowing plaintext gNMI on loopback" | agrees | Spec 2026-11-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "REST, gRPC and gNMI give no access to a" | agrees | Spec 2026-12-22 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "Route distribution that is not normal BG" | agrees | Spec 2026-12-04 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "An origin NLRI that carries an explicit" | agrees | Spec 2026-12-08 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "The dissemination role graph is compiled" | agrees | Spec 2026-12-08 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "An API config session (REST, gRPC, gNMI)" | agrees | Spec 2026-12-14 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Start interfaces first, then configured" | agrees | Spec 2026-12-13 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Start eligible routing protocols in asce" | agrees | Spec 2026-12-13 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Start configured SSH without waiting for" | agrees | Spec 2026-12-13 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Stagger eligible routing protocol starts" | agrees | Spec 2026-12-13 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "The three ordering decisions of 2026-12-" | agrees | Spec 2026-12-14 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Order BGP in the routing configuration a" | agrees | Spec 2026-12-14 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `spec subsystems` | "The RIB owes no order between different" | agrees | Spec 2026-12-04 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `spec subsystems` | "Record the exact count, latest reason an" | agrees | Spec 2026-12-01 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/resolve.md` | Design decisions | `spec subsystems` | "Ze itself never reads or uses" | agrees | Spec 2026-12-14 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/resolve.md` | Design decisions | `spec subsystems` | "Ze CLI commands obtain their DNS servers" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/resolve.md` | Design decisions | `spec subsystems` | "Local CLI DNS configuration lives in the" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "No default: refuse to start Looking Glas" | agrees | Spec 2026-11-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "Login form + session cookie (matching th" | agrees | Spec 2026-11-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "Gate the JSON API under the same per-use" | agrees | Spec 2026-11-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "Enforce each authenticated user's RBAC p" | agrees | Spec 2026-11-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "A browser that presents no credential to" | agrees | Spec 2026-11-30 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "The shared-secret authentication mode, a" | agrees | Spec 2026-11-30 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "The looking glass is a public service th" | agrees | Spec 2026-11-30 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/web-interface.md` | Design decisions | `spec subsystems` | "The RFC 8522 API follows the same rule a" | agrees | Spec 2026-11-30 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "The pipe wins: a command path names the" | agrees | Spec 2026-08-21 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A pipe operation works on the answer of the command before it. It may narrow that answer" | agrees | Spec 2026-11-30 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "When BGP graceful restart is enabled, re" | agrees | Spec 2026-12-01 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "output, a record holding scalar keys bes" | agrees | Spec 2026-12-06 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "limit family <afi/safi>" | agrees | Spec 2026-12-08 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Interface admin state (" | agrees | Spec 2026-12-06 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "The shell commands" | agrees | Spec 2026-12-08 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Each operational subject owns one rich," | agrees | Spec 2026-12-07 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "are standard pipe commands across subjec" | agrees | Spec 2026-12-07 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | ") fits the terminal horizontally. Ze use" | agrees | Spec 2026-12-07 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Identity-keyed maps no longer exist in" | agrees | Spec 2026-12-08 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "field names across all five" | agrees | Spec 2026-11-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Uniform route payload shape and pipe loo" | agrees | Spec 2026-12-17 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Every command that has" | agrees | Spec 2026-12-09 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "When the one word typed after a command" | agrees | Spec 2026-12-09 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A word left over after a command's decla" | agrees | Spec 2026-12-09 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Every command declares, for each of its" | agrees | Spec 2026-12-10 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "key has the BGP address family as its ty" | agrees | Spec 2026-12-10 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Before the first release Ze owes no back" | agrees | Spec 2026-12-13 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A command may not register a view (a pip" | agrees | Spec 2026-12-10 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A configured object whose name is the wo" | agrees | Spec 2026-12-11 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "The one word typed after" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "is pre-processing: it narrows the comman" | agrees | Spec 2026-12-12 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "The BGP peers are their own subject," | agrees | Spec 2026-12-14 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "answers the peer rows themselves, a list" | agrees | Spec 2026-12-14 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "answers the BGP summary as the summary c" | agrees | Spec 2026-12-14 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | ", the state cell of each peer of" | agrees | Spec 2026-12-14 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A transition row of" | agrees | Spec 2026-12-15 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Every operational JSON key and every dis" | agrees | Spec 2026-12-17 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | ", the default key is" | agrees | Spec 2026-12-19 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Thomas said (voice-transcribed) “we also" | agrees | Spec 2026-12-19 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "selects peers in remote AS 65001." | agrees | Spec 2026-12-19 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "selects a configured name only. A remote" | agrees | Spec 2026-12-19 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A named commit holds announcements throu" | agrees | Spec 2026-12-21 IKE/test work does not alter or conflict with this decision |
| `docs/features/interfaces.md` | Design decisions | `spec subsystems` | "claims every discovered device by defaul" | agrees | Spec 2026-11-22 IKE/test work does not alter or conflict with this decision |
| `docs/features/interfaces.md` | Design decisions | `spec subsystems` | "takes only an explicit answer:" | agrees | Spec 2026-11-22 IKE/test work does not alter or conflict with this decision |
| `docs/features/interfaces.md` | Design decisions | `spec subsystems` | "Interface admin state (" | agrees | Spec 2026-12-06 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `spec subsystems` | "A peer filtered by IRR does not start un" | agrees | Spec 2026-12-22 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `spec subsystems` | "Lists refresh at the configured interval" | agrees | Spec 2026-12-22 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `spec subsystems` | "The looking glass may serve plain HTTP," | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `spec subsystems` | "The web and looking glass use the shared" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `spec subsystems` | "A certificate that cannot be presented n" | agrees | Spec 2026-11-26 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `spec subsystems` | "mode the RFC 8522 API under" | agrees | Spec 2026-11-30 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/fleet-config.md` | Design decisions | `spec subsystems` | "A reload that changes the certificate a" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/fleet-config.md` | Design decisions | `spec subsystems` | "Thomas chose “Allow first provisioning a" | agrees | Spec 2026-11-25 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/fleet-alarms.md` | Design decisions | `spec subsystems` | "For a declared device that has never con" | agrees | Spec 2026-11-25 IKE/test work does not alter or conflict with this decision |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | `spec subsystems` | "A requirement the kernel or a library me" | agrees | Spec 2026-12-21 IKE/test work does not alter or conflict with this decision |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | `spec subsystems` | "A commit whose shipped Go code starts to" | agrees | Spec 2026-12-21 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | `spec subsystems` | "When Ze does not believe the host has en" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/address-group-owner.md` | Design decisions | `spec subsystems` | "firewall domain-group" | agrees | Spec 2026-12-11 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/address-group-owner.md` | Design decisions | `spec subsystems` | "Move the bounded change log for sourced" | agrees | Spec 2026-12-14 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | `spec subsystems` | "rule must declare an explicit dispositio" | agrees | Spec 2026-12-27 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `spec subsystems` | "With no daemon running, a command that p" | agrees | Spec 2026-12-01 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `spec subsystems` | "Every Ze routing plugin (" | agrees | Spec 2026-12-25 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `spec subsystems` | "answers a route refresh the way ExaBGP d" | agrees | Spec 2026-12-04 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `spec subsystems` | "Use the 5.0 format for API 4 neighbor in" | agrees | Spec 2026-12-03 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `spec subsystems` | "An ExaBGP script is an ordinary bus endp" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `spec subsystems` | "The routes of a migrated ExaBGP script s" | agrees | Spec 2026-12-05 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `spec subsystems` | "ExaBGP wrapper endpoints request" | agrees | Spec 2026-11-27 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `spec subsystems` | "Thomas said (voice-transcribed):" | agrees | Spec 2026-12-16 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/meta/role.md` | Design decisions | `spec subsystems` | "Follow the RFC, BIRD and FRR for a priva" | agrees | Spec 2026-12-07 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/storage-backends.md` | Design decisions | `spec subsystems` | "Configuration restore uses the active sa" | agrees | Spec 2026-12-01 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/storage-backends.md` | Design decisions | `spec subsystems` | "During a live configuration restore, sta" | agrees | Spec 2026-12-01 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/storage-backends.md` | Design decisions | `spec subsystems` | "Keep the BGP graceful-restart marker bes" | agrees | Spec 2026-12-01 IKE/test work does not alter or conflict with this decision |
| `docs/guide/graceful-restart.md` | Design decisions | `spec subsystems` | "Graceful Restart and Long-Lived Graceful" | agrees | Spec 2026-11-22 IKE/test work does not alter or conflict with this decision |
| `docs/guide/graceful-restart.md` | Design decisions | `spec subsystems` | "Preserve LLGR_STALE on every further adv" | agrees | Spec 2026-10-14 IKE/test work does not alter or conflict with this decision |
| `docs/guide/graceful-restart.md` | Design decisions | `spec subsystems` | "Toward an IBGP neighbour without LLGR wh" | agrees | Spec 2026-10-14 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/route-selection.md` | Design decisions | `spec subsystems` | "The BGP RIB resolves next hops against d" | agrees | Spec 2026-11-28 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `spec subsystems` | "Ze excludes BGP route-flap dampening (RF" | agrees | Spec 2026-12-02 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `spec subsystems` | "Interface and neighbor change re-adverti" | agrees | Spec 2026-11-22 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `spec subsystems` | "The unit of an interface or neighbor cha" | agrees | Spec 2026-11-30 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `spec subsystems` | "A peer's link scope is published by the" | agrees | Spec 2026-11-30 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `spec subsystems` | "A commit that removes an address BGP use" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `spec subsystems` | "The loss of its local address does not s" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/update-building.md` | Design decisions | `spec subsystems` | "Gate draft-simpson 0x0800 FlowSpec MP_RE" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/update-building.md` | Design decisions | `spec subsystems` | "A condition-flip rebuild of a direct row" | agrees | Spec 2026-11-30 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `spec subsystems` | "is a dependent gate of" | agrees | Spec 2026-12-19 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `spec subsystems` | "Every shipped optional feature is defaul" | agrees | Spec 2026-12-21 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "The short form at the edge of the tree i" | agrees | Spec 2026-12-04 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A list the printer groups into one multi" | agrees | Spec 2026-12-04 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A validation hint whose line is the line" | agrees | Spec 2026-12-05 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A deactivated list entry never shares it" | agrees | Spec 2026-12-05 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "refuses a config name the folder's store" | agrees | Spec 2026-12-08 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "of a BGP peer, a group and a dynamic gro" | agrees | Spec 2026-12-18 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A BGP configuration where the address of" | agrees | Spec 2026-12-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A duplicate watchdog route, or a watchdo" | agrees | Spec 2026-12-25 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "Whenever a setting has an environment va" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "Configuration settings remain in their o" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "The precedence order in the first 2026-1" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "An environment-only bootstrap variable (" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "Syslog accepts hostnames as well as addr" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "Logging configuration lives under" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "system { log { syslog { ... } } }" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/cli/command-completion.md` | Design decisions | `spec subsystems` | "key that declares a value check complete" | agrees | Spec 2026-12-10 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/system-update.md` | Design decisions | `spec subsystems` | "A Ze release is named YY.WW.DR: the two-" | agrees | Spec 2026-12-09 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/config/system-update.md` | Design decisions | `spec subsystems` | "R in YY.WW.DR is the build's number with" | agrees | Spec 2026-12-17 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `spec subsystems` | "D-1, a VPP API loss with the process ali" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `spec subsystems` | "When Ze adopts the VPP, retained owners" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `spec subsystems` | "Adoption happens only inside the single VPP loss timer: a reconnect" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `spec subsystems` | "D-1 (a VPP API loss with the process ali" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/architecture/appliance/self-update.md` | Design decisions | `spec subsystems` | "The automatic update is for Linux only." | agrees | Spec 2026-11-28 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "Ze refuses to run VPP unmanaged. When VP" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "One timer: the alive test and the loss d" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "As soon as a loss is declared, Ze makes" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "has exactly two forms. (1) Inside the si" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed interfaces down in Ze's model" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "systemd configuration: Ze cannot be sure" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "Two limits. The alive test and the loss" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "Form (1) adopts on the presence of data" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "A recovery deadline and a crash-loop lim" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "After a withdrawal Ze keeps retrying rec" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "The VPP loss itself triggers no withdraw" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported, never refused or killed" | agrees | Spec 2026-11-23 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "Ze's own VPP build is always installed with Ze: no installation of Ze is without it." | agrees | Spec 2026-11-28 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "Ze starts only its own VPP, the one inst" | agrees | Spec 2026-11-28 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "Every Ze patch is ported to VPP version" | agrees | Spec 2026-11-28 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "Every appliance image carries Ze's VPP," | agrees | Spec 2026-11-28 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "nFPM stays, the package follows Debian Policy" | agrees | Spec 2026-11-28 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "VPP is post-release. The first release s" | agrees | Spec 2026-11-28 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "Ze starts VPP only in a way that it cont" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "Who starts VPP and which VPP runs are tw" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "On a Linux server the" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "Without Ze's own VPP, Ze refuses to run" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "A DEB, an RPM and every other package ca" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "Ze does not work with a VPP that is not" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "The time between two tries to start VPP" | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `spec subsystems` | "After a withdrawal for repeated crashes," | agrees | Spec 2026-12-24 IKE/test work does not alter or conflict with this decision |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- UDP port 500 `IKE_SA_INIT` packet (or protected `CREATE_CHILD_SA` IKE rekey exchange) carrying `SAi1` with one or more `ProtocolIKE` proposals, where at least one proposal includes a `Transform{Type: TransformTypeESN (5), ID: 0|1}`.

### Transformation Path
1. Wire decode in `internal/component/ike/wire` parses every `Proposal` and `Transform` verbatim without dropping unknown transform types.
2. `wireProposalsToIKE` -> `appendIKECombinations` (`internal/component/ike/engine/initiator.go`) queries `crypto.TransformTypeUnderstoodIKE(5)` -> `false` (`protocolTransformTypes[protoIKE]` in `internal/component/ike/crypto/proposal.go`) and tags that proposal's `IKEProposal.UnknownTransformType = TransformTypeESN`, while still expanding any subsequent clean proposals.
3. `crypto.NegotiateIKE` -> `ikeProposalComplete` returns `crypto.ErrTransformTypeNotUnderstood` (wrapping `ErrNoProposalChosen`) if all proposals failed, or selects the first subsequent clean proposal if offered.
4. `handleSAInitRequest` (`internal/component/ike/engine/responder.go`) or `respondIKERekey` (`rekey.go`) either sends `NotifyNoProposalChosen`, logs `"error", err`, and transitions the `IKE_SA_INIT` SA to `StateDead`, or completes handshake establishment on the clean fallback proposal.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Peer UDP 500/4500 <-> `wire` <-> `ike/engine` | Raw IKEv2 datagram decoded via `wire.DecodeMessage`; response `NotifyNoProposalChosen` encoded via `wire.EncodeMessage` | Yes (Unit + `.ci` + StrongSwan Interop) |
| `ike/engine` <-> `ike/crypto` | `wireProposalsToIKE` / `NegotiateIKE` pass value slices cleanly across packages with no hidden global state | Yes (Unit) |

### Integration Points
- `internal/component/ike/engine/responder.go` (`handleSAInitRequest`) - logs `"error", err` when `NegotiateIKE` refuses an offer and transmits `NotifyNoProposalChosen`.
- `internal/test/fixture` (`Register`) - registers `ipsec/ike-esn-offer` UDP relay for `test/ipsec/ike-proposal-esn-refused.ci`.
- `internal/le/interoplab/ipsec/checkers.go` (`scenarioCheckers`) - registers `"ike-proposal-esn-refused": {run: checkIKEProposalESNRefused}`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Both `IKE_SA_INIT` (`handleSAInitRequest`) and IKE rekey (`acceptIKERekeyOffer`) route through `wireProposalsToIKE` -> `crypto.NegotiateIKE` -> `ikeProposalComplete` |
| No unintended coupling (components stay isolated) | Yes | `crypto` stays pure-Go protocol logic; `engine` handles logging/wire reply; `fixture` and `interoplab/ipsec` stay test-only |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `handleSAInitRequest` logging and reuses `scenarioCheckers`, `verifyTunnelTraffic`, and two-daemon `fixture.Register` pattern |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No extra packet copies added; existing slice slicing in `wireProposalsToIKE` preserved |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them (`ai/rules/plugins.md`) | Yes | Scenario directory auto-discovered by `interoplab.Discover` (`register_catalog.go`) matching `scenarioCheckers["ike-proposal-esn-refused"]`; `.ci` fixture registered via `fixture.Register` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name (`ai/rules/principles.md`) | Yes | Checked `TransformTypeUnderstoodIKE`, `scenarioCheckers`, and `protocolTransformTypes`: all keyed by protocol/transform/directory discovery |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `strongSwan 6.1.0` `swanctl`/`charon` runtime loads `proposals = ...-esn` on an IKE connection and transmits `Transform Type 5 (ESN)` in `IKE_SA_INIT` on the wire | Source-code mechanism verified and recorded in `docs/architecture/testing/interop.md` `## Facts` (`proposal_create_from_string`, `add_string_algo`, `check_proposal`, `proposal_substructure_create_from_proposal_v2`, `set_from_proposal_v2`, `encode_transforms_v2` in `strongSwan 6.1.0`) | `swanctl --load-all` runtime rejects `-esn` on an IKE connection despite `check_proposal` allowing it (falls back to crafted packet helper per Re-plan triggers) | Live `IPSEC_INTEROP_SCENARIO=ike-proposal-esn-refused ./le test integration interop-ipsec` on `Rex Claude` | verified at source; runtime unvalidated |
| A-2 | Logging `"error", err` in `handleSAInitRequest` surfaces `"proposal carries a transform type this protocol does not use"` in Ze's log stream without breaking existing `waitLog(..., "NO_PROPOSAL_CHOSEN")` assertions | Read `handleSAInitRequest` (`responder.go`) | Existing checker log matchers or unit tests fail | `TestResponderRefusesIKESAProposalWithESN`, `test/ipsec/ike-proposal-esn-refused.ci`, and `checkIKEProposalESNRefused` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Interop test could pass vacuously if strongSwan failed before dialing or sent a cipher mismatch instead of Transform Type 5 (ESN) | StrongSwan logs cipher/DH mismatch instead of sending `EXTENDED_SEQUENCE_NUMBERS` in IKE proposal | `checkIKEProposalESNRefused` asserts Ze's log specifically carries `ErrTransformTypeNotUnderstood.Error()` (`"proposal carries a transform type this protocol does not use"`), asserts strongSwan's `charon` log shows `ze-esn-only` configured with `EXT_SEQ_NUMBERS`, and runs `ze-esn-fallback` (Proposal 1 + clean Proposal 2) to `ESTABLISHED` + encrypted traffic as positive control |
| R-2 | strongSwan `ze-esn-only` retry backoff or `charon` log truncation under rapid terminate/initiate | Slow convergence on `ze-esn-fallback` | Keep `ze-esn-only` and `ze-esn-fallback` as separate `swanctl` connections triggered explicitly one after the other (`start_action = none`), with clean teardown between them |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Only responder proposal-refusal logging (`handleSAInitRequest`) and new unit/`.ci`/interop tests are touched; existing tunnel negotiation is unchanged (strict Type 5 refusal is already in `main`) |
| How is it reverted? | Single clean commit revert restores log line and removes the new scenario/tests |
| Who else touches this path? | `internal/component/ike` is self-contained and disjoint from all active VRF/BGP/FIB/firewall work |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Inbound UDP `IKE_SA_INIT` packet with `TransformTypeESN` (`5`) in IKE `Proposal` | → | `handleSAInitRequest` -> `wireProposalsToIKE` -> `appendIKECombinations` -> `crypto.NegotiateIKE` -> `ikeProposalComplete` -> `sendSAInitNotify(NotifyNoProposalChosen)` | `TestResponderRefusesIKESAProposalWithESN` |
| Inbound `CREATE_CHILD_SA` IKE rekey request with `TransformTypeESN` (`5`) | → | `respondIKERekey` -> `acceptIKERekeyOffer` -> `wireProposalsToIKE` -> `crypto.NegotiateIKE` | `TestResponderIKERekeyRefusesProposalWithESN` |
| Two real `ze` daemons negotiating via `ipsec/ike-esn-offer` relay injecting Type 5 | → | Real `ze` daemon `ike` responder (`handleSAInitRequest`) & `NO_PROPOSAL_CHOSEN` | `test/ipsec/ike-proposal-esn-refused.ci` |
| Live strongSwan `6.1.0` initiator dialing Ze responder (`ze-esn-only` + `ze-esn-fallback`) | → | Real Ze daemon `ike` responder + kernel logs + strongSwan `charon` | `ike-proposal-esn-refused` (`checkIKEProposalESNRefused`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Initiator sends `IKE_SA_INIT` whose only IKE SA proposal matches cipher/PRF/INTEG/DH but includes `Transform Type 5` (ESN ID `0` or `1`) | Ze responder refuses with `NOTIFY(NO_PROPOSAL_CHOSEN)`, logs `"proposal carries a transform type this protocol does not use"`, leaves 0 IKE SAs / 0 XFRM states, and transitions the responder SA to `StateDead` |
| AC-2 | Initiator sends `IKE_SA_INIT` with Proposal 1 containing `Transform Type 5` (`ESN`) and Proposal 2 omitting `Type 5` (clean cipher/PRF/INTEG/DH) | Ze responder skips Proposal 1 (`RFC 7296 Section 3.3.6`), selects Proposal 2, completes `IKE_SA_INIT` / `IKE_AUTH`, installs Child SAs, and forwards bidirectional encrypted ESP traffic |
| AC-3 | Peer sends `CREATE_CHILD_SA` IKE SA rekey carrying `Transform Type 5` in its sole IKE proposal (or Proposal 1 + clean Proposal 2) | Responder refuses sole ESN proposal (`NO_PROPOSAL_CHOSEN`) while preserving existing SA, and accepts Proposal 2 when a clean fallback follows |
| AC-4 | Live interop run against strongSwan `6.1.0` (`test/interop-ipsec/scenarios/ike-proposal-esn-refused/`) | `ze-esn-only` draws `NO_PROPOSAL_CHOSEN` from Ze (matching `ErrTransformTypeNotUnderstood` in Ze logs and `NO_PROPOSAL_CHOSEN` received in strongSwan), and `ze-esn-fallback` establishes and passes ping traffic |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Peer initiator offers ESN (`Type 5`) in its IKE_SA proposal against Ze responder | UDP 500 -> `wire.DecodeMessage` -> `handleSAInitRequest` -> `wireProposalsToIKE` -> `NegotiateIKE` -> `NotifyNoProposalChosen` + log reason | `TestResponderRefusesIKESAProposalWithESN`, `test/ipsec/ike-proposal-esn-refused.ci`, `ike-proposal-esn-refused` |
| 2 | Peer initiator offers Proposal 1 with ESN (`Type 5`) and Proposal 2 without ESN | `appendIKECombinations` tags Proposal 1 `UnknownTransformType = 5` and expands Proposal 2 -> `NegotiateIKE` chooses Proposal 2 -> tunnel establishes & passes ESP traffic | `TestResponderRefusesIKESAProposalWithESN` (`fallback` subtest), `ike-proposal-esn-refused` (`ze-esn-fallback`) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestResponderRefusesIKESAProposalWithESN` | `internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go` | UDP responder `handleSAInitRequest`: ESN ID `0` refused (`NO_PROPOSAL_CHOSEN` + `ErrTransformTypeNotUnderstood` log + `StateDead`), ESN ID `1` refused, clean control accepted, Proposal 1 ESN + Proposal 2 clean selects Proposal 2 (`RFC 7296 Sections 3.3.2, 3.3.3, 3.3.6`) | |
| `TestResponderIKERekeyRefusesProposalWithESN` | `internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go` | `acceptIKERekeyOffer`: sole IKE rekey proposal with Type 5 returns `ErrTransformTypeNotUnderstood`, and Proposal 1 Type 5 + Proposal 2 clean accepts Proposal 2 | |
| `TestIKEProposalESNRefusedRegisteredAndChecker` | `internal/le/interoplab/ipsec/ike_esn_refused_test.go` | `scenarioCheckers["ike-proposal-esn-refused"]` registered, accepts compliant positive+negative script, and fails if `ErrTransformTypeNotUnderstood` log is absent or SA establishes on `ze-esn-only` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N/A | Transform Type `5` is rejected categorically for `protoIKE` (no numeric boundary config added) | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ike-proposal-esn-refused` | `test/ipsec/ike-proposal-esn-refused.ci` | Two real `ze` daemons negotiate over UDP through `ipsec/ike-esn-offer` relay injecting Type 5 into `IKE_SA_INIT`: responder logs `transform type this protocol does not use` and refuses with `NO_PROPOSAL_CHOSEN`, while passthrough control establishes cleanly | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ike-proposal-esn-refused` | `test/interop-ipsec/scenarios/ike-proposal-esn-refused/` | strongSwan `6.1.0` | AC-1, AC-2, AC-4: `ze-esn-only` (`aes256gcm16-prfsha256-modp2048-esn`) is refused by Ze with `NO_PROPOSAL_CHOSEN` and `transform type this protocol does not use`, while `ze-esn-fallback` (ESN proposal + clean proposal) falls back to Proposal 2, installs SAs, and carries bidirectional traffic | |

## Subsystems changed

- `internal/component/ike/engine`: log `err` in `handleSAInitRequest` (`responder.go`) and add end-to-end responder wire & rekey unit tests (`rfc7296_ike_esn_refusal_test.go`)
- `internal/test/fixture`: add `ipsec/ike-esn-offer` UDP relay injecting Transform Type 5 into `IKE_SA_INIT` for `.ci` daemon proof
- `internal/le/interoplab/ipsec`: add `ike_esn_refused` checker + unit tests and register `ike-proposal-esn-refused` in `checkers.go`
- `test/ipsec`: add `ike-proposal-esn-refused.ci` (drafted -> 80x stressed -> promoted)
- `test/interop-ipsec`: add `scenarios/ike-proposal-esn-refused/` strongSwan `6.1.0` + Ze fixture configs

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Strict refusal already applies universally; no new config knob added per 2026-12-27 owner ruling |
| YANG validation constraints | N-A | No YANG leaves added or modified |
| YANG custom validators | N-A | No YANG leaves added or modified |
| CLI commands/flags | No | Uses existing `show vpn ipsec` and interop commands |
| CLI grammar (keyword before value) | N-A | No CLI command added or modified |
| Editor autocomplete | N-A | No YANG schema change |
| Functional test for new RPC/API | N-A | No RPC or config syntax added; daemon path proven via `.ci` + strongSwan interop |
| Pipe completeness | N-A | No operational command output added or modified |
| Env var registration | N-A | No environment leaf added or modified |
| Doctor check for runtime dependencies | No | No new runtime binary, socket, path, kernel option, or service added |
| Prometheus counters/metrics | No | Uses existing IKE logs and handshake state transitions |
| BGP family surface (new SAFI / capability / attribute) | N-A | IPsec/IKEv2 change, not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | No | Preserves existing strict refusal behavior per 2026-12-27 owner ruling |
| 2 | Config syntax changed? | No | IPsec config schema untouched |
| 3 | CLI command added/changed? | No | Operational IPsec CLI untouched |
| 4 | API/RPC added/changed? | No | No RPC changes |
| 5 | Plugin added/changed? | No | Existing `ike` plugin registration unchanged |
| 6 | Has a user guide page? | No | User guides do not claim ESN is accepted on IKE SAs |
| 7 | Wire format changed? | No | Existing strict RFC 7296 Section 3.3.6 refusal preserved |
| 8 | Plugin SDK/protocol changed? | No | No SDK/process protocol change |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc7296.md` (`RFC7296-3.3.2-1`, `RFC7296-3.3.6-4` test/interop links) |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` (new `strongSwan 6.1.0` ESN-in-IKE Fact row; no runner framework change) |
| 11 | Affects daemon comparison? | No | Not tracked per-transform in comparison docs |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-14-responder.md` and `docs/architecture/ike/ipsec-7-ikev2-engine.md` |
| 13 | Route metadata keys added/changed? | No | Non-routing change |
| 14 | Prometheus counters added/changed? | No | No metric change |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Only interop scenario checker and `.ci` fixture registered |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec design documents` & `./le spec citation anchors` point to `ipsec-7-ikev2-engine.md`, `ipsec-14-responder.md`, and `testing/interop.md` — all three updated cleanly |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No config syntax change |

### Public Pages (BLOCKING when an operator sees the change)

Operators see no change to commands, configuration, or protocol behavior (`TransformTypeUnderstoodIKE`, `appendIKECombinations`, and `ikeProposalComplete` already enforced literal RFC 7296 Section 3.3.6 Type 5 refusal; Thomas ruled keeping existing strict behavior and adding tests and error logging). Checked via `./le doc pages list spec ike-responder-refuses-esn-in-ike-sa-proposal` and `git grep -n -E "(ESN|Transform Type 5|NO_PROPOSAL_CHOSEN|ike-proposal-esn-refused|ike_esn_refused|ike-esn-offer)" docs/ website/ features/`:

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ikev2-engine.md`, `features/ipsec-interop-testing.md` (read; accurate as-is) | Existing strict Type 5 refusal unchanged; `docs/guide/ipsec.md` and `docs/architecture/testing/interop.md` remain accurate | N/A |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md`, `docs/functional-tests.md` (read; accurate as-is — `docs/guide/ipsec.md` already documents Transform Type 5 restricted to AH/ESP) | None | N/A |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/labs/ipsec-interop/index.html` (read; accurate as-is) | None | N/A |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: git grep -n -E "(ESN\|Transform Type 5\|NO_PROPOSAL_CHOSEN)" docs/comparison.md website/compare/` returned 0 hits | None | N/A |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `none: ./le doc pages list spec ike-responder-refuses-esn-in-ike-sa-proposal` reported `Wiki, the pages that follow one this change edited: 0` | None | wiki sync |

## Design presentation

### What changes

`handleSAInitRequest` (`internal/component/ike/engine/responder.go`) logs the underlying `err` from `crypto.NegotiateIKE` when refusing an incoming `IKE_SA_INIT` proposal set (exposing `"proposal carries a transform type this protocol does not use"` / `ErrTransformTypeNotUnderstood`), while preserving literal RFC 7296 Sections 3.3.2, 3.3.3, and 3.3.6 strict refusal of Transform Type 5 (ESN) in any IKE SA proposal and continuing to inspect subsequent clean proposals. Complete end-to-end proof lands across unit wire/rekey tests (`internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go`), a two-daemon `.ci` test (`test/ipsec/ike-proposal-esn-refused.ci` + `ipsec/ike-esn-offer` relay), and a real strongSwan `6.1.0` interop scenario (`test/interop-ipsec/scenarios/ike-proposal-esn-refused/`).

### Before and after

- **Before:** Strict refusal already executes in `TransformTypeUnderstoodIKE`, `appendIKECombinations`, and `ikeProposalComplete`, but `handleSAInitRequest` logs `"ike: no acceptable proposal from initiator"` without `err`, no responder wire test exercises `IKE_SA_INIT` + `IKE SA rekey` ESN refusal with fallback, no `.ci` test or strongSwan interop scenario covers Type 5 in `IKE_SA_INIT`, and `ipsec-7-ikev2-engine.md` / `ipsec-14-responder.md` / `rfc7296.md` omit the responder guarantee and scenario link.
- **After:** `handleSAInitRequest` logs `"error", err` with normative RFC 7296 comments, unit + `.ci` + live strongSwan `6.1.0` interop (`ze-esn-only` negative refusal + `ze-esn-fallback` Proposal-2 establishment) all prove strict refusal end-to-end, and the IKE docs/RFC checklist cite the tests and live scenario.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Strip or ignore Transform Type 5 (ESN) in `wireProposalsToIKE` instead of refusing the proposal | Rejected by owner ruling (2026-12-27, `3b485fdeef`): literal RFC 7296 Sections 3.3.2/3.3.3/3.3.6 treats Type 5 in IKE proposals as unacceptable |
| Build a custom Go packet injector instead of configuring strongSwan `6.1.0` (`swanctl.conf`) | Inspected `strongSwan 6.1.0` `proposal.c` & `proposal_substructure.c` and confirmed `proposals = aes256gcm16-prfsha256-modp2048-esn` sends Type 5 cleanly on the wire without stripping it |

### Documents departed from

none

### Choices for Thomas

none (Thomas already ruled strict refusal + strongSwan interop scenario on 2026-12-27 in `3b485fdeef`)

## Implementation Steps

1. **Phase: Wiring -- Logging & Unit Responder / Rekey Tests (MANDATORY FIRST)**
   - Tests: `TestResponderRefusesIKESAProposalWithESN`, `TestResponderIKERekeyRefusesProposalWithESN` (`internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go`). Write tests first and watch log-cause assertion fail against unmodified `responder.go` (TDD red).
   - Files: `internal/component/ike/engine/responder.go` (`handleSAInitRequest`: log `"error", err` + RFC 7296 Sections 3.3.2/3.3.3/3.3.6 comment).
   - Verify: `./le test unit pkg path ./internal/component/ike/engine/` and `./internal/component/ike/crypto/`.
2. **Phase: Daemon `.ci` Functional Test & Relay Fixture**
   - Tests: draft `test/draft/ike-proposal-esn-refused.ci` (`option=run-count=80` stress before promoting to `test/ipsec/ike-proposal-esn-refused.ci`).
   - Files: `internal/test/fixture` (`ipsec/ike-esn-offer`) and `test/ipsec/ike-proposal-esn-refused.ci`.
   - Verify: `./le test ipsec ike-proposal-esn-refused` passes cleanly.
3. **Phase: Interop Scenario, Checker & Scripted Tests**
   - Tests: `TestIKEProposalESNRefusedRegisteredAndChecker` (`internal/le/interoplab/ipsec/ike_esn_refused_test.go`) and scenario `ike-proposal-esn-refused` (`test/interop-ipsec/scenarios/ike-proposal-esn-refused/`).
   - Files: `internal/le/interoplab/ipsec/` (`checkers.go`, `ike_esn_refused.go`, `ike_esn_refused_test.go`) and `test/interop-ipsec/scenarios/ike-proposal-esn-refused/`.
   - Verify: `./le test unit pkg path ./internal/le/interoplab/ipsec/` on Mac, then `IPSEC_INTEROP_SCENARIO=ike-proposal-esn-refused ./le test integration interop-ipsec` on `Rex Claude` (per `ai/owner/machines.md`).
4. **Phase: Documentation & RFC Citation Updates**
   - Files: `docs/architecture/ike/ipsec-14-responder.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `docs/architecture/testing/interop.md`, `standards/rfc/short/rfc7296.md`.
   - Verify: `./le doc check` / scoped linter passes with zero stale anchors.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-4 proven across unit tests (`engine`), real-daemon `.ci` (`test/ipsec/ike-proposal-esn-refused.ci`), scripted interop tests (`interoplab/ipsec`), and live strongSwan `6.1.0` interop on `Rex Claude` |
| Correctness | Responder refuses `Type 5` (ESN `0` and `1`) in IKE proposals (`ErrTransformTypeNotUnderstood`) while still selecting a clean Proposal 2 |
| Vacuity & anti-cheat | Live interop confirms strongSwan configured/sent ESN in `ze-esn-only`, Ze logged `proposal carries a transform type this protocol does not use`, and `ze-esn-fallback` completes traffic; `.ci` test uses passthrough control; scripted test fails if acceptance occurs |
| Clean-room interop | `checkIKEProposalESNRefused` asserts wire/log outcomes against strongSwan `charon` per RFC 7296 without copying strongSwan internals |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `responder.go` refusal reason log + unit tests | `./le test unit pkg path ./internal/component/ike/engine/` |
| `ike-proposal-esn-refused.ci` + relay fixture | `./le test ipsec ike-proposal-esn-refused` (after 80x stress) |
| `ike-proposal-esn-refused` interop scenario + checker tests | `./le test unit pkg path ./internal/le/interoplab/ipsec/` |
| Live strongSwan `6.1.0` interop run on `Rex Claude` | `IPSEC_INTEROP_SCENARIO=ike-proposal-esn-refused ./le test integration interop-ipsec` |
| Doc & RFC summary updates | `./le lint`, `./le spec citation check` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail closed on foreign transform types | No IKE proposal carrying `Transform Type 5` can ever negotiate an IKE SA, even alongside valid `ENCR`/`PRF`/`INTEG`/`DH` or AEAD suites |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| `swanctl --load-all` rejects `esn` on `proposals` in live container | Call `enter_plan_mode` and switch scenario stimulus to crafted UDP `IKE_SA_INIT` packet injection from strongSwan container |
| 2 failed attempts at a step | Call `enter_plan_mode` with exact error output |

## Design Insights
- Inspected strongSwan `6.1.0` (`proposal.c`, `proposal_substructure.c`): unlike AEAD integrity trimming and `KE_NONE` removal, `check_proposal` never strips `EXTENDED_SEQUENCE_NUMBERS` from `PROTO_IKE` and `set_from_proposal_v2` encodes it onto the wire.

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Keep strict Transform Type 5 refusal for IKE SA proposals and log `"error", err` in `handleSAInitRequest` | Strip/ignore ESN in `wireProposalsToIKE` | Thomas ruled strict literal RFC 7296 Sections 3.3.2/3.3.3/3.3.6 refusal on 2026-12-27 (`3b485fdeef`); logging `err` exposes `ErrTransformTypeNotUnderstood` cleanly in diagnostics |
| Use strongSwan `6.1.0` (`proposals = aes256gcm16-prfsha256-modp2048-esn`) directly with two `swanctl` connections (`ze-esn-only`, `ze-esn-fallback`), plus a deterministic two-daemon `.ci` relay test | Rely on `.ci` alone without real peer, or interop alone without `.ci` | Exercises both a real peer IKEv2 stack (strongSwan) and a fast sandboxed Ze-daemon `.ci` regression test |

## Known Limitations
- Initiator already omits Transform Type 5 from all outbound IKE SA offers (`wireIKEOffer`), so strict refusal protects Ze's responder and IKE-rekey paths against misbehaving or non-standard initiators.

## RFC Documentation (Scope: protocol)
Add `// RFC 7296 Section 3.3.2, 3.3.3, 3.3.6: ...` normative comment in `internal/component/ike/engine/responder.go` (`handleSAInitRequest`) and link test + interop scenario under `RFC7296-3.3.2-1` and `RFC7296-3.3.6-4` in `standards/rfc/short/rfc7296.md`.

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
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test (N-A when Scope is tooling or docs, which delete that section)
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] `./le verify worktree` passes. It runs every stage against a COMMIT in a throwaway worktree, which is the pre-commit gate (`ai/rules/git-safety.md`). An in-place `./le verify current` is void the moment the tree moves under it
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
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- `internal/component/ike/engine/responder.go` (`handleSAInitRequest`): added `"error", err` to `log.Warn("ike: no acceptable proposal from initiator", ...)` and normative RFC 7296 Sections 3.3.2, 3.3.3, and 3.3.6 comment; preserved existing strict Type 5 refusal in `TransformTypeUnderstoodIKE`, `appendIKECombinations`, and `ikeProposalComplete`.
- `internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go`: added `TestResponderRefusesIKESAProposalWithESN` (UDP loopback `handleSAInitRequest` for ESN ID 0, ESN ID 1, clean control, and Proposal 1 ESN + Proposal 2 fallback) and `TestResponderIKERekeyRefusesProposalWithESN` (`acceptIKERekeyOffer` for ESN ID 0, ID 1, and Proposal 2 fallback) with split positive/negative `RFC7296-3.3.2-1` and `RFC7296-3.3.6-4` tags.
- `internal/test/fixture/register_ipsec_ike_esn_offer.go` (`init`) and `internal/test/fixture/tunnel_fixture_ipsec_ike_esn_offer.go` (`tunnelIPsecIKEESNOffer`): registered and implemented `ipsec/ike-esn-offer` UDP relay injecting Transform Type 5 (ESN ID 1) into `IKE_SA_INIT` Proposal 1 (with `passthrough` mode).
- `test/ipsec/ike-proposal-esn-refused.ci`: added real-daemon `.ci` test driving two `ze` daemons across `ipsec/ike-esn-offer` and asserting `NO_PROPOSAL_CHOSEN` plus `ErrTransformTypeNotUnderstood` log cause (promoted after 80x stress; citation repointed to bare spec stem + `docs/architecture/ike/ipsec-14-responder.md`).
- `internal/le/interoplab/ipsec/checkers.go` (`scenarioCheckers`), `ike_esn_refused.go` (`checkIKEProposalESNRefused`), `ike_esn_refused_test.go` (`TestIKEProposalESNRefusedChecker`), and `test/interop-ipsec/scenarios/ike-proposal-esn-refused/` (`swanctl.conf`, `ze.conf`): registered `ike-proposal-esn-refused`, implemented `checkIKEProposalESNRefused` + fail-closed `TestIKEProposalESNRefusedChecker`, and proved live against strongSwan `6.1.0` (`ze-esn-only` refused with `NO_PROPOSAL_CHOSEN` and Ze `ErrTransformTypeNotUnderstood`, `ze-esn-fallback` established Proposal 2 and passed bidirectional ESP traffic).

### Bugs Found/Fixed
- `handleSAInitRequest` (`internal/component/ike/engine/responder.go`) dropped `err` from its `log.Warn("ike: no acceptable proposal from initiator", ...)` call, hiding `ErrTransformTypeNotUnderstood`; fixed and verified by `TestResponderRefusesIKESAProposalWithESN`, `test/ipsec/ike-proposal-esn-refused.ci`, and `checkIKEProposalESNRefused`.
- `test/ipsec/ike-proposal-esn-refused.ci` cited `plan/post-release/features/spec-ike-responder-refuses-esn-in-ike-sa-proposal.md`, which Commit B deletes; repointed inline to `spec-ike-responder-refuses-esn-in-ike-sa-proposal (AC-1)` and `docs/architecture/ike/ipsec-14-responder.md`.

### Documentation Updates
- `docs/architecture/ike/ipsec-14-responder.md`: documented IKE SA Transform Type 5 refusal (`TransformTypeUnderstoodIKE`, `ikeProposalComplete`, `handleSAInitRequest`), `ike-proposal-esn-refused`, `test/ipsec/ike-proposal-esn-refused.ci`, and added `<!-- test: internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go -- TestResponderRefusesIKESAProposalWithESN, TestResponderIKERekeyRefusesProposalWithESN -->` and `<!-- source: internal/le/interoplab/ipsec/ike_esn_refused.go -- checkIKEProposalESNRefused -->`.
- `docs/architecture/ike/ipsec-7-ikev2-engine.md`: updated ESN bullet to record inbound `wireProposalsToIKE` / `appendIKECombinations` / `TransformTypeUnderstoodIKE` refusal of Transform Type 5 and fallback evaluation, and added `<!-- test: internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go -- TestResponderRefusesIKESAProposalWithESN, TestResponderIKERekeyRefusesProposalWithESN -->`.
- `docs/architecture/testing/interop.md`: added verified `strongSwan 6.1.0` `## Facts` row citing `proposal_create_from_string`, `add_string_algo`, `check_proposal`, `proposal_substructure_create_from_proposal_v2`, `set_from_proposal_v2`, `encode_transforms_v2`, and the live `Rex Claude` `21s PASS` run on `569d927926`.
- `standards/rfc/short/rfc7296.md`: documented Transform Type 5 refusal in IKE SA proposals under Proposal and Transform Negotiation (`Sections 3.3.2, 3.3.3, 3.3.6`).
- `./le doc check all`: ran and reported 0 issues in this spec's files (1 unrelated drift issue and 2 unrelated journal `CAPTURE UNRESOLVED` lines in sibling WIP). `./le doc check links`: 0 broken links in this spec's files (19 unrelated in sibling WIP).
- Public pages: all 15 pages from `./le doc pages list spec ike-responder-refuses-esn-in-ike-sa-proposal` checked; `docs/architecture/testing/interop.md` updated in `569d927926` + uncommitted `Status`; `docs/guide/ipsec.md`, `features/ikev2-engine.md`, `features/ipsec-interop-testing.md`, `docs/functional-tests.md`, and `website/labs/ipsec-interop/index.html` read and verified still accurate; 12 unrelated `policy-address-group` guides unaffected; `no-news` applies to Commit B (existing strict behavior preserved, no YANG/command change).
- Wiki pages left behind until the next wiki sync: none (`Wiki, the pages that follow one this change edited: 0`).

### Deviations from Plan
- `TestIKEProposalESNRefusedRegisteredAndChecker` in TDD Test Plan was implemented as `TestIKEProposalESNRefusedChecker` (`internal/le/interoplab/ipsec/ike_esn_refused_test.go`), covering both `scenarioCheckers["ike-proposal-esn-refused"]` registration and fail-closed checker cases.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Implementation session landed `569d927926` with new `// RFC requirement:` tags in `rfc7296_ike_esn_refusal_test.go` and edited `handleSAInitRequest` without running `./le rfc check` / `./le rfc record`, and `TestResponderIKERekeyRefusesProposalWithESN` tested helper `acceptIKERekeyOffer` instead of `respondIKERekey`/`handleOwnedInbound` | `ai/rules/rfc-compliance.md` requires fresh discrimination records for new RFC tags and modified producers; AC-3 / Wiring Test row 2 name `respondIKERekey` | Independent `/ze-review` & `/ze-review-spec` during `/ze-close` | Listed `./le rfc check` (+ `./le rfc record` as needed) and `TestResponderIKERekeyRefusesProposalWithESN` entry-point fix as owed work before `verdict CLEAN` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Keep strict Transform Type 5 (ESN) refusal in IKE_SA proposals per owner decision 2026-12-27 | Done | `internal/component/ike/crypto/proposal.go` (`TransformTypeUnderstoodIKE`), `internal/component/ike/engine/initiator.go` (`wireProposalsToIKE`), `internal/component/ike/engine/responder.go` (`handleSAInitRequest`) | Preserved and verified end-to-end |
| Log refusal cause in `handleSAInitRequest` | Done | `internal/component/ike/engine/responder.go` (`handleSAInitRequest`) | Logs `"error", err` with RFC 7296 Sections 3.3.2/3.3.3/3.3.6 comment |
| Confirm strongSwan `6.1.0` emits Type 5 in IKE_SA_INIT and run interop scenario | Done | `docs/architecture/testing/interop.md` (`Facts`), `test/interop-ipsec/scenarios/ike-proposal-esn-refused/`, `internal/le/interoplab/ipsec/ike_esn_refused.go` (`checkIKEProposalESNRefused`) | Confirmed live on `Rex Claude` (`21s PASS` on `569d927926`) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestResponderRefusesIKESAProposalWithESN` (`refused-esn-0`, `refused-esn-1`) and `test/ipsec/ike-proposal-esn-refused.ci` | Refuses with `NO_PROPOSAL_CHOSEN`, logs `ErrTransformTypeNotUnderstood`, transitions to `StateDead` |
| AC-2 | Done | `TestResponderRefusesIKESAProposalWithESN` (`fallback-to-proposal-2`) and `ike-proposal-esn-refused` (`ze-esn-fallback`) | Skips Proposal 1 ESN, selects Proposal 2, installs Child SAs, passes bidirectional ESP traffic |
| AC-3 | Done | `TestResponderIKERekeyRefusesProposalWithESN` (`internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go`, `handleOwnedInbound` -> `respondIKERekey` -> `acceptIKERekeyOffer`) | Drives `CREATE_CHILD_SA` rekey over loopback transport (`errLink(t)`): refuses `ESN=0` and `ESN=1` with `NO_PROPOSAL_CHOSEN`, logs `ErrTransformTypeNotUnderstood`, preserves `StateEstablished` and `pendingIKESwap == nil`; Proposal 2 fallback selects Proposal 2 with `spiB` |
| AC-4 | Done | `checkIKEProposalESNRefused` (`internal/le/interoplab/ipsec/ike_esn_refused.go`) live on `Rex Claude` | `ze-esn-only` refused with `NO_PROPOSAL_CHOSEN` + Ze log; `ze-esn-fallback` installed and passed ping |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestResponderRefusesIKESAProposalWithESN` | Done | `internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go` (`TestResponderRefusesIKESAProposalWithESN`) | Verified `RFC7296-3.3.2-1 negative` & `RFC7296-3.3.6-4 positive` mutant discrimination records |
| `TestResponderIKERekeyRefusesProposalWithESN` | Done | `internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go` (`TestResponderIKERekeyRefusesProposalWithESN`) | Drives `handleOwnedInbound` `CREATE_CHILD_SA` rekey over transport; `ErrTransformTypeNotUnderstood` warn-log verified (`ze-test-judge` approved in `tmp/commit-rfc-approved-eeaa127e.md`); both `RFC7296-3.3.6-4` mutant records verified |
| `TestIKEProposalESNRefusedRegisteredAndChecker` | Changed (renamed) | `internal/le/interoplab/ipsec/ike_esn_refused_test.go` (`TestIKEProposalESNRefusedChecker`) | Covers registration + 4 fail-closed subtests |
| `test/ipsec/ike-proposal-esn-refused.ci` | Done | `test/ipsec/ike-proposal-esn-refused.ci` | Stressed 80x, promoted; passthrough control verified separately |
| `ike-proposal-esn-refused` interop | Done | `test/interop-ipsec/scenarios/ike-proposal-esn-refused/` | Passed live against strongSwan `6.1.0` (`21s`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/ike/engine/responder.go` | Done | Landed in `569d927926` |
| `internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go` | Done | Landed in `569d927926` + Commit A `handleOwnedInbound` upgrade, log checks, `nestingReduce` fix, and split RFC tag lines |
| `internal/test/fixture/register_ipsec_ike_esn_offer.go`, `tunnel_fixture_ipsec_ike_esn_offer.go` | Done | Landed in `569d927926` |
| `test/ipsec/ike-proposal-esn-refused.ci` | Done | Landed in `569d927926` + Commit A inline citation repoint |
| `internal/le/interoplab/ipsec/checkers.go`, `ike_esn_refused.go`, `ike_esn_refused_test.go` | Done | Landed in `569d927926` |
| `test/interop-ipsec/scenarios/ike-proposal-esn-refused/{swanctl,ze}.conf` | Done | Landed in `569d927926` |
| `docs/architecture/ike/ipsec-14-responder.md`, `ipsec-7-ikev2-engine.md`, `docs/architecture/testing/interop.md`, `standards/rfc/short/rfc7296.md` | Done | Landed in `569d927926` + Commit A `interop.md` `Status` update |
| `standards/rfc/audit/rfc7296/RFC7296-3.3.2-1.json`, `standards/rfc/discrimination/rfc7296/{RFC7296-3.3.2-1,RFC7296-3.3.6-4}.json` | Done | Re-judged `RFC7296-3.3.2-1` (`enforced`), resealed, and recorded all 4 `route: mutant` discrimination proofs for `rfc7296_ike_esn_refusal_test.go` |

### Audit Summary
- **Total items:** 12 (3 task requirements, 4 ACs, 5 TDD tests)
- **Done:** 11 (+1 renamed test `TestIKEProposalESNRefusedChecker`)
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (test function renamed to `TestIKEProposalESNRefusedChecker`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Refuse any `IKE_SA` proposal carrying Transform Type 5 (ESN) with `NO_PROPOSAL_CHOSEN` and log cause | Unit + `.ci` functional + strongSwan interop | `TestResponderRefusesIKESAProposalWithESN` (`refused-esn-0`, `refused-esn-1`), `test/ipsec/ike-proposal-esn-refused.ci` (`2.1s 1/1 PASS`, 80x stress `0` failures), `ike-proposal-esn-refused` `ze-esn-only` on `Rex Claude` (`21s PASS`) |
| Evaluate subsequent clean proposals in the same SA payload (Proposal 2 fallback) | Unit + strongSwan interop | `TestResponderRefusesIKESAProposalWithESN` (`fallback-to-proposal-2`), `TestResponderIKERekeyRefusesProposalWithESN`, `ike-proposal-esn-refused` (`ze-esn-fallback` installed SAs + bidirectional ESP ping) |
| Confirm whether strongSwan `6.1.0` emits Type 5 in `IKE_SA_INIT` | Source inspection + live container interop | `docs/architecture/testing/interop.md` (`proposal.c`, `proposal_substructure.c`) + live `IPSEC_INTEROP_SCENARIO=ike-proposal-esn-refused ./le test integration interop-ipsec` (`21s PASS`) |

## Work Not Done

None. All planned work, verification, RFC discrimination/audit updates, and review fixes are complete for closure.

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/ike-responder-refuses-esn-in-ike-sa-proposal-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md` (Run 2 report: `tmp/session/2026-12-26-144025/review/spec-ike-responder-refuses-esn-in-ike-sa-proposal-run2.md`) |
| `./le spec review check` | Clean (verdict=clean, all 7 Commit A files covered) |
| Rounds | 2 |
| Reviewer lenses used | logic+wiring, security+edge-cases+allocations, style+RFC-compliance+design-docs+spec-completeness |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| `rfc-1` | BLOCKER | 4 new `// RFC requirement:` tag claims in `rfc7296_ike_esn_refusal_test.go` lack discrimination records under `standards/rfc/discrimination/rfc7296/`, and `569d927926` edited `responder.go` (`handleSAInitRequest`) referenced by `RFC7296-1.2-1.json`, `RFC7296-3.12-4.json`, `RFC7296-3.3.2-1.json`, `RFC7296-4-5.json` | `internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go`, `standards/rfc/discrimination/rfc7296/{RFC7296-3.3.2-1,RFC7296-3.3.6-4}.json`, `standards/rfc/audit/rfc7296/RFC7296-3.3.2-1.json` | Fixed: recorded 4 hand-written `mutant` discrimination proofs (`TransformTypeUnderstoodIKE`, `negotiateIKE` in `internal/component/ike/crypto/proposal.go`, and `acceptIKERekeyOffer` in `internal/component/ike/engine/rekey.go`), re-judged `RFC7296-3.3.2-1` (`enforced`) + resealed, verified 0 findings for `RFC7296-3.3.2-1`/`3.3.6-4` in `./le rfc check` |
| `spec-1` | ISSUE | `TestResponderIKERekeyRefusesProposalWithESN` calls helper `acceptIKERekeyOffer` directly instead of driving `respondIKERekey` / `handleOwnedInbound` (`Wiring Test` row 2, `AC-3`) to assert `NO_PROPOSAL_CHOSEN` and `StateEstablished` preservation | `internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go` (`TestResponderIKERekeyRefusesProposalWithESN`) | Fixed: upgraded to drive `link.ps.handleOwnedInbound` via `errLink(t)`, restored `ErrTransformTypeNotUnderstood` log checks, fixed `nestingReduce`, approved by independent `ze-test-judge` (`tmp/commit-rfc-approved-eeaa127e.md`), verified `./le test unit pkg path ./internal/component/ike/engine/ run ESN` (`2.687s PASS`) and `./le go lint run scope ./internal/component/ike/engine` (0 findings on changed file) |
| `doc-1` | ISSUE (fixed inline) | `test/ipsec/ike-proposal-esn-refused.ci` cited `plan/post-release/features/spec-ike-responder-refuses-esn-in-ike-sa-proposal.md`, which Commit B deletes | `test/ipsec/ike-proposal-esn-refused.ci` | Repointed inline to bare `spec-ike-responder-refuses-esn-in-ike-sa-proposal (AC-1)` and `docs/architecture/ike/ipsec-14-responder.md` |

### Run 2
- **Verdict:** CLEAN (0 BLOCKER, 0 ISSUE, 0 NOTE)
- **Prior findings verified independently:**
  - `doc-1` **RESOLVED:** `test/ipsec/ike-proposal-esn-refused.ci` cites bare `spec-ike-responder-refuses-esn-in-ike-sa-proposal (AC-1)` and `docs/architecture/ike/ipsec-14-responder.md`; zero remaining `plan/...` spec path citations across the repo outside the spec itself.
  - `spec-1` **RESOLVED:** `TestResponderIKERekeyRefusesProposalWithESN` drives `handleOwnedInbound` -> `handleCreateChildSAOwned` -> `respondIKERekey` -> `acceptIKERekeyOffer` over `errLink(t)`, asserting `NO_PROPOSAL_CHOSEN`, `StateEstablished`, `pendingIKESwap == nil`, `ErrTransformTypeNotUnderstood` warn logs for `ESN=0` and `ESN=1`, and `Proposal 2` fallback (`spiB`); `if !ok { continue }` avoids `nestingReduce`; approved in `tmp/commit-rfc-approved-eeaa127e.md`; `./le test weakened check base origin/main` clean.
  - `rfc-1` **RESOLVED:** `standards/rfc/audit/rfc7296/RFC7296-3.3.2-1.json` re-judged `enforced` and resealed (`8057d3405db4009b`, unit `6de7268de62c5b33`); all 4 `route: mutant` records in `RFC7296-3.3.2-1.json` and `RFC7296-3.3.6-4.json` directly falsify their `RFC requirement:` claims (`TransformTypeUnderstoodIKE` line 108, `negotiateIKE` line 470, `acceptIKERekeyOffer` line 1531).
- **Pre-checks:** `./le test weakened check base origin/main` clean; `./le go style check path internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go` OK; `./le spec design check` ready to present; `./le doc check links` 0 broken refs in spec files; `docs/architecture/testing/interop.md` preserves exact `Facts` wording while updating `Status`.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 7376 27 Dec 22:32 internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go` |
| `internal/le/interoplab/ipsec/ike_esn_refused.go` | Yes | `-rw-r--r--@ 1 thomas staff 3342 27 Dec 21:49 internal/le/interoplab/ipsec/ike_esn_refused.go` |
| `internal/le/interoplab/ipsec/ike_esn_refused_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 4315 27 Dec 21:49 internal/le/interoplab/ipsec/ike_esn_refused_test.go` |
| `internal/test/fixture/register_ipsec_ike_esn_offer.go`, `tunnel_fixture_ipsec_ike_esn_offer.go` | Yes | `ls -la` verified 279B and 7828B on disk (`27 Dec 21:38`, `27 Dec 22:14`) |
| `test/ipsec/ike-proposal-esn-refused.ci` | Yes | `-rw-r--r--@ 1 thomas staff 3829 27 Dec 21:40 test/ipsec/ike-proposal-esn-refused.ci` |
| `test/interop-ipsec/scenarios/ike-proposal-esn-refused/{swanctl,ze}.conf` | Yes | `ls -la` verified 1699B and 626B on disk (`27 Dec 21:48`) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Sole IKE ESN offer refused (`NO_PROPOSAL_CHOSEN`, `ErrTransformTypeNotUnderstood` log, `StateDead`) | `internal/component/ike/engine/responder.go` (`handleSAInitRequest` logs `"error", err`, calls `sendSAInitNotify` with `NotifyNoProposalChosen`, sets `sa.State = StateDead`); `TestResponderRefusesIKESAProposalWithESN` (`refused-esn-0`, `refused-esn-1`); `test/ipsec/ike-proposal-esn-refused.ci` (`2.1s PASS`) |
| AC-2 | Proposal 1 ESN + Proposal 2 clean establishes on Proposal 2 | `internal/component/ike/engine/initiator.go` (`wireProposalsToIKE`, `appendIKECombinations`); `TestResponderRefusesIKESAProposalWithESN` (`fallback-to-proposal-2`); `ike-proposal-esn-refused` `ze-esn-fallback` |
| AC-3 | `CREATE_CHILD_SA` IKE rekey refuses Type 5 and falls back to Proposal 2 | `internal/component/ike/engine/rekey.go` (`acceptIKERekeyOffer`, `respondIKERekey`) + `internal/component/ike/engine/inbound.go` (`handleOwnedInbound` -> `handleCreateChildSAOwned` -> `notifyForRefusal`); `TestResponderIKERekeyRefusesProposalWithESN` (`./le test unit pkg path ./internal/component/ike/engine/ run ESN` `22.7s / test 2.687s PASS`; both `RFC7296-3.3.6-4` mutant proofs PASS) |
| AC-4 | Live strongSwan `6.1.0` interop (`ze-esn-only` refused, `ze-esn-fallback` passes ESP traffic) | `IPSEC_INTEROP_SCENARIO=ike-proposal-esn-refused ./le test integration interop-ipsec` on `Rex Claude` (`21s PASS`), `TestIKEProposalESNRefusedChecker` (`8.4s PASS`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| UDP `IKE_SA_INIT` through `ipsec/ike-esn-offer` relay to real `ze` responder | `test/ipsec/ike-proposal-esn-refused.ci` | Yes (read `.ci` and `tunnel_fixture_ipsec_ike_esn_offer.go`: `Register("ipsec/ike-esn-offer", tunnelIPsecIKEESNOffer)`, asserts `RELAY-INJECTED`, `RELAY-REFUSED`, responder `ErrTransformTypeNotUnderstood` log, and initiator `NO_PROPOSAL_CHOSEN` with `SA established` rejected) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Verified at source (`proposal.c`, `proposal_substructure.c`) and proven live on `Rex Claude` (`IPSEC_INTEROP_SCENARIO=ike-proposal-esn-refused ./le test integration interop-ipsec` on `569d927926`: `ze-esn-only` emitted Type 5 and drew `NO_PROPOSAL_CHOSEN`, `ze-esn-fallback` established Proposal 2 and passed ping, `21s PASS`), recorded in `docs/architecture/testing/interop.md` (`Facts`) |
| A-2 | confirmed | `handleSAInitRequest` (`internal/component/ike/engine/responder.go`) logs `"error", err` surfacing `"NO_PROPOSAL_CHOSEN: proposal carries a transform type this protocol does not use"` in `TestResponderRefusesIKESAProposalWithESN`, `test/ipsec/ike-proposal-esn-refused.ci`, and `checkIKEProposalESNRefused` without breaking existing assertions |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/ike/ipsec-14-responder.md` | Verified `handleSAInitRequest` (`responder.go`), `TransformTypeUnderstoodIKE` (`proposal.go`), `ikeProposalComplete` (`proposal.go`), `checkIKEProposalESNRefused` (`ike_esn_refused.go`) | Yes |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Verified `wireProposalsToIKE` / `appendIKECombinations` (`initiator.go`) and `rfc7296_ike_esn_refusal_test.go` test anchor | Yes |
| `docs/architecture/testing/interop.md` | Verified `Fact` citation and `569d927926` `21s PASS` `Status` | Yes |
| `standards/rfc/short/rfc7296.md` | Verified Section 3.3.2/3.3.3/3.3.6 summary note matches `crypto/proposal.go` | Yes |
| `docs/guide/ipsec.md`, `features/ikev2-engine.md`, `features/ipsec-interop-testing.md`, `website/labs/ipsec-interop/index.html` | Read against diff: `docs/guide/ipsec.md` already states Type 5 restricted to AH/ESP; no user-facing config/command/behavior change | Yes |
