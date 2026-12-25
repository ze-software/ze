# Feature maturity

Every public statement of how mature a Ze feature is comes from one declaration
per feature, `features/<id>.md`. `./le feature check` refuses a declaration
whose level its evidence does not support, and `./le feature report` says, for
every feature, how far it is from the next level. The live vocabulary and every
feature's state are what `./le feature report` prints; this page explains the
model and does not copy them.

<!-- source: internal/le/feature/vocabulary.go -- Kind, Scope, Level, StatusLabel -->
<!-- source: internal/le/feature/declaration.go -- Parse, Load -->
<!-- source: internal/le/feature/check.go -- Check -->
<!-- source: internal/le/feature/runrecord.go -- RunRecord -->
<!-- source: internal/le/feature/scenariotree.go -- scenarioTreeID -->

## The declaration

A declaration is a Markdown file with a `## Meta` table of `| Field | Value |`
rows and a `## Description` section holding the public prose (`Parse` reads both
a single-line flattened `Description` for `docs/features.md` and a formatting-preserving
`RawDescription` for structured surfaces). The file stem
is the feature id. Adding a feature is adding one file: the directory listing
is the registration, and no Go changes. A list-valued cell separates its items
with a comma and a space. A Go test item is `path/to/x_test.go::TestName`, the
spelling a discrimination record uses. Each declaration also carries a
`| Subsystem | <id> |` row naming one of the components declared in
`website/data/release-components.json`; `./le feature check` refuses a missing
or unknown id when that catalog is present, and an edit that touches only the
`Subsystem` row does not invalidate an earlier `Doc review`.

<!-- source: internal/le/feature/check.go -- loadSubsystems, checkSubsystem -->
<!-- source: internal/le/feature/staleness.go -- declarationChangedAfter -->
<!-- source: internal/le/feature/declaration.go -- stripSubsystemRow -->

A feature has two separate facts:

| Axis | Question |
|------|----------|
| Scope | How much of the stated feature exists: complete, partial, future, rejected |
| Level | How well the implemented scope is proven: supported, experimental, stub-backed |

A partial scope lists its Scope gaps, and its public status carries
"(partial)". A future or rejected feature has no level.

Kind decides what each criterion means: a protocol needs interop against a
third-party implementation, a daemon surface needs a test that drives the
user's command, an umbrella has no evidence of its own and is bounded by the
worst of its Parts.

## The ceiling

The check computes the highest level the evidence supports and refuses a
declared level above it. A declared level below it is reported as a promotion
candidate, never refused: maturity is a release decision bounded above by
evidence.

Supported requires, among the criteria the report names:

| Criterion | Evidence the check reads |
|-----------|--------------------------|
| S1 real path | at least one real-path test, and a recorded green run of each one; a promotion needs each run current |
| S2 interop | for a protocol feature, at least one Interop scenario not listed in Stub evidence, and a recorded green run of each such scenario; a promotion needs each run current |
| S3 RFC | each listed enrolled stem walked (a valid extraction sign-off), with every attainable mandatory row proven by a verified discrimination record; an unenrolled stem is reported as a bound |
| S4 docs | a Docs page and a Doc review |
| S5 defects | no `plan/release/fixes/` spec declaring a change to a Components path: a directory under its Subsystems changed that is the component, lies under it or holds it, or, in an older spec, the path named in its Files to Modify; and a Defect review no older than the newest journal row naming one ("re-review owed") |
| S6 not stub-only | at least one real-path or interop item not listed in Stub evidence |
| Extra criteria | every extra criterion gating Supported resolves |

<!-- source: internal/le/feature/check.go -- releaseFixSpecs, criterionDefects -->

S3 reads the RFC package's derived proof figure (`rfc.StemFiguresOf`, the
figure `./le rfc tree` and the RFC status page print) and never an authored
status. A row the summary excludes from the ceiling (`{not-applicable}`,
`{lower-layer}`, `{feature-declined}`, `{linux-limit}`) is not attainable, so
it does not block: a requirement Linux cannot provide never holds a feature
below Supported. A `{gap}` or `{partial}` row stays attainable and is never
proven, so it does. The unmet line names the stem and its figure, as
`S3: rfcNNNN not walked` or `S3: rfcNNNN mandatory P of A attainable proven`.
Walking and recording are in
[the RFC conformance gates](rfc-conformance-gates.md).

<!-- source: internal/le/feature/check.go -- criterionRFC, rfcProofUnmet, stemFigures -->
<!-- source: internal/le/rfc/profilecoverage.go -- StemFiguresOf -->

