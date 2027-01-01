# RFC Implementation Guide for Ze

This guide provides a step-by-step checklist for implementing an RFC in Ze. Use it alongside `planning.md` to ensure complete implementations.

The implementation boundary is the owner's agreed capability scope. Completing
started code includes its callers, error paths and documentation; it does not
commission every absent feature in the RFC. Keep unimplemented requirements
visible as gaps and leave unstarted specs in the backlog. Source inspection,
executed tests and remaining verification must be reported separately.
See `ai/rules/rfc-compliance.md` and `docs/contributing/spec-workflow.md`.

## Overview

An RFC implementation typically touches these areas (not all apply to every RFC):

| Component | Package | When Needed |
|-----------|---------|-------------|
| Capability | `internal/core/bgp/capability/` | RFC introduces a capability |
| Attribute | `internal/core/bgp/attribute/` | RFC introduces path attributes |
| NLRI | `internal/core/bgp/nlri/` | RFC introduces new AFI/SAFI |
| Message | `internal/component/bgp/message/` | RFC modifies message format |
| FSM | `internal/component/bgp/fsm/` | RFC affects state machine |
| Config | `internal/component/config/` | RFC needs configuration |
| Plugin | `internal/component/plugin/` | RFC needs plugin commands |
| Context | `internal/core/bgp/context/` | RFC affects encoding context |

<!-- source: internal/core/bgp/capability/capability.go -- capability codes and parsing -->
<!-- source: internal/core/bgp/attribute/attribute.go -- attribute code constants -->
<!-- source: internal/core/bgp/context/context.go -- PackContext encoding rules -->

## Phase 0: Preparation

### 0.1 RFC Analysis

```
[ ] Download RFC: curl -o rfc/rfcNNNN.txt https://www.rfc-editor.org/rfc/rfcNNNN.txt
[ ] Create summary: standards/rfc/short/rfcNNNN.md (use /rfc-summarisation)
[ ] Identify RFC dependencies (other RFCs this one references)
[ ] Check dependency RFCs are implemented or summarized
[ ] Identify which components this RFC affects (table above)
```

### 0.2 Codebase Analysis

```
[ ] Search for existing partial implementation: grep -r "RFC NNNN" internal/
[ ] Check if related capabilities exist: internal/core/bgp/capability/
[ ] Check if related attributes exist: internal/core/bgp/attribute/
[ ] Check if related NLRI types exist: internal/core/bgp/nlri/
[ ] Read architecture docs for affected areas (see planning.md keyword table)
```

### 0.3 ExaBGP Migration Consideration

If this RFC adds features that ExaBGP users might rely on, check if migration support is needed:

| RFC Affects | Migration Impact | Action |
|-------------|------------------|--------|
| API commands/events | ExaBGP plugins expect different JSON format | Update `internal/exabgp/bridge/` |
| Config syntax | ExaBGP configs have different syntax | Update `internal/exabgp/migration/` |
| Capabilities | ExaBGP may configure differently | Check migration handles it |

```
[ ] Does ExaBGP support this RFC feature?
[ ] If yes: is config migration needed? (internal/exabgp/migration/)
[ ] If yes: is API bridge update needed? (internal/exabgp/bridge/)
```

See `ai/rules/go-standards.md` for architecture details.

### 0.4 Spec Creation

```
[ ] Create spec: plan/spec-rfcNNNN-<feature>.md
[ ] Fill Required Reading section with identified docs
[ ] git add the spec immediately
```

---

## Phase 1: Capability (if applicable)

**When:** RFC introduces a BGP capability (advertised in OPEN message)

### 1.1 Define Capability

```
[ ] Add capability code constant to internal/core/bgp/capability/capability.go
    - Code<Name> Code = NN  // RFC NNNN

[ ] Create capability struct in appropriate file (or new file)
    - encoding.go for wire-format affecting caps
    - session.go for session behavior caps
    - new file for complex capabilities

[ ] Implement Capability interface:
    - Code() Code
    - Len() int
    - WriteTo(buf []byte, off int) int
```

### 1.2 Wire Format

```
[ ] Document wire format with ASCII diagram in code comment
[ ] Implement constructor: New<Name>(...) *<Name>
[ ] Implement parser: parse<Name>(data []byte) (*<Name>, error)
[ ] Add case to parseCapability() switch in capability.go
[ ] Handle malformed data gracefully (return error, don't panic)
```

### 1.3 Negotiation

```
[ ] If cap affects encoding: add field to EncodingCaps (encoding.go)
[ ] If cap affects session: add field to SessionCaps (session.go)
[ ] Update Negotiate() to handle intersection logic
[ ] Update Negotiated accessors if needed
[ ] Document negotiation rules in code comments with RFC section refs
```

### 1.4 Tests

```
[ ] Unit test: WriteTo round-trips correctly
[ ] Unit test: Parse valid wire bytes
[ ] Unit test: Parse rejects malformed bytes
[ ] Unit test: Negotiation logic (both have, one has, neither has)
[ ] Boundary test: min/max values for any numeric fields
```

---

## Phase 2: Attribute (if applicable)

**When:** RFC introduces new BGP path attribute(s)

### 2.1 Define Attribute

```
[ ] Add attribute code constant to internal/core/bgp/attribute/attribute.go
    - Attr<Name> AttributeCode = NN  // RFC NNNN

[ ] Create attribute struct (new file if complex, or add to existing)

[ ] Implement Attribute interface:
    - Code() AttributeCode
    - Flags() AttributeFlags
    - Len() int
    - WriteTo(buf []byte, off int) int
    - WriteToWithContext(buf []byte, off int, ctx *PackContext) int (if context-dependent)
    - String() string
```

### 2.2 Wire Format

