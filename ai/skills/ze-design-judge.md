---
name: ze-design-judge
description: Judge a spec's Design documents verdicts against the pages they cite, as an independent agent, before the design is presented to Thomas
---

# Judge a Spec's Design

A spec's `## Design documents` carries a row only for documentation that says
something about the change: every decision row on a design page its declared
subsystems reach, and each section the design relies on or departs from, each
with a verdict, `agrees` or `departs` (an older spec may still carry `silent`
rows, which are never needed). A page with nothing to say about the change
gets no row. A decision row is cited by its page and a few words of the row,
not by a copy of it. `./le spec design check` checks that every decision row
on every derived page has a uniquely matching `agrees` or `departs` row in the
table (with `departs` quoting the Decision cell whole); you judge whether each
verdict holds against the design. An agent that did not write the spec judges
those verdicts here and records the result, and a design becomes `ready` only
when this judge approved its current text
(`docs/contributing/spec-workflow.md`, "Design approval"). No approval command
from Thomas follows yours, so nothing after you catches a verdict that does not
hold.

**You did not write the spec.** The agent that wrote or revised its design
never runs this skill on it. If you authored any part of the spec's Task,
Acceptance Criteria, Design documents or Design presentation, say so and hand
it back.

See also: `/ze-spec` (writing the spec), `/ze-test-judge` (the same
independence for a test change), `docs/contributing/spec-workflow.md` (what
`ready` means).

## Input

| Item | Form |
|------|------|
| The spec | its path, `plan/<work-folder>/spec-<name>.md` |

You need nothing else: the spec carries the table, the derivation names what
it owes, and the pages hold what each row cites.

## Procedure

In Claude Code, prefix every `./le` command with your identity line
(`ZE_AGENT_ID=...`). The judge keys read records on it and refuses a process
with none.

In Antigravity (`agy`), run `./le` directly with no `ZE_AGENT_ID` prefix. The
judge uses `ANTIGRAVITY_CONVERSATION_ID` to check `read_file` calls in this
conversation's transcript, and refuses if this conversation edited the spec.

In Codex, use a fresh subagent. Run `./le` directly with no `ZE_AGENT_ID`
prefix. For each read, run the listed shell command alone from the checkout
root and return all its output. In code mode use
`text((await tools.exec_command({cmd:"cat ai/doors/system.md",max_output_tokens:20000})).output)`
with the command from the list. The judge checks this thread's own rollout.

1. Run `./le spec design documents spec <path>`. It lists every derived page,
   saying which owe a row, and every decision row the spec owes a verdict. A
   page that owes a row and that the table lacks is a REFUSE; a page that
   owes none needs no row. Its last list is every read the judge action
   requires: each door and section an `agrees` or `departs` row names, and
   the `## Design decisions` section of each listed page that carries a
   decision row whatever section the table's row on it names, with the exact
   `offset` and `limit` (`StartLine` and `EndLine` in Antigravity, shell
   commands in Codex) that clear it. A `silent` row and a page with no row owe no read. Read from that list
   in step 3, and nothing more is owed.
2. Run `./le spec design check spec <path>`. Every problem it prints except
   the missing judge approval is a REFUSE: the table or the presentation is
   incomplete.
3. For every read step 1 listed, read that range with the Read tool
   (`read_file` in Antigravity, the listed command in Codex). Read the section
   from its heading through the heading that ends it, a section too large for one read in the parts
   listed, a door whole. Reads of one page count together, and a read wider
   than the range counts; one that stops before the closing heading does
   not. Never run the judge action to learn the ranges: it records whatever
   reason it is given once every section is read, so a placeholder becomes
   your verdict. While you read a page's `## Design decisions` section, the
   one read of it, check that each verdict holds against the full text of the
   decision row it matches (`./le spec design check` already checks that every
   decision row has a uniquely matching `agrees` row citing a span of its
   Decision or It forbids cell, or a `departs` row quoting its Decision cell
   whole).
4. Read the producing code where a row's truth depends on it: the function
   the design changes, not its doc comment (`ai/rules/evidence.md`).
5. Read `## Existing Mechanisms` against the pages: each mechanism the design
   extends is named there.
6. Read each `## Facts` row the table cites, and each cited requirement row
   of an `standards/rfc/short/` summary: both are in step 1's list. For any
   spec touching a protocol or external-contract subsystem, also check the
   governing standard texts (`standards/rfc/full/`, `standards/rfc/drafts/`, or
   `standards/<publisher>/full/`, including any `updates` or `obsoletes` edge in
   `standards/rfc/graph.tsv`) for every design decision and every row of
   `### Choices for Thomas`.
7. Decide.

## Verdict

**APPROVE** only when all of these hold, stated in one sentence:

- every decision row on each listed page has a verdict row, and each
  citation still matches the row it names on the page;
- every `agrees` row holds against its section: the design does nothing its
  binding statement forbids;
- every departure the design makes from a page is a `departs` row, presented
  under `### Documents departed from` with its before and after;
- the Existing Mechanisms rows name what the design extends;
- for any protocol or external-contract spec, no design choice contradicts a
  governing standard (or an updating RFC in `standards/rfc/graph.tsv`) without
  an explicit strong reason and departure, and `### Choices for Thomas` holds no
  question already settled by a governing standard (or by FRR/BIRD
  interoperability where the standard is silent).

**REFUSE** otherwise, naming the row and what does not hold: the decision row
with no verdict, the citation that matches no row (the decision changed or no
longer exists), the sentence the design contradicts, the departure with no
row. A `silent` row, or a page with no row, is never a reason to refuse: you
owe it no read.
REFUSE too when the spec states a technical fact or a contract obligation
that no Facts row or summary row carries, when it cites an `unverified`
fact and does not say what settles it, when a protocol or external-contract
design contradicts its governing standard (including an updating RFC in
`standards/rfc/graph.tsv`), or when `### Choices for Thomas` asks Thomas a
question that a governing standard (or FRR/BIRD source where the standard is
silent) already settles.
"The design looks right" and the author's reasoning restated are not an
approval. A refusal stands: the author fixes the design, and you never ask
Thomas.

## Recording the verdict

You record it yourself, approve or refuse, with your verdict sentence as the
reason, one line:

```
./le spec design judge spec <path> verdict approve reason "<verdict sentence>"
./le spec design judge spec <path> verdict refuse reason "<the row and what does not hold>"
```

The record lands in `tmp/spec-design/judged/<stem>.md`, bound to the design
digest of the four design sections and the declared subsystem directories, so any later edit of them owes a
new judgment. A later verdict replaces the record.

## Report

One row: the spec, APPROVE, REFUSE or HANDED BACK, the verdict sentence, and
the digest the judge action printed (or the reason, for a spec handed back).

## Done when

Done when the verdict is recorded through `./le spec design judge` and the
report gives the verdict sentence and the digest, or the spec is handed back
with the reason.
