# Spec: site-rfc-recorded-data

| Field | Value |
|-------|-------|
| Status | design |
| Scope | tooling |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | Release evidence the public reads: the RFC pages come from one recorded data file, the RFC compliance page graphs the proven MUSTs per day, and the homepage RFC card graphs each of its two percentages per day. Changes no shipped binary |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-11-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

The owner's words, which are the design:

> "We should generate a metadata about the rfc, the data the website needs and
> regenerate it if the data is over a week old. Use the data to generate the
> page. We should have a command to allow to regenerate it so I can update it
> when needed."

> "The data can be saved with the website itself. The week is measured from the
> timestamp of the file saved."

> "We should have a folder which is git ignored on the website where we put that
> data so it doesn't get pushed"

> "No, the fact that sometimes it could be slightly less than seven days when we
> update the weekly update due to the timing. So if we use a weekly update
> command, we must regenerate the site."

The problem. The RFC compliance page shows the RFC gate's verdict and its open
issues. To get them, every `./le site build` calls `rfc.Check`, the same check
as `./le rfc check`: it type-checks the test code of every package carrying an
RFC tag under a fifteen-minute bound, reads the tag corpus from git at three
revisions, and re-verifies the discrimination records. A build whose only change
is one sentence on the front page therefore re-runs a check over the code. That
contradicts the owner rule in `ai/META-DECISIONS.md`, "Website design":
"Building the website renders data; it never runs a check." The bullet under it
records this decision: what the website shows about RFC conformance comes from a
recorded data file, the pages are generated from that file, the build does not
run the RFC check to render a page, it regenerates the file only when the file is
more than a week old, and a command regenerates it on demand.

Two terms used below. "The recording" is the one RFC data file this spec adds,
in a git-ignored folder of the website source tree (D-1). "The published
artifact" is the gh-pages checkout beside the main checkout, which `./le site
build` writes (`ResolvePaths`) and reads back (`lastPublished`).

The goal, in the owner's terms:

| Goal | What it means |
|------|---------------|
| G-1 | One recorded RFC data file holds what the website needs about RFCs, in a git-ignored folder of the website, so it is never pushed |
| G-2 | Every RFC page and every RFC figure on the site is generated from that recording |
| G-3 | The build regenerates the whole recording when its saved timestamp is more than a week old, or when it is absent, and only then |
| G-4 | `./le site rfc-data` regenerates it on demand, whatever its age |
| G-4a | Producing the update report (the weekly update) always regenerates the recording, whatever its age, and then builds the site from it |
| G-4b | Preparing the site for any publication, not only the weekly update, regenerates the recording first, whatever its age: `./le site rfc-data` is one of the recorded statistics a publication rebuild refreshes before its full build, beside `./le site facts update` and `./le site history update`. A review or testing build reuses the recording under the age rule |
| G-5 | The page states the date of its data, because under an age-only rule it can lag the code by up to a week |

### The RFC coverage history (scope widened on 2026-11-29)

The owner's words, voice-transcribed, after the homepage gained its countdown
of release specs:

> "Are we also graphing the number of RFC tests we are covering over time, like
> we done with this spec. If not, we should add a similar graph for that
> information"

Asked whether the graph records a point at each publication from now on or
recounts the past with today's counting rules, he answered "1 recompute".
Asked whether to bring this spec into the release to carry the graph, and to
start the graph on 31 October 2026 because today's counter cannot count the
days before it, he answered "A ok". This spec was post-release engineering
work at P3 until then; it is release validation work at P2 now. Its former
dependency, `spec-rfc-figures-built-and-proven`, closed and is gone from
`plan/`, so nothing holds it.

The site graphs no RFC figure over time today: the RFC pages show the current
figures and the Counting history note. The counting rules changed many times,
and the owner allows two figures to be compared only when both were counted
the same way (`ai/META-DECISIONS-SITUATIONAL.md`, "Website design"). So the
history is not a series of the figures as they were published: every day is
counted again, by today's counter, over that day's committed tree. Counting a
day is a corpus pass over an exported tree, which is a check, so it runs where
the recording is regenerated and never in a build that finds the recording
fresh.

Three more terms. "The history" is the series of counted days the recording
holds. "A counted day" is one UTC day with the figures today's counter gave
for the tree of that day's last commit. "The counting-rules identifier" names
the counter that produced a counted day, so a day counted by an older counter
is never drawn beside one counted by today's.

| Goal | What it means |
|------|---------------|
| G-6 | The recording holds, for each day from 31 October 2026 to the newest committed day, the proven MUSTs and the two denominators the headline shares use, counted by today's counter over that day's last commit |
| G-7 | A day is counted once: the recording keeps it under its commit and the counting-rules identifier, a regeneration counts only the days it does not hold under today's identifier, and a change of the counter recounts every day |
| G-8 | The RFC compliance page graphs the number of proven MUSTs per day, as Thomas asked ("the number"), drawn in one color that grades no day: `--green`, the color the page already gives proven MUSTs (`.rfc-seg-ze-proven`), because the curve counts proven MUSTs. It states no percentage: no RFC page does (`docs/contributing/gh-pages.md`, "Quality pages"), and the two proven percentages are graphed on the homepage card alone (G-10) |
| G-9 | A day today's counter cannot count is shown as a gap with the counter's own reason, never as a zero and never joined across |

The graph's figures reach the page through the `data-ze-history` markers and
their fill, which Thomas ruled on 2026-11-29 are extended for the countdown's
figures instead of a second marker family being added ("E ok"). That extension
is work of the same session, in progress as this is written, and this spec's
website phase starts after it lands (Data Flow, "Depends on the marker
extension").

### The homepage graphs (scope widened on 2026-11-30)

Told that the homepage RFC graph needs the expensive count of the full RFC
ledger for every past day, while the test graphs beside it are cheap pattern
counts, Thomas answered, voice-transcribed:

> "you know what, do the percentage progress - it is hard but I want it"

These words answer choice C-1 (Design presentation). The homepage card "Mandatory RFC requirements proven" states two percentages: the
proven share of all the MUSTs (`rfc.proven_percent`) and the proven share of
the MUSTs for what Ze builds (`rfc.proven_built_percent`). Under each one it
gains a progress graph of that same percentage per day, drawn from the history
the RFC compliance page graphs. The history costs nothing more for it: the days
are counted once, at regeneration, and both shares of each day are already in
the history (G-6). The homepage reads them from the published history file, as
the RFC compliance page does.

The card's markup is being redesigned by another agent as this is written, and
that work publishes the named places of the history view the two graphs read.
This spec states what the history view owes those places, never the markup.

| Goal | What it means |
|------|---------------|
| G-10 | The homepage RFC card shows, under each of its two percentages, a graph of that percentage per day, from the same history and counted by the same rule as the figure above it |
| G-11 | On a tree with no uncommitted change, the newest point of each homepage graph is the percentage printed above it |
| G-12 | A day the counter cannot read is a gap in each homepage line, never the day before carried forward. A counted day with a gap on each side is a point the path skips. A graph or a curve is drawn only from a drawable history, one holding two adjacent days of the series both counted, because a run of one day has no width and draws nothing (`countSparkline`). A history that is not drawable draws no homepage graph and no frame, and the RFC compliance page says in one sentence why it shows no curve |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `ai/doors/le-tooling.md` - the doors for `internal/le`
  → Constraint: an le tool registers its actions from `init()`; a command's package sits at the path its name predicts (`TestEveryCommandIsFoundAtThePathItsNamePredicts`), a space is a directory level and a hyphen joins one name
  → Constraint: help, completion and `le help ai` derive from the action table, so a new action needs no edit to any help string
- [ ] `docs/architecture/site-facts.md` - "The pattern", "Not every fact can be committed", "Applying this to another generated file", "One published copy of each value", "RFC completion data"
  → Decision: a published number is derived once, by a command, into a data file, and everything downstream reads that file. This spec applies that pattern to the RFC data, with the owner's age rule added, and with the file kept out of git by the owner's decision
  → Constraint: every value that changes over time lives in exactly one published JSON file (`ai/META-DECISIONS.md`, "Website design"). The recording is never published, so the published RFC files stay the single public home of each value
  → Constraint: the category table row "Already gated", which today says the RFC requirement counts have no copy, becomes wrong and is edited in the same change
- [ ] `docs/contributing/gh-pages.md`, "Quality pages" - says the RFC compliance report reads `Collect`, `NewRenderInput` and `Check` on every build
  → Constraint: that paragraph becomes wrong and is edited in the same change
- [ ] `website/AI.md`, "The RFC requirement ledger" - says the ledger is derived once per build
  → Constraint: becomes wrong and is edited in the same change
- [ ] `docs/contributing/rfc-conformance-gates.md`, the paragraph after the requirement table (the published detail pages, "`internal/le/site/rfcledger.go` derives it")
  → Constraint: "the state of every stored proof re-verified against the tree" becomes "as of the recording", so the page is edited
- [ ] `ai/rules/cli.md` - the action verb vocabulary, `list`, the explicit-selector rule
  → Constraint: `./le site rfc-data` acts on one recording, not on a set, so the explicit-selector rule does not bind it
- [ ] `ai/rules/user-facing-errors.md` - every message says what is wrong, why, and the command that fixes it
  → Constraint: the regeneration notice and every refusal of the recording name `./le site rfc-data`
- [ ] `ai/META-DECISIONS-SITUATIONAL.md`, "Website design" - the rulings the history is checked against
  → Constraint: "Building the website renders data; it never runs a check." Counting a past day is a corpus pass over an export, so it runs only where the recording is regenerated
  → Constraint: a figure is compared with an earlier one "only when both were counted the same way", so the history holds no figure as it was published: every day is counted by today's counter, and a day held under another counting-rules identifier is never drawn
  → Constraint: every value that changes over time "lives in exactly one JSON file, and pages render it with JavaScript", so the history is published once, as one file, and the page shows its figures only inside marked elements
- [ ] `docs/architecture/site-facts.md`, "Size history", "One published copy of each value", "Facts" - the first history the site keeps, its marker, and what was observed about counting a past day
  → Decision: the size history is the precedent for a per-day series: the day and its commit come from `sitehistory.SelectDays`, the file records a rules identifier, and a file measured under other rules is recounted whole. The RFC history takes the day selection and the identifier rule from it
  → Constraint: a `data-ze-history` marker is written by one helper, filled by the build with the last value, refused by name when it names what the file cannot answer or is not in the helper's shape (`historyStrayMarker`), and refilled by a script from the published file. The RFC history's figures use that marker as extended for the countdown, never a marker of their own
  → Constraint: the six rows of "Facts" bound the design: the counter reads a directory, takes its suite tables from the running binary, refuses a day whole, and refuses every day before 2026-10-31
- [ ] `docs/contributing/gh-pages.md`, "Homepage countdown to the first release" - the countdown whose day walk and view the graph reuses
  → Decision: the countdown derives its history from git at every build because reading a day's `plan/` tree is a listing. The RFC history cannot follow it there: counting a day is a corpus pass, so its days are counted at regeneration and cached
  → Constraint: the countdown's far-to-near scale colors its cells by completion. The RFC history's curves take none of it: "A color names what the measure MEANS, never how well Ze scores on it" ("Quality pages"). The compliance curve takes the page's color for proven MUSTs, `--green` (`.rfc-seg-ze-proven`). The homepage graphs keep the card's `--release-figure-3`. Neither declares a color of its own
- [ ] `website/AI.md`, "Owner rulings" - what Thomas fixed about the homepage RFC panel and the countdown's colors
  → Constraint: the homepage RFC panel "gives two figures", pinned by `TestHomeRFCPanelStatesBothSharesAndWhatEachCounts`. The two figures and their words stay as they are; Thomas chose on 2026-11-30 to add a graph of each figure per day under it (C-1), which adds an element and removes none. The graphs have their own ruling row, "The RFC card carries a graph of each of its two percentages per day", pinned by `TestTheRFCCardGraphsEachPercentageOncePublished`; this spec publishes the values they read
  → Constraint: every section drawn from a history file the build derives takes its figures through the `data-ze-history` markers, with no second marker family (the countdown's ruling of 2026-11-29). The homepage graphs read the RFC history file's view through those markers, as the RFC compliance page's graph does
  → Constraint: the far-to-near scale is the countdown cells' ruling, pinned by `TestTheCompletionScaleRunsFromFarToNearThroughBlueAndGreen`; this spec uses none of it. The large figures' `--release-figure-*` stops are the figure gradient's ruling. The RFC card's graph reads one of them, `--release-figure-3`. The compliance curve reads the page's proven color `--green`, and neither adds a token

**Key insights:**
- The website source listing already skips git-ignored files: `trackedAndUntrackedSourceFiles` (`internal/le/site/build.go`) runs `git ls-files --cached --others --exclude-standard` in `website/`, and `stageSources` copies only that list into the artifact. A folder `website/.gitignore` names is therefore never staged, never published and never pushed.
- The site facts snapshot is the one existing site data file that records when it was produced (`generated_at`, `published_at`, `deriveSiteFacts` in `internal/le/site/facts.go`). `website/data/repo-facts.json`, `website/data/github-releases.json` and `test/health/latest.json` record no production time; `website/data/repo-history.json` records the commit of each measured day. None of them has an age rule.
- The heavy part is not `rfc.Check` alone: `rfc.Collect` plus `rfc.NewRenderInput`, which re-verifies every stored proof, runs eight times per full build (Current Behavior).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/site/actions.go` - `runBuild`: runs the feature-freshness pass (`freshness`, over `feature.StaleSupported`) before `Build`; a `producer` build (`runProducerBuild`) skips it
- [ ] `internal/le/site/build.go` - `Build`: `derived.EnsureAll`, `trackedAndUntrackedSourceFiles`, snapshot and seed from the published artifact (`snapshotArtifact`, `seedArtifact`, `pruneUnseededArtifact`, `cleanArtifact`), `stageSources`, `refreshNativeSurfaces` (which calls `publishRFCLedger`, `publishRFCData`, `publishSiteFacts`), then `renderProducers`, `writeProducerRecord`, `removeSourceOnly`, `writeArtifactIgnore`; `buildPaths` shares one test-health render per build through `sync.OnceValues` (`Paths.testHealth`)
- [ ] `internal/le/site/paths.go` - `ResolvePaths` (the default output is the gh-pages checkout), `sourceRoot` (`website/`), `sourceOnlyDirectories` and `sourceOnlyFiles`, which the comment calls defensive
- [ ] `internal/le/site/artifactignore.go` - `writeArtifactIgnore` writes the artifact's root ignore list with the fixed `artifactIgnoreContent`, and `publishedSourceOnly` reports any other content there
- [ ] `internal/le/site/rfccompliance.go` - `collectRFCCompliance`: `rfc.Collect`, `rfc.NewRenderInput`, then `rfc.Check(tree, nil)`; builds the `rfcCompliance` snapshot (gate verdict, violations, findings, satisfaction buckets, audit counts); `renderRFCCompliance` writes the compliance snapshot (`rfcComplianceSnapshot`), the aggregate page and one detail page per stem, reading the ledger and the figure set back from the output
- [ ] `internal/le/site/rfcledger.go` - `collectRequirementLedger`: `rfc.Collect`, `rfc.NewRenderInput`, `rfc.LoadExtractions`, `rfc.PriorityOf`; writes the requirement ledger (`rfcLedgerFile`), 22,860,346 bytes in the published artifact today
- [ ] `internal/le/site/rfcdata.go` - `collectRFCData`: `rfc.Collect`, `rfc.NewRenderInput`; `writeRFCData` replaces the per-RFC and per-profile directory (`rfcDataDir`), 279 files and about 252 KB today
- [ ] `internal/le/site/facts.go` - `factsFromRFCLedger`: `liveRFCLedger` (`rfc.Collect`) and `liveStemFigures` (`rfc.NewRenderInput`), the RFC keys of the site facts snapshot
- [ ] `internal/le/site/docs.go` - `liveDocSources`: the docs producer asks `rfc.StatusPage` for `docs/features/rfc-status.md`; `rfc.StatusPage` (`internal/le/rfc/render_ledger.go`) runs `Collect` and `NewRenderInput`
- [ ] `internal/le/site/health.go`, `internal/le/test/health/modes.go`, `internal/le/test/health/collect_rfc.go` - `testhealth.Render` → `build` → `collectRFC`: `rfc.Collect`, and `implementedSections` runs `rfc.NewRenderInput`; the health page and `factsFromTestHealth` share one call through `Paths.testHealth`
- [ ] `internal/le/feature/check.go`, `internal/le/feature/due.go` - `StaleSupported` → `checkOn`: `rfc.Collect` and `stemFigures` (`rfc.NewRenderInput`)
- [ ] `internal/le/rfc/check.go` - `Check` → `check`: its own `Collect`, the HEAD^ baselines, `loadDiscrimination`, `verifyDiscrimination`; `CheckReport` carries JSON tags
- [ ] `internal/le/rfc/check_compile.go` - `checkTagPackagesCompile` runs `go vet` over every package carrying an RFC tag under `vetTimeout` (fifteen minutes)
- [ ] `internal/le/rfc/check_baseline.go` - `headRevision`, `priorRevision`, `backlogRevision`: HEAD, HEAD^, origin/main
- [ ] `internal/le/rfc/register.go`, `internal/le/rfc/write.go` - the RFC derived artifacts; `rebuildLedger` → `IndexUpdate` → `Collect`, reached from `derived.EnsureAll` when one is absent
- [ ] `internal/le/site/checkout_test.go` - `shareCheckoutDerivations` replaces the live seams with one shared derivation per test binary; `sharedCompliance` runs `collectRFCCompliance`, and so `rfc.Check`, once per binary
- [ ] `internal/le/site/site_test.go` - `TestBuildRendersEveryPublishedRoute` calls `Build` over the real checkout into a temporary directory
- [ ] `.github/workflows/verify.yml` - the step "Lay the published site down beside the checkout" fetches the gh-pages branch and extracts it beside the checkout, so that `TestBuildRendersEveryPublishedRoute` can seed from it, as the step's own comment says; the workflow then runs the verify stages
- [ ] `website/.gitignore` - the website's own ignore list; it already ignores `tmp/` and `/assets/demos/`

The RFC corpus collections one full `./le site build` makes. The brief's
analysis named seven; reading the source finds eight, plus one conditional:

