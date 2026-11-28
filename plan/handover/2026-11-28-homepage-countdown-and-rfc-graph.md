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
