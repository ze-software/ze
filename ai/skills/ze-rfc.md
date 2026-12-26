---
name: ze-rfc
description: Write or update an RFC implementation summary in standards/rfc/short/, with requirement ids, levels, annotations and test links; ./le rfc next picks the RFC. Use for any RFC summary or requirement-row work.
---

# RFC Implementation Summary

Generate a structured implementation summary from an RFC text file.

## Choosing which RFC to work on

Run `./le rfc next` before picking an RFC yourself. It names the next gap the
owner rule orders across every release profile: the lowest-level RFC that a
release profile requires and that owes a mandatory row, with its uncovered ids,
the profiles it serves and the summary that declares it. A profile's members
are declared, never inferred: each summary's `Use cases` row names the profiles
that require it, and its `Optional use cases` row those that list it without
counting it. `./le rfc next profile <name>` judges one profile, and
`./le rfc tree profile <name>` shows its required members with both coverage
figures per RFC, then the optional members under their own rollup, then the
candidates (RFCs one citation edge away that no tier lists, never owed). An RFC
named `not walked` owes its extraction sign-off.

## Who runs this

`./le rfc check`, `./le rfc record` and `./le rfc discriminate` are heavy, so
they run in the main thread, one CPU-intensive job at a time
(`ai/rules/commands.md`): the check of instruction 6, the check that follows
the extraction walk, and rows 1 to 3 of "The proof a new tag owes". An agent
running this skill does the reading and writing instructions (1 to 5, the
`./le rfc update` of 6, and 7) and the light actions (`next`, `tree`,
`update`, `extraction`, `quote-backfill`, `approve`), and hands the heavy
lines back as owed commands: each exact line, what it proves and the result
it expects.

## Instructions
1. Use ULTRATHINK for deep analysis
2. READ: `standards/rfc/full/$ARGUMENTS.txt` (drafts: `standards/rfc/drafts/$ARGUMENTS.txt`). If it is not
   there, FETCH it before writing a line of summary -- `curl -o standards/rfc/full/$ARGUMENTS.txt
   https://www.rfc-editor.org/rfc/$ARGUMENTS.txt`, or the datatracker archive for a draft.
   Enrolment REQUIRES this file (`check_enrolment`, owner ruling 2026-07-27; why:
   `ai/rationale/ze-rfc.md`, "Why enrolment requires the source text").
2b. ASK THOMAS FIRST when the RFC is numbered and `standards/rfc/short/$ARGUMENTS.md` does not
   exist (BLOCKING). Whether the RFC is in scope is his decision, so `./le commit create` refuses
   its new summary without his record, `standards/rfc/scope/$ARGUMENTS.md`. When that record is
   not there, give him this line with the `use` text filled in, and stop. He runs it from his own
   terminal, and the action refuses every other caller:
   `./le rfc scope stem $ARGUMENTS profile <name or none> use "<what Ze's code does under the RFC>" words "<his decision>"`
   Never write the record or its receipt yourself. When the record names a profile, write the
   summary in that profile and finish it. When it says `none`, only a
   summary that lists the obligations and is `out-of-scope` may be written, for a protocol other
   code implements for Ze, or a `non-normative` one when the RFC's text states no MUST. Carry the record in the commit that
   adds the summary. An Internet-Draft and another publisher's contract need no record
   (`docs/contributing/rfc-conformance-gates.md`, "The scope record").
3. WRITE: `standards/rfc/short/$ARGUMENTS.md`
4. CHECK errata: https://www.rfc-editor.org/errata/rfcNNNN
5. ALLOCATE requirement IDs (see "Requirement IDs" below) — every checklist line gets one
6. REGISTER: run `./le rfc update` to render the requirement into `standards/rfc/requirements/<stem>.md`,
   then `./le rfc check`. **A summary that is new since HEAD and declares gated MUSTs
   must be enrolled in the same change** (`check_new_summaries`; why:
   `ai/rationale/ze-rfc.md`, "Why a new summary is enrolled in the same change"). Enrolling does not mean every
   MUST is met: classify each honestly as tested, `{single-polarity}`, `{gap}`,
   `{partial}`, `{lower-layer}`, `{feature-declined}`, `{linux-limit}` (with register evidence and instance approval), or `{not-applicable}`. The gate also fails a new summary that does not parse, or that
   captures zero requirements while
   `standards/rfc/full/<stem>.txt` contains MUST-level keywords. **Enrolling a stem that was not
   enrolled at HEAD also requires an extraction sign-off** (`standards/rfc/extraction/<stem>.json`);
   see "Extraction sign-off" below.