```
[ ] Document wire format with ASCII diagram
[ ] Implement constructor: New<Name>(...) *<Name>
[ ] Implement parser: Parse<Name>(data []byte) (*<Name>, error)
[ ] Handle optional/transitive flags per RFC
[ ] If context-dependent: implement WriteToWithContext()
```

### 2.3 Builder Integration

```
[ ] Add setter to Builder: Set<Name>(...) *Builder
[ ] Add parser support in builder_parse.go if text syntax needed
[ ] Document text syntax in builder_parse.go
```

### 2.4 Iterator Support

```
[ ] Ensure Iterator can return attribute via existing pattern
[ ] Add helper to extract typed attribute if frequently needed
```

### 2.5 Tests

```
[ ] Unit test: WriteTo produces correct wire bytes
[ ] Unit test: Parse valid wire bytes
[ ] Unit test: Parse rejects malformed bytes
[ ] Unit test: Flags are set correctly
[ ] Unit test: Builder integration
[ ] Boundary test: length limits, value ranges
```

---

## Phase 3: NLRI (if applicable)

**When:** RFC introduces new AFI/SAFI or NLRI encoding

### 3.1 Define Family

```
[ ] Add AFI constant if new: internal/core/bgp/nlri/constants.go
[ ] Add SAFI constant if new: internal/core/bgp/nlri/constants.go
[ ] Add Family constant: var <Name> = Family{AFI: ..., SAFI: ...}
[ ] Register in familyNames map for string parsing
```

### 3.2 Define NLRI Type

```
[ ] Create NLRI struct (new file for complex types)

[ ] Implement NLRI interface:
    - Family() Family
    - Bytes() []byte (payload only, no path ID; returned slice may be shared)
    - Len() int (payload length, no path ID)
    - PathID() uint32
    - WriteTo(buf []byte, off int) int (payload only, no path ID)
    - SupportsAddPath() bool
    - String() string

[ ] If ADD-PATH supported:
    - SupportsAddPath() returns true
    - Use WriteNLRI() helper for ADD-PATH aware encoding
```

### 3.3 Wire Format

```
[ ] Document wire format with ASCII diagram
[ ] Implement constructor(s) for creating NLRI
[ ] Implement parser for wire bytes
[ ] Handle variable-length fields correctly
[ ] Add UPDATE builder in internal/component/bgp/message/update_build_<type>.go if needed
```

### 3.4 Iterator Support

```
[ ] Add parsing support to NLRI iterator if needed
[ ] Ensure family-specific parsing in iterator works
```

### 3.5 Tests

```
[ ] Unit test: WriteTo produces correct wire bytes
[ ] Unit test: Parse valid wire bytes
[ ] Unit test: Round-trip (create -> write -> parse -> compare)
[ ] Unit test: ADD-PATH handling (with/without path ID)
[ ] Unit test: String() produces readable output
[ ] Boundary test: max prefix length, label values, etc.
```

---

## Phase 4: Message Changes (if applicable)

**When:** RFC modifies BGP message format or introduces new message type

### 4.1 New Message Type

```
[ ] Add message type constant to internal/component/bgp/message/message.go
[ ] Create message struct implementing Message interface:
    - Type() MessageType
    - Len(ctx *EncodingContext) int
    - WriteTo(buf []byte, off int, ctx *EncodingContext) int
[ ] Add case to message dispatcher in message.go
```

### 4.2 Message Modification

```
[ ] Update affected message struct
[ ] Update Len() calculation
[ ] Update WriteTo() implementation
[ ] Update parser if receiving this message
[ ] Document changes with RFC section references
```

### 4.3 Tests

```
[ ] Unit test: Message builds correctly
[ ] Unit test: Message parses correctly
[ ] Unit test: Round-trip encoding
[ ] Boundary test: max lengths, extended message handling
```

---

## Phase 5: FSM Changes (if applicable)

**When:** RFC affects BGP state machine behavior

### 5.1 State/Event Changes

```
[ ] Add new states if needed (rare)
[ ] Add new events if needed
[ ] Update state transition table
[ ] Document RFC section for each change
```

### 5.2 Timer Changes

```
[ ] Add new timers if needed
[ ] Update timer handling logic
[ ] Document timer semantics with RFC refs
```

### 5.3 Tests

```
[ ] Unit test: State transitions
[ ] Unit test: Timer behavior
[ ] Integration test if complex
```

---

## Phase 6: Configuration

**When:** RFC feature needs user configuration

### 6.1 Schema Definition

```
[ ] Add schema nodes to internal/component/config/schema.go
[ ] Define value types and constraints
[ ] Add validation rules
[ ] Document config syntax in schema comments
```

### 6.2 Parsing

```
[ ] Update parser if new syntax patterns needed
[ ] Add to appropriate config section (global, peer, family)
[ ] Handle defaults appropriately
```

### 6.3 Validation

```
[ ] Config rejects unknown keys (Ze rule)
[ ] Config validates value ranges
[ ] Config validates inter-field dependencies
```

### 6.4 Tests

```
[ ] Valid config test: test/parse/<feature>.ci (expect=exit:code=0)
[ ] Invalid config test: test/parse/<feature>-invalid.ci (expect=exit:code=1 + expect=stderr:contains=)
[ ] Test all validation rules trigger appropriately
```

---

## Phase 7: API Commands (if applicable)

**When:** RFC feature needs plugin control/visibility

### 7.1 Text Commands

```
[ ] Design command syntax (see docs/architecture/api/update-syntax.md)
[ ] Implement parser in appropriate location
[ ] Implement handler
[ ] Document syntax in architecture docs
```

### 7.2 Response Format

```
[ ] Define JSON response structure if applicable
[ ] Ensure consistency with existing response patterns
```

### 7.3 Tests

```
[ ] Functional test: test/plugin/<feature>/
[ ] Test valid command variations
[ ] Test error handling for invalid commands
```

---

## Phase 8: Engine Integration

**When:** RFC affects how router processes messages