A level once Supported stays Supported (owner decision 2026-10-08). A
promotion, a declaration raised to Supported where `HEAD` holds it below
Supported or not at all, needs every counted run current, as "Recorded runs"
defines it. Once `HEAD` holds the level, a counted run that goes stale never
lowers the ceiling: the check accepts it and `./le feature report` lists it
under `warnings`, each naming why it is stale. A test or scenario never run
still leaves Supported unmet, held or not, because a stale run was green once
and a missing run never was. The check before a commit judges the working tree
against `HEAD`, so the commit that raises the level is the one judged as a
promotion.

<!-- source: internal/le/feature/held.go -- warnStale, holdsSupported -->

A real-path test file counts only when a runner of the repository runs it, and
each runner's own declaration answers, never a list kept by the check
(`runnerOf` in `internal/le/feature/runner.go`). A `.ci` is
`test/<dir>/<name>.ci` and is accepted when a functional suite is named `<dir>`
(`testfunctional.SuiteNamed`), when `le test bgp <dir>` walks it
(`layout.BgpRunnerDir`, which is how `test/chaos-web/` runs), or when a harness
package registers a `le test <dir>` command (how `test/pppoe/` runs). An `.et`
sits anywhere under the directory the editor runner walks
(`layout.EditorSuiteDir`, `layout.EditorTestSuffix`). A file none of them walks runs
nowhere, so it is refused even though it exists. A Docs or Page path that a
registered derived artifact produces (`derived.All`) resolves even when the
checkout has not rendered it yet. An Interop entry is
`<suite>/<scenario>` and resolves through the suite's catalog, which each lab
registers from the same `interoplab.Discover` call its runner makes
(`interoplab.RegisterCatalog`); an unknown suite or scenario is refused at every
level. The RSVP-TE and flow-export interop tests are Go integration tests in
their plugin packages, not Discover scenarios, so no catalog lists them yet.

An `Extra criteria` cell holds items separated by `; `, each
`<level>: <criterion> = <evidence>`. The evidence is a pointer, resolved as an
Interop entry, a real-path test item or a repository path, or a dated
attestation. A pointer that does not resolve leaves the gated level and every
level above it unmet, and so does an Interop entry pointer with no recorded
green run, or with a stale one on a promotion.

A path that does not exist, escapes the repository, or names a Go test function
its file does not declare is refused at every level.

## Recorded runs

"The test exists" never reaches Supported, and neither does "the scenario
exists". A green run is recorded in `features/runs/<id>.json`, committed beside
the declarations: under `runs`, each real-path test with the git blob id of its
file when it passed; under `interop`, each Interop entry that counts toward a
level (every one not listed in Stub evidence, and every extra criterion pointer
naming one) with the git tree id of its scenario directory when it passed. A run
is current while that id is unchanged AND it is no more than 30 days old
(`runAgeDaysMax` in `internal/le/feature/runrecord.go`): recorded on day 0, it
is current on day 30 and stale on day 31. A stale run blocks a promotion and
only warns on a level `HEAD` already holds ("The ceiling"). Editing the test or anything in the
scenario directory makes the run stale at once, and the check says which:
`stale: test changed since its recorded green run` (or `scenario changed`)
against `stale: older than 30 days (recorded <date>)`. The age bound exists
because the id covers the test file and nothing it reads: a run outlived a
fixture change in f02d58da88, and keying the id on every package a test imports
would stale most runs on every commit. Ages are counted in UTC calendar days,
the day `feature run` dates a run with; a run dated after today refuses its
record, because it would never age out. Only passes are recorded.

Both ids are computed over the working tree, so a run recorded before a commit
stays current through it, and a shallow CI checkout needs no history. The tree
id covers the files git would track under the scenario directory, tracked or
untracked but never ignored, each hashed as it is on disk; on a clean checkout
it equals `git rev-parse HEAD:<dir>`. A record written before interop runs were
recorded has no `interop` key and reads as no scenario run.

A case with `option=needs-build-tag` runs against the normal daemon when its
tags already match. If the case needs a tag added or omitted, feature run
builds a separate functional binary set for those tags. Cases that need the
same changes share a set on the same host or guest. The suite checks the built
daemon's own tag metadata before it runs the case.
<!-- source: internal/le/feature/recordrun_buildtags.go -- placeFeatureCI, repoRunner.caseSet, repoRunner.guestSet -->
<!-- test: internal/le/feature/recordrun_buildtags_test.go TestFeatureRunChoosesDUTFromCaseBuildTags -->

