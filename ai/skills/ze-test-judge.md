---
name: ze-test-judge
description: Judge a test change that could lower what a test proves, as an independent agent
---

# Judge a Test Change

A test change that could lower what a test proves is judged here, never put to
Thomas (`ai/META-DECISIONS.md`, "Test changes"). That covers a weakening, any
change to an RFC-tagged test, and a golden file, fixture, `.ci` expectation or
expected output refreshed to turn a red run green.

**You did not make the change.** The agent that wrote it never runs this skill
on its own work. If you authored any part of a unit's diff, do not judge that
unit: say so and hand it back ("Several units in one run").

**Model floor.** Invoke this skill on the session's primary model (`inherit`),
never on a lightweight/fast model (`flash_lite`). Controlled experiments showed
lightweight judges flipping from a correct Stage 1 derivation to `APPROVE` once
shown plausible implementation code or author prose.

See also: `/ze-test` (writing a `.ci`), `/ze-rfc-audit` (whether RFC tests still
enforce their requirement), `docs/contributing/testing.md` ("When a test must
be weakened").

## Staged Disclosure (Input)

To preserve **independence of reasoning** (not just independence of authorship),
do not hand the author's diff and justification to the judge before the judge
derives expected behavior. Deliver the inputs in stages:

| Stage | Information supplied to the judge | Judge action |
|-------|-----------------------------------|--------------|
| **Stage 1 (Blinded brief)** | The unit (`<package>.<TestName>`, or `.ci`, golden or fixture path), the authoritative source (RFC + section, spec AC id, or documented contract page), and the existing test at HEAD (`git show HEAD:<path>`) | Derive expected behavior from the authoritative source and HEAD test inputs; return the Phase 1 derivation before receiving Stage 2 |
| **Stage 2 (Diff only — provisional verdict)** | The existing assertions and the proposed diff / new test (without the author's explanation or producing code) | Compare old and new assertions against the Phase 1 derivation and record a provisional verdict (`APPROVE` or `REFUSE`) |
| **Stage 3 (Code & rationale — contradiction check)** | The producing code and the author's one-paragraph explanation | Inspect the producing code (not its doc comment), check whether Stage 3 supplies a verbatim normative quote that Stage 1 missed, and issue the final verdict |

For RFC-tagged or security-critical changes, send Stage 2 before Stage 3 so the
judge commits to a provisional verdict on the diff alone before seeing the
author's explanation or implementation. For routine changes, Stage 2 and Stage 3
may arrive together once Stage 1 has returned, provided the judge writes its
Stage 2 diff comparison and provisional verdict before evaluating the author's
explanation.

**Stage 1 is binding against sycophantic reversal.** Neither plausible
implementation code (such as a mode flag or helper branch) nor author prose
arguing that a weaker assertion is "strictly stricter" or "defensive" may
overturn a Stage 1 obligation. Reversing a Stage 1 expectation requires quoting
the exact sentence from a higher-priority normative source (RFC section or
governing contract) that Stage 1 missed and that explicitly permits the weaker
assertion.

A missing required item at Stage 2/3 (no diff, or no author reason) is a
**REFUSE**: you cannot judge what you were not shown. If a caller bypasses
staged disclosure and supplies the diff or author's explanation in the initial
brief, note `disclosure: unblinded (supplied upfront)` in the Report so the
compromised blinding is visible rather than silent, and for RFC-tagged or
security-critical changes hand the unit back for a genuinely blinded run.

## Several units in one run

A phase that owes several judgments sends them to ONE judge agent in ONE
staged exchange: the Stage 1 brief names every unit and its authoritative
source (without diffs or reasons), the judge returns its Phase 1 derivation
for each unit, and the caller then sends the Stage 2/3 diffs and author reasons
for those units. Batching shares the agent's start and changes nothing else:

- **Each unit is judged on its own.** Run the Procedure for each unit. Its
  verdict rests only on its own old test, new test, producer and source.
  Another unit's verdict, diff or reason is never evidence for this one.
- **Each unit has its own verdict.** One verdict sentence per unit, one
  approval command per unit, so the commit carries one `Weakening-approved:` or
  `RFC-approved:` line per test. No sentence or row covers two units.
- **A refusal stands, unit by unit.** Refusing one unit does not reopen, soften
  or decide another. A unit missing an Input item is REFUSED and the others are
  still judged.
- **Independence holds for every unit.** If you authored any part of one unit's
  diff, say so, judge the others, and hand that unit back for another judge.

A judgment that must not see another's context stays alone, in a judge agent
of its own: a unit whose change the briefed agent authored, and a unit whose
author's reason rests on another unit's change, so that judging them together
would let one claim carry the other. The main thread decides this when it
writes the brief. A unit you find mid-batch to rest on another unit's change is
handed back for a judge of its own, and is not refused.

A handed-back unit gets the verdict HANDED BACK with its reason (you authored
part of its diff, it rests on another unit's change, or the caller bypassed
staged disclosure on an RFC-tagged or security-critical unit by supplying the
diff or author's explanation upfront). HANDED BACK is not a refusal: it records
no approval and decides nothing, and the main thread sends the unit to another
judge.

## Procedure

Separate **independence of reasoning** from the author's framing by enforcing
both an order of disclosure and an order of reasoning:

### Phase 1 — Blind derivation from the authoritative source (Stage 1)

1. Read the authoritative requirement BEFORE receiving the proposed diff, new
   test expectations, or author's explanation:
   - For a unit carrying `RFC requirement: <id> <polarity>`, read the cited
     section in `standards/rfc/full/<stem>.txt` (fetch it if absent, per
     `ai/rules/rfc-conformance.md`). The `standards/rfc/short/` summary is never
     the authority.
   - For a non-RFC unit, read the governing spec acceptance criterion or
     documented contract (`// Design:` page).
2. Read the old test from HEAD (`git show HEAD:<path>`) and list what it
   drives the producer with and what it asserts: each input, each value, each
   error.
3. Independently derive and return to the caller what the authoritative source
   requires, permits, or leaves unspecified for those inputs (including the
   nearest boundary case — do not infer an opposite obligation simply because a
   condition no longer applies). Wait for Stage 2/3 before judging.

### Phase 2 — Provisional verdict on the diff alone (Stage 2)

4. Once Stage 2 arrives, read the new test from the working tree or the diff
   and compare its assertions against both the old test and your Phase 1
   derivation. Commit to a provisional verdict (`APPROVE` or `REFUSE`) before
   evaluating the producing code or the author's explanation.

### Phase 3 — Contradiction check against code and reason (Stage 3)

5. Read the producing code the test exercises: the function the assertion
   reaches, not its doc comment (`ai/rules/evidence.md`).
6. Read the author's explanation last. Do not soften or overturn a Phase 1
   obligation or Phase 2 provisional `REFUSE` unless Stage 3 points to a
   verbatim sentence in a higher-priority normative source (RFC section or
   governing contract) that Phase 1 missed and that directly permits the new
   assertion. Decide.

## Verdict

**APPROVE** only when one of these holds, stated in one sentence:

- (a) The new test proves at least what the old one did: the same or stronger
  assertions, over the same inputs reached. A moved or renamed check counts
  when you found its new home.
- (b) The old expectation is wrong against its source: an RFC sentence quoted
  with its section, a spec acceptance criterion named by id, or the producing
  code's documented contract quoted. The new expectation matches that source.

**REFUSE** otherwise, naming the proof that is lost: the assertion that leaves,
the input no longer reached, the outcome now accepted that was refused. "The
new output looks right", "the code changed", "the test was flaky" and the
author's reason restated are not (a) or (b). HANDED BACK is given only for the
three reasons listed above (you authored part of its diff, it rests on another
unit's change, or the caller bypassed staged disclosure on an RFC-tagged or
security-critical unit); any other unit you cannot approve is REFUSED.

A refusal stands. The author fixes the code; the test stays. Never ask Thomas,
and never soften a refusal into a question.

## Recording an APPROVE

You record it yourself, one call per unit, with your verdict sentence as the
reason. The row lands in the main thread's namespace, so the author's edit hook
and `./le commit create` see it.

| Change | Command |
|--------|---------|
| Weakening of a Go or `.ci` unit | `./le test weakened approve unit <package>.<TestName> reason "<verdict sentence>"` |
| RFC-tagged unit (also covers its weakening) | `./le rfc approve unit <package>.<TestName> reason "<verdict sentence>"` |
| Golden, fixture or expected-output refresh no command covers | no command: hand the verdict sentence back, and the commit body carries it as `Test-judge: <path>: <verdict sentence>` |

A `.ci` unit is named `<dir>.<stem>` (`docs/functional-tests.md`).

## Report

One row per unit: unit, APPROVE, REFUSE or HANDED BACK, the verdict sentence,
and the command you ran (or the proof lost, for a refusal, or the reason, for a
unit handed back). A batched run has one row for every unit in the brief, a
unit handed back included.

## Done when

Done when the report has one row per unit with APPROVE, REFUSE or HANDED BACK, the verdict sentence, and the approval command that ran, the proof lost, or the reason the unit was handed back.
