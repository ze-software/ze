---
name: ze-rfc-audit
description: Audit that RFC tests still enforce the letter and spirit of their requirement
---

# RFC Requirement Audit

`./le rfc check` proves a **link** exists: this requirement has a positive test and a
negative test (a `{lower-layer}` row needs the positive one alone). It cannot read either. A test can be tagged, green, and still not enforce
what the RFC says.

This skill is the other half. Read the requirement, read the tests, and judge whether the
tests would **fail if the implementation stopped complying**. That question is the whole
audit; everything below serves it.

## Who runs this

Run this skill on the session's primary model (`inherit`), never on a
lightweight/fast model (`flash_lite`), which is vulnerable to rationalizing
away RFC obligations when shown plausible implementation code.

Instruction 5 (`./le rfc check`) and `./le rfc discriminate` are heavy, so
they run in the main thread (`ai/rules/commands.md`). An agent running this
skill does instructions 1 to 4, `./le rfc audit-stamp` and `./le rfc reseal`
included, and hands the heavy lines back as owed commands: each exact line,
what it proves and the result it expects.

## Instructions

1. Use ULTRATHINK. This is judgement, not pattern-matching.
2. **Phase 1 — Blind derivation from the RFC itself (before opening Ze's summary, tests, or code):**
   - READ `standards/rfc/full/$ARGUMENTS.txt` FIRST — **the RFC itself**. Do NOT read
     `standards/rfc/short/$ARGUMENTS.md` before deriving your own reading of the relevant RFC
     sections: Ze's short summary already encodes implementation choices (for example, which
     notifications Ze sends or which permitted alternative Ze chose), and reading it first
     anchors the audit on Ze's interpretation. RFC 7606's own summary once said an UPDATE
     with no reachable NLRI must session-reset, dropping the RFC's "other than
     MP_UNREACH_NLRI" clause — which made it demand a reset on every End-of-RIB.
   - Before reading `standards/rfc/short/$ARGUMENTS.md`, any tagged test, implementation, or
     author comment, write down in your working notes for each normative obligation in scope:
     (a) the exact normative rule from the RFC text,
     (b) the positive input and observable outcome that MUST hold,
     (c) the nearest boundary case and what the governing specification requires, permits, or
         leaves unspecified for that case (do not infer an opposite obligation simply because
         the original condition no longer applies), and
     (d) any edge clause or interaction that a naive test could miss.
     This preserves independence of reasoning so neither Ze's summary nor an author's
     misreading can anchor your audit, and also surfaces normative requirements missing
     entirely from the summary.
3. **Phase 2 — Comparison against Ze's summary, tests, and implementation:**
   - Now READ `standards/rfc/short/$ARGUMENTS.md` — compare the extracted requirement rows
     against your Phase 1 obligations, noting any missing requirement, dropped clause, or
     distorted summary text.
   - READ `standards/rfc/requirements/$ARGUMENTS.md` with a SHELL command, `cat` or `grep`. That file is
     derived and untracked, and naming its path in a shell command is what rebuilds it from the
     tree first (`preMaterializeDerived`, `internal/le/hookruntime/bash.go`). No regeneration
     step is owed, and nothing here belongs in a commit. See "The ledger is DERIVED, never
     committed" in `ai/skills/ze-rfc.md`.
   - For EACH gated requirement, open every tagged test and compare it against your Phase 1
     blind expectations using the four questions below. Note every discrepancy where the test
     follows the implementation rather than your RFC-derived expectation. Do not soften or
     reverse a Phase 1 RFC obligation because Ze's summary, implementation code, or comments
     argue for a different behavior unless the RFC text itself explicitly permits it (quote the
     clause).