### 8.1 Reactor Changes

```
[ ] Update message handling in reactor
[ ] Add new handlers if needed
[ ] Update routing logic if affected
```

### 8.2 Peer Changes

```
[ ] Update peer state management
[ ] Update capability negotiation handling
[ ] Update message sending logic
```

### 8.3 Tests

```
[ ] Integration tests with test peer
[ ] Functional tests for end-to-end behavior
```

---

## Phase 9: Functional Tests

**When:** Always (every RFC implementation needs functional tests)

**Purpose:** Verify the feature works as users expect, end-to-end. Unit tests verify internal correctness; functional tests verify user-facing behavior.

### 9.1 User Scenario Tests

Think from the user's perspective: "If I configure X and send command Y, what should happen?"

```
[ ] Identify user-facing scenarios this RFC enables
[ ] For each scenario, create a functional test that:
    -> Configures the feature as a user would
    -> Exercises the feature through normal usage (API commands, peer interaction)
    -> Verifies the observable outcome (wire bytes sent, events received, state changes)
```

**Example scenarios by RFC type:**

| RFC Type | User Scenario |
|----------|---------------|
| Capability | "When I enable X, peer receives capability in OPEN" |
| Attribute | "When I announce route with X, UPDATE contains correct attribute" |
| NLRI | "When I announce prefix in family X, wire encoding is correct" |
| FSM | "When peer does X, session transitions to correct state" |
| Error | "When I receive malformed X, session handles it correctly" |

### 9.2 Encoding Tests

```
[ ] Create test/encode/<feature>.conf (peer config with feature enabled)
[ ] Create test/encode/<feature>.ci (command/wire pairs)
[ ] Test happy path: feature used correctly produces correct wire bytes
[ ] Test variations: different parameter combinations
[ ] Test boundaries: min/max values that affect encoding
```

### 9.3 Plugin Tests

```
[ ] Create test/plugin/<feature>/ directory
[ ] Test plugin receives correct JSON events when feature is active
[ ] Test plugin commands produce correct behavior
[ ] Test error responses when plugin sends invalid commands
```

### 9.4 Config Tests

```
[ ] Create test/parse/<feature>.ci - valid configurations (expect=exit:code=0)
[ ] Create test/parse/<feature>-invalid.ci - invalid configs (expect=exit:code=1 + expect=stderr:contains=)
[ ] Test feature enables/disables correctly via config
[ ] Test config validation catches user mistakes
```

### 9.5 Integration Tests

```
[ ] Test end-to-end with ze-peer
[ ] Test capability negotiation (both peers support, one supports, neither supports)
[ ] Test message exchange in realistic scenarios
[ ] Test interop edge cases (if applicable)
```

### 9.6 Negative Tests

```
[ ] Test graceful handling of malformed input
[ ] Test behavior when feature is disabled but peer uses it
[ ] Test error messages are helpful to users
```

### 9.7 RFC Requirement Coverage Tags

Implementing a MUST is only half the job: the enforcing test must be **bound** to
the requirement, so the coverage gate can prove the link exists and catch a later
regression. When a test proves an RFC 2119 MUST-level obligation, tag it. In Go:

```go
// RFC requirement: RFC7606-7.1-1 positive -- ORIGIN length 2 is treated as withdraw
// RFC requirement: RFC7606-7.1-1 negative -- valid ORIGIN length 1 is accepted
```

`positive` is the case the clause describes, and `negative` is the case just
outside it, where the correct answer is the opposite one. This clause describes a
malformed ORIGIN, so refusing it is the positive case. Many older tags name the
valid input `positive` for such a clause. Swap the two words when you next change
such a test, with the test judge's approval and fresh records.

A `.ci` functional test uses a line-start `#` comment with the same fields (never
inside a `terminator=` block):

```
# RFC requirement: RFC7606-7.1-1 positive -- malformed ORIGIN withdraws the route
```

- **Allocate the id with `/ze-rfc <rfc>`.** Every Compliance Checklist line in
  `standards/rfc/short/rfcNNNN.md` gets a permanent `RFC<n>-<section>-<ordinal>` id, and that
  id is the contract the tag references. Never renumber or reuse one.