`./le feature run feature <id>` is the writer. It runs each real-path
item through the repository's own runner, `go test -run ^Name$ -v` for a Go test
and the runner `runnerOf` answers for a `.ci` or `.et`, over an isolated binary
set, and writes the record only when every item was observed passing. The exit
code alone is not the observation: the item's own PASS line must be in the
output, ending with the selector that runner was given (the stem for a `.ci`,
the repository path for an `.et`), because a `-run` pattern that matched
nothing exits 0. A skip is never a pass. A `.ci` that declares
`option=needs-linux`, with or without `caps=`, and that this host would skip
(`runner.NeedsGuest`, the parser's own skip decision) runs in a throwaway boot of
Ze's own system instead. Before the first item runs, when any item is such a
`.ci`, feature run builds the guest route once: it cross-builds the guest
daemons and the guest le under `tmp/qemu/feature-record-run/linux-<arch>/`,
reads the le's SHA-256, ensures the docker-host image and resolves its runtime
kernel. A build that fails refuses the run before any item. Each such test then
runs `le test qemu docker-lab kernel <vmlinuz> image <image> harness guest-le
<guest le> ... command '<guest le> test qemu all test <path>'`, which runs that
one test through the suite `test qemu all` gives its directory,
network-namespace preparation included, and builds nothing: each guest test uses the binary set prepared for its declared tags before the
first test ran. Before each boot feature
run reads the le's digest again; a le that is gone or holds other bytes
(another `le feature run` builds into the same directory) refuses the run,
naming the path and the fix: run one `./le feature run` at a time, then run it
again. The check is the digest, not the file's age, because `go build` leaves
an up-to-date output untouched. The guest runner's own PASS line is still the
observation.
<!-- source: internal/le/feature/recordrun_guestbuild.go -- repoRunner.guestReady, buildGuestRoute, guestBuild.unchanged -->
<!-- test: internal/le/feature/recordrun_guest_test.go TestAFeatureRunBuildsTheGuestRouteOnce, TestAFeatureRunRefusesAGuestLeReplacedSinceItsBuild --> When the
guest route cannot run here (no QEMU, no KVM access, no image), the refusal
says the test skips on this host and quotes the route's own error. A
`test/pppoe/` test declares `option=netns-link` and skips outside `./le test
qemu pppoe`, which feature run does not drive, so it observes a skip and
records nothing. The chaos-web suite runs under the isolated set like any other:
its `le chaos run` step is the set's own `le`. A failure, a missing PASS line,
or a test file that changed during the run writes nothing.

It then runs each counted Interop entry through its suite's own runner: the
catalog's `RunScenario` (`interoplab.Catalog`), which each lab registers beside
its scenario list and which calls the same `RunAt` its `./le test integration`
or `./le test deployment` action calls, with the scenario name as the selector.
Docker is required. The observation is the suite report: it must report
exactly one scenario, under that name, passed, with no setup error and exit
code 0. A failed scenario, a report of another scenario or of none, a run that
outlasts its two-hour deadline, or a scenario directory that changed during the
run writes nothing.

`./le feature run due <days>` re-records, one feature at a time, every
feature holding a recorded run older than `<days>` days, and reports each with
its oldest run's date and whether it recorded; one refused feature does not
stop the others, and any refusal exits 1. `<days>` is at most 30, since a bound
above it would skip runs that are already stale; a feature with no record is
not due, because a first record is a decision, not a refresh.

`./le site build` warns before it publishes. It names, on stderr and under
`stale-supported` in its report, every feature `HEAD` holds at Supported that
carries a stale run, one line per run, and says how to re-record them.
`./le site build refresh` re-records each of those features through
`feature run` first, reports under `refreshed` which ones recorded, and warns
only for what is still stale. The refresh is a keyword and never a prompt,
because the build runs in scripts and agents; it is never the default, because
`feature run` runs real tests, some of which need Docker or a QEMU guest. A
refresh that records nothing leaves the level standing and the warning in
place. The records it writes are committed like any other. No workflow
re-records: `.github/workflows/evidence-nightly.yml` holds `contents: read`
and no workflow in the repository writes back to it.

<!-- source: internal/le/site/freshness.go -- freshness, writeStaleWarning -->
<!-- source: internal/le/feature/due.go -- StaleSupported, RefreshStale -->

## Attestations

What no check can prove, that the page and the row prose match the producing
code, rests on a dated attestation: `Doc review` and `Defect review` each read
`YYYY-MM-DD: what was judged`. A date with nothing judged is refused.

A Doc review older than the newest change to a listed Docs page or to the
declaration file is refused at every level, Experimental included: a sentence
known to be unchecked is never published, so the commit waits for the prose fix
or a fresh review. A change date is the committer date of the newest commit
touching the path, or today for a path with uncommitted changes. A shallow
checkout has no history to read it from, and the check refuses to answer there.

A closing spec's news fragment can say `checked: <page>`. The two statements
do not replace each other:

| Statement | What it says | What it leaves out |
|-----------|--------------|--------------------|
| `Doc review` | the declaration and every page of its `Docs` row match the code | the `Page` row, the pages written only for the website, the comparison pages, and code that changed under a page that did not |
| `checked` | one page is still right after one spec's change | the rest of the feature. It does not renew the `Doc review` |

A closure that changes a page of the `Docs` row owes a renewed `Doc review`, as
any other change to that page does.
<!-- source: internal/le/commit/newsowed.go -- newsCheckedPages, newsOwedText -->
<!-- source: internal/le/feature/staleness.go -- staleDocReview -->

## What a commit is refused for

`./le feature check` judges a whole tree. `./le commit create` runs a narrower
check, over what the commit adds: debt its parent already holds never refuses
it. Each refusal names the file and the edit that repairs it.

| What the commit does | Why it is refused |
|----------------------|-------------------|
| A direct child of `internal/plugins`, `internal/component` or `internal/component/bgp/plugins` registers for the first time, and no declaration names it or a path below it | The website lists what ships from the declarations, so nothing would mention the new directory. Add it to the `Components` of the feature it belongs to and renew that `Doc review`, or write a new declaration, with Scope `future` when the feature is not there yet |
| A carried declaration does not parse, and it is new or its parent's text parsed | The feature status page renders from the declarations, and one that does not parse stops it |
| A carried declaration gains an `RFCs` entry whose RFC has no summary, or whose summary is not accounted for | The website would list an RFC that the published share of proven requirements leaves out. Finish the summary, or remove the entry when there is none |
| A carried declaration gains an `RFCs` entry that is no document's name, such as `RFC7600` | An entry is the file name of a summary without its `.md`, so nothing finds the RFC. The refusal gives the right spelling, `rfc7600` |

A directory registers when it holds shipped Go that declares a package `init`,
or a YANG module in a `yang/` directory: the `init` that registers a module is
generated, and git does not track it. A directory with neither ships no
feature and owes nothing. A declaration that names only a directory above the
new one does not count, because `features/plugins.md` names the whole BGP
plugin directory, and neither does one with Scope `rejected`, because the
directory ships. A deeper directory, such as a new backend, belongs to its
plugin and is not judged.

A directory that moves is not new. The commit must remove every file that
registered the old directory, which no declaration of the parent named, and one
of those files must be in the new directory with nothing changed but the
directory's name, spelled with underscores or with hyphens. So keep one registering file (a YANG module is one) free of
other edits in the commit that moves a plugin. An `RFCs` entry that moves is not
new either: one that leaves a declaration the commit removes or edits may
appear in another.

The declarations also say which component owns a directory. The owners are the
declarations with the longest `Components` path at or above it, or, when there
is none, those with a path below it. A declaration that names
`internal/plugins`, `internal/component` or `internal/component/bgp/plugins`
itself owns that directory alone and nothing below it, so
`features/bgp-protocol.md` owns graceful restart and `features/plugins.md` does
not. `./le commit create` compares a carried spec's `Subsystem` row with the
owners ([the spec workflow](spec-workflow.md)).

<!-- source: internal/le/feature/change.go -- judgeChange, judgeDeclarations, misspelledRefusal, judgeDirectories, movedFrom, registersAtInit, DeclarationsLeft -->
<!-- source: internal/le/feature/owner.go -- OwnersOf, holdsDirectory -->

## The published surfaces

Two public surfaces state feature maturity, and both derive it from the
declarations. Neither one carries a status a person typed.

`docs/features.md` is a derived artifact, not a tracked file. `RenderPage`
writes it from the declarations: one table for each Kind, in the order the
vocabulary declares the Kinds, and the rows of each table ordered by name. A row
holds the linked name, the status label for its scope and level, and the
Description verbatim. A partial row adds its Scope gaps, and an umbrella row
names each part with that part's status. A part keeps its own row too. The page
renders at session start, after an edit to a file directly under `features/`
(a run record does not feed it), and in every site build through
`derived.EnsureAll`. A declaration the parser refuses stops the render, so a
feature never drops off the page in silence.

On the public website, `/release/master/reference/feature-status/` is published by the
dedicated `feature-status` producer (`internal/le/site/featurestatus.go`), which
reads `features/*.md` directly and renders a `#terminology` definition block
(anchored per scope and level term plus the six Supported gates), a search and
filter bar, subsystem groups ordered by `website/data/release-components.json`,
and collapsible rows with formatted descriptions, dedicated Scope gaps callouts,
and RFC compliance links. A link to the status page from a tracked file goes to
`/release/master/reference/feature-status/`, because GitHub holds no copy of `docs/features.md`.

<!-- source: internal/le/feature/render.go -- RenderPage, feedsPage, rebuildPage -->
<!-- source: internal/le/feature/register.go -- derived.Register -->
<!-- source: internal/le/site/featurestatus.go -- renderFeatureStatus -->
<!-- source: internal/le/site/docsmanifest.go -- docsDestinationExact -->

A site feature card in `website/data/features.json` names, in `features`, the
ids of the declarations it describes, and it holds no status. `CardMaturity`
derives one of four states from those declarations: `CardSupported` (every
declaration is `complete` and `supported`), `CardStubBacked` (every declaration
is `complete` and `supported` or `stub-backed`, accepted for the first release
when no real external peer is available), `CardComplete` (every declaration is
`complete` with at least one `experimental`), and `CardPartial` (any declaration
is `partial` or unshipped alongside an implemented one). `core` holds
`CardSupported` and `CardStubBacked` cards, `complete` holds `CardComplete`
cards (solid borders), and `partial` holds `CardPartial` cards (dashed borders).
Each card renders two linked bubbles matching the two axes in
`/release/master/reference/feature-status/#terminology`. The build refuses a card that names no
feature, names an id no declaration holds, names only future or rejected
features, or still carries a `status` key. The published feature count is the
number of cards the build keeps, so a level change moves a card between the
sections but does not change the count. A section with no card is not
published. The features page, the homepage, the site facts and `llms.txt` all
read the cards through `loadFeatureData`.

Give every card a stable `id`, a short
`summary`, search `aliases` and three practical highlights in `bullets`.
Set `href` to the guide's logical route, for example `guides/bfd/` or
`guides/configuration-model/#dhcp-server`. Leave the release prefix to the
build. Cards may share a guide if their links identify distinct sections.
For a new task, add its `label`, `href` and `desc` once to the top-level
`tasks` dictionary. List the task IDs in `related` in sidebar order.
The generator resolves destinations against the documentation sources
and builds the return link to `features/#feature-<id>`. A guide with more
than two features groups the links by topic.

The project activity and testing evidence cards use `kind` values
`project` and `evidence` respectively. Omit `related` and the guide
directory entry for those cards. Record the reason for leaving a
declaration outside the catalogue in `uncataloged`, keyed by its ID.
Every declaration needs a card or an explanation. A published guide that
no card reaches, as its guide or a related task, needs a reason in
`uncataloged-guides`. The build rejects overlaps and unknown IDs.
<!-- source: internal/le/site/datapages.go -- resolveTasks, checkCoverage, validateDestination -->
<!-- source: internal/le/site/guide_navigation.go -- guideGroups, guideTopics -->

In `website/guides/index.md`, put the marker immediately after the guide
link in its existing section. For example, BFD belongs under Route traffic.

```markdown
- [BFD](bfd/) <!-- feature-guide -->
```

The directory uses the card's summary and links back to its overview.
The docs build requires one marker per primary guide. Keep any links to
additional tasks after the marker.
<!-- source: internal/le/site/guide_navigation.go -- expandIndex -->

The card ID identifies a reader's task. Each ID in `features` identifies
an engineering declaration. When several cards use the same declaration,
their evidence applies to the wider capability. For example, the AI Agent
Skills card combines the AI-First Design declaration with the
self-documenting system.
<!-- source: internal/le/site/guide_navigation.go -- validateGuideTargets, loadGuideNavigation, guideSidebar -->
<!-- source: internal/le/site/datapages.go -- featureCard.validate, evidenceLabel, featuresMirror -->

<!-- source: internal/le/feature/render.go -- CardMaturity, CardShipped, CardState -->
<!-- source: internal/le/site/datapages.go -- loadFeatureData, featureData.place -->
<!-- source: internal/le/site/facts.go -- factsFromSiteData -->

To add a feature, add its declaration: the page follows. To show it on the
site, name its id in the card that describes it, or add a card. To change what
a card's bullets claim, change the declarations it names first, because a card
states nothing its declarations do not.