4. WRITE each new verdict to a pending file OUTSIDE `standards/rfc/audit/` (this session's scratch),
   then run `./le rfc audit-stamp stem $ARGUMENTS from <pending file>`. It computes the
   fingerprints and writes each verdict to `standards/rfc/audit/$ARGUMENTS/<requirement-id>.json`. A verdict you
   re-made over a requirement that already has one goes in its own pending file, stamped with
   `mode rejudge` (see "Re-judging a recorded verdict").
5. Run `./le rfc check`.

## The judgement

For each requirement, answer four questions in order. A `no` at any point is a finding.

| # | Question | Why it catches something |
|---|----------|--------------------------|
| 1 | Does the test assert what the RFC **says**, or what the code **does**? | These diverge silently. `TestSessionRFC7606TreatAsWithdrawSuppressesCallback` asserted "the callback must not fire" while §2 requires the routes be *withdrawn*. Test and code encoded the same misreading, so neither could catch the bug: suppression left a re-announced prefix installed and stale for as long as the test stayed green. |
| 2 | Would the test **fail** if the implementation stopped complying? | A test that cannot fail is not evidence. `require.GreaterOrEqual(action, TreatAsWithdraw)` also passes on `SessionReset` — the exact over-reaction RFC 7606 exists to eliminate — so ~100 such cases prove "did not crash", not "did the right thing". Assert the exact outcome. |
| 3 | Does the buffer **isolate** this rule? | If the input can trip a different rule first, the test proves nothing about this one. A zero-length COMMUNITY case whose trailing garbage causes a structural error passes for the wrong reason, and its own comment may admit it. |
| 4 | Does the test prove the **whole** requirement, or one clause? | "Malformed X ⇒ treat-as-withdraw **and** the Total Attribute Length locates the NLRI" is two obligations. Covering the first and tagging the line is a half-truth. |

Question 2 has a machine answer where one has been recorded. `./le rfc discriminate stem
<stem>` names the tags of that RFC that carry a discrimination record: a break of the
producing code under which the tagged unit was OBSERVED to go red, whose stored
fingerprints (`unit-sha` and `claim-sha`) `./le rfc check` verifies on every run without
re-running the break. A tag with a verified record has answered question 2 for
the break it names, and for nothing else. Questions 1, 3 and 4 stay yours, and so does
question 2 for every tag with no record, which is most of the corpus. Reading a record as
a verdict is the substitution this skill exists to prevent.

For `{partial}`, still read the whole sentence and judge every clause. All tags
refer only to Tested; every other obligation remains unmet or unproven.
Selectors locate source text, not semantic proof. Keep the full quote, id and
records. Never stamp enforced while partial stands. Adding, removing or
changing Tested, Gap, Producer or Reason makes the audit stale-requirement:
independent rejudgment is owed and mechanical reseal must refuse. Partial stays
in the findings/worklist and contributes zero whole-requirement credit.

Then the polarity pair:

- **positive** must show Ze doing what the clause requires, in the case the clause describes. For a clause about malformed input, that case is the malformed input.
- **negative** must be the nearest boundary case just outside *this* clause, asserting what the governing specification requires, permits, or leaves unspecified for that case (do not infer an opposite obligation simply because the original condition no longer applies), not a case of a neighbouring clause.
- Many older tags on clauses about malformed input use the two words the other way round. That alone is not a failed pair: note it, and judge what the tests check.
- If both tags point at the same assertion wearing two hats, that is one test, not a pair.

A `{lower-layer}` row owes no pair and no recorded break, because the kernel or a library
decides the behavior. Its positive test is the whole proof, so judge that test on these points
(`docs/contributing/rfc-conformance-gates.md`, "OS verified"): it reaches the behavior through
the Ze code the annotation names, it observes the behavior itself, and a test that expects
silence also shows that the path was alive. A missing negative is not a finding. A test that
fails one of these points is `weak`, and the row then stops counting as OS verified.

## Verdicts

Each verdict is its own file, `standards/rfc/audit/<stem>/<requirement-id>.json`, holding the
verdict object alone: the path names the RFC and the requirement, so two sessions judging
different requirements never edit the same file. `standards/rfc/audit/rfc7606/RFC7606-7.1-1.json`:

```json
{
  "verdict": "enforced",
  "note": "negative asserts the exact TreatAsWithdraw + AttrCode 1; positive pins all three valid ORIGIN values",
  "requirement_sha": "<from ./le rfc audit-stamp>",
  "tests": {"<path>::<TestFunc>": "<whole-file sha>"},
  "units": {"<path>::<TestFunc>": "<enclosing-func sha>"}
}
```

| Verdict | Meaning |
|---------|---------|
| `enforced` | The tests would fail if the code stopped complying. The only verdict that means "proven". Requires a non-empty `tests` map AND both polarities, or a `{single-polarity}` annotation, or a positive test on a `{lower-layer}` row. |
| `partial` | Tests enforce only the declared Tested scope; the whole requirement remains unmet. Requires a valid `{partial}` marker, both polarities, tests/units maps, the real gap-context Producer in code, and a current verified mutant/revert per distinct cover. The note quotes Tested and Gap and names Producer. Weak/wrong remain when the scoped assertions fail judgment. |
| `weak` | Tagged and green, but cannot fail on non-compliance (a floor assertion, a cascade-confounded buffer, a positive that proves only "no error"). **Report it. Do not leave it silently tagged.** |
| `wrong` | The test asserts something the RFC does not say. The requirement is not covered and the test is misinformation. |
| `unimplemented` | The tests are fine; the CODE does not do it. This is a `{gap}`, not a test gap. Requires a `code` map and a `{gap}`/`{not-applicable}` annotation. |
| `not-applicable` | No reachable code path can satisfy or violate the requirement — it binds a document's authors, another role, a layer Ze does not implement, or an optional feature Ze declined. Requires NO cited test (`tests` empty or omitted, either is the same state), a `no_code_path` reason in prose, and a `{not-applicable}` or `{feature-declined}` annotation on the checklist line. |

**The values are a closed enum and `./le rfc check` enforces it.** An unregistered
word is a parse error, not a novel verdict.

**`not-applicable` is not a shortcut past `enforced`.** It exists because an obligation on
*future specification authors* (RFC 7606 §8) can be neither satisfied nor violated by code that
runs. A test for it is therefore a contradiction. It costs two committed facts — the reason on
the record and the agreeing annotation — precisely so it stays more expensive than the honest
alternatives.

Judge the annotation against the RFC, the current producers, and the agreed capability
boundary. The scope rules are in `ai/rules/rfc-compliance.md`, and the exclusion kinds in `ai/rules/rfc-conformance.md`.

| Field | When | What it is |
|-------|------|-----------|
| `requirement_sha` | always | Requirement-aware audit hash: Text alone for non-partial rows; Text plus kind, Tested, Gap, Producer and full Reason for partial rows, normalized for whitespace |
| `tests` | one entry per tagged test, and empty or omitted on `not-applicable`, which cites none | `{key -> whole-file sha}` for each tagged test |
| `units` | one entry per `tests` entry, so empty or omitted whenever `tests` is | `{key -> enclosing-unit sha}`. The unit is one top-level Go function (doc comment through closing brace) or the whole file for a `.ci`, a `.et`, or a native interop evidence file |
| `code` | `unimplemented` or `partial` | `{key -> enclosing-unit sha}` of the producing boundary the note names; partial must include its annotation Producer |
| `no_code_path` | `not-applicable` | prose stating why no reachable path exists |
| `upgrade_reason` | changing a `weak`/`wrong`/`partial` verdict to `enforced` with no unit change | what you re-read and why the earlier judgement was wrong |

**The key names a SYMBOL, never a location.** `<path>::<FuncName>` for a Go function, and the
bare `<path>` when the whole file is the unit (a `.ci`, a `.et`, or a native interop evidence file). A second and later tag inside ONE function takes an
ordinal: `<path>::<FuncName>#2`, `#3`, in tag order. The retired `<path>:<line>` form is refused,
because no generator kept that line current and it rotted at the next edit above it.

**Never compute a key or a sha by hand: `./le rfc audit-stamp` computes them.** Write the
judgement in a pending file OUTSIDE `standards/rfc/audit/`: one object holding `rfc` and
`requirements`, keyed by requirement id, whose entries carry only `verdict`, `note`,
`no_code_path`, and a `code` map whose keys you name with their values left `""`. Then run
`./le rfc audit-stamp stem <stem> from <path>`. It fills `requirement_sha` from the row's text,
`tests` and `units` from the row's tags, and each `code` sha, and writes each verdict into its
own file, `standards/rfc/audit/<stem>/<requirement-id>.json`. A verdict's history is that file's git log.

Never write an unstamped verdict into `standards/rfc/audit/` itself. The load refuses a verdict with no
`requirement_sha`, and that load feeds `./le rfc check` and the shell hook of every session in
the checkout, so one half-written verdict stops them all.

The stamp refuses the whole file, naming each id and writing nothing, when an entry names an id
that already has a verdict, an id that is no row, a word outside the vocabulary, a field it
computes, `enforced` over a row no test tags, or `not-applicable` over a row a test tags. In
the default mode it never re-stamps a recorded verdict: that would declare a judgement fresh
that nobody re-made.
<!-- source: internal/le/rfc/audit_stamp.go -- auditStamp, stampRefusal -->

### Re-judging a recorded verdict

When you have re-read the tests of a requirement that already has a verdict, and your
judgement changed or the tests changed under it, write the new verdict in a pending file and
run `./le rfc audit-stamp stem <stem> from <path> mode rejudge`. Never delete the old entry by
hand and stamp again: the diff then shows a deleted finding, which the findings ratchet refuses.

- Every id in the file MUST already have a verdict. One id with none refuses the whole file.
  A first judgement is stamped without `mode rejudge`.
- Each entry rewrites that id's `standards/rfc/audit/<stem>/<id>.json` with fingerprints computed
  fresh. No other verdict file changes.
- `upgrade_reason` is accepted in this mode alone, on any `weak`, `wrong` or `partial`
  verdict raised to `enforced`. It is REQUIRED there when every tagged unit is byte-identical
  to the recorded one, and it is REFUSED on any move that is not such an upgrade. The stamp applies the same test as `./le rfc check`
  (`upgradeOverUnchangedUnits`), so it refuses at stamp time what the gate refuses at commit.
- The same refusals as the default mode apply to the vocabulary, the rows and the fields
  the command computes.
<!-- source: internal/le/rfc/audit_stamp.go -- rejudgeRefusal -->

## Recording a finding never fails the build

`weak` is green. `wrong` and `unimplemented` are green too, provided the RFC's row in
`docs/features/rfc-status.md` already admits the RFC is not fully met. A `partial`
finding is green only with its valid matching scope, both tagged polarities and
current producer-break records for every claim; it never means whole conformance.
The red falls on unsupported claims, not on honest disclosure.

What IS red: deleting a `weak`, `wrong` or `partial` verdict, upgrading one to `enforced` with nothing
changed, and removing any verdict that existed at HEAD. Audit coverage is monotonic per
requirement id, so a judgement that has been made cannot be un-made by erasing it. If you
believe a finding was wrong, re-judge it with `mode rejudge` and record `upgrade_reason`.

An `unimplemented` verdict records missing behavior that is owed work.
Record the explicit gap with its RFC source. First close testing gaps for implemented
capabilities and fix exposed defects. An absent requirement of an implemented RFC is owed work, never an owner question (`ai/META-DECISIONS.md`).

## Why the fingerprint exists

A verdict is a claim about two things that both change: the requirement's text and the
test's source. `./le rfc check` recomputes both shas and **fails** when either moved,
because a verdict that no longer describes what it judged is worse than no verdict — it is
a stale assurance wearing the badge of a fresh one.

That is what makes this durable rather than a one-time review that rots. A missing verdict
does not fail: the audit is sampled, the gate is total.

Biased to over-trigger on purpose. A false "stale" costs a re-read; a false "fresh" ships
a test that no longer enforces its requirement.

### Four states, and only one of them wants you

| State | What moved | What clears it |
|-------|-----------|----------------|
| `fresh` | nothing | — |
| `shifted` | the FILE around a tagged unit: a line shift, a sibling test, an import rewrite. The unit itself is byte-identical, so nothing was re-judged | `./le rfc reseal stem <rfc>`, then `./le rfc update`. **No re-reading is asked for** |
| `stale-unit` | the tagged unit itself, or a cited producer in a `code` map | `/ze-rfc-audit <rfc>` — read it again |
| `stale-requirement` | the checklist line's own text | `/ze-rfc-audit <rfc>` — every judgement under it is void |

`shifted` exists because six of the sixteen commits that have touched the RFC 7606 verdicts (then one `rfc7606.json`, now `standards/rfc/audit/rfc7606/`)
were hand re-stamps in which no verdict changed. Each one cost a human a mechanical proof and a
written note. And each one taught the reflex that re-stamping is what you do when this gate goes
red. That is the failure mode at fleet scale, so the class is now automated away.

Two commands write `standards/rfc/audit/`, and neither one judges anything. `./le rfc audit-stamp` adds
the verdicts an author has just judged, with their fingerprints. By default it refuses a
requirement that already has one; with `mode rejudge` it replaces the verdict a judge has
re-made, and refuses a requirement that has none. `./le rfc reseal` is the ONLY thing that
re-stamps a recorded verdict nobody re-judged.
`./le rfc check` is read-only, and `./le rfc update` writes the five DERIVED outputs
alone (`IndexUpdate`, `internal/le/rfc/write.go`): `ai/RFC-REQUIREMENTS.md`,
`standards/rfc/requirements/`, `standards/rfc/enrolled.txt`, `standards/rfc/not-enrolled.txt` and
`docs/features/rfc-status.md`. None of the five is tracked, so no run of it can put a byte
in a commit.

## Rules

- Read the RFC. The summary is under audit, not evidence.
- Do not change an expectation merely to match the implementation. If the assertion
  contradicts the RFC, obtain a `/ze-test-judge` approval for the correction from an
  agent that did not write it, and preserve the intended
  proof (`ai/rules/testing.md`).
- `weak` and `wrong` are the valuable outputs. A run that returns all `enforced` on first
  pass has probably not read anything.
- Judge the **annotations** too, not just the tests. `{single-polarity}`, `{gap}`,
  `{partial}` and `{not-applicable}` are arguments, and an unexamined argument is where a lie hides.
- Re-check an annotation's source and evidence rather than accepting its author's claim.
  Report implemented-tested, implemented-unverified, and unimplemented behavior separately.
  Full RFC support is the long-term goal, not an automatic audit acceptance criterion.
- An unmet obligation is disclosed only as an annotated requirement row (`{gap}`,
  `{partial}`, `{linux-limit}`). The public row is derived from those rows: its Unmet cell
  lists them, `./le rfc tree` prints its coverage figures and `./le rfc update`
  renders it into `docs/features/rfc-status.md`, where a hand edit is lost. The gate refuses an unmet row
  on an enrolled RFC that renders no public row, but only a reader can tell whether the
  annotation's reason says enough.

## Related

| Need | Use |
|------|-----|
| Does every MUST have its pair of tests? | `./le rfc check` |
| Requirement → test map for one RFC | `./le rfc update`, then read `standards/rfc/requirements/<stem>.md` |
| The backlog over every RFC | `./le rfc update` → `ai/RFC-REQUIREMENTS.md` |
| Which requirements are audited, proven, or carry a finding | the **Audit coverage** section of `ai/RFC-REQUIREMENTS.md` (derived, never hand-maintained) |
| Which tags carry a replayable proof that the test discriminates its claim | `./le rfc discriminate stem <stem>`, and the **Claim discrimination** section of `ai/RFC-REQUIREMENTS.md` |
| Record new verdicts | a pending file, then `./le rfc audit-stamp stem <stem> from <path>`, then `./le rfc update` |
| Replace a verdict you re-judged | a pending file, then `./le rfc audit-stamp stem <stem> from <path> mode rejudge`, then `./le rfc update` |
| Clear a `shifted` verdict | `./le rfc reseal stem <rfc>` (only the RFC named is written), then `./le rfc update` |
| Write or re-author a summary | `/ze-rfc <rfc>` |
| Public support claims | The `Support` rows of `standards/rfc/short/<stem>.md`; `./le rfc update` renders `docs/features/rfc-status.md` from them |

## Done when

Done when every gated requirement of the stem has a verdict that `./le rfc audit-stamp` wrote under `standards/rfc/audit/<stem>/`, and `./le rfc check` has run.