6b. DECLARE ENROLMENT AND THE PUBLIC ROW (BLOCKING). Both are declared in the summary's
   own `## Meta` table, and nowhere else. `standards/rfc/enrolled.txt`, `standards/rfc/not-enrolled.txt` and
   `docs/features/rfc-status.md` are GENERATED from those tables by `./le rfc update`,
   so an edit to one of the three is lost at the next run. The summary parser REFUSES an
   absent or unrecognized value and never defaults (`internal/le/rfc/meta.go` `ParseMeta`).
   A summary that declares nothing does not parse. An RFC leaves the gated population by a
   decision, never by an absence.

   | Meta row | Value |
   |----------|-------|
   | `Enrolment` | one of `enrolled`, `backlog`, `blocked`, `non-normative`, `out-of-scope`, `source-restricted` |
   | `Enrolment reason` | what makes that kind true. Never blank |
   | `Support` | the aggregate this RFC's public row renders under, a file name under `standards/rfc/profiles/` (`bgp-core` for `standards/rfc/profiles/bgp-core.md`), or `-` for no public row. The row's place is derived: its aggregate, then its dependency level, then its RFC number |
   | `Aggregate` | ONLY where `Support` is `-`: the aggregate the RFC still belongs to, so it joins that aggregate's coverage rollup. Refused beside a `Support` cell that names one |
   | `Support name` | the first cell, ONLY where an `rfc<number>` stem cannot derive it |
   | `Support area` | the row's one authored cell, moved verbatim onto the page. Required whenever `Support` names an aggregate. The Proof, Evidence and Unmet cells are derived from the requirement rows and the verified discrimination records, so no summary authors a status, a coverage sentence or a remainder. `ParseMeta` refuses a `Support status`, `Support coverage` or `Support remaining` row by name |
   | `Use cases` | the use-case profiles (files under `standards/rfc/profiles/` whose `Kind` is `use-case`) that REQUIRE this RFC, comma separated, or `-`. Counted in each profile's figures. Never infer it from citations: a builds-on or updated-by edge makes an RFC a candidate, not a member. An aggregate name is refused |
   | `Optional use cases` | the use-case profiles that list this RFC without counting it, or `-`. A name in both rows is refused. The owner moves an RFC into scope by moving its name to `Use cases` |

   A summary that lists a profile and carries an `{updated-by: X-...}` marker obliges X to list
   that profile in a tier at least as high (`Use cases` when the summary's is `Use cases`), or
   `./le rfc check` refuses it: an update to a required RFC is required too.

   Enrolling is ONE edit to ONE file: write `| Enrolment | enrolled |` with its reason,
   then run `./le rfc update`. Two states are unrepresentable now rather than
   refused: a stem in both disposition files, and a disposition naming a summary that does
   not exist. One field holds one value, and it dies with the summary that carries it.

   The five kinds that are not `enrolled`:

   - `non-normative` — the DOCUMENT imposes no MUST-level obligation on any speaker. Say
     what makes that true of the TEXT: its IETF category, the absence of an RFC 2119
     key-words section, a keyword scan. It must NOT say the obligation does not apply to Ze.
     That is a conformance judgement `ai/rules/rfc-compliance.md` reserves to the owner. The
     gate rejects a reason phrased that way.
   - `source-restricted` — DECISION, and the only permanent one. The standard's own text
     cannot be redistributed, so it can never sit under `standards/rfc/full/` and `checkEnrolment`
     can never accept an enrolment. Name the publishing body (ISO, IEC, ITU, IEEE, ANSI, ETSI)
     or the license, copyright or paywall that stops the copy. Where the text IS fetchable
     the kind is `blocked` instead, and a fetch discharges it. It excuses NO public support
     claim: being unable to bound a claim is a reason to stop making it, so such a summary
     writes `Unsupported`, `Future`, or `| Support | - |`.
   - `out-of-scope` — DECISION. The extraction is DONE and the owner declined the feature
     for now, so the obligations are declared in full and none is gated. Its reason carries
     the date the decision was taken, and its public row may read only `Future` or
     `Unsupported`.
   - `backlog` — DEBT. The extraction is owed, or its obligations are not yet proven.
   - `blocked` — DEBT. Something outside the summary prevents enrolment, most often a
     missing `standards/rfc/full/<stem>.txt`.

   `checkUnprovenSupport` reds separately when the public row claims support and the
   summary declares zero gated requirements. Extract the obligations. Or record the
   evidence that zero is a property of the document: a `non-normative` disposition, or a
   `manual-walk` sign-off whose `register-reason` says why.
7. VERIFY: Re-read RFC and summary, check:
   - ALL wire formats captured with ASCII diagrams?
   - ALL MUST requirements listed?
   - ALL error conditions documented?
   - Key constants/type codes present?
   - Quoted requirements match RFC exactly?
   - Section references correct?
   - Field sizes/offsets accurate?
   - Compliance Checklist covers EVERY RFC 2119 keyword occurrence?
   - No duplicate checklist entries?
   - Checklist entries grouped by keyword level (MUST > SHOULD > MAY)?
   - EVERY line has a unique requirement ID, and no ID was renumbered or reused?

**Extraction sign-off (BLOCKING before enrolling).** The old two-grep, eyeball-the-ratio
coverage check is superseded (why: `ai/rationale/ze-rfc.md`, "Why the extraction walk is
recorded"). Record the walk instead, in an artifact a machine re-checks on every
`./le rfc check`:

```
./le rfc extraction create stem $ARGUMENTS   # skeleton to session scratch, never to standards/rfc/extraction/
                                             # then classify every site and section by hand,
                                             # then move the file in as the command says
./le rfc extraction classify decisions <path>  # or write the decisions in one file and apply them
./le rfc check                               # re-derives the inventory and judges it
```

The skeleton lists every normative site of the source (`<section>:<n>` plus the derived
sentence) and every section, with each disposition `null`. Classify each site `mapped` to
a requirement id or `excluded` with a kind and a reason, and each section `walked` or
`skipped`. **An unclassified site fails the check**, so generating the skeleton makes the
gate redder, never greener; only the walk makes it green. That is why the
skeleton lands in the scratch (`ai/rationale/ze-rfc.md`, "Why the skeleton lands
in the scratch"). The command writes in place only when every site and
section already carries a disposition, which is the refresh of a walk already
done.

Two arithmetics run: FORWARD (every derived site is accounted for) catches an obligation
you missed, and REVERSE (every gated requirement is some site's target, or is listed in a
section's `unsourced-ids`) catches one you invented. Contract:
`standards/rfc/extraction/README.md`.

For a stem enrolled since HEAD the sign-off is a PRECONDITION of enrolment
(`check_enrolment`). RFCs enrolled before the gate existed are grandfathered and published
as a counted backlog in `ai/RFC-REQUIREMENTS.md`; `./le rfc extraction report` emits the
same counts as JSON.

## The ledger is DERIVED, never committed (BLOCKING)

`./le rfc update` writes five outputs from the summaries and the `RFC requirement:`
tags: `ai/RFC-REQUIREMENTS.md`, one file per RFC under `standards/rfc/requirements/`,
`standards/rfc/enrolled.txt`, `standards/rfc/not-enrolled.txt` and `docs/features/rfc-status.md`.

**None of the five is tracked, and none of them belongs in a commit.** Each is registered in
`internal/le/derived` from `internal/le/rfc/register.go`, so writing a summary, an audit
verdict, a discrimination record or any tag carrier REMOVES them, and a command that names
one REBUILDS it before that command runs. `./le rfc check` reads the summaries, the tags and
the audits directly, so a generated file it never opens cannot be stale.

So: do not run `./le rfc update` because a tagged test moved, and do not carry one of
the five in a commit -- `./le commit create` refuses an ignored path. Run it when you want to
READ the rendered ledger, which is the same thing a grep of one of those paths does for you
(why the ledger is not committed: `ai/rationale/ze-rfc.md`, "Why the ledger is not
committed").

## Structure

### Meta
- RFC title, number, status, date
- Obsoletes / Updates / Obsoleted-by. Copy `Updates` and `Obsoletes` from the RFC's own
  header lines (`None` when it has none): `./le rfc check` refuses a cell that disagrees
  with the header, and an `Updated by` cell naming a corpus RFC whose header does not
  update this one ("The dependency graph" in `docs/contributing/rfc-conformance-gates.md`)
- `Enrolment` and `Enrolment reason`, and the `Support` rows (step 6b). The parser
  refuses the summary without them, so a new file cannot omit them
- Purpose (1-2 sentences)
- Scope: AFI/SAFI if BGP extension
- For a contract Ze obeys that is neither an RFC nor an Internet-Draft (ONIE's NOS
  interface, the UEFI boot variables, a file system's on-disk format), keep new
  contracts under `standards/<publisher>/` (`short/` and `full/`, never under `standards/rfc/`;
  existing legacy non-RFC contracts in `standards/rfc/short/` stay there until
  moved to their own publisher folders). Carry four more Meta rows:
  `Spec` (the document's name), `Authoritative URL` (where its owner publishes it),
  `Source revision` (the commit or version captured) and `Source capture` (`verbatim`,
  or the command that rendered it to text, such as `pdftotext -layout`). The capture is
  the upstream text itself or that mechanical rendering, never retyped, renumbered,
  re-indented or prefixed with a notice. A contract is read as one section, so a prose
  line at column 0 that opens with a dotted number is no heading; one whose text numbers
  its sections as an RFC does adds `Source sections` `numbered` (sFlow v5). The
  stem is `<owner>-<subject>` in lower case with hyphens and no dot, one summary per
  subject with the version in Meta, and its ids take the stem's prefix
  (`ONIE-NOS-INTERFACE-3-1`, or `-x-1` where the source has no sections)

### Who implements it (owner directive, 2026-09-21)

Say whose code answers the document, in one of four words, with the implementer
named where it is not Ze:

| Kind | What it says | Counted |
|------|--------------|---------|
| `ze` | Ze implements the obligations in Go | yes |
| `mixed` | Ze implements part in Go, another layer performs the rest | Ze's part only |
| `third-party` | a layer under or beside Ze performs it, Ze holds no Go code | no |
| `foundation` | the document defines or registers, and obliges no implementer | no |

Name the component and the mechanism, never "the kernel": Linux XFRM for the
ESP and AH datapath, the Linux TCP stack for the transport. Out of the count is
not out of test: where Ze can observe the behavior, assert what Ze produced, the
selector, the security association, the socket option or the kernel counter.
Full rule: `ai/rules/rfc-conformance.md`, procedure:
`docs/contributing/rfc-conformance-gates.md`, "Who implements the document".

### Wire Formats
For EACH format defined (message/attribute/capability/NLRI):

```
#### <Name> Format
Type code: X (if applicable)
Flags: O=? T=? P=? E=? (for attributes)

<ASCII diagram verbatim>

| Field | Offset | Size | Type | Constraints |
|-------|--------|------|------|-------------|

Length calculation: <formula>
Parse order: <if non-obvious>
```

### Encoding Rules
- Byte ordering (exceptions to network order)
- Variable-length field encoding
- Optional field presence rules
- Padding requirements

### Decoding Rules
- Parse sequence
- How to determine field boundaries
- Unknown/unsupported value handling

### Validation
| Check | Valid | Invalid Action |
|-------|-------|----------------|

### MUST Requirements
Group by:
- **Tx**: What sender MUST do
- **Rx**: What receiver MUST do
- **Validation**: What MUST be checked
- **Errors**: How MUST respond
- **State**: State machine MUSTs
- **Timers**: Timing MUSTs

### SHOULD/MAY
- [SHOULD] requirement - <consequence if not>
- [MAY] option - <when to use>

### Error Handling
| Condition | Detect How | Response | Code/Subcode |
|-----------|------------|----------|--------------|

### State Machine
| State | Event | Guard | Action | Next |
|-------|-------|-------|--------|------|

### Timers
| Name | Default | Range | Behavior |
|------|---------|-------|----------|

### Constants
| Name | Value | Usage |
|------|-------|-------|

### Algorithms
Step-by-step, pseudocode if RFC provides it.

### Pitfalls
- **Edge cases**: <specific scenarios>
- **Interop**: <known issues with other implementations>
- **Security**: <attack vectors, mitigations>

### Compatibility
- Behavior with non-supporting peers
- Feature negotiation fallback

## Compliance Checklist

**MANDATORY section.** Every RFC 2119 keyword (MUST, MUST NOT, SHOULD,
SHOULD NOT, MAY, SHALL, SHALL NOT, REQUIRED, RECOMMENDED, NOT
RECOMMENDED, OPTIONAL) extracted from the RFC becomes one checkbox
line. This section is the single place an implementer verifies full
coverage.

Format:
```
- [ ] [RFC7606-2-1] [MUST] <the RFC's own sentence, verbatim, from §2> (§2)
- [ ] [RFC7606-2-2] [MUST NOT] <prohibition> (§2)
- [ ] [RFC7606-5.3-1] [MUST] <another obligation, different section> (§5.3)
- [ ] [RFC7606-5.3-2] [SHOULD] <recommendation> (§5.3)
- [ ] [RFC7606-7.1-1] [NOT RECOMMENDED] <discouragement> (§7.1)
- [ ] [RFC7606-7.1-2] [MAY] <option> (§7.1)
```

Rules:
- One line per distinct requirement, not per sentence. If a sentence
  contains two independent obligations, split them.
- Merge duplicates: if the same requirement appears in multiple sections,
  list it once. The row quotes the FIRST section it cites, because the
  check looks for the quote there.
- Group by keyword level: all MUST/MUST NOT first, then SHOULD/SHOULD NOT,
  then MAY.
- Within each group, order by section number.
- The checkbox is always `[ ]` (unchecked). It is a template marker, NOT
  coverage state. Coverage is DERIVED from test tags and rendered in
  `standards/rfc/requirements/<stem>.md` — never tick a box to claim a requirement is met.
- The row text IS the RFC's sentence, copied verbatim. Never paraphrase and
  never add words. A sentence with two obligations gives two rows, and each
  row copies the verbatim span of its own obligation. A long sentence stays
  on one line. Copy
  the words exactly; the RFC's line wrapping and page breaks do not matter.
- The row format is `- [ ] [<ID>] [<LEVEL>] <verbatim sentence> (§<section>)`,
  with any `{...}` marker after the parenthetical. The quote is at least 24
  characters and sits in the cited section or one of its subsections.
- `./le rfc check` refuses every row in the corpus whose quote is not in its
  cited section, whether or not the commit under test touched the row.
  The rules are in `docs/contributing/rfc-conformance-gates.md`, "The row quote".
- To find the site sentence of an existing row, run
  `./le rfc quote-backfill stem <stem>`. Without `apply` it writes nothing
  and lists each row with the sentence it maps to, or the reason a human
  must quote it.

## Requirement IDs

Every checklist line carries a stable ID **`RFC<number>-<section>-<ordinal>`**:

```
RFC7606-5.3-4      §5.3, 4th requirement of that section
RFC7606-3.b-1      §3.b, 1st
RFC4271-9.1.2.2-3  §9.1.2.2, 3rd
```

Drafts use the uppercased filename stem (`DRAFT-IETF-BESS-MUP-SAFI-6-1`).
This ID is what tests reference, so it is a permanent contract.

**Why the section, not a counter:** `ai/rationale/ze-rfc.md`, "Why the id carries the
section, not a counter". A bare counter (`RFC7606-R055`) is the RETIRED form; never
allocate one, the parser rejects it.

| Rule | Why |
|------|-----|
| Anchor to the FIRST section the line cites; ordinal counts within that section | Section is immutable; the id says where to read the normative text |
| The id's section MUST match the line's `(§N)` | Checked by `./le rfc check` — the id and the citation can never drift apart |
| Ordinals are per-section, starting at 1 | Adding to §5.3 only has to clear §5.3's high-water, so it lands beside its siblings |
| **Never renumber. Never reuse.** A new requirement takes the next free ordinal IN ITS SECTION | A renumber silently re-points every test tag at the wrong requirement |
| When REMOVING a requirement, retire the ordinal — do not backfill the hole | Reuse makes an old tag point at a new, unrelated obligation |
| A line citing no section of its own anchors to `x` (`RFC1071-x-1`) | Conspicuous on purpose: a missing section reference is a defect to fix, not a resting state |
| A cite naming ANOTHER RFC (`(RFC 2328 §A.3.1)`) is NOT an anchor | That is RFC 2328's section; hanging this RFC's id off it names the wrong document |

If a requirement's TEXT needs correcting (a misquote), edit the text and KEEP the ID —
then re-run `/ze-rfc-audit <rfc>`, because changing requirement text re-stales every
verdict bound to it, by design. If the SECTION was wrong, the id changes with it; that is
safe only while no test tags it (a dangling tag fails the gate, which is the backstop).

## Correcting a LEVEL (BLOCKING)

Lowering a row's level out of the MUST-level set (`MUST`, `MUST NOT`, `SHALL`,
`SHALL NOT`, `REQUIRED`) removes every coverage obligation attached to it, and the row
keeps its id and its tests, so no other ratchet can see it happen. `check_level_ratchet`
refuses it unless `standards/rfc/corrections/<stem>.md` carries the authorisation, as a paragraph.
The record lives there and never in the summary, because a summary is the working
reference an implementer opens to learn what the RFC obliges:

```
Correction 2026-08-15: `RFC7296-2.8-1` was extracted at MUST strength. §2.8.1 states the
collision rule as a recommendation: the redundant SA "SHOULD be closed by the endpoint
that created it". Same requirement id, corrected text and level.
```

| Part | Requirement |
|------|-------------|
| Where | `standards/rfc/corrections/<stem>.md`. `standards/rfc/corrections/README.md` states the format |
| Opener | `Correction <YYYY-MM-DD>:`, first line of the paragraph. A leading `>` is allowed |
| The row | The id in backticks. A paragraph naming a neighbour does not authorise this row |
| The proof | At least 24 characters in double quotes, appearing VERBATIM in `standards/rfc/full/<stem>.txt` or `standards/rfc/drafts/<stem>.txt`. Line wrapping is ignored; the words are compared |

A correction is for a row that MISQUOTED the RFC. When the document really does say MUST,
restore the level instead — and see `ai/rules/rfc-compliance.md`, "Implement Full
Compliance", before writing anything that lowers what Ze owes. Raising a level to a gated
one needs no record: the gate never charges for a conformance improvement.

## Annotations (when no test is expected)

A MUST-level requirement in an **enrolled** RFC must be covered by tests, or carry exactly
one annotation explaining why not. Every annotation needs a reason — a bare annotation is
rejected by `./le rfc check`.

```
- [ ] [RFC5303-3-1] [MUST] <text> (§3) {not-applicable: Ze does not implement IS-IS mesh groups}
- [ ] [RFC7084-4.1-2] [MUST] <text> (§4.1) {gap: a packet from a point-to-point link for another address of that link's subnet is forwarded back onto it; docs/architecture/linux-limitations.md, LL-IPV6-POINT-TO-POINT-RETURN}
- [ ] [RFC7606-4-1] [MUST] <text> (§4) {single-polarity: negative; no conforming input exists to assert positively}
- [ ] [RFC4302-2.3-1] [MUST] <text> (§2.3) {lower-layer: Linux XFRM; internal/plugins/ospf/ipsec_install.go::buildIPsecSA installs the AH SA and the kernel builds every header, so no value Ze writes decides this field}
- [ ] [RFC4302-2.5.1-1] [MUST] <text> (§2.5.1) {feature-declined: "a new option for sequence numbers SHOULD be offered, as an extension to the current, 32-bit sequence number field"; ze offers no ESN. internal/plugins/ospf/ipsec_install.go::buildIPsecSA builds one manually keyed state with no ESN in it}
```

| Annotation | Meaning | Gate behavior |
|------------|---------|---------------|
| `{not-applicable: why}` | Not applicable to Ze (protocol not implemented, role not played) | Passes. MUST NOT coexist with any test tag |
| `{gap: why; ref}` | Known, deliberate divergence | Passes. The annotated row is the disclosure: the derived public row lists it under Unmet, and `./le rfc check` refuses it on an enrolled RFC whose `Support` is `-`, because no row exists to list it. Not a place to hide an accident |
| `{single-polarity: positive\|negative; why}` | Genuinely testable only one way | Requires tags of that polarity only, instead of the usual pair |
| `{lower-layer: <layer>; <path>.go::<Symbol> ...}` | A layer under Ze performs the behavior, on state Ze installs into it, and Ze's own boundary carries no value to assert | Passes. Counts as proven once a `positive` tagged test observes that layer's behavior; that tag owes no discrimination record and no `negative` partner. The reason MUST name the layer and the producer, and `./le rfc check` refuses a producer this tree cannot show |
| `{feature-declined: "<RFC sentence>"; <path>.go::<Symbol> ...}` | The obligation is conditional on a feature the RFC makes OPTIONAL, and Ze declined it, so the condition is false | Passes. MUST NOT coexist with any test tag. The reason MUST open with the RFC's own sentence making the feature optional, in double quotes, and MUST name the producer that does the narrower thing. `./le rfc check` refuses a quote that is not in `standards/rfc/full/<stem>.txt` and a producer this tree cannot show |
| `{linux-limit: LL-<ID>; why no Ze code substitutes}` | The obligation binds, but a verified kernel primitive blocks it on Linux | The register entry MUST be `kernel`, `blocks`, `verified`, checked at the shipped kernel version, name the exact requirement in `Blocks`, and carry `Evidence`. No test tag may coexist. The row stays unmet, counted and unproven; each instance owes owner approval before push |

**These are not escape hatches.** If a requirement has no test because nobody wrote one
yet, that is not `not-applicable` — write the test, or leave the RFC un-enrolled.
`{not-applicable}`, `{gap}`, `{feature-declined}` and `{linux-limit}` each FAIL the gate
the moment a test tags the requirement (a stale annotation is a lie the ratchet catches).
The one tag a `{gap}` row accepts is a gap tag. A `{lower-layer}` row accepts a test tag, and
a positive one makes it OS verified.

**Demonstrate a `{gap}` rather than describe it.** Tag a Go test
`RFC requirement: <ID> gap -- <claim>` and wrap its assertions of the RFC-correct behavior in
`rfcgap.Demonstrate(t, "<ID>", func(tb testing.TB) {...})` (`internal/test/rfcgap`). The test
passes while the body fails, and fails the day the behavior lands, naming the two edits owed:
remove `{gap}`, retag `positive` or `negative`. Keep setup and sanity checks outside the body,
because every failure inside it reads as the gap standing. `./le rfc check` refuses a gap tag
on a row that is not `{gap}`, in a function that does not call `Demonstrate` with that id, and
in a `.ci` or `.et` file. A gap tag counts as no coverage and owes no discrimination record.
Worked example: `TestRFC7084PointToPointLinkReturnsNothing`. Contract:
`docs/contributing/rfc-conformance-gates.md`, "Demonstrated gaps".

**When to reach for `{lower-layer}`, and when not to.** Four questions decide it, in this
order. Does the obligation BIND Ze? If it binds no role Ze fills, the kind is
`{not-applicable}`, and that label is presumed wrong before you write it. Does a layer
under Ze actually PERFORM the behavior? If no layer performs it, nothing is met and the
honest kind is `{gap}`. Does Ze's own code decide the outcome, or does Ze install a value the
behavior READS? If either holds, the row is Ze's: it carries no annotation, and it owes both
polarities and a recorded break over that value at the boundary Ze owns. Only when the layer
decides the outcome and Ze's own boundary holds nothing to assert is this the kind, and the
row then owes one positive test that observes the layer's behavior on the state Ze installs. A conformance rollup ("implement all of this document") never is: it is met
by the other rows, not by a layer.

The reason MUST name the LAYER before the `;` and the PRODUCER as `<path>.go::<Symbol>`
after it, and READ that producer before you name it (why: `ai/rationale/ze-rfc.md`, "Why
lower-layer names a producer"). A `{lower-layer}` row stays in the
gated denominator and counts as OS verified, never as proven by Ze, once its positive test
exists, so the annotation alone may not move the published percentage by a point.

**When to reach for `{feature-declined}`, and when not to.** Four questions, in this
order. Is the MUST CONDITIONAL -- "if you do X, do it this way"? An unconditional MUST Ze
does not meet is a `{gap}`, whatever the reason. Does the RFC make X optional in words you
can QUOTE? Quote them: the check finds that span in `standards/rfc/full/<stem>.txt`, with whitespace
collapsed, and refuses the line when it is not there. Did Ze DECLINE X, and does code show
it? Name that function as `<path>.go::<Symbol>`, and read it before you name it. Is the
absent feature recorded as an implementation gap? A `{feature-declined}` row is not a
conformance gap, so it stays out of the derived Unmet cell, and the feature's absence is
stated in the Scope of its `features/<id>.md` declaration. The feature is an implementation gap a later scope decision can revisit, and never a
conformance gap. This kind is the coverage register's word for what an extraction sign-off
records as `feature-out-of-scope`.

**When to reach for `{linux-limit}`, and when not to.** Read the named entry in
`docs/architecture/linux-limitations.md`. A library limit can be fixed with a
carried diff; `constrains design` says Ze can implement the behavior in another
shape; an unverified entry proves nothing. All remain gaps. Only a verified
kernel `blocks` entry, current at the shipped version and naming this exact
requirement with evidence, supports the classification. Keep the evidence in
the register, not a second copy in the annotation. The annotated row is the
disclosure: the derived public row lists it under Unmet. The honest audit verdict is
`unimplemented`, never `not-applicable`.

`./le rfc check` lists qualifying rows as candidates without annotating them.
Neither a candidate nor design approval approves an instance. An added or
reworded annotation owes `Linux-limit-owed: <RID>: <LL-id>` through
`./le commit create`, and push waits for the owner's `Owner-attested:` answer.

**`{rollup: <id or stem>, ...; why}`** is for a row that asserts nothing of its own,
such as RFC 4302 §5 "MUST fully implement the AH syntax and processing described here".
It names the rows the sentence binds: a requirement id, or a summary stem for every
gated row of that enrolled summary. The gate DERIVES its state from them. The row is met
when every target is met, a gap while any target is a gap, and unproven otherwise. A
target the corpus cannot show, the row itself, or a cycle is refused. The row sits outside
the gated denominator, so it moves no share (`docs/contributing/rfc-conformance-gates.md`,
"The rollup annotation").

**Annotations record scope and evidence.**
Read the RFC and the current producers before choosing a classification. Close testing
gaps for implemented capabilities first, and record absent behavior as an explicit gap.
An absent requirement is owed work, never an owner question (`ai/META-DECISIONS.md`). Apply `ai/rules/rfc-compliance.md`.
Full coverage of every RFC Ze implements is the goal.
Re-check an existing annotation's evidence against the RFC text.

## Superseded Documents Carry Their Successor

When the summary's forward Meta row names a successor, EVERY requirement line needs a
second marker saying where that obligation now lives. `check_superseded` refuses the
summary otherwise, naming the id and the obsoleting RFC.

Write the Meta row as a chain, oldest first: the LAST RFC it names is the document
that states these obligations today. `standards/rfc/short/rfc3768.md` reads
`RFC 5798, which was in turn obsoleted by RFC 9568 (both VRRPv3)`, and the successor
is RFC 9568. A row that says `None`, `-`, `n/a` or `(none)` creates no obligation at
all.

Write the label as `| Obsoleted by |` or `| Obsoleted-by |`, in either capitalisation,
with a qualifier after it if the document needs one: `standards/rfc/short/rfc1334.md` writes
`| Obsoleted-by (partial) |` because RFC 1994 replaced its CHAP half and left PAP here.
`| Obsoletes |` is the backward direction and is allowed alongside it; 119 rows
carry one. Any OTHER field name containing `obsolet` stops the run with exit 2 and
names the field (why: `ai/rationale/ze-rfc.md`, "Why the successor label is checked by
one word").

It refuses on that WORD alone. A field named `Superseded by`, `Replaced by` or
`Successor` is skipped in silence, so do not reach for one (why the word is not widened:
`ai/rationale/ze-rfc.md`, "Why the successor label is checked by one word").

```
- [ ] [RFC3768-5.2.3-1] [MUST] <text> (§5.2.3) {superseded: restated RFC9568-5.1.1.3-1; RFC 9568 §5.1.1.3 keeps the IPv4 TTL of 255}
- [ ] [RFC3768-9.2-1] [MUST] <text> (§9.2) {superseded: dropped; RFC 9568 §1.2 change 6 removed the token ring appendix}
- [ ] [RFC7752-6.1.2-1] [SHOULD] <text> (§6.1.2) {superseded: unextracted §8.1.2; standards/rfc/short/rfc9552.md declares no row for it}
- [ ] [RFC7627-5.2-1] [MUST] <text> (§5.2) {superseded: unresolved; standards/rfc/full/rfc9846.txt is not in this repository}
```

| Disposition | Says | The gate checks |
|-------------|------|-----------------|
| `restated <ID>; why` | the successor states the same obligation, under that id | the successor's summary declares that id |
| `dropped; why` | the successor states no equivalent obligation | the successor's text is under `standards/rfc/full/` or `standards/rfc/drafts/` |
| `unextracted <§section>; why` | the successor states it there, and its summary has no row | the successor's text is under `standards/rfc/full/` or `standards/rfc/drafts/` |
| `unresolved; why` | the successor's text is not in this repository | that text is ABSENT |

**This marker is a fact about the DOCUMENT, never about coverage.** It composes with
`{not-applicable}`, `{gap}`, `{single-polarity}`, `{lower-layer}`, `{feature-declined}`,
`{linux-limit}` and `{rollup}` instead of replacing one. It lowers nothing. A marked requirement stays
gated, stays counted and stays ratcheted.
Writing one is therefore NOT the owner-reserved judgement the coverage annotations above
are. It records where the IETF put the obligation, and it says nothing about what Ze
owes.

The last two dispositions are DEBT, and `ai/RFC-REQUIREMENTS.md` publishes them as
debt. Draining one is separate work: fetch and summarise the successor, or extract the
rows its summary is missing.

## Updated Documents Name the Row That Rewrites Them

A document another RFC UPDATES, rather than obsoletes, keeps its obligations. A row
the updater rewrites (replaces, narrows, relaxes or strengthens) carries one
`{updated-by: <ID>; why}` marker naming the updater's governing requirement, with a
reason that names the updater's section and the kind of rewrite. Read the updater's
text before writing the reason, and do not claim more than it says:

```
- [ ] [RFC4271-6.3-7] [MUST] <text> (§6.3) {updated-by: RFC7606-3.d-1; RFC 7606 Section 3.d replaces the reset for a missing well-known mandatory attribute with treat-as-withdraw}
```

`./le rfc check` refuses the marker unless the updater's summary and text exist, the
`Updates:` line of the updater's RFC header names this RFC, and the summary declares the id. Like `{superseded}`, the marker
composes with a coverage annotation and changes no count: the row stays gated and
counted in its own RFC. The full contract: `docs/contributing/rfc-conformance-gates.md`,
"The updated-by marker".

## Linking Requirements to Tests

The link is two-way, but only ONE side is authored: the test tags itself.
`standards/rfc/requirements/<stem>.md` renders the reverse direction and is GENERATED — never hand-write
a test path into a summary (`ai/rules/evidence.md`; why: `ai/rationale/ze-rfc.md`, "Why
only the test side of a link is authored").

The rendered link names the file and the enclosing function, never a line, so an edit
above a tag does not churn the ledger. It still changes when a tagged test is added, moved
between functions or deleted, and it is never committed: "The ledger is DERIVED, never
committed" above says when it is rebuilt.

In the test that enforces a requirement:

```go
// RFC requirement: RFC7606-7.1-1 positive — ORIGIN length 2 is treated as withdraw
func TestRFC7606MalformedOriginLength(t *testing.T) {

// RFC requirement: RFC7606-7.1-1 negative — valid ORIGIN length 1 is accepted
func TestRFC7606OriginValueIGP(t *testing.T) {
```

```
# RFC requirement: RFC7606-7.1-1 positive — malformed ORIGIN withdraws the route
```

Rules:
- `positive` is the case the clause describes, `negative` the case just outside it. A
  clause about malformed input is proven positively by the malformed input.
- One ID per tag line, with a mandatory polarity. Multiple tags = multiple lines.
- **Every gated requirement needs BOTH a positive and a negative tag** unless it carries
  `{single-polarity: ...}` (why: `ai/rationale/ze-rfc.md`, "Why a requirement needs both
  polarities"). A `{lower-layer}` row is proven by a positive tag alone.
- Place the tag on the test function's doc comment when the function tests exactly one
  requirement. Place it **inline at the table case** when one function covers many
  (e.g. `TestRFC7606SystematicLengthCorruption` spans ~100 cases across a dozen
  requirements) (why: `ai/rationale/ze-rfc.md`, "Why a table case carries its own tag").
- `.ci` tags must start at the line start (`internal/test/runner/parsing.go`) and must
  not sit inside a `terminator=` block, where `#` is raw file content, not a comment.

### The proof a new tag owes (BLOCKING)

The prose after the polarity is the CLAIM, and no gate can read a sentence. So a tag you
ADD owes, in the same change, a record of a break under which its own tagged unit goes
RED. `./le rfc check` refuses a tagged unit that is new against git HEAD and carries none.
A tag on a `{lower-layer}` row owes none: the kernel or a library decides that behavior,
so its positive test is the proof (`docs/contributing/rfc-conformance-gates.md`, "OS verified").

| Step | Command | What it does |
|------|---------|--------------|
| 1 | `./le rfc discriminate stem <stem>` | says which of that RFC's tags carry a record, which records no longer verify, and which tags carry none |
| 2 | `./le rfc discriminate stem <stem> report <path>` | reads a gomu JSON report and proposes candidate breaks for the unit tags, best first |
| 3 | `./le rfc record ...` | runs that tagged unit alone and requires the GREEN first, applies one break, requires the RED, and writes `standards/rfc/discrimination/<stem>/<requirement-id>.json` |

The green comes BEFORE the break: a unit already failing proves nothing about a
break. Every carrier applies its break through a private Go overlay, including
interop, so shared source is never modified and no restoration run is needed.
The runner and evidence contract live in
`docs/contributing/rfc-conformance-gates.md`, "Producing a record: the two proof routes".

`record` refuses to write a red it did not observe, and refuses a red that
does not NAME the tagged unit: a build error and a failing sibling test each turn a run
red and neither proves the claim. A `.ci` or an interop tag takes the `revert` route and
cites the assertion it rests on, because no generated mutant reaches either carrier.

The `no-break` escape is the third route and it is not a way out. Its reason comes from a
closed vocabulary, the gate checks the fact each reason claims, and the record must also
tie that fact to THIS tag: `declaration-only` and `generated-producer` need the tag's own
claim to name something their producer file declares, and `foreign-producer` needs the
`fail(N, ...)` number its checker writes out. It is refused outright for a unit-tier tag
whose producer gomu can mutate.

Write the claim to match what the body checks. A claim wider than the assertion is what
this record exists to refuse, and rewording a claim stales its record and owes a fresh
one. Full contract: `docs/contributing/rfc-conformance-gates.md`, "The discrimination
record", and `standards/rfc/discrimination/README.md`.

## Changing an RFC Test (BLOCKING)

**Once a test carries an `RFC requirement:` tag, do not change its behavior without
an approval from an independent agent running `/ze-test-judge`** (why:
`ai/rationale/ze-rfc.md`, "Why a tagged test needs a judge").

| Situation | Do |
|-----------|-----|
| A tagged test fails after your change | Fix YOUR code. The test is the requirement |
| You believe the test is genuinely wrong | STOP. Run `/ze-test-judge` via staged disclosure on the primary model (`inherit`), never put it to Thomas: send Stage 1 (unit, RFC section, and HEAD test without your diff or explanation) first, then Stage 2/3 (proposed diff, producing code, and explanation) after Stage 1 returns. Do not edit and explain afterwards |
| The RFC text itself was misquoted | Fix the summary line (keep the ID), then re-run `/ze-rfc-audit` |
| Refactor/rename/format only | Allowed — behavior must be unchanged |

Only the `ze-test-judge` agent approves a change to a tagged test, and the
author never judges or records its own approval. The judge records its verdict
with `./le rfc approve unit <package>.<TestName> reason "<the judge's
verdict>"`, which the
commit carries as an `RFC-approved:` trailer. That row also accepts a weakening
of the same test, so no second `./le test weakened approve` answer is owed.

## Rules
- MUST read file, never from memory
- ASCII diagrams: copy EXACTLY (spacing matters for field boundaries)
- Requirements: quote verbatim, never paraphrase, cite the section (see Compliance Checklist)
- Tables: prefer over prose for structured data
- Skip sections that don't apply (no empty sections)
- Skip: abstract, introduction (unless defines terms), acknowledgments, full IANA section (keep just the values)
- Errata: note any that affect implementation
- Every checklist line gets a unique, permanent ID. Never renumber, never reuse
- Never tick a checkbox — coverage is derived from test tags, not declared here
- Never hand-write a test path into a summary — `standards/rfc/requirements/<stem>.md` is generated
- Never commit a generated ledger file. `ai/RFC-REQUIREMENTS.md`, `standards/rfc/requirements/`,
  `standards/rfc/enrolled.txt`, `standards/rfc/not-enrolled.txt` and `docs/features/rfc-status.md` are derived and
  untracked: a write to a tag carrier removes them and a read rebuilds them
- Never annotate `{not-applicable}` / `{gap}` / `{lower-layer}` / `{feature-declined}` / `{linux-limit}` to reach green. Write the test, or leave
  the RFC un-enrolled and say so
- Enrolment (`| Enrolment | enrolled |` in the summary's `## Meta` table) means "every
  MUST here is CLASSIFIED": tested, or annotated with a reason that names what is
  missing. A NEW summary declaring gated MUSTs must be enrolled in the same change;
  only the pre-existing backlog is grandfathered
- Coverage is monotonic. A requirement that had a positive and a negative test cannot be
  demoted to `{gap}` later: `check_coverage_ratchet` compares against HEAD and an
  annotation does not substitute for proof that already existed
- A requirement id of an enrolled RFC cannot be deleted from its summary
  (`check_retired_requirements`). Fix a misquoted requirement by editing its TEXT under the
  same id; deleting the line retires the obligation silently. The one exception is a row
  no sentence of the RFC states: after reading the whole RFC and moving its tags, retire it
  with a `Retired <YYYY-MM-DD>:` paragraph in `standards/rfc/corrections/<stem>.md` that names the id
  and the sections read (`standards/rfc/corrections/README.md`). The id is never allocated again

## Related

| Need | Use |
|------|-----|
| Check requirements are covered | `./le rfc check` |
| Regenerate the requirement ledger | `./le rfc update` → `ai/RFC-REQUIREMENTS.md` and `standards/rfc/requirements/` |
| Read one RFC's requirement → test rows | Read `standards/rfc/requirements/<stem>.md` after `./le rfc update` |
| Re-audit that tests still enforce letter and spirit | `/ze-rfc-audit <rfc>` |
| Public per-RFC row | Declare its place and area in the summary's `## Meta` `Support` and `Support area` rows. Its Proof, Evidence and Unmet cells are derived: `./le rfc tree` prints the coverage figures and `./le rfc update` renders the whole row into `docs/features/rfc-status.md`. An unmet obligation is disclosed only as an annotated requirement row (`{gap}`, `{partial}`, `{linux-limit}`) |

## Done when

Done when `standards/rfc/short/<stem>.md` gives every requirement with a unique id and its verbatim quote, `./le rfc update` has rendered it, the step 7 checks hold, and before enrolment `./le rfc check` accepts its extraction sign-off.
