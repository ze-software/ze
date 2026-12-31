# News fragments

One file per change that operators see, written by the agent that made the
change, at the moment it knows the facts. The update report and the release
notes start from these files. The site does not publish them: the changes
pages are built from `website/changes/posts/` only
(`changesSourceDirectory`, `internal/le/site/changes.go`), and the build
trims this directory from the artifact it deploys (`sourceOnlyDirectories`,
`internal/le/site/paths.go`).

`./le weekly report from <rev> to <rev>` reads them too: its `fix-fragments`
section lists the fragments a range adds, grouped by `found-by` with each
one's spec, journal row or change, and counts the ones with no `found-by` as one
total. Its `fragment-measure` section prints the table
`plan/records/weekly-fragment-measure.md` takes for the range: one row per
fragment, with `fragment` for a fact the fragment writes and `none` for one it
writes only `none` under. A fragment that does not parse, a missing heading
included, fails both sections, naming its path.
<!-- source: internal/le/commit/weekly_source.go -- answerWeeklyFragments, weeklyReadFragments, weeklyAddedFragments -->
<!-- source: internal/le/commit/weekly_measure.go -- answerWeeklyFragmentMeasure, weeklyMeasureCell -->

## A fragment is a claim

A fragment records what its author believed when the change landed. It is
never evidence. The weekly writer verifies every claim it uses at the
producing function before it enters a post (`ai/skills/ze-update-report.md`,
Phase 1), and a claim that fails is dropped. Write what you checked, not what
you hope.

## When one is owed

| Change | File name | Owed |
|--------|-----------|------|
| A spec closure | `<stem>.md`, using the canonical spec stem without the leading `spec-` or the `.md` suffix | Always, or a `no-news "<reason>"` that names each YANG module and Go package whose settings or commands the work changed, on the commit that removes the spec (`ai/skills/ze-close.md`, step 6) |
| A fix outside a spec that closes a journal row | `<journal-class>-<slug>.md`, the journal class file's name and a short slug of the fix | When operators see the fix (`plan/journal/README.md`). `./le commit create` asks when the commit changes a command or a setting |
| Any other change outside a spec | `<name>.md`, a short name for the change that no open spec and no other fragment has | The same |
<!-- source: internal/le/commit/newsfragment.go -- newsFragmentPath, newsFragmentOwed -->
<!-- source: internal/le/commit/newssurface.go -- newsDirectFix, newsChangeNameProblem -->
<!-- source: internal/le/commit/review.go -- closedSpecStem -->
<!-- source: internal/le/spec/path/specpath.go -- Stem -->

A commit outside a spec that changes a command or a setting carries a fragment
it adds or edits, or a `no-news` reason that names each module and package that
changed. A fix operators see in any other way owes a fragment too, and no check
finds that one.

A commit carrying both a new fragment and `no-news` is refused. The `no-news`
reason becomes a `No-news:` trailer; never write that line by hand.

## Front matter

| Key | Required | Value |
|-----|----------|-------|
| `spec`, `journal` or `change` | exactly one of the three | `spec`: the canonical spec stem without `spec-` or `.md`, matching the fragment's filename stem. `journal`: the journal row the fix closes (class file and date). `change`: the fragment's filename stem, for a change with neither |
| `topic` | yes | A tag family from `website/data/topics.json`. Add a missing family there, in the same commit |
| `feature` | at a spec closure | The feature id under `features/` the change belongs to. A new feature adds its declaration first. Name it; do not restate its level or scope |
| `pages` | at a spec closure | The published pages under `docs/` or `website/` this spec updated to describe the change, separated by commas. For a child spec, a page updated in a commit under its umbrella counts too. A new guide is published by adding its row to `internal/le/site/docsmanifest.go` |
| `compare` | at a spec closure | The pages this spec updated that compare Ze with other router software: `website/compare/bgp.md` (with its source `docs/comparison.md`), `website/compare/nos.md` |
| `checked` | when a spec closure leaves an owed page alone | The published pages tied to the change that you read against it and found still right, separated by commas. Only pages this spec did not change |
| `found-by` | no | For a fix: what surfaced the defect. One of `rfc-check`, `interop`, `test-judge`, `review`, `operator-report`, `upstream` |
<!-- source: internal/le/commit/newsfragment.go -- newsFragmentClosureProblem, newsMetadataProblems, newsChangeFileProblem -->
<!-- source: internal/le/commit/newspages.go -- newsPageAnswers, newsClosurePagesProblem -->
<!-- source: internal/le/commit/newsowed.go -- newsOwedPages, newsCheckedPages, newsDeclinedNaming -->

`feature`, `pages` and `compare` each accept `none: <reason>` when the change
truly reaches no such page. A spec that adds a feature operators configure
would write:

```yaml
spec: firewall-geoip-set
topic: Firewall
feature: firewall
pages: docs/guide/firewall.md, docs/guide/command-reference.md
compare: website/compare/nos.md
```

Every page named under `pages` and `compare` must be one this spec's own commits
changed, or, for a child spec, a commit under its umbrella. `compare` also accepts a page whose data file under
`website/data/comparisons/` changed. When other work already described the
change there, write `none: <page> was updated by <commit or spec>`, which answers
for the page it names. When the key already names other pages, put that page
under `checked`.

A closure is refused while an owed page has no answer. Owed are the published
`Page` and `Docs` of the feature you name, and each website page whose source
link names a file the spec changed. Read each one against the change, then update
it or name it:

```yaml
checked: docs/guide/vpp.md, website/use-cases/as112/index.md
```

The refusal lists the pages, what ties each one, and this line to copy
(`docs/contributing/committing.md`, "What the command refuses"). The published
command list needs no entry: the site build reads it from the built `ze`.

The date is read from git, so a fragment carries none.

## The six headings

Each fragment's body carries six fixed headings, in a fixed order, written
`## <Heading>`, and nothing before the first one. Write
`none` under a heading whose fact is truly absent. `none` is refused under
Before and After, because a fragment exists to say what an operator sees
change.

| Heading | What it says |
|---------|--------------|
| Before | What an operator would have hit before the change |
| After | What they see now |
| Corrects | The earlier ze-news text this corrects, by date, or `none` |
| Exposure | For a security fix, which configurations were exposed and which were not, or `none` |
| Upstream | A bug found in another implementation or a library and reported or fixed upstream, or `none` |
| Asked by | Who outside the project asked for it (a GitHub issue, a Discord thread), credited by role, or `none` |

Write for an operator: no spec names, acceptance criteria, agent lessons or
repository vocabulary. Lessons go to the surface that governs them
(`ai/rules/planning.md`).

## The one declaration

`internal/le/commit/newsfragment.go` declares the heading names and their
order, the accepted `found-by` values, and the front matter keys.
`./le commit create` validates every fragment a commit carries against it, and
refuses a closure that carries neither a fragment written by the spec's own
work nor `no-news`, and so a commit outside a spec that changes a command or a
setting and carries neither. The tables above describe that declaration. Where they
differ, the Go file wins and this page is the defect.
