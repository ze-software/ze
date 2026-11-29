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
