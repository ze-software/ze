# Handover: homepage countdown follow-ups and the RFC coverage graph

Written 2026-11-28 by the session that built the homepage countdown
(commit a07818664a, "site: homepage countdown to the first release").

## Owner request still open

Thomas (voice-transcribed): "Are we also graphing the number of RFC tests we
are covering over time, like we done with this spec. If not, we should add a
similar graph for that information".

The site graphs no RFC coverage over time today: the RFC pages show the
current figures and the "Counting history" note (rfcCountingHistory in
internal/le/site/rfcreader.go). The counting rules changed many times, and the
website ruling in ai/META-DECISIONS-SITUATIONAL.md ("Website design") allows
comparing figures only when they were counted the same way.

Recommendation put to Thomas, not yet answered: recompute each day since the
quarter began (1 October 2026) with today's counting rules from the committed
RFC summaries (rfc/short/) and discrimination records (rfc/discrimination/),
at build time, the way internal/le/site/home_release_history.go derives the
spec countdown, and draw it with the same far-to-near colours. The other
option was recording a point at each publication from now on.

## Countdown follow-ups

| # | Item | State |
|---|------|-------|
| 1 | Give every release spec a Subsystem header row so a new spec cannot be left out of website/data/release-components.json (today it shows in a "Not yet assigned" cell) | Recommended to Thomas, not answered |
| 2 | A name listed in release-components.json that matches no spec counts as closed (a misspelling or a spec closed before the quarter inflates a cell); refuse such a name in homeReleaseProgress | Found by the test agent, not fixed |
| 3 | The section writes its figures into the HTML; the website ruling says changing values live in one JSON file rendered by JavaScript. data/release-history.json is published but no page reads it | Not fixed |
| 4 | namedArtifacts (internal/le/site/producer.go) does not list data/release-history.json, so ./le site check would not notice it missing | Not fixed |
| 5 | Publication: Thomas asked to push main and publish the website. Pushing main needs his terminal (./le commit push). ../gh-pages was 3 commits behind its upstream with local build output, and le has no command that commits or pushes it | Waiting on Thomas |

## Owner request: redesign "Where the 428 scenarios are defined."

Thomas (voice-transcribed): the homepage scenario table "will gain from looking
more like what we have added at the top", then: "have two columns on the left
the name into a box which have a gradient a bit like we have with completion
and the graph ... by splitting the page in two the line will wrap giving more
height to every section allowing that box to work", then "yes and inside the
box you could graph the percentage of the time like you done above".

Agreed design (approved by Thomas on 2026-11-29; build it, then show him the
rendered page in ../gh-pages before committing):

- The section becomes a card like the countdown (internal/le/site/home_release.go
  and the CSS block "Homepage countdown to the first release" in
  website/assets/css/30-components.css): a large gradient total (the
  interop.scenarios figure, 428 today), and tiles for the lab suites
  (interop.suite_count), the number of areas, and the scenarios added since the
  quarter began (derived from git at each build, as
  internal/le/site/home_release_history.go derives the countdown).
