---
name: ze-weekly-update
description: Write the Zeledon weekly update, update the gh-pages site and post the approved text to Discord ze-news. Use when asked for the weekly update, a ze-news post or the weekly changelog.
---

# Weekly Update

Write the Zeledon weekly update, update the gh-pages site, and post the approved message to Discord `ze-news`.

Use this when Thomas asks for the weekly update, Zeledon update, Discord update, `ze-news` post, or weekly changelog.

See also: `/ze-status` for current work context, `/ze-doc-update` for broader docs sync, `/ze-commit` for preparing a commit after publishing.

## Hard gates

- Do not post to Discord until Thomas explicitly approves the exact text that will be posted.
- Do not publish unverified claims. Read the source, commits, docs, or generated pages before saying a feature shipped.
- Do not mention internal process in the public update: specs, acceptance criteria, review gates, agent sessions, learned summaries, commit-count bragging, or implementation bureaucracy.
- Write as Zeledon, not as Thomas. Use the project voice. If Thomas must be named, use third person.
- No em dashes. Use commas, periods, colons, or parentheses.
- The whole update fits in 3 Discord messages, 4 at the very most. Check with `./le weekly publish source <file>` before showing it to Thomas. Over budget means too many items, so cut items (`website/changes/discord/STYLE.md`, "How long").
- A fix gets one line. A new command, field, config leaf, counter, or default keeps its full spelling (`website/changes/discord/STYLE.md`, "How much detail").
- No repository vocabulary and no raw wire bytes in the post (`website/changes/discord/STYLE.md`, "Hard rules").
- Do not hand-edit generated site pages. Edit the source data or Markdown, then run the generator.
- Release progress remains an inventory preview until Thomas resolves the recorded bucket and ownership decisions. Do not publish unresolved classifications.
- Running this workflow for implementation verification authorizes only a dry run. It never authorizes a weekly post or Discord send.

## Required references

Read these before drafting:

1. `website/changes/discord/STYLE.md`.
2. The latest one or two files in `website/changes/discord/`.
3. `website/AI.md`, especially `Update Report Checklist`.
4. `website/data/topics.json` for allowed update tags.
5. The latest `website/changes/posts/*.md` post, to keep format and coverage continuity.

Website sources are in `website/`; the publishable artifact is generated into `../gh-pages`.

## Phase 1: Establish the range

An update is published about every two weeks, not on a calendar week. It
covers every commit from the previous update's `release-to` to the branch tip
when it is drafted, so its span varies, and it keeps the same length budget
whatever the span (`ai/META-DECISIONS.md`, "Reports and messages").

1. Find the newest archived Discord post in `website/changes/discord/` and the newest website post in `website/changes/posts/`.
2. Determine the new `covers:` range: it starts on the UTC committer date of `release-from` and ends on the UTC committer date of `release-to`, both resolved below. Use a different range only when Thomas gives one.
3. Collect the pinned release comparison below before drafting.
4. List the news fragments added in the range. The agent that closed a spec, or
   fixed a defect operators see, wrote one file per change under
   `website/changes/fragments/` (format: `website/changes/fragments/README.md`):

   ```sh
   git log --diff-filter=A --name-only --format= <release-from>..<release-to> -- website/changes/fragments/
   ```

   Read each listed file at `<release-to>`. **A fragment is a claim, never
   evidence.** It says where to look and which facts its author knew. Verify
   every claim you use at its producing function in the `release-to` tree, as
   step 5 requires of a commit, before it enters the post. A claim that fails
   verification stays out of the post and is recorded as failed in the
   measure (step 9). A change with no fragment is still in the range: the
   commit log of step 5 finds it.
5. Gather what shipped during the range:
   - inspect `git log` for the range,
   - read the touched source, docs, specs, or tests needed to understand user-visible behavior,
   - verify the behavior at its producing function in the selected `release-to` tree,
   - leave design and planning work out: the update carries no forward-looking section.
   A two-week range runs to thousands of commits. Split the research into
   read-only agents at the development tier, started while the weekly report
   runs: two that verify the fragments, half each; three that sweep the
   commit log for what no fragment carries (BGP and routing; access, VPN and
   services; the platform and operator surfaces); and the independent
   Milestones review. Brief each one to read code at the pinned `release-to`
   with `git show` and `git grep`, because the working tree holds other
   sessions' edits. Check every headline claim and changed default yourself at
   its producer before it enters the draft.
