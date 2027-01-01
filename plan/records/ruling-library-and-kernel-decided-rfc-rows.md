# Ruling: 27 RFC proofs stay on a whole-function break

- **Date:** 2026-12-30
- **Owner:** Thomas Mangin
- **Context:** `spec-rfc-evidence-strength-2-revert-upgrade-burndown` replaced the proofs that disable a whole function with proofs that break one line. 27 records on Go unit tests had no such one-line break. For 26 of them a library or the Linux kernel decides the outcome. For the last one, two checks in Ze refuse the same value.
- **Source:** the transcript of session `7ac6227b-0a8b-4039-926e-a224b10d7773`: the table at 2026-12-30T11:21:17Z, the question at 11:26:16Z and the answer recorded at 11:26:21Z. The transcript is not in this repository.

## The question

The session showed him a table of 26 records, one per line. Each line named the
requirement, the test, the layer that decides the outcome, why no break of Ze's code is honest,
and a suggested ruling: mark the requirement `{lower-layer}`. Three lines also named an
alternative (`RFC6891-7-4`, `RFC5280-4.1.2.2-3`, `RFC4303-2.1-2`).

Under the table stood a note on `RFC7950-8.1-2` negative with two choices: keep
both checks and accept that the record stays on `revert`, or rewrite the test
against a rule that only one check holds.

He then wrote "do the follow up". The session asked, as a question that takes
several answers: "Which of the three follow-ups would you like me to do?"

## Decision

He chose two of the three options. The one that matters here reads:

> "Apply {lower-layer} / D-4 rulings for the 26-row table (24 library/stdlib + 2 OSPF XFRM) and RFC7950-8.1-2 negative"

This is the label of an option he chose. The session wrote it. It is not a
sentence of his own.

Agents can type into such a session too, so the transcript alone does not prove
who answered. "do the follow up" is at 11:25:40Z, and the answer completes at
11:26:52Z. On 2027-01-01 the main session checked the agents that could have
typed it. The coordinating session, `15e59d46-22db-48af-a6f9-00f2a6878b08`, made
no tool call between 11:23:56Z and 11:26:51Z. No other Antigravity or Claude Code
transcript of this project shows input sent to that session's terminal in that
time.

## The 27 records

| Requirement | Polarity | Records | What decides the outcome |
|-------------|----------|---------|--------------------------|
| RFC6891-7-4 | positive | 1 | `miekg/dns` |
| RFC7858-3.4-5 | positive | 2 | `miekg/dns` |
| RFC5280-4.1.2.2-3 | positive | 1 | Go `crypto/rand` and `crypto/x509` |
| RFC5216-2.4-3 | positive | 1 | Go `crypto/tls` |
| RFC9190-2.1-2 | positive | 1 | Go `crypto/tls` |
| RFC9190-2.1-3 | positive | 1 | Go `crypto/tls` |
| RFC9190-2.1-4 | positive | 1 | Go `crypto/tls` |
| RFC9190-2.1-6 | positive | 1 | Go `crypto/tls` |
| RFC9190-2.1.2-2 | positive | 1 | Go `crypto/tls` |
| RFC9190-2.1.2-3 | positive | 2 | Go `crypto/tls` |
| RFC9190-2.1.2-4 | positive | 1 | Go `crypto/tls` |
| RFC9190-2.1.3-2 | positive | 1 | Go `crypto/tls` |
| RFC9190-2.1.3-2 | negative | 1 | Go `crypto/tls` |
| RFC9190-2.4-2 | positive | 1 | Go `crypto/tls` |
| RFC9190-5.10-1 | positive | 5 | Go `crypto/tls` |
| RFC9190-5.10-1 | negative | 3 | Go `crypto/tls` |
| RFC4302-3.4.2-1 | positive | 1 | Linux `net/xfrm` |
| RFC4303-2.1-2 | negative | 1 | Linux `net/xfrm` |
| RFC7950-8.1-2 | negative | 1 | Ze, in two checks: `validateTransition` and `validateStagedTree` |

## What the sessions read from it

These points are readings, not his words.

- The 26 records sit on 16 requirement rows. Those 16 rows are marked
  `{lower-layer}`, and the records stay on `revert`.
- The label does not say which of the two choices for `RFC7950-8.1-2` he meant.
  The session read it as accepting that the record stays on `revert`, and did
  not rewrite the test.
- For these `rfc9190` rows the answer replaces an earlier statement in the
  Enrolment reason of `standards/rfc/short/rfc9190.md`: that his ruling of
  2026-08-01 closed the annotation route for that document.
- `RFC9190-5.10-1` and `RFC9190-2.1.3-2` also have parts that Ze's own code
  enforces. Those parts keep their one-line breaks. The answer covers only the
  records listed here.

## What was tried on RFC7950-8.1-2

The test is `TestRFC7950WebCommitRefusesAConstraintViolation`.

- It stayed green with `validateTransition` skipped, because `validateStagedTree`
  then refuses the value.
- It stayed green with `InternalPluginNameValidator` disabled, because
  `parseSingleEndpointConfig` refuses the same value.
- On 2027-01-01 a recording with both checks broken together was refused. In the
  unbroken run the first check refuses the edit, so the test never executes
  `validateStagedTree`, and the recorder accepts no break in code that the test
  does not execute.
