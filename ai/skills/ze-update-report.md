---
name: ze-update-report
description: Write a Zeledon update report in a customer-facing Product Manager voice, update the gh-pages site, and post the approved text to Discord ze-news. Use when asked for an update report, Zeledon update, ze-news post, or changelog update.
---

# Update Report

Write a Zeledon update report in a customer-facing Product Manager voice, update
the `gh-pages` site, and post the approved messages to Discord `ze-news`.

Use this when Thomas asks for an update report, Zeledon update, Discord update,
`ze-news` post, or changelog update. Reports are published on a variable
cadence (roughly every two weeks), covering every commit from the previous
report's `release-to` to the pinned end revision.

See also: `/ze-status project` for project activity, `/ze-doc-update` for
broader docs sync, `/ze-author` for prose and voice review, `/ze-commit` for
preparing a commit after publishing.

## Hard gates

- Do not post to Discord until Thomas explicitly approves the exact dry-run
  messages that will be posted.
- Truthfulness comes before polish. Zeledon speaks on behalf of the project,
  so every claim it makes (Ze behavior, config syntax, defaults, CLI commands,
  limits, security exposure, RFC citations, numbers, prior-post corrections,
  and statements about external software or operating systems) must be
  researched and verified at its primary source at `release-to`. Product
  Manager framing never licenses embellishment, extrapolated benefits, dropped
  qualifiers, or guesses. If a claim cannot be verified, cut it or narrow it
  to what the primary source proves.
- Do not announce opt-in or unreleased features whose `features/*.md` `Scope`
  is `future`, or whose work sits under `plan/post-release/`, unless Thomas
  explicitly authorizes it. Put borderline cases to him as a decision with the
  evidence and hold any milestone entry until he decides.
- Do not mention internal process: specs, acceptance criteria, review gates,
  agent sessions, learned summaries, commit-count headlines, or implementation
  bureaucracy.
- Speak as Zeledon, Ze's Product Manager, using the voice, curation rules, and
  features-first order in `website/changes/discord/STYLE.md` and the prose
  checks in `ai/skills/ze-author.md`.
- No em dashes, no hype, no raw wire bytes, no repository vocabulary, and no
  forward-looking section (`Coming up`, planned work, or design started).
- Do not hand-edit generated site pages under `../gh-pages`. Edit source files
  or data, then run the site generators.
- Running this workflow for implementation verification authorizes only a dry
  run. It never authorizes a Discord post or live send.

## Required references

Read these before drafting:

1. `website/changes/discord/STYLE.md` (Zeledon's Product Manager voice,
   features-first section order, curation rules, and template).
2. `ai/skills/ze-author.md` (natural UK English, connected reasoning, and
   anti-AI-tell review).
3. The latest one or two files in `website/changes/discord/` and the latest
   `website/changes/posts/*.md` post (for continuity and prior claims).
4. `website/AI.md`, specifically `Update Report Checklist`.
5. `website/data/topics.json` (allowed update tags).
6. `plan/records/rfc-counting-history.md` (whether RFC compliance counting
   changed since the previous update).

Website sources live in `website/`; the publishable artifact is generated into
`../gh-pages`.

## Phase 1: Gather and verify facts

1. **Pin the revision range.**
   - Resolve the current branch tip once with
     `git rev-parse --verify 'HEAD^{commit}'` and record that full ID as
     `release-to`. Use an earlier commit only if Thomas names a cutoff, and
     state that exact UTC cutoff in the report.
   - Read `release-to` from the newest source post in
     `website/changes/posts/` and use it as `release-from`. Verify it with
     `git rev-parse --verify '<release-from>^{commit}'`. If no prior
     `release-to` exists, resolve boundaries in UTC from the branch's
     first-parent history (`git log --first-parent --format='%H %cI' <pinned-tip>`).
   - Set `covers: <start-YYYY-MM-DD> .. <end-YYYY-MM-DD>` from the UTC
     committer dates of `release-from` and `release-to`.
   - If shallow history prevents resolution, stop and name the missing history.
     Never substitute `HEAD`, uncommitted edits, or zero counts.

2. **Collect release progress.**
   Run the roadmap commands with the resolved full commit IDs:

   ```sh
   ./le spec roadmap compare from <release-from> to <release-to>
   ./le spec roadmap list revision <release-to>
   ```

   Read the declared categories, states, and diagnostics for both endpoints.
   Distinguish additions, removals, moves, and status transitions. Counts
   measure remaining work items at two endpoints, miss items added and removed
   in between, and never prove delivery, effort, readiness, or a release date.
   Verify removed items at the producing code before calling them shipped.

3. **Run the event report (alone, once per draft).**
   This compiles both endpoints and queries RFC proof movement, so run it as
   the sole CPU-intensive job of the session:

   ```sh
   ./le weekly report from <release-from> to <release-to>
   ```

   It prints plain text divided by `== name ==` headers (do not pass `'|' json`).
   If any section fails, treat its fact as unknown rather than zero, fix the
   cause, and re-run. Keep every claim from the report subject to verification
   at its producer.