| # | Where | What it runs | Verified |
|---|-------|--------------|----------|
| 1 | `runBuild` → `feature.StaleSupported` → `checkOn` | `Collect`, `stemFigures` (`NewRenderInput`) | Yes. Not reached by `Build` alone or by a producer build |
| 2 | `publishRFCLedger` → `collectRequirementLedger` | `Collect`, `NewRenderInput` | Yes |
| 3 | `publishRFCData` → `collectRFCData` | `Collect`, `NewRenderInput` | Yes |
| 4 | `publishSiteFacts` → `factsFromRFCLedger` | `liveRFCLedger` (`Collect`), `liveStemFigures` (`NewRenderInput`) | Yes. The brief's `factsFromRFCLedger` and `liveStemFigures` are one collection |
| 5 | `factsFromTestHealth` and the health producer, one shared `testhealth.Render` | `collectRFC` (`Collect`), `implementedSections` (`NewRenderInput`) | Yes. Shared once per build by `Paths.testHealth` |
| 6 | docs producer → `rfc.StatusPage` | `Collect`, `NewRenderInput` | Yes. Not in the brief's list |
| 7 | rfc-compliance producer → `collectRFCCompliance` | `Collect`, `NewRenderInput`, `rfc.Check` | Yes |
| 8 | inside `rfc.Check` → `check` | its own `Collect`, baselines at HEAD^ and origin/main, the vet of every tagged package, the discrimination re-verification | Yes |
| 9 | `derived.EnsureAll` → `rebuildLedger` → `IndexUpdate` | `Collect`, only when an RFC derived artifact is absent | Yes, conditional. Whether the build reads any RFC derived artifact off disk is not verified: `liveDocSources` reads the status page live, and the shards are named only as link targets (`rfcShardPath`) |

**Behavior to preserve:**
- Every RFC page, mirror and data file the site publishes keeps its bytes for the same commit: `/quality/rfc-compliance/`, its detail pages, `/quality/rfc-compliance/profiles/`, `/reference/rfcs/`, the compliance snapshot, the requirement ledger, the per-RFC and per-profile data, the RFC and health keys of the site facts snapshot.
- `website/assets/js/rfc-figures.js` and `internal/le/site/llmsdata.go` keep reading the published paths they read today.
- `./le rfc check` is unchanged, and stays a stage of the verify engine (`rfcGateStages`).
- `./le site build producer` keeps rendering named producers over the existing artifact while the recording is fresh.

**Behavior to change:**
- The site build generates every RFC page and every published RFC data file from the recording, and runs no RFC collection or check when the recording is fresh.
- The build regenerates the whole recording when it is absent or its saved timestamp is over a week old, and says so before it starts.
- `./le site rfc-data` regenerates the recording on demand.
- The RFC pages state the date and commit of their data.

### Current behavior the history rests on