- **Provide BOTH polarities.** Every gated MUST needs a `positive` AND a `negative`
  test; a one-sided test passes on blanket accept or blanket reject. If a
  requirement is genuinely testable only one way, annotate its summary line
  `{single-polarity: positive|negative; why}` instead. `{gap: why; ref}` and
  `{not-applicable: why}` cover deliberate divergence and inapplicability,
  `{lower-layer: <layer>; <path>.go::<Symbol> ...}` covers a behavior a layer
  under Ze performs on state Ze installs, where Ze's own boundary carries no
  value to assert (a `positive` test of that layer proves it, and it needs no
  `negative`), and `{feature-declined: "<RFC sentence>"; <path>.go::<Symbol>
  ...}` covers an obligation conditional on a feature the RFC makes optional and
  Ze declined. `{rollup: <id or stem>, ...; why}` is for a row that asserts
  nothing of its own ("implement all of this document"). The gate derives its
  state from the rows it names, and refuses a target no enrolled summary holds.
  Each needs a reason (a bare annotation is rejected). The last three need the
  facts their gates check: the layer and the producer, the quoted sentence and
  the producer, or the target list
  (`docs/contributing/rfc-conformance-gates.md`).

  `{linux-limit: LL-<ID>; why no Ze code substitutes}` names a verified blocking
  kernel entry in the [Linux limitations register](https://github.com/ze-software/ze/blob/main/docs/architecture/linux-limitations.md).
  The obligation still binds and remains unmet; the annotation earns no proof
  credit. Its evidence must qualify under
  [the Linux-limit gate](https://github.com/ze-software/ze/blob/main/docs/contributing/rfc-conformance-gates.md#the-linux-limit-annotation),
  and each new or reworded instance owes the owner's attestation before push.
  <!-- source: internal/le/rfc/linux_limit.go -- linuxLimitEntryRefusal -->
  <!-- source: internal/le/commit/linux_limit.go -- linuxLimitTrailers -->

- **Demonstrate a `{gap}` rather than only describe it.** A test that asserts
  the correct behavior Ze does not have yet takes the word `gap` in the
  polarity's place, and runs its assertions inside `rfcgap.Demonstrate`
  (`internal/test/rfcgap`), which passes while they fail and fails the day they
  pass:

  ```go
  // RFC requirement: RFC7084-4.1-2 gap -- a packet for the subnet of a point-to-point link is not sent back onto that link.
  rfcgap.Demonstrate(t, "RFC7084-4.1-2", func(tb testing.TB) { /* assert against tb */ })
  ```

  The row keeps its `{gap}`. The tag must sit in the same Go function as the
  call, and the call names the id as a string literal. When the test fails
  because the behavior landed, remove `{gap}` from the row and retag the test
  `positive` or `negative`. The gate's three refusals are in
  `docs/contributing/rfc-conformance-gates.md`, "Demonstrated gaps".

  Worked example: `TestRFC7084PointToPointLinkReturnsNothing`
  (`internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go`). It
  sends packets from a point-to-point link to a router. Two of them run outside
  the body: the router must forward one, and must report the other as
  undeliverable. A broken test network therefore fails the test instead of
  reading as the gap standing. Only the assertions on the third packet, whose
  destination is in the subnet of the link it came from, run inside
  `Demonstrate`. While the kernel forwards that packet back, the test logs
  `gap RFC7084-4.1-2 stands: the packet for ... was forwarded back onto the point-to-point link`.
  When Ze refuses the packet as RFC 4443 Section 3.1 asks, the test fails with
  `gap RFC7084-4.1-2 closed: the behavior now conforms. Remove {gap} from standards/rfc/short/rfc7084.md ...`.
  <!-- source: internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go -- TestRFC7084PointToPointLinkReturnsNothing -->
  <!-- source: internal/test/rfcgap/rfcgap.go -- Demonstrate -->
- **Place the tag inline at the table case** when one function covers many
  requirements. One id per line, polarity mandatory. The tag is the only authored
  half of the binding, so it dies with the test.
- **A NEW tag owes a discrimination proof in the same change.** `./le rfc check`
  refuses a tagged unit the tip commit added against `HEAD^` and that carries no
  recorded break under which that unit itself goes red. Both sides are
  committed, so the violation reaches you at your own commit rather than every
  other session at theirs. Record one with
  `./le rfc record`; `./le rfc discriminate stem <stem>` proposes
  the candidates. The full contract is `standards/rfc/discrimination/README.md`.
- **The prose after the polarity is the CLAIM, and it is fingerprinted.** It is
  what the proof is a proof OF, so rewording it stales the record and owes a
  re-record. The claim runs to the end of the comment paragraph, so a sentence
  continued on the next comment line is part of it. Write what the test
  demonstrates and nothing wider: a claim that says more than the body checks is
  the defect the record exists to refuse.

#### What each carrier earns in the ledger

<!-- source: internal/le/rfc/carriers.go -- Carrier, suiteCarriers, carriersFor, CarrierFor, interopCarriers, interopTrees -->

Evidence has two axes: KIND (which layer the test exercises) and TIER (whether
anything executes it). Both are DERIVED from the carrier table rather than
declared by the test.

The scanner includes command tests under `cmd/`, including tests of daemon listeners.
<!-- source: internal/le/rfc/rfc.go -- testRoots -->

| Carrier | Kind | Executed by | Tier |
|---------|------|-------------|------|
| `*_test.go` outside `internal/le/` | `unit` | `./le test unit all` | `verify`, on every push |
| `test/<suite>/*.ci` from `suiteCarriers` | `functional` | `./le test functional gating` | `verify` for each suite in `functional.GatingNames()`. Other directories need a separately registered carrier; `test/draft/` is skipped entirely |
| `test/exabgp-compat/*.ci` | `functional` | `./le test functional exabgp` | `verify`, through the full verifier's separate ExaBGP stage |
| `test/editor/*.et` | `editor` | `./le test functional editor` | `verify`, on the same earned-per-suite basis |
| `internal/le/interoplab/bgp/*.go` | `interop` | `./le test integration interop` | `nightly` when a scheduled workflow names that runner, `unrun` otherwise |
| `internal/le/interoplab/ipsec/*.go` | `interop` | `./le test integration interop-ipsec` | same derivation |
| `internal/le/interoplab/l2tp/*.go` | `interop` | `./le test deployment docker-l2tp-ppp` | same derivation |
| `internal/le/interoplab/pppoe/*.go` | `interop` | `./le test deployment docker-pppoe-accel` | same derivation |

A scheduled workflow names a runner directly, or as the lab of a wrapper whose
action table declares a `le-words` keyword: `./le test qemu docker-lab lab
"test integration interop"` credits `test integration interop` as well as
`docker-lab` (`workflowNestedLe` in `internal/le/rfc/carriers.go`).

The four legacy trees under `test/interop*/` carry the same interop kinds through
`legacyInteropCarriers`, keyed on a `/check.py` suffix.

A unit test file's name follows its tags: a file whose tags cite one RFC is
named `rfcNNNN_<topic>_test.go`, and one named for an RFC tags it or says why not
("Test file names" in `docs/contributing/rfc-conformance-gates.md`).

A requirement whose only evidence is nightly-tier is marked `**nightly-only**` on
its ledger row and counted in its own rollup column. The rollup deliberately
never sums the two, because a nightly tier is not merge-gate proof.

- **Five native RFC actions clear different failures.**
  - `./le rfc check` gates coverage and validates the audit records.
  - `./le rfc update` renders one ledger per RFC and
    `ai/RFC-REQUIREMENTS.md`.
  - `./le rfc extraction create stem <stem>` writes an extraction skeleton. It
    reaches `standards/rfc/extraction/` only when every site and section already carries a
    disposition; otherwise it lands in this session's scratch and the command
    prints the `mv` that ends the walk.
  - `./le rfc extraction report` prints the sign-off counts.
  - `./le rfc reseal stem <stem>` re-stamps the audit verdicts of the named
    RFC after a mechanical edit, and no other RFC's.
  - `./le rfc audit-stamp stem <stem> from <path>` adds new audit verdicts from a
    pending file, computing their fingerprints. With `mode rejudge` it replaces
    recorded verdicts a judge re-made, in place, and accepts `upgrade_reason`.

  For an enrolled RFC the gate fails unless every MUST has its pair or a
  reasoned annotation. Writing a summary does not enrol an RFC.
  <!-- source: internal/le/rfc/actions.go -- Actions -->
- **Ask for Thomas's scope record before you write a new summary.** The summary of
  a numbered RFC that `standards/rfc/short/` does not hold yet needs his decision
  first, whether it enrolls the RFC or not. He takes it from his own terminal:

  ```
  ./le rfc scope stem rfc7600 profile <name or none> use "<what Ze's code does under the RFC>" words "<his decision>"
  ```

  The commit that adds the summary carries the record this writes,
  `standards/rfc/scope/<stem>.md`. `./le commit create` refuses the summary
  without it, and refuses a summary in another profile than the record names. An
  Internet-Draft and another publisher's contract need no record
  ([rfc-conformance-gates.md](https://github.com/ze-software/ze/blob/main/docs/contributing/rfc-conformance-gates.md), "The scope record").
  <!-- source: internal/le/rfc/scope_commit.go -- judgeSummaryScope -->
- **Declare enrolment in the summary, and the public row with it.** Both live in
  the `## Meta` table of `standards/rfc/short/<stem>.md`, and nowhere else.
  `standards/rfc/enrolled.txt`, `standards/rfc/not-enrolled.txt` and `docs/features/rfc-status.md` are
  generated from those tables by `./le rfc update`. A hand edit to one of the
  three is lost at the next run. Write `| Enrolment | <kind> |` beside
  `| Enrolment reason | <why> |`, kind one of `enrolled`, `non-normative`,
  `backlog`, `blocked`, `out-of-scope` or `source-restricted`. A summary that
  declares neither row does not parse, so the state that used to red the gate
  cannot be written now.

  Un-enrolment used to be the one state that carried no information. So "the RFC
  imposes nothing", "nobody extracted it" and "we do not even have the text" all
  looked identical.

  Only `non-normative` is a claim about conformance. Its reason must state a property
  of the DOCUMENT: its category, a missing RFC 2119 section, a keyword scan. It must
  never say the obligation does not apply to Ze. `source-restricted` is the permanent
  kind: the standard's own text cannot be redistributed, so no enrolment is ever
  reachable. Its reason names the publishing body or the license, and it excuses no
  public support claim, because being unable to bound a claim is a reason to stop
  making it. `out-of-scope` says the extraction is DONE and the owner declined the
  feature, so its reason carries the decision date and its row reads `Future` or
  `Unsupported`. `backlog` and `blocked` are debt, and the ledger renders them as
  debt.

  The public row is declared by `| Support | <aggregate> |`, where the aggregate
  is the name of a technology file under `standards/rfc/profiles/`; the row renders under
  that aggregate's heading, in RFC-number order. A summary with no public row
  writes `| Support | - |` and still names its aggregate in an
  `| Aggregate | <aggregate> |` row, so every summary belongs to one aggregate.
  A name with no file under `standards/rfc/profiles/` does not parse. The format of those
  files is in `rfc-conformance-gates.md`, "Profiles and aggregates".

  Every summary also declares its use cases in two mandatory rows, each `-` when
  empty: `| Use cases | route-server, looking-glass |` names the use-case
  profiles that require the RFC, counted in their figures, and
  `| Optional use cases | lns |` those that list it as optional, never counted.
  No profile file lists a member and no citation adds one, so a forgotten row
  is a parse error rather than an RFC quietly not owed. Within its aggregate a
  summary is required unless it writes `| Aggregate tier | optional |`, which
  counts it in the aggregate's optional figures only.

  A summary authors no support status: the public row's Proof, Evidence and
  Unmet cells are derived from the requirement rows and the verified records,
  and `ParseMeta` refuses a leftover `Support status`, `Support coverage` or
  `Support remaining` row by name. One related red remains: an unmet row
  (`{gap}`, `{partial}`, `{linux-limit}`) on an enrolled RFC whose summary
  declares no public row (`| Support | - |`), because the Unmet cell discloses
  it only on a row that exists.
  <!-- source: internal/le/rfc/meta.go -- ParseMeta, readEnrolment, readSupport -->
  <!-- source: internal/le/rfc/meta.go -- retiredSupportLabels -->
  <!-- source: internal/le/rfc/check_status.go -- checkSummaryDisposition, checkSourceRestricted, checkStatusAgreement -->
- **Audit letter and spirit with `/ze-rfc-audit <rfc>`.** The gate proves a link
  exists, but it cannot read the test. The audit reads the RFC itself and each
  tagged test. It then judges whether the test would fail if the code stopped
  complying, and records a per-requirement verdict in `standards/rfc/audit/<rfc>/<requirement-id>.json`.
  The verdict uses the closed vocabulary the gate reads:
  - `enforced` is the only one that means whole-requirement proof.
  - `partial` means the declared tested scope is proven while the remainder is
    unmet or unproven; it needs the matching annotation and verified claim records.
  - `partial`, `weak`, `wrong`, `unimplemented` and `not-applicable` each stay
    outside the ledger's whole-proven count. Honest findings are legal when
    their evidence and public disclosure satisfy the gate.

  Recording a finding is free, and deleting one is not. `./le rfc check`
  re-stales a verdict when the requirement text, declared partial scope, tagged
  test's own function, or a cited producer changes. Whitespace-only partial
  reflow is not a new judgment; ordinary requirement fingerprints are unchanged.
  <!-- source: internal/le/rfc/audit.go -- auditVerdicts -->
  <!-- source: internal/le/rfc/check_audit.go -- checkAuditSchema -->
  <!-- source: internal/le/rfc/coverage.go -- auditCoverageRows -->
- **A `SHIFTED` verdict is not your problem to re-read.** When the gate says a
  verdict is SHIFTED, the tagged unit is byte-identical and only the file around it
  moved: a line shift, a sibling test, or a rewritten import. Run
  `./le rfc reseal stem <stem>` then `./le rfc update`. Reseal owns mechanical
  fingerprint shifts, not independent rejudgment. Semantic changes require a
  new audit and `audit-stamp ... mode rejudge`; regeneration never authorizes
  a broader claim.
  <!-- source: internal/le/rfc/freshness.go -- auditFreshness -->
  <!-- source: internal/le/rfc/reseal.go -- resealStems -->
- **A `STALE` verdict is.** The tagged unit itself changed, so re-run
  `/ze-rfc-audit <rfc>`. The re-seal refuses that case by design.
- **Never change a tagged test to make it pass.** Once a test carries an
  `RFC requirement:` tag it is the requirement: fix your code, not the test.
  Changing its behavior needs a `ze-test-judge` approval.
- **The lock holds what HEAD records.** The Write/Edit hook refuses an edit to
  a tagged unit only when the edit changes that unit and the unit carries its
  tag at HEAD. A unit is one Go function, or the whole file when the file is
  not Go or carries a tag outside every function, in the working tree or at
  HEAD; both sides are cut the same way. A file HEAD does not record (an
  untracked or only staged one), a unit appended since the last commit, and a
  tag written since then are still the author's to repair: no claim has been
  counted from them. A committed tagged unit stays locked
  whatever the working tree holds. Where the unit is one Go function, another
  session's uncommitted change to it does not lock an edit to another
  function. Where the unit is the whole file (a `.ci` or other non-Go
  carrier, or Go with a file-scope tag), that change makes every edit to the
  file refuse until the file matches HEAD again or the judge approves. The
  commit gate,
  `rfcChangeProblems` in `internal/le/commit/rfcchange.go`, reads its baseline
  from HEAD too.
  <!-- source: internal/le/test/weakened/proposed.go -- committedRFCChanges -->

### The judge's approval lives in the commit

An author cannot approve their own change, and the question is never put to
Thomas. An independent agent running the `ze-test-judge` skill
(`ai/skills/ze-test-judge.md`) on the primary model (`inherit`) uses staged
disclosure: it reads the cited RFC text and the HEAD test first to derive
expected behavior, then evaluates the proposed diff, producing code, and author
explanation, approving only when the old expectation is wrong against the RFC
sentence it quotes, or the new test proves at least what the old one did. On
APPROVE the judge records its verdict, once:

```
./le rfc approve unit <package>.<TestName> reason "<the judge's verdict>"
```

On REFUSE the refusal stands, and the author fixes the code.

The command resolves the canonical directory-based unit against current and HEAD
carriers before writing a namespace or approval. Package-clause aliases, unknown
units and keys shared by multiple directories refuse. Deleted units, non-Go
carriers and semantic-only edits remain approvable. Each side is resolved
independently: moving the only carrier does not create simultaneous duplicates,
while two functions carrying the same unit in either state remain ambiguous.
Go identity uses the exact declaration boundary, including one-line functions;
a following declaration is not part of that function. An unresolved Go
declaration cannot authorize an approval. The existing tag-scope reader keeps
its conservative behavior for incomplete source.
<!-- source: internal/le/rfc/approvalunits.go -- ResolveApprovalUnit -->

Approvals live in the existing `tmp/commit-rfc-approved-<session>.md` table,
`| Test | Reason | Target | Content |`. Ordinary rows have no target and admit
only their own change carrier, and only while the unit still matches the
`Content` digests recorded with the verdict: a later different change of the
same unit makes the row stale (`docs/architecture/testing/test-health.md`, "One
approval names one test"). To judge an
already committed change, use
`./le rfc approve commit <fullSHA> unit <package>.<TestName> reason "<verdict>"`.
The full canonical SHA must resolve, and its parent/commit blobs must change
that unique unit. Targeted rows are keyed by `(fullSHA, unit)`; a second verdict
for that pair replaces its reason without replacing another target's row.
A new reason does not renew a target/unit pair that was already published.

Publish a targeted row with
`./le commit create subject "<subject>" rfc-approval <revision> <unit>`.
Repeat the selection for additional rows. Each revision resolves once. The
publication carries the judge's unchanged `RFC-approved: <unit>: <reason>` and
`RFC-approved-for: <fullSHA> <unit>` together, including when it changes no files.
Unselected rows stay pending. Preparation and failed publication remove nothing;
only successful publication prunes the exact used rows. Landed detection requires
both lines in the same carrier, so equal reasons for different targets do not
collapse. A rewritten change needs a fresh approval, not patch-id translation.

Approval history reads canonical commit IDs and then length-framed raw commit
objects. A reason's record separators, field separators, or NUL bytes cannot
become another carrier header. An unreadable or malformed object leaves the
answer unknown and preparation refuses; the judge's reason remains unchanged
data. Carrier names are display text, not record boundaries or authority.
Normal Git object validation rejects an embedded NUL in a commit
(`nulInCommit`); the raw reader's defensive framing is not a claim that native
publication accepts such a body.

One approval-table load shares its carrier inventory, source bytes and Go
declaration summaries across rows. It captures one immutable HEAD for its base
reads and checks every eligible carrier, including unselected and untracked
files. Each history question retains its own newest matching commit from one
fully validated stream. An empty table reads neither source nor history.
A later load starts fresh, so edits, new duplicate carriers and changed history
cannot reuse an earlier load's authority. Selected-content and publication-parent
checks still run independently.
<!-- source: internal/le/rfc/approvalunits.go -- ApprovalResolver, Resolve -->
<!-- source: internal/le/rfc/approvalhistory.go -- readApprovalHistoryAll -->

Ordinary RFC and weakening verdicts are captured with the prepared block and
checked against each publication attempt's actual parent. Earlier blocks of
the same appended script count as spent history too. Pruning the first block's
row cannot let a later captured block publish different content under it.
The refusal gives the matching RFC or weakening judge-recording command.
After a fresh independent verdict, prepare a new `./le commit create` block
with the intended selection rather than rerunning the captured block.

Each publication attempt checks its actual Git parent for an already-published
binding. Preparing two independent messages while a row is live does not permit
the second message to spend that exact target/unit after the first lands.
The selected full SHA must still precede that actual parent on every attempt;
a branch rewrite cannot redirect the approval to another change.
The ordinary row also accepts a weakening of the same unit, so a tagged test
needs no second weakening approval (`docs/contributing/testing.md`).
<!-- source: internal/le/test/weakened/ledger.go -- parseLedger, LoadApprovals -->
<!-- source: internal/le/commit/rfcchange.go -- ResolveRFCApprovalSelections, SelectRFCApprovals -->

An ordinary judge verdict remains agent-callable. A reason citing `owner ruling
<identity>` instead issues owner authorization: the existing `ownerRuling`
predicate selects exactly those reasons, and both stdin and stdout must be
terminals before a session directory or approval row is written or replaced.
A pipe or an unanswered terminal check refuses with an owner-authorization
instruction, not a full-verification instruction. The shared weakening writer
and readers of recorded RFC approvals retain their noninteractive behavior.
<!-- source: internal/le/rfc/approve.go -- Approve, approveAnswer, ApproveInto -->
<!-- source: internal/le/rfc/coverage_ruling.go -- ownerRuling, ownerRuledMove -->

When the judge has not ruled yet, `rfc-change-ok "<reason>"` on
`./le commit create` admits the commit anyway and writes one trailer per
unapproved unit, `RFC-approval-owed: <package>.<TestName>: <reason>`. The
commit lands, and the push is refused while the trailer is open. A later
publication answers only the exact target/unit named by its same-carrier pair;
the target must precede the carrier and both must be in the published range.
An unbound `RFC-approved:` answers only its own commit, never every change of
that unit. The owner's attestation remains an alternative:
`./le commit create subject "<subject>" attest <commit> "<owner words>"`,
an empty commit carrying `Owner-attested: <stable patch-id>: <owner words>`.
Nothing outside the commits records either
(`docs/architecture/testing/verify-freshness-scope.md`).
<!-- source: internal/le/commit/prepare.go -- admissionTrailer -->
<!-- source: internal/le/commit/owed_trailers.go -- readPersonActs -->

Linux-limit instances use the same owner-attestation route, but not an RFC
test-review approval. `./le commit create` automatically records
`Linux-limit-owed: <RID>: <LL-id>` for each added or reworded annotation in its
selected summary content. The commit may land; only the owner's attestation
for that commit discharges its Linux-limit obligation before push. See
[committing](https://github.com/ze-software/ze/blob/main/docs/contributing/committing.md) for selected-content checks and the attestation
command.
<!-- source: internal/le/commit/linux_limit.go -- linuxLimitTrailers -->

A trailer commit that cannot be read is never counted as discharging the act:
`./le commit create` refuses with `commit <sha>: cannot judge "<subject>", so it
stays owed`, the read error, and `git show <sha>` to inspect it.

<!-- source: internal/le/test/weakened/proposed.go -- RFC-tagged carrier approval -->
<!-- source: ai/skills/ze-rfc.md -- requirement id allocation and annotations -->

Full rules: `ai/skills/ze-rfc.md`; audit method: `ai/skills/ze-rfc-audit.md`.

```
[ ] Every MUST-level line in standards/rfc/short/rfcNNNN.md has an id (allocated by /ze-rfc)
[ ] Each gated MUST has a positive AND a negative tagged test, or a reasoned annotation
[ ] ./le rfc check passes; the summary's Meta table declares Enrolment: enrolled once its tests exist
[ ] If not enrolled: that same row carries the kind, and Enrolment reason says why
```

---

## Phase 10: Documentation

### 10.1 Architecture Docs

```
[ ] Update relevant docs in docs/architecture/
[ ] Add wire format documentation if new formats
[ ] Update capability list if new capability
[ ] Update attribute list if new attribute
[ ] Update NLRI list if new family
```

### 10.2 RFC Summary

```
[ ] Ensure standards/rfc/short/rfcNNNN.md is complete
[ ] Add Ze implementation notes section
[ ] Cross-reference related RFCs
[ ] Every MUST-level line has a stable id (see 9.7); disclose any {gap} in docs/features/rfc-status.md
[ ] Extraction sign-off recorded: ./le rfc extraction create stem rfcNNNN, then classify
    every derived site and section in standards/rfc/extraction/rfcNNNN.json (see 10.4)
```

### 10.3 Config Examples

```
[ ] Add example configs showing feature usage
[ ] Document in relevant architecture docs
```

### 10.4 Extraction Sign-Off

The checklist above proves the requirements you WROTE DOWN are enforced. Nothing
in it bounds what the summary MISSED, and a green `./le rfc check` is bounded
by what was extracted. Record the walk in an artifact the gate re-checks:

```
./le rfc extraction create stem rfcNNNN   # derive the inventory and preserve matching decisions
                                          # an unclassified skeleton stays in session scratch;
                                          # a fully classified refresh may replace the artifact
./le rfc extraction classify decisions <path>  # or write the decisions in one file and apply them
./le rfc check                            # re-derives the inventory and judges it
```

Each derived site (`<section>:<n>`, with the sentence it came from) is `mapped`
to a requirement id or `excluded` with a kind from a closed set and a reason;
each section is `walked` or `skipped`. An unclassified site fails the gate, so
generating the skeleton cannot produce a sign-off, only the walk can. Enrolling
a stem that was not enrolled at HEAD REQUIRES this artifact. Contract and field
reference: `standards/rfc/extraction/README.md`.

Only the native writer derives source hashes and locators. A source revision
requires a new walk of changed sites and sections; retaining an older artifact
preserves history but does not sign off the revised document.
<!-- source: internal/le/rfc/extraction_create.go -- deriveExtractionDocument, placeExtractionDocument -->

One exclusion kind does not dismiss its sentence. `relocated-to-spec` says the
obligation is owed by a named spec, under an id reserved there, because an owner
ruling moved it out of the summary. It authors `relocated-to`
(`plan/spec-<name>.md`) and `reserved-id`, and the gate refuses the sign-off
unless that spec exists and still names that id.

<!-- source: internal/le/rfc/actions.go -- Answer -->

Read the signed, enrolled, relocated, and unsigned counts with
`./le rfc extraction report`. The action emits structured output directly.

<!-- source: internal/le/rfc/actions.go -- Actions -->



---

## Final Checklist

Before marking implementation complete:

```
[ ] Verify the agreed implementation boundary through the scoped package
    tests and functional suites it reaches, in the main checkout
    (no agent runs ./le verify; GitHub CI verifies the pushed commit)
[ ] Fuzz targets pass: ./le test fuzz run
[ ] Functional tests pass: ./le test functional gating
[ ] RFC MUST tests have both polarities: ./le rfc check
[ ] RFC section comments on all protocol code
[ ] RFC constraint comments with quoted requirements
[ ] RFC requirement coverage tags on tests (see 9.7): ./le rfc check passes
[ ] No backwards-compatibility shims (Ze rule)
[ ] No syntax edition number inside the configuration file, such as `version 3;` (Ze rule)
[ ] Architecture docs updated
[ ] Complete the independent review and native closure steps in docs/contributing/spec-workflow.md
[ ] Preserve the completed spec with the implementation in commit A; remove it only in commit B
```

---

## Quick Reference: Common Patterns

### Wire Writing Pattern

```go
// All wire types implement this
func (x *Type) WriteTo(buf []byte, off int) int {
    // Write directly to buf at offset
    // Return number of bytes written
}

// Context-dependent types add this
func (x *Type) WriteToWithContext(buf []byte, off int, ctx *PackContext) int {
    // Use ctx for ASN4, ADD-PATH decisions
}
```

### Capability Pattern

```go
type MyCap struct {
    // fields
}

func (c *MyCap) Code() Code { return CodeMyCap }
func (c *MyCap) Len() int { /* TLV value length */ }
func (c *MyCap) WriteTo(buf []byte, off int) int { /* write into buf */ }

func parseMyCap(data []byte) (*MyCap, error) { /* parse */ }
```

### Attribute Pattern

```go
type MyAttr struct {
    // fields
}

func (a *MyAttr) Code() AttributeCode { return AttrMyAttr }
func (a *MyAttr) Flags() AttributeFlags { return FlagTransitive | FlagOptional }
func (a *MyAttr) Len() int { /* payload length */ }
func (a *MyAttr) WriteTo(buf []byte, off int) int { /* write */ }
```

### NLRI Pattern

```go
type MyNLRI struct {
    family  Family
    pathID  uint32
    // fields
}

func (n *MyNLRI) Family() Family { return n.family }
func (n *MyNLRI) PathID() uint32 { return n.pathID }
func (n *MyNLRI) Bytes() []byte { /* payload only, no path ID */ }
func (n *MyNLRI) Len() int { /* payload length, no path ID */ }
func (n *MyNLRI) WriteTo(buf []byte, off int) int { /* write payload */ }
func (n *MyNLRI) SupportsAddPath() bool { return true }
```

### Test Pattern

```go
func TestMyFeature(t *testing.T) {
    tests := []struct {
        name    string
        input   []byte
        want    *MyType
        wantErr bool
    }{
        {"valid", []byte{...}, &MyType{...}, false},
        {"invalid", []byte{...}, nil, true},
        {"boundary-min", []byte{...}, &MyType{...}, false},
        {"boundary-max", []byte{...}, &MyType{...}, false},
    }
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            // test logic
        })
    }
}
```

---

## RFC Implementation Examples

| RFC | Components | Good Reference |
|-----|------------|----------------|
| RFC 4724 (GR) | Capability, FSM | `internal/core/bgp/capability/session.go` |
| RFC 7911 (ADD-PATH) | Capability, NLRI encoding | `internal/core/bgp/capability/encoding.go` |
| RFC 4760 (MP) | Capability, NLRI, Attributes | `internal/core/bgp/nlri/`, `internal/core/bgp/attribute/mpnlri.go` |
| RFC 8955 (FlowSpec) | NLRI, UPDATE builder | `internal/component/bgp/message/update_build_flowspec.go` |
| RFC 7432 (EVPN) | NLRI, UPDATE builder | `internal/component/bgp/message/update_build_evpn.go` |

<!-- source: internal/core/bgp/capability/session.go -- GR capability -->
<!-- source: internal/core/bgp/capability/encoding.go -- ADD-PATH capability -->
<!-- source: internal/core/bgp/attribute/mpnlri.go -- MP_REACH/MP_UNREACH attributes -->