4. **List and verify news fragments and unfragmented commits.**
   Find news fragments added in the range:

   ```sh
   git log --diff-filter=A --name-only --format= <release-from>..<release-to> -- website/changes/fragments/
   ```

   Read each fragment at `release-to`. A fragment is a claim, never evidence.
   Sweep `git log` over `<release-from>..<release-to>` for user-visible changes
   that have no fragment.

   Scale read-only `ze-read` subagents to the size of the range (for a small
   range, verify directly; for a large multi-week range, split fragment
   verification and commit-log sweeps across parallel `ze-read` agents plus the
   independent Milestones review). Brief every subagent to inspect the pinned
   `release-to` tree using `git show` and `git grep` (the working tree may
   hold concurrent edits) and to return both:
   - **Verified facts:** before/after operator experience, earlier `ze-news`
     claims corrected or updated (grep `website/changes/discord/`), security
     exposure, upstream bug reports, `./le perf` numbers from Thomas's Mac
     (never from commit messages), outside requests credited by role, and
     `features/*.md` scope checks.
   - **Customer value:** what operator problem each change solves, why it
     matters, and a clean minimal config or CLI example if it is a candidate
     headline feature.

   Verify **every claim** that can enter the report against its primary source
   at `release-to` (never trust a commit message, news fragment, spec, doc
   page, or subagent report on its own):
   1. **Ze behavior, syntax, defaults, limits, and examples:** verify at the
      producing Go function and YANG schema at `release-to`; validate every
      config snippet against YANG or `ze config validate`.
   2. **RFCs and standards:** verify the exact RFC number, section number, and
      requirement wording under `standards/rfc/full/` or `standards/rfc/short/`
      before citing it; never cite from memory.
   3. **External software, peers, and OS behavior:** research and verify every
      claim about FRR, BIRD, VyOS, keepalived, Linux, libraries, or upstream
      PRs against primary sources (interop scenarios, peer source, upstream
      PRs or issues, or official documentation).
   4. **Maturity and interop status:** check `features/*.md` at `release-to`;
      never present a partial, experimental, or untested capability as complete
      or interoperable, and state real limits plainly beside the claim.
   5. **Numbers and benchmarks:** verify every count and figure live from its
      canonical producer (`data/site-facts.json`, `./le spec roadmap compare`,
      or recorded `./le perf` output from Thomas's Mac).
   6. **Prior `ze-news` claims:** grep `website/changes/discord/` and
      `website/changes/posts/` to confirm whether a change corrects or updates
      an earlier post, and correct the record transparently.

5. **Run the independent Milestones review.**
   Follow the Milestones step in `website/AI.md` (`Update Report Checklist`)
   across the full range (including any missed reports since the newest entry
   in `website/data/milestones.json`). Keep proposed milestone entries outside
   the public post.

6. **Gather RFC compliance headline figures.**
   Both headline percentages come from the `rfc` object of
   `../gh-pages/data/site-facts.json` (`proven` over `must_kept` as
   `proven_percent`, `proven_built_percent`, and `must_not_built`), matching
   the homepage RFC card (`factsFromRFCLedger` in `internal/le/site/facts.go`).
   Never take headline percentages from `./le rfc tree`, `ai/RFC-REQUIREMENTS.md`,
   or `./le weekly report`.

   - When preparing a full publication, run `./le site facts update`
     before `./le site build` so the recording is
     fresh even if it is slightly under seven days old.
   - On a draft-only request, do not mutate published pages under `../gh-pages`.
     Refresh the recorded data files if authorized
     (`./le site facts update`), or read the existing
     `../gh-pages/data/site-facts.json` and note its date prominently with the
     draft so Thomas knows it will be refreshed on publication.

   Use `./le weekly report`'s `rfc-proven` section only to see which RFCs and
   requirements gained or lost tests in the range. Before comparing with an
   earlier update's percentages, check `plan/records/rfc-counting-history.md`
   and compare like with like; when the counting changed with no verified
   explanation, give today's figures alone.

## Phase 2: Curate and draft

1. **Editorial selection (do this before writing prose).**
   From the verified findings, pick:
   - **2 to 3 headline stories** that show meaningful customer or operator
     value and deserve a short narrative plus a clean config/CLI example;
   - **supporting highlights and fixes**, grouped by theme so related work
     reads as one capability story rather than a list of commits;
   - **security fixes** and **`main`-tester changes to check**, kept accurate
     and concise;
   - **what to leave out:** internal refactors, test-only work, tooling, and
     minor fixes an operator would not notice.

2. **Create `website/changes/posts/<covers-start>.md` with full front matter:**

   ```yaml
   ---
   covers: <YYYY-MM-DD> .. <YYYY-MM-DD>
   home-summary: <one crisp customer-facing sentence for the homepage card>
   tags: <comma-separated tags from website/data/topics.json>
   ze-stat-snapshot: true
   release-from: <full resolved commit ID>
   release-to: <full resolved commit ID>
   ---
   ```

   Keep counts and revision IDs frozen as historical facts in this file. Never
   use live tokens or recompute counts during sending or archiving.

3. **Draft the body.**
   Follow `website/changes/discord/STYLE.md` for the `**📅 Ze Update**` header,
   Product Manager voice, features-first section order, concrete examples, RFC
   section, and release-progress paragraph linking
   `https://ze-software.net/project/roadmap/`. If a genuinely new topic tag is
   needed, add it to `website/data/topics.json` with the right category.

4. **Self-review, fact-check gate, and dry run.**
   - Run the read-aloud pass and anti-pattern checks from
     `ai/skills/ze-author.md` ("Final check") plus the hard rules in
     `website/changes/discord/STYLE.md`: no em dashes, no first person, no
     internal process jargon, no repo vocabulary, no raw wire bytes, no hype,
     no repeated boilerplate caveats, and no clipped fragments.
   - **Post-draft claim-by-claim fact-check gate.** Rewriting for readability
     is where dropped limits, broadened scopes, and subtly wrong defaults creep
     in. After polishing the prose, re-verify every factual claim, command,
     config example, default, RFC section, external-project reference, security
     scope, and number in the finished draft against its primary source at
     `release-to`. Drop or narrow any statement that goes beyond what the
     primary source proves.
   - Confirm the post reads like a product manager explaining why this update
     matters, without exaggerating what shipped.
   - Dry-run the splitter and report the exact Discord message count:

   ```sh
   ./le weekly publish source website/changes/posts/<covers-start>.md
   ```

   - Show Thomas the exact dry-run messages, message count, proposed Milestone
     entries (or reason none qualifies), and a concise **Claim verification
     summary** (outside the public post) naming the primary sources checked for
     non-trivial claims plus any claims narrowed or dropped during
     verification. Wait for explicit approval before posting.

   If Thomas asked only for a draft, stop here. Do not post, archive, edit site
   data, or rebuild the site; report pending publication steps clearly.

## Phase 3: Publish to Discord after approval

Keep the approved source file and revision fields fixed. Any edit to the body
requires a new preview and fresh approval.

1. Re-run the dry run and confirm the chunk count and exact text match the
   approved preview (automatic date stamping can change the header once a post
   is more than seven days past its end date):

   ```sh
   ./le weekly publish source website/changes/posts/<covers-start>.md
   ```

   If any text differs, stop and get approval again.

2. Optional rehearsal in `#ze-test`:

   ```sh
   ./le weekly publish source website/changes/posts/<covers-start>.md channel ze-test confirm
   ```

3. Publish to `#ze-news`:

   ```sh
   ./le weekly publish source website/changes/posts/<covers-start>.md confirm
   ```

   The tool archives the exact posted text to
   `website/changes/discord/<covers-start>-weekly.md` after the last chunk
   lands. Use `force` only when Thomas explicitly wants a post sent before its
   `covers:` end date.

4. **If a send stops partway,** messages have already reached the channel and
   no archive exists yet. Resume from the exact chunk number the tool printed:

   ```sh
   ./le weekly publish source website/changes/posts/<covers-start>.md resume-from <N> confirm
   ```

   Never re-run without `resume-from`, or earlier chunks will post twice.

## Phase 4: Update the website

`website/AI.md` (`Update Report Checklist`) is the single source of truth for
website updates. Follow every step there (tags, `home-summary:`, Features,
Milestones, Compare, Labs, Performance, and frozen `talks/`).

Run all publication recorders before building so every statistic on the site
matches the update (regardless of each recording's age):

```sh
./le site facts update
./le site history update
./le site build
./le site check
```

Then confirm the rendered outputs under `../gh-pages`:
- `project/changes/<covers-start>/index.html`,
- `project/changes/index.html`,
- `project/changes/feed.xml`,
- `index.html` homepage `Latest updates` cards (verify against `homeTeasers`
  in `internal/le/site/home.go` and the post's `home-summary:`),
- `project/milestones/index.html` and `index.md` (newest-first monthly cards,
  Key Points, generated report links, and layout checks from `website/AI.md`).

Commit `website/data/repo-history.json` (and any other changed source data)
when updated.

### Sync the wiki

The wiki follows `docs/` and is synced with each update report. Run
`/ze-doc-update` after the site check passes, so `../wiki` reaches the same
state of `docs/`. It ends at a landed wiki commit. Pushing the wiki needs
Thomas's order, as publishing the site does: ask for both together.

## Phase 5: Report

Report grounded facts concisely:
- `covers:` range, pinned `release-from` and `release-to`, and any UTC cutoff;
- source post path and Discord archive path;
- whether `#ze-news` was posted and how many messages it took;
- changed website/data files and any intentionally skipped drift item;
- Milestones review result (added titles and linked dates, or why none
  qualified) and generated card/mirror verification;
- results of `./le site facts update`, `./le site history update`,
  `./le site build`, and `./le site check`;
- the wiki commit, the pages it changed, and whether the wiki was pushed.

## Done when

Done when the Phase 5 report accounts for the approved Discord post, archive,
generated site, homepage card, feed, Milestones review, passing recorder,
build, and check commands, and the wiki sync.
