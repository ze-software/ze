# Website Sources

Published site: landing page + talks. `./le site build` builds the Pages artifact into `../gh-pages`.

## Layout

Website sources live in `website/` on the main branch.
All `../gh-pages` content MUST be generated from this repository.
`./le site build` replaces that worktree with the publishable artifact and keeps `.git`.
It writes the artifact's own root `.gitignore` (`tmp/` and `.DS_Store`), which keeps
the commit scripts and logs sessions leave in that checkout off the published branch.
`website/.gitignore` is source and never ships: the build deletes any staged copy
before it writes the artifact's list (`internal/le/site/artifactignore.go`).
<!-- source: internal/le/site/artifactignore.go -- artifactIgnoreContent, writeArtifactIgnore -->
<!-- source: internal/le/site/build.go -- Build -->

It reuses the existing demo artifacts unless the checked-in tape definitions changed.
Use `./le site terminal-demo render all` to force new demo artifacts.
A recording runs in a container this repository builds, so run
`./le site terminal-demo build image` once per checkout first. A render refuses to
start without it and names the action.
Commit `../gh-pages` without source code.

The media lives in the artifact tree at `../gh-pages/assets/demos`. A render
writes it there, and a build reads it from there.

The website is always generated into the canonical `../gh-pages` checkout
beside main, during review as well as at completion: Thomas serves that
checkout through a local web interface and reviews the pages there. Never
render a review copy into a private or scratch directory, and never start a
server to show one. To complete approved website changes, run
`./le site build` and `./le site check` against that checkout. Use the native builder to
preserve `.git` and generated media. Local regeneration does not authorize a
push or deployment. Never push without owner instruction.