6. Group the week by user-facing theme. Fold small commits into one capability when they serve one story.
7. A commit message, like a fragment, describes the moment it was written. A quoted number can describe a defect before its fix. Read the producer before claiming delivery, including for removed release work items.
8. Verify the fragment claims, then research only what no fragment carries. `STYLE.md` "How much detail" needs these facts, and none of them can be written from the commit log alone. The fragments of step 4 carry them as their authors knew them, under the Before, After, Corrects, Exposure, Upstream and Asked by headings. Verify each fragment claim you use at the producer. Research the fact below only when no fragment carries it, a fragment that says `none` included when the item needs the fact:
   - **before and after:** what an operator hit before the change and what they see now, read at the fix's or the feature's producer;
   - **earlier claims:** for each fix in the range, grep `website/changes/discord/` for an earlier post that announced the behavior. A hit makes the fix a correction of that post (name its date) or a "works again"; no hit means the fix carries no qualifier;
   - **security exposure:** for each security fix, read the fix to learn which configurations were exposed and which were not;
   - **upstream reports:** grep the range for bugs found in another implementation or a library and reported or fixed upstream;
   - **a measured number:** only from a `./le perf` result Thomas ran on his Mac, recorded in the range. Never from a commit message;
   - **who asked:** an outside request (a GitHub issue, a Discord thread) behind a headline feature, credited by role.
9. Record, for each item selected for the post, where each of the five facts
   came from: what an operator hit before (with what they see after), the
   earlier ze-news claim it corrects, the security exposure, the upstream
   report, and who asked. Each fact is `fragment` (a fragment carried it and
   it passed verification), `research` (no fragment carried it, so step 8
   found it), `failed` (a fragment carried it and the producer refuted it), or
   `n/a` (the item has no such fact). The weekly report's `fragment-measure`
   section prints the table in the shape
   `plan/records/weekly-fragment-measure.md` sets, headed by the update's
   `release-from`..`release-to` range: one row per fragment the range adds,
   each fact `fragment` where the fragment writes it and `none` where it
   writes only `none`. Apply your marks to that table: name the published
   item in Item, turn `fragment` into `failed` where verification refuted the
   claim, turn `none` into `research` or `n/a`, drop the row of a fragment the
   post does not publish, repeat a row for each further item one fragment
   carries, and add one row per published item that had no fragment. A
   failed `fragment-measure` section names the fragment that does not parse
   at `release-to` and why, as `fix-fragments` does. The table measures whether fragments
   carry the facts. It is never published.
10. Complete the independent Milestones review in `website/AI.md`, `Update
    Report Checklist`, before showing the post for approval. Include any
    missed reports since the timeline's newest linked update. Keep the
    proposed entries, or the reason no new capability qualifies, outside the
    public post. Apply the result in Phase 4 when website updates are authorized.

### Collect release progress

Resolve the current branch tip once with `git rev-parse --verify 'HEAD^{commit}'`.
Use that full ID for every history lookup in this draft. Pending filesystem
edits enter the report only after a commit and a new comparison.

1. Read the previous website source post's `release-to`. When present, use that
   commit as `release-from`. The Discord archive preserves the posted body, but
   does not copy these revision fields.
2. `release-to` is the pinned branch tip itself, so the update reaches the
   current commit and the next one starts exactly where it ends: no commit
   falls between two updates. Use an earlier commit only when Thomas names a
   cutoff, and record that exact UTC cutoff in the draft body. Never invent a
   cutoff or use a future day.
3. If no previous `release-to` exists, resolve `release-from` at 00:00:00 UTC
   on the first day Thomas names, using the current branch's first-parent
   history from the pinned tip.
4. To resolve each time boundary, read
   `git log --first-parent --format='%H %cI' <pinned-tip>`.
   Select the first entry in first-parent order whose committer timestamp is
   at or before the boundary, after conversion to UTC. Record its full ID.
   Do not use author dates, relative dates, or side-branch commits.
