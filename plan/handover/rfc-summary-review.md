# RFC summary review

Thomas's order, 2026-12-22: review the RFC summaries in `standards/rfc/short/`
and correct what is wrong. There are 242 RFCs and 9 Internet-Drafts. The gates
check the requirement rows and nothing checks the prose around them. Commit
after each batch, only that batch's files, and do not push.

Order: the summaries with `| Support | bgp-core |`, then the other profiles in
the order `./le rfc next` favours, then the drafts.

## RESUME HERE

State on 2026-12-22, afternoon: every `bgp-core` summary is reviewed and
corrected in the working tree, except RFC 6286, which the "teraplane" session
owns. Thomas has the report on the first five. Only `ab33bfd5e7` is committed.
Everything else is uncommitted, and no test, lint, record, stamp or
`./le rfc check` has run on it.

The working list is `tmp/session/rfc-review-20261222/scratch/owed.md`, with one
section per finished agent. The full reports are in `reports/` beside it: they
hold the exact commands, judge texts and record lines. The commit namespace is
`330b9ad5`, and the approvals are in `tmp/commit-rfc-approved-330b9ad5.md` and
`tmp/commit-weakening-approved-330b9ad5.md`.

1. Get a Mac token (`ai/owner/tokens.md`), then run the owed tests and lint one
   package at a time: first `internal/core/rib/locrib`,
   `internal/component/sysrib` and `internal/component/bgp/plugins/rib`, then
   the reactor, `message`, `wireu`, `capability` and `attribute`.
2. Have a judge compare the applied test texts with the approved ones.
3. Take the owed records and audit stamps, then `./le rfc update`,
   `./le rfc check` and `./le doc check all`.
4. Commit in coherent pieces, without a push. The aggregate fix waits for
   Thomas's answer (below). `routerefresh_test.go` moves in a commit of its own
   before its tags change.
5. Write the journal rows owed (the list is in `owed.md`), each owned by a spec.
6. Continue with the next profiles in the order `./le rfc next` favours. The
   reviews of RFC 1661, 1570, 4638, 2385, 5082 and 5925 were started.

Two questions to Thomas are open: whether the aggregate fix stays as it is under
the clean-room rule, and whether the edit hook may let through a YANG change
that touches only description or help text.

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
   configuration the summary names. Compare its `RFC requirement:` comment with
   what the test asserts: a comment that claims more is a finding.
6. Each annotation: whether its reason is true in every case it covers.
7. The Meta table, above all `Support area`, which is published and must claim
   no more than the evidence supports.
8. Agreement with itself and with its files under `standards/rfc/extraction/`,
   `standards/rfc/audit/`, `standards/rfc/corrections/` and
   `standards/rfc/discrimination/`.
9. For each mistake found: whether `docs/` or a code comment repeats it. Watch
   for a statement true in one situation and written as always true, and for an
   obligation credited to the wrong RFC. The review of RFC 6286 on 2026-12-22,
   which led to this work, found both.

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
| rfc2545, rfc2918, rfc4486, rfc5492, rfc8212 | 2026-12-22 | 56 wrong statements, corrected. Ze: three small defects fixed in the reactor, three larger gaps journalled with an owning spec |
| rfc6608, rfc7313, rfc7607, rfc9687, rfc9774 | 2026-12-22 | About 53 wrong statements, corrected. Ze: aggregate route forwards instead of discarding, enhanced refresh gaps, send hold time basis, AS 0 from a plugin |
| rfc9072, rfc7911, rfc7311, rfc8950, rfc5549 | 2026-12-22 | Corrected. Ze: ADD-PATH, AIGP maximum metric and extended next hop fixes. Three AIGP recommendations are not met |
| rfc4271, rfc4760, rfc6793, rfc7606, rfc8654 | 2026-12-22 | Corrected; rfc4271 gained 49 rows. Ze: an UPDATE that cannot be sent withdraws the old route, keepalives start in OpenConfirm, multicast prefixes are ignored, a next hop that resolves through itself is logged. Still open: an export filter that cannot run leaves the old route with the peer |

Decision to take once: "each requirement row cites its producer" in the
`Implementation reason` row is false in about 150 summaries. It is corrected
one summary at a time until then.

Blocked: the edit hook refuses these help-text corrections until every page that
cites the YANG module has been read (43 pages for `ze-bgp-conf.yang`, 14 for
`ze-types.yang`). None of them is applied. The first three are in the
send-hold-time leaves:

| Module | Old | New |
|--------|-----|-----|
| `ze-types.yang` | `twice the receive hold time` | `twice the negotiated hold time` |
| `ze-bgp-conf.yang` help | `max(480, 2x receive-hold-time)` | `max(480, 2x negotiated hold time)` |
| `ze-bgp-conf.yang` description | `less than 480 seconds.` | add `That minimum is Ze's own limit, not a limit of the RFC.` |
| `ze-bgp-conf.yang`, `brief-origin-as` and `list aggregate` | old description | text in `reports/a611fc22738f9fbbf.md` |
| `ze-bgp-conf.yang`, BFD `hold-down` | last sentence | text in `reports/aaaa5b7d8585f5a29.md`, item 3 |

Held: the aggregate fix (`internal/component/bgp/plugins/rib`,
`internal/core/rib/locrib`, `internal/component/sysrib`) is not committed until
its tests have run and Thomas has answered the clean-room question.

## Remaining

Everything not in the table above.