**Source files read for the history:**
- [ ] `internal/le/rfc/status.go` - `Collect`: parses every summary through `treePath`, a directory read, and returns every parse error in `ParseErrors`
- [ ] `internal/le/rfc/render.go` - `NewRenderInput`: refuses the whole corpus when `ParseErrors` is not empty ("refusing to publish an incomplete requirement population")
- [ ] `internal/le/rfc/implemented.go` - `ImplementedSectionsOf`, `ProvenPercent`, `ProvenBuiltPercent`: the proven MUST rows (`Sections.Must.Proven`), the MUST rows owed (`Kept`) and the MUST rows of what Ze builds (`Built`), and the two shares to one decimal
- [ ] `internal/le/site/facts.go` - `factsFromRFCLedger`: the homepage and site facts figures come from that same chain
- [ ] `internal/le/rfc/meta.go` - `retiredSupportLabels`, `refuseNearMiss`: a summary carrying a retired Support cell is a parse error
- [ ] `internal/le/rfc/evidence_layout.go` - `listEvidence`, `retiredLayoutErr`: a proof record or audit verdict in the one-file-per-RFC layout is refused by name
- [ ] `internal/le/rfc/carriers.go` - `FunctionalSuites`, `interopTrees`: the suite tables come from the running binary, never from the tree counted
- [ ] `internal/le/rfc/weekly_source.go` - `builtEndpointLe`, `runEndpointLe`: the update report counts each end of its range with that end's own le, built from an export, because "today's corpus readers refuse a past tree whose summary format changed since"
- [ ] `internal/le/repo/export/export.go` - `Commit`: materializes a commit into an empty directory through `git archive`, vendor included
- [ ] `internal/le/site/history/days.go` - `SelectDays`: one day per UTC author day of the first-parent history, raised so days never run backward, measured at the day's last commit
- [ ] `internal/le/site/history/sections.go` - `RulesIdentifier`: a digest of the declared rules, recorded in the size history file
- [ ] `internal/le/site/home_release_history.go` - `collectReleaseHistory`: resolves `HEAD`, walks `objects.FirstParents`, selects days with `SelectDays`, and reads each day's tree
- [ ] `internal/le/site/home_release.go` - `releaseHistoryArtifact`: `data/release-history.json`, the countdown's history file
- [ ] `internal/le/site/home_release_view.go` - `publishReleaseProgress`, `releaseViewOf`, `releaseViewTrendOf`: uncommitted and in progress in the working tree as this is written. The countdown computes every value it shows into the `view` section of its history file (each figure as the text the page prints, each curve as its path), writes the file with `writeNamedArtifact`, reads the view back with `readHistoryView` and fills its markup from it
- [ ] `internal/le/site/activityhistory.go` - `historyValueHTML`, `historyFigures.fillHTML`, `historyStrayMarker`: the `data-ze-history` text marker, its build-time fill and its refusals
- [ ] `internal/le/site/historyview.go` - `historyAttributeHTML`, `historyListHTML`, `historyFileHTML`, `historyFill`, `readHistoryView`: the marker's extension for a history file the build derives, uncommitted and in progress in the working tree as this is written. A marker names a value of the file's `view` section by a dotted subject and a field, as text, as an attribute (a path's `d`), or as a list whose rows are cloned from a template; an enclosing element names the file; the build fills each marker from the published file and `site.js` fills it again at load
- [ ] `internal/le/site/producer.go` - `namedArtifacts`: the published files that are not routes; `TestEveryNamedArtifactWrittenIsListed` refuses a written name the list lacks
- [ ] `internal/le/site/rfccompliance.go` - `rfcComplianceBody`: the page's sections in order; the headline cards are `rfcCardGrid`, directly before the gate verdict
- [ ] `internal/le/site/rfcreader.go` - `rfcCountingHistory`: the dated record of every change to how the figures are counted; its oldest entry is headed "Until 2026-10-31"
- [ ] `internal/le/site/homebody.go` - the `index4-rfc-panel` article of `homeTemplate`, headed "Mandatory RFC requirements proven": the two percentages `rfc.proven_percent` and `rfc.proven_built_percent`, each with the words saying what it counts, and in the working tree of 2026-11-30 a slot under each (`{rfc_graph_all}`, `{rfc_graph_built}`), uncommitted and in progress in the card's redesign
- [ ] `internal/le/site/home_rfc.go` - `homeRFCShareGraphs`, `rfcShareGraphMarkup`: uncommitted and in progress in the card's redesign as this is written. Each graph is an area path and a line path marked as values of the view of `data/rfc/history.json`, under a subject per percentage; the card draws no graph, and no frame, when the artifact holds no such file or its view holds no subject for the card, and the fill refuses a view that holds the subject and cannot answer one of its paths

What the history can and cannot count, each verified in git or at the reader
(the rows are in `docs/architecture/site-facts.md`, "Facts"):

| Question | Answer | Verified |
|----------|--------|----------|
| Can a past day be counted from git objects? | No. The counter opens a directory through `treePath`, so each day is counted over an export of its commit | Yes, at `Collect` and `listEvidence` |
| What does an old tree not carry with it? | The functional and interop suite tables: they come from the running binary, so a past tree is judged against today's suites | Yes, at `FunctionalSuites` and `interopTrees` |
| What happens to a day one summary of which does not parse today? | The whole day is refused: `NewRenderInput` answers nothing over a parse error, so the day has no figures | Yes, at `NewRenderInput` |
| Which days does today's counter refuse? | Every day before 2026-10-31. The tree of 7c22ceb0d0, the last commit of 2026-10-30, holds 215 summaries carrying a retired Support cell; the tree of 63e8d60686, the last commit of 2026-10-31, holds none, and no proof record in the retired layout | Yes, by `git grep` and `git ls-tree` over those two trees |
| Does today's counter answer 2026-10-31 and every later day? | Not known. No count has been run: an agent runs no build, and the two refusals above are the ones found by reading, not a proof that no third exists | No. The first implementation step counts each day and settles it (A-6) |
| Does the counted population change inside the window? | Yes, as data: summaries were walked, rows were re-annotated, and on 2026-11-23 superseded rows were credited and other rows left the denominator. Those are edits of the corpus, counted by one counter, so they are real movement of the figure | Read in the Counting history; not recounted |

**Behavior to preserve (history):**
- The headline figures of the RFC pages and the homepage RFC panel keep their values and their source: the history adds a series and changes no existing figure. The homepage panel keeps both figures and the words saying what each counts; the graphs sit under them.
- `./le site history update` and the size history file are unchanged; the RFC history is one more history file under the same marker, not a change to the first.
- The countdown's colors and its `--release-*` tokens keep their values. The graphs add no token: the compliance curve reads `--green`, the page's color for proven MUSTs, and the homepage graphs keep `--release-figure-3`.

**Behavior to change (history):**
- Regenerating the recording also counts the days of the history it does not hold under today's counting-rules identifier.
- Every build writes the history to the artifact as one file, and the RFC compliance page graphs it.
- The view of that file also publishes, for the homepage RFC card, each of the two percentages per day and the graph of each, so the card draws a graph under each of its two figures.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Site data files with an update command | `internal/le/site/facts` (`./le site facts update`, `website/data/repo-facts.json`), `internal/le/site/history` (`./le site history update`, `website/data/repo-history.json`), `internal/le/site/release` (`./le site release update`, `website/data/github-releases.json`); `docs/architecture/site-facts.md`, "Applying this to another generated file" | A number is derived once, by a command, into a committed data file the build reads instead of walking the tree | Extends: the same shape (one derivation, one file, one reader, one fix command, a dirty-tree warning). Adds the owner's age rule, which none of them has. Differs in two steps, both the owner's: the file is git-ignored rather than committed (D-1), and no gate compares it with HEAD, because the rule is age only; the lag is disclosed on the page instead |
| Site facts timestamps | `internal/le/site/facts.go`, `siteFacts.GeneratedAt`, `PublishedAt`, `deriveSiteFacts` | The one site data file that records inside itself when it was produced | Extends: the recording carries its saved time inside the file the same way (D-2) |
| The website's ignore list and the source listing | `website/.gitignore`; `internal/le/site/build.go`, `trackedAndUntrackedSourceFiles` (`git ls-files --cached --others --exclude-standard`), `stageSources` | Ignored files under `website/` are never listed, so never staged into the artifact | Extends: one new entry makes the recording folder ignored, and the existing listing keeps it out of the artifact with no new code |
| The source-only lists | `internal/le/site/paths.go`, `sourceOnlyDirectories`, `sourceOnlyFiles`; `removeSourceOnly` | A defensive list of website paths trimmed from the artifact before deployment | Extends: the recording folder is added to `sourceOnlyDirectories` as defence, so it is trimmed even if an ignore entry is ever lost |
| The published single homes of RFC values | `docs/architecture/site-facts.md`, "One published copy of each value", "RFC completion data"; `ai/META-DECISIONS.md`, "Website design" | The per-RFC and per-profile data, the site facts snapshot, the compliance snapshot and the requirement ledger each publish their values once | Extends: they stay the published homes, now generated by every build from the recording. The recording is never published, so no value has a second public copy |
| Reading the last published artifact | `internal/le/site/build.go`, `lastPublished`, `snapshotArtifact`, `seedArtifact`, `cleanArtifact` | Every build snapshots the published artifact and seeds the output from it | Does not apply as the recording's carrier: `cleanArtifact` removes every entry of the output but `.git` when no previous artifact exists, and a build into another output (the `output` keyword, a test's temporary directory) would not find a file kept in the gh-pages checkout |
| The artifact's ignore list | `internal/le/site/artifactignore.go`, `writeArtifactIgnore`, `artifactIgnoreContent`, `publishedSourceOnly` | Each build writes the gh-pages root ignore list with fixed content and reports any other content as a leak | Does not apply: ignoring a folder in the gh-pages checkout would need that fixed content and its check changed |
| Derived artifacts with invalidation | `internal/le/derived`, `Artifact`, `EnsureAll`, `WriteAtomic` | A pure function of the tree, untracked, deleted by any write to an input, rebuilt by its reader | Does not apply as the carrier: an artifact any RFC summary or tagged test write deletes would regenerate on nearly every build, which is the cost the age rule removes, and a derived artifact has no age by design. `WriteAtomic`'s one-rename publication is reused, so the recording is always whole |
| One reading shared per build | `internal/le/site/build.go`, `buildPaths`, `Paths.testHealth` (`sync.OnceValues`) | Every page that states a test count shares one test-health render | Extends: the recording is read once per build the same way and handed to every RFC producer and to `publishSiteFacts` |
| The producer record | `internal/le/site/producer.go`, `producerRecordDirectory` (`tmp/site`), `writeProducerRecord` | Records which routes each producer wrote, per build, in the checkout's `tmp/` | Does not apply: a per-build bookkeeping record under the checkout's scratch, while the recording is the website's own data, kept beside it by the owner's decision |
| RFC derived artifacts | `internal/le/rfc/register.go` (ledger files, `standards/rfc/requirements/` shards), `standards/rfc/discrimination/` | The repository's own Markdown ledger and shards; the discrimination records are inputs of the check | Does not apply as the recording: they are repository Markdown, not the site's JSON projections, and the discrimination records are what the check reads, not what it answers. Whether the build still needs `EnsureAll` to rebuild the RFC ones is open question Q-6 |
| The RFC check and its report | `internal/le/rfc/check.go`, `Check`, `CheckReport` (JSON-tagged) | `./le rfc check` and `collectRFCCompliance` run it | Extends: the regeneration calls it once and records the parts the page shows; `CheckReport` already serialises, so the gate half needs no new type |
| The live seams of the site package | `liveRFCCompliance`, `liveRequirementLedger`, `liveRFCData`, `liveRFCLedger`, `liveStemFigures`, `liveDocSources`, `liveTestHealth`; `internal/le/site/checkout_test.go`, `shareCheckoutDerivations` | Each RFC producer derives live through its own seam; tests replace each seam | Replaces: the production RFC seams read the recording; the live derivations move behind one regeneration seam, called only by the age rule and the command. Tests replace that one seam |
| The build clock | `internal/le/site/footer.go`, `buildClock` | The publication time of one build, a variable a test fixes | Extends: the age is measured against `buildClock`, so a test fixes the day |
| The `le site` action table | `internal/le/site/actions.go`, `actions`; the `talk` verb with `Does: "update"` | Declares every `./le site` verb; help, completion and `le help ai` derive from it | Extends: `./le site rfc-data` is one more action in this table |
| The feature-freshness pass | `internal/le/site/freshness.go`, `feature.StaleSupported` | Warns about stale feature evidence before a full build | Does not apply: it renders no page, and keeping it in the build is decision 3 of `plan/handover/site-one-page-build.md`, which the owner has not taken |
| The one RFC counter | `internal/le/rfc`: `Collect`, `NewRenderInput`, `StemFiguresOf`, `ImplementedSectionsOf`, `ProvenPercent`, `ProvenBuiltPercent`; `internal/le/site/facts.go`, `factsFromRFCLedger` | Answers the proven MUST rows, the MUST rows owed, the MUST rows of what Ze builds and the two shares, for one directory tree | Extends: the history calls the same chain over an export of each day's commit. No second counter, and no percentage computed anywhere else |
| Materializing a commit | `internal/le/repo/export`, `Commit` | Extracts one commit's tree into an empty directory through `git archive` | Extends: each day to count is exported with it, one at a time, and the directory is removed once the day is counted |
| Day selection of a first-parent history | `internal/le/site/history/days.go`, `SelectDays`; `objects.FirstParents` | One day per UTC author day, at the day's last first-parent commit; used by the size history, the countdown and the scenario history | Extends: the RFC history takes its days and their commits from it, unchanged |
| A history derived from git at every build | `internal/le/site/home_release_history.go`, `collectReleaseHistory`; `internal/le/site/home_interop_history.go`, `collectInteropHistory` | Reads each day's tree listing in the build, so no file is recorded and no command updates it | Does not apply as the carrier: those read a listing, which is rendering data. Counting a day is a corpus pass over an export, a check by the owner's rule, so it cannot run in a build that finds the recording fresh |
| A rules identifier that forces a whole recount | `internal/le/site/history/sections.go`, `RulesIdentifier`, `CountingRulesVersion`; `docs/architecture/site-facts.md`, "Size history" | The size history file records a digest of its declared rules; a file measured under other rules is refused until the whole history is measured again | Extends the rule, with another derivation: the RFC counter's rules are not a declared table, so its identifier is the launcher's input key of the running le (next row). A day held under another identifier is counted again, never drawn |
| The launcher's input key | `le`: `le_inputs`, `le_input_key`, `build_staging`; `ai/doors/le-tooling.md`, "Who depends on it from outside" | Each le build is keyed by the git object ids of le's inputs at the commit built, and the key is written to the file `inputs` beside the binary. A commit that changes no input reuses its parent's build | Extends: the regeneration reads that file as the counting-rules identifier. It names the whole of what the running counter was built from, so the identifier cannot miss a package the counter reaches, and the launcher itself is unchanged |
| A committed history file with `update` and `check` commands | `internal/le/site/history` (`./le site history update`, `./le site history check`, `website/data/repo-history.json`) | The size history is measured by a command into a committed file a verify stage judges | Does not apply: the owner put the RFC data in a git-ignored folder that is never pushed (D-1), and a committed RFC history would be a second home of RFC figures with a second command beside `./le site rfc-data` (Design presentation, "Alternatives set aside") |
| Counting a past commit with that commit's own le | `internal/le/rfc/weekly_source.go`, `builtEndpointLe`, `runEndpointLe`; `export.BuildLe` | The update report builds the le of each end of its range from an export and reads the figure that end published | Does not apply: it answers each day's figure as that day's counter gave it, which is a series counted many ways. Thomas chose the recount with today's rules ("1 recompute") |
| The history marker and its view | `internal/le/site/historyview.go` (`historyFileHTML`, `historyAttributeHTML`, `historyListHTML`, `readHistoryView`, `historyView.fillHTML`), `internal/le/site/activityhistory.go` (`historyValueHTML`, `historyStrayMarker`); `website/assets/js/site.js` | A history file carries a `view` section of display strings; markers name its values as text, attributes or list rows; the build fills them from the published file and `site.js` refills them at load. In progress, uncommitted, for the countdown and the scenario card (decision E) | Extends: the RFC history is one more history file with a view. It adds no marker form and no script; a form the graph needs and the extension lacks is added to the extension |
| The homepage RFC card and its graph slots | `internal/le/site/homebody.go`, the `index4-rfc-panel` article of `homeTemplate`; `internal/le/site/home_rfc.go`, `homeRFCShareGraphs`, `rfcShareGraphMarkup`; `website/AI.md`, "Owner rulings", the homepage RFC panel row | States the two percentages from the site facts. In the redesign in progress, a slot under each takes a graph whose paths are markers into the view of `data/rfc/history.json`, and draws nothing while no such view is published | Extends: the history's view publishes the values those slots name, so the card's graphs come from the one history and no second series or counter exists. This spec writes no markup of the card: its redesign owns it |
| The count graph's path writer | `internal/le/site/home_interop.go`, `countSparkline` (and `interopSparkline` over it) | Answers a day-by-day series of integers (`[]*int`) as an area path and a line path on a 100 by 30 canvas, from a floor to the highest day; a nil day breaks both paths and is never drawn at the floor. A run of one day is a zero-width path that draws nothing, and only a series with no counted day answers empty paths | Extends: the homepage card's two graphs are written by it, with no second path writer. Nothing computes a percentage outside the one RFC counter: each recorded day stores the counter's own two one-decimal texts (`ProvenPercent`, `ProvenBuiltPercent`, as it prints them), and each day's value of the series is that stored text read as tenths, a reading and not a computation, so the line's last point and the figure above it are one value (AC-30); a refused day is a nil day, so the gap is the existing break (AC-31); the floor is the series' lowest counted day, as the test layer cards draw. Because a run of one day is not empty, the RFC history's writer decides drawability itself: it publishes empty paths until two adjacent days are counted (G-12, AC-32) |
| The countdown's digit guard | `internal/le/site/historyview_test.go`, `TestNoCountdownDigitStandsOutsideAMarker`, over `historyVisibleDigits` and `historyOutsideTemplates` | Fails when any digit of the countdown section, in its text, a `title` or an `aria-label`, stands outside a history marker, and plants a plain figure to prove the walk can fail | Extends: AC-26 is proven the same way over the RFC compliance section and the homepage RFC graph markup. `./le site check`'s `plain-figures` guard does not apply as that proof: it matches only values of `data/site-facts.json` (`publishedFigures`, `plainFiguresOfArtifact`, `internal/le/site/plaintext.go`) |
| A history derived for a homepage card, with a view | `internal/le/site/home_testlayers.go`, `collectTestHistory`, `homeTestLayers`, `testHistoryArtifact` (`data/test-history.json`) | Derives a series per day, computes the view (each graph's area and line through `countSparkline`, each figure as text), writes the file with `writeNamedArtifact`, reads the view back and fills the card | Follows it as the precedent for the homepage half: the RFC history's view gains the card's entries in that shape, written once and read back. It differs only in where the days come from: counted at regeneration and carried in the recording, because counting a day is a check |
| The countdown's publish, read back and fill | `internal/le/site/home_release_view.go`, `publishReleaseProgress`, `releaseViewOf`, `releaseViewTrendOf` | Computes every displayed value once into the view, writes the file, reads the view back and fills the section's markup | Extends by taking the same sequence for the RFC history's section, so the two graphs are built one way |
| The homepage RFC graph's color | `website/assets/css/30-components.css`, `.site-home .rfc-share-trend` (`--f: var(--release-figure-3)`), with `.scenario-spark-line` and `.scenario-spark-area` colored from `--f`; `website/AI.md`, "Owner rulings", the figure gradient row | Draws each of the card's graphs in one figure color, the same on every day | Extends, for the homepage only: the card's two graphs keep this color, which the card's owner ruling owns (`website/AI.md`, "Owner rulings", the RFC card's graph row). No day is colored by its figures. The countdown's far-to-near completion scale does not apply: "A color names what the measure MEANS, never how well Ze scores on it" (`docs/contributing/gh-pages.md`, "Quality pages") |
| The RFC pages' color for proven MUSTs | `website/assets/css/30-components.css`, `.rfc-seg-ze-proven` (`background: var(--green)`); `docs/architecture/site-facts.md`, "RFC completion data", the segment colors | Colors the proven segment of every MUST bar and overview bar of the RFC pages | Extends: the compliance curve counts proven MUSTs, so it is drawn in `--green`, the color that already means proven on that page, the same on every day. Its count includes the OS verified rows, whose own segment is the lighter `--green-soft`. Green names "proven" for both, and the curve does not split them |
| The published files that are not routes | `internal/le/site/producer.go`, `namedArtifacts`, `TestEveryNamedArtifactWrittenIsListed` | `./le site check` reports a listed file the artifact lacks | Extends: the history file is listed |
| The per-RFC data directory | `internal/le/site/rfcdata.go`, `writeRFCData`; `docs/architecture/site-facts.md`, "RFC completion data" | `data/rfc/` is removed and written whole each build and holds every file its index names and nothing else | Extends: the history is RFC completion data, so it is published in that directory, as `data/rfc/history.json`, the path the homepage card already reads (`rfcHistoryArtifact`, `internal/le/site/home_rfc.go`). Two contracts follow (AC-34). Order: the build's history step writes the file after `writeRFCData` has removed and rewritten the directory, and before any producer reads it, so the history is that build's own file and outlives no build. Index: the history is the one file of the directory the index does not name, exempted by that one path, so the readers of the index's files (`rfc-figures.js`, `rfcFigureSet`), which take their stems from the index and never list the directory, never read it as an RFC, and the walks that hold the directory to its index (in `internal/le/site/rfcdata_test.go`) exempt that path and no other. A summary stem `history`, whose file would be the same path, is refused by name |
| A trend series in the site facts | `docs/architecture/site-facts.md`, "One published copy of each value", the `health_trends.<series>` row | The health page draws a line from samples recorded at each `./le test health update` | Does not apply: that is a series of figures as each sample recorded them, the form Thomas set aside for the RFC figures, and decision E routes a graph's figures through the history markers |
| The Counting history | `internal/le/site/rfcreader.go`, `rfcCountingHistory`; `plan/records/rfc-counting-history.md` | Records each change to how the figures are counted, with its date and reason | Extends: the page's text beside the graph says every day is counted again with today's rules, and the record gains that sentence. The note itself is unchanged, because the graph changes no counting rule |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Before you write code in a subsystem | the door every change reads | "Grep for the pattern that already exists before you design one" | agrees | Every part of the history is an existing mechanism named in Existing Mechanisms: the counter, the export, the day selection, the history marker, the page's proven color and the homepage graph's color |
| `ai/doors/le-tooling.md` | Boundaries | the door covering the files under `internal/le/site/` and `internal/le/test/health/` | "An action stays callable as Go and answers through the shared renderer" | agrees | `./le site rfc-data` is one action of the `site` table answering a structured report; the history adds no command |
| `ai/doors/le-tooling.md` | Who depends on it from outside | a mechanism the design reuses, added beyond the derivation | "keyed by the git tree hash of le's inputs" | agrees | The counting-rules identifier is that key, read from the running build; the design changes nothing in how the launcher builds or keys le |
| `docs/architecture/site-facts.md` | Facts | a fact the design rests on | "The RFC counter is not the source of `internal/le/rfc` alone: that package calls `internal/le/linuxlimit` to parse the Linux limit register, which decides whether a `{linux-limit}` row is owed, and `internal/le/rfc/graph`, `testfunctional` and `interoplab`, so a change in any package it reaches can change a count" | agrees | The identifier is not a digest of one package: it is the key of everything the running le was built from |
| `docs/architecture/site-facts.md` | Facts | a fact the design rests on | "The launcher records, beside each le it builds, the key of that build's inputs: the git object ids of `internal`, `cmd`, `pkg`, `api`, `vendor`, `go.mod`, `go.sum`, `feature-gates.txt` and `feature-tags` at the commit built, in the file `inputs` of the build's directory under `bin/builds/`. A commit that changes no input has its parent's key" | agrees | The regeneration reads that file; a day is carried only under the same key |
| `ai/META-DECISIONS-SITUATIONAL.md` | Website design | an owner rule, added beyond the derivation | "including producing the weekly update, always regenerates the file," | agrees | G-4b and AC-27: every publication rebuild runs `./le site rfc-data` before its full build, as it runs the other recorder commands; the weekly update is one such rebuild (D-6). A build cannot know its purpose, so the step lives where the publication is prepared, never in a keyword of the build |
| `website/AI.md` | Website architecture | the `// Design:` page of `internal/le/site/build.go` and of the other site sources | "never through `rfc.Check`" | agrees | No build step of a fresh recording runs the RFC check or a corpus collection, the history included |
| `website/AI.md` | Website architecture | a page this spec modifies | "per build by `publishRFCLedger` (`internal/le/site/rfcledger.go`), from one" | departs | The ledger stops being derived by every build: the build writes it from the recording, and the derivation runs only when the recording is regenerated. Thomas ordered it (`ai/META-DECISIONS-SITUATIONAL.md`, "Website design") |
| `website/AI.md` | Owner rulings | the `// Design:` page of the site sources | "The homepage RFC panel gives two figures, the exact one-decimal values, each saying what it counts." | agrees | The two figures, their exact one-decimal values and the words saying what each counts stay as they are, from the same site facts. Thomas chose on 2026-11-30 to add, under each figure, a graph of that figure per day (C-1, D-7): it adds an element and removes none, and its newest point is the figure above it on a clean tree (AC-30). The graphs are fixed by their own ruling row, judged in the row that cites it below |
| `website/AI.md` | Owner rulings | the `// Design:` page of the site sources | "The markers are the existing `data-ze-history` ones, extended with an attribute form and a list form: no second marker family is added beside them." | agrees | The ruling covers "every later section drawn from a history file the build derives". The RFC compliance page's graph and the homepage card's two graphs are each such a section: their values are in the view of `data/rfc/history.json` and reach the page only through those markers |
| `website/AI.md` | Owner rulings | the `// Design:` page of the site sources | "Each cell is colored on one scale from far (orange, pink) through violet to near completion (blue, green), in both themes" | agrees | The ruling colors the countdown's cells by completion, and no cell of the countdown changes. The RFC history's curves are not cells and take none of that scale. The compliance curve is drawn in `--green`, the page's color for proven MUSTs, and the homepage graphs in `--release-figure-3` (AC-22), each in one color on every day, so no day is graded |
| `docs/architecture/site-facts.md` | Not every fact can be committed | a page this spec modifies | "No copy. A second record of one fact is the drift this pattern removes" | departs | The recording is a second record of the RFC figures, kept out of git and never published, with its date stated on the page. Thomas ordered it (`ai/META-DECISIONS-SITUATIONAL.md`, "Website design") |
| `docs/architecture/site-facts.md` | One published copy of each value | the `// Design:` page of `internal/le/site/rfcdata.go` | "A value printed as plain text is a second copy the file cannot update." | agrees | Every figure of the graph is published once, in `data/rfc/history.json`, and the page shows it only inside a history marker |
| `docs/architecture/site-facts.md` | The pattern | a page this spec modifies | "The result lands in a committed file." | departs | Before: the pattern a site data file follows is a derivation into a committed file, with one gate (`./le site facts check`, a stage of `./le verify`) and one fix, and "the pair is the point: a generated file nobody gates goes stale in silence". After: the RFC recording follows the derivation, the one reader and the one fix (`./le site rfc-data`), and departs from the other two steps. It is git-ignored rather than committed, because Thomas asked for "a folder which is git ignored on the website where we put that data so it doesn't get pushed" (D-1). No gate compares it with `HEAD`, because the site is never generated by CI ("we do not get the CI to generate the site", D-5) and the owner's rule is age only. What replaces the gate is the age check: a build that finds the recording absent or seven days old or more regenerates it whole (D-2, D-4, AC-2, AC-3). A build refuses a recording it cannot read, naming `./le site rfc-data` (AC-4), and every RFC page states the recording's date, its commit and any uncommitted work, so the lag is disclosed and never silent (AC-7, AC-28). The section gains a paragraph naming the recording as the instance that is aged rather than gated |
| `docs/architecture/site-facts.md` | Applying this to another generated file | a page this spec modifies | "Write the result to a committed file, with a category and a source sentence" | departs | Before: the steps for another generated file are a committed file (step 3), a `<area> update` and `<area> check` pair (step 4), a `./le verify` stage (step 6), and a check that judges a commit (step 7). After: the RFC recording takes steps 1, 2 and 5 and replaces 3, 4, 6 and 7, for the reasons and with the age check, the refusal and the stated date given in the row above on "The pattern" (D-1, D-5). The file is git-ignored, and there is one `./le site rfc-data` with `Writes: true` and no `check`. No verify stage exists for it, and nothing judges a commit against it. The section gains a sentence naming that exception and where it is described |
| `docs/architecture/site-facts.md` | RFC completion data | anchored to `internal/le/site/rfcdata.go` | "whole on every build, so no file outlives the index that names it." | departs | Before: `writeRFCData` removes `data/rfc/` and writes it whole, and the directory holds only the files its index names. After: it also holds `data/rfc/history.json`, which the index does not name: the build's history step writes it after `writeRFCData` in the same build (AC-34), so the directory is still whole on every build and no file in it outlives the build that wrote it. The sentence is rewritten to say so, and the section's file table gains the history's row. The history lives there because the owner's rule puts RFC completion data under `data/rfc/` (`ai/META-DECISIONS-SITUATIONAL.md`, "Website design") |
| `docs/architecture/site-facts.md` | Size history | a page this spec modifies | "rule change is made on purpose and followed by a whole-history run." | agrees | A changed counting-rules identifier counts every day of the RFC history again |
| `docs/architecture/site-facts.md` | Facts | a fact the design rests on | "The RFC counter reads a directory on disk, never git objects: every input is opened through `treePath`, so a past day is counted only over an export of its commit" | agrees | Each day is exported with `export.Commit` and counted there |
| `docs/architecture/site-facts.md` | Facts | a fact the design rests on | "The RFC counter takes the functional and interop suite names from the running binary (`testfunctional.GatingNames`, `interoplab.CatalogSuites`), so a past tree is judged against today's suite tables" | agrees | The two suite tables are part of the counting-rules identifier, so a suite change counts every day again |
| `docs/architecture/site-facts.md` | Facts | a fact the design rests on | "`rfc.NewRenderInput` answers nothing for a tree in which one summary does not parse, so a day today's counter refuses is refused whole and has no figures" | agrees | A refused day is recorded with the counter's reason and no figure, and drawn as a gap |
| `docs/architecture/site-facts.md` | Facts | a fact the design rests on | "Today's counter refuses the tree of every day before 2026-10-31: until 697558b8ae the summaries carried the retired `Support status`, `Support coverage` and `Support remaining` Meta rows, which `refuseNearMiss` refuses by name" | agrees | The history starts on 2026-10-31, declared once |
| `docs/architecture/site-facts.md` | Facts | a fact the design rests on | "Until dcc219072a (2026-10-23) proof records and audit verdicts were one file per RFC, a layout `listEvidence` refuses by name" | agrees | A second reason no day before 2026-10-31 is attempted |
| `docs/architecture/site-facts.md` | Facts | a fact the design rests on | "Today's counter answers the tree of 2026-10-31 and of every later day" | agrees | Unverified, and listed under Choices for Thomas (C-3). The design does not depend on it being true of every day: a day the counter refuses is a gap (G-9, G-12), and when 2026-10-31 itself is refused every line starts on the first counted day after it, which the pages name (AC-20, AC-33) |
| `docs/contributing/gh-pages.md` | Quality pages | a page this spec modifies | "The RFC compliance report reads `internal/le/rfc`: `Collect` for the" | departs | The report reads the recording; `Collect`, `NewRenderInput` and `Check` run only when the recording is regenerated. Thomas ordered it (`ai/META-DECISIONS-SITUATIONAL.md`, "Website design") |
| `docs/contributing/gh-pages.md` | Homepage countdown to the first release | the `// Design:` page of `internal/le/site/home_release_view.go` | "day selection of the size history (`sitehistory.SelectDays`). A release spec" | agrees | The RFC history selects its days the same way |
| `docs/contributing/gh-pages.md` | Homepage evidence cards | a page the homepage RFC card's redesign writes, added beyond the derivation | "`home.all` and `home.built`, each an `area` and a `line` path on a 100 by 30" | agrees | The history's view publishes what the card's slots name, a graph per percentage, and publishes no entry for the card while no day is counted, which the page says draws no graph and no frame. The paths are broken at every refused day (AC-31). The page describes a redesign in progress; the website phase re-reads it once it lands (A-10) |
| `docs/architecture/testing/test-health.md` | Publication | a page this spec modifies | "Markdown for the tree being built and writes neither file. The site builder" | departs | The health page's two RFC metrics come from the recording, not from the tree being built (Q-5); every other metric still comes from the tree. The health page states the recording's date and commit beside those two metrics (AC-28), so it never presents a recorded figure as a figure of the tree it was built from, which is the failure that section names |
| `docs/contributing/rfc-conformance-gates.md` | The artifacts | a page this spec modifies | "re-verified against the tree. `internal/le/site/rfcledger.go` derives it, and" | departs | The published state of each stored proof is as of the recording, whose date the page states |
| `ai/META-DECISIONS-SITUATIONAL.md` | Website design | an owner rule, added beyond the derivation | "Building the website renders data; it never runs a check." | agrees | Days are counted only by the regeneration; a build with a fresh recording exports nothing and counts nothing |
| `ai/META-DECISIONS-SITUATIONAL.md` | Website design | an owner rule, added beyond the derivation | "An update report compares a figure with an earlier report only when both" | agrees | Every day drawn was counted by one counter, named by the counting-rules identifier |
| `ai/META-DECISIONS-SITUATIONAL.md` | Website design | an owner rule, added beyond the derivation | "Every website value that changes over time (counts, percentages, release" | agrees | Both clauses hold. One copy of each value: the history is one published JSON file, and `site.js` fills the page from it. Its location: the history is RFC completion data, so it lives under `data/rfc/`, as `data/rfc/history.json`, the path the homepage card already reads (`rfcHistoryArtifact`, `internal/le/site/home_rfc.go`); the per-RFC and per-profile files stay one per RFC and one per profile beside it, and the history is one file for the whole corpus over time, as `data/rfc/index.json` is one for the whole corpus today. The compliance page's newest-day proven count (`data/rfc/history.json`) and `rfc.proven` (`data/site-facts.json`) are two values, not two copies of one: the first counts the last commit of `HEAD`'s newest day, the second the tree the recording was taken from. They are equal on a clean tree (AC-25), and differ only by uncommitted work, which the page's date line names (R-12) |
| `ai/META-DECISIONS-SITUATIONAL.md` | Website design | an owner rule, added beyond the derivation | "The file lives in a git-ignored folder of the website, so" | agrees | The counted days are cached in that file and nowhere else |
| `docs/contributing/gh-pages.md` | Quality pages | a page this spec modifies | "No RFC page states a ceiling or a proven percentage: every page reads its" | agrees | The RFC compliance page's graph states the proven MUST count only, per day and as its newest and first figures (G-8, AC-20); it prints no percentage. The two proven percentages and their graphs appear on the homepage card alone, which states them by its own owner ruling |
| `docs/contributing/gh-pages.md` | Quality pages | a page this spec modifies | "figures from `data/rfc/`, as above." | agrees | Every RFC page still reads its figures from `data/rfc/`: the per-RFC and per-profile figures from the files the index names, and the compliance page's section "Proven requirements over time" from `data/rfc/history.json`, which lives in that directory (`rfcHistoryArtifact`, `internal/le/site/home_rfc.go`), so the sentence stays true as written |
| `docs/contributing/gh-pages.md` | Quality pages | a page this spec modifies | "A section with nothing to show says so in one sentence." | agrees | A history that is not drawable gives a section of one sentence. That covers every day refused, no day from 2026-10-31 on yet, or counted days of which no two are adjacent (G-12). The sentence says no day could be counted yet since the start day, or that a curve needs two adjacent counted days and names the counted days there are. The refused days, if any, follow with their reasons. No empty curve and no first or newest day is drawn (AC-32) |
| `docs/contributing/gh-pages.md` | Quality pages | a page this spec modifies | "Neither page computes a figure of its own." | departs | Before: neither quality page computes a figure; each prints what the package that owns its numbers answers. After: the RFC compliance page's section "Proven requirements over time" prints figures the site package computes from the recording's history when it writes the view: the count of days that could not be counted (AC-21), and the first and the newest counted day it picks as where the lines begin and end (AC-20, AC-33). Every proven count it prints is still the RFC counter's own. The sentence is rewritten to name that exception |
| `docs/contributing/gh-pages.md` | Quality pages | a page this spec modifies | "Requirement buckets tape and table, and every percentage left the index with" | agrees | No percentage returns to the index, and no share returns in another form: the proven-count curve is drawn in one color on every day (AC-22) |
| `docs/contributing/gh-pages.md` | Quality pages | a page this spec modifies | "A color names what the measure MEANS, never how well Ze scores on it." | agrees | The compliance curve counts proven MUSTs, so it is drawn in `--green`, the color the page already gives proven MUSTs (`.rfc-seg-ze-proven`). The homepage RFC graphs keep `--release-figure-3`, the card's color. No day's color depends on its count or its share, and no completion scale is used (G-8, AC-22) |
| `docs/contributing/gh-pages.md` | Quality pages | a page this spec modifies | "publishes no proof percentage: its sections count the MUST rows of the walked" | agrees | The index still publishes no proof percentage; the homepage card, which this paragraph says states the two, is where their graphs go |
| `docs/contributing/gh-pages.md` | Quality pages | a page this spec modifies | "rendered from the tree being built, through the two packages that own those" | departs | Before: both quality pages are rendered from the tree being built. After: the RFC compliance page, and the health page's two RFC metrics, are rendered from the recording, which states its date and commit; the rest of the health page still comes from the tree. Thomas ordered it (`ai/META-DECISIONS-SITUATIONAL.md`, "Website design") |
| `docs/contributing/gh-pages.md` | Quality pages | a page this spec modifies | "asks `rfc.StatusPage` for it instead. The renderer, the link rewriting and the" | departs | Before: the build asks `rfc.StatusPage` for `docs/features/rfc-status.md` live, through `liveDocSources`. After: the status Markdown is part of the recording, and `liveDocSources` answers it from there; `rfc.StatusPage` runs only at a regeneration |
| `docs/contributing/gh-pages.md` | Quality pages | a page this spec modifies | "`rfc.PriorityOf` over the same render input. It is one reading of the checkout through" | departs | Before: the requirement ledger is one reading of the checkout per build. After: it is read from the recording at every build; the reading of the checkout happens once per regeneration |
| `docs/contributing/gh-pages.md` | Quality pages | a page this spec modifies | "pays for that once and publishes the verdict it answers." | departs | Before: the aggregate page runs `rfc.Check` once per build. After: no build runs it while the recording is fresh; the regeneration runs it once and the page publishes the recorded verdict with the recording's date |
| `docs/contributing/gh-pages.md` | Homepage evidence cards | a page the homepage RFC card's redesign writes, added beyond the derivation | "canvas, as `countSparkline` writes them. No build publishes that file yet, so" | departs | Before: no build publishes `data/rfc/history.json`, so the card's slots are empty. After: every build publishes it, and the card draws a graph once its history is drawable (AC-29, AC-32). The sentence is rewritten to say so |
| `docs/contributing/gh-pages.md` | Homepage evidence cards | a page the homepage RFC card's redesign writes, added beyond the derivation | "subject until its history holds two adjacent counted days: `countSparkline`" | agrees | The writer publishes a subject's `area` and `line` paths empty until the history holds two adjacent counted days (G-12, AC-32), and the card then shows no frame. Two counted days split by a refused day are two runs of one day, each a zero-width path, so the history is not yet drawable |
| `website/AI.md` | Owner rulings | the `// Design:` page of the site sources | "The RFC card carries a graph of each of its two percentages per day, under the percentage" | agrees | The ruling, pinned by `TestTheRFCCardGraphsEachPercentageOncePublished`, fixes the card's two graphs and that a build publishing no history draws none. This spec publishes the values those graphs read (AC-29 to AC-33) and changes no part of the ruling |
| `website/AI.md` | Website architecture | the `// Design:` page of the site sources | "from one input and `_sources` names that input. Two of them are not derived" | departs | Before: two sets of site facts are not derived from the tree being built (the star count, the command and configuration counts). After: a third set joins them, the RFC keys, derived from the recording, which can be up to a week old and of another commit; their `_sources` entry names the recording, its saved time and its commit (AC-6), and the paragraph says so. Thomas ordered the recording (`ai/META-DECISIONS-SITUATIONAL.md`, "Website design") |
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of `internal/le/site/facts/` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Tooling that renders the website; no configuration, commit or data plane is touched |
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of `internal/le/site/facts/` | "A configuration that holds such a mismatch is refused at daemon start" | agrees | No daemon start, commit, reload or validate path is touched |
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of `internal/le/site/facts/` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall verifier or YANG annotation is touched |
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of `internal/le/site/facts/` | "Every data-plane selector names the plane it programs" | agrees | No data-plane selector is added or named |
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of `internal/le/site/facts/` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP code is touched |
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of `internal/le/site/facts/` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No policy chain is touched |
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of `internal/le/site/facts/` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No policy chain is touched |
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of `internal/le/site/facts/` | "Within an export chain, explicit next-hop sets" | agrees | No policy chain is touched |
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of `internal/le/site/facts/` | "Explicit next-hop addresses in `policy { modify <name> { set { next-hop <ip>; } } }`" | agrees | No policy configuration is touched |
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of `internal/le/site/facts/` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No route handling is touched |
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of `internal/le/site/facts/` | "Every automatic filter-chain member Ze inserts" | agrees | No filter chain or `\| implied` display is touched |
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of `internal/le/site/facts/` | "Ze always starts." | agrees | No daemon service is touched; the site build refuses an unreadable recording, which is development tooling, not a service of `ze` |
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of `internal/le/site/facts/` | "The rule of 2026-11-23 above" | agrees | No daemon start path is touched |
| `docs/architecture/third-party-credits.md` | Design decisions | anchored to `internal/le/site/dependencies.go` | "Credit what ships" | agrees | No work is added to or removed from what ships: the change is development tooling and site data |
| `docs/architecture/third-party-credits.md` | Design decisions | anchored to `internal/le/site/dependencies.go` | "Each credit carries name, version, licence, copyright holder and the why sentence" | agrees | No credit is added or changed |
| `docs/architecture/third-party-credits.md` | Design decisions | anchored to `internal/le/site/dependencies.go` | "The curated list stays `website/data/dependencies.json`" | agrees | The list is not touched |
| `docs/architecture/third-party-credits.md` | Design decisions | anchored to `internal/le/site/dependencies.go` | "The appliance image's own contents are a spec of their own" | agrees | The appliance image is not touched |
| `docs/architecture/third-party-credits.md` | Design decisions | anchored to `internal/le/site/dependencies.go` | "The router's web interface gets no dedicated page" | agrees | No route of the router's web interface is added |
| `docs/architecture/third-party-credits.md` | Design decisions | anchored to `internal/le/site/dependencies.go` | "The commands are spelled `ze thanks` and `ze thanks licence`" | agrees | Neither command is touched |
| `docs/architecture/third-party-credits.md` | Design decisions | anchored to `internal/le/site/dependencies.go` | "The traffic-usage plugin is Ze's own code" | agrees | Not touched |
| `docs/architecture/third-party-credits.md` | Design decisions | anchored to `internal/le/site/dependencies.go` | "The root certificate data inside `golang.org/x/crypto/x509roots/fallback`" | agrees | Not touched |
| `docs/architecture/third-party-credits.md` | Design decisions | anchored to `internal/le/site/dependencies.go` | "Where upstream does not state all of a licence" | agrees | No licence is stated |
| `docs/architecture/third-party-credits.md` | Design decisions | anchored to `internal/le/site/dependencies.go` | "What the licence is matters more than who holds the copyright" | agrees | No credit is shown differently |
| `docs/architecture/third-party-credits.md` | Design decisions | anchored to `internal/le/site/dependencies.go` | "`NOTICE` carries no per-work attribution" | agrees | `NOTICE` is not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `internal/le/site/plugins.go` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | The change parses no config and starts no plugin |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/le/site/terminaldemo/render.go` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop suite or kernel capability check is touched |
| `docs/architecture/config/yang-config-design.md` | 1. Key Principle | anchored to `internal/le/site/config.go` | - | silent | The page governs YANG config design; the change reads and publishes RFC data and adds no config |
| `docs/contributing/feature-maturity.md` | The declaration | the `// Design:` page of `internal/le/site/freshness.go` | - | silent | The feature-freshness pass stays as it is (Known Limitations); no feature declaration changes |
| `docs/architecture/testing/runner-architecture.md` | Layers | anchored to `internal/le/site/terminaldemo/` | - | silent | The functional runner is not touched; the one new `.ci` uses it as it is |
| `docs/contributing/terminal-demos.md` | The owner's decisions | the `// Design:` page of `internal/le/site/terminaldemo/` | - | silent | No terminal demo is touched |
| `docs/guide/config-editor.md` | Usage | the `// Design:` page of a terminal demo validator | - | silent | A user guide for a demo the change does not touch |
| `docs/guide/rpki.md` | Configuration | the `// Design:` page of a terminal demo validator | - | silent | A user guide for a demo the change does not touch |
| `docs/guide/bfd.md` | When to use it | the `// Design:` page of a terminal demo validator | - | silent | A user guide for a demo the change does not touch |
| `docs/guide/ospf.md` | Interface network types | the `// Design:` page of a terminal demo validator | - | silent | A user guide for a demo the change does not touch |
| `docs/guide/traffic-usage.md` | How It Works | the `// Design:` page of a terminal demo validator | - | silent | A user guide for a demo the change does not touch |
| `docs/guide/vrrp.md` | Configuration | the `// Design:` page of a terminal demo validator | - | silent | A user guide for a demo the change does not touch |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le site build` → `runBuild` → `Build`.
- `./le site build producer` → `runProducerBuild` (uncommitted today, `plan/handover/site-one-page-build.md`).
- `./le site rfc-data` → its action in the `site` area's action table, which calls the one regeneration seam.
- The weekly update: Phase 4 step 8 of `ai/skills/ze-weekly-update.md` runs `./le site rfc-data`, then `./le site build` (D-6).
- Format at entry: the recording in `website/recorded/`, or none.

Three triggers regenerate the whole recording, and all three reach the one
regeneration seam: a build that finds it absent or more than a week old (D-2,
D-4), `./le site rfc-data` on demand (D-3), and the weekly update, which runs
that command before its build (D-6).

### Transformation Path
1. The build reads the recording from the website source tree and measures its saved time against `buildClock`.
2. Fresh (saved under seven days ago): the build hands the recording to every RFC producer and to `publishSiteFacts`. `publishRFCLedger` and `publishRFCData` write the published RFC files from it. No `rfc.Collect`, `rfc.NewRenderInput` or `rfc.Check` runs for the site.
3. Absent, or saved seven days ago or more: the build prints the regeneration notice on stderr, regenerates the whole recording once (the live derivations of rows 2 to 8 of Current Behavior), writes it with one atomic rename, and continues from step 2. It never regenerates part of the recording.
4. A recording that does not parse or names an unknown schema: the build refuses, naming the file, the reason and `./le site rfc-data`.
5. The source listing skips the ignored folder, so the recording is never staged into the artifact; `removeSourceOnly` trims it as defence.
6. The RFC producers render their pages from the recording, each stating the recorded date and commit.
7. `./le site rfc-data` runs step 3 whatever the age. The weekly update runs it, then `./le site build`, which then finds the recording fresh and regenerates nothing (D-6).
8. A one-producer build follows the same age rule as any build (Q-4).

### The history's path

The history has two halves, and only the first counts anything.

At regeneration (the three triggers above, and no other place):

1. The regeneration resolves `HEAD`, walks its first-parent history and selects its days with `SelectDays`. The days of the history are those from the declared start day, 2026-10-31, to the newest. A history whose first day is later starts at that day.
2. It reads today's counting-rules identifier: a digest of the input key the launcher wrote beside the le that is running, the file `inputs` of that build's directory. The key names everything the binary was built from, so it covers every package the counter reaches (`internal/le/rfc`, `internal/le/linuxlimit`, `internal/le/rfc/graph`, the two suite tables and whatever they import) with no list of them kept anywhere. A le with no such file beside it, one built by hand, counts no history: the regeneration stops and names `./le site rfc-data`, run through the launcher, as the fix.
3. It reads the previous recording's history when one parses. A day is carried, unchanged, when it is held under today's identifier and its commit is still that day's last commit. Every other day is to count: a day not held, a day held under another identifier, and a day whose last commit moved (the newest day, most often).
4. Each day to count is exported with `export.Commit` into a new directory outside any git work tree, counted by the one counter chain, and the directory is removed before the next day is exported. The day's entry holds its date, its commit, the proven MUST rows, the MUST rows owed, the MUST rows of what Ze builds and the two shares as `ProvenPercent` and `ProvenBuiltPercent` answer them.
5. A day the counter refuses, because a summary, a profile or an evidence file of that tree does not parse today, is recorded with its date, its commit and the first line of the refusal, and no figure. Any other failure (the export fails, the disk refuses a file, the bound runs out) stops the regeneration with an error naming the day, the commit and `./le site rfc-data`, and the previous recording stays as it was.
6. The history, with its start day and identifier, is written as part of the recording, in the same atomic rename as the rest.

At every build, with nothing counted:

7. The build reads the history from the recording, computes the view (every figure as the text the page prints, every curve as its path, one entry per day, one entry per gap) and writes `data/rfc/history.json`, the history and its view, with `writeNamedArtifact`. The view holds only what a page prints (`docs/architecture/site-facts.md`, "One published copy of each value"): the compliance page's printed values and curve, and, for the homepage card, the area and line path of each of its two graphs, which the card's slots name. The per-day one-decimal texts stay in the history part of the file, never in the view. Each graph's paths are written by `countSparkline` over that stored text read as tenths, broken at every refused day (a nil day of the series), as `homeTestLayers` does for the test cards. Until the history is drawable, holding two adjacent days of the series both counted (G-12), the writer publishes the card's `area` and `line` paths empty. The card then draws no graph and no frame (`rfcShareGraph`, `internal/le/site/home_rfc.go`; `docs/contributing/gh-pages.md`, "Homepage evidence cards"). It is the writer's to decide, because `countSparkline` writes a zero-width path for a run of one day, which draws nothing and is not empty.
8. The RFC compliance producer reads the view back with `readHistoryView` and fills the graph's section from it, as `publishReleaseProgress` does for the countdown; the homepage producer reads the same view back and fills its two graphs. `site.js` fills the same markers again at load from the published file.

Each homepage percentage per day is the day's own share as the counter chain answered it at step 4 (`ProvenPercent`, `ProvenBuiltPercent`), the producers of the two figures the card prints: the history stores that text, the view holds only the paths drawn from it and prints no per-day text, and nothing computes a percentage of its own. So the newest point and the figure above it are one rule over one tree whenever the recording came from a clean tree (AC-30).

**Depends on the marker extension.** Steps 7 and 8 use `internal/le/site/historyview.go`, `internal/le/site/home_release_view.go` and the history fill of `website/assets/js/site.js`, which another agent of this session is writing for the countdown and the scenario card and which are not committed as this is written. This spec's website phase starts after that work lands, and reads those files again then: what is written here about them describes the working tree of 2026-11-29. The counting half (steps 1 to 6) depends on none of it. The homepage graphs depend, besides, on the RFC card's redesign, in progress by another agent as this is written: it publishes the named places of the view the card reads, and the homepage half of step 7 fills those names once that redesign lands, re-reading it first.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| le tooling ↔ git history | `objects.Resolve`, `objects.FirstParents`, `SelectDays`, `export.Commit`, called only by the regeneration | No |
| site package ↔ rfc package, per day | the counter chain over an exported directory, behind one seam a test replaces | No |
| build ↔ published artifact | `data/rfc/history.json`, written by the build and read back by the RFC compliance producer and by `site.js` | No |
| le tooling ↔ website source tree | One JSON file in the git-ignored `website/recorded/` | No |
| site package ↔ rfc package | `rfc.Collect`, `rfc.NewRenderInput`, `rfc.Check`, `rfc.StatusPage`, called only by the regeneration | No |
| site package ↔ test health package | the health page's two RFC metrics taken from the recording (Q-5) | No |

### Changed-Wire Census

**Search evidence:** scope `internal/le/site/`, `internal/le/test/health/`, `website/assets/js/`, `.github/workflows/`; terms `rfc-compliance.json`, `rfc-requirements.json`, `data/rfc/`, `site-facts.json`, `rfcLedgerFile`, `rfcComplianceSnapshot`, `rfcDataDir`. Positive control: `rfc-figures.js` loads the per-RFC index, and `llmsdata.go` names the requirement ledger, both found. The recording is a new wire with no reader outside `internal/le/site`; the published files keep their format and their readers.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| RFC recording | writer | the one regeneration seam of the site package (new), written with `derived.WriteAtomic`, called by the build's age step and `./le site rfc-data` | New file; no current writer | New: schema, saved time, commit, dirty-tree flag, the compliance snapshot, the requirement ledger, the per-RFC and per-profile data, the RFC status Markdown, the site facts RFC figures, the two health RFC metrics |
| RFC recording | reader | the build's age step, every RFC producer and `publishSiteFacts` (new) | New file; no current reader | New |
| RFC compliance snapshot | writer | `renderRFCCompliance` (`rfcComplianceSnapshot`) | Written from `collectRFCCompliance` today | Preserve format; written from the recording |
| RFC compliance snapshot | reader | the page's Check results link (public readers) | Linked from the page today; no in-repo reader | Preserve |
| Requirement ledger | writer | `publishRFCLedger` | `writeNamedArtifact(paths.Output, rfcLedgerFile, ...)` | Preserve format; written from the recording |
| Requirement ledger | reader | `loadRequirementLedger` (rfc-compliance and profile producers), `internal/le/site/llmsdata.go` | `readArtifactJSON(output, rfcLedgerFile, ...)` | Preserve |
| Per-RFC and per-profile data | writer | `writeRFCData` | Replaces the directory each build | Preserve format; written from the recording. The format is the one `spec-rfc-figures-built-and-proven` landed: four open sections at the MUST and the optional level (`proof-pending`, `exclusion-unchecked`, `not-assessed`, `not-built`), and no intent key (`not-ever`, `not-yet`, `not-decided`) is published |
| Per-RFC and per-profile data | reader | `loadRFCFigureSet`, `website/assets/js/rfc-figures.js` | `loadFile` of the index | Preserve |
| Site facts RFC keys | writer | `factsFromRFCLedger` | `rfc.Collect` each build | Preserve keys; derived from the recording |
| Site facts RFC keys | reader | `internal/le/site/factmark.go`, `site.js`, home producers | `data-ze-stat` marks | Preserve |
| RFC recording, `history` section | writer | the same regeneration seam (new), which calls the day counting of the site package (new) | New section of a new file | New: the start day, the counting-rules identifier, and one entry per day (date, commit, then either the proven, kept and built counts and the counter's own two one-decimal texts, `ProvenPercent` and `ProvenBuiltPercent` as it prints them, or the refusal's first line) |
| RFC recording, `history` section | reader | the same regeneration, which carries the days it may keep; the build's history step | New | New. A history section that does not parse refuses the recording as AC-4 does |
| RFC history file `data/rfc/history.json` | writer | the build's history step of the site package (new), through `writeNamedArtifact` | New file; searched `rfc/history` and `rfcHistoryArtifact` over `internal/le/site/`, `website/` and `.github/workflows/`: no writer exists, and the one reader is the homepage card's `homeRFCShareGraphs` (in progress) | New: the recording's history and the `view` section the page's markers read. Listed in `namedArtifacts` |
| RFC history file `data/rfc/history.json` | reader | `readHistoryView` for the RFC compliance producer and for the homepage RFC card's two graphs (`homeRFCShareGraphs`, in progress in the card's redesign); the history fill of `website/assets/js/site.js` in the browser | New. Positive control: `readHistoryView` reads `data/release-history.json` the same way in `publishReleaseProgress` | New |
| Countdown and scenario history files | writer and reader | `publishReleaseProgress`, the scenario card's producer, `site.js` | Read at `home_release_view.go` | Preserve: this spec writes neither file and changes neither view |
| Size history file `data/repo-history.json` | writer and reader | `./le site history update`; `historyFigures`, the activity page's own script | Read at `activityhistory.go` | Preserve: unchanged |

**Search evidence for the history:** scope `internal/le/site/`, `website/assets/js/`, `website/data/`, `.github/workflows/`; terms `data-ze-history`, `rfc/history`, `rfcHistoryArtifact`, `readHistoryView`, `historyDataFile`, `releaseHistoryArtifact`, `interopHistoryArtifact`. Positive control: `data-ze-history` is found in `activityhistory.go`, `historyview.go`, `plaintext.go` and the activity page's script, and `releaseHistoryArtifact` in `producer.go`. No Python or shell source reads a history file.

### Integration Points
- The regeneration seam - calls the day counting after the live derivations and before the one rename.
- `refreshNativeSurfaces` - writes `data/rfc/history.json` from the recording after `publishRFCData` has written `data/rfc/` whole (its `writeRFCData` removes the directory first), and before any producer reads it (AC-34).
- `rfcComplianceBody` and `renderRFCCompliance` - the graph's section, placed directly after the headline cards and filled from the view read back.
- `namedArtifacts` - one more name.
- `Build` - gains the age step before `refreshNativeSurfaces`.
- `renderRFCCompliance`, `renderRFCProfiles`, the docs producer, the health producer, `publishRFCLedger`, `publishRFCData`, `publishSiteFacts` - read the shared recording.
- The `le site` action table - one new action; `runProducerBuild` takes the same age step as `Build` (Q-4).
- The weekly update skill, Phase 4 - runs `./le site rfc-data` before `./le site build`.
- The website's ignore list and `sourceOnlyDirectories` - one entry each for the recording folder.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The regeneration calls the same `rfc` entry points the producers call today |
| No unintended coupling (components stay isolated) | Yes | Only `internal/le` packages change; no product code imports them (`TestNormalZeLinksNoInternalLe`) |
| No duplicated functionality (extends existing, does not recreate) | Yes | The staging already skips ignored files; the published RFC files keep their writers |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Tooling JSON, no wire encoding |
| Registration over hardcoding, outbound | Yes | The command is one row of the `le site` action table |
| Registration over hardcoding, inbound | Yes | Searched the help text, completion and `le help ai`: all derive from the action table; the producer list derives from `registerProducer` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Rendering from the recording gives the same bytes as rendering live at the same commit | Each producer already reads the ledger and figure set back from the output (`loadRequirementLedger`, `loadRFCFigureSet`) | AC-6 fails; a field is lost in the round trip | `TestTheRFCPagesRenderIdenticallyFromTheRecording` | unvalidated |
| A-2 | Every value the RFC producers need can be serialised | `rfcData` holds unexported fields (`stems`, `profiles`), so the recording needs their written form, not the struct | The reader must rebuild `rfcData` from the recorded files | A-1's test | unvalidated |
| A-3 | A file `website/.gitignore` names is never staged into the artifact | `trackedAndUntrackedSourceFiles` passes `--exclude-standard` | The recording is published | `TestTheRecordingNeverReachesTheArtifact` | unvalidated |
| A-4 | The saved time inside the file is the owner's "timestamp of the file saved" | Owner's words; a checkout resets file modification times | The owner overrules, and the age is read from the filesystem | Owner, D-2 constraint | unvalidated |
| A-5 | Counting every day of the history again fits inside a regeneration: one day costs well under a minute, so the days since 2026-10-31 (30 today, one more each day until the release) add less than the RFC check the regeneration already runs | Not measured. A full build makes eight corpus collections today and takes minutes; the cost of one export with `vendor/` is unknown | The weekly regeneration and every first build in a checkout become too slow to use (R-7); the design goes back to DESIGN with the narrower identifier named in Key Design Decisions | The first implementation step measures one export and one count per day over the whole window and records the times in this spec | unvalidated |
| A-6 | Today's counter answers the tree of 2026-10-31 and of every later day | `docs/architecture/site-facts.md`, "Facts", the row marked unverified: the two refusals found by reading both end on 2026-10-31 | The days it refuses are gaps (G-9, G-12). When 2026-10-31 itself is refused every line starts on the first counted day after it, and the RFC compliance page names that day (C-3, AC-20) | The same first step counts each day and records each refusal's first line | unvalidated |
| A-7 | The counter chain runs no `git` command inside the tree it counts, and reads nothing outside that tree except the suite tables of the running binary | `Collect` and the head of `NewRenderInput` were read; the `git` calls of `internal/le/rfc` found by search sit in the check, baseline, rename and approval files. The chain below `carriers` and the proof verification was not read to its end | A day exported under the checkout would be answered from the checkout's own git, and its figures would be today's | The export directory is created outside any git work tree, and `TestADayIsCountedOutsideAnyWorkTree` runs the chain over an export with `git` made to fail | unvalidated |
| A-8 | The le that runs a regeneration has the launcher's `inputs` file beside it, and that file names what the binary was built from | `docs/architecture/site-facts.md`, "Facts": `build_staging` writes the key beside each le it builds; `ai/doors/le-tooling.md`, "Who depends on it from outside" | With no file the regeneration stops and names the launcher (never an empty identifier). A test binary has none, so tests give the identifier to the seam | `TestTheCountingRulesIdentifierIsTheRunningBuildsInputKey`, `TestALeWithNoInputKeyCountsNoHistory` | unvalidated |
| A-9 | The marker extension lands with the three forms the graph needs (text, attribute, list) and a view read back by `readHistoryView` | The working tree of 2026-11-29, `internal/le/site/historyview.go`, uncommitted | The website phase adds the missing form to the extension, in that one mechanism | The website phase re-reads the landed files before its first edit | unvalidated |
| A-10 | The homepage RFC card's redesign lands with a named place of the view for each of its two graphs, draws no graph for a view without them, and reads the view of `data/rfc/history.json` through the history markers | The working tree of 2026-11-30: the card's two slots and `homeRFCShareGraphs`, uncommitted and in progress by another agent | The homepage half of the website phase fills the names the landed card uses; a form the card needs and the marker extension lacks is added to the extension, as A-9 says | The website phase re-reads the landed card before its first edit | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A regeneration records another session's uncommitted RFC edit | The dirty-tree flag is set | Warn before writing, as `warnUncommitted` does, and record the flag; the page says the data came from a tree with uncommitted changes when set |
| R-2 | The weekly regeneration reads as a hung build | An operator interrupts it | The notice before the check names the age, the reason, the bound of about fifteen minutes and `./le site rfc-data` |
| R-3 | The recording lags HEAD by up to a week | The recorded commit differs from HEAD | The page states the date and commit; the command refreshes it |
| R-4 | Two sessions in the shared checkout both find the recording stale and regenerate at once | Two notices at once | One atomic rename each, so the file is always whole and the last writer wins; both recordings are of the same tree |
| R-5 | A test reaches the real regeneration and runs the fifteen-minute check | A site test past its package bound | Tests replace the regeneration seam, and the build tests assert it is not reached |
| R-6 | The history erodes from its old end: a format rule added to the counter later refuses trees today's rule set still reads, so days that were counted become gaps | The number of refused days in the regeneration's report rises after a change under `internal/le/rfc` | A refused day is a gap with the counter's reason, never a stale figure and never the day before carried forward. The regeneration's report states each refused day with the counter's first line. The start day does not move for it: only a refused 2026-10-31 moves where the lines begin, to the first counted day, which the RFC compliance page names (C-2, C-3, the main session's recommendation applied pending Thomas's review) |
| R-7 | A whole recount at practically every regeneration: the identifier is the key of all of le's inputs, so any commit to Go, to `vendor/` or to the build files changes it, and the cache then only spares a second regeneration by the same build | The regeneration notice names as many days to count as the history holds, week after week | A-5 is measured before anything else is built. The notice says how many days it will count and how long the last count took. When the measured cost is too high the design returns to DESIGN with the narrower identifier (Key Design Decisions) |
| R-8 | The counter, run over an export placed inside the checkout, answers a `git` question from the checkout's repository | A past day whose figures equal today's | The export directory is created outside any git work tree, and A-7's test proves the chain needs no `git` |
| R-9 | A proof that verified on its day reads as stale today, because the verifier changed since, so an old day's proven count is lower than what was published that day | An old day far below its neighbors | That is what "counted with today's rules" means, and it is the same for every day because the verifier's source is in the identifier. The page says so in its lead. A-5's first step records each day's count so a cliff is seen before the page is built |
| R-10 | The exports fill the disk: each holds the whole tree with `vendor/` | Free space falls during a regeneration | One export exists at a time, removed on every path including a failed count, and the regeneration stops with the disk's error when an export cannot be written |
| R-11 | The marker extension changes shape before it lands, and this spec's website half describes a working tree | The files named under "Depends on the marker extension" differ from what is written here | The website phase starts after the extension is committed and re-reads it. The counting half does not depend on it |
| R-12 | The newest point of the graph and the headline beside it differ, because the headline was recorded from a tree with uncommitted changes and the point from `HEAD` | Two proven counts on one page | AC-25 pins their equality for a clean tree, and AC-30 the same for each homepage graph and the percentage above it; the page's date line already says when the data came from a tree with uncommitted changes, and the graph states each point's day |
| R-13 | `main` is rewritten, so a held day's commit is no longer in the history | A held entry whose commit is not its day's last commit | Such a day is counted again: an entry is carried only when its commit is still its day's last commit |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | The website's RFC pages show old or missing data. Nothing in the shipped `ze` |
| How is it reverted? | Single commit revert; the next build derives the published files live again. The ignored recording is left behind, untracked |
| Who else touches this path? | `plan/handover/site-one-page-build.md` (the uncommitted one-page build in `internal/le/site/actions.go`, `internal/le/site/build.go`, `internal/le/site/producer.go`), any session editing `internal/le/site/` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le site build` with a fresh recording | → | `Build` age step, the RFC producers reading the recording | `TestABuildWithAFreshRecordingRunsNoRFCCheck` |
| `./le site build` with an aged recording | → | `Build` age step, regeneration seam | `TestABuildWithAnAgedRecordingRegeneratesItFirst` |
| `./le site build` in a fresh checkout | → | regeneration seam | `TestABuildWithNoRecordingGeneratesItFirst` |
| `./le site rfc-data` | → | its handler, regeneration seam | `TestTheRFCDataCommandRegeneratesWhateverTheAge` |
| `./le site build producer` with a stale recording | → | `runProducerBuild`, the same age step | `TestAProducerBuildRegeneratesAStaleRecording` |
| The weekly update's Phase 4 step 8 | → | `./le site rfc-data`, then `Build` | `TestTheWeeklyUpdateRegeneratesTheRecordingBeforeItsBuild` |
| `./le help site` | → | the action table | `test/ui/le-help-site-rfc-data.ci` |
| `./le site rfc-data` | → | the regeneration seam, the day counting, the recording's `history` section | `TestTheRFCDataCommandCountsTheHistory` |
| `./le site build` with an aged recording | → | the same regeneration, the day counting | `TestAnAgedBuildCountsTheDaysItDoesNotHold` |
| `./le site build` with a fresh recording | → | the build's history step, `data/rfc/history.json` | `TestABuildPublishesTheRFCHistoryWithoutCounting` |
| `./le site build` with a fresh recording | → | `renderRFCCompliance`, the graph's section filled from the view | `TestTheCompliancePageGraphsTheProvenRequirements` |
| A reader loads `/quality/rfc-compliance/` | → | the history fill of `site.js` over `data/rfc/history.json` | `TestTheBrowserFillsTheRFCHistoryFromItsFile` |
| `./le site check` | → | `namedArtifacts` | `TestTheRFCHistoryFileIsANamedArtifact` |
| `./le site build` with a fresh recording | → | the build's history step, the view's entries for the homepage card, the homepage producer filling the card's two graphs from the view read back | `TestTheHomeRFCCardGraphsEachPercentagePerDay` |
| A reader loads `/` | → | the history fill of `site.js` over `data/rfc/history.json`, inside the card's two graphs | `TestTheBrowserFillsTheRFCHistoryFromItsFile` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A full build with a recording in `website/recorded/` saved six days ago | The build completes and publishes every RFC page, mirror and data file from the recording. A test that replaces the regeneration seam, `rfc.Check` and `rfc.Collect` for the site with functions that fail the test proves none is reached | The feature-freshness pass in `runBuild` still collects the corpus: it renders no page, and moving it is the owner's decision 3 in `plan/handover/site-one-page-build.md` |
| AC-2 | A full build whose recording was saved seven days ago or more | The build prints the regeneration notice on stderr, regenerates the whole recording once with a saved time equal to the build clock, then renders every RFC page from the new recording | None: an aged recording is always regenerated, and whole |
| AC-3 | A full build in a fresh checkout, where `website/recorded/` holds no recording | Same as AC-2, with the notice saying the recording is absent | None: a fresh checkout has no recording by D-1 |
| AC-4 | A recording that does not parse, or names an unknown schema | The build stops with an error naming the file, what is wrong, and `./le site rfc-data` | A recording that parses and is fresh renders: the refusal is for an unreadable one only |
| AC-5 | `./le site rfc-data`, run with a recording saved one hour ago | It regenerates the whole recording and prints its path, the saved time, the commit and the gate's first line | None: the command ignores age by the owner's design |
| AC-6 | A recording the regeneration writes at commit C, and a live render at commit C with the same build clock | Every RFC route, mirror and data file the build publishes is byte-identical between the two | The recorded-date line states the same date in both, because the clock is fixed. The `_sources` entries of the RFC keys of `data/site-facts.json` differ by design: they name the recording, its saved time and its commit, the one input those keys are now derived from (`website/AI.md`, "Website architecture") |
| AC-7 | Any RFC page rendered from a recording | The page states "RFC data recorded on" the recorded date, at the recorded short commit, and says when the recording came from a tree with uncommitted changes | Pages that show no RFC data carry no such line |
| AC-8 | A fresh recording whose commit differs from HEAD | The build renders the recorded data unchanged and does not regenerate; the page shows the recorded commit, so the lag is visible | The lag of up to a week is the owner's design |
| AC-9 | A build, then `git status` and the artifact listing | The recording is in `website/recorded/`, `git check-ignore` reports it ignored, and the artifact holds no file from that folder | The published RFC files in the artifact are expected: they are the site's data |
| AC-10 | `./le help site`, `./le help site rfc-data`, completion after `./le site`, `./le help ai` | Each lists `rfc-data` with its summary | None |
| AC-11 | `./le site build producer rfc-compliance` with a fresh recording | Renders the RFC compliance pages from the recording and states its date | Other producers' pages are left as they are, which is what a producer build is for |
| AC-12 | `./le site build producer rfc-compliance` with a stale or absent recording | The build prints the regeneration notice, regenerates the whole recording, then renders the named producer from it | Other producers' pages, and the published RFC data files a producer build does not write, stay as they were: Q-4 asks the implementer to confirm this is acceptable |
| AC-13 | The weekly update run with a recording saved one day ago | Its Phase 4 step 8 runs `./le site rfc-data`, which regenerates the whole recording with a saved time of now, and the `./le site build` that follows renders every RFC page from the new recording without a second regeneration | None: the weekly update regenerates whatever the age, by D-6 |
| AC-14 | A regeneration with no previous history, over a first-parent history whose days run from before 2026-10-31 to today | The recording's history holds one entry for each day of the history from 2026-10-31 on and none before it. Each entry names its day's last first-parent commit and holds the proven, kept and built MUST counts and the two shares that the counter chain answers over an export of that commit | A calendar day with no commit has no entry, because `SelectDays` records none, as in the size history |
| AC-15 | A regeneration whose previous recording holds the history under today's counting-rules identifier, after one more day of commits | Only the new day, and a held day whose last commit moved, are exported and counted. Every other entry is carried unchanged, and the counting seam of the test sees exactly those days | Carried entries are permitted because a day's figures depend on its commit and on the counter alone, and both are the same |
| AC-16 | A regeneration whose previous history was held under another counting-rules identifier | Every day is counted again and no entry is carried; the new history records today's identifier | None: a day counted by another counter is what the owner's comparison rule forbids beside today's |
| AC-17 | A history holding a day whose tree the counter refuses (a summary of that tree carries a retired Support cell) | That day's entry holds its date, its commit and the first line of the refusal, and no count. The days before and after it are counted, and the regeneration succeeds | Only a refusal by the counter's own parse makes a refused day; every other failure is AC-18 |
| AC-18 | A day whose export fails, or whose count ends in an error that is not a parse refusal | The regeneration stops with an error naming the day, its commit, the cause and `./le site rfc-data`, and the previous recording is left byte for byte as it was | None: a day that could not be looked at is not a day the rules refuse, and recording it as a gap would state a reason nobody observed |
| AC-19 | A full build with a fresh recording | The build writes `data/rfc/history.json`, holding the recording's history and a view of it, and exports and counts nothing: the seams for both fail the test when reached. `./le site check` over an artifact without the file reports it missing | Reading the recording is permitted in a build: it renders data |
| AC-20 | The RFC compliance page of that build, from a drawable history: two adjacent days of the series both counted (G-12; AC-32 defines the section for any other history) | Directly after the headline cards, a section headed "Proven requirements over time" shows the proven MUST count of the newest day with its date, the count of the first day with its date, and a curve of the proven count per day. It states no percentage, as a figure or as a curve: no text, `title`, `aria-label` or other attribute the section wrote, and no line of its Markdown mirror, holds a `%`. Every figure and every curve is a history marker whose built value equals the view's. The section's lead says each day was counted again with today's rules and names the day the series starts: 31 October 2026, the first day those rules can read, or, when today's counter refuses that day, the first counted day after it, read from the view through a history marker. The Markdown mirror carries the same figures and one row per day | Words that state no figure stand outside markers |
| AC-21 | A history in which one day is refused | The curves stop before that day and start again after it, with no segment across it. The section states how many days could not be counted, as a marked figure that reads 0 when none was refused, and lists each such day with the counter's reason | None: a refused day is drawn as a break and listed with its reason, never as zero and never joined across |
| AC-22 | A history whose days hold different counts and different shares of the built MUSTs proven | The view carries no color and no style value. The built compliance section and both homepage graphs carry no per-day color. In a browser, in each theme, the compliance curve's stroke computes to the color of `--green`, the color `.rfc-seg-ze-proven` gives proven MUSTs, and each homepage graph's stroke to the color of `--release-figure-3`, the color `.site-home .rfc-share-trend` gives the homepage graph today (`website/assets/css/30-components.css`). Each holds on every day, the same for a day of a low share as for a day of a high one | None: a color names what the measure means, never how well Ze scores on it (`docs/contributing/gh-pages.md`, "Quality pages") |
| AC-23 | A marker of the section that names a value the view does not hold | The build stops with the history fill's refusal, naming the marker and `data/rfc/history.json` | A marker naming a value the view holds is filled: the refusal is for the unanswerable one only. Which markers the section carries is the build's structure, chosen from the history as the countdown's closed-spec list is: for a history that is not drawable the build writes no marker of the first day, the newest day or the curve, and the view holds none of them (AC-32). So an empty history never reaches this refusal, and a view lacking a value the written markers name still does |
| AC-24 | The published `data/rfc/history.json` replaced by one with another newest day and other figures, and the page loaded with no rebuild | The figures, the curves and the day rows the browser shows are the file's | The values the build wrote stay visible until the script has run |
| AC-25 | A recording regenerated from a tree with no uncommitted change, at a commit that is its day's last | The newest entry's proven, kept and built counts equal the recording's own headline figures (`rfc.proven`, `rfc.must_kept`, `rfc.must_built` of the site facts) | From a tree with uncommitted changes the two may differ: the headline describes the tree, the newest entry describes `HEAD`, and the page's date line says the data came from a tree with uncommitted changes |
| AC-26 | The built RFC compliance section, in each of its forms (AC-20, AC-32), and the built homepage RFC graph markup | No digit either shows stands outside a history marker. That covers the text, every `title` and `aria-label`, and the dates. The walk is the countdown's (`historyVisibleDigits` over `historyOutsideTemplates`, as `TestNoCountdownDigitStandsOutsideAMarker` does). A figure planted as plain text into the section, and one into the graph markup, is each found once, which proves the walk can fail. `./le site check` is not this proof: its `plain-figures` guard matches only values of `data/site-facts.json` (`publishedFigures`, `plainFiguresOfArtifact`, `internal/le/site/plaintext.go`) | Digits inside a history marker's value, a path's `d` included, are the file's and are not refused |
| AC-27 | The pages and the skill that say how a publication rebuild is prepared: `docs/contributing/gh-pages.md` where it names `./le site facts update` and `./le site history update` as run before a publication, the publication checklist of `website/AI.md`, and Phase 4 of `ai/skills/ze-weekly-update.md` | Each names `./le site rfc-data` among the recorder commands run before the full build of a publication, whatever the recording's age; and `./le site rfc-data` followed by `./le site build`, over a recording saved one hour ago, rewrites the recording with the build clock's time and the build then regenerates nothing | A review or testing build runs no recorder command and reuses the recording under the age rule, as the owner's rule says of every recorded statistic |
| AC-28 | The health page, `/quality/health/`, rendered from a recording | Beside its two RFC metrics the page states "RFC data recorded on" the recorded date, at the recorded short commit, and says when the recording came from a tree with uncommitted changes, in the words AC-7 fixes for the RFC pages; its Markdown mirror carries the same line | Every other metric of the page still describes the tree being built and carries no such line |
| AC-29 | The homepage of a full build with a fresh recording whose history is drawable (G-12) | The card "Mandatory RFC requirements proven" keeps its two percentages and the words saying what each counts, and shows under each percentage a graph of that percentage per day: under `rfc.proven_percent` the proven share of all the MUSTs, under `rfc.proven_built_percent` the proven share of the MUSTs for what Ze builds. Each day's value is the one-decimal text the counter chain answered for that day (`ProvenPercent`, `ProvenBuiltPercent`), stored in the history part of `data/rfc/history.json` and never in its view; the view holds each graph's area and line path only, and each is a history marker whose built value equals the view's. The build exports and counts nothing for it | The card's markup and colors are its redesign's; this criterion judges the values its two graphs carry, not their drawing |
| AC-30 | A recording regenerated from a tree with no uncommitted change, at a commit that is its day's last | The newest point of each homepage graph equals the percentage printed above it: the view's newest value of the all-MUSTs series reads exactly `rfc.proven_percent` and that of the built-MUSTs series reads exactly `rfc.proven_built_percent`, and each graph's last point sits where its scale places that percentage | From a tree with uncommitted changes the two may differ, as AC-25 permits for the counts: the figure describes the tree, the newest point `HEAD` |
| AC-31 | A history in which one day between two counted days is refused | Each homepage graph's line, and the area under it, stops at the counted day before the refused one and starts again at the counted day after it, with no segment across the refused day and no point on it; the refused day's value is never the day before's. A counted day with a refused day on each side is a point every path skips: no segment and no dot, on the homepage and on the compliance curve, while the compliance page still lists it as counted. The regeneration's report names the refused day with the counter's first line, and the RFC compliance page lists it (AC-21) | None: a refused day is a gap on every graph, never a carried value and never zero |
| AC-32 | A history that is not drawable (G-12), in its three cases. (a) Every day from 2026-10-31 on is refused. (b) The history holds no day from 2026-10-31 on yet, so nothing was refused either. (c) Some days are counted, but no two adjacent days of the series are both counted: one counted day, or counted days each between refused days | The writer publishes the homepage card's `area` and `line` paths empty, for `home.all` and `home.built` alike. The card then draws no graph and no empty frame (`rfcShareGraph`, `internal/le/site/home_rfc.go`; `docs/contributing/gh-pages.md`, "Homepage evidence cards"), and shows its two percentages and their words alone. The RFC compliance page's section "Proven requirements over time" says so in one sentence, as a section with nothing to show does (`docs/contributing/gh-pages.md`, "Quality pages"). In cases (a) and (b) the sentence says no day could be counted yet, since 31 October 2026, the declared start day, read from the view through a history marker. In case (c) it says a curve needs two adjacent counted days, and names each counted day with its proven count, as marked values. In cases (a) and (c) the sentence is followed by the count of days that could not be counted, as a marked figure, and each refused day with the counter's reason (AC-21). In case (b) the count reads 0 and no day is listed. The view carries the values of that sentence, the count and the refused-day list, and no entry for the first day, the newest day or the curve. The section's markup carries no marker for them, so no history fill refuses the build (AC-23). The Markdown mirror carries the same sentence, count and list | The two percentages are drawn: they come from the site facts, not from the history. Which form the section takes is the build's: a file replaced in the browser with no rebuild refills the values of the form the build wrote and adds no curve |
| AC-33 | A history whose 2026-10-31 is refused and whose first counted day is a later day | Every line, on the RFC compliance page and on the homepage, begins at that first counted day, and the RFC compliance page's lead names that day as where the series starts; no point is drawn for the refused days before it | None: where the lines begin is stated, never left for the reader to infer |
| AC-34 | A full build, from an artifact seeded with a previous `data/rfc/` | `data/rfc/history.json` is present after the build and is this build's: the history step ran after `writeRFCData` removed and rewrote the directory, and before the homepage and RFC compliance producers read it. Every other file under `data/rfc/` is one the index names, and the history is the one path exempted from that walk. A summary whose stem is `history` stops the build, naming the stem and the path it would share | A stale history file from the seed is never published: the directory is removed before either step writes |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestABuildWithAFreshRecordingRunsNoRFCCheck` | `internal/le/site/rfcrecord_test.go` | AC-1 | |
| `TestABuildWithAnAgedRecordingRegeneratesItFirst` | `internal/le/site/rfcrecord_test.go` | AC-2, the notice text, the whole recording rewritten | |
| `TestABuildWithNoRecordingGeneratesItFirst` | `internal/le/site/rfcrecord_test.go` | AC-3 | |
| `TestAnUnreadableRecordingIsRefusedByName` | `internal/le/site/rfcrecord_test.go` | AC-4, both causes | |
| `TestTheRFCDataCommandRegeneratesWhateverTheAge` | `internal/le/site/rfcrecord_test.go` | AC-5 | |
| `TestTheRFCPagesRenderIdenticallyFromTheRecording` | `internal/le/site/rfcrecord_test.go` | AC-6, A-1, A-2, over the shared checkout derivation | |
| `TestEveryRFCPageStatesTheDateOfItsData` | `internal/le/site/rfcrecord_test.go` | AC-7, dirty-tree wording | |
| `TestAFreshRecordingBehindHeadIsRenderedAsRecorded` | `internal/le/site/rfcrecord_test.go` | AC-8 | |
| `TestTheRecordingNeverReachesTheArtifact` | `internal/le/site/rfcrecord_test.go` | AC-9, A-3: the listing skips the folder, the artifact holds none of it, and `sourceOnlyDirectories` trims it if staged | |
| `TestTheAgeIsReadFromTheSavedTimeNotTheFile` | `internal/le/site/rfcrecord_test.go` | The D-2 constraint: a recording saved eight days ago whose file modification time is now is aged | |
| `TestAProducerBuildReadsAFreshRecording` | `internal/le/site/rfcrecord_test.go` | AC-11 | |
| `TestAProducerBuildRegeneratesAStaleRecording` | `internal/le/site/rfcrecord_test.go` | AC-12 | |
| `TestTheWeeklyUpdateRegeneratesTheRecordingBeforeItsBuild` | `internal/le/site/rfcrecord_test.go` | AC-13, in two halves. The behaviour: `./le site rfc-data` over a recording saved one day ago rewrites it with the build clock's time, and a `Build` right after reaches no regeneration. The route: the weekly update is a skill, not a command, so the test reads `ai/skills/ze-weekly-update.md` and fails unless Phase 4 runs `./le site rfc-data` before `./le site build` | |
| `TestBuildRendersEveryPublishedRoute` (existing) | `internal/le/site/site_test.go` | Every route still published, with the regeneration seam shared | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Recording age | 0 to under 7 days is fresh | 6 days 23 hours 59 minutes | a saved time after the build clock is refused as a clock error | 7 days exactly is aged |
| History day | from the start day 2026-10-31 to the newest day of the history | the newest day of the history | 2026-10-30 has no entry | a day after the newest commit's day does not exist in the history |

### Unit Tests for the history
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestTheRFCHistoryCountsEachDaySinceTheStart` | `internal/le/site/rfchistory_test.go` | AC-14, over a fixture repository with commits on both sides of the start day and a day with no commit; the boundary row | |
| `TestADayIsCountedByTheSiteFactsCounter` | `internal/le/site/rfchistory_test.go` | AC-14's second half: the production counting seam, over a fixture corpus, answers the counts and shares `factsFromRFCLedger`'s chain answers for that tree, so no second counter exists | |
| `TestADayIsCountedOutsideAnyWorkTree` | `internal/le/site/rfchistory_test.go` | A-7, R-8: the export directory is outside the repository, and the chain answers with `git` made to fail | |
| `TestAHeldDayIsCarriedAndOnlyNewDaysAreCounted` | `internal/le/site/rfchistory_test.go` | AC-15, including a held day whose last commit moved | |
| `TestAnotherCounterCountsEveryDayAgain` | `internal/le/site/rfchistory_test.go` | AC-16 | |
| `TestTheCountingRulesIdentifierIsTheRunningBuildsInputKey` | `internal/le/site/rfchistory_test.go` | A-8: the identifier is a digest of the `inputs` file beside the given executable, and two different files give two identifiers | |
| `TestALeWithNoInputKeyCountsNoHistory` | `internal/le/site/rfchistory_test.go` | A-8: with no `inputs` file the regeneration stops, names the launcher, and leaves the previous recording as it was | |
| `TestAPublicationRebuildRegeneratesTheRecordingFirst` | `internal/le/site/rfcrecord_test.go` | AC-27: the three documents name `./le site rfc-data` before the publication build, and the command then the build regenerate once | |
| `TestTheHealthPageStatesTheDateOfItsRFCData` | `internal/le/site/rfcrecord_test.go` | AC-28, the page and its mirror, with and without the uncommitted-changes wording | |
| `TestARefusedDayIsAGapWithItsReason` | `internal/le/site/rfchistory_test.go` | AC-17 | |
| `TestAFailedExportStopsTheRegeneration` | `internal/le/site/rfchistory_test.go` | AC-18, the previous recording's bytes unchanged | |
| `TestTheRFCDataCommandCountsTheHistory` | `internal/le/site/rfchistory_test.go` | The command's wiring row, and its report: days counted, carried and refused | |
| `TestAnAgedBuildCountsTheDaysItDoesNotHold` | `internal/le/site/rfchistory_test.go` | The aged build's wiring row | |
| `TestABuildPublishesTheRFCHistoryWithoutCounting` | `internal/le/site/rfchistory_test.go` | AC-19, first half | |
| `TestTheRFCHistoryFileIsANamedArtifact` | `internal/le/site/rfchistory_test.go` | AC-19, second half | |
| `TestTheCompliancePageGraphsTheProvenRequirements` | `internal/le/site/rfchistoryview_test.go` | AC-20, the page and its mirror | |
| `TestARefusedDayBreaksTheCurves` | `internal/le/site/rfchistoryview_test.go` | AC-21, with one refused day and with none | |
| `TestTheRFCHistoryCarriesNoColor` | `internal/le/site/rfchistoryview_test.go` | AC-22, the build half: over days of different shares, the view holds no color or style value, and the built section and homepage graph markup carry no per-day color | |
| `TestTheRFCHistoryCurvesTakeOneColorInBothThemes` | `internal/le/site/browsertest/rfchistory_test.go` | AC-22, the browser half: in each theme the compliance curve computes to `--green` and both homepage graphs to `--release-figure-3`, on a day of a low share and on a day of a high one | |
| `TestAHistoryMarkerTheViewCannotAnswerStopsTheBuild` | `internal/le/site/rfchistoryview_test.go` | AC-23 | |
| `TestTheNewestDayEqualsTheRecordedHeadline` | `internal/le/site/rfchistory_test.go` | AC-25 | |
| `TestNoRFCHistoryDigitStandsOutsideAMarker` | `internal/le/site/rfchistoryview_test.go` | AC-26: no digit of the built compliance section, in its drawable and its one-sentence form, or of the homepage graph markup, stands outside a history marker. A planted plain figure in each is found once. It is written after `TestNoCountdownDigitStandsOutsideAMarker`, with the same walk | |
| `TestAGraphNeedsTwoAdjacentCountedDays` | `internal/le/site/rfchistoryview_test.go` | G-12, AC-31, AC-32 case (c), on the writer. History with one counted day: the view publishes the card's `area` and `line` paths empty, the homepage shows no graph and no frame, and the compliance sentence names that day. History whose counted days are each between refused days: the same. History with one adjacent pair and an isolated counted day: both curves draw the pair, and the isolated day adds no segment and no dot, yet is listed among the counted days of the mirror | |
| `TestTheBrowserFillsTheRFCHistoryFromItsFile` | `internal/le/site/browsertest/rfchistory_test.go` | AC-24, in a browser over a built page and a replaced file, on the RFC compliance page and on the homepage card's two graphs | |
| `TestTheHomeRFCCardGraphsEachPercentagePerDay` | `internal/le/site/rfchistoryview_test.go` | AC-29: both figures and their words kept, one graph under each, every path a marker whose built value is the view's, each day's value the counter chain's text, and the counting seams fail the test when reached | |
| `TestTheNewestHomeGraphPointIsTheHeadlinePercentage` | `internal/le/site/rfchistory_test.go` | AC-30, over a fixture recording from a clean tree: the newest value of each series equals the site facts' percentage, and each graph's last point sits at it | |
| `TestARefusedDayIsAGapInTheHomeGraphs` | `internal/le/site/rfchistoryview_test.go` | AC-31: no segment and no point across the refused day in either line or area, and no carried value | |
| `TestAHistoryWithNoCountedDayDrawsNoGraph` | `internal/le/site/rfchistoryview_test.go` | AC-32 cases (a) and (b): the view's `home.all` and `home.built` paths are published empty, with no graph and no frame on the homepage and no curve on the RFC compliance page. Both percentages are still shown | |
| `TestTheLinesBeginAtTheFirstCountedDay` | `internal/le/site/rfchistoryview_test.go` | AC-33 and the start-day half of AC-20: a refused 2026-10-31 moves where every line begins, and the lead names the day | |
| `TestAnAllRefusedHistoryStatesThatNoDayWasCounted` | `internal/le/site/rfchistoryview_test.go` | AC-32 case (a), with AC-23: every day from 2026-10-31 on refused. The section holds the one sentence naming the start day, the marked count of the refused days and each with its reason. It holds no marker of the first day, the newest day or the curve, the view holds none of them, and the build completes. The mirror carries the same | |
| `TestAHistoryWithNoDayFromTheStartStatesThatNoDayWasCounted` | `internal/le/site/rfchistoryview_test.go` | AC-32 case (b), with AC-23: a fixture history with no day from 2026-10-31 on. The section holds the same sentence, a count reading 0 and no listed day, with no first-day, newest-day or curve marker, and the build completes | |
| `TestTheRFCHistoryIsWrittenAfterTheRFCData` | `internal/le/site/rfchistory_test.go` | AC-34: over a seed holding a stale `data/rfc/history.json`, the built file is this build's; every other file under `data/rfc/` is named by the index; a `history` stem is refused by name. The two existing walks of `rfcdata_test.go` exempt that one path | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `le-help-site-rfc-data` | `test/ui/le-help-site-rfc-data.ci` | The owner reads `./le help site` and finds the command that refreshes the RFC data | |

The full build path is not a `.ci`: it compiles the daemon and writes the
published artifact, and the site is generated on request only (D-5). The
entry-point proof is the build tests above, which call `Build`, the function
`runBuild` calls.

## Subsystems changed
- `internal/le/site/` - the recording (schema, read, age, the one regeneration seam), the `./le site rfc-data` action, the build's age step and the one-producer build's, every RFC producer and the site facts' RFC keys reading the recording, the recorded-date line, the history (start day, counting-rules identifier, day selection, per-day counting, carried and refused days), the build step publishing `data/rfc/history.json` and its view, the RFC compliance page's graph section and words, the view's entries for the homepage card's two graphs, `namedArtifacts`, and the source-only defence for the recording folder
- `internal/le/test/health/` - a render that takes the two RFC metrics as input (Q-5); `./le test health update` keeps reading live
- `website/` - the ignore entry for the recording folder, the compliance curve's layout rules, drawn in the page's proven color `--green`, and the pages of `website/AI.md` that describe the ledger, the recording folder and the publication checklist
- `ai/skills/` - the weekly update's Phase 4 runs `./le site rfc-data` before `./le site build`, and Phase 5 reports the recording's new saved time (AC-13, AC-27)

The history marker extension (its fill in the site package's build and in the
site's browser script) gains a form only if
the graph needs one it lacks (A-9). The homepage card's markup belongs to its
redesign (A-10). The pages the change makes wrong are in the Documentation
Update Checklist and in `## Design documents`, and are edited in the same
change.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | le tooling, no daemon command |
| YANG validation constraints | N-A | No YANG |
| YANG custom validators | N-A | No YANG |
| CLI commands/flags | Yes | One action of the `le site` action table, in `internal/le/site/` |
| CLI grammar (keyword before value) | Yes | The command takes no value; `./le cli grammar` judges it |
| Editor autocomplete | N-A | le completion derives from the action table |
| Functional test for new RPC/API | Yes | `test/ui/le-help-site-rfc-data.ci` |
| Pipe completeness | Yes | The command answers a structured report through the shared renderer |
| Env var registration | N-A | No env var |
| Doctor check for runtime dependencies | N-A | Development tooling, nothing on the appliance |
| Doctor code per problem class | N-A | Development tooling |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Tooling, no feature declaration |
| 2 | Config syntax changed? | No | |
| 3 | CLI command added/changed? | Yes | `website/AI.md`, `docs/contributing/gh-pages.md` (le site commands are documented there, not in the ze command reference); `website/AI.md`, "Website architecture", the site facts paragraph: the RFC keys join the values not derived from the tree being built, derived from the recording, and their `_sources` names it |
| 4 | API/RPC added/changed? | No | |
| 5 | Plugin added/changed? | No | |
| 6 | Has a user guide page? | No | |
| 7 | Wire format changed? | No | |
| 8 | Plugin SDK/protocol changed? | No | |
| 9 | RFC behavior implemented, changed, or newly proven? | No | The ledger's contents are unchanged |
| 10 | Test infrastructure changed? | No | |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | Yes | `docs/architecture/site-facts.md` ("The pattern": a paragraph naming the RFC recording as aged rather than gated, with its age check, refusal and stated date; "Applying this to another generated file": a sentence naming the recording as the exception to steps 3, 4, 6 and 7; the "Already gated" row, "RFC completion data", "One published copy of each value" naming `data/rfc/history.json`, a section on the recording and its age rule, a section "RFC history" beside "Size history", the unverified Facts row settled by phase 7); `docs/contributing/gh-pages.md` ("Quality pages": its opening, the `/reference/rfcs/` paragraph, the report paragraph, the ledger paragraph and the graph's section; "Homepage evidence cards": the sentence saying no build publishes the file; the publication recorder commands, AC-27); `website/AI.md` (the requirement ledger in "Website architecture", the recording folder, the publication checklist); `docs/contributing/rfc-conformance-gates.md` ("The artifacts"); `docs/architecture/testing/test-health.md` ("Publication", Q-5); `plan/records/rfc-counting-history.md` (one paragraph: the graph counts every day with the rules of the day it is built); `plan/handover/site-one-page-build.md` (decision 1 points here) |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors spec plan/release/validation/spec-site-rfc-recorded-data.md` at implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/contributing/rfc-conformance-gates.md`, `docs/contributing/gh-pages.md` |

## Design presentation

### What changes

The website stops re-running the RFC check to render a page. One recorded
file, kept in a git-ignored folder of the website, holds what the RFC pages
need; every build renders from it, regenerates it only when it is over a week
old or absent, and `./le site rfc-data` or the weekly update regenerates it on
demand. That part is unchanged from the design of 2026-11-12, which rests on
the owner decisions D-1 to D-6.

New on 2026-11-29: the same recording holds a history of the proven MUSTs.
Each day since 31 October 2026 is counted again by today's counter, over the
tree of that day's last commit, when the recording is regenerated. A day is
counted once and kept under its commit and a counting-rules identifier; when
the counter changes, every day is counted again, so the graph never shows two
days counted two ways. The RFC compliance page gains a section, directly after
its headline cards, that graphs the number of proven MUSTs per day in `--green`, the color the page
already gives proven MUSTs, because a color names what a measure means and never grades it. It states no percentage, as no RFC page
does; the two percentages are graphed on the homepage card. A day
today's rules cannot read is a break in the curve, listed with the reason. The
figures reach the page through the `data-ze-history` markers as extended for
the countdown: one published file, `data/rfc/history.json`, filled by the
build and again by `site.js`.

New on 2026-11-30: the homepage card "Mandatory RFC requirements proven"
shows, under each of its two percentages, a progress graph of that percentage
per day, from the same history. Thomas chose it (C-1). The days are already
counted for the RFC compliance page, so the card adds no count: the history's
view publishes each percentage per day, by the counter that gives the figure
above it, and the card's graphs read the view through the same markers. On a
clean tree the newest point is the figure above it. A day the counter cannot
read is a gap in the line, never the day before carried forward, and a history
without two adjacent counted days draws no graph. Where the lines begin is the first counted
day from 31 October 2026, and the RFC compliance page names it. The card's
markup is being redesigned by another agent, and this spec writes none of it.

The spec moves from post-release engineering at P3 to release validation at
P2, in the `evidence` component.

### Before and after

1. The RFC compliance page, `/quality/rfc-compliance/`.
   Before: the page opens with the sections of the enrolled RFCs (the MUST
   bar and the overview bar), then the headline cards (`rfcComplianceCards`):
   the proof count over the tagged units, the compliance check result and the
   current test reviews. It states counts and no percentage, and nothing shows
   how the proven count moved.
   After: directly after the headline cards, a section "Proven requirements
   over time". Its lead reads, in the page's plain words: every day since 31
   October 2026 (or the first counted day after it) was counted again with
   today's rules, and it names the day the series starts. Then the newest
   day's proven MUST count and date, the first day's count and date, and a
   curve of the proven count per day, in green, the color the page's MUST
   bars give proven MUSTs, the same on every day. Under it: "0 days could not be counted", or
   the days and their reasons. Still no percentage on the page.
2. A day today's rules cannot read.
   Before: no such notion on the site.
   After: the curve stops and starts again around that day, and the section
   lists it, for example "2026-11-02: a summary did not parse" followed by the
   counter's own first line. It is never drawn at zero.
3. `./le site rfc-data`.
   Before (this spec's design of 2026-11-12): it prints the recording's path,
   its saved time, its commit and the gate's first line.
   After: it also reports the history, for example "history: 30 days from
   2026-10-31, 1 counted, 29 carried, 0 refused", and, before it starts
   counting, how many days it is about to count.
4. The published data.
   Before: `data/release-history.json`, `data/interop-history.json` and
   `data/repo-history.json` are the site's history files.
   After: `data/rfc/history.json` joins them: one entry per day with its
   commit, the three counts and the two shares, or the refusal, and the view
   the page's markers read.
5. The health page, `/quality/health/`.
   Before: its two RFC metrics are counted from the tree being built, like
   every other metric of the page.
   After: those two come from the recording, and the page says so beside
   them: "RFC data recorded on 2026-11-29 at" the recording's short commit,
   with the uncommitted-changes wording when it applies. Every other metric
   still describes the tree being built.
6. Preparing a publication.
   Before: a publication rebuild runs `./le site facts update` and
   `./le site history update`, then the full build, and that build runs the
   RFC check itself.
   After: it also runs `./le site rfc-data` before the build, whatever the
   recording's age, for the weekly update and for any other publication. A
   review build runs none of the three and reuses what is recorded.
7. The homepage card "Mandatory RFC requirements proven".
   Before: two percentages (as published on 2026-11-24, 57.7% of all the
   MUSTs and 80.2% of the MUSTs for what Ze builds), each with the words
   saying what it counts, and no sign of how they moved.
   After: the same two percentages and words, and under each a small graph of
   that percentage on every counted day since the lines begin, its newest
   point at the figure above it. A day today's rules cannot read leaves a gap
   in both lines. Before any day is counted, the card shows the two figures
   alone, with no empty frame.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Record one point at each publication from now on | Thomas chose the recount ("1 recompute"). A recorded series also starts empty, and each point would be counted by the rules of its own day |
| Count each day with that day's own le, as the update report does for the two ends of its range (`weekly_source.go`) | It answers the figure each day published. The Counting history alone records two changes of the counting inside the window, on 2026-11-13 and 2026-11-23, so the curve would mix counts made three ways, which the owner's comparison rule forbids |
| Count the days in every build, as the countdown reads its history | Reading a day's `plan/` listing is rendering; counting a day's corpus is a check over an export. "Building the website renders data; it never runs a check." |
| A committed `website/data/rfc/history.json` with `./le site rfc-history update` and `check`, like the size history | Counted once and shared by every machine, which the chosen design is not. Set aside because the owner put the RFC data in a git-ignored folder that is never pushed (D-1), and it would be a second file and a second command for RFC figures |
| A declared counting version, bumped with each Counting history entry, as the identifier | Far fewer recounts. Set aside because a change to the counter that nobody recorded would leave old days counted the old way with nothing to show it. It is the fallback when A-5's measurement says a whole recount costs too much, and it then comes with a check that counts one held day again on every regeneration and recounts everything on a mismatch |
| A digest of the source of `internal/le/rfc` as the identifier | The counter also runs `internal/le/linuxlimit`, `internal/le/rfc/graph` and the suite packages, so a change there would leave days counted two ways under one identifier |
| A digest of the counter's transitive packages as the identifier | Correct and narrower than the launcher's key, so it recounts less often. Set aside for now because it needs the Go tool to list the packages at each regeneration and a second key beside the one the launcher already keeps. It is the first fallback when phase 7 shows a whole recount costs too much |
| A keyword of `./le site build` that says "this build is for publication" and forces the regeneration | A second entry to the one regeneration seam. A publication rebuild already runs recorder commands before its build, and `./le site rfc-data` is one more of them |
| A marker family and a script of the graph's own, or drawing it in `rfc-figures.js` | Thomas ruled that the history markers are extended and no second mechanism is added (decision E) |
| Publishing the history in a file of its own beside the other history files, outside `data/rfc/` | The owner's rule puts RFC completion data under `data/rfc/` (`ai/META-DECISIONS-SITUATIONAL.md`, "Website design"), and the history is RFC completion data; the homepage card already reads it there |
| Naming the history in `data/rfc/index.json`, so the directory holds only what its index names | The index is written by `writeRFCData`, before the history step writes the file, so the index would name a file the RFC data step alone does not write; the index's readers have no use for it. One exempted path is the smaller contract (AC-34) |
| The shares as the main curve | Thomas asked for "the number". A share falls when an RFC is walked and its rows join the denominator, which reads as regress while the proven count rose |
| Starting on 1 October 2026, the quarter the countdown measures from | Today's counter refuses every day before 31 October (the Facts of `docs/architecture/site-facts.md`), so October would be thirty gaps |

### Documents departed from

Each departure follows from what Thomas ordered: in
`ai/META-DECISIONS-SITUATIONAL.md`, "Website design", that what the website
shows about RFC conformance comes from a recorded data file, that the build
does not run the RFC check to render a page, and that RFC completion data
lives under `data/rfc/`; and the RFC history he chose ("1 recompute") with its
homepage graphs (C-1). The pages below still describe the behavior before that
was built.

| Page and section | Says today | Says after this work |
|------------------|-----------|----------------------|
| `website/AI.md`, "Website architecture" | The requirement ledger "is derived once per build by `publishRFCLedger`", from one reading of the checkout | Every build writes the ledger from the recording; the checkout is read only when the recording is regenerated |
| `website/AI.md`, "Website architecture", the site facts paragraph | "Two of them are not derived" from the tree being built: the star count, and the command and configuration counts | A third set joins them, the RFC keys, derived from the recording; their `_sources` entry names the recording, its saved time and its commit |
| `docs/contributing/gh-pages.md`, "Quality pages", its opening | "Neither page computes a figure of its own." | The RFC compliance page's section "Proven requirements over time" prints figures the site package computes from the recorded history: the count of days that could not be counted, and the first and the newest counted day; every proven count it prints is still the RFC counter's own |
| `docs/architecture/site-facts.md`, "The pattern" | A published number's derivation "lands in a committed file", with one gate, a stage of `./le verify`, because "a generated file nobody gates goes stale in silence" | The RFC recording is the instance that is aged rather than gated: it is git-ignored (D-1) and nothing compares it with `HEAD` (D-5). A build regenerates it when it is absent or a week old, refuses one it cannot read, and every RFC page states its date, commit and any uncommitted work |
| `docs/architecture/site-facts.md`, "Applying this to another generated file" | Steps 3, 4, 6 and 7: a committed file, an `update` and `check` pair, a `./le verify` stage, a check that judges a commit | One sentence names the RFC recording as the exception to those four steps, with `./le site rfc-data` and the age rule in their place, and points to "The pattern" |
| `docs/architecture/site-facts.md`, "RFC completion data" | "The directory is removed and written whole on every build, so no file outlives the index that names it", and its file table lists the index, the per-RFC and the per-profile files | The directory also holds `data/rfc/history.json`, which the index does not name: the build's history step writes it after the directory is written whole, so no file there outlives the build that wrote it; the file table gains the history's row |
| `docs/architecture/site-facts.md`, "Not every fact can be committed" | The RFC requirement counts have "No copy. A second record of one fact is the drift this pattern removes" | The recording is a record of the RFC figures, git-ignored, never published, regenerated by age or on demand, and its date is stated on every RFC page |
| `docs/contributing/gh-pages.md`, "Quality pages" | "The RFC compliance report reads `internal/le/rfc`: `Collect` for the" requirements, `NewRenderInput` and `Check` | The report reads the recording, and those three run only at a regeneration |
| `docs/contributing/gh-pages.md`, "Quality pages", its opening | The two quality pages are "rendered from the tree being built" | The RFC compliance page, and the health page's two RFC metrics, are rendered from the recording, whose date and commit they state; the rest of the health page is still rendered from the tree being built |
| `docs/contributing/gh-pages.md`, "Quality pages", the `/reference/rfcs/` paragraph | The site "asks `rfc.StatusPage` for it", live, through `liveDocSources` | `liveDocSources` answers the status Markdown from the recording; `rfc.StatusPage` runs only at a regeneration |
| `docs/contributing/gh-pages.md`, "Quality pages", the requirement ledger paragraph | The ledger is "one reading of the checkout" per build, and "the aggregate page pays for that once" | The ledger and the gate's verdict are read from the recording at every build; the checkout is read, and `rfc.Check` run, once per regeneration |
| `docs/contributing/gh-pages.md`, "Homepage evidence cards" | "No build publishes that file yet, so the slots are empty" | Every build publishes `data/rfc/history.json`, and the card draws its graphs once the history holds two adjacent counted days |
| `docs/architecture/testing/test-health.md`, "Publication" | The health page is rendered "for the tree being built" | Its two RFC metrics come from the recording, and the page states the recording's date and commit beside them (AC-28); every other metric still comes from the tree being built |
| `docs/contributing/rfc-conformance-gates.md`, "The artifacts" | Each detail page carries "the state of every stored proof re-verified against the tree" | The state of every stored proof as of the recording, whose date the page states |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Does the homepage RFC panel also get a small curve of the proven count? The panel is fixed by an owner ruling: two figures, each saying what it counts, and the dependency map sentence | (a) recommended: yes, one small curve under the two figures, linking to the graph on the RFC compliance page. It reads the same published file, adds one element and removes none, and the homepage already shows the countdown's trend the same way. It is built after the page's graph is approved, with its own Owner rulings row and pinning test; (b) no: the graph stays on the RFC compliance page only | Thomas, 2026-11-30, voice-transcribed: "you know what, do the percentage progress - it is hard but I want it". Yes, and wider than (a): a graph of each of the card's two percentages per day, one under each figure, from the same history (G-10 to G-12, AC-29 to AC-33, D-7) |
| C-2 | When a later change to the counting rules makes today's counter unable to read an older day that is drawn today | (a) recommended: the start day stays 31 October 2026 and such a day becomes a break in the curve, listed with its reason. This follows from counting every day with today's rules; (b) the start day moves forward to the first day the counter reads, so the graph never shows a break and loses its oldest days | The main session's recommendation, applied pending Thomas's review; he did not rule on it on 2026-11-30. (a): a day the counter cannot read is a gap in every line, the RFC compliance page's and the homepage card's, with the counter's reason in the regeneration report and on the RFC compliance page; it is never drawn as the previous day's value carried forward, and the start day does not move for it (AC-21, AC-31) |
| C-3 | A fact this design cites is unverified: "Today's counter answers the tree of 2026-10-31 and of every later day". It is settled by counting each day's export once, the first implementation step; no agent may run that count during design | (a) recommended: approve the design with the start day declared as 31 October 2026. When that first count shows 31 October itself or many later days refused, the result is brought back to Thomas before the page is built; (b) have the count run before the design is approved | The main session's recommendation, applied pending Thomas's review; he did not rule on it on 2026-11-30. (a), with where the lines begin stated rather than brought back: the design is approved with no day before 31 October 2026 counted, and every line starts on 2026-10-31, or on the first counted day after it when today's counter refuses that day; the RFC compliance page says which day it starts (AC-20, AC-33). The measured days and their refusals (phase 7) are shown to him with the rendered pages |

## Implementation Steps

1. **Phase: Wiring** -- the action, the ignore entry, the age step and the regeneration seam as stubs
   - Tests: the Wiring Test rows
   - Verify: the tests reach the seam and fail on the stub
2. **Phase: Regeneration** -- the seam writes the whole recording with one atomic rename
   - Tests: `TestTheRFCDataCommandRegeneratesWhateverTheAge`, `TestABuildWithNoRecordingGeneratesItFirst`, `TestTheRecordingNeverReachesTheArtifact`
3. **Phase: Readers** -- each RFC producer, `publishRFCLedger`, `publishRFCData` and `publishSiteFacts` read the shared recording
   - Tests: `TestTheRFCPagesRenderIdenticallyFromTheRecording`, `TestABuildWithAFreshRecordingRunsNoRFCCheck`
4. **Phase: Age, refusal, date line, producer build**
   - Tests: the remaining unit tests and the boundary rows
5. **Phase: The weekly update** -- Phase 4 step 8 of `ai/skills/ze-weekly-update.md` runs `./le site rfc-data` before `./le site build`; `./le ai sync update` regenerates the harness copies
   - Tests: `TestTheWeeklyUpdateRegeneratesTheRecordingBeforeItsBuild`
6. **Phase: Docs** -- every page the Documentation Update Checklist names, in the same commits as the code they describe
7. **Phase: Measuring the history** -- before any history code: count an export of each day's last commit from 2026-10-31 to `HEAD` once with today's counter, and write into this spec, per day, the three counts, the first line of any refusal, and the time the export and the count took. The main thread runs it; an agent lists it as an owed command
   - Settles: A-5 (the cost), A-6 and the unverified row of `docs/architecture/site-facts.md`, "Facts", which is corrected with what was observed
   - Verify: when the cost is over the bound A-5 names, or no day at all is counted, the work returns to DESIGN and the result goes to Thomas. Refused days are gaps and a refused 2026-10-31 moves where the lines begin (C-2, C-3, applied pending his review); the measured days and their refusals are shown to him with the rendered pages
8. **Phase: History counting** -- the day selection, the counting-rules identifier, the counting seam, what is carried, the refused day, the `history` section of the recording, the command's report
   - Tests: `rfchistory_test.go`, written first and seen to fail
   - Verify: AC-14 to AC-18 and AC-25
9. **Phase: History on the page** -- starts once the marker extension is committed, and re-reads it first. The build step that publishes `data/rfc/history.json`, the view, the section's markup and words, the CSS, `namedArtifacts`, the browser test
   - Tests: `rfchistoryview_test.go` and the browser test, written once Thomas has approved the rendered page: a page still under his review is changed and shown, not tested (`ai/META-DECISIONS-SITUATIONAL.md`, "Website design")
   - Verify: AC-19 to AC-24 and AC-26. The page is rendered into `../gh-pages` and shown to Thomas before the tests are finalized and before any commit, as the website rule requires; the Owner rulings row is written once he has approved what he sees
10. **Phase: History on the homepage** -- starts once the RFC card's redesign is committed, and re-reads it first (A-10). The view's entries for the card's two graphs: each percentage per day as the counter chain's text, each graph's paths broken at refused days, no entry when no day is counted; the homepage producer's fill from the view read back
   - Tests: `TestTheHomeRFCCardGraphsEachPercentagePerDay`, `TestTheNewestHomeGraphPointIsTheHeadlinePercentage`, `TestARefusedDayIsAGapInTheHomeGraphs`, `TestAHistoryWithNoCountedDayDrawsNoGraph`, `TestAGraphNeedsTwoAdjacentCountedDays`, `TestTheLinesBeginAtTheFirstCountedDay`, the homepage half of `TestNoRFCHistoryDigitStandsOutsideAMarker`, and the homepage half of the browser test, written once Thomas has approved the rendered card
   - Verify: AC-29 to AC-33. The homepage is rendered into `../gh-pages` and shown to Thomas before the tests are finalized and before any commit. The graphs' Owner rulings row already exists and stays as it is

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Correctness | No RFC producer, and no site facts key, still calls an `rfc` collector when the recording is fresh |
| Naming | JSON keys of the recording are kebab-case |
| Data flow | A regeneration rewrites the whole recording, never part of it |
| Containment | Nothing from `website/recorded/` reaches the artifact or git |
| Triggers | The age step, `./le site rfc-data` and the weekly update all reach the one regeneration seam |
| Operator errors | The notice and every refusal name `./le site rfc-data` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The command exists | `./le help site` lists `rfc-data` |
| The folder is ignored | `git check-ignore website/recorded/` names the entry |
| A fresh build runs no RFC check | `./le test unit pkg path ./internal/le/site/ run 'Recording'` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | The recording is read back from disk: a schema it does not name and a field it does not carry are refused, never defaulted |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Owner Decisions Taken

| ID | Question | Owner's words | What the spec does |
|----|----------|---------------|--------------------|
| D-1 | Where the recording lives | "The data can be saved with the website itself." Then: "We should have a folder which is git ignored on the website where we put that data so it doesn't get pushed" | The recording is one file, `website/recorded/rfc-data.json`, in a folder `website/.gitignore` ignores (`/recorded/`). The code settles the tree: `trackedAndUntrackedSourceFiles` lists website sources with `--exclude-standard`, so an ignored folder there is never staged, never published and never pushed, and `sourceOnlyDirectories` gains it as defence. A folder in the gh-pages checkout does not fit: `cleanArtifact` removes every entry but `.git` when the build has no previous artifact, a build into another output would not find it, and that checkout's ignore list is fixed content the build writes and checks (`artifactIgnoreContent`, `publishedSourceOnly`). Consequences: a fresh checkout has no recording, so its first build regenerates; the saved time lives inside that file; nothing about the recording reaches git history; each checkout keeps its own |
| D-2 | How the week is measured | "The week is measured from the timestamp of the file saved." | The age is the build clock minus the saved time recorded in the file |
| D-3 | The command | `./le site rfc-data`: "ok" | A verb of the `site` area's action table, `Does: "update"`, `Writes: true`. A sub-area `./le site rfc update` would sit in `internal/le/site/rfc`, which the build must call and so could not import `site`, forcing the producers' projections out of it |
| D-4 | The weekly regeneration inside the build | Asked whether the build keeps the fifteen-minute check once a week, with a notice before it: "Yes" | When the recording is over a week old or absent, the build regenerates the whole recording, never part of it, after printing on stderr: the saved date or that it is absent, that the RFC check now runs and can take about fifteen minutes, and that `./le site rfc-data` refreshes it on demand |
| D-6 | The update report | "Yes, if it's a weekly update, it should force a full regeneration", then, correcting a misreading: "No, the fact that sometimes it could be slightly less than seven days when we update the weekly update due to the timing. So if we use a weekly update command, we must regenerate the site." | "Weekly update" is the update report the `ze-weekly-update` skill produces (`ai/skills/ze-weekly-update.md`), published about every two weeks (`ai/META-DECISIONS.md`, "Reports and messages"). When it runs, the recording can be just under seven days old, so the age rule would not refresh it. Producing it therefore always regenerates the whole recording, whatever its age, then builds the site. The hook is Phase 4 step 8 of the skill, which runs `./le site rfc-data` before `./le site build`: the skill is the weekly update's only entry point (no `./le weekly` verb builds the site), and calling the command keeps one implementation of the regeneration, where a forcing keyword on `./le site build` would be a second entry to the same seam |
| D-5 | What CI does | "Correct, we do not get the CI to generate the site. The site is always generated on request." | No step, criterion or test of this spec has CI build or publish the site or regenerate the recording, and nothing gates the recording's age or its agreement with HEAD. `./le rfc check` stays a verify stage |
| D-7 | Whether the homepage RFC card graphs its percentages over time (C-1), told that the homepage graph needs the full RFC ledger counted for every past day while the test graphs are cheap pattern counts | "you know what, do the percentage progress - it is hard but I want it" (2026-11-30, voice-transcribed) | Under each of the card's two percentages, a graph of that percentage per day, from the history the RFC compliance page graphs, through the same markers (G-10 to G-12, AC-29 to AC-33). The history's days are counted once, at regeneration, so the card adds no count |

C-2 and C-3 are not owner decisions: Thomas did not answer them on
2026-11-30, and the main session applied its recommendation to each pending
his review (Design presentation, Choices for Thomas). A refused day is a gap
with the counter's reason, never the previous value carried forward, and the
lines begin on 2026-10-31 or on the first counted day after it, which the RFC
compliance page names.

**Constraint from D-2.** A `git checkout`, a clone or a copy resets a file's
modification time, so a filesystem time would make a copied recording look
brand new or arbitrarily old. The spec therefore reads "the timestamp of the
file saved" as the time the regeneration saved it, recorded inside the file, as
the site facts snapshot already records `generated_at` and `published_at`. The
alternative, which the owner may choose instead: read the file's modification
time, which in an ignored folder no checkout touches, and accept that a copy of
the folder resets the week.

## Findings the owner's rules make wrong

| Finding | Evidence | Rule it contradicts |
|---------|----------|---------------------|
| CI builds the whole website | `.github/workflows/verify.yml`, step "Lay the published site down beside the checkout": it fetches the gh-pages branch and extracts it beside the checkout so that `TestBuildRendersEveryPublishedRoute` (`internal/le/site/site_test.go`), which "builds the real checkout the way a publish does" (the step's comment), can seed from it. That test calls `Build` over the real checkout into a temporary directory, under the verify stages CI runs. It publishes nothing, but it generates the site, and through `sharedCompliance` it runs `rfc.Check` once. Under this spec it would also find no recording in CI and take the regeneration seam | D-5: "we do not get the CI to generate the site." Not changed here: the workflow and the test are named for the owner's decision |

## Open Design Questions

| ID | Question | Evidence | Recommendation |
|----|----------|----------|----------------|
| Q-4 | What a one-producer build (`./le site build producer`) does with a stale or absent recording | The one-producer build is uncommitted (`plan/handover/site-one-page-build.md`). It skips `refreshNativeSurfaces`, where `publishRFCLedger` and `publishRFCData` write the published RFC data files | It follows the same age rule as any build: regenerate the whole recording, then render the named producers from it. The implementer confirms that a named RFC producer rendered from a new recording, beside published RFC data files the producer build did not rewrite, publishes nothing that disagrees; where it would, the producer build also rewrites those files from the recording |
| Q-5 | Which collections the recording replaces | Current Behavior, rows 1 to 9 | Replaces rows 2 to 8, including the health page's two RFC metrics (row 5), which are RFC figures on the site: `testhealth` gains a render that takes them as input, and `./le test health update` keeps reading live. Row 1, the freshness pass, stays (handover decision 3) |
| Q-6 | Whether the build still needs `derived.EnsureAll` to rebuild the RFC derived artifacts (row 9) | The status page is read live through `liveDocSources`; the shards are named only as link targets | The implementer verifies whether any build step reads an RFC derived artifact off disk. If none does, the build skips them, so a fresh recording runs no RFC collection at all |
| Q-7 | Whether a one-producer build (`./le site build producer rfc-compliance`) writes `data/rfc/history.json` | The file is written in `refreshNativeSurfaces`, which a one-producer build skips (Q-4); the section's fill reads the file back | The RFC compliance producer writes the file itself when the artifact holds none or holds another recording's, so its page never fills from a history that is not the recording's. The homepage producer, built alone, follows the same rule, so its two graphs never fill from another recording's history. The implementer confirms both against the one-producer build once that build is committed |
| Q-8 | Whether one export per day can be narrowed to the paths the counter reads | `export.Commit` extracts the whole tree with `vendor/`; the counter reads `standards/rfc/`, the test roots `cmd`, `internal`, `pkg` and `test`, production Go and `.github/workflows` | Not in the first version: the export is used as it is. Phase 7 measures it, and a narrower export is taken up only when that measurement shows the export, not the count, is the cost. It would be a keyword of `export.Commit`, used by this caller, never a second exporter |

## Design Insights

- The history's curves break at a refused day inside one path: a path may hold several separate strokes, so one attribute marker carries a curve with gaps and the fill needs no list of segments.
- The curves carry no color of their own. The view holds no style value, and the stylesheet draws the compliance curve in `--green` and the homepage graphs in `--release-figure-3`, so a file replaced in the browser can change a curve's shape and never what its color means.
- The update report already counts a past commit, with that commit's own le (`weekly_source.go`). The history is the opposite reading of the same export: one counter over many trees, where the report runs many counters over two.
- The RFC check is one of eight corpus collections per build, not the only cost. One recording read once per build removes all eight while it is fresh, which is what lets a one-sentence page edit publish in minutes.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One recording file in a git-ignored `website/recorded/` | An ignored folder in the gh-pages checkout; a committed file under `website/data/` | The owner wants it ignored and never pushed (D-1); the source listing already excludes ignored files, while the gh-pages checkout's ignore list is fixed by the build and the tree is wiped when no previous artifact exists |
| The saved time is recorded inside the file | Filesystem modification time | A checkout, clone or copy resets it |
| The whole recording is regenerated and written with one rename | Regenerating only the stale part | The owner's "force a full regeneration" (D-4); a whole file is never half old |
| The weekly update runs `./le site rfc-data` before its build | A `./le site build` keyword that forces the regeneration | One implementation and one entry point for "regenerate the recording"; the skill is the weekly update's only route to the site build (D-6) |
| An unreadable recording is refused | Silently regenerated | A broken recording is a defect to see, and the command that clears it is one line |
| Every day of the history is counted by today's counter, over an export of that day's last commit | The figure each day published, read with that day's own le; a point recorded at each publication | Thomas chose the recount, and his comparison rule allows two figures side by side only when counted the same way |
| The days are counted where the recording is regenerated, and kept in the recording | Counting in every build; a committed history file with its own command | A count is a check, which a build never runs; the recording is where the owner put the RFC data, and it already has the three triggers a count needs |
| The counting-rules identifier is the launcher's input key of the running le | A digest of `internal/le/rfc` alone; a digest of the counter's transitive packages, listed by the Go tool; a declared version constant tied to the Counting history, with one held day counted again as a check | The counter reaches `internal/le/linuxlimit`, `internal/le/rfc/graph` and the suite packages, so a digest of one package would keep days counted two ways under one identifier. The launcher's key already names everything the binary was built from, is written at build time, and needs no list and no call to the Go tool. It is wider than the counter, so its price is a whole recount at practically every regeneration (R-7), which phase 7 measures. The transitive digest is narrower and is the first fallback, the declared version the second |
| A carried day keeps its entry across a regeneration that rewrites everything else | Counting every day at every regeneration | A day's figures depend on its commit and on the counter alone. The owner's "full regeneration" (D-4) is about the RFC data of the tree, which is still derived whole; carrying a day copies a result that would come out the same |
| A refused day is a gap with the counter's reason; any other failure stops the regeneration | Recording every failure as a gap; drawing zero; joining the curve across | A gap says "today's rules cannot read this day". A full disk or a failed export is not that, and recording it as one would publish a reason nobody observed |
| The start day, 2026-10-31, is declared once, beside the history's code, and cited to the Facts of `docs/architecture/site-facts.md` | Deriving it as the first day the counter reads; the quarter of `release-components.json` | A derived start would move silently when a rule tightens (R-6), and Thomas ruled the day. The quarter is 1 October, which cannot be counted. Where the lines begin is the first counted day from it, which is 2026-10-31 unless today's counter refuses that day; the RFC compliance page names it, so a refused first day moves the lines' beginning visibly and never the declared start (C-3, applied pending Thomas's review) |
| The homepage card's graphs read the RFC history's view, and their values are the counter chain's own percentage of each day | A series of the card's own, kept beside the site facts; a percentage computed in the view from the stored counts; graphs counted live in the homepage build | One history and one counter (G-10, G-11): a second series would be a second record of the same figures, a view that recomputed a share could round apart from the figure printed above it, and a count in a build is a check, which a build never runs |
| The history is published as `data/rfc/history.json`, with a `view` section, and shown through the history markers | The same file drawn by `rfc-figures.js`; a marker family of its own; a file outside `data/rfc/` | Decision E: one mechanism for a history's figures. The owner's rule puts RFC completion data under `data/rfc/`, and the history is written there after the directory is written whole, the one file its index does not name (AC-34) |
| The compliance curve is drawn in `--green`, the page's color for proven MUSTs (`.rfc-seg-ze-proven`); the homepage graphs keep `--release-figure-3` | The neutral tone; `--release-figure-3` on the compliance page too; each day colored on the countdown's far-to-near scale by its share of the built MUSTs proven | A color names what the measure MEANS, never how well Ze scores on it (`docs/contributing/gh-pages.md`, "Quality pages"): the curve counts proven MUSTs, and green already means proven on that page. The neutral tone would say the curve is a population, not an outcome. The homepage color names the card, not the measure. A graded color would score each day. No new token |

## Known Limitations
- The pages can lag the code by up to a week, by the owner's design. The page states the date.
- Each checkout keeps its own recording, so two machines can publish data of different dates until one regenerates.
- The feature-freshness pass still collects the corpus in a full build: handover decision 3, not taken.
- The history starts on 31 October 2026, or on the first counted day after it when today's counter refuses that day. October cannot be counted by today's rules, and no figure published in October is drawn in its place.
- The homepage graphs show no reason for a gap: the regeneration report and the RFC compliance page carry it.
- The history shows what today's rules find in each day's tree, not what the site published that day. A proof that verified then and reads stale now counts as unproven on that day (R-9).
- Each checkout counts the history for itself on its first regeneration, because the recording is never pushed.
- A commit that changes any input of le, not only the counter, counts every day again at the next regeneration (R-7).
- The graph's newest point is the newest committed day. Work not yet committed shows in the headline, when the recording was taken from such a tree, and not in the graph.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout. No agent runs any `./le verify` command
- [ ] Feature code integrated (`internal/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: tooling, no protocol peer)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/release/validation/spec-site-rfc-recorded-data.md` only, in the same `./le commit create` script