5. Resolve a previous revision with `git rev-parse --verify '<release-to>^{commit}'`.
   An invalid revision, missing boundary, or unreadable tree is an error.
   If shallow history prevents resolution, stop and name the missing history
   to fetch. Never substitute `HEAD`, the current filesystem, or zero counts.
6. Run the shared report with the resolved full IDs:

   ```sh
   ./le spec roadmap compare from <release-from> to <release-to>
   ```

   Use the common `| json`, `| yaml`, or `| table` renderer when needed.
   Use `./le spec roadmap list revision <release-to>` for the same end snapshot.
   Read both endpoint inventories and their diagnostics. Do not scan specs to
   build a separate news inventory.
7. Read the snapshot's declared categories separately and its required total.
   Current categories distinguish release fixes, validation, delivery and features from
   post-release features, engineering and proposals; historical snapshots retain
   their old categories. Include every declared state and diagnostic. Keep the
   qualification that classification is not proof of readiness or delivery.
8. Distinguish additions, removals, bucket moves, and status transitions.
   Explain changes in required totals with those categories.
   A move can also have a status transition. Neither fact establishes delivery.

This is an endpoint comparison of the remaining queue. An item added and
removed entirely between the endpoints is absent from the comparison.
Continue commit and source research for delivered behavior within the interval.
Counts measure release work items. They cannot establish effort, a completion
percentage, release readiness, or a release date. An empty queue proves none
of those claims.

### The RFC MUST programme is a standing item

Every update shows how the RFC gap closed since the previous one, because that gap is
the measure of progress toward release. One section, under the same budget as
every other section.