Run `./website/serve-website.sh` from the repository root to serve the generated
site over HTTPS. The launcher uses Caddy, OpenSSL, and `ip`. It issues a
fresh self-signed certificate for localhost and the machine's active IPv4
addresses on every launch. Open one of the URLs it prints on port 8444
(configurable via `ZE_PREVIEW_PORT`, leaving port 8443 free for the browser
lab's `ze-lab-ports.py` HTTPS forward) and accept the certificate in the
browser. With the same certificate it always starts a second listener on the
next port (8445 by default), which serves `../gh-pages/tmp/nightly/`, a lab
build under review, with `access-control-allow-origin: *` and no COOP or COEP
header, as the nightly site's host answers; it prints that listener's
addresses too ("Reviewing a page while you edit it"). Ctrl+C stops Caddy and
removes the temporary certificate and key.

For a rebuild requested for publication, follow `ai/META-DECISIONS.md`,
"Website design": refresh the recorded statistics before the full build,
then check that the artifact uses them. Review and testing builds reuse the
recorded data unless Thomas asks to refresh it.

## Structure

```
website/
  .nojekyll                              -- copied to the artifact root
  CNAME                                  -- copied to the artifact root
  assets/
    css/                                 -- stylesheet sources
    js/                                  -- JavaScript sources
    *.svg, social-card.png               -- static public assets
  data/                                  -- curated JSON inputs only
  presentations/                         -- authored decks and slide content
  tools/                                 -- reserved source-only build boundary
  talks/
    linx-2026-06/
      index.html                         -- authored slide renderer
      slides.md                          -- authored slide content
      screenshots/                       -- frozen editorial assets
    netmcr-2026-04/
      index.html                         -- authored presentation
      screenshots/                       -- frozen editorial assets
```

`./le site build` stages sources into the artifact, refreshes native generated surfaces, removes source-only files from `../gh-pages`, and validates the deployment boundary.

## Site build tooling

The site shell and every page outside `talks/<slug>/` are generated from data
and Markdown, not hand-edited HTML. Structure:

```
website/
  data/
    nav.json                              -- single source for the mega-menu; the header producer
                                              renders assets/header.html, which every page loads
    features.json                         -- cards, primary guides, related tasks and search aliases
                                              with maturity derived from features/*.md
    milestones.json                       -- landmarks grouped into monthly cards: date, title,
                                              category, blurb, and the source report
    topics.json                           -- controlled tag vocabulary for Changes chips
    blog-topics.json                      -- ordered editorial blog topics (id, title, summary)
                                              used to group blog/index.html and blog/index.md
    audience.json                         -- homepage audience cards
    dependencies.json                     -- the third-party credits declaration: direct Go
                                              dependency explanations with licence and copyright,
                                              the other modules and works the shipped binary
                                              carries; the Dependencies page and the binary's
                                              `ze thanks` record both derive from it
                                              (docs/architecture/third-party-credits.md)
    command-equivalents.json              -- curated vendor equivalents keyed by Ze CLI paths
    page-links.json                       -- page navigation and external project links
    repo-facts.json                       -- committed repository counts, including Go source and test lines
                                              (`./le site facts update` writes it; the build
                                              reads it rather than walking the tree)
    binary-areas.json                     -- the areas and parts the homepage binary map names
    binary-map.json                       -- the compiled code of one Ze binary, written by ./le site binary update
    le-areas.json, le-map.json            -- the same two files for the le binary
    github-releases.json                  -- the published releases the forge states
                                              (`./le site release update` writes it; the build
                                              reads it and never reaches the network for it)
```

The native implementation lives in `internal/le/site`. `./le site build`
stages tracked and untracked website inputs into the Pages artifact, refreshes
the command surfaces and asset bundles, and removes every source-only path.
`./le site check` checks the deployment boundary. The same package bundles
presentation decks with `./le site bundle input <deck.html>` and renders the
repository activity page with `./le site activity`.

The site build writes the live CLI catalog to its output directory.
The separate `./le cli catalog update file ../wiki/command-catalog.md` action
updates the wiki catalog. Both use the typed command registrations.

Hand-authored pages (`zeledon/`, `labs/*/`, `style-guide/`, `performance/`)
hold their body content as HTML. The `authored` producer reads each one,
publishes its body through the shared page shell, and writes the `index.md`
mirror beside it, so an authored page carries the same head, canonical link,
header mount, page sidebar and stamped footer as a generated one. The sidebar
comes from `data/page-links.json`, so an authored copy in the source is
replaced rather than published. Talk decks under `talks/<slug>/` are frozen:
the same producer publishes each deck exactly as its author wrote it, and
writes no mirror, because a deck is its own document.

The `header` producer renders `assets/header.html` from `data/nav.json` and the
values in `data/site-facts.json`. A menu description names a count as a
`{{ze:<dotted.key>}}` token (`{{ze:cli_commands}} commands, ...`), which the
header resolves to its marked span and `llms.txt` to the plain value; the star
badge shows `github_stars` marked, and its aria-label names the badge without
the count. Menu changes update one fragment instead of every page. The fragment spells the site root as the `__ZE_SITE_ROOT__` placeholder,
which `assets/site.js` substitutes for the mounting page's own root.

The repository command is `./le site build`. `./le site build partial` keeps an
existing full artifact and refreshes the staged sources, while `./le site build
output <directory>` names another artifact root. A full build recreates the
artifact boundary and can seed it from the current complete Pages checkout.
When it writes over that checkout, it first copies it to a `.site-artifact-*`
directory beside it, held by a file lock for the life of the build and removed
at the end; the next build removes any copy a killed build left, and never one
a running build holds (`internal/le/site/artifactsnapshot.go`).
Before it builds, it warns on stderr about every supported feature published on
a stale recorded run; `./le site build refresh` re-records those first
(`docs/contributing/feature-maturity.md`, "Recorded runs").

### Reviewing a page while you edit it

`./le site build producer <name>` renders one producer's pages over the
existing full artifact in seconds, from the working tree, with no commit and
no whole-site rebuild. If the existing record lists documentation at the site
root or under `/master/`, the first review run also migrates those pages and
their mirrors to `/release/master/`,
updates incoming links and refreshes the indexes. Later runs are selective.
The review loop is:

1. Edit the page's source.
2. Run `./le --name session site build producer <name>`.
3. Look at the page in `../gh-pages`, and go back to 1.

The tests and the commit come only once the owner approves the pages; a full
`./le site build` and `./le site check` then complete the change, as above.

`--name session` matters because a plain `./le` runs an le built from
committed HEAD. The page sources under `website/` and `docs/` are read from the
working tree either way, but an uncommitted edit to a producer's Go code, or to
the shell every page shares, reaches the page only through an le built from the
working tree. A person outside an agent session spells it `--name <name>`. The
release roadmap is the exception to both: it is generated from committed HEAD
(`docs/contributing/gh-pages.md`, "Release roadmap").

`./le help site build producer` lists every producer, read from the registry,
and says which ones read the finished artifact (the sitemap, the search index,
`llms-full.txt`). Those run after the page producers a run names, whatever the
order on the line, so `producer docs producer search` rebuilds the docs pages
and the index that finds them. A name the registry does not hold is refused with the list. The
producer of a published route is named in its claim in the build record,
`tmp/site/producers-<key>.json`.

The run needs a full artifact this checkout built, and refuses with the
command that makes one otherwise. It skips seeding, staging and the native
surfaces: it publishes the command catalog, configuration tree and site facts
the last full build wrote. The command equivalents review stages
`data/command-equivalents.json` and updates the command counts from that map
and the existing catalog. Each entry pairs one task with at most one live Ze
command. Give each filtered view its own entry with the pipe stages in
`ze`. Use `option` for a trailing optional keyword the task requires.
Pair commands only when they perform the same action on the same object.
For example, a process restart does not restart a named Ze plugin. Leave
the vendor cell empty when there is no direct equivalent.
Keep configuration statements and editor commands under `configuration`.
The homepage review renders the current stylesheet and scripts into
`assets/site.css`, `assets/site.js`, `assets/router-lab.js` and
`assets/router-lab-ports.js`. To review comparison pages and their controls
together, run `./le --name session site build producer docs producer home`.
It also stages the CLI editor and BGP monitor screenshots.
It stages no lab image or SDK: the page loads the lab from the nightly site
its start card names, the published one, or a review build under
`tmp/nightly/` when the render names it with `nightly <url>`. A change to
other copied assets or to the code those data files describe needs the full build. It stamps
only the pages it wrote, and carries the previous stamp onto one whose bytes did
not otherwise change. It merges its claims into the build record rather than
replacing it, so `./le site check` still reads every other producer's pages as
claimed. It refuses `partial` and `refresh`, which are whole-site steps.
<!-- source: internal/le/site/buildproducer.go -- buildProducers, selectProducers, fullArtifactClaims, mergeClaims, stampWritten -->

A change to the router lab's launcher, image recipe or emulator is reviewed
the same way before the nightly site publishes it. Build the image in a fresh
directory, publish it with
`python3 third_party/unkernel/nightly.py publish-router-lab <dir> ../gh-pages/tmp/nightly`,
copy the live Ze beside it with
`python3 third_party/unkernel/nightly.py carry-forward ze ../gh-pages/tmp/nightly`,
render the homepage with
`./le --name session site build producer home nightly https://<host>:8445/`,
run `website/serve-website.sh`, accept the certificate of
`https://<host>:8445/` once and open `https://<host>:8444/`. The start card
then names the review base, and the page loads the SDK, the image and Ze from
that second origin, across origins as visitors load them; the guest's mapped
host name stays the published one. The `nightly` word names the base for that
render only, and a full build refuses it. `./le site check` refuses the
artifact while its homepage names any base but the published one, naming the
homepage, the base and `./le site build`, which restores it. The steps and the
refusal are in `docs/contributing/gh-pages.md`, "Review a lab build before it
is published".
<!-- source: internal/le/site/nightlyreview.go -- keywordNightly, namedReviewNightly, checkNightlyBase -->
<!-- source: internal/le/site/actions.go -- buildWhy, runProducerBuild -->

### Drawn pages

A drawn page has its own layout: the home page, One year of Ze, What is ready,
the use cases overview, Activity and Break this network. `allDrawnPages` in
`internal/le/site/drawn.go` lists them with their addresses. Each has its
markup in `website/pages/<name>.html`, its own `<name>.css` and `<name>.js`,
and the Go function that computes its figures. The markup names a computed
part as `{slot}` and the way to the site root as `{root}`. The render refuses
a slot nothing fills and a value no slot takes. The style and the script are
published beside the page as `page.css` and `page.js`, and the Markdown mirror
is made from the finished page.

The home page is the body `homePageBody` answers, cut into the slides of
`website/pages/front.json`. A block of the body that no slide shows stops the
build, so a new block needs a slide. Without its script the page stands as one
long page, and the mirror holds all of it.

Each page has a producer of its name, and the home page belongs to the `home`
producer: `./le --name session site build producer ready` renders one page.

A new page, or a new design of a published one, is reviewed at its own address
first. Give it a row with `Review: true`, render it with
`./le --name session site build producer preview` and open `tmp/preview/` on
the local site, which lists every page under review. The artifact's ignore
file keeps its `tmp/` directory off the published branch. The sitemap, the
search index and `./le site check` pass it over, and a full build does not
write these pages. Once Thomas approves the page, remove `Review` from its
row, add its menu entry to `website/data/nav.json`, and remove the page it
replaces.

The home page is the exception. Its body is written for the site root, so its
own row never takes `Review`, and the `home` producer refuses it. Review a new
home page design under a row with another name.
<!-- source: internal/le/site/drawn.go -- allDrawnPages, drawnPage, fillDrawn -->
<!-- source: internal/le/site/drawn_front.go -- frontSlots, frontPlan -->
<!-- source: internal/le/site/preview.go -- writePreviews -->
<!-- source: internal/le/site/producer.go -- Producer.OnRequest -->

### Website architecture

The current product documentation lives under `/release/master/`. For example,
`/release/master/guides/ipsec/` and `/release/master/guides/ipsec/index.md` describe the
development version. A release can keep the same internal layout under
`/release/YY.WW.XX/`. The URL prefix is independent of the Git branch name.
The homepage and project pages always showcase the latest development features.
Keep contribution advice global. Version the four technical guides that
depend on the source tree, as recorded in the
[page inventory](../plan/audits/website-documentation-scope-2026-12-21.csv).
Keep source paths and the page names used by the producers relative to the
unversioned site. The generator applies the prefix at publication.
A later build changes no file under a numbered release directory. The shared
menu, scripts, stylesheet and data at the site root do change, so `site.js`
keeps that page's menu links in its own version and its site figures as built.
<!-- source: internal/le/site/version.go -- versionRoute, logicalRoute, versionPath, isReleaseDirectory -->
<!-- source: internal/le/site/versionlinks.go -- versionPageLinks -->

- **Data sources.** Published pages come from structured data and Markdown.
  `data/nav.json` owns top navigation, and the other files in `data/` own their
  matching catalogues and generated pages. Markdown sources live in `website/`
  and `../docs/`.
- **Paths and deployment.** `resolvePaths` in `internal/le/site/paths.go`
  derives the checkout, source and artifact roots. `isSourceOnly` is the common
  deployment boundary used by the builder and the checker. Both are unexported:
  every caller of either one is inside the package.
- **The producer registry.** Every published route is written by exactly ONE
  named producer. A producer is a `Name` and a `Render` function, registered
  from the `init()` of the file that owns it, and `Render` ANSWERS the route of
  every page it wrote rather than declaring the routes it owns. A declaration is
  a second statement of one fact, and a producer that stops writing a page keeps
  declaring it; an answer derived from the writing cannot drift from the writing.
  `checkProducer` panics at init on an empty name, a nil `Render`, or a
  duplicate name. `writeNamedArtifact` writes a published file that is NOT a
  route -- a feed, a data file, a machine-reader answer -- and `namedArtifacts`
  is the list `checkNamedArtifacts` holds it against.
- **`Coverage`, and what `./le site check` refuses.** `Coverage` compares the
  routes the producers answered against the routes the artifact publishes.
  `Unclaimed` is a published route no producer wrote, which survives from the
  incremental seed with frozen content and a fresh timestamp. `Doubled` is a
  route two producers wrote, where registration order alone decides which
  content a reader sees. `./le site check` exits 1 on FOUR conditions, not one:
  a published source-only path, a public route with no Markdown mirror, a named
  artifact that is absent or empty, and a red `Coverage`. The root `.gitignore`
  is the one source-only name the artifact may carry, and only while it holds
  exactly the artifact's own list; any other content there is the source file
  leaking, and `publishedSourceOnly` reports it. It takes the same
  `output <directory>` keyword the build takes, so a session can check the
  artifact it just built rather than only the published tree.
- **Command surfaces.** Three producers in `internal/le/site` publish them from
  the live JSON catalog. `commands.go` writes the CLI reference and the
  operator guide, `equivalentdetail.go` the command-equivalent detail pages, and
  `derived.go` the `llms.txt` command lines. `internal/le/doc/yangcontract` renders no
  published page. Its unexported `renderCommandSurfaces` emits the contract
  fixture, and the documentation drift gate compares each published page against
  it.
- **Presentation tools.** `internal/le/site.BundlePresentation` embeds
  images, fonts, stylesheets, slide sources and screenshots in one HTML file.
  `RenderActivity` derives the activity table from Git history.
- **CSS source layers.** `assets/site.css` is generated from
  `assets/css/site.css` by `internal/le/site/assets.go`'s `renderCSS`. The source
  manifest imports `10-base.css` and the smaller token, component and
  responsive files. New CSS belongs in the smallest matching source file.
- **JS behaviour model.** The editable script is `assets/js/site.js`;
  `internal/le/site/assets.go`'s `renderJS` writes the published `assets/site.js`. It
  loads `assets/header.html` into each page and provides navigation and search
  interactions. Page content remains useful without JavaScript.
- **Source-evidence links.** `initSourceLinks` turns a `<code>` span that looks
  like a repository path into a link to a forge, from the `sourceLinks` rules in
  `data/frontend-vocab.json`. A rule that points at another project MUST carry a
  `scope` list of path fragments (for example `["/compare/"]`), because its paths
  are ordinary words on every other page: VyOS owns `data/` and `Makefile`,
  freeRtr owns `cfg/` and `misc/`. An unscoped foreign rule sent the blog
  sentence about `data/` to the VyOS repository. Only the Ze rule applies
  site-wide.
- **Asset URLs and cache-busting.** Pages link `assets/site.css` and
  `assets/site.js` by a stable URL with no `?v=` query, so a stylesheet or
  script edit touches only the asset file, not every page. Freshness is left to
  HTTP cache validation (GitHub Pages serves an ETag with a short max-age).
  Never reintroduce a per-page version query: it rewrites every page on any
  asset change.
- **Prose number tokens.** Website-owned Markdown and hand-written HTML pages
  may embed `{{ze:<dotted.key>}}` tokens, where the key is a dotted path of
  `data/site-facts.json`, such as `tests.unit_display` or
  `interop.scenarios_display`. The token names are the snapshot's own JSON
  keys, so a value the snapshot gains is a token with no edit anywhere. In HTML
  the value lands in a `data-ze-stat` span (`markedFact`,
  `internal/le/site/factmark.go`); in a hand-written page a token inside an
  attribute, inside `<head>` or inside a script, style or textarea takes the
  plain value instead. Markdown mirrors receive plain text. A key the snapshot
  does not name stops the build, naming the token, a close key and the `jq`
  command that lists every key. A first build into an empty tree has no
  snapshot yet and leaves every token alone. A hand-written page may also mark
  a value itself, `<span data-ze-stat="<key>">fallback</span>`: the build
  writes the snapshot's value into it when the key holds one and keeps the
  fallback while the key's section is `null`, as `site.js` does
  (`markedValue`, `internal/le/site/factfallback.go`). The element holds text
  only: markup or a token inside it stops the build even before the key holds
  a value. The appliance lab's ISO size is one: "under 150 MB" until a release
  carries an ISO.
- **The plain-text guard.** `./le site check` refuses a page that shows a
  snapshot value outside a marker, `data-ze-stat="<key>"` or
  `data-ze-rfc="<stem>:<field>"`, and names the page, the figure and the key
  (`checkPlainFigures`, `internal/le/site/plaintext.go`). It matches a display
  string carrying a thousands separator or a "+", and a whole number of 100 or
  more beside its unit word (the last word of the key's name). It reads text
  in `<head>` and the title, alt, aria-label and meta content attributes, and
  skips code, pre, script and style. The RFC pages whose figures are still
  server-written are listed, each with a reason, in
  `website/data/plain-figure-ratchet.json` (source-only, never deployed): a
  listed page is not refused, a listed page that shows no plain figure fails
  the check as `stale-ratchet` so the entry is removed, and only a page under
  `quality/rfc-compliance/` may be listed (`loadPlainFigureRatchet`). Never add
  a page to it: mark the figure instead.
- **The facts snapshot.** `data/site-facts.json` is written by the build, not by
  hand, and it is written BEFORE any page producer runs: the prose tokens, the
  shared header, the homepage proof strip and category buttons, the CLI
  reference (its group counts included), the command-equivalents index (its
  per-vendor coverage cards and per-verb counts included), the testing-health
  page (every figure its cards, tables and trends print, under `health.<metric
  key>` and `health_trends.<series>`) and `llms.txt` all read it back, and none of them counts a population the snapshot counts (a producer that writes a
  value itself reads it through `factLookup`, `internal/le/site/factmark.go`), and `site.js` fills
  every `data-ze-stat` element from it at page load. Each number is derived
  from one input and `_sources` names that input. Two of them are not derived
  from this tree: the star count reaches api.github.com and keeps the previously
  published number when it cannot, saying so in `_sources`, and the command and
  configuration counts come from the binary this build compiled. The release
  section (`release.*`) is a network fact too, but committed: the build reads
  it only from `data/github-releases.json`, and it is `null` while that file
  states no release (`factsFromReleases`, `internal/le/site/releasefacts.go`).
  When every
  number equals the previous artifact's, the build keeps that file whole, its
  `generated_at` and `published_at` included, so a build over an unchanged tree
  rewrites no byte of it (`previousFactsAt` in `internal/le/site/facts.go`).
- **The browser fill.** `site.js` fetches `data/site-facts.json` once per page
  load (`loadSiteFacts` keeps the one promise) and `fillRepoStats` writes each
  `[data-ze-stat]` element's value for its dotted key as `textContent`, never
  markup, and sets the width of each `[data-ze-stat-width]` bar (the health
  meter) from its key's percentage, so a bar never disagrees with the figure
  beside it. It fills the page body at load and the shared header after
  `loadSharedHeader` inserts it, because the header arrives after the body was
  filled. When the snapshot cannot be read, every element keeps the value the
  last build wrote into it. `TestTheBrowserFillsEveryMarkedValueFromTheSnapshot`
  (`internal/le/site/browsertest/fill_test.go`) proves it in a real browser: it
  serves a fixture site carrying the real script, loads a root page and a
  nested one in headless Chrome through chromedp, swaps the snapshot and
  reloads, and checks the header and body figures, a bar's width and the one
  fetch per load.
  It needs Google Chrome or Chromium on the host and fails, never skips, when
  neither is found (macOS `brew install --cask google-chrome`, Debian or Ubuntu
  `apt install chromium`). It sits in its own package so the `internal/le/site`
  tests still run on a host with no browser.
- **The release roadmap.** The `roadmap` producer collects committed `HEAD`
  once through `internal/le/spec/roadmap.Collect` on every full or partial build.
  Shared Markdown rendering publishes `/project/roadmap/` and its `index.md`;
  `data/release-roadmap.json` carries the same inventory with schema version,
  full revision, and its own input digest. The website source digest covers
  only website inputs. The build never reads the generated `plan/release/roadmap.md`
  or falls back to working-tree specs. Pending edits appear after commit and
  regeneration. Classification and priority describe planning intent, not proof
  of correctness, readiness or delivery.
  Feature cards describe shipped or experimental capabilities and link to the
  roadmap for remaining release work items.
- **What a build does side by side.** The daemon compile and the two files read
  from it, the RFC files, the stylesheet and scripts, and the talk decks write
  different files, so `refreshNativeSurfaces` runs them at the same time; the
  facts snapshot follows them, because it counts what they wrote. Producers
  still run one after the other. Inside the documentation, RFC detail, command
  equivalent and search producers, the pages are rendered by one worker for each
  CPU (`inParallel`): a page writes only its own directory, and the routes and
  the search records are kept in page order, so the bytes do not depend on which
  worker ran first. A failure is the one of the first page that failed.
  <!-- source: internal/le/site/parallel.go -- inParallel -->
  <!-- source: internal/le/site/build.go -- refreshNativeSurfaces, publishDaemonSurfaces -->
- **The RFC corpus is read once per build.** `Paths.readRFCCorpus` answers what
  `rfc.Collect` parsed, the `rfc.NewRenderInput` derived from it and the figures
  of every RFC. The requirement ledger, `data/rfc/`, the RFC facts, the RFC
  metrics of the testing-health page and the compliance counts all read that one
  answer. The RFC status page still derives its own (`rfc.StatusPage`).
  <!-- source: internal/le/site/rfccorpus.go -- rfcCorpus, collectRFCCorpus -->
- **The RFC requirement ledger.** `data/rfc-requirements.json` is derived once
  per build by `publishRFCLedger` (`internal/le/site/rfcledger.go`), from that
  corpus, and never through `rfc.Check`. The `rfc-compliance` producer reads it back and
  writes the aggregate page at `/quality/rfc-compliance/` plus one detail page
  per summary stem at `/quality/rfc-compliance/<stem>/`. Every cell of a
  requirement row is `rfc.RequirementRows`, which is also what
  `standards/rfc/requirements/<stem>.md` is rendered from, so the site and the repository
  cannot state different things about one requirement. A `{gap}` row that a
  test demonstrates through `rfcgap.Demonstrate` carries that test's unit
  (`demonstrated-by`, from `rfc.RenderInput.Demonstrated`), the gaps table names
  it in place of "no test", and each stem counts `demonstrated-gaps` beside its
  declared gaps. The producer retires a
  page AFTER it has written this run's, and it deletes only a directory carrying
  a page this family wrote: on a real build the output is the published
  checkout, so a removal keyed on "a name that is not a live stem" would take
  any directory another producer or an author put under that prefix.
  A partial annotation carries typed `tested`, `gap` and `producer` fields
  beside its complete reason and unchanged Text. Its gated count is the
  `partial` subset of Annotated; `partial-rows` includes advisory rows too.
  The separate `Partial proof; remaining gap` bucket is not whole satisfaction
  or NoTest. Gap detail and record lists disclose both scopes without adding
  the row to ordinary Gaps, GatedGaps or DemonstratedGaps. Verified records are
  tag-claim evidence only. Render-only builds suppress whole credit even for
  an invalid stored enforced verdict on a partial row.
  A malformed checklist prevents publication through the shared render-input
  constructor, even when this path does not run the gate. A whitespace-padded
  malformed partial marker cannot become an ordinary whole-proof row. The
  partial tape segment uses the unmet-obligation color, never the proven color.
- **The RFC family renders once for two outputs.** `rfcdetail.go` declares each
  section of a detail page as a heading and a PAIR of functions, one for the
  markup and one for the Markdown mirror, so a section cannot reach the page and
  miss the mirror. `rfcmarkup.go` holds the primitives both call: the requirement
  anchor, the linked mention, the scrolling table container and the escaped cell.
  `rfcevidence.go` holds the evidence half of the page -- the gaps, the proof
  state of every tagged unit, the extraction sign-off and the superseded rows.
  Both halves publish a requirement's sentence through
  `rfcLedgerRequirement.Subject`, and the Coverage and Remaining cells through
  `rfcAuthoringNotesRemoved` (`rfcprose.go`), so an HTML comment a summary author
  left for the next author never reaches a reader; `data/rfc-requirements.json`
  keeps every row as authored. `rfcProseHTML` renders the author's closed
  `**emphasis**` as emphasis, and leaves emphasis that is unclosed, or that would
  cut a code span, as the asterisks the author typed.
  The headline cards are `rfcCardsHTML` and `rfcCardsMirror` in
  `rfccompliance.go`, and the index page and every detail page render through
  them, so the family has one card, and each card declares the rule behind its
  own tone so `rfcToneLegendHTML` can publish it. `repositoryBlobURL` and
  `repositoryLineURL` in `rfcmarkup.go` are the only spelling of the code host:
  `doctransform.go` resolves a documentation link through them, and a proof-state
  row resolves a test tag's line through them. `rfcBindingOf` and
  `rfcLedgerCoverage.Binding` answer the population every published ratio is
  taken over: the gated requirements less the `{not-applicable}` set, which is
  scope rather than coverage. `rfcSatisfaction` declares which bucket binds and
  `rfcStanding` groups the binding buckets into the ratio cards, so the shares
  partition their denominator and the two pages never disagree about it.
  `rfcLedgerCoverage.Bucket` is the one translation between the index's bucket
  keys and a stem's own counters. A card's movement in the grid is derived from
  its tone (`rfcCardsIn`), the mechanism sits outside the grid in
  `rfcMechanismHTML`, and `rfcCheckHTML` renders the gate's findings from
  `rfc.Finding`, the parts each check held before it formatted its line.
- **RFC dependency map.** `/quality/rfc-map/` is linked from Evaluate's
  Evidence menu and the quality, RFC and roadmap sidebars. Its `rfc-map`
  producer in `rfcmap.go` reads recorded ledger and roadmap inputs through
  `rfcmap_model.go`, with proposed groups from
  `website/data/rfc-release-layers.json`. The page keeps declared scope separate
  from citation context and preserves exact requirement keywords, unclassified
  specifications and unknown evidence age. Its script reads proof figures from
  the canonical per-RFC data files; the map never certifies a release.
  The overview beside the graph keeps the recorded mandatory results, clickable
  status counts, relationships and linked specifications balanced with the
  graph height, while a full-width statements panel underneath provides a
  statement selector (`#rfc-map-statement-select`, defaulting to not-built
  statements when present and grouped by status zone otherwise) with
  previous/next stepping and a two-column full-text reading pane below it,
  alongside status pills, keyword filter and statement search. Top controls
  also filter RFCs by coverage status and search statements when no title
  matches.
  Connected RFC cards use a left-to-right background gradient with the same
  category colors, order and proportions as the recorded mandatory results
  bar, tinted for readable text. Unknown or unavailable figures stay neutral.
  Render only this page with `./le --name session site build producer rfc-map`.
- **Verification commands.** `go test ./internal/le/site` exercises the
  build boundary, source digest, asset expansion and deck bundling.
  `go test ./internal/le/doc/yangcontract -run CommandSurface` exercises native command
  rendering and drift detection.

### Markdown to HTML contract

The stylesheet publisher expands local imports, then scans CSS quotes and
comments before publishing `assets/site.css`. It preserves quoted text,
including escaped quotes and literal comment markers. An unmatched comment
close, an unclosed comment or an unclosed string refuses publication with a
source-repair instruction. Whitespace minification applies only outside strings.
<!-- source: internal/le/site/assets.go -- siteStylesheet, minifyCSS -->

Ordinary Markdown pages use the shared site renderer. A dedicated renderer is
justified when the HTML is computed from structured data, live command output,
source extraction or another input with its own transformation.

New standalone Markdown sources should carry scalar front matter:

```yaml
---
description: Configure and operate the Ze DNS resolver.
destination: docs/features/dns-resolver/
category: services
journey: Feature
table-columns: true
---
```

The supported fields are:

| Field | Requirement | Meaning |
| --- | --- | --- |
| `description` | Required for new pages | SEO and social-card description. |
| `destination` | Required when the command does not pass an output path | Site-relative directory or a path ending in `index.html`. The renderer rejects paths outside the site root. |
| `title` | Optional | Browser and social title. The first level-one heading is used when omitted. The body should still have one level-one heading. |
| `category` | Optional | Subject category: `operate`, `routing`, `automate`, `observe`, `secure`, `services`, or `platform`. The shared card palette also has `meta` for cross-topic content. |
| `journey` | Optional | Short label shown in the page hero. The renderer derives it from the destination when omitted. |
| `table-columns` | Optional, defaults to `true` | Enables shared show/hide controls for tables on the page. |

Front matter is deliberately limited to top-level `key: value` scalars. This
keeps the website build independent from a YAML package. Explicit arguments
from an existing batch builder take precedence, so old manifests can move to
front matter one page at a time.

With a `destination`, `./le site build` publishes the source as part of the
artifact. The renderer strips front matter, converts the supported Markdown,
applies the shared evidence and link passes, and writes the HTML destination
beside its `index.md` mirror.

### Comparison pages

`compare/` is the landing page. Each comparison is an entry page
(`compare/<name>/`) and, where it is split, one page for each section
(`compare/<name>/<section>/`). The rows of links near the top lead from any page
to the other comparisons and to the other sections of this one.

| What | Where |
|------|-------|
| The findings | `data/comparisons/{bgp,igp,nos}.json` |
| The text of the entry page | `compare/<name>.md` |
| The text of a section page | `compare/<name>/<section>.md` |
| The pages, their order and their link labels (`Tab`) | the `comparePages` rows of `internal/le/site/docsmanifest.go` |
| The links, the notice, the picture, the filter, the previous and next page | `internal/le/site/comparisonpages.go` |

The `comparePages` rows are the only list of pages. The first row of a
`Comparison` is its entry page and the later ones are its sections, in reading
order. Titles come from the `#` title of each source. What a link says its page
holds comes from the table markers and headings of that source. Never write a
second list in a script, a stylesheet or a page, and never write the notice, the
picture, the filter or the rows of links in a source.

The docs producer expands `<!-- comparison:review -->`, once and on the entry
page, and one `<!-- comparison:<table-id> -->` for each table. The build refuses
a table with no page, a table placed twice, and a marker with no table. The
first table of a section is the one its picture draws, and its size is the line
under the title. The producer writes a CSV next to the downloadable JSON.
`internal/le/site/comparison.go` defines the input records.

- **Add a feature:** add a row to a table in the JSON file, with a cell for
  every product. Nothing else changes.
- **Add a section:** add the table to the JSON file, write
  `compare/<name>/<section>.md` with a `#` title and the table's marker, and add
  a `comparePages` row where the section is read. Add the page to
  `comparisonSectionPages` in `internal/le/site/comparisonpages_test.go`. A
  comparison of one page gains its first sections the same way.
- **Add a product:** add it to `products` in the JSON file, add its key to the
  `products` of each table that covers it, and give each row of those tables a
  cell for it. Name its version and sources on the entry page.
- **Move a heading** to another page of the comparison and its old address still
  arrives: the script sends an anchor the entry does not hold to the page that
  does. Heading ids are unique across the pages of one comparison for that
  reason. Renaming a heading changes its address.

<!-- source: internal/le/site/comparisonpages.go -- draftComparison, placeComparisonTables, comparisonChrome -->
<!-- source: internal/le/site/docsmanifest.go -- comparePages -->

The records of the JSON file:

- `products` gives each implementation a name, default version and project
  reference. `sources` maps stable keys to HTTPS URLs. Use the same keys for
  Markdown reference links in the prose. An `example` on a feature describes
  one implementation. It cannot substantiate a claim for another column.
- `with` on a cell names the software that does the work, for a product that
  configures other software: "FRR", "strongSwan". Write the product's own name
  where its own code does it. The cell, the picture and the CSV show it.
- `model` on a product says how it works, for example that it configures other
  software. Every page of the comparison shows it under the notice. Write one
  for each product where a Yes does not mean the same thing for all of them.
- A table lists its product keys in display order. Give each row a `feature`
  and exactly one cell per key. Set `status` to Yes, No, Partial, Unclear,
  Not checked or N/A. Use Detail for a description that needs more than a
  verdict and Evidence for an appendix entry. Put the scope, limitation or
  description in `qualification`. Write a pipe literally in JSON.
- A row may carry a `group`, for example "OSPF and IS-IS". The picture draws one
  small named block for each group. Give every row of a table a group or none:
  the build refuses a table where only some have one. The group is published in
  the JSON download. The CSV and the tables leave it out.
- Cite a finding with `source` and date the review in `reviewed` (YYYY-MM-DD).
  Override `version` in the cell if you checked a different revision. Update
  the top-level review date when revising the page. The build rejects missing
  cells, unknown sources and dated findings without evidence. It warns when
  a finding is more than a year old.
- Keep `qualification` short. Use the optional `explanation` for a single line
  of plain text explaining the evidence or its limits. Use `references` for
  an ordered array of additional keys from `sources`. Give the primary key
  in `source` once. Keys must be distinct. For an inconclusive review, use
  Unclear with the date and the source you inspected.
- The CSV keeps `source_url` for the primary citation and appends
  `explanation` and `evidence_urls`. The latter is a JSON array of URLs
  with the primary citation first. It is empty when a cell has no source.
  Every cell has an info button. The build refuses a cell that has neither a
  source nor an explanation, so an N/A cell explains why it does not apply.
  Hover over the cell, focus the button or tap it to read the explanation,
  review date and source links. Escape closes the panel. Without JavaScript
  the button expands the same content within the table.
- `carried: true` identifies an older claim with no recorded review date.
  Remove the flag when checking the claim. The build reports how many remain
  and how many lack an individual citation. Filter the CSV on `review_state`
  and `source_url` to find them. Leave unknown dates blank. Use Unclear when
  the evidence is inconclusive and Not checked for work outside the review.

<!-- source: internal/le/site/comparison.go -- comparisonCell, reviewState, evidence, tableRows -->
<!-- source: website/assets/js/site.js -- initComparisonEvidence, initFeatureTooltips -->

In comparison matrices headed by Feature, AFI/SAFI or Step followed by Ze,
only product columns use verdict symbols. Keep the verdict as the accessible
name and preserve the qualification and links after it. Labels, notes,
legends and evidence cells retain their full text. Show the actual review
date separately from the software versions and the dates of measurements.
The command index and detail pages use the vendor map's `updated` field.
Change the date on a review, never on a rebuild.

Column controls are progressive enhancement. A table remains complete when
JavaScript is unavailable. With JavaScript, every table with at least two
columns gets a checkbox per heading, plus `All` and `Default` actions. At least
one column remains visible.

Place this marker immediately before a Markdown table when column controls are
not useful:

```markdown
<!-- table-columns: off -->
| Key | Value |
| --- | --- |
```

For a raw HTML table, set `<table data-column-controls="off">`. Set
`table-columns: false` in front matter only when every table on the page should
remain fixed.

### Project overview

The `project` producer publishes `/project/` from `project/index.md`, filling
its two page-local slots before the shared Markdown renderer writes the HTML
and Markdown mirror. The latest update uses the same canonical report loader,
coverage label, authored summary and clipping rule as the homepage. The three
recent landmarks use `data/milestones.json` and the timeline's existing date and
category validation and stable newest-first order. Short histories show every
available landmark; an empty one is stated plainly. Missing or unknown template
slots stop publication rather than leaving an unfinished overview.
<!-- source: internal/le/site/project.go -- renderProject, projectOverviewContent, projectLatestUpdate, projectLandmarkList -->

The overview preserves the existing roadmap, milestones, updates, activity,
blog, talks, history, Why Ze, AI development and contribution destinations. Its
demonstration section links to the existing homepage player and continuous
recording with their transcript; the preview is an authentic static capture,
not a live hosted router. Release work remains a planning inventory and is
never presented as a completion percentage. Layout styles live in
`assets/css/35-project.css` and use the shared theme tokens.
<!-- source: website/project/index.md -- project overview sections -->
<!-- source: website/assets/css/35-project.css -- project overview layout -->

### Markdown mirrors

Every published page gets an `index.md` sibling beside `index.html`. A reader
can request the same URL with `.md` and receive the source form used by
`llms.txt`.

The search index is a plain-text consumer of those mirrors. It renders each
page's title and body with the shared Markdown engine, then extracts visible
HTML text once, preserving inline punctuation, image labels and separation
between blocks and table cells. Literal entity spellings inside code remain
literal; prose entities become the characters readers see. Script and style
contents do not enter the search index. Guide pages also contribute a record
for each section of the published reading body. Use the heading's HTML ID
as the destination and index the full section, including commands beyond
the page preview. Keep the sidebar and table of contents out of section
results. Rank exact headings and command phrases ahead of scattered words.
For a whole topic, prefer its guide to identically named subsections
and configuration keys.
The configuration index keeps its
existing structured-data path. `llms-full.txt` continues to copy Markdown
bodies, while `llms.txt` reads structured metadata and links to the mirrors.
<!-- source: internal/le/site/search.go -- pageSearchRecords, searchMirrorText, configSearchRecords -->
<!-- source: internal/le/site/search.go -- mirrorSearchRecords, guideSearchRecords, guideSectionRecords -->
<!-- source: website/assets/js/site.js -- scoreSearchRecord -->
<!-- source: internal/le/site/llmsfull.go -- writeLLMSFullSection -->
<!-- source: internal/le/site/derived.go -- renderLLMS -->

When HTML is converted to Markdown, literal tag characters and entity-looking
text remain prose after the mirror is rendered again. Inline code,
preformatted blocks and code-producing chips, tags and card labels keep their
literal text; they do not decode entity-looking content a second time.
<!-- source: internal/le/site/mirror.go -- mirrorConverter.data, mirrorConverter.renderNode, renderComponent, mirrorCodeComponent -->

Pages backed by Markdown publish that source with internal links rewritten to
their public siblings. Pages built from JSON produce HTML and Markdown from the
same typed input. Hand-authored HTML pages derive their mirror from the
published main content, and the homepage is one of them: its copy lives in the
build's own template, so a hand-written mirror would state that copy twice.
The homepage demonstration replays the recording `terminaldemo.HeroDemo` names,
and its browser showcase link opens the one `homeTourDemo` names
(`internal/le/site/home.go`). The filename in the recording's frame, its
player label and both links come from those ids' entries in
`demos/terminal/manifest.json`: the label is the entry's `title`, and each
link is the entry's `page` at its `anchor`. The template names no recording.
When selecting another replay, also select a useful preview time in that
recording for `homeTemplate`'s `data-cast-poster`.
<!-- source: internal/le/site/home.go -- homeHeroSlots -->
<!-- source: internal/le/site/homebody.go -- homeTemplate -->


The hero's project-size band replaces its repeated navigation tiles. It shows
lines of Go source code, lines of Go test code and lines of third-party Go code
through marked `data/site-facts.json` values. Plugin and CLI counts remain in the
generated reference cards beneath the evidence section. The line
figures include comments and blank lines. Source and test lines exclude
dependencies; the separate third-party figure counts tracked vendored Go files.
Source includes development tooling.
They come from the recorded repository facts, which count the tracked Go files
of the checkout. The activity page states its sizes from the committed size
history instead, so the two can describe different commits. Each line figure
links to activity. The plugin and command reference cards link to their own pages. Why Ze exists remains an introductory text link, and
Discord is linked in a sentence. Search and demonstrations retain their existing
header and player paths. The release notice and testing proof section remain.
<!-- source: internal/le/site/homebody.go -- homeTemplate -->
<!-- source: internal/le/site/facts.go -- factsFromRepositoryFile -->

Thomas requested this correction on 11 November 2026:

> after 1.84 M can you add the 3rd party library count too as a new extra counter.
>
> Run BGP, OSPF and IS-IS on Linux. Manage interfaces and services through one configuration over SSH, web or APIs.
> You removed all the links to the page we have in the current live site at ze-project.net
> You also removed information when we have space for it, please rectify
>
> Current first-party Go inventory. Includes comments and blank lines; excludes third-party dependencies. Development activity →
> The comment is not useful with the extra number and the details are on the page so remove

The opening paragraph describes the configuration and plugin engine, its
pre-installed network functions, management surfaces and deployment options,
with links on the technical terms. It follows the headline and key capabilities.
The metric band has three line-count figures and no inventory note; their
definitions remain on the activity page and in this build reference.
<!-- source: internal/le/site/homebody.go -- homeTemplate -->
<!-- source: website/assets/css/30-components.css -- .site-home .hero-start-intro.hero-grid -->
<!-- source: website/assets/css/60-responsive.css -- .site-home .hero-start-intro.hero-grid -->

Thomas requested this layout refinement on 2026-11-12:

> can you bring the content of:
> Route and connect
> Speak BGP, ISIS and OSPF. Manage interfaces and tunnels with IPsec VPN and WireGuard. Set the forwarding table (FIB).
>
> Into the previous:
> Run BGP, OSPF and IS-IS on Linux. Manage interfaces and services through one configuration over SSH, web or APIs.
>
> The cards with the Million the number line must not wrap, they do not have to have the exact same size
>
> The zeledon card you can change it to have "Planned release" as title and then "Initial version" "Q4 2026" as two lines
> with the bird before the two lines

The project figures stay visible in both themes, with each value and unit on
one line. The 19 December 2026 direction supersedes the release placement
quoted above. Celebrate a year of development with Zeledon, the commit log,
activity charts and first-year article. Keep the roadmap separate and undated.
The mascot stands inside a ring of the last 365 days of commits, drawn by the
build from Git and `milestones.json`. It needs no script to show; the script
says what the day or month under the pointer holds. A build from a shallow clone
is refused, because its missing commits would draw as idle days.
<!-- source: internal/le/site/home_year.go -- homeYearRing, yearDayAngle, yearMonthText -->
<!-- source: internal/le/repo/rewrite/activityyear.go -- MeasureLastYear -->
The introduction names the pre-installed routing and network functions. It
explains that one YANG-defined configuration can be managed through Ze’s own
SSH server, CLI, web interface, MCP and APIs. Custom plugins can use any
programming language, and Ze can run as a Linux daemon or an immutable OS.
Links in the hero are never underlined, in any state. One rule covers every
link the hero holds, so a link added later is not underlined either. A text
link, one inside a paragraph or a caption, is a brighter blue than the muted
text around it, so a reader can tell it apart by color alone, and turns white
on hover; keyboard focus remains outlined. This is an owner ruling
("Owner rulings" below).
<!-- source: website/assets/css/30-components.css -- .site-home .hero a -->
<!-- source: internal/le/site/owner_rulings_test.go -- TestHeroLinksAreNeverUnderlined -->
<!-- source: internal/le/site/homebody.go -- homeTemplate -->
<!-- source: website/assets/css/30-components.css -- .site-home .hero-metrics-grid, .anniversary-mascot -->

The line labels read as a phrase after the quantity. Thomas requested this
wording improvement on 2026-11-11:

> "Go source lines" does not read well or naturally after the number same for the other string, "lines of go application code" may be better ???

Use "source code" because this count includes the development tools as well as
the application.
<!-- source: internal/le/site/homebody.go -- homeTemplate -->

The browser lab leads to the unsigned nightly builds for Linux, then the
anniversary and project figures. Getting started precedes the deployment
choices, management walkthrough and evidence. The evidence section keeps
RFC populations and counting history in the RFC card,
the scenario inventory and peer links in the scenario card, and the three
other test layers, each over a graph of its count per day of the quarter.
Every figure comes from the facts snapshot or
from the view of a history file the build derives.
These are inventory counts, not passing-run totals or individual assertions.
The trial choices come from `audience.json` Run entries. Each has five rows:
badge and optional recommendation, title, description, success or availability
check, and primary plus optional secondary action. The authored Who inventory
remains in the data file but is not rendered on the homepage. The other-paths strip retains the lab and
deployment destinations beside these four choices.
<!-- source: internal/le/site/homebody.go -- homeTemplate -->

### Looking glass replay

`labs/looking-glass-graph/` replays the looking glass from a recording, the
way the homepage replays a terminal session: no video, no screenshot. The
recording is `data/lg-replay.json`, written by `./le site lg-replay record`
from a real `ze` serving the simulated network, and committed. The build reads
it and never records. The page source names the replay with
`<!-- site-block: lg-replay -->`; the `authored` producer expands the block, and
the `lg-replay` producer writes `replay/frame.html` and `replay/transcript.txt`
beside the page. `assets/js/lg-replay.js` is the player.

Keep these when you change it:

- The frame stays sandboxed without `allow-same-origin`, and its document keeps
  the policy `default-src 'none'`. Both are what keeps the looking glass's
  stylesheet and scripts out of the site page and its requests off the network.
- The replay never starts by itself and can be paused, as the terminal replays
  never autoplay.
- The transcript link and the tour list stay in the page for a reader without
  JavaScript.
- The frame document plays only inside the page's sandboxed frame. Opened by
  itself it would have the site's origin, so the player then puts no recorded
  markup or script in place and the document shows one paragraph that links
  its page (`frameRefusal`).
- The recording is regenerated, never edited by hand. A value that changes run
  to run gets a rule in the recorder, and the file declares it.
- A published recording comes from a committed tree, and the page names the
  commit as the code that answered. The recorder refuses uncommitted changes
  unless the line says `trial`.
- A trial recording (`"tree-dirty": true`) is for looking at the replay
  locally after a change: `./le site lg-replay record trial binary <ze>`, then
  `./le site build producer lg-replay producer authored`. The build renders
  it and refuses nothing, because building the site renders data and never
  runs a check. The block then carries a notice, the site's `.section-note`,
  that it is a trial recording made from a checkout with uncommitted changes
  and is not for publication. Keep the notice in that existing component: do
  not give it a style of its own.
- `./le site check` refuses a site whose replay comes from a trial recording,
  and one whose recording names a commit that is not in the checkout's
  history. It reads `data-lg-replay-trial` and `data-lg-replay-commit` on the
  block's root element, so keep both marks when you change the block. The fix
  it names is `./le site lg-replay record`, from a committed tree.
- The page and the transcript say that no network shown is a real one. The
  prefixes come from `198.18.0.0/15` (benchmarking, RFC 2544), because the
  three IPv4 documentation blocks are `/24`s the speakers already use.
- The graph modes are `aspath`, `nexthop` and `trace`, the names the looking
  glass uses in its URL (`/lg/graph?prefix=X&mode=trace`) and on its page.
- The player and the frame writer serve a second recording, the fleet
  interface's, and everything that recording needs is stated in the recording
  and off by default. A change for the fleet never changes what the looking
  glass replay does: its recording file stays byte for byte, and its browser
  tests pass unchanged.

The second recording is the fleet demonstration, written by `./le site
fleet-demo render` under the output's `tmp/fleet-demo/`, so it is not
published: no page links it, and the routes, the sitemap, the search index and
the publication receipt never see `tmp/`. It uses the same format with three
optional fields, each absent from `data/lg-replay.json`:

| Field | What the player does with it |
|-------|------------------------------|
| `player` | The product's settings, each defaulting to the looking glass's: the frame document's `title`, the `subject` and `host-page` its no-frame paragraph names, the `asset-prefixes` whose images are put inline, the unrecorded-request notice (`notice-text`, where `{request}` names the request, and `notice-class`), and three switches. `silent-event-source` gives the frame an `EventSource` that opens and never sends, so a stream client sees a quiet, connected stream. `keep-pushed-address` keeps the last address the page pushed and resolves relative addresses against it. `plain-forms` answers a form no htmx attribute or page script handles as the browser would: a GET form opens its action and fields as a link would, a dialog form closes its dialog |
| `chunks` | Answers too large to travel in the frame. Each chunk has a `name`, a `file` beside the frame (`<name>.json`, a JSON list of exchanges), a `size` and the `keys` it holds. The frame asks its host page for a chunk by name; the host fetches only the file its mount's `data-lg-replay-chunks` object names for it, and hands the answers back by message. The frame checks the message comes from its parent, the host that it comes from its frame |
| `fallbacks` | Ordered rules, each a `method`, a `path-prefix` and the `exchange` that answers a request nothing else holds. The fleet answers every posted action with one recorded toast |

A mount with no tour steps is a frame alone, with no controls; with
`data-lg-replay-fill` the frame takes the mount's whole box, set by the player
on the frame element, because the demonstration's host page does not load the
site stylesheet. `site.ReplayFrameDocument` writes either frame document under
the same policy: chunks arrive by message, so the policy needs no
`connect-src`.

How it is recorded, published and played: `docs/contributing/gh-pages.md`,
"Looking glass replay".
<!-- source: internal/le/site/lgreplay.go -- lgReplayBlockHTML, renderLGReplay, lgReplayPolicy, ReplayFrameDocument, lgReplayTrialNotice -->
<!-- source: internal/le/site/lgreplay_check.go -- checkLGReplay -->
<!-- source: internal/le/site/lgreplay/recordcmd/actions.go -- runRecord -->
<!-- source: internal/le/site/lgreplay/recording.go -- Player, Chunk, Fallback, SplitChunks, ChunkFiles -->
<!-- source: website/assets/js/lg-replay.js -- mountPlayer, mountFrame, chunkServer -->

### Site design and content rules

Before adding or restyling a page or component, read the
[design principles and review requirements](style-guide/index.html#sg-design-principles).
That section is the canonical record of the owner's approved website design
rules. Apply it to proposals and implementation.

Read the [icon language](style-guide/index.html#sg-icon-language),
[diagram guidance](style-guide/index.html#sg-diagrams),
[homepage review](style-guide/index.html#sg-homepage-review) and
[site review](style-guide/index.html#sg-page-review) with the page.
Before any work on a diagram, follow the individual approval rule in
[Website design](../ai/META-DECISIONS-SITUATIONAL.md#website-design).
Shared colors and surfaces live in `website/assets/css/00-tokens.css`.
Use `40-pages.css` for the interior page layout and compact title treatment.
Keep the full-height opening on the homepage. Review the public page types
linked in the guide before adding page-specific overrides. The homepage
producer refreshes the common stylesheet for the whole review checkout.
Update the guide in the same change as the design. Show each new symbol with
its meaning and reuse an existing symbol for the same purpose. Ze is the NOS.
A router combines the NOS with hardware. Ze began as a reimplementation of ExaBGP in Go and YANG. Phrase headings as concrete capabilities.
Check the generated HTML, Markdown and actual link destinations. Review both
themes at desktop and phone widths. Report which views and interactions you
actually checked. The style guide belongs to the `authored` producer.

#### Owner rulings

An owner ruling is a change Thomas told an agent to make to how the site looks
or reads. It stays until he changes it. Read this section before your first
website edit.

1. Apply a ruling at the scope he stated (the hero, every card, the whole
   site) in one rule that covers that scope. Never apply it one element at a
   time: an element added or renamed later then falls outside it, and the old
   look comes back.
2. Record the ruling in the table below and pin it with a test that goes red
   when it is undone, in the same work. A ruling with no test is not finished.
3. Never change what a ruling fixes while doing other work: a restyle, a new
   section, a stylesheet tidy-up, a regeneration. When the work in hand seems
   to need it, stop and ask Thomas, quoting the ruling.
4. When a pinned test goes red after your edit, repair your edit. Only Thomas
   changes a ruling, and then the style, the row and the test change together.
5. When Thomas has to repeat a ruling, the earlier fix was too narrow or was
   never pinned. Find the route by which it was undone and close it before
   you report the work.

| Ruling | Scope | Rule that applies it | Test that pins it |
|--------|-------|----------------------|-------------------|
| Thomas, 2026-12-22 (transcribed) “why you define the bus when you have the configuration already have all the sections that's not required”. An example leaves out a `bus` endpoint that its other sections already load. It keeps one that nothing else loads, runs in a separate process, starts an external program or narrows delivery | Configuration examples in the guides, features, use cases and blog | The example sources. `ze show config source <file> '\|' implied` lists what a configuration loads by itself | `TestExamplesOmitEndpointsTheConfigurationImplies` |
| Thomas, 2026-12-22 (transcribed) “you should speak about Intel-based hardware, mini PC-like do not be so specific and use the mini PC as an example”. Do not name the processor of the machine used for testing | Guides, features, use cases and blog | The page sources say “Intel-based hardware, such as a mini PC” | `TestPagesDoNotNameTheTestHardware` |
| In the homepage BGP session example, show the configured peer name with both `show bgp peer \| limit name Ze2` and its shortcut `show bgp peer Ze2`. Keep the remote address lookup separate. | Homepage router lab guide | `homeTemplate` in `internal/le/site/homebody.go` | Homepage review pending |
| Thomas, 2026-12-21 (transcribed) “I see no deb, should we create them with the nightly and add a download section in the menu going to nightly atm” and “Yes, add both nightly .deb packages” | Start menu and nightly downloads | The Downloads section in `data/nav.json` links to the nightly Linux builds. The nightly site offers unsigned Debian packages and archives for amd64 and arm64. | Pending page review |
| Thomas, 2026-12-21 (transcribed) “we we have a zone with a "copy" buttom on the top left, most often, the text is not near it, still the text is pushed down when the button should be floating” | All code blocks with a Copy button | `initCodeCopyButtons` in `website/assets/js/site.js` places the button before the code. The button floats beside the first line in `website/assets/css/30-components.css`. | Pending page review |
| Thomas, 2026-12-21 (transcribed) “on the recording, we have the picture showing what the video is about, there is NO need when we press play to have the title staying any longer than one frame, we know what we asked to be played !” | Terminal recordings on the homepage, in the gallery and in guides | `lab-player.js` and `site.js` start playback after the opening card. Selecting the first chapter still shows its explanation. | Pending page review |
| [Publish development documentation under /release/master/](../plan/records/ruling-website-documentation-versions.md) and reserve /release/YY.WW.XX/ for releases. | Product documentation, technical contributor guides, Markdown mirrors and links from other pages | The site generator maps documentation to public paths. The homepage and project pages link to the latest features. | Pending page review |
| [Connect the feature catalogue, operator guides and evidence](../plan/records/ruling-website-feature-guides.md) within the existing six menus. | Evaluate, Docs, Reference and the homepage directory | `loadFeatureData` and `loadGuideNavigation` share the catalogue. Each operator card leads to a guide or a specific section. Project and testing entries identify their own destinations. | Pending page review |
| [Pass website configuration examples through Ze](../plan/records/ruling-website-config-validation.md). | Copyable configuration in the current documentation | Mark each complete configuration and excerpt using the [configuration example labels](../docs/contributing/gh-pages.md#check-configuration-examples-before-publication). The site check compares source and rendered labels, submits daemon examples to Ze and parses laptop profiles through the CLI. | `checkSiteExamples` in `internal/le/site/examples.go`, run by `./le site check` after page review |
| Show a progress bar while wget downloads the Ze binary in the browser's Linux guest. | Homepage router lab status bar | `homeTemplate` in `internal/le/site/homebody.go` and `startTransfer` in `website/assets/js/router-lab.js` | Live download remains untested |
| Deny commands by default in the RBAC example. Show Ze refusing configure before it displays any settings. Flag recordings from before the entry check. | RBAC lab and operator access guide | `demos/terminal/rbac`, `lab-lessons.js` and `docs/guide/operator-access-rbac.md` | `website/tools/lab-player.test.mjs` |
| Show readable contents before playback. Start the first chapter immediately on Play and introduce each action before showing it. Leave time to read command output before the next card covers it. Compare each configuration merge before the next change. | Full demonstrations in the gallery and feature guides | `lab-player.js`, `lab-lessons.js`, `32-lab-player.css` and shared topic tapes | `website/tools/lab-player.test.mjs`, `TestEveryLabComparesEachMerge` |
| Before a visitor chooses Start lab, show the estimated total download for the first launch. Show the download components in a horizontal stacked bar with a legend below. Group the kernel and compressed filesystem under the VM image subtotal. Show download sizes to two decimal places in MB and add the displayed amounts to calculate the subtotal and total. Center the start controls and resource information vertically within the hero frame. Opening the breakdown keeps the Start lab button and resource labels in place. Use a faint capture of the Ze CLI dashboard behind the start controls. Fit the full capture inside the frame with space on all four sides. Include the published browser SDK and terminal assets in the estimate. Start lab starts Ze1 and Ze2 in one Linux VM and opens Ze1’s interactive CLI. Expand across the full card as soon as the lab starts or resumes. The toolbar uses a red cross for Stop lab. Inward corners restore the compact 16:10 view and outward corners expand the same session again. Page instructions and startup status belong in a labeled status bar below the guest terminal, separated by a border and the toolbar background. Introduce the live demo above its frame. Below it, explain how to inspect the peer and received route and reach the Linux shell. Each recording also keeps its preface above the player and its explanation underneath. | Homepage hero and management recordings | Homepage producer, `homeTemplate`, `website/assets/js/router-lab.js` and homepage showcase styles | `TestHomeRouterLabDownloadSize`, `TestRouterLabDownloadSizeFromNightly`, `TestHomepageRouterLabStartsOnClick`, `TestHomeHeroDerivesFromTheManifest`, `TestHomeManagementWalkthrough` |
| "Choose how to try Ze." immediately follows "Getting started with Ze.". Its four choices are Linux, Docker, Appliance and Containerlab, in that order. Linux can run a router, and Linux and Docker also offer an ExaBGP migration path; those uses are not exclusive. Appliance offers a dedicated router system and Containerlab offers a test network | Homepage deployment choices | `homeTemplate` in `internal/le/site/homebody.go` and Run entries in `website/data/audience.json` | `TestHomepageTrialChoicesFollowGettingStarted`, `TestHomepageDeploymentChoicesUseApprovedPaths` |
| Connected RFC boxes use a left-to-right gradient matching the recorded mandatory test results bar's colors and proportions | RFC dependency map graph | Shared `proofSegments` in `website/assets/js/rfc-map.js` and proof color variables in `website/assets/rfc-map.css` | `TestRFCMapNodeGradientsMatchRecordedProof` |
| The approved Lust-inspired design applies across the site: navy foundations, blue primary actions, restrained green accents, neutral rounded panels, floating pill navigation, larger homepage type and ambient blue/green light. Preserve all content and functionality. Open in dark mode unless the reader saved a light preference; keep the theme toggle | All regular website pages; frozen talk decks retain their own design | Shared tokens, base, component and responsive CSS in `website/assets/css/`; `themeBootstrap` in `internal/le/site/shell.go`; theme controls in `website/assets/js/site.js` | `TestApprovedStyleIsTheSharedStylesheet`, `TestApprovedStyleStartsDarkAndKeepsTheSavedChoice` |
| Links are never underlined, in any state. A text link stands out from the text around it by color and turns white on hover. Keyboard focus keeps its outline | Homepage hero | `.site-home .hero a` and `.site-home .hero :where(p, figcaption) a` in `website/assets/css/30-components.css` | `TestHeroLinksAreNeverUnderlined` |
| The README plays a short dashboard animation inside GitHub. Website regeneration updates its SVG from the site's verified terminal recording | README demo and website build | `internal/le/site/readme_demo.go` registered producer and `buildProducers` integration | `TestReadmeDemoRegisteredForEveryBuild`, `TestReadmeDemoRefreshesDuringOtherProducerBuild` |
| The front page says Ze is self-contained: "Self-contained" leads the eight key points. Thomas chose the wording on 2026-11-14, after rejecting "Fully integrated" as not the right expression. It means the shipped `ze` binary needs no other routing daemon or runtime library; Linux or VPP still forwards the packets, so it claims nothing about the forwarding plane | Homepage hero | The `hero-start-points` row in `homeTemplate`, `internal/le/site/homebody.go` | `TestHeroSaysZeIsSelfContained` |
| Keep eight blue-ticked points with the feature catalogue link last. Use four columns on desktop and two on narrow screens. | Homepage opening | `.hero-start-points` | `TestHeroKeyPointsUseApprovedTicks` |
| Promote unsigned nightlies after the lab. Celebrate one year of development above the visible figures, link to activity and commits, and omit a planned release date. Use labelled icons for these links and the product map. | Homepage | `#nightly`, `#one-year` and `.point-icon` in the homepage and style guide | `TestHomeMilestoneAndNightly`, `TestHomepageOmitsRetiredSafetySection` |
| "One year in development" draws the last year as a ring of commits around Zeledon, one line per day, chosen from five mockups. It is always a full year: "when we pass one year, make the start the next day so always show a full year". The months stand like the hours of a clock, with January at 12 and December at 11: "can we have january at 12", which replaces his earlier "with December at 12". A month starts on its hour and runs to the next, as an hour hand does, so 1 January is at the top. Pointing at a month shows its commits and its key landmarks from `website/data/milestones.json`: "when we mouse over the month, we can see what were the key things of the month". Thomas, 2026-12-26 | Homepage `#one-year` section | `homeYearRing` in `internal/le/site/home_year.go`, `MeasureLastYear` in `internal/le/repo/rewrite/activityyear.go`, `readYear` in `website/assets/js/home-visuals.js`, `.year-ring` in `website/assets/css/30-components.css` | `TestTheYearRingPlacesMonthsLikeClockHours`, `TestAYearRingMonthSaysWhatLanded`, `TestHomepageDrawsTheYearRingAroundTheMascot`, `TestTheLastYearEndsTodayAndMovesOnEachDay` |
| The current homepage adopts the Capabilities and current limitations presentation of the index2 preview, since removed: maturity introduction, compact configuration/command/plugin reference cards, then the complete generated feature directory in flat category groups. Counts and destinations remain generated; the documentation explanation stays beneath the reference cards | Homepage capability section | `homeTemplate` in `internal/le/site/homebody.go`, `.home-section-panel-map` reference and capability rules in `website/assets/css/30-components.css`, responsive rules in `website/assets/css/60-responsive.css` | `TestHomepageCapabilitiesRetainGeneratedDestinations` |
| Keep the eight feature tabs in one row. On narrow screens, show the selected label below the icons. Name BMP and both OSPF versions in Routing. Show eBGP at the edge, iBGP between routers, OSPF or IS-IS in the core and a separate BMP feed to the collector in one static diagram. Show automatic IRR and firewall filtering and programmable filters under Route policy. Show Linux interface and forwarding table management under Interfaces. Keep Failover, Transport, VPNs, Access and Services. | Homepage | The protocol slides in `homeTemplate` | `TestHomepageProtocolCoverage`, `TestHomepageRoutingMap`, `TestHomepageProtocolRow` |
| Under "Choose how to try Ze.", the compact panel contains only the "Build Ze to fit your needs." paragraph. Keep the routing, network services and route policy summaries out of this panel. The paragraph about one program and one configuration opens "One configuration across the CLI, web UI and APIs." The build point explains how optional subsystems can be excluded from the binary at compile time. The panel precedes the four deployment cards, whose titles highlight Linux, Docker, Linux A/B appliance and Containerlab. | Homepage deployment-choice section | The `build-size` panel in `homeTemplate`, `internal/le/site/homebody.go`, and its rules in `website/assets/css/30-components.css` | `TestHomepageBuildSizePanelStaysWithTrialChoices` |
| The map of the Ze binary has its own "Inside Ze" section directly after "Choose how to try Ze.". Its tiles are smooth, with no pixel texture, and a click opens one, down to a source file | Homepage "Inside Ze" section | The `inside-ze` section in `homeTemplate`, `internal/le/site/homebody.go`, and `website/assets/js/home-visuals.js` | `TestHomepageShowsTheBinaryMapAfterTheTrialChoices` |
| A second map in "Inside Ze" shows the size of `le`, the development program: "Just show the size of the testing program. We want to know the size of those binaries." Thomas, 2026-12-26 | Homepage "Inside Ze" section | The `inside-ze` section in `homeTemplate`, `internal/le/site/homebody.go`, and `internal/le/site/binary/` | `TestHomepageShowsTheBinaryMapAfterTheTrialChoices` |
| The Why Ze reason cards in one desktop row directly below the hero make four arguments, in this order: ExaBGP on steroids (a controller like ExaBGP, with a far richer native API), Made for operators (human friendliness, illustrated by integrated tools and CLI guidance), Run it the way you want (Linux daemon, appliance, Docker, containerlab) and Made for AI assistants (AI friendliness through MCP). Thomas approved them on 2026-11-15, replacing four cards that described the architecture instead of giving a reason to choose Ze, then changed the second and fourth titles to emphasize friendliness to people and AI assistants. Card 1 must keep the controller reassurance before the native API, so a reader who only wants a route injector does not read Ze as unsuitable | Homepage Why Ze cards | The `usp-grid` row in `homeTemplate`, `internal/le/site/homebody.go` | `TestWhyZeCardsCarryApprovedArguments` |
| Separate homepage cards with the shared section gap. Keep the card borders and omit divider lines. The management walkthrough supplies its own frame and needs no outer padding. | Homepage section boundaries | The direct-child section and `home-section-panel` rules in `website/assets/css/30-components.css` | `TestHomepageSectionSpacing` |
| The homepage compares verified mandatory RFC requirements for the features Ze ships with all mandatory RFC requirements that apply to Ze. Each heading names its population. Each figure shows a percentage to one decimal place and the verified count over that population. The introduction explains MUST in the RFC itself. The scope note says Ze will test the remaining requirements when it implements those features. | Homepage RFC panel | `homeTemplate` in `internal/le/site/homebody.go` and the RFC section of the site facts | `TestHomeRFCPanelStatesBothSharesAndWhatEachCounts`, `TestTheHomeCardStatesProvenOverWhatZeBuilds` |
| The blog page features the latest article at the top: a "Latest article" band under the page title and above the topic links shows the newest dated article with its illustration, date and topic. The article also keeps its card in its topic section. Thomas asked for it and approved the page on 2026-12-08 | Blog index | `blogLatestArticle` and `blogIndexFeatured` in `internal/le/site/blog.go`, `.blog-featured` rules in `website/assets/css/30-components.css` and `website/assets/css/60-responsive.css` | `TestBlogIndexFeaturesTheLatestArticle` |
| Place “Road to the first release.” immediately before “Recent development updates.” Keep the deployment choices directly after Getting started. | Homepage countdown to the first release | The `{release_progress}` slot in `homeTemplate`, `internal/le/site/homebody.go`, filled by `homeReleaseProgress` in `internal/le/site/home_release.go` | `TestHomepageCountdownPrecedesUpdates`, `TestHomepageTrialChoicesFollowGettingStarted` |
| The headline counts the specs left to the first release. The quarter's totals and closed-spec log accompany that count. Only individual components have progress graphs. The homepage build skips the release-wide graph calculation and its caption. | Homepage countdown to the first release | `releaseViewOf`, `releaseViewCells` and `releaseMarkup` in `internal/le/site/home_release_view.go` | `TestHomepageCountdownCountsTheSpecsLeft`, `TestHomepageCountdownShowsEachComponentAsOneCell` |
| Progress is measured from the start of the quarter that `quarter` in `website/data/release-components.json` names. The headline card shows the release specs open that day, and the specs added, closed and moved after the release since then, because specs are written about as fast as they close | Homepage countdown to the first release | `collectReleaseHistory` in `internal/le/site/home_release_history.go`, and the flow tiles of `releaseMarkup` in `internal/le/site/home_release_view.go` | `TestHomepageCountdownMeasuresFromTheQuarter`, `TestTheReleaseHistoryClassifiesEachChange` |
| Each component is one compact cell with its percentage of the work closed since the quarter began and a sparkline of that share, and no list of specs ("The list of all sections and the progress takes way too much space ... use percentage presentation"). The cells run from the fewest specs left to the most. Each cell is colored on one scale from far (orange, pink) through violet to near completion (blue, green), in both themes ("we should have something with green and blue as well in the spectrum of colour from far to near for completion") | Homepage countdown to the first release | `releaseViewCells`, `releaseCellMarkup` and `releaseCompletionColor` in `internal/le/site/home_release_view.go`; the `--release-*` scale in the countdown block of `website/assets/css/30-components.css` | `TestHomepageCountdownShowsEachComponentAsOneCell`, `TestTheCompletionScaleRunsFromFarToNearThroughBlueAndGreen` |
| A component with no spec left keeps its cell ("still show when any section is at zero (keep it)") | Homepage countdown to the first release | `releaseViewCells` gives a cell to every row `homeReleaseProgress` builds | `TestHomepageCountdownKeepsAComponentAtZero` |
| BMP is a component of its own, separate from BGP ("split bgp and bmp") | Homepage countdown components | The `bgp` and `bmp` components of `website/data/release-components.json`, and each spec's declaration of its component (its `Subsystem` header row, a `specs` list, or `closed-before-rows`, as `components.Declared` and `components.Closed` read them) | `TestReleaseComponentsKeepBMPApartFromBGP` |
| The list of the specs closed since the quarter began opens from the "Last closed" line as a popover, and takes no room on the page when it is closed ("you could see when you click and it opens a view ... doesn't take any more space on the screen when you go away") | Homepage countdown to the first release | `releaseLogMarkup` and the `release-last-open` button of `releaseMarkup` in `internal/le/site/home_release_view.go`; the `.release-log` rules in `website/assets/css/30-components.css` | `TestTheClosedSpecsOpenAsAPopover` |
| VPP is shown apart, after the first release and outside the count, with the note "Partial kernel parity, unsupported". VPP implements some kernel data plane features and is unsupported in the first release | Homepage countdown components | The `after` list of `website/data/release-components.json`, and the `release-after` strip of `releaseMarkup` | `TestVPPIsShownAfterTheRelease` |
| A component at 100% because its work closed may say 100%, even when not every RFC it implements is complete, as long as the feature works for the release. A component whose only specs are post-release says so: its cell reads "Post-release" in place of a percentage when nothing is left and nothing closed. Every cell's "N post-release" counts every post-release spec whose Subsystem row names that component, not only the specs moved out of the release. A cell reads "Post-release" only when the quarter moved release work of that component after the release; a component whose release work closed before the quarter began, such as IS-IS, reads 100% with its post-release count. Thomas, 2026-11-30, asking why IS-IS read "Post-release" (voice-transcribed): "we have IS-IS support completed AFAIK" Thomas's words (voice-transcribed): "If the feature is working before the release, it's okay to say 100% ... if something is 100% because it's delayed, we should put in the card that the section is post-release"; on 2026-11-30, asked whether the count holds only the specs moved out of the release (A) or every post-release spec (B), he chose "b" (voice-transcribed) | Homepage countdown components | The post-release count of each release component in `homeReleaseProgress`, `internal/le/site/home_release.go`, and the cell of `releaseViewCells` with `releaseOnlyDelayed` in `internal/le/site/home_release_view.go` | `TestADelayedComponentSaysPostRelease` (its MPLS row is a component finished before the quarter), `TestAPostReleaseRowChangesNoCountdownFigure` |
| OSPF, IS-IS, MPLS (LDP and RSVP-TE), and BFD with VRRP are components of their own, never one "IGP & MPLS" cell. Thomas's words (voice-transcribed): "Should ISIS and OSPF not named explicitly in our list of objectives" | Homepage countdown components | The component ids of `website/data/release-components.json`, which each release spec's `Subsystem` header row names | `TestReleaseComponentsNameTheRoutingProtocols` |
| The countdown writes no figure of its own into the page: every value it shows (counts, percentages, dates, each cell's color, each curve's path) is in the `view` section of `data/release-history.json`, computed by the build, and `site.js` places it. The page keeps the last build's value inside each marked element as its fallback. The markers are the existing `data-ze-history` ones, extended with an attribute form and a list form: no second marker family is added beside them. Thomas ordered the fix on 2026-11-29 ("And the rest, you are right", on the handover item that the section wrote its figures into the HTML) and chose extending `data-ze-history` over a new generic marker the same day ("E ok"); his words are voice-transcribed | Homepage countdown to the first release, and every later section drawn from a history file the build derives | `releaseViewOf`, `releaseMarkup` and `publishReleaseProgress` in `internal/le/site/home_release_view.go`; `historyFill` and `readHistoryView` in `internal/le/site/historyview.go`; `fillHistoryViews` in `website/assets/js/site.js` | `TestNoCountdownDigitStandsOutsideAMarker`, `TestTheCountdownFallbackIsThePublishedFilesValue`, `TestAStrayHistoryMarkerIsRefused`, `TestNoSecondFigureMarkerFamilyExists`, `TestTheBrowserFillsAHistoryViewFromItsFile` |
| "Where the scenarios are defined." is a card like the countdown: the scenario total as a large gradient figure, and tiles for the lab suites, the areas and the scenarios added since the quarter began (those present now and absent then, not the net change). It is one container, never a card inside a panel: it opens with the eyebrow "The scenarios behind the figure", the heading "Where the scenarios are defined." and the "Explore the BGP lab" link, then the total and the tiles, with no second eyebrow or heading. The heading carries no number: the total stands once, as the large figure under it. Thomas, 2026-11-30 (voice-transcribed): "I am not clear why the title need the number when it is in BIG just under", then "update the title to remove the number". Thomas's words (voice-transcribed): the scenario table "will gain from looking more like what we have added at the top", and, on the rendered page on 2026-11-29, "we have a section in a section when only one section is necessary" | Homepage scenario section | The `index4-scenario-panel` section and its `{interop_scenarios}` slot in `homeTemplate`, `internal/le/site/homebody.go`, filled by `homeInteropScenarios` in `internal/le/site/home_interop.go`; `#proof.index4-evidence .index4-scenario-panel` and the scenario card block of `website/assets/css/30-components.css` | `TestTheScenarioSectionIsACountdownStyleCard`, `TestTheScenarioSectionIsOneContainer` |
| The areas are rows in two columns, most scenarios first. On the left of a row a short box holds the area's name and its count, lying over a graph of its number of scenarios on each day of the quarter, never a percentage; the text is transparent enough for the line to stay visible under it. On the right is the "What the cases cover" text, kept visible. Thomas's words (voice-transcribed): "have two columns on the left the name into a box which have a gradient a bit like we have with completion and the graph", "inside the box you could graph the number of the time like you done above", and, on the rendered page on 2026-11-29, "The box are too tall and we can have the number overlapping the graph if the line is still visible if the text/number is transparent enough" | Homepage scenario section | `interopRows`, `interopSparkline` and `interopMarkup` in `internal/le/site/home_interop.go`; `.site-home .scenario-areas`, `.scenario-area`, `.scenario-box` and `.scenario-box-spark` in `website/assets/css/30-components.css` | `TestScenarioAreasRunFromMostToFewest`, `TestEachAreaBoxCarriesItsCountAndCountSparkline` |
| A scenario box is never colored on the countdown's far-to-near completion scale. A scenario count has no target, so it only shows progression: no color may say done or far from done. A box takes the color of its area's family, the same for every area of the family, and its graph shows the progression. Thomas's words on the rendered page, 2026-11-29 (voice-transcribed): "The color is not the same as we do not have target it only show progression. There is no 'green' for when it is done." | Homepage scenario section | `interopViewArea` in `internal/le/site/home_interop.go`, which carries no color; `.site-home .scenario-box` and `.scenario-spark-line`, colored from `--f`, in `website/assets/css/30-components.css` | `TestNoScenarioBoxTakesACompletionColor` |
| The card's large total is a gradient figure like the countdown's number: a decoration, not a completion color | Homepage scenario section | `#proof.index4-evidence .scenario-card .release-big` in `website/assets/css/30-components.css` | `TestTheScenarioTotalKeepsTheCountdownGradient`, `TestTheScenarioSectionIsACountdownStyleCard` |
| The countdown number, the scenario total and the RFC percentages share the RFC card’s dark-mode gradient, pale violet (#d8ccff) to pale blue (#90bbff) at 100 degrees. In light mode the countdown and scenario total use four stops from deep purple to blue. The RFC percentages use the approved card’s deep purple (#572789) and blue (#295293). Each gradient spans the digits. | Homepage countdown, scenario total and RFC percentages | `--release-figure-stops` and the `.release-big` rules in `website/assets/css/30-components.css` | `TestTheScenarioTotalKeepsTheCountdownGradient`, `TestTheRFCCardIsACountdownStyleCard`, `TestHomeRFCBarsFitTheCountAndFollowTheSnapshot` |
| The card keeps every area's name and "What the cases cover" sentence word for word, the column names, the "All scenarios" line and the lab link (website style guide, information preservation). The words live in `website/data/interop-areas.json` | Homepage scenario section | `website/data/interop-areas.json`, read by `readInteropAreas` in `internal/le/site/home_interop_areas.go`, and `interopMarkup` | `TestNoScenarioSectionTextIsDropped`, `TestInteropAreasKeepTheHomepageWording`, `TestHomepageOtherProtocolsStayVisible` |
| The families of areas (routing, access, security, services, multi-node) show as a small color legend drawn from the countdown palette, and each area's box carries its family's color | Homepage scenario section | The `families` of `website/data/interop-areas.json`, the legend of `interopMarkup`, and the `.scenario-family-<id>` rules of `website/assets/css/30-components.css`, which read the `--release-family-*` stops of each theme block. In the light theme the five colors are five distinct hues (violet, rose, amber, blue, teal): Thomas, on the rendered page on 2026-11-29 (voice-transcribed), found the families "have color too near from each others" when all five sat in blue and purple | `TestScenarioFamiliesShowAsALegend` |
| The scenario card puts its image count and peer links beside the chart dates. The two zones stack on narrow screens. The suite count appears in the tiles, and implementation names appear in the peer and benchmark lists below. Thomas, 2026-12-03, asked to shorten the homepage block because the applications were already listed at the bottom, and proposed two zones side by side. The grouping note was removed after Thomas pointed out that BGP also draws scenarios from multiple suites. | Homepage scenario section | `interopMarkup` in `internal/le/site/home_interop.go` and `.scenario-summary` in `website/assets/css/30-components.css` | `TestTheScenarioCardCarriesWhatTheInteropCardHeld` |
| The homepage names the third-party protocol peers exercised by the labs and linked package tests. The scenario card identifies the directory its image count covers and links to the interoperability targets. BGP benchmarks lists the routers with recorded comparison results, including routers also listed as peers. Thomas, 2026-12-03, pointed out that the benchmark list was missing BIRD and freeRtr. Thomas's words, 2026-12-03: "Can you make sure all software are correctly listed", followed by "we also use kl2tp I believe and others" and "accel-ppp .. perhaps ?" | Homepage evidence section | `homeTemplate` in `internal/le/site/homebody.go` and `interopMarkup` in `internal/le/site/home_interop.go` | `TestHomeCompactLabelsCarryTheirMeaning`, `TestTheScenarioCardCarriesWhatTheInteropCardHeld` |
| “Testing Ze against network standards” is one full-width card. The two shares sit side by side on wide screens and stack on narrow screens. Their segmented bars show counts only where the entire number fits. The first legend identifies the shared counts and the second names the additional category. The report opens on the RFCs behind those figures. The coverage map, testing goal and counting history are available from the card. | Homepage RFC card | `homeTemplate` in `internal/le/site/homebody.go` and the `.rfc-share` and `.rfc-methods` styles in `website/assets/css/30-components.css` | `TestTheRFCCardIsACountdownStyleCard`, `TestHomeRFCPanelStatesBothSharesAndWhatEachCounts`, `TestHomeRFCLegendsShowTheAdditionalCategoryOnce`, `TestHomeRFCBarsAndReportComeFromTheHeadlinePopulation`, `TestHomeRFCBarsFitTheCountAndFollowTheSnapshot` |
| The RFC card carries a graph of each of its two percentages per day, under the percentage, drawn like the countdown's and the scenario boxes' graphs. The daily values are the RFC history file's (`data/rfc/history.json`, the `home.all` and `home.built` subjects of its view, each an `area` and a `line` path): a build that publishes none draws no graph and no empty frame, never a made-up line. Thomas's words, 2026-11-30 (voice-transcribed): "Mandatory RFC requirements proven, Go tests, End-to-end tests and Fuzz target should also have progress graphs"; then, told the daily RFC values did not exist yet, "I mean it is hard to build: do not do it"; then "you know what, do the percentage progress - it is hard but I want it" | Homepage RFC card | The `{rfc_graph_all}` and `{rfc_graph_built}` slots of `homeTemplate`, filled by `homeRFCShareGraphs` in `internal/le/site/home_rfc.go`; `.site-home .rfc-share-trend` in `website/assets/css/30-components.css` | `TestTheRFCCardGraphsEachPercentageOncePublished` |
| Go tests, End-to-end tests and Fuzz targets each show their count over a progress graph of that count on each day since the quarter began, like the scenario boxes, with the change since the quarter began under it. The build derives the days from the committed history and counts each day's tree by the rule of the published counts (`InventoryFileOf` and `GoTestDeclarations`, `internal/le/test/health/inventory.go`, which the test-health inventory uses too), never a second rule. The graphs and the changes are values of the `view` section of `data/test-history.json`, placed through the existing `data-ze-history` markers. A test count has no target, so a card takes no completion color; a graph runs from its lowest day to its highest, and the sentence under the cards says so. Thomas's words, 2026-11-30 (voice-transcribed): "Mandatory RFC requirements proven, Go tests, End-to-end tests and Fuzz target should also have progress graphs" | Homepage test layer cards | The `{test_layers}` slot of `homeTemplate`, filled by `homeTestLayers`, `collectTestHistory`, `testViewOf` and `testLayersMarkup` in `internal/le/site/home_testlayers.go`; `countSparkline` in `internal/le/site/home_interop.go`; `#proof.index4-evidence .index4-test-trend` in `website/assets/css/30-components.css` | `TestEachTestLayerCardGraphsItsCount`, `TestTheTestHistoryCountsEachDayOfTheQuarter`, `TestATestGraphRunsFromItsLowestDayToItsHighest`, `TestTheInventoryCollectorCountsByTheExportedRule` |
| The evidence cards sit as one set with the countdown and the scenario card: the RFC card, the scenario card and the three test layer cards share one surface (the countdown card's background, one border, one radius), no card holds a boxed card or panel, and the large figures step down in scale with their cards (the countdown's number, the scenario total, the two RFC percentages). Thomas's words, 2026-11-30 (voice-transcribed): "the size space need a review" | Homepage evidence section | The shared surface rule of `#proof.index4-evidence .index4-rfc-panel`, `.index4-scenario-panel` and `.index4-test-grid article`, and the three `.release-big` sizes, in `website/assets/css/30-components.css` | `TestTheEvidenceCardsAreOneSet` |
| Pages that compare Ze with other implementations say near the top that AI generated the comparison, apologise for inaccuracies, and link to the Ze issue tracker for corrections. The project welcomes reports and corrects confirmed errors. Thomas requested this on 2026-12-03. | Compare landing page and detail pages | `website/compare/` and the technical notes in `docs/comparison.md` | `TestComparisonPagesExplainAIGeneratedClaims` |
| A comparison speaks of benefits, never of winning or losing | The comparison pages and their pictures | `website/assets/js/comparison-picture.js` and `internal/le/site/comparisonpages.go` | `TestComparisonsNameNoWinner` |
| Thomas, 2026-12-26 “vyos is only a configuration engine for other unix services so it does not implement the protocol”, unlike freeRtr, “which like ze implement everything”. Say so on every page that compares them. “so bgp is frr ... etc”: name the software behind each VyOS feature | The Network OS comparison | `model` and `with` in `data/comparisons/nos.json`, shown by `models` and `software` in `internal/le/site/comparisonpages.go` | `TestEveryComparedNetworkOSSaysHowItWorks` |
| The picture of a comparison is drawn from the comparison's JSON file, the one a reader can download. No finding is written a second time in a script or a page | The comparison pages | `comparison-picture.js` reads the JSON link of the page, which `comparisonChrome.review` writes | `TestComparisonSectionsFollowTheirDeclaration`, `TestComparisonTablesHaveOnePage` |
| A comparison is exhaustive and fair: every product has an answer in every row, with a source or an explanation. When the evidence leaves a doubt, Ze takes the lower answer | `website/data/comparisons/` | `tableRows` and `reviewState` in `internal/le/site/comparison.go` refuse a missing or unexplained answer. The lower answer for Ze is a judgment the reviewer of the data makes | `TestComparisonRefusesAnUnexplainedCell`, `TestComparisonRefusesIncompleteInputs` |
| A comparison is an entry page and one page for each section, linked sideways. Thomas, 2026-12 (dictated): "we don't have one page but multiple page and break down that single page in sections which are not as big, which is easier for reading. And make sure that they are all linked from each other" | The comparison pages. OSPF and IS-IS is one page until its data is ready | `comparePages` in `internal/le/site/docsmanifest.go` and `internal/le/site/comparisonpages.go` | `TestComparisonSectionsFollowTheirDeclaration`, `TestPublishedComparisonPages`, `TestOldComparisonAnchorsReachTheirPage` |
| Switching tabs in the homepage router lab guide ("BGP session" and sibling tabs) or management walkthrough must never change panel height or make the page jump | Homepage tabbed panels | Grid-stacked `#hero-lab-explanation [role="tabpanel"]` and visibility-hidden `.product-screen[aria-hidden="true"]` subgrid rules in `website/assets/css/30-components.css` | `TestHomepageRouterLabStartsOnClick` |
| AI-assisted contributions are welcome, and recent, capable models are recommended. The preference is optional, and every contribution follows the same specification, testing, documentation and independent review requirements. Thomas approved the wording on 2026-11-15. `CONTRIBUTING.md` owns the exact wording and current model examples; website contribution pages link that policy and keep the examples there | Contribution policy and both website contribution pages | `CONTRIBUTING.md`, `website/contribute/contribute.md`, `website/contribute/guide.md` | `TestContributionAIPolicyPreservesOwnerApproval`, `TestContributionPagesPointToCanonicalAIPolicy` |
| An idle countdown panel explains how to read the figures. Hovering, focusing or selecting a cell shows its details in that reserved space. Include implemented capabilities, known limits, indexed feature/test/interop coverage from `features/*.md`, remaining release spec bucket counts (never spec titles), and links to `/reference/feature-status/` and `#terminology`. On desktop, `.release-stats` is capped so the eyebrow "Specs to the first release · counting down" stays on one line without wrapping at "down". Thomas, 2026-12-17: asked for an overlay showing concrete implemented features so readers can decide if Ze does what they need, and to fix "down" wrapping. | Homepage countdown to the first release | `collectReleaseFeatures` in `internal/le/site/home_release.go`, `releaseViewCells` in `internal/le/site/home_release_view.go`, `initReleaseCellOverlays` in `website/assets/js/site.js`, `.release-cell-popover` and `.release-stats` in `website/assets/css/30-components.css` | `TestReleaseCellsCarryOverlayDataThroughHistoryMarkers`, `TestReleaseEyebrowDoesNotWrapAtDesktopWidth`, `TestReleaseCellOverlayOpensOnInteraction` |
| Feature maturity uses two separate linked bubbles (`Complete` / `Partial` for scope; `Supported` / `Experimental` / `Stub-backed` for evidence level), each linking to its own definition in `/reference/feature-status/#terminology`. `/features/` groups cards into `core` (first-release ready: complete + Supported or Stub-backed), `complete` (feature-complete pre-release), and `partial` (implemented with named gaps), with stacked `.feature-results .section-head` headings. `/reference/feature-status/` is a dedicated filterable, subsystem-grouped collapsible page with formatted multi-paragraph descriptions instead of a flat pipe-table wall of text. Thomas, 2026-12-17: chose Option A for `/reference/feature-status/`, asked for two separate bubbles with terminology links, fixed narrow `/features/` lead wrapping, and relaxed first-release scope to complete + Supported or Stub-backed. | `/features/` and `/reference/feature-status/` | `CardMaturity` in `internal/le/feature/render.go`, `renderFeatures` in `internal/le/site/datapages.go`, `renderFeatureStatus` in `internal/le/site/featurestatus.go`, `initFeatureStatusFilters` in `website/assets/js/site.js` | `TestCardMaturityDerivesAllFourStates`, `TestFeatureStatusPageRendersTerminologyAndFormattedGroups` |
| An updated page's footer shows both its original publication date or time and its update timestamp (`Published <orig> · Updated <now>`), never overwriting the original publication date with the rebuild date. Blog articles anchor their original publication date on `article:published_time`. Thomas, 2026-12-20: "we need both info in the footer if updated". | All published pages with a footer | `reconcileStamp` in `internal/le/site/footer.go` (called by `carryPublicationStamps` and `stampWritten`) | `TestUpdatedPageFooterCarriesBothPublishedAndUpdated`, `TestCarryPublicationStampsKeepsTheStampOfAnUnchangedPage` |
<!-- source: internal/le/site/owner_rulings_test.go -- TestHeroLinksAreNeverUnderlined, TestHeroSaysZeIsSelfContained, TestHomeRFCPanelStatesBothSharesAndWhatEachCounts -->
<!-- source: internal/le/site/facts.go -- factsFromRFCLedger -->
<!-- source: internal/le/site/facts_test.go -- TestTheHomeCardStatesProvenOverWhatZeBuilds -->
<!-- source: internal/le/site/home_approved_presentation_test.go -- TestHeroKeyPointsUseApprovedTicks, TestHomepageProtocolCoverage, TestHomepageRoutingMap, TestHomepageProtocolRow, TestHomepageCapabilitiesRetainGeneratedDestinations, TestWhyZeCardsCarryApprovedArguments -->
<!-- source: internal/le/site/home_build_size_test.go -- TestHomepageBuildSizePanelStaysWithTrialChoices -->
<!-- source: internal/le/site/contribution_policy_test.go -- TestContributionAIPolicyPreservesOwnerApproval, TestContributionPagesPointToCanonicalAIPolicy -->
<!-- source: internal/le/site/approved_style_test.go -- TestApprovedStyleIsTheSharedStylesheet, TestApprovedStyleStartsDarkAndKeepsTheSavedChoice -->
<!-- source: internal/le/site/home_release_rulings_test.go -- TestHomepageCountdownPrecedesUpdates, TestHomepageCountdownCountsTheSpecsLeft, TestHomepageCountdownMeasuresFromTheQuarter, TestHomepageCountdownShowsEachComponentAsOneCell, TestTheCompletionScaleRunsFromFarToNearThroughBlueAndGreen, TestHomepageCountdownKeepsAComponentAtZero, TestReleaseComponentsKeepBMPApartFromBGP, TestTheClosedSpecsOpenAsAPopover, TestVPPIsShownAfterTheRelease, TestADelayedComponentSaysPostRelease, TestReleaseCellsCarryOverlayDataThroughHistoryMarkers, TestReleaseEyebrowDoesNotWrapAtDesktopWidth -->
<!-- source: internal/le/site/home_release_test.go -- TestTheReleaseHistoryClassifiesEachChange, TestAPostReleaseRowChangesNoCountdownFigure -->
<!-- source: internal/le/site/historyview_test.go -- TestNoCountdownDigitStandsOutsideAMarker, TestTheCountdownFallbackIsThePublishedFilesValue, TestAStrayHistoryMarkerIsRefused, TestNoSecondFigureMarkerFamilyExists -->
<!-- source: internal/le/site/browsertest/history_test.go -- TestTheBrowserFillsAHistoryViewFromItsFile, TestReleaseCellOverlayOpensOnInteraction -->
<!-- source: internal/le/feature/render_test.go -- TestCardMaturityDerivesAllFourStates -->
<!-- source: internal/le/site/featurestatus_test.go -- TestFeatureStatusPageRendersTerminologyAndFormattedGroups -->
<!-- source: internal/le/site/home_interop_test.go -- TestTheScenarioSectionIsACountdownStyleCard, TestScenarioAreasRunFromMostToFewest, TestEachAreaBoxCarriesItsCountAndCountSparkline, TestNoScenarioSectionTextIsDropped, TestScenarioFamiliesShowAsALegend, TestNoScenarioBoxTakesACompletionColor, TestTheScenarioTotalKeepsTheCountdownGradient, TestTheScenarioSectionIsOneContainer -->
<!-- source: internal/le/site/home_interop_history_test.go -- TestInteropAreasKeepTheHomepageWording -->
<!-- source: internal/le/site/home_evidence_test.go -- TestTheScenarioCardCarriesWhatTheInteropCardHeld, TestTheRFCCardIsACountdownStyleCard, TestTheRFCCardGraphsEachPercentageOncePublished, TestEachTestLayerCardGraphsItsCount, TestTheTestHistoryCountsEachDayOfTheQuarter, TestATestGraphRunsFromItsLowestDayToItsHighest, TestTheEvidenceCardsAreOneSet -->
<!-- source: internal/le/test/health/inventory_test.go -- TestTheInventoryCollectorCountsByTheExportedRule -->
<!-- source: internal/le/site/home_publication_test.go -- TestHomepageOtherProtocolsStayVisible -->

On 14 November 2026, Thomas changed the hero metric population:

> remove 96 and 500 fro the hero

The three Go line figures remain in the hero; plugin and command counts remain
in the reference cards. `TestHomeProjectMetricsUseSnapshotValues` and
`TestHomeProjectMetricsPreserveNavigationAndRelease` pin that population.

For the opening paragraph, Thomas chose these corrections verbatim:

> pre-installd
>
> is managed -> can be managed
>
> protocol engine -> plugin engine
>
> add your -> develop your own .. in any programming language

After reading the complete revised paragraph, he approved replacement and links:

> cool - now replace make sure all the keyword are links like now

On 15 November 2026, Thomas requested removal of the entire secondary paragraph
beginning "Ze is built on a configuration and protocol engine. It keeps a single
configuration". He replaced "appliance with a read-only operating system" with
"immutable OS", retaining the appliance guide link.

He also specified:

> Find the right page used to be boxed - keep it that way but add a horizontal sep above like above Setup, Secure, etc
>
> remove Safe ways to try Ze before the first release.
>
> move Getting started with Ze.
> before Why Ze
>
> remove Try Ze before the first release.
>
> space is missing before Capabilities and current limitations.

The guide keeps its boxed inner card and the category separator above it.
Getting started precedes the deployment choices. Keep the pre-release notice
and the two nightly download paths. The old release date has been withdrawn.

The approved wording is:

> Ze is built on a configuration and plugin engine, with pre-installed plugins for BGP, OSPF, IS-IS, VPNs, interfaces, DNS, DHCP and other network functions. Its single YANG-defined configuration can be managed through Ze’s own SSH server, CLI, web interface, MCP and APIs. You can develop your own plugins in any programming language and run Ze as a Linux daemon or an immutable OS.

`TestHomeOpeningKeepsLinkedCapabilities` and `TestHomeIntroMergesLinkedRouting`
pin the wording and linked destinations in the rendered opening.
<!-- source: internal/le/site/home_metrics_test.go -- TestHomeProjectMetricsUseSnapshotValues, TestHomeProjectMetricsPreserveNavigationAndRelease, TestHomeOpeningKeepsLinkedCapabilities, TestHomeIntroMergesLinkedRouting -->

The approved design uses logo blue for Ze's identity and a distinct soft
background behind each card's small category badge. Follow the canonical
[card color rules and live palette](style-guide/index.html#sg-category), including the neutral case and
independent status colors. "Decision" is the colored badge; "Reasons to consider
Ze" is a plain heading. Badge text, headings and card bodies use neutral colors.
Do not put a colored background behind the heading. Category selection controls
use the matching tint and neutral text across both themes. The homepage's
deployment cards (netlab/containerlab, native Linux, Docker, and VM/gokrazy)
share the existing daemon blue as an approved section exception; their category
metadata stays unchanged. Card borders, body surfaces and body text stay neutral.
Explicit compact software labels use `concept-software` (blue); evidence,
benchmark and test-layer labels use `concept-evidence` (teal). Category and
concept badges use `--badge-accent-share`: 24% accent in light mode and 18%
in dark mode, mixed into `--panel`, with neutral `--text` lettering.
Apply these classes to the small chip, badge or inline name itself, never to a
heading or card. Software examples include FRR, BIRD, GoBGP, Docker and QEMU;
protocols, deployment modes and commands remain neutral. Evidence color identifies
the type of information, not a successful result. Do not recolor prose by word
matching or assign hues by position, hash or presentation tone.

Generated compact chips and sidebar labels use the complete-name vocabulary in
`internal/le/site/concepts.go` (`compactConcepts` and `compactLabelClass`),
matched without case. This assigns presentation roles only, not support or
evidence claims. Typed dependency and vendor labels emit their roles directly;
authored HTML uses explicit concept classes.

The approved design uses blue for primary actions and links, with restrained
green accents. Ambient blue and green light belongs behind the page, with a
faint grid; content panels and borders stay neutral. The homepage uses the shared section gap between
framed cards. Other pages can use thin rules between sections. Dark
pages use a near-black navy foundation and navy panels. Light pages use a pale foundation
and white panels. Supporting notes and navigation selection use
`--brand-surface`; action and reading links use accessible `--blue`.
Poppins headings and Lato body text share the same hierarchy across the
homepage, guides, catalogs and articles. The floating rounded header, pill
controls and neutral rounded panels are shared components, not homepage-only
styles. Preserve subject badges, status meanings, terminal imagery and all
existing content and controls.

The root element's `data-theme` attribute and `ze-theme` storage key remain the
theme contract. The prepaint bootstrap and deferred script default to dark and
honor a saved light or dark choice. If storage is unavailable, the reader can
still change the theme for the current page. A new design treatment needs
owner approval, followed by the matching style-guide update.

Card producers use `cardCategory` in `internal/le/site/docpage.go` for optional
categories. It shares `pageCategories` and `validateCategory` with page metadata,
returns `meta` when the category is absent, and rejects unknown values. Emit the
result as `cat-<category>` and keep functional filter metadata separate. Take
subject assignments from the existing feature and topic records, not a new
page-specific color map. The design guide owns the palette and assignment rules.
Use `categoryLabel` for category display names: `platform` reads as
"Setup" while its identifier, anchors, classes and color stay
`platform`. Escape the label when rendering HTML.
<!-- source: internal/le/site/docpage.go -- categoryLabel -->

The homepage preserves its useful content and data slots. Its opening keeps
the network OS and immutable-services identity, followed by a short explanation
of the configuration and plugin engine, its pre-installed network functions and
shared configuration through SSH, CLI, web, MCP and APIs.
“Try Ze in your browser” links directly to the lab start card. Keep the
download and memory requirements visible before the visitor starts the VM.
Start, restart and resume open the expanded terminal. The toolbar lets the
visitor restore the compact layout without interrupting the session.
The browser lab links to the Linux quickstart, demos and nightly site.
The nightly card names each Linux architecture and links to its download
card on the published site (`nightlyBaseURL`). The hero holds the live lab
in a 16:10 frame beside the copy on desktop and below it on narrow screens.
The start card measures the terminal assets when the site is built. When the
page loads, it reads the lab image's kernel and compressed filesystem sizes,
the emulator code's size, and Ze's archive and lab configs sizes from the
nightly site's descriptors, and shows the unpacked sizes of Ze, the base tools
and the two router configs from the same descriptors. Each lab build is
published in a directory of its own, so a rebuild reaches a returning visitor
at new addresses.
The card does not name the Ze version: the guest prints it in the startup
log when it starts Ze. The card's breakdown groups the download by who fetches
it: the browser before Linux boots (the VM image subtotal, with the kernel and
the compressed filesystem under it, and the browser SDK and terminal), then
the guest after it boots (Ze's lab archive and the lab configs). Each group
shows its subtotal, and a total row closes the list. Every size, the unpacked
ones included, is in megabytes to two decimals rounded up, so a file that
holds a byte never reads 0.00 MB; the subtotals and the total add the
displayed amounts.
<!-- source: website/assets/js/router-lab.js -- showSizes, hundredthsMB -->
<!-- source: internal/le/site/homebody.go -- routerLabSizeTemplate -->
Start lab loads the browser SDK and the image of the lab build the nightly
site names and boots Linux in a worker; the guest downloads Ze from the
nightly site, starts the two Ze processes and opens Ze1’s CLI when Ze1 is
ready.
While wget downloads the Ze archive, Lab status shows the bytes written in
Linux against the archive size in the nightly descriptor. If the size is
unavailable or the file grows past it, show the received amount alone.
<!-- source: website/assets/js/router-lab.js -- startTransfer, stopTransfer, startRouters -->
The console selector keeps the startup log available throughout the session.
Linux shell becomes available when Linux boots. Each router’s CLI becomes
available when its daemon reports ready. Choosing any view keeps it selected
through later readiness changes. Switching views preserves each terminal’s
session and scrollback. A visitor who exits a session can select its view to
reconnect while the other sessions keep running.
The heading and a sentence explaining what Start lab opens sit above the
terminal. The tabs below it cover the two instances’ addresses and ports, their BGP session,
received and advertised routes, switching instances, and host access. During boot the guest script
prints the commands it runs and reports readiness for each router. The startup
log shows a green `[ OK ]` for expected Ze messages and an amber `[ WARN ]`
for warnings, errors, and unexpected output. Put the UTC time next, then the
message. Keep command traces and wait updates neutral.
The local ports control pairs the running lab with a loopback Python helper
for native SSH to Ze1 (2200) and Ze2 (2222) and Ze1’s HTTPS web UI (8443).
The browser lab links directly to the BGP dashboard, Linux quickstart and
all demos. Keep these three links in the Markdown mirror too.
The existing recordings and product screenshots share the management panel.
The nightly card follows the lab. The anniversary, project figures and product map follow it.
The primary introduction links the management surfaces and custom-plugin guide.
The former secondary configuration paragraph is removed.
The homepage hero sits on the page's ambient background. Its inner panel stays
transparent, while the genuine interface preview uses a neutral rounded frame.
Keep the larger heading, blue emphasis, pill actions and blue capability ticks
from the approved design; none of these changes the opening's content.
<!-- source: internal/le/site/homebody.go -- homeTemplate -->

The introduction identifies Ze as pre-release and links to feature limits
and test coverage. Each catalogue card links to the evidence for its own
declarations, including declarations shared with other cards.
<!-- source: internal/le/site/datapages.go -- featureCardBadges, featuresMirror -->
<!-- source: internal/le/site/homebody.go -- homeTemplate -->

The homepage's Getting started section presents the same two-peer lab as
"By hand" and "With AI". The manual commands remain visible beside the agent
setup commands and a separate prompt. Each manual terminal has its own copy
button. The third terminal checks both received prefixes and explains how
to stop the peers. The AI path uses the installed Ze skill,
checks the established session and both received prefixes, and stops only the
processes the agent started. Both paths use the existing terminal grid, which
stacks on narrow screens. The agent launch and Codex hook-trust instructions
stay inside the AI path. There is no Good starting points block below it.
<!-- source: internal/le/site/homebody.go -- homeTemplate -->

Testing evidence follows the management walkthrough, with no Latest news band. Its
cards describe the behavior checked, with links to the test methods. Counts
represent Go test functions, functional scenarios, fuzz targets, interop
scenarios and a bounded image list, not a passing-run total. The RFC card
separately shows two proven shares of the MUST requirements, of all of them and
of those for what Ze builds, each saying what it counts, and links the RFC
dependency map ("Owner rulings" above).
The management panel’s left column explains how to manage Ze directly through its own SSH service. It has no
self-contained management badge. The four reason cards appear directly below the hero. Product screenshots
link to their full-size files and show their capture source in the toolbar.
The six tabs share one row directly below the media frame under “From connection
to configuration”. The selected tab has a blue underline. Inactive panels are invisible and inert, while
all panels remain visible without JavaScript. The Web configuration tab shows
the verified WebP screenshot of the committed hostname, with its
manifest-derived full-size and transcript links. The CLI editor and CLI
dashboard remain genuine static captures with no player controls burned in.
The current captures use the dev-26.51.50 recordings. The editor shows
`zefs-config.cast` at 62.5 seconds and Peers shows `cli-dashboard.cast` at
23.5 seconds. Check the recording hashes against the demo manifest and
update the toolbar, dimensions and alternative text with each new capture.
Ze demo opens the full terminal recording at `#product-terminal`. Its title
and transcript link sit above the player. The explanation of the migration
and routing tasks and the enlarged preview sit below. SSH opens the
configuration chapter with its edit, review and commit steps above the player
and its playback start and full-screen guidance below.
Routes, Web, CLI editor and Peers show the
four screenshots. The
management guides, transcripts and other demos are linked from the left column. `HeroDemo` in
`internal/le/site/terminaldemo/types.go` selects the homepage recording. The
README uses a short dashboard SVG generated from the website's verified
`cli-dashboard.cast` whenever the website is regenerated. The selector never replaces
that replay or transcript. Screenshots use WebP; terminal playback uses the
captured `.cast` events. The README's SVG animates directly inside GitHub;
encoded video is not used.
The full replay shows a genuine BGP dashboard frame at 32 seconds before
Play, using `data-cast-poster` and the player's recorded-time poster.
The initial preview enlarges the peer table within the existing media frame.
Playing, seeking or stepping through frames removes the enlargement.
Full screen also shows the whole terminal. The preview does not set the
playback start and never autoplays.
The management chapter's `data-cast-start` selects its preview and chapter,
taking precedence over a surrounding preview. Play skips the opening card.
Recheck the preview time when the selected recording changes. Keep the
recording's original provenance; selecting a frame is not a new recording.
<!-- source: website/assets/js/site.js -- initTerminalDemoPlayers -->
<!-- source: internal/le/site/homebody.go -- homeTemplate -->
The category overview derives every feature link from `features.json`, alongside
the existing category counts. The capability section opens with the maturity
record, then compact configuration, command and plugin reference cards. The
command and plugin cards carry the published counts. The explanation of how YANG
and command definitions keep the reference aligned with the documented build
sits beneath those cards. The directory presents every feature in flat category
groups, with four columns on wide screens and three, two or one as space narrows.
A boxed inner guide card links to documentation and the maturity-filtered
catalogue. Its outer category keeps the same top separator as other groups.
Category color stays behind the compact group name; links remain one per line.
<!-- source: internal/le/site/homebody.go -- homeTemplate -->
<!-- source: internal/le/site/home.go -- homeFeatureOverview -->
<!-- source: website/assets/css/30-components.css -- homepage reference and capability rules -->
<!-- source: website/assets/css/60-responsive.css -- homepage capability breakpoints -->
Its management explanation states that Ze runs its own SSH service and CLI,
without relying on a host SSH service or shell.
The management section keeps that explanation, its compact interface map and
both documentation links on the left. The right column reuses the verified
recording selected by `homeManagementDemo`, with its full-session and transcript
links. `homeManagementStart` selects the SSH introduction for the preview. Check that
position against the cast when changing or re-recording the demonstration.
The shared player uses the nearest `data-cast-start` frame as its poster.
If that frame shows a chapter card, Play starts at the next action. It retains all
controls and never autoplays. The columns stack at 960px.
<!-- source: internal/le/site/homebody.go -- homeTemplate -->
<!-- source: internal/le/site/home.go -- homeBody -->
<!-- source: website/assets/js/site.js -- initTerminalDemoPlayers -->

Update reports use the inclusive calendar dates in `covers:` as their
reporting period. Pages, index cards, homepage teasers, feeds and Markdown
mirrors show both dates and the duration: seven days is `1 week`, fourteen
is `2 weeks`, and other spans use days. `data/changes.json` carries
`coverage_start`, `coverage_end`, `duration_days` and `duration` beside the
unchanged start-date `slug`. A missing `covers:` uses the filename; a lone
date covers one day. Ranges require two valid dates in order. The historical
`YYYY-MM-DD HH:MM` form is validated and counted by calendar date.
<!-- source: internal/le/site/changes.go -- changeCoverage, changeDuration, readChangeWeek -->

The homepage's update report cards use the post's optional `home-summary:` front
matter. Write one short summary of at most 108 characters. Without it,
the card uses the introduction's first paragraph. The renderer collapses
whitespace and clips long summaries at a word boundary, with an ellipsis.
The optional `home-points:` holds the points shown under the summary, each as
`category/Subject: sentence`, separated by ` | `. Write six, in plain words. The
category gives each point its color and its icon: Thomas asked for a colorful
section, so here the color fills the point and not only a badge.
The full update page, feed and changelog data keep the complete introduction.
<!-- source: internal/le/site/home.go -- blogTeaserCards, clipSummary -->
<!-- source: internal/le/site/changes.go -- readChangeWeek, changeWeek -->

Guides retain their source heading IDs, prose, examples and demonstrations.
`insertDocTOC` groups the complete body beside its outline after the generated
title block. It verifies that the body starts with that block before splitting;
untitled authored HTML stays whole. The generated title block stays flat: its
first closing `div` marks where the reading layout begins. Articles group the byline with the title, retain their
themed illustration, and place the section outline and related navigation
beside the complete article and key points. Narrow screens return these parts
to document order. The blog index (`/blog/` and `/blog/index.md`) groups
articles into the ordered topic sections declared in `data/blog-topics.json`,
with jump links at the top and newest-first order within each topic. Above the
jump links, a "Latest article" band features the newest dated article with its
illustration, date and topic; that article also keeps its card in its topic
section, so the topic counts and lists stay complete. With no dated article the
band is left out. The RSS
feed (`/blog/feed.xml`) stays newest-first across all dated articles. Each
source post names its topic with `topic:` front matter, and the build refuses
a missing or unknown topic when `data/blog-topics.json` is present. Both outlines use native disclosures, open without scripts;
the shared script initially collapses them on narrow screens and then respects
the reader's choice. Neither layout removes content for readers without scripts.
<!-- source: internal/le/site/markdown.go -- insertDocTOC -->
<!-- source: internal/le/site/doctransform.go -- pageHero -->
<!-- source: internal/le/site/blog.go -- blogArticleBody -->

Navigation is part of the design system. `data/nav.json` owns the top
mega-menu and curated `llms.txt` sections. The build publishes the menu as
`assets/header.html`. The footer carries the copyright line, the license and
legal notice links, and the page publication stamp. Asset
URLs carry no version query, so an asset edit does not rewrite every page.

The right page menu comes from `data/page-links.json`. For a feature with a
primary guide, `data/features.json` supplies that guide's sidebar and the
corresponding links in its Markdown mirror. Keep each procedure in the guide.
Link to it from explanations, the homepage and the catalogue. Give a shared
task one entry in `tasks` and refer to its ID from each card. A guide can
serve several cards when each names a different section. Place each
guide link in its subject area in `guides/index.md` as described in
[feature maturity](../docs/contributing/feature-maturity.md).
<!-- source: internal/le/site/guide_navigation.go -- loadGuideNavigation, guideSidebar, guideMirrorLinks, expandIndex -->
<!-- source: internal/le/site/datapages.go -- resolveTasks, checkCoverage -->

Every factual claim must have evidence. A claim about a feature, protocol, lab,
benchmark, command, dependency, plugin, quality gate, or comparison must trace
to a source file, Markdown source, JSON data file, script, generated binary
output, or external reference. If a claim cannot be traced, do not publish it.

A page that describes what Ze does carries source links beside its claims, in
Markdown and in HTML alike: `<!-- source: <path> -- Sym1, Sym2 -->`, with the
path written from the repository root and each symbol declared in that file.
`./le doc index check` refuses a link whose file or symbol does not exist. It
judges every page under `website/` except this file, `changes/`, `blog/`,
`talks/` and `assets/`.

The links are for the maintainers, so the published HTML holds none of them, and
neither does the `index.md` of a page authored in HTML. The `index.md` of a page
written in Markdown keeps them, unless the page holds block HTML. Put no source
link in a talk deck: a deck is published exactly as written, comments included.
<!-- source: internal/le/site/doctransform.go -- stripSourceComments -->
<!-- source: internal/le/site/authored.go -- publishAuthoredPage, publishFrozenDeck -->
<!-- source: internal/le/site/docs.go -- renderSource -->
<!-- source: internal/le/doc/index/website.go -- IsWebsitePage -->

Prefer generated data over hand-maintained prose or tables. Lists and facts
should come from Markdown or structured data: `data/*.json`, `../docs/*.md`,
`go.mod`, registry extraction, YANG extraction, git history, or session `ze`
output. Extend a renderer or extractor before you hardcode a catalog in HTML.

Every published page needs an AI-readable `index.md` sibling generated from
the same Markdown or structured data as the HTML. `llms.txt` links the Markdown
page first and includes the human web URL.

`llms-full.txt` is the same curation with the bodies inlined: every published
page's Markdown mirror, each preceded by its title and its canonical URL. The
frozen talk decks are left out, because a deck publishes no mirror.

Every section opens with `## Section: <name>` and every page with
`### Page: <title>` followed by its URL. A page body carries headings of its
own, and those two prefixes are what tells the file's structure apart from the
pages it holds.

Its ORDER is a contract stated in `internal/le/site/llmsfull.go`, in
`llmsFullReadingOrder`. What Ze is and why it is worth evaluating comes first,
how to use it comes second. `data/nav.json` supplies each section's membership
and the order WITHIN a section, and supplies neither the section order nor what
a section is for: a menu is ordered for a menu. The build refuses four things by
name -- a page in no section, a page in two, a declared section no page fills,
and a menu whose dropdown order runs a usage section before an evaluation one.

The last section of `llms-full.txt` REFERENCES the Ze wiki: one title, one
public URL and one summary for each page, and no page body. The wiki follows
`docs/`, which is its source (`ai/rules/documentation.md`), and is synced with
each update report. The reference is read from the committed `data/wiki.json`,
so the build never opens a wiki checkout and a machine without the sibling
directory writes the same artifact. `./le site wiki update` refreshes that file from a checkout and
`./le site wiki check` reports it stale. Both read the checkout's committed
`HEAD` through git, never its working directory, so an untracked or uncommitted
wiki file cannot change the committed index. The order and the grouping are the
wiki's own `_Sidebar.md`, and a wiki page the sidebar does not list is refused
by name unless `accountedUnlisted` in `internal/le/site/wiki/index.go` already
states why it is out.

Changes to feature cards, audience data, navigation or command equivalents are
made in `data/*.json`, followed by `./le site build`. Command paths still come
from the live CLI catalogue, while vendor mappings remain curated in
`data/command-equivalents.json`.

### Plugin catalog

`reference/plugins/` is generated from plugin registrations. Plugin cards,
dependencies and detail pages remain generated outputs. Changes to registry
facts are published with `./le site build`.

The catalog renderer creates `reference/plugins/index.html`, its `index.md`
mirror, and one local `reference/plugins/<plugin>/` detail page
per registry entry. Card clicks must stay on the site. If the page needs a new
machine fact, extend the extractor or registry data instead of adding a
hardcoded list to the renderer.

## Presentation tooling

Published decks live at `talks/<slug>/`. `./le site talk talk <slug>`
refreshes a deck's statistics and activity page, then writes
`<deck>-inlined.html`. Use `./le site talk talk <slug> bundle-only` when
only the standalone bundle should change. The lower-level
`./le site bundle input <deck.html>` and `./le site activity output <file> days
<count>` actions remain available for one-off artifacts.

The activity page is one standalone document that carries its own stylesheet
inside it, because a deck embeds it as an iframe where no link to the site's
assets resolves. It shares the commit calendar's drawing with
`/project/activity/`: the same grid, the same cards and the same Added
Lines/Commits switch, with the working tree's Go composition beside it. Its
measurement is its own (`MeasureActivity`): code files by extension, vendor
directories left out by glob, git's rename pairing, and the full year back from
its pinned day. Its cells and tooltip carry no deleted lines, so a deck renders
the bytes it always rendered. Only the published page has the
repository size view, which it reads from the committed size history. The two
present the calendar differently: the published page follows the site's theme, is full size, and opens on a
hero, while the deck embed is dark and sized in viewport units so the whole
widget fits one slide. The two stylesheets are separate files, and neither
rendering reads the other's rules. `today <date>` pins the window, so a
published deck keeps the year it was presented with.

The published calendar uses a sequential teal-green scale in each theme.
Zero activity uses `--line`; borders use `--line-strong`. Its panels and text
use the shared theme surfaces so low activity remains visible in dark mode.
<!-- source: internal/le/site/activitystyle.go -- activityStyle -->

The published page has two views, behind the Repository size and Commit
calendar tabs above them. It opens on the size view. Without JavaScript the tabs
stay hidden and both views show, the size view first.

The size view reads `data/repo-history.json`, the committed size history. Its
headline is the newest recorded day's total lines and that day's date, followed
by one figure for each section the file lists and a sentence on what the
figures count. One chart draws each
section's lines over every recorded day, in a color taken from the section's
place in the file and named in a legend whose buttons add or remove the section.
The same chart draws a dashed total line, each day's sum of the sections the
legend shows, and its scale covers that sum. The legend names the line "Sum of
the sections shown" without making it a button. The readout's "All sections"
row stays the sum of every section, so the line and the row agree whenever
every section is shown.
A second chart draws the lines the selected sections gained, above the axis, and
lost, below it, on each day. Both scales come from every recorded day, so an
earlier peak stays inside the chart. Both charts plot their days over the same
span, and the slider under them is exactly as long as that time line: its track
starts at the first recorded day and ends at the last, so its handle always
stands on the charts' cursor line. A day is chosen with the pointer, the arrow,
Home and End keys, or the slider, and the readout lists each section's lines,
gained and lost lines for that day. The readout's table keeps one size: every
section of the file has a row whichever sections the legend draws, and its
columns are fixed, so neither the day nor the selection moves it. It carries no
Columns control. When the file cannot be read, the readout says so and the
figures of the last build stand.

The calendar view opens with its own "Commit calendar" heading, so a reader
without JavaScript, who sees both views one after the other, finds the second
titled. It keeps the four summary cards and the Added Lines/Commits
switch, which show only with it, and opens on Commits.

The page's calendar measures a different population from the deck's
(`MeasureCommittedActivity`). It counts every committed file outside the
third-party trees `ThirdPartyPath` names (`vendor/`, `third_party/`,
`website/assets/vendor/`): code, tests, documentation, plans, the RFC corpus
and the rest, which are the size view's sections other than its two third-party
ones. It reads both numstat columns of one `git log` pass, so added and deleted
lines follow the same rules, and counts the third-party trees' lines in the same
pass apart from them, for the cumulative curve's all-files line. Lines include comments and blank lines. A change
in which either version of a file is binary counts no lines. A rename counts as
the old path's lines deleted and the new path's added (`--no-renames`). A merge
commit counts as a commit, and the lines it changes itself are not counted.
Each commit falls on the UTC day of its author time. The window opens on the
first day of a month: the first month start on or after the day a year back,
or the first day of the first commit's month when that is later. "Days shown"
counts the days from there to the build day.

The first card counts the lines added in the window. The note under the cards
states that population, then the lines the window's commits added and deleted
and their net change. When the window reaches back to the first commit, the
note adds that the net change is the number of lines these files hold at the
newest commit the calendar reads. That is the size view's figure for the same
files on the same commit, apart from the lines of a file that turned between
text and binary and any lines a merge changed itself. Each square's color still follows the lines that day added, so a day that rewrote as
much as it removed does not read as idle. Each square's tooltip and accessible
name state the lines added and deleted. The date range sits to the left of the
calendar's Less/More legend. After the calendar comes the Go composition of the newest recorded day
in the size history: the lines of all Go, third-party included, summed over
every section the file splits into Go lines, then first-party Go, production,
tests and third-party Go, each with files, lines, code, blank and comment
lines, and the module count. It does not read the working tree. Under it, the
cumulative curve follows the switch. Under Added Lines it sums the net lines
the calendar cells carry, added minus deleted, so it falls on a day whose
commits deleted more lines than they added and can fall below zero. A second,
dashed line draws the same net over every committed file, the third-party trees
included, from the third-party added and deleted lines each cell also carries
(`data-third-party-added`, `data-third-party-deleted`, counted in the same
numstat pass). A legend shown only under Added Lines names the two lines,
"Without third-party" and "All files", and the scale covers both. Its readout
and slider then show the net beside the added and deleted lines it is made of
and the all-files figure. The cards, each square's color and its tooltip still
count first-party lines only. Over the whole history the all-files line ends
near the size view's total for the same commit, apart from the lines of a file
that turned between text and binary and commits newer than the size history's
last recorded day.
Under Commits it sums their commits and draws one line. Both count from the first day of the
window. It has no heading: its sentence, readout and slider say which of the
two it shows, and the selected date stays when the switch changes. Its slider
spans the curve's time line the way the size view's does.

The three charts share one vertical axis rule (`activityAxisTicks`). The axis
helps the eye judge size in units of ten, and the readouts carry the exact
figures. Its step is the power of ten below the range. The step is doubled when
that would draw more than eleven lines and halved when it would draw fewer than
three, but it never goes below one, so commit counts stay whole. The lines run
from the step at or below the smallest value to the step at or above the
largest, and zero is always one of them. When an axis has values on both sides
of zero, the zero line is drawn as the baseline. An axis of five lines or fewer,
with a step of ten or more, gets an unlabeled dashed line halfway between each
pair. Labels are compact (`activityAxisLabel`): every tick on an axis takes the
unit its largest tick sets, M from a million and K from ten thousand, and the
figure is written in full below that. No data value is printed on the axis.

Every size figure on the page, the Go composition's included, is a
`data-ze-history` marker that the build fills and the page script refills from
the published file. The homepage countdown and scenario card use the same
marker, extended, for the history files the build derives, and `site.js`
fills those (`docs/architecture/site-facts.md`, "One published copy of each
value"). The deck embed retains its calendar.
<!-- source: internal/le/site/activitygrowth.go -- activitySizeHTML, activityHistoryGoPanelHTML, activityCumulativeCurveHTML, activityGrowthScript -->
<!-- source: internal/le/site/activitygrowthstyle.go -- activityGrowthStyle -->
<!-- source: internal/le/site/activity.go -- activityPageBody, activityCalendarViewHTML, activityCalendarNoteHTML, activityScriptHTML -->
<!-- source: internal/le/repo/rewrite/activitymeasure.go -- MeasureCommittedActivity, activityWindowStart, measureCells -->
<!-- source: internal/le/repo/rewrite/activity.go -- collectActivity, isActivitySourcePath -->
<!-- source: internal/le/repo/rewrite/activitynumstat.go -- numstatLines -->
<!-- source: internal/le/site/history/measure.go -- countBlob, dayRecord -->

## Adding a new presentation

1. Create a new directory under `talks/`.
2. Add `index.html` and, when used by the deck, `slides.md`.
3. Add frozen images under `screenshots/`.
4. Run `./le site talk talk <slug>`.

## Updating presentations

`./le site talk talk <slug>` replaces each former per-talk update
script. It refreshes live slide statistics and embedded activity when the deck
uses them, then regenerates the standalone bundle.

## Update Report Checklist

Trigger: a new `changes/posts/<start-date>.md` lands (the Discord
`ze-news` update -- this is the development changelog source; the `blog/` section
is now for occasional editorial articles, not the update report). Work through
this before considering the update done. Complete the Milestones review during
research, before presenting the post for approval. A draft-only request includes
proposed milestone entries and leaves site data and generation unchanged.

The starting material is `changes/fragments/`: one file per change, written by
the agent that closed a spec or fixed a defect operators see
(`changes/fragments/README.md`). A fragment is a claim, never evidence, so
every claim used in the post is verified at its producer first
(`ai/skills/ze-update-report.md`, Phase 1). The site does not publish
fragments: the changes pages are built from `changes/posts/` alone, and the
build trims `changes/fragments/` from the artifact it deploys.
<!-- source: internal/le/site/changes.go -- changesSourceDirectory -->
<!-- source: internal/le/site/paths.go -- sourceOnlyDirectories -->

0. **Tag the week.** Give the new post a `tags:` front-matter line (comma-
   separated) drawn from `data/topics.json`: one atomic tag per protocol or
   subsystem the week actually touched (`BGP`, `IS-IS`, `L2TP`, `Web UI`,
   ...), plus `Under the Hood` / `Quality Improvement` for refactors and
   fixes, and the `meta` family (`Presentation: <venue>`, `IETF Draft: <name>`,
   `Interop`) for non-subsystem work. The category is the broad area (it picks
   the chip color), so the tag is always the specific thing -- `Routing` is
   never a tag. `./le site build` fails on a tag absent from `data/topics.json`; if
   the week did something genuinely new, add the tag to the vocabulary (with
   its category) rather than forcing a near-miss.
   Update RFC counts are historical at publication. Keep
   `ze-stat-snapshot: true` in front matter, never in a body HTML comment.

   **Summarize for the homepage.** Add `home-summary:` using the
   [homepage card contract](#site-design-and-content-rules). Keep the full introduction
   and its qualifications in the body.

   **Pin release evidence before drafting.** Resolve `HEAD` once to a full
   commit ID and use its first-parent history for both reporting boundaries.
   Use the prior post's `release-to` as the next start when available. Otherwise
   resolve the commit at the start of `covers:` in UTC. Resolve the end at the
   end of the final covered day on that same pinned history. A missing boundary
   is an error. Obtain the missing history rather than substitute zero or HEAD.
   An owner-authorized in-progress update states its cutoff explicitly.
   Run `./le spec roadmap compare from <full-sha> to <full-sha>` and save both
   full commit IDs as `release-from:` and `release-to:` scalar front matter.
   Read both endpoints' declared categories, states, and diagnostics.

   **Keep progress claims bounded.** The report compares endpoints, so it
   cannot show items added and removed wholly between them. Explain additions,
   removals, bucket moves, and status changes separately. Verify implementation
   at its source before calling any removed item delivered. Use a short
   release-progress paragraph and the [public roadmap](https://ze-software.net/project/roadmap/)
   link, with the phrase `release work items`. Keep planned capabilities and
   workflow jargon out of the Discord body.

   **Approve fixed prose.** Save the facts in this post's body before the
   dry run and show its exact messages for approval. Website news and Discord
   consume that same body. Do not add live count tokens, recollect on send,
   change transport, or send without approval. Preserve the RFC section,
   message budget, archive, and resume behavior.

1. **Check Features for drift.** Did the week ship something with no card
   yet? Add or edit its entry in `data/features.json`, naming the
   `features/*.md` declarations it describes. A card moves into the first-release
   `core` section when every declaration it names is `complete` and either
   `supported` or `stub-backed` (where no live external peer is available), so a
   level change is made in the declaration, never in the card
   (`docs/contributing/feature-maturity.md`); `./le feature report`
   lists each declaration's level and what the next level lacks. The intro paragraph's
   count is computed from the data at render time, nothing to hand-update.
2. **Review Milestones independently.** Read `data/milestones.json`, the report
   linked by its newest entry, and every later report through this update.
   Review each report's full `covers:` range and pinned revisions, including
   ranges that cross months. Feature cards needing no changes does not skip
   this review.

   Identify each whole protocol or subsystem's first appearance and verify it
   at the producing source in the report's revision range. Keep one entry per
   capability class in the data. Routine fixes and improvements to existing
   capabilities do not earn another entry, and a month with no landmark needs
   no new milestone data.
   During the authorized site update, add each missing landmark to
   `data/milestones.json`. Use the source report's `covers:` start for `date`
   and `blog`, so the entry links to its report under `changes/`.

   Present one main card per month, newest months first. Use a compact
   Milestones header and a two-column desktop grid that becomes one column
   on mobile. Put related navigation below the timeline. Each card's short
   Key Points use the milestone titles. Put the month's report links at the
   bottom of that card. Derive those links from `changes/posts/`, including
   every report whose `covers:` start falls in the month. Show each report
   link once and keep this list generated.

   Report the added titles and linked report dates outside the public post.
   If none qualifies, state that result and its reason. After generation,
   inspect `../gh-pages/project/milestones/index.html` and `index.md` for the
   monthly grouping, newest-first order, Key Points, categories and complete
   report links. Also inspect the HTML's compact header, responsive grid and
   related navigation below the timeline. A build or site check without this
   review leaves website work pending.
3. **Check Compare for drift.** Did the week close a gap or change a
   finding? Update the affected record in `data/comparisons/` and the
   explanation in `compare/` ("Comparison pages"). Check the technical notes in
   `../docs/comparison.md` and update their `Last updated:` date if they
   change. The landing page in `compare/comparison.md` links the downloads.
4. **Check Labs for drift.** Did the week add new interop/QEMU evidence
   substantial enough for its own lab page (see `labs/bgp-interop/` as the
   template)? A new lab also needs an entry in `data/nav.json`'s Labs
   dropdown.
5. **Check Performance for drift.** Did `../docs/performance.md` get a
   fresh benchmark run this week? If so, update the headline stat-row on
   `performance/index.html` (Convergence/Throughput/Withdrawal) to match.
6. **Refresh recorded statistics, then run `./le site build`.** Before a
   publication build, run `./le site facts update`, `./le site history update`,
   and `./le site rfc-data` (regardless of each recording's age), then run
   `./le site build`. It regenerates the website artifact, including native
   page surfaces, assets, presentation activity, and standalone talk bundles,
   staging the result in `../gh-pages` and removing source-only inputs before
   returning.
7. **Check and verify the artifact before calling it done.** Run
   `./le site check` to verify the deployment boundary and Markdown mirrors in
   `../gh-pages`. Confirm `project/changes/<covers-start>/index.html`,
   `project/changes/index.html`, `project/changes/feed.xml`, homepage
   `Latest updates` cards (`home-summary:` and `homeTeasers` in
   `internal/le/site/home.go`), and the Milestones page and mirror.
8. **Never edit `talks/<slug>/` content** as part of this checklist. Those decks
   are historic snapshots frozen at the time they were given.