- The areas are laid out in two columns, one row per area, ordered by scenario
  count (most first). Each row has, on the left, a box with a gradient fill
  (coloured like the countdown cells, here by the area's share of all
  scenarios) holding the area's name, its count and, inside the box, a small
  graph of its number of scenarios each day over the quarter, like the
  countdown cells' sparklines. Thomas corrected an earlier reading: the graph
  shows the number of scenarios over time, not a percentage ("inside the box
  you could graph the number of the time like you done above"). On the right is the "What the cases cover" text, kept visible;
  the half-width column makes it wrap, which gives each row the height the box
  needs.
- Family colours (routing, access, security, services, multi-node) as a small
  legend, from the countdown palette. No text is dropped (website style guide,
  information preservation). The section's current table lives in
  homeTemplate (internal/le/site/homebody.go, class index4-scenario-panel) and
  its counts come from the facts snapshot tokens {{ze:interop.protocols.*}}.
- Record the rulings in website/AI.md "Owner rulings", each pinned by a test,
  and update docs/contributing/gh-pages.md.


## Session of 2026-11-29: Thomas's answers and the three designs

Thomas answered (voice-transcribed): "1 recompute", "2 yes", "And the rest, you are right", then went away.
So: the RFC graph recomputes history with today's rules; every release spec gets a Subsystem row; items 3 to 5 and the scenario redesign go ahead as recommended.

The strongest tier was out of quota (resets 3 December), so the three design agents ran on the development tier. Thomas may want them re-judged.

### Verified facts (main thread, from git)

- The 19 names in release-components.json that are gone from plan/ yet absent from the history's closed list are all real closures (each deleting commit says "close" and git shows a plain delete, no rename). Each lived inside one UTC day: for example ike-create-child-sa-on-established-ike-sa was added 10-10 11:57 and deleted 10-11 00:29 BST, which is 23:29 UTC on 10-10. The day snapshots never see them. Item 3's fix must catch them from the first-parent diff between snapshots, or the cells lose 19 closures.
- Today's RFC counter cannot count October: the 2026-10-01 tree holds 152 per-stem discrimination files (the retired layout, refused by name by listEvidence) and rfc4271 still carried the retired Support status rows. The per-requirement layout landed 2026-10-23 (152 to 2,325 files, a split, not new proofs). The first countable day is at best 2026-10-31.
- The site facts count interop scenarios from git ls-files (the index), and website/data/repo-facts.json records 428 while HEAD holds 436.

### D1, countdown follow-ups (items 2 to 5)

- Each spec's header carries `| Subsystem | <component id> |`. release-components.json keeps the catalogue (quarter, ids, short, title, note) and loses its specs lists. A closed spec's component comes from its last blob's row, or, for specs closed before rows existed, from a frozen "closed-before-rows" map that can only shrink; the build stops on a name in it that the quarter's history never closes.
- Mapping: 198 release, 72 post-release (delayed), 14 VPP specs, all from the JSON's own lists; 17 assignments look misfiled (e.g. network-services-3-ldp-rsvpte-defects under forwarding, not mpls). Re-derive at HEAD before backfilling.
- Adding a row edits the spec, which trips the Existing Mechanisms gate on 15 design-status specs; D1 proposes a row-only exemption (specstatus.SubsystemAdded).
- Refusal of a release spec with a missing or unknown row: at commit (a new gate beside specMechanismsRefusal), and the build stops on one, deleting the "Not yet assigned" cell.
- Item 4: Go computes every display value into a view section of data/release-history.json; generic data-ze-fig markers in the page; site.js places them; the fallback is read back from the published file. It overlaps the existing data-ze-history fill.
- Item 5: rfcMapDataFile is also missing from namedArtifacts; a test walking writeNamedArtifact calls closes the class.

### D2, scenario card

- One classifier: export sitefacts.InteropScenarios and have countInterop use it; a new collector walks the same days as the countdown, listing only the test subtree.
- No scenario directory or suite was renamed in the quarter, so every day since 09-30 derives with today's areas (206 on 09-30, 428 on 11-24, 436 at HEAD).
- The series ends at the last day whose derived partition equals the committed facts; with no match it must end visibly rather than refuse.
- "Added since" is the set difference, not the net change (scenarios were deleted in the quarter).
- Labels and "What the cases cover" sentences move word for word into website/data/interop-areas.json with a family per area.
- Box colour: share relative to the largest area (raw shares run 0 to 34%, which would leave every box orange).

### D3, RFC coverage history

- The counter reads a directory tree (rfc/, tagged tests, production Go, workflows), plus today's compiled-in suite tables, so each day must be exported (export.Commit) and counted; that is a check and cannot run in the site build.
- The recorded RFC data file the website ruling assumes does not exist: its spec is plan/post-release/engineering/spec-site-rfc-recorded-data.md (design, P3). The history belongs in that recording, cached per day commit and counting-rules identifier.
- Plot proven MUSTs per day with the two shares as a second panel, on the RFC compliance page; a homepage sparkline needs a ruling.

## Decisions waiting for Thomas

| # | Decision | Recommendation |
|---|----------|----------------|
| A | RFC graph: start 31 October (October cannot be counted by today's rules), and bring spec-site-rfc-recorded-data forward from post-release to carry it, or wait for that spec | Bring it forward, start at 31 October |
| B | Post-release specs carry the Subsystem row too (needed for the "N post-release" and VPP counts) | Yes |
| C | The 17 misfiled component assignments | Review the list in D1 |
| D | Row-only edit exempt from the Existing Mechanisms gate | Yes |
| E | Generic figure markers versus extending data-ze-history | Decide after seeing both |
| F | Scenario box colour (relative share) and family assignment | Judge on the rendered page |

## State of publication

../gh-pages is 3 commits behind its upstream with local build output, so no page could be rendered for review while Thomas was away.

## Progress, 2026-11-29 (main checkout, Thomas allowed it for this work)

Landed, unit tests and lint run on the server against the commits:
- b53521a9cd: the spec parser and the roadmap item read a Subsystem row; the template and spec-workflow page carry it. No gate refuses a missing row yet.
- 19dd659b88 and d437796659: the countdown counts only closures its history records; the history catches specs added and closed within one UTC day (objects.FirstParentChanges); namedArtifacts lists release-history.json and rfc-map.json, and a test requires every writeNamedArtifact name to be listed.
- f308e73cbc: one scenario classifier shared by the facts and a per-day scenario history; website/data/interop-areas.json holds every area label and sentence word for word. Not yet rendered or written by the build.

Reds met, both present before these commits (same failure at b2d4c95eeb): TestRoadmapCommandUsesSelectedRevision panics because le namespace "doc" registers no summary (internal/le/doc/register.go), and TestTheSnapshotIsWrittenKeySorted finds "must_built" after "must_display" in the facts snapshot. Lint also reports two findings in blog.go and blog_test.go, not from this work.

Left: the Subsystem backfill and refusal (decisions B to D), the figure markers and the rendering of the countdown and the scenario card (decision E, then Thomas's review in ../gh-pages, which needs tmp/delete-ee663590.sh run first), and the RFC history (decision A).