**Never open with a statement that the checking exists or continues** ("Ze is
being checked against every RFC it implements, one MUST at a time. The work
continues."). It read the same every week, and readers skip it. Show PROGRESS:
the proven count update by update, then the work done in the range to make it move (new
ways of proving a requirement, defects the checking found and fixed), then where
the whole stands today. Per-profile or per-service figures stay out of the post
until that feature is complete (owner instruction, 2026-10-26).

Where the whole stands is two percentages, each with a plain sentence saying
what it counts: the share of all MUSTs with a proven test, and the share over
the MUSTs of what Ze builds, leaving out the MUSTs for parts Ze does not
build, which need no test until built (`ai/META-DECISIONS.md`, "Website
design"). Both are the figures the homepage RFC card shows, so the update and
the website never give two different numbers for the same claim. The trend and the movement compare figures only when both
endpoints were counted the same way. When the counting changed and a published
figure can not be reconciled with today's, explain the change only when its
reason is known and verified at the code. Otherwise give today's figures alone
and say nothing about the earlier figure or the counting: an unexplained "the
counting changed" reads as cooking the books.

### Writing the RFC section

Thomas reads this section as an engineer outside the project would. Plain
words, percentages, and what each number counts. No "proven", "recorded
break", "walked", "ledger" or "polarity".

1. **Both figures come from the website's own facts.** Build the site, then
   read the `rfc` object of `../gh-pages/data/site-facts.json`: `proven`
   over `must_kept` is `proven_percent`, the first figure, and
   `proven_built_percent` is the second, over the MUSTs for what Ze builds,
   with `must_not_built` the MUSTs left out of it. These are the numbers the
   homepage RFC card shows, counted over the documents Ze implements
   (`factsFromRFCLedger`, `internal/le/site/facts.go`). Give each as the
   percentage the facts carry, the first with its counts in brackets.
2. **Never take either figure from `./le rfc tree` or the weekly report.**
   Both count every document the RFC tree lists, Internet-Drafts included, so
   their shares differ from the website's by several points. On 2026-11-30
   the tree gave 54.2% and 77% while the homepage showed 57.0% and 79.8%.
   The weekly report's `rfc-proven` section stays the source of which
   requirements gained or lost a test in the range, never of the headline
   figures.
3. **Say what a counted test is.** The check against broken code happens
   when the test is written, and again only when the test itself changes. It
   is never repeated on every run, so never write that it is.
4. **Say why the two figures differ.** A MUST for a part of an RFC Ze does not
   build needs no test until that part is built. Say what is not built, never
   whether or when it will be.
5. **Compare only like with like.** Read `plan/records/rfc-counting-history.md`
   first to see whether any compliance calculation rule changed during or since
   the earlier post's range. Before quoting a past figure, run the weekly
   report over the earlier post's range and compare its endpoint figure with
   the one that post printed. When they differ, the counting changed: explain
   the change in one plain sentence from `plan/records/rfc-counting-history.md`
   after verifying it in code, or give no comparison, no trend and no gain in
   points when no recorded reason explains it.
6. Close with where the period's new tests came from, by RFC, and the
   compliance page link.

The shape Thomas approved on 2026-11-23:

```
**📚 Closing the RFC gap**
Each MUST in the RFCs Ze implements gets a test. When the test is written, the code behind it is broken on purpose to see the test fail, and that check is repeated only when the test itself changes.
- <A>% of all the MUSTs have a test checked this way (<p> of <t>). This counts every MUST of every RFC Ze implements, including the <n> for parts of an RFC Ze does not build today, which need no test until they are built.
- <B>% of the MUSTs for what Ze builds have a test checked this way. This leaves those <n> out, so it shows how well the features Ze ships are tested.

<a comparison with the last update only when both were counted the same way; otherwise nothing>. Most of this period's new tests are for <RFC>, followed by <RFC>: https://ze-software.net/quality/rfc-compliance/
```

`./le weekly report` prints text even when `'|' json` is passed through
`./le job run`. Read its sections by their `== name ==` headers.

### Fitting the budget

`./le weekly publish source <file>` splits at section boundaries, at most
1900 characters a message. The opening sentence and the release-progress
paragraph take about 650 characters, so the first section must stay under
about 1250 to share their message. Pack the sections so each message is
nearly full: the changes to check in two messages, security with one feature
section, the remaining features with the RFC section. A two-week range found
over a hundred candidate items, and about thirty fitted in four messages.

### Before announcing a feature

Read its declaration in `features/*.md` at the pinned tip and where its specs
live. A feature whose `Scope` is `future`, or whose work sits under
`plan/post-release/`, is not announced, even when a shipped build carries it,
unless Thomas says so. Put it to him as a decision with that evidence, and
hold its milestone entry with it.

A MUST counts as covered only when a recorded break proved its test goes red
(`ai/META-DECISIONS.md`). Report that figure first. The ledger's "checked" count
is a weaker claim and comes second, if at all.

Read the counts live. Never copy them from a commit message or a previous post.

| Fact | Source |
|------|--------|
| MUSTs proven by a recorded break, overall | the `rfc` object of the built `data/site-facts.json` (see "Writing the RFC section") |
| MUSTs proven by a recorded break, per RFC | `./le rfc tree \| json` (`mandatory-proven` over `mandatory-total`) |
| Movement over the week: the proven figure at `release-from` and at `release-to` | the weekly report's `rfc-proven` section: the figure at each endpoint (see below) |
| The trend | the same figure at each earlier post's `release-to`, read by the weekly report over that post's own range, so every point is pinned to a published revision |
| Requirements newly proven in the range, and those that lost their proof | the weekly report's `rfc-proven` section: newly proven and lost requirement ids, with the blind spot its note states |
| Interop scenarios that gained a recorded red | the weekly report's `rfc-interop` section |
| Documents newly signed off in the range | the weekly report's `rfc-extraction` section |
| The work that moved it | commits in the range under `internal/le/rfc` and the fix specs closed in the range, described as capabilities, never by tool or file name |
| Defects the checking surfaced and fixed | the weekly report's `fix-fragments` section: the fix fragments added in the range, grouped by `found-by`, each verified at the producer like any shipped claim |
| Test changes an independent judge approved | the weekly report's `approvals` section. It counts only approvals that landed in a commit of the range: an approval no commit used leaves no trace, and a refusal has no record |
| Total requirements, MUST-level, ledger count, MUSTs still owing a test | the header and "Coverage by RFC" line of `ai/RFC-REQUIREMENTS.md` |
| Documents whose requirement list has been checked against the RFC, and those not | `./le rfc extraction report` |

The weekly report answers the movement, defect and approval rows above in
one run over the pinned range, one section per source:

```sh
./le weekly report from <release-from> to <release-to> '|' json
```

A section that failed is named as failed with its reason: the fact it carries
is unknown, never zero, so fix the cause and run the report again. A figure
from the report is still a claim until you verify it at its producer, like
every other fact in the post. The report exports both endpoints, and its RFC
sections run each endpoint's own le, compiled from that export. A two-week
range took 13 minutes (2026-11-10): two compiles, then one record query per
endpoint for each document whose proof moved. Run it
alone, as the one CPU-intensive job of the session, and run it once per draft.

Do not close the section with a stock caveat about what a green run does or
does not prove (owner instruction, 2026-10-12): it read the same every week.
State a limit only when this week's facts change it, in the week's own words.

**MUST comes before SHOULD.** When the section says what remains, it names what
the checking found, then the MUSTs still owing a test, then the documents not
yet read end to end. SHOULD waits behind all of it.

**One story, at most.** The section may tell how the checking found one defect:
the requirement, what Ze did wrong, and what the fix changed for an
operator. Three or four sentences, in place of the work summary
that week, never beside it. Pick the defect an operator would have hit.

### No forward-looking section

The update reports what shipped and nothing else (owner decision): no
`Coming up`, no planned work, no design started. A capability that has not
landed waits for the week it lands.

## Phase 2: Draft the public post

1. Create or update `website/changes/posts/<covers-start>.md`.
2. Use this front matter:

```yaml
---
covers: <YYYY-MM-DD> .. <YYYY-MM-DD>
tags: <comma-separated allowed tags>
ze-stat-snapshot: true
release-from: <full resolved commit ID>
release-to: <full resolved commit ID>
---
```

Keep `ze-stat-snapshot: true` and both release revision IDs in front matter.
Weekly counts are historical facts. Write their values into the saved body
before approval. Never use live roadmap tokens or refresh historical prose
during site generation, sending, resuming, or archive handling.

3. Choose tags from `website/data/topics.json`. If the week needs a genuinely new topic, add it to `data/topics.json` with the right category. Do not force a near miss.
4. Decide what the week is about before writing, and leave the rest out. A full week yields far more than fits, so `STYLE.md` ("How long") governs what survives: 3 sections is normal, 5 is the ceiling, and a section carrying one bullet is a sentence in the wrong shape.
5. Write the body in Zeledon style:
   - `**📅 Ze Weekly Update**` header,
   - one sentence stating what the week was about (`STYLE.md`, template),
   - themed sections with bold emoji headers, in the order `STYLE.md` sets:
     changes to check, security, features by theme, the RFC section,
   - bullets for multiple items,
   - a short release-progress paragraph with remaining release work items and
     relevant scope changes,
   - the public roadmap link: https://ze-software.net/project/roadmap/.
   Translate selected items into user-facing capabilities. Keep spec filenames,
   bucket names, and workflow terms out of the body. Planned capabilities stay
   out of it. Explain that the queue comparison can miss items added
   and removed between its endpoints. Until classification decisions are
   resolved, label the draft paragraph as an inventory preview and withhold
   publication. This paragraph and the standing RFC section share the existing
   message budget.
6. Dry-run the post and read the message count. Over 4, go back to step 4 and cut items. Do not compress the prose instead.
7. Run a self-review against the hard gates. Grep for what a grep can find rather than re-reading:
   - no em dashes,
   - no first person,
   - no internal process language,
   - no repo vocabulary (`extracted`, `enrolled`, `gated`, `polarity`, `ratchet`, `walk`, `carrier`, `artifact`, `tier`),
   - no raw hex or wire bytes,
   - no unverified shipped claims,
   - no hype,
   - fixes at one line, new surfaces named in full,
   - no sentence past about 30 words.
8. Show Thomas the exact dry-run messages and wait for approval before posting.

If Thomas asks only for a draft, stop after the draft and the proposed milestone
result. Do not post, archive, edit site data, or regenerate the site unless
asked. Report any remaining website work as pending.

## Phase 3: Publish after approval

After Thomas approves the exact dry-run messages, keep the source body and
revision fields fixed. A changed body requires a new preview and approval.

1. Run a dry run first:

```sh
le weekly publish source website/changes/posts/<covers-start>.md
```

2. Compare the chunk count and exact text with the approved preview. Existing date stamping can change a header as time passes. If any text differs, obtain approval again. Never recollect release counts here.
3. If Thomas wants a Discord preview, post to test only:

```sh
le weekly publish source website/changes/posts/<covers-start>.md channel ze-test confirm
```

4. Post to `ze-news` only after approval:

```sh
./le weekly publish source website/changes/posts/<covers-start>.md confirm
```

The posting tool refuses a post whose `covers:` range ends after today unless `force` is used. A range that ends on the `release-to` commit's date is publishable the same day, so `force` is only for a range Thomas explicitly wants posted before its end date. If the post is published more than seven days after its range ends, the tool stamps the header with the range it covers. The tool archives the exact posted text to `website/changes/discord/<covers-start>-weekly.md` after a successful post.

5. **A run that stops partway has already put messages in the channel.** Read what it printed. It names the chunk that failed and the arguments that finish the post:

```sh
./le weekly publish source website/changes/posts/<covers-start>.md resume-from <N> confirm
```

Never answer a partial send by running the command again without `resume-from`. The archive is written only after the last chunk lands, so nothing records the week as posted, and a fresh run sends every chunk that already arrived a second time.

6. Append this update's measure table to `plan/records/weekly-fragment-measure.md`: the weekly report's `fragment-measure` table with your verification marks applied and a row added for each published item that had no fragment (Phase 1, step 9).

## Phase 4: Update the website

In `website/`, apply the checklist from `AI.md`:

1. Confirm the post has valid `tags:` front matter.
2. Check `data/features.json` for drift.
3. Apply the Milestones review from Phase 1, using the separate checklist
   step in `website/AI.md`. Account for milestones even when feature cards
   need no changes.
4. Check `docs/comparison.md` and `website/compare/bgp.md` for comparison drift (`website/compare/comparison.md` is a dispatch page, not the mirror).
5. Check whether a new lab page or `data/nav.json` Labs entry is needed.
6. Check whether `performance/index.html` needs fresh headline benchmark stats.
7. Extend the repository size history to the commits this update covers, and
   commit `website/data/repo-history.json` if it changed. It reads committed
   git objects only, so run it after the week's work is committed:

```sh
./le site history update
```

8. Run:

```sh
./le site build
./le site check
```

9. Verify these outputs exist and reference the new week:
   - `changes/<covers-start>/index.html`,
   - `changes/index.html`,
   - `changes/feed.xml`,
   - `index.html` homepage `Latest updates` cards, when the new week is within the rendered latest set.
10. Verify the generated Milestones page and Markdown mirror as the checklist
   requires: newest months first, one card per month, short Key Points, and
   report links at the bottom. Verify the compact header, desktop grid,
   mobile column and related navigation below the timeline in the HTML.
   A successful build alone does not account for the milestone review.
11. Do not assume the homepage card count. Read `homeTeasers` in `internal/le/site/home.go`, the new post's `home-summary:`, and the staged `../gh-pages/index.html` before claiming the homepage is correct.
12. Use `./le site check` for the native artifact and page-mirror checks.

## Phase 5: Report

Report only grounded facts:

- the `covers:` range,
- the weekly source file path,
- the Discord archive path,
- whether `ze-news` was posted,
- which site files or data files changed,
- the Milestones review result: added titles and linked report dates, or the
  reason no new capability qualifies, plus the generated monthly cards and mirror check,
- the `./le site build` and `./le site check` results,
- the pinned `release-from` and `release-to`, and any authorized UTC cutoff,
- the measure table appended to `plan/records/weekly-fragment-measure.md`,
- any intentionally skipped drift item, with the reason.

Do not say the update is done unless the Discord post, archive, generated site,
homepage card, feed, Milestones review, native site checks and fragment measure
are all accounted for. An unperformed Milestones review remains pending website work.

## Done when

Done when the Phase 5 report accounts for the Discord post, archive, generated
site, homepage card, feed, Milestones review, fragment measure, and the
`./le site build` and `./le site check` results.
