# RFC summary review

Thomas's order, 2026-12-22: review the RFC summaries in `standards/rfc/short/`
and correct what is wrong. There are 242 RFCs and 9 Internet-Drafts. The gates
check the requirement rows and nothing checks the prose around them. Commit
after each batch, only that batch's files, and do not push.

Order: the summaries with `| Support | bgp-core |`, then the other profiles in
the order `./le rfc next` favours, then the drafts.

## RESUME HERE

State on 2026-12-22: no summary has been reviewed or changed. The session that
wrote this file was started outside the repository, so it had no `ze-read` or
`ze-work` agent, and it handed the work over before the first review.

1. Read `ai/doors/system.md`, `ai/rules/rfc-compliance.md`,
   `ai/rules/rfc-conformance.md`, `ai/skills/ze-rfc.md`,
   `ai/skills/ze-rfc-audit.md`, `docs/contributing/rfc-conformance-gates.md`,
   and `ai/META-DECISIONS-SITUATIONAL.md`, "Protocol and RFC scope". Before each
   protocol, read its subsystem README and primary design page.
2. Review the first five: RFC 2545, 2918, 4486, 5492 and 8212, one `ze-read`
   agent each, all sent in one message. Each prompt names the RFC and points at
   "Reviewer brief" below.
3. Check each finding at its source, have `ze-work` agents apply the accepted
   ones, refresh the proof and audit records the changes stale, run the checks
   under a Mac token, fill in "Progress", and commit the batch.
4. Report to Thomas: how many statements were wrong, which kinds, and whether
   any showed a real defect in Ze.
5. Continue with the next batch without waiting, unless he says otherwise.

One finding to confirm in RFC 2918: the Validation table and the first row of
the Error Handling table make the ignore depend on the families the PEER
advertised. Section 4, as quoted in row RFC2918-4-2, makes it depend on the
families this speaker advertised.

## Standing limits

- Reviewers are `ze-read` agents and editors are `ze-work` agents, both with
  model `opus`. The main session checks each finding at its source before it
  accepts it.
- Agents run no test, build or `./le rfc check`. The main session runs them one
  at a time, holding a Mac token (`ai/owner/tokens.md`).
- No advisor tool, no worktree, no `./le verify`.
- Run `git status --short standards` before each batch, and leave alone a file
  another session is changing. The files of RFC 6286 belong to the "teraplane"
  session until it commits.
- Never renumber or reuse a requirement id. A changed row, tag or claim
  refreshes its proof and audit record in the same commit. An audit verdict
  comes from an agent that did not write the change.
- When the summary is right and Ze is wrong, the summary keeps the RFC's
  requirement. A small defect is fixed with its test. A big one gets one
  `plan/journal/` row owned by the spec that will fix it.

## Reviewer brief

Each reviewer reads this section, and its prompt names the RFC.

Read `ai/rules/rfc-compliance.md`, `ai/rules/rfc-conformance.md`,
`ai/skills/ze-rfc.md`, `ai/skills/ze-rfc-audit.md`, the subsystem `README.md`
and its primary design page. Consult the matching sections of
`docs/contributing/rfc-conformance-gates.md` when judging an annotation.
Then check every statement in the summary, the prose included:

1. Against the RFC text in `standards/rfc/full/` (drafts: `standards/rfc/drafts/`),
   never from memory: quotes, section numbers, field sizes, diagrams, constants
   and levels. Check the errata at `https://www.rfc-editor.org/errata/rfc<number>`
   and every RFC that updates or replaces it (`standards/rfc/graph.tsv`).
2. For missing obligations, including lowercase and plain wording that a keyword
   search misses.
3. What it says Ze does, against the function that does it: the real default,
   and whether each named function, file and setting exists. A line number
   becomes a function name.
4. What it says about BIRD, FRR or another implementation, against its source.
   FRR 10.5.3 is `~/Code/github.com/FRRouting/frr`. BIRD is
   `~/Code/gitlab.nic.cz/labs/bird`: its working tree is 2.19.0, and
   BIRD 3.2.1 is read with `git show v3.2:<path>`. The interop lab builds
   BIRD 3.4.0, which that clone does not hold. Name the function and version. A claim that cannot be confirmed is removed.
5. Every named test: it exists, and it proves what the summary says under the
   configuration the summary names.
6. Each annotation: whether its reason is still true.
7. The Meta table, above all `Support area`, which is published and must claim
   no more than the evidence supports.
8. Agreement with itself and with its files under `standards/rfc/extraction/`,
   `standards/rfc/audit/`, `standards/rfc/corrections/` and
   `standards/rfc/discrimination/`.

Report one entry per wrong statement: the statement quoted, where it is, the
kind (rfc-text, missing-obligation, ze-behaviour, other-implementation, test,
annotation, meta, self-contradiction, stale-reference), the evidence (an RFC
sentence with its section, or a file and function with the deciding line
quoted), and the exact corrected text. Mark each `confirmed` or `unsure`, and
say what would settle an unsure one. Report no style preference. List
separately each place where the summary is right and Ze is wrong, with the
input that shows it. End with what was checked and found right, in a few lines,
and what could not be checked. Finding nothing wrong is a valid result.

## Progress

| File | Reviewed | Result |
|------|----------|--------|

## Remaining

Everything not in the table above.
