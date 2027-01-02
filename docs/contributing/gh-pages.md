# GitHub Pages and Presentations

Website sources live under `website/` on the main branch.
All `../gh-pages` content MUST be generated from this repository.
`./le site build` writes the publishable artifact to `../gh-pages` and removes
old source-only files there. It reuses matching demo artifacts. Run
`./le site terminal-demo render all` first to force new demo artifacts.
`./le site terminal-demo render name <demo-id>` re-records one demo while you work on
its tape, and publishes it beside the artifacts it did not record. The ids are in
`demos/terminal/manifest.json`.

A demo the manifest lists that has no recording does not stop the build. Its
page is published with "Recording not yet available." where the player would
be, the Markdown mirror says the same, and the build prints one warning line
naming the demo, its page and the `render name <demo-id>` command that records
it. `./le site check` judges that page like any other. Media that no longer
matches its artifact manifest is still refused.
<!-- source: internal/le/site/demo.go -- (*demoCatalog).expand, (*demoCatalog).warnUnrecorded, renderUnrecordedDemoHTML -->

A recording lives in the ARTIFACT tree, at `../gh-pages/assets/demos`. A render
writes it there, and a build reads it from there for the `?v=` digest it stamps
into every page that replays a demo. So one directory answers what the site
serves and what the pages name. A build that rewrites the artifact keeps the
media, because it lays the last published artifact down before any page is
rendered. `TERMINAL_DEMO_OUTPUT` moves a render to another root.
The last published artifact is the `gh-pages` checkout beside the MAIN
checkout, which Git names through `git rev-parse --git-common-dir`. A build run
from a linked worktree, such as the verify worktree under `tmp/verify-worktree`,
reads that tree to seed itself and never writes into it: its default output
stays beside the worktree.
<!-- source: internal/le/site/build.go -- lastPublished, mainCheckout -->
<!-- source: internal/le/site/demo.go -- (*demoCatalog).assetRoot -->
<!-- source: internal/le/site/terminaldemo/actions.go -- renderEngine -->

The render action and site build retire recordings whose IDs no longer exist
in the source manifest. They remove only media paths declared by those IDs in
the previous artifact manifest, then remove those entries. A retired path must
be the ID's own `.cast`, `.txt`, `.webm` or `.webp` file. Ownership checks
normalize current asset paths before comparison. Unsafe, missing or
symlink-aliased current assets stop retirement before any deletion, as does
shared ownership. Unlisted media and current recordings remain untouched.
The site build does this after seeding its output, before a page reads the media.
<!-- source: internal/le/site/terminaldemo/retire.go -- Engine.RetireDeleted, Engine.retireDeletedAssets -->
<!-- source: internal/le/site/terminaldemo/render.go -- Engine.renderSelected -->
<!-- source: internal/le/site/build.go -- Build -->

A recording runs in a container this repository builds and publishes to no
registry, so build it once per checkout with `./le site terminal-demo build image`.
It reads the image tag from `demos/terminal/manifest.json`, which is the tag the
recorder runs. The build goes through the lab's `interoplab.Docker.Build`, so
it carries the owner labels. This action opts into live build progress: Docker
runs without `-q`, and its stdout and stderr reach the action's output as they
arrive, including the native job log when the action runs under admission.
There is no synthetic heartbeat. A failure carries the last 4096 bytes of
Docker's stderr, or a bounded stdout excerpt if stderr is empty. After a
successful build, the wrapper reads the immutable image ID by inspecting its
unique run-owned tag, never the shared manifest tag. The run-owned tag is
released when the action ends, including a failed or canceled streamed build;
the manifest tag and Docker's build cache stay. Other `Docker.Build` callers
remain quiet unless they opt in. A render reads the image's record through
`Docker.InspectImage` and refuses to start when that image is absent, naming
this action; an inspect the daemon does not answer is reported as that
failure, never as an unbuilt image. The Dockerfile records each peer pin it
was built from as a label (`ze.renderer.frr`, `ze.renderer.keepalived`,
`ze.renderer.keepalived.sha256`), and the render also refuses an image whose
labels differ from the pins the checkout declares now, naming the label, the
current pin and this action. A pin bump leaves the old image under the same
manifest tag, so without that check the recorder would run a peer release the
labs no longer use. Rebuild after a change to the renderer Dockerfile; a
change to either canonical peer pin is refused until you do.
<!-- source: internal/le/site/terminaldemo/render.go -- Engine.BuildImage, Engine.requireRendererImage -->
<!-- source: internal/le/site/terminaldemo/image_pins.go -- rendererPinLabels, Engine.requireRendererPins -->

The renderer takes the FRR release from `interoplab.FRRImage` and installs that
release from FRRouting's signed `trixie` repository, not Debian's older package.
It reads the keepalived version and SHA-256 from
`test/interop/Dockerfile.keepalived`, then builds that verified source on Debian
with LVS disabled and VRRP VMAC enabled, using two compiler jobs. The resolved
peer build arguments participate in both Docker's cache key and recording
freshness. Browser and vendored font pins remain independent of these peers.

Before that, a render, like the renderer's `validate` mode, checks the Docker
daemon's kernel with the demo `ze`, and
refuses a kernel that lacks any feature Ze enrolls, naming each one: a demo
recorded there would show a host fact as product behavior. A render whose
selected demos all declare the platform `portable` in the manifest uses no
such feature and skips this check, so it records on any kernel. The check is the
one every Docker run that runs Ze makes, described in
`docs/architecture/testing/interop.md`, "The Docker host kernel check".
<!-- source: internal/le/site/terminaldemo/render.go -- Engine.preflightContainers, needsKernelCheck, Engine.checkKernel -->

`./le site terminal-demo build binaries` cross-builds the programs the
container runs into `tmp/terminal-demos/bin`: `ze`, `ze-demo`, and a linux
`le`. The `le` build takes the recipe the perf sender container uses: the
`ze_le` tag plus every daemon feature tag, `GOOS=linux`, `CGO_ENABLED=0`, and
the renderer's architecture. The file MUST be named `le`, because `cmd/ze`
selects its personality from its file name. The container records a tape with
`le site terminal-demo pty --tape <file>`. That action hands its words to the
PTY recorder, so `./le site terminal-demo pty --help` prints the recorder's own
options.

Command-mode waits match freshly painted terminal rows, including cursor edits
to text painted by an earlier command. Unchanged success text left on screen
does not satisfy a later command's wait. Command and tape driving share the
terminal grid, which retains incomplete control sequences across PTY reads.
<!-- source: internal/le/site/terminaldemo/pty.go -- driveCommands -->
<!-- source: internal/le/site/terminaldemo/screen.go -- terminalScreen -->

The `ze-demo` runtime links the product composition root and uses the same
feature tags as the staged `ze`. Its configuration checks therefore load the
actual registered schemas, rather than parsing against only the foundation
modules linked by the fixture harness itself.
<!-- source: internal/le/linuxle/linuxle.go -- Argv -->
<!-- source: internal/le/site/terminaldemo/actions.go -- recorderBuildCommand -->
<!-- source: demos/terminal/cmd/ze-demo/main.go -- product schema composition -->
<!-- source: internal/le/site/terminaldemo/entrypoint.go -- recorderCommand -->
<!-- source: internal/le/site/terminaldemo/pty.go -- RunPTY -->

Each demo's lab and its output check are one scenario, registered under the
id that the manifest's `validate` field names. A tape starts, drives and stops
its lab with `ze-demo run <id> <action>`, and `ze-demo validate <id>` checks
the output with that scenario's validator. A new demo registers its scenario from
an `init()` in a `register_*.go` file in `internal/le/site/terminaldemo/` and
edits no central switch or map. The validator is required, so no recording
ships without a check of what it shows. A demo whose tape starts no lab
registers a validator and no runner. A tape that names an unregistered id, or a
manifest demo with no scenario, fails the package's unit test.
<!-- source: internal/le/site/terminaldemo/registry.go -- scenarioRegistry -->
<!-- source: internal/le/site/terminaldemo/register_scenarios.go -- init -->
<!-- source: internal/le/site/terminaldemo/registry_test.go -- TestEveryManifestDemoHasARegisteredScenario -->

Live topics use `registerLiveTopic` in that same registry. Each registration
names its configuration fragment, a declaration of what its live commit adds,
one live check and a read-only readiness callback. The declaration refuses a
configuration that already holds the topic's containers or bindings. The base
guard runs the declaration of every registered topic, and a topic runs its own
before its commit, so a new topic is guarded without an edit to the guard, and
a topic registered with no declaration fails at start.
The standalone validator owns prepare, start and stop. The continuous
validator reads chapter order from `showcase/demo.tape` and calls those same
checks against one daemon, checking its PID between chapters. Each check proves
absence before its commit, the failure diagnostic and recovery.
<!-- source: internal/le/site/terminaldemo/register_topics.go -- registerLiveTopic -->
<!-- source: internal/le/site/terminaldemo/topic_absence.go -- topicContainersAbsent, topicBFDAbsent, topicVRRPAbsent -->
<!-- source: internal/le/site/terminaldemo/validate_topics.go -- validateLiveTopic, requireLiveTopicsAbsent, requireLiveTopicAbsent -->
<!-- source: internal/le/site/terminaldemo/validate_showcase_topics.go -- showcaseTopicOrder, validateShowcase -->

`loadShowcaseSections` loads every section into one actual SSH candidate and
commits it once. It never imports an offline configuration into a running
store. The tapes use the same section files and `configure.tape`/`show.tape`
fragments for standalone and continuous recordings. Hidden `await` actions
observe real state before visible proof commands; they neither configure a
feature nor replace a failed proof.
<!-- source: internal/le/site/terminaldemo/validate_topics.go -- loadShowcaseSections -->
<!-- source: internal/le/site/terminaldemo/register_topics.go -- registerLiveTopic -->
<!-- source: demos/terminal/showcase/demo.tape -- shared topic fragments -->

Common lab preparation copies only the authored topic `.conf` sections into
the lab's configuration directory under `topics/<topic>/`. SSH file loads
name those relative paths, so they use the daemon's normal configuration-file
boundary. The authored sections remain under `demos/terminal/topics/`, where
the configuration corpus validates them in their tape order. These staged
inputs belong to the lab's current state; the next preparation replaces that
state and its copies together.
<!-- source: internal/le/site/terminaldemo/showcase_topic_inputs.go -- stageShowcaseTopicInputs -->


A lab's `ze.conf` is appended to the config that `ze init` wrote, which already
holds the SSH listener as `server local` on `127.0.0.1:2222`. A lab config that
states that listener names it `server local` too. Another name adds a second SSH
server on the same endpoint, and the daemon refuses the config as a listener
conflict.
<!-- source: internal/le/site/terminaldemo/scenarios.go -- importScenarioConfig -->
<!-- source: internal/plugins/init/main.go -- writeSSHListener -->

The topic recordings share one lab, the `showcase-lab` scenario. It starts the
shown Ze in the container's root network namespace with
`demos/terminal/showcase-lab/ze.conf`. That base config contains interfaces and
BGP peers and a loopback-only Prometheus exporter for diagnostic queries, but no
topic configuration or topic plugin bindings. Baseline BGP
plumbing attaches `bgp-adj-rib-in` to each peer with an UPDATE send grant for its
initial replay. Transit also attaches `bgp-rib`, receiving update, state and
refresh events and sending updates for Route Refresh catch-up.
The base guard admits this plumbing but rejects topic bindings.
FRR runs bgpd, bfdd and ospfd under one zebra. An RTR cache, IRR server and transit peer serve
the routing chapters. `announce` starts or restarts the customer peer so it
announces its routes after the IRR filter commit.
Its OPEN declares a distinct BGP identifier from transit's: these fixtures
represent separate speakers in the same AS, not parallel sessions to one speaker.
<!-- source: demos/terminal/showcase-lab/customer.msg -- explicit customer identifier -->
<!-- source: internal/le/site/terminaldemo/scenarios_showcase.go -- showcaseLabFixtures, showcaseCustomer -->
<!-- source: demos/terminal/showcase-lab/ze.conf -- base interfaces and BGP peers -->
<!-- source: internal/le/site/terminaldemo/validate_showcase.go -- requireShowcaseBase, requireShowcaseBaseTree -->

The hidden VPN endpoint is a second Ze in `showcase-vpn`, with its own config
store and real kernel XFRM backend. Each protected host has a separate
namespace. The hidden daemon enters its namespace with `nsenter --net`, not
`ip netns exec`: the latter mounts a fresh `/sys` that hides cgroup2, and the
`application-override deny` guard then cannot attach.
The shown Ze has no VPN, XFRM interface or tunnel route until the
topic's live commit. Both VPN configurations must explicitly select
`unmatched bypass`, so unrelated chapters and SSH stay reachable.
<!-- source: internal/le/site/terminaldemo/scenarios_showcase_network.go -- prepareShowcaseVPN, showcaseNetworkCommands -->
<!-- source: demos/terminal/showcase-lab/far-end.conf -- hidden responder and unmatched policy -->

| Link or service | Shown side | Fixture side |
|-----------------|------------|--------------|
| FRR | `frr0`, `172.29.0.1/24` | `showcase-frr`, `172.29.0.2/24`, loopback `10.255.1.2/32` |
| VPN underlay | `vpn0`, `172.30.0.1/30` | `showcase-vpn`, `172.30.0.2/30` |
| Protected networks | `vpn-lan`, `10.78.1.1/24`; host `10.78.1.2` in `showcase-host-left` | `lan0`, `10.78.2.1/24`; host `10.78.2.2` in `showcase-host-right` |
| VRRP LAN | `zeptrk0`, `203.0.113.251/24` | `showcase-vrrp`, `203.0.113.252/24`; keepalived v3, VRID 12, priority 100 |
| Tracked uplink | `zetrk1`, independently controlled dummy link | No peer process |
| Traffic | `traffic0`, `10.77.0.1/24`, HTTP port 8080 | `traffic-peer`, `10.77.0.2/24` |
<!-- source: internal/le/site/terminaldemo/scenarios_showcase_network.go -- showcaseNetworkCommands, showcaseTrafficFixture -->
<!-- source: demos/terminal/showcase-lab/keepalived.conf -- VRRP companion -->

Use `ze-demo run showcase-lab control <fixture> <action>` for scripted failures
and recovery. Controls belong to their fixture, not a central feature switch.
They never stop the shown Ze.

| Fixture | Actions | Effect |
|---------|---------|--------|
| `rtr-cache` | `stop`, `start` | Disconnect or restore the RTR service |
| `customer` | `reannounce` | Restart its owned BGP speaker and resend routes |
| `frr` | `down`, `up` | Change the `frr0` link state |
| `keepalived` | `stop`, `start` | Stop or restore the companion's advertisements |
| `tracked-uplink` | `down`, `up` | Change the independent `zetrk1` link state |
| `traffic` | `burst`, `stop` | Start bounded ICMP/HTTP senders or stop those senders, leaving the server running |
| `vpn` | `ping` | Send four real probes between the protected hosts |
<!-- source: internal/le/site/terminaldemo/scenarios_showcase_control.go -- controlShowcaseLab -->
<!-- source: internal/le/site/terminaldemo/scenarios_showcase_network.go -- showcaseVPNFixture, showcaseKeepalivedFixture, showcaseTrackedFixture, showcaseTrafficFixture -->

Each fixture declares a port or command-output readiness observation.
Startup refuses a fixture with no observations. The readiness path refuses an
empty target or a command observation without a command; neither can stand in
for a service that was actually observed ready. A command observation matches
its target byte for byte, so the tracked uplink waits for the `LOWER_UP` flag,
which only a link that is up prints. Each observation is tried 300 times,
100 milliseconds apart. A lab command that does not finish within two minutes
(ten for a recorder session) is stopped, the error names it, and the wait that
ran it ends at once.
<!-- source: internal/le/site/terminaldemo/runtime.go -- runCommand, waitForCommandText, awaitCheck, hungCommand, commandDeadline -->
`startFixtures` records its processes before waiting. Selective stop waits for
those processes to exit before restart. The shown daemon has its own `ze.pid`;
topic checks use `showcasePID` and `requireShowcasePID`, not the first aggregate
PID. `ze-demo validate showcase-lab` checks the topic-free base, fixture
controls, named BGP peers and unchanged shown PID inside the renderer container.
It does not replace each topic's live-commit and traffic proof.
<!-- source: internal/le/site/terminaldemo/scenarios_showcase.go -- startFixtures, awaitReadiness -->
<!-- source: internal/le/site/terminaldemo/scenarios_showcase_control.go -- stopShowcaseFixture, showcasePID, requireShowcasePID -->
<!-- source: internal/le/site/terminaldemo/validate_showcase.go -- validateShowcaseLab, requireShowcaseBase -->

A demo's container holds `NET_ADMIN`, `NET_RAW` and `SYS_ADMIN` under Docker's
default seccomp and AppArmor profiles. A demo that needs more sets
`"privileged": true` and MUST state why in `"privileged-reason"`: what it does
that those grants refuse, such as `ip netns add`, whose bind mount the default
AppArmor profile denies. Every mode refuses a privileged demo with no reason,
and a reason on a demo that is not privileged, before any command starts.
<!-- source: internal/le/site/terminaldemo/render.go -- containerCommand -->
<!-- source: internal/le/site/terminaldemo/manifest.go -- privilegeJustified -->

Every demo container runs through the lab Docker wrapper, so it carries the
lab owner labels and a `ze-oneshot-` name. An interrupt (SIGINT or SIGTERM) to
a validate or render action cancels the run, and the wrapper removes the
running container by that name rather than leaving it to record to the end. A
container that runs past one hour is stopped and removed the same way. The
same interrupt to `build image` cancels the `docker build` it runs.
<!-- source: internal/le/site/terminaldemo/render.go -- runDemoContainer, demoContainerTimeout -->
<!-- source: internal/le/site/terminaldemo/actions.go -- signalRooted -->
<!-- source: internal/le/interoplab/docker.go -- Docker.RunOneShot -->

A demo whose only extra need is writing its own network namespace's sysctls
under `/proc/sys/net`, such as `rib-fib`, where `fib-kernel` has the `sysctl`
plugin turn on forwarding, sets `"net-sysctl": true` instead. Its container runs with
`--security-opt systempaths=unconfined` and, on a daemon that applies AppArmor,
under the `ze-lab-net-sysctl` profile the interop labs use, which admits
`/proc/sys` writes under `net/` only. A host that applies AppArmor without that
profile loaded refuses the demo and names the command that loads it. When the
renderer cannot read the host's profile list (it runs as a user without
policy-view privilege), the container starts, and if the daemon then cannot
apply the profile the demo is refused with the same command rather than an
exit code. A renderer on a client that is not Linux, such as a Mac, is never
told to run that command, which loads a profile only on the Linux machine it
runs on: the refusal names the QEMU docker-lab route instead. On a daemon with no AppArmor nothing confines the writes to `net/`,
which is still narrower than `--privileged`. A demo that states both grants is
refused.
<!-- source: internal/le/site/terminaldemo/render.go -- demoGrants, runDemoContainer -->
<!-- source: internal/le/interoplab/apparmor_netsysctl.go -- Docker.NetSysctlSecurityArguments, Docker.NetSysctlUnapplied -->

A tape can `Source` a fragment that lives outside its demo directory, such as a
topic's `demos/terminal/topics/<topic>/configure.tape`, which both the topic
recording and the showcase play. A recording's source and definition digests
cover every tape it sources, nested, and every file beside a fragment outside
its own directory, such as the config snippets the fragment loads. Editing a
fragment therefore marks every recording that plays it stale.
<!-- source: internal/le/site/terminaldemo/manifest.go -- addSourceClosure -->

`Card <demo> <phase>` shows a card from `cards.json` while a program such as
the SSH editor holds the terminal, where `ze-demo card` cannot print. The
recorder writes the card into the cast and nothing into the PTY. Output the
program writes meanwhile is held back. When the card's time is up, the
recorder clears the screen and replays the output written since the program's
last screen erase. The repaint is the same byte stream the screen was drawn
from, so it keeps the colors. When the card should appear, and the rules a tape
must follow, are in `terminal-demos.md`.
<!-- source: internal/le/site/terminaldemo/tapecard.go -- tapeSession.card, castWriter.remember -->

`./le site build output <directory>` builds into another artifact root, and
`./le site check output <directory>` judges that same root. Both default to
`../gh-pages`. The `output` keyword exists for tests and tooling. A page under
review is always generated into the canonical `../gh-pages` checkout beside
main, which the owner serves locally and reviews there, never into a private
scratch directory. To complete approved website changes, run `./le site build`
and `./le site check` against that checkout.
Use the native builder to preserve `.git` and generated media.
<!-- source: internal/le/site/build.go -- Build, snapshotArtifact, seedArtifact, cleanArtifact -->

To see one page while you edit it, render only the producer that writes it:
`./le --name session site build producer <name>`. It re-renders that
producer's pages over the existing full artifact in seconds, from the working
tree. When the existing build record still lists documentation at the site
root or under `/master/`, the first run moves it under `/release/master/` and
updates the links and indexes that find it. On subsequent runs, beyond the
selected pages it only trims source-only paths from the artifact,
rewrites the artifact's ignore file, refreshes the checkout's derived
artifacts and merges the build record under `tmp/site/`. `--name session` builds the session's le from
the working tree, because a plain `./le` is built from committed HEAD and never
sees an uncommitted edit to a producer's code. `./le help site build producer`
lists the producer names from the registry. Edit, run it, look at the page, and
repeat; the tests and the commit come once the owner approves the pages. What
the run keeps and skips, and why, is in `website/AI.md`, "Reviewing a page
while you edit it". A render of the homepage also takes `nightly <url>`, which
points its router lab at a lab build under review ("Review a lab build before
it is published", below).
<!-- source: internal/le/site/buildproducer.go -- buildProducers -->

`./le site check` also refuses a page that shows a value of
`data/site-facts.json` as plain text, outside its `data-ze-stat` or
`data-ze-rfc` element, and lists each one under `plain-figures` with the page,
the figure and the key. Fix it in the page's source: write the value as
`{{ze:<dotted.key>}}` in a hand-written page or a `data/nav.json` description,
or through `factLookup.marked` (`markedFact`) in a producer, reading the value
from the snapshot rather than counting it again. The matching rule is
in `docs/architecture/site-facts.md`, "One published copy of each value".
The check reads every HTML file the site publishes, the shared header
`assets/header.html` included, and skips what the publication receipt skips:
the paths of the artifact's own ignore list (`tmp/`) and the git metadata
(`publicationIgnored`). A review page kept under `tmp/`, such as the fleet
demonstration, is therefore not judged.
<!-- source: internal/le/site/plaintext.go -- checkPlainFigures, plainFiguresOfArtifact -->
<!-- source: internal/le/site/publication.go -- publicationIgnored -->

The check also refuses a published link to a file on this repository's main
branch that git ignores, because no push publishes the file and the link
answers 404; link to a tracked file or name the file without a link.
<!-- source: internal/le/site/ignoredlinks.go -- checkIgnoredLinks, repositoryLinks, ignoredRepositoryPaths -->

The RFC pages that still carry server-written figures would be listed in
`website/data/plain-figure-ratchet.json` (none is: the compliance index moved its figures to `data-ze-rfc` marks), which the check reads from the
sources and never deploys. A listed page is not refused for its figures. When
a listed page no longer shows one, the check lists it under `stale-ratchet`
and fails: delete its entry from the file. Only a page under
`quality/rfc-compliance/` may be listed, so the file is not a way to excuse
any other page.
<!-- source: internal/le/site/plaintext.go -- loadPlainFigureRatchet -->

The release data the site shows (the newest release, and the appliance lab's
ISO size) is read from the committed `website/data/github-releases.json`, and
the build never reaches the network for it. After publishing a release, refresh
the file and commit it with the work that follows:

```
./le site release update
```

The command reads the forge's releases list and rewrites the file. When the
forge cannot be reached it exits non-zero, names the endpoint and the cause,
and leaves the committed file as it was, so retry it later. While the file
states no release, the lab page keeps its fallback text "under 150 MB".
The file's checks and the snapshot keys are in
`docs/architecture/site-facts.md`, "Release data".
<!-- source: internal/le/site/release/actions.go -- update -->

Local regeneration does not authorize a push or deployment. Never push without
owner instruction.

### Review a lab build before it is published

The homepage's router lab loads its emulator, its image and Ze from the
nightly site its start card names. A full build always names the published
one, `https://nightly.ze-software.net/`, which the nightly workflow refreshes
the night after a lab change lands on main. To see a change to the launcher,
the image recipe or the emulator before then, publish the lab build into the
artifact's own ignored `tmp/nightly/`, serve it as a second origin, and render
the homepage pointed at it. Run from the repository root, on the machine that
builds the lab:

```sh
bash third_party/unkernel/build-image.sh tmp/router-lab-review
python3 third_party/unkernel/nightly.py publish-router-lab tmp/router-lab-review ../gh-pages/tmp/nightly
python3 third_party/unkernel/nightly.py carry-forward ze ../gh-pages/tmp/nightly
./le --name session site build producer home nightly https://<host>:8445/
./website/serve-website.sh
```

The image build takes a directory that does not exist yet, so it builds the
runtime too (`third_party/unkernel/README.md`, "Build the image from a fresh
checkout"). The publication step writes `router-lab/` into
`../gh-pages/tmp/nightly/`, and the carry-forward copies the live nightly's
`ze/` beside it, so the guest downloads the published Ze. A review of a Ze
change publishes a local preview bundle instead of the carry-forward
(`third_party/unkernel/README.md`, "Publish the nightly site"); `publish-ze`
strips the lab's copy of the arm64 binary with LLVM's `llvm-strip`, so that
machine needs an `llvm-config` on `PATH` or in `LLVM_CONFIG`. Each step
refuses a site that already holds its project, so a second review starts
from an empty directory: remove `../gh-pages/tmp/nightly` first.

`<host>` is the address you open the site at. `website/serve-website.sh`
serves `../gh-pages` on port 8444 and `../gh-pages/tmp/nightly/` on the next
port, 8445, with the same certificate, and prints both addresses. The second
listener answers with `access-control-allow-origin: *` and no COOP or COEP
header, as the nightly site's host does, so the page imports the SDK, starts
its workers and fetches the image and Ze across origins as a visitor's
browser does. Open `https://<host>:8445/` once and accept its certificate,
then open `https://<host>:8444/` and start the lab. The start card shows the
review build's sizes, and the guest's mapped host name stays
`nightly.ze-software.net`: the page routes it to the review base.
<!-- source: website/serve-website.sh -- the preview server: the site on port 8444, the review nightly on the next port, one certificate -->

The `nightly` word exists only on a producer render of the homepage, and it
names the base for that render only. A full `./le site build` refuses it, and
`./le site build producer <name> nightly <url>` refuses a run that does not
render `home` and a value that is not an absolute `https` address ending in
`/`. A producer render already voids whole-build provenance, so
`./le site record` refuses the artifact. `./le site check` refuses it too,
under `nightly` in its report, with this message:

```
The homepage (index.html) loads its router lab from "https://<host>:8445/", not from the published nightly site https://nightly.ze-software.net/, so this site is not ready to publish
A producer render with the nightly word points the homepage at a lab build under review. Published, every visitor's browser would import the lab's script from that address. A full build names the published nightly site again
fix: ./le site build
```

It refuses a homepage whose start card names no base in the same way, since
a review base would pass unseen. After the review, `./le site build` names the
published nightly site again and the check passes. Nothing under `tmp/` is
published: the artifact's ignore list holds it, and the check and the
publication receipt skip it.
<!-- source: internal/le/site/nightlyreview.go -- keywordNightly, namedReviewNightly, reviewNightlyBase, checkNightlyBase -->
<!-- source: internal/le/site/actions.go -- runBuild, runProducerBuild, checkSiteArtifact -->

### Check configuration examples before publication

Run `./le site check` after page review and a full build. It reads the
marked examples from the rendered pages and talk slides, checks the standalone
slide download matches, and runs `ze config validate -` on each daemon
configuration. The SSH assistant's laptop profiles use the CLI's own
`ai.conf` parser. The report gives the combined number checked.
A refusal names the page and the example's position on it.
Fix the source and rebuild. Both `./le site record` and `./le site check receipt`
repeat the check. Deployment confirmation compares the recorded bytes.

The check builds the Linux distribution from this checkout. Start Docker and
cache the runner image once with `docker pull alpine:3.24.3`. The validator
runs without networking or host mounts. A missing image, failed build, timeout
or incomplete batch stops publication.

The check runs the `docker` command with your environment, so it asks the daemon
that `DOCKER_HOST` or the current Docker context names. When Docker listens on
another socket, name it: `DOCKER_HOST=unix:///path/to/docker.sock ./le site check`.
Pull the image with the same `DOCKER_HOST`. A daemon on another machine works
too, such as `DOCKER_HOST=ssh://user@host`: the check compiles Ze here for that
daemon's architecture and streams it with the examples.
<!-- source: internal/le/interoplab/docker.go -- NewBuildToolDocker -->

Ze validates firewall settings against the kernel that runs Docker. For
example, the firewall guide uses the nftables FIB and socket expressions.
If the host kernel lacks those features, run the check with the project's
Docker lab kernel using `./le test qemu docker-lab lab "site check" timeout 15m`.

Ordinary examples run as UID 65534. Ze requires UID 0 to validate container
settings, so the checker runs those examples in a separate container. Both
batches drop all Linux capabilities and use a read-only root filesystem.
Each gets its own temporary work directory and a private, writable
`/etc/ze/local-ca` for certificate generation. Docker discards them on exit.
<!-- source: internal/le/site/examplevalidator.go -- validateSiteExamples, exampleContainer -->

Use the Markdown fence label `ze` for a complete configuration, including a
sequence of `set` commands. Put editor actions such as `commit now` after
the fence. The check picks up new labelled blocks automatically.
Update the per-page minimum in `requiredSiteExamples` when adding, moving or
removing examples so that losing a label cannot silently reduce coverage.

For every authored page that the documentation producer lists, the check
compares each label's count in the Markdown with the rendered page. The list
covers the pages from `docs/` as well as the guide index, use cases,
comparisons, quality pages and other pages from `website/`. The check also
reports a likely unmarked configuration when the first setting in an unlabelled
fence, a `text` fence or an indented code block starts with a root from Ze's
published YANG tree and opens a brace on that line, or starts with `set` and
a known root. An indented block cannot carry a label, so move the configuration into a
fence. For documentation under `/release/master/`, the check reads the
development copy. A numbered release keeps its own examples.

The comparison also reads every weekly update in `website/changes/posts` and
every article in `website/blog/posts`. It does not read the hand-written HTML
pages. The check still validates their marked examples.
<!-- source: internal/le/site/docs.go -- docsProducerPages -->
<!-- source: internal/le/site/exampleguides.go -- authoredPostPages, guideExampleDifferences, guideExampleLabels, unmarkedConfiguration -->
<!-- source: internal/le/site/version.go -- isReleaseDirectory, versionPath -->

| What the reader sees | Fence label | What Ze receives |
|---|---|---|
| Full configuration or set statements | `ze` | The displayed configuration |
| Container configuration | `ze-container-root` | The displayed configuration, which must include a `set container` command and declare no external programs |
| BGP peer, family or capability excerpt | `ze-peer`, `ze-routing-family`, `ze-routing-capability` | The excerpt inside a minimal BGP configuration |
| Drain settings for BGP, OSPF and IS-IS | `ze-routing-drain` | The settings with a router ID, an OSPF area and an IS-IS network title added |
| External plugin at `/usr/local/bin/my-script` | `ze-bus-script` | The configuration with that path replaced by a program the checker declares |
| Redistribution rules | `ze-routing-redist-bgp`, `ze-routing-redist-bgp-isis` and related labels | The rules with the protocols named by the label configured first |
| Literal set statements inside a shell here-document | `ze-shell` | Only the here-document body |
| MCP quickstart or bootstrap users | `ze-mcp-shell`, `ze-password-shell` | The here-document with temporary values for the named variables |
| Laptop profiles for the SSH assistant | `ze-ai-client` | The profile file as written, parsed without fetching credentials |

The checker never runs a shell tutorial. The context helpers supply
prerequisites and replace specific redacted credentials in memory. They
must preserve the settings being taught. See `siteRoutingInput`,
`siteCredentialInput`, `siteGuideInput` and `siteSecurityInput` for
the supported excerpts. Add a focused test for each new label.
<!-- source: internal/le/site/examplecontext.go -- siteExampleInput, siteHereDocument -->
<!-- source: internal/le/site/exampleshell.go -- siteExpandedExample -->
<!-- source: internal/le/site/examplebgp.go -- siteRoutingInput -->
<!-- source: internal/le/site/examplecredentials.go -- siteCredentialInput -->
<!-- source: internal/le/site/exampleguide.go -- siteGuideInput -->
<!-- source: internal/le/site/examplesecurity.go -- siteSecurityInput -->
<!-- source: internal/component/cli/client/ai_config.go -- ValidateAIConfig, parseAIConfig -->

For `ze-bus-external`, the container supplies a small program at each
documented example path. It only declares the messages the plugin can
send or receive, and the YANG module of a plugin that owns a configuration
section. Ze checks the published settings against that declaration.
The ExaBGP migration examples, in `docs/` and in the wiki, use Ze's own
declaration mode. Their exact commands are listed in `checkSiteBusPrograms`. The
checker refuses unknown external commands. It never runs the reader's
plugin implementation.
<!-- source: internal/le/site/examplebus.go -- checkSiteBusPrograms, siteBusPrograms, writeSiteBusProgram -->
<!-- source: internal/le/site/examplevalidator.go -- writeExampleArchive -->

Use `console` for interactive transcripts. Keep foreign syntax, intentional
failure examples and output distinct from copyable Ze configurations.
Inline settings and prose still need editorial review. Validation checks
configuration acceptance. A working session, tunnel or plugin still needs
its own runtime demonstration.
<!-- source: internal/le/site/examples.go -- checkSiteExamples, requiredSiteExamples -->
<!-- source: internal/le/site/examplevalidator.go -- validateSiteExamples, exampleContainer -->

### Check the wiki's configuration examples

`./le site wiki check` judges the wiki's examples with the same labels,
contexts and container, beside its check of the wiki page index. It reads the
Markdown, because GitHub renders the wiki. Every top-level page counts except
those whose name starts with an underscore.

| Command | Pages it reads |
|---|---|
| `./le site wiki check` | the commit at the wiki checkout's `HEAD` |
| `./le site wiki check working-tree` | the wiki's working directory: edited pages and new pages that git does not ignore |

Run the `working-tree` form before you commit wiki pages. The plain form gives
every machine at one wiki commit the same pages, whatever is unfinished there.
Both forms compare the index with `HEAD`. `wiki <directory>` names a checkout
that is not at `../wiki`.

The check refuses a marked example Ze does not accept, and an unlabelled or
`text` fence or an indented block that looks like a Ze configuration. Each
refusal names the page and the line. It finds the configuration roots by
compiling Ze from this checkout, so it needs no built website.

| Exit code | Meaning |
|---|---|
| 0 | the index is current and Ze accepts every example |
| 1 | the index is stale, or an example is refused |
| 2 | the check could not run: no wiki checkout, no Docker daemon or no runner image |

Give a wiki example the label its `docs/` counterpart carries. Label a YANG
module `yang` and a syntax pattern `template`: neither is a configuration.
<!-- source: internal/le/site/wiki/actions.go -- runCheck, checkWiki -->
<!-- source: internal/le/site/wiki/examples.go -- checkExamples, committedPages, workingPages, RegisterExampleChecker -->
<!-- source: internal/le/site/examplewiki.go -- checkWikiExamples, judgeWikiExamples -->
<!-- source: internal/le/site/examplebatch.go -- exampleBatch -->

### Record and confirm reviewed publication bytes

After the owner approves the pages, complete a full `./le site build` and the
existing `./le site check`. Then run `./le site record source <full-source-sha>`
with the full source commit ID observed by that build. The command retains all
existing artifact checks before it records anything. Its receipt lives under
the source checkout's `tmp/site/`, keyed by the artifact directory, outside
the served website. Recording neither grants approval nor commits or pushes.
<!-- source: internal/le/site/publication_actions.go -- runPublicationRecord, recordPublication -->

A full build records its observed source HEAD, the existing website-source
digest and its scope, the dirty paths, and the final artifact file hashes. The
source digest covers tracked and nonignored untracked files under `website/`;
it does not hash native generator code, command/catalog inputs or RFC caches.
The reviewed artifact bytes are the publication authority, not a claim that
HEAD alone reproduces the site.

The dirty paths (`dirty-paths` in the record and the receipt) are the
`git status` entries of the whole repository, taken when the build starts and
again when it finishes. The record holds every entry seen at either end, so a
path that became dirty, became clean or changed status during the build is
still named. They disclose working-tree inputs rather than proving their
contents: nothing compares them, at the end of the build or in a later check.
Other sessions edit the shared checkout during every build, so a changed dirty
set does not make a build unrecordable.

Two changes during a build do make it unrecordable, and `./le site record`
then refuses with "full-build provenance is unavailable" and the reason: the
source HEAD moved, or the bytes under `website/` changed (the digest differs).
When both happened, both are named. `./le site record` and
`./le site check receipt` compare the same two facts again against the
checkout, and refuse when either moved after the build. `./le site check
deployment` does not: once the artifact is committed, the receipt already
names the source it came from, and the deployment proves only that the
committed and served bytes are the recorded ones. The source checkout is shared,
so its HEAD moves with every other session's commit, and a deployment check that
required it to stand still refused nearly every confirmation. A partial producer
render invalidates whole-build provenance before replacing any page. Missing,
legacy, mixed or raced provenance requires a fresh full build instead of a
guessed source.
<!-- source: internal/le/site/publication.go -- publicationSourceScope, publicationBuildStart, publicationBuildFinish, publicationDirtyUnion, publicationPartial -->
<!-- source: internal/le/site/publication_actions.go -- publicationCurrentSource, checkPublication, checkDeployedPublication -->

The final-byte snapshot opens each path component from its parent directory
descriptor, with symbolic link following disabled. It checks the opened file's
regular-file mode before reading bytes. A replaced leaf or ancestor alias is
refused, including an alias inside the artifact root. A substituted FIFO is
refused without waiting for a writer.
<!-- source: internal/le/site/publication.go -- publicationSnapshot, publicationSnapshotWith -->
<!-- source: internal/le/site/publication_file.go -- publicationOpenFile -->

`./le site check receipt` checks that the observed source identity and reviewed
artifact bytes still match. Commit only the reviewed artifact through the
normal `./le commit` flow, and push only on the owner's instruction. After
Pages reports completion, `./le site check deployment <full-artifact-sha>`
requires that artifact checkout to be clean at the exact commit, with the same
tracked file set as the receipt. An old HEAD with matching but uncommitted
working-tree bytes is refused. Tracked ignored files cannot hide outside the
reviewed file set. The check reads the selected commit's raw blobs, without Git
filters or replacement objects, and compares every file's size and SHA-256 with
the receipt. Index flags cannot hide a difference. Regular file modes 100644
and 100755 are permitted because the receipt identifies served bytes, not the
executable bit; symlinks and gitlinks are refused. Receipt changes are derived
from raw baseline commit bytes, so index flags cannot omit a changed asset.
Each git read of the artifact repository runs under its caller's context and
a five-minute guard against a hung git (`publicationGitBound`), never a budget
a loaded machine exceeds. A read its context stopped says how long git ran,
that the artifact repository is not damaged, and to run the command again when
the machine is less loaded (`publicationStopped`). The site build's reads of
the main repository (`internal/le/repo/objects`) follow the same rule and
answer `objects.ErrStopped`.
<!-- source: internal/le/site/publication.go -- publicationGit, publicationStopped, publicationGitBound -->
<!-- source: internal/le/repo/objects/objects.go -- ErrStopped -->
<!-- source: internal/le/site/actions.go -- runCheck -->
<!-- source: internal/le/site/publication_actions.go -- checkPublication, publicationCommit -->
<!-- source: internal/le/site/publication_tree.go -- publicationCommittedFiles, publicationTreeEntries -->

Deployment confirmation reads the newest `github-pages` deployment and its
newest status; an older success never replaces a newer pending or failed run.
It requires the exact artifact SHA, `gh-pages` ref, successful status and
`https://ze-software.net/` origin, then checks the homepage and changed public
routes/assets against the reviewed file hashes. Deleted public files must
answer 404 or 410. Probes use fixed origins, no redirects, byte limits and a
deadline. Every probe bypasses the CDN cache, so a large republish draws
HTTP 503 from a busy Pages origin: a 429, 502, 503 or 504 answer is retried up to
four times with a doubling delay from one second, and only the last answer is
judged. A failed or incomplete probe is not confirmation. The commands do
not generate the website in CI, start a review server, send messages or perform
an automatic recovery. Recovery uses a new normal commit of an approved prior
artifact.
<!-- source: internal/le/site/publication_deployment.go -- confirmPublication, publicationProbe, publicationProbeFile, publicationGet, publicationTransient -->

Before it builds, `./le site build` warns on stderr, and lists under
`stale-supported` in its report, every feature held at Supported whose recorded
test or interop run is stale. The level stands and the page is unchanged; the
warning says the evidence wants re-recording. `./le site build refresh`
re-records those features through `./le feature run` first, which runs
real tests and can need Docker or a QEMU guest, so it is never the default and
never a prompt. The rule is `feature-maturity.md`, "Recorded runs".
<!-- source: internal/le/site/freshness.go -- freshness -->

See `website/AI.md` for the full reference: structure, tools, and how to add a talk.

## README animation and terminal playback

The homepage introduces project size with three linked figures: Go source lines,
Go test lines and third-party Go lines. The line totals are recorded through
`./le site facts update`; the build reads those committed values and publishes
compact display strings in its facts snapshot. Counts include comments and
blank lines. Source and test counts exclude dependencies; the third-party
counter shows vendored Go lines separately. Activity retains the detailed
inventory. Plugin and CLI counts appear in the generated reference cards.
The hero keeps Why Ze exists and Discord as text links alongside the existing
demo and search paths. Its opening explains the configuration and plugin engine,
pre-installed network functions, shared management model and deployment options,
with links on the technical terms. The primary introduction describes a Linux
daemon or an immutable OS and links the latter to the appliance guide. The
duplicate secondary configuration paragraph is removed. The four reasons to choose Ze sit directly below
the hero, followed by Getting started, Choose how to try Ze, the management
walkthrough and the testing evidence; the release countdown follows the
evidence, directly before the recent development updates. The evidence section states
RFC populations and counting history in one full-width card, scenario counts
by primary protocol in a second, which also holds the bounded list of 13 test
images, and the other test layers, each over a graph of its count per day of
the quarter ("Homepage evidence cards" below). These counts
describe inventory, not current passing runs or individual assertions.
The four trial choices use Run entries in `audience.json`, including success
checks, an optional recommendation and an optional secondary link. Each trial title
accents the platform name. The badge supplies the name unless the entry sets
`title_accent` to a longer phrase in the title. The introductory paragraphs cover
routing, network services and route policy, then explain how to choose which
optional subsystems to compile into the binary. The Who
entries remain as authored inventory but are not rendered on the homepage. The
former audience grid and bottom trial reminder are removed; the hero retains
its release state. The feature directory guide keeps a boxed inner card beneath
the category separator.
<!-- source: internal/le/site/homebody.go -- homeTemplate -->
<!-- source: internal/le/site/home.go -- homeRunCards -->
<!-- source: internal/le/site/facts.go -- factsFromRepositoryFile -->

The repository's size per section on each day of its history is recorded the
same way, in `website/data/repo-history.json`, by `./le site history update`.
Run it before a publication, beside `./le site facts update`: with no keyword
it extends the record from its newest recorded day to `HEAD`. It reads only
committed git objects, so other sessions' uncommitted work never enters it.
`./le site history update all` measures the whole history and replaces the
file, which is owed after the section table or a counting rule changed, or
after the history was rewritten. `from <day>` and `to <day>` re-measure a range
of days and keep every other day's line as it was. Every refusal names the form
that repairs it (`docs/architecture/site-facts.md`, "Size history").
<!-- source: internal/le/site/history/update.go -- planUpdate, planRange -->

The homepage selects the continuous recording through `HeroDemo`. The site
replays its `.cast` terminal events with the vendored asciinema player.
<!-- source: internal/le/site/terminaldemo/types.go -- HeroDemo -->
<!-- source: internal/le/site/home.go -- homeHeroSlots -->

The README plays a short dashboard animation in `docs/demos/cli-dashboard.svg`,
linked to the dashboard's site player. Website builds regenerate the SVG from
the same verified `cli-dashboard.cast` that the site publishes, including when
only selected page producers are rebuilt. It is generated content; change the
recording and rebuild the site instead of editing the SVG. Generation errors
leave the previous SVG intact and fail the build.

Beside it, the README shows the looking glass in trace mode,
`docs/demos/lg-trace.webp`. That picture is not generated: it is a capture of
step 7 of the tour on the `labs/looking-glass-graph/` replay (the trace of
198.18.0.0/24), so retake it by hand when the looking glass interface changes.
<!-- source: internal/le/site/readme_demo.go -- renderReadmeDemo -->
<!-- source: internal/le/site/terminaldemo/readme_svg.go -- Asset.ReadmeSVG -->
<!-- source: README.md -- terminal-demo-hero -->

The homepage terminal shows a genuine recorded frame before playback. Its
`data-cast-poster` selects the BGP dashboard at 32 seconds without changing the
full replay's start. Check that frame against the published cast and transcript
when changing or re-recording the selected demo. The shared player uses
`data-cast-start` to select a chapter and its poster. That setting takes
precedence over a preview-only poster. Play starts at the first action
after the opening card (see “Owner rulings” in `website/AI.md`). Neither player
autoplays, and both retain controls and transcript links.
<!-- source: internal/le/site/homebody.go -- homeTemplate -->
<!-- source: website/assets/js/site.js -- initTerminalDemoPlayers -->
<!-- source: website/assets/js/lab-player.js -- recordingStart -->

The opening preview enlarges the dashboard's upper-left area only while the
player shows its initial play overlay. Full-screen mode shows the whole
terminal. Playing, seeking or stepping a frame removes preview enlargement
for that player; pausing does not restore it. The recording itself is unchanged.
<!-- source: website/assets/js/site.js -- initTerminalDemoPlayers -->
<!-- source: website/assets/css/30-components.css -- data-cast-preview-active -->

The vendored player carries a small `clearPoster` repair: recorded-time posters
retain terminal state when navigation continues with incremental events. Text
posters still clear. Keep the source patch and generation procedure in
`website/assets/vendor/README.md` when updating the player.
<!-- source: website/tools/asciinema-player-poster.patch -- clearPoster -->

Keep a thumbnail's captured source frame and conversion evidence with the
recording's acceptance evidence. Converting an existing PNG frame to lossless
WebP changes its image encoding, not the captured session. It does not constitute
a new recording or new runtime proof.

Browser demonstrations publish a WebP screenshot and their authored transcript.
Validation and recording both execute `test/web/recorded-config-save.wb` through
the native browser runner: real form login, edit, Save, diff review, confirmation
and a fresh readback. Recording alone adds a capture after actual font, finite
animation, render-frame and request settling. The existing Playwright helper
borrows that owned browser's CDP endpoint to write WebP directly; it has no second
configuration workflow and records no video. Rebuild the renderer image after
this runner dependency changes (`agent-browser` is pinned in its Dockerfile).
Terminal demonstrations retain their `.cast` and transcript files. Recordings
remain an explicit manual action, not a site-build step. The authored journey
and browser executor sources participate in the recording's freshness digest.
<!-- source: demos/terminal/web-config/demo.cjs -- captured committed configuration -->
<!-- source: internal/le/site/terminaldemo/manifest.go -- assetExtensions, assetNames -->
<!-- source: internal/le/site/terminaldemo/render.go -- Engine.renderDemo -->
<!-- source: internal/le/site/terminaldemo/web_config.go -- runWebConfigJourney, captureWebConfig -->
<!-- source: internal/component/web/testing/runner.go -- RunWBCaseWithCapture -->

Older tape `Output` directives can still name `.webm`. The native PTY recorder
always replaces that suffix with `.cast` and writes terminal events, not video.
Changing those directives only for their spelling would change recording
definitions without changing their output.
<!-- source: internal/le/site/terminaldemo/pty.go -- recordTape -->

A presentation change does not make an old recording current. Preserve its
recorded source, definition, binary and release identities. The site publisher
opens the media directory `assets/demos` from the site output, so a link at that
directory, at `assets`, or at a media file that leads out of the output is
refused ("path escapes from parent") rather than followed. It acquires media
through that one root, checks size and digest on the retained payload, uses that
same payload for parsing, and publishes it back through the same root, so
nothing is read from or written to a directory outside the output. A site
build's retirement and the renderer's own artifact reads and writes reach the
media the same way (`OpenMediaRoot`); the render actions' operator-chosen output
directory is its own boundary.
Each manifest path must name that demo's canonical kind-specific file, which is
also the filename its player and download URLs serve. A mismatched path is
refused before that payload is acquired or any demo asset is republished.
Replacing a source path or writing its inode after verification cannot change
the bytes the parser or publisher uses. File copies publish file content, never
symlinks; a link that leaves the source root is refused. Each destination file is
replaced through a temporary file only after its bytes are ready, so a failed
replacement keeps its preceding bytes. This is not a multi-file transaction.
The separate `./le site terminal-demo check artifacts` action also checks current
recorder sources and refuses stale recordings. Do not replace those digests to
make a presentation-only change pass.
<!-- source: internal/le/site/demo.go -- demoCatalog.verifyAssets, demoCatalog.verifyAsset, demoCatalog.openMedia -->
<!-- source: internal/le/site/terminaldemo/artifact.go -- OpenMediaRoot, ReadAsset -->
<!-- source: internal/le/site/terminaldemo/render.go -- Engine.checkAll -->
<!-- source: internal/le/site/terminaldemo/manifest.go -- nativeRecorderSources, Engine.verifyAssets -->

The retained-payload guarantee applies to demo media checked against its manifest.
Generic website-source copies use rooted reads and per-file atomic replacement;
they do not create an immutable snapshot of all website inputs. The build's
source digest is a separate change-detection boundary, not proof that concurrent
source writes cannot occur.
<!-- source: internal/le/site/build.go -- sourceDigest, stageSources, copyPath -->

Before seed or source overlay writes begin, every selected destination parent is
checked for symlinks. Aliased parents are refused without replacing earlier
files, including aliases into `.git` or a directory later pruning would remove.
Confined source-file links remain usable as file content.
<!-- source: internal/le/site/copyparents.go -- checkCopyParent, checkTreeCopyParents, openCopyParent -->

Do not generate or publish MP4 or WebM assets for this site. The former large
carrier conversion and GitHub video selection workflow is retired. A
local preview or conversion authorizes no upload, push or deployment.
The site's publication filter excludes these extensions when it seeds previous
assets, removes staged source files and checks the final output.
<!-- source: internal/le/site/paths.go -- isSourceOnly -->
<!-- source: internal/le/site/build.go -- publishable, removeSourceOnly -->

## Looking glass replay

The `labs/looking-glass-graph/` page carries the looking glass itself, replayed
from a recording: its own pages, stylesheet and scripts, answering from the
answers a real `ze` gave. It is the web counterpart of the terminal playback
above, with the same three parts: an action records, the build renders the
recording, and a player script replays it. No video and no screenshot is
involved.

### Record

```
./le site lg-replay record [binary <path-to-ze>] [output <json-file>] [port <port>] [trial]
```

The recorder refuses a checkout that holds uncommitted changes, before it
starts anything: the file names the checkout's commit as the code that
answered, and with uncommitted changes that commit did not. To publish, commit
first, then record.

`trial` records the tree as it is, so you can look at the replay locally after
a change to the looking glass, without a commit:

```
./le site lg-replay record trial binary <path-to-ze>
./le --name session site build producer lg-replay producer authored
```

The file then says `"tree-dirty": true`. The build renders it with a notice
that it is a trial, and `./le site check` refuses to publish a site that
carries it ("Publish" below). The recorder's refusal and its help say both.

The action starts the simulated network of
`internal/test/fixture/lg_simulated_network.go` (`RunLGSimulatedNetwork`, the run
the `plugin/lg-simulated-network` fixture proves) against a real `ze`: eleven
simulated BGP speakers generated from a seeded topology model. Once every
check of the fixture has passed, it asks the looking glass over HTTP:

| What | Where it is declared |
|------|----------------------|
| The tour: the peers page, one peer's routes, the search page, searches by prefix, by address and by AS path with the end anchor, a route's detail, each graph mode (`aspath`, `nexthop`, `trace`) as SVG and as text | `tour` in `internal/le/site/lgreplay/replay/tour.go`, one list. A new question is one more entry |
| Every request a recorded answer names with `hx-get`, so each row a recorded page shows has its answer | Derived from the answers, bounded by `exchangesMax` |
| The stylesheet, scripts and images the recorded pages load | Derived from the answers |
| The first two messages of the live peer event stream | The stream the peers page names |

It writes `website/data/lg-replay.json`, which is committed. The file holds
its provenance: the recorder, the commit and the commit's date (`commit-date`),
whether the checkout held uncommitted changes (`tree-dirty`), the seed and the
number of speakers. Its keys are kebab-case, as the answers of the rest of the
tooling are, and the format's version is `schema`: the build and the player
both refuse a file of another version and name the recorder.

None of the networks in a recording is a real one, and the page and the
transcript say so beside the provenance. The speakers' addresses come from the
documentation ranges (RFC 5737) and the AS numbers are private or documentation
numbers. The prefixes come from `198.18.0.0/15`, the range RFC 2544 reserves
for benchmarking, and stay there on purpose: IPv4 has three documentation
blocks, each a `/24`, the speakers already use them, and the model announces up
to 256 `/24` prefixes, which three `/24` blocks cannot hold without prefixes
longer than any operator accepts from a neighbour. The benchmarking range is
routed nowhere on the Internet, so no recorded prefix collides with a real
network.
<!-- source: internal/chaos/scenario/topology_generate.go -- topologyInsidePrefix, generateTopologySpec -->
<!-- source: internal/le/site/lgreplay.go -- lgReplaySimulated, lgReplayProvenance -->

Two recordings of one commit are meant to be byte-identical. Values that
depend on when the run was made (session uptimes, state-change times, the
listener address) are replaced by fixed values, and `provenance.normalized`
lists each rule with the value it writes and how often it applied. Every
question is asked a second time at least ten seconds after the first pass, and
`provenance.varies` names each answer that still differed: an empty list is the
claim that nothing else changes run to run, and a non-empty one says exactly
which answers do. When the looking glass gains a value that changes with time,
add its rule to `markupRules` in `recording.go` rather than accepting the entry
in `varies`.

A run that meets a refused question, a binary answer or a lost session writes
no file, and its error names the part of the run that failed with the fix for
that part:

| What failed | The fix the error names |
|-------------|-------------------------|
| The work directory could not be made | `TMPDIR=<writable-directory> ./le site lg-replay record` |
| No free ports from the first port | `./le site lg-replay record port <first-free-port>` |
| A speaker held no session, or a check of the functional test failed | `./le test fixture plugin/lg-simulated-network <port> <port+1>`, the same network run alone, which names the session or the check |
| The network holds no route the tour can show | Change the network's parameters, then record again |
| The looking glass refused a question, or an answer is not text | Correct the question in `tour.go` or the handler that answers it, then record again |
| The run passed its ten minutes, or was interrupted | Record again |
<!-- source: internal/le/site/lgreplay/actions.go -- runRecord, recordNetwork, stageFailure, endedRun, refuseUncommitted -->
<!-- source: internal/le/site/lgreplay/replay/record.go -- record -->
<!-- source: internal/le/site/lgreplay/replay/recording.go -- Recording, ExchangeKey, markupRules -->
<!-- source: internal/le/site/lgreplay/replay/tour.go -- tour -->
<!-- source: internal/test/fixture/lg_simulated_network.go -- RunLGSimulatedNetwork -->

### Publish

`./le site build` reads the recording and never records: a checkout without
the file publishes a block that says the looking glass is not recorded yet.
The build renders any recording and refuses none: building the site renders
data and never runs a check (`ai/META-DECISIONS.md`, "Website design"). To
see the replay while editing it, render its two producers over the existing
artifact:

```
./le --name session site build producer lg-replay producer authored
```

| Published file | Producer | Content |
|----------------|----------|---------|
| `labs/looking-glass-graph/index.html` | `authored` | The page. Its source names the replay with `<!-- site-block: lg-replay -->`, and the block registered under that id is the mount, the tour as a list, the provenance, the transcript link, the marks the check reads and, for a trial recording, its notice |
| `labs/looking-glass-graph/replay/frame.html` | `lg-replay` | The frame document: a content security policy, the recording, and the player inline. It fetches nothing |
| `labs/looking-glass-graph/replay/transcript.txt` | `lg-replay` | The tour as text: each step's caption, request and answer |
| `assets/lg-replay.js`, `assets/site.css` | `lg-replay`, and every full build | The player and the replay's styles, for the page. A producer run renders no asset, so this producer calls the asset render a full build calls (`RenderAssets`): the command above then shows the replay with nothing else rebuilt |

A trial recording, one whose provenance says `"tree-dirty": true`, is rendered
with a notice that says so in plain words: the recording was made from a
checkout with uncommitted changes, so the commit it names did not alone
produce these answers, and it is not for publication. The notice is a
`.section-note` under the block's heading, and the same sentence opens the
transcript and closes the frame document's one paragraph. The block's root
element states two marks for the check, which judges the built page and not
the recording: `data-lg-replay-commit`, the recording's whole commit, and
`data-lg-replay-trial`, present exactly when the recording is a trial.

`./le site check` is where a replay that must not be published is refused. It
reads the marks of `labs/looking-glass-graph/index.html` in the artifact and
answers each refusal in its report under `replay`, and as an operator error
whose last line is the command that fixes it:

| What the check finds | The fix it names |
|----------------------|------------------|
| The replay comes from a trial recording | `./le site lg-replay record`, from a committed tree |
| The recording's commit is not HEAD or an ancestor of HEAD in this checkout, or the checkout does not hold it: a recording made on a branch that was rebased or never landed | `./le site lg-replay record`, from a committed tree |
| The commit the page states is not a commit id | `./le site lg-replay record` |
| The page mounts a replay and states no commit: an artifact built before the marks existed | `./le site build` |

A page whose block says the looking glass is not recorded yet carries no
replay, and the check refuses nothing there. `./le site record` runs the same
check population, so it writes no publication receipt for a refused replay.
<!-- source: internal/le/site/lgreplay_check.go -- checkLGReplay, lgReplayPageMarks, lgReplayCommitInHistory -->
<!-- source: internal/le/site/lgreplay.go -- lgReplayTrialNotice, lgReplayCommitMark, lgReplayTrialMark -->
<!-- source: internal/le/site/actions.go -- checkSiteArtifact, checkReport -->

An authored page carries a generated block by naming it in a `site-block`
comment. The block's owner registers what it expands to with
`registerAuthoredBlock`, and a comment that names no registered block stops the
build.
<!-- source: internal/le/site/lgreplay.go -- renderLGReplay, lgReplayFrameDocument, lgReplayTranscriptText, lgReplayBlockHTML -->
<!-- source: internal/le/site/authored.go -- registerAuthoredBlock, expandAuthoredBlocks -->

### Play

`website/assets/js/lg-replay.js` is one file with no dependency and no build
step. On the page it replaces the fallback with a frame and the tour controls.
Inside the frame it puts the recorded page in place and answers every request
the looking glass's scripts make (`fetch`, which htmx and its stream extension
both use) from the recording, by the same request key the recorder wrote.

- The frame is an `iframe` with `sandbox="allow-scripts allow-forms"` over a
  generated document. Without `allow-same-origin` the looking glass's scripts
  cannot reach the site page or its storage, and the frame's policy
  (`default-src 'none'`) makes the browser refuse any request the player did
  not answer. A `srcdoc` frame cannot be used: htmx resolves requests against
  `location.href`, and `about:srcdoc` is no base.
- The frame document is a file of the site, so a browser can open it with no
  frame around it, where it would have the site's own origin. The sandbox is
  an attribute of the page's `iframe`, and a policy in a `meta` element cannot
  state one, so the player decides before it reads the recording: it plays
  only when the document is framed and its origin is the opaque one a sandbox
  gives (`frameRefusal`). Otherwise no recorded markup is parsed and no
  recorded script is put in place, the document keeps one paragraph that links
  its page, and `data-lg-replay-frame` on its root element says why.
- The mount keeps what goes wrong inside the frame in `data-lg-replay-errors`:
  the first 20 errors, each cut to 300 characters. At that bound the list stops
  growing and `data-lg-replay-errors-dropped` counts every later error.
- A request the recording does not hold shows a notice that names it, in the
  page's status line and where the answer would have gone.
- The tour presses the page's own controls: a step is played by pressing the
  element whose `hx-get` asks it, or by filling and submitting the form. A step
  no control asks (a graph's text form) is shown as text beside the frame.
- Nothing plays by itself. The frame opens on the first recorded page, and the
  tour moves only when Play, Next step or Restart is pressed. Play can be
  paused.
- Without JavaScript the page shows the tour as a list and a link to the
  transcript, and no frame.

`TestLGReplayAnswersTheTourFromTheRecording` in
`internal/le/site/browsertest/lgreplay_test.go` plays a recording in a browser
and reads the web server's request log.
`TestLGReplayFrameOpenedDirectlyRunsNothingRecorded` opens the frame document
itself and reads that nothing recorded ran, and
`TestLGReplayKeepsABoundedListOfFrameErrors` reads the bound on the errors.
<!-- source: website/assets/js/lg-replay.js -- mountPlayer, errorKeeper, frameMain, frameRefusal -->

### A second product: the fleet demonstration

The same format, crawl, frame writer and player replay the fleet interface
for `./le site fleet-demo render`, which writes under the output's
`tmp/fleet-demo/` and is never published. What that product needs is stated
in its recording and off when the recording is silent, so the looking glass's
file, frame and tests do not change:

- `player` holds the product's settings: the frame's title, what its no-frame
  paragraph names and links, the asset prefixes, the notice for an
  unrecorded request and its class, and three switches: a silent
  `EventSource`, keeping the pushed address, and answering plain forms.
- `chunks` keeps answers in files beside the frame. The frame asks its host
  page for a chunk by name, the host fetches the file its mount's
  `data-lg-replay-chunks` names for that chunk and nothing else, and hands the
  answers over by message. A request waits for its chunk, a second request
  for the same chunk waits on the same load, and a chunk that fails to load
  answers with the notice naming it.
- `fallbacks` answer, in order, a request nothing recorded: the fleet answers
  every posted action with one recorded toast, and the notifications each page
  asks for with none.

`Crawler` in `internal/le/site/lgreplay/replay` is the recorder's walk for a server
other than the looking glass, with the asset prefixes and the bounds given;
the looking glass recorder makes the same walk with its own values. Its
optional `Follow` is handed each `hx-get` an answer names, with that answer,
and the walk asks only those it accepts; without it, every one is asked, as
the looking glass recorder asks them.
`site.ReplayFrameDocument` writes either frame document. A mount with no tour
steps is a frame alone (`mountFrame`), filling the mount when it carries
`data-lg-replay-fill`. The key names of each field are in `website/AI.md`,
"Looking glass replay".
<!-- source: internal/le/site/lgreplay/replay/recording.go -- Player, Chunk, Fallback, SplitChunks, EncodeChunk, ChunkFiles -->
<!-- source: internal/le/site/lgreplay/replay/record.go -- Crawler, crawler -->
<!-- source: internal/le/site/lgreplay.go -- ReplayFrameDocument -->
<!-- source: website/assets/js/lg-replay.js -- mountFrame, chunkServer, frameMain -->

### Render the fleet demonstration

```
./le site fleet-demo render [output <website-output>]
```

The action serves the fleet pages in process, through `fleetui.NewRoutes`,
over a sample estate built with `sample.New` at a clock pinned to the commit
date of HEAD, with the account `demo`. The routes see the estate through
`plainParts`, the sample's own set of parts (`fleetui.Parts`) with its event part
wrapped. The wrap hides the prototype's stepping and the estate part keeps the
sample-data tag, so the header draws no Step or Hold control and the
step routes are not mounted. The estate's script is held, so no event changes
it while it is recorded. The web package's shared scripts come from its own
asset handler.

What is recorded is the tour `planTour` derives from the fleet package's own
registries and the sample estate, so a page registered later is recorded
without a change to the tour:

| Part | Requests |
|------|----------|
| Pages | Every tab `fleetui.Tabs` registers, for the estate, each group node of the default tree view, each device and the administration, and the task list, each as its tab link asks it (an htmx request) |
| Estate dashboard | Every chart range; each built-in and declared tree view; every estate view its links name |
| Estate devices table | Each view at the default of every other part: every column of `fleetui.DeviceColumns` sorted both ways, every page size of `fleetui.PageSizes` at its first page, every page at `fleetui.PageSizeDefault`, a single-term filter (`fleetui.SetFilterTerm`) for each state, each version and each label value, and each saved filter. No cross product of these. Each is asked from the table's default view (`lgreplay.Request.Current`), where its controls are, so it is recorded without the sidebar |
| Featured devices | The first device by name of each display state: every chart range, every sort of its tables, and the side panels of their rows |
| Ordinary devices | Every other device: the default view of each tab and sub-tab, at the day chart range, with no sort and no side panel (`tour.panels`) |
| Follow-ups | Every fragment an answer names through `hx-get` but the side panel, and of its page links and side panels one step from a default view: a sub-tab, and a side panel (the `side-panel` fragment its eye asks) of the estate, the task list, the administration or a featured device, and from a recorded panel its close control (`tour.follow`). No filtered view is followed, so no combination of filter, sort, page and panel is recorded |
| Scripts | Each tree branch (`data-fleet-lazy`, as htmx asks it), each chart's data (`data-chart-url`, fetched with no htmx header) and each command the console suggests (`data-terminal-fill`, posted to `data-terminal-url` with no htmx header), round after round until no answer names a new one (`crawlTour`) |

Each request carries `HX-Request` exactly as its control sends it, because the
recording's key holds the flag and the player matches on it. An htmx request
also carries `HX-Request-Type: partial`, as htmx sends it for a swap into an
element, so the shell answers a navigation with the content region and its
out-of-band regions (`asksPart`), and only the entry is recorded as the whole
shell. A follow-up also carries `HX-Current-URL`, the answer it was found in,
as htmx names the page a request leaves, so a step that stays on its object (a
sort, a sub-tab) is recorded without the tree rows and the administration
list (`keepsSidebar`); a step the tour asks names no page, and carries them.
The crawl is
`lgreplay.Crawler`, whose `Follow` decides which `hx-get` it asks. The answers
are split by `lgreplay.SplitChunks` into one chunk per object, named `estate`
(the task list included), `estate-devices` (the views of the estate's devices
table, loaded when the Devices tab first opens), `group-<path>` (the node's levels in lower-case
letters, digits and hyphens), `device-<name>` and `admin`. The entry page and
the shell's styles and scripts travel in the frame. A request outside the
recording shows, in the fleet stylesheet's `fleet-banner`, "This is not part of
the recorded demonstration: " and the request. Any post under `/fleet/action/`
answers the fleet package's own informational toast (`fleetui.ToastOOB`),
"Recorded demonstration: this action was not sent", and a console command that
is not suggested answers a terminal entry saying it was not sent.

The render fails, naming the bound, the chunk and the figure, and what the
chunk or the whole holds by kind of request, and writes nothing, when the tour
passes one of the bounds `tour.go` states: `tourExchangesMax` (5,000 requests),
`chunkExchangesMax` (2,000 answers in one chunk), `chunkBytesMax` (16 MiB for
one chunk file) and `totalBytesMax` (128 MiB for the frame and every chunk).
Past one, the tour is narrowed where the kinds say it grew, rather than the
bound raised in silence.

The narrowing is measured. The first render of the whole tour asked about
9,000 requests in about seven minutes, and its estate chunk alone was
54,751,363 bytes. Two causes made it so. The crawl recorded every navigation
as the whole shell, because it did not send `HX-Request-Type: partial`. The
tour also recorded cross products: every page size at every page, and the
side panels of every device. Once navigations were recorded as their partial
answer and the tour narrowed to the table above, the render of commit
`152ca49be0` recorded 2,007 exchanges in 88,127,981 bytes, with every chunk
under 16 MiB. Most of that total is the device tabs, at about 60 kB a partial
page. The total bound is a disk figure, not a download: the demonstration
lives in the output's ignored `tmp/`, and a viewer loads one chunk per object
it opens, which `chunkBytesMax` bounds. A published demonstration would first
share the inline icon markup, which is about half of every table row.
The kinds are a page as htmx or the browser asks it, the side panel fragment
an eye or a close control asks, any other fragment by its registered name (`fragment tree-branch` for the tree), a chart's data and
a console command (`exchangeKind`, `sizeByKind`). The files, under the output's
`tmp/fleet-demo/` and nowhere else:

| File | Holds |
|------|-------|
| `index.html` | The host page: a bar naming it a recorded demonstration on sample data, the commit and date, that live updates are not recorded and that it is not published, above the frame. It is marked no-index, carries no site navigation, names the chunk files in `data-lg-replay-chunks` (`lgreplay.ChunkFiles`), and loads the site's `assets/lg-replay.js` and `assets/site.css` by relative paths, so it plays from a review server whose root is not the output's |
| `frame.html` | The frame document, written by `site.ReplayFrameDocument` |
| `recording.json` | The recording the frame carries: the player's settings, the entry, the assets, the chunk index and the fallbacks |
| `<chunk>.json` | One per chunk: its answers, which the host fetches the first time the frame asks for one of them |

`output` defaults to the gh-pages checkout beside this one, resolved and
refused as every site action resolves it (`site.ResolvePaths`). An output with
no built site (no `index.html`, `assets/site.css` or `assets/lg-replay.js`) is
refused, because the host page loads those files, and so is a link or a file
on the way to `tmp/fleet-demo/`, or anything but a regular file at a name the
render writes; each file is opened without following a link, so a link made
after that check is refused too (`writeDemoFiles`, `writeDemoFile`). Open `tmp/fleet-demo/index.html` from the
owner's review server of the output. `./le site build` neither creates nor
refreshes it, and nothing of it is published: `tmp/` is outside every walk of
the site. The page registry, the sitemap and the search index skip it as an
unpublished directory; the publication receipt, the plain-figure check and git
skip it through the artifact's own ignore list; and a build carries it across
with its bytes unchanged. The answer names each file and its size, each chunk
with its answer count, its size and its answers by kind of request, the whole
recording's answers by kind, the total bytes, the exchange count and the
commit. A le built without the `ze_web` tag refuses the
action, because it has no fleet pages to record. Its fix restores the
`ze_web` row if `feature-gates.txt` lacks it, or, when the manifest declares
it, runs the action again through the launcher, which rebuilds le from the
manifest (`absentRefusal`).

`internal/le/site/browsertest/fleetdemo_test.go` plays what the action writes.
It renders the whole tour once per run through `sitefleetdemo.RenderInto`,
the action's render over an output it names, into a scratch output holding
the files a built output needs, and serves it as the review server does. Its
four tests read the frame's own document: the browser runs the sandboxed frame
as a target of its own or inside the host page, and the tests reach it either
way. A test clicks an htmx control only once htmx bound it
(`data-htmx-powered`): the recording answers at once, and htmx binds the
content of a swap that kept an element's id only after its settle delay, so a
link clicked before that follows its href and the frame leaves its document.
`TestFleetDemoPlaysTheEstateDashboard` reads the host bar, the estate
dashboard's first row, the open and silent stream and the absent Step and
Hold controls; `TestFleetDemoOpensADeviceFromItsChunk` walks the tree to a
device and two of its tabs, and reads from the server's log that the device's
chunk was fetched when the device opened, and once;
`TestFleetDemoSortsAndOpensAPanel` opens the Devices tab from its chunk, a
row's side panel and its close, and a sort;
`TestFleetDemoAnswersAnUnrecordedRequestWithTheNotice` types a filter no tour
records, reads the notice and opens another tab after it, then posts a bulk
action through its confirm dialog and reads the toast.
<!-- source: internal/le/site/browsertest/fleetdemo_test.go -- openFleetDemo, renderFleetDemo, reachFrame, click -->
<!-- source: internal/le/site/fleetdemo/actions.go -- runRender, newDemonstration, RenderInto -->
<!-- source: internal/le/site/fleetdemo/render.go -- render, demoDirectoryIn, recordTour, crawlTour, demoFallbacks, plainParts, plainEvents -->
<!-- source: internal/le/site/fleetdemo/tour.go -- planTour, follow, panels, discover, chunkOf, exchangeKind, sizeByKind, tourExchangesMax, chunkExchangesMax, chunkBytesMax, totalBytesMax -->
<!-- source: internal/le/site/lgreplay/replay/record.go -- Crawler -->
<!-- source: internal/le/site/fleetdemo/host.go -- hostPage, hostBarText -->
<!-- source: internal/le/site/fleetdemo/render_absent.go -- render -->
<!-- source: internal/le/site/pages.go -- unpublishedDirectories, pageRegistry -->
<!-- source: internal/le/site/artifactignore.go -- artifactIgnoreContent -->

## Documentation URLs

Current product documentation lives under `/release/master/`.
The documentation index is `/release/master/docs/`, the IPsec guide is
`/release/master/guides/ipsec/` and its Markdown mirror is
`/release/master/guides/ipsec/index.md`. A release can use the same layout
under `/release/YY.WW.XX/`, for example `/release/26.51.01/guides/ipsec/`.
The current build does not create a release.

The guides, features, architecture, use cases, developer documentation,
reference, comparisons, FAQ, labs, demos, performance and quality pages
belong to the product documentation. Four contributor guides follow the
source tree because their tools, commands and package paths can change
with a release. These cover developer setup, documentation testing, RFC
implementation and testing.

The homepage and project pages describe the latest development features.
They keep their addresses, as do the blog, talks, policies, search and
instructions for joining the project. The
[page inventory](../../plan/audits/website-documentation-scope-2026-12-21.csv)
records the reason for each decision.

A later build leaves every file under a numbered release directory
unchanged, including its publication stamps. The stylesheet, scripts, menu
and data shared by all pages stay at the site root and follow the latest
build. On a numbered release page, `site.js` keeps the menu's documentation
links in that release and leaves the printed site figures alone.
`rfc-figures.js` leaves the printed RFC figures alone too. The RFC map draws
its data from the site root, so it always shows the latest build.
<!-- source: website/assets/js/site.js -- frozenRelease, loadSharedHeader -->
<!-- source: website/assets/js/rfc-figures.js -- fill -->

Use the existing source paths when writing a page. The generator resolves
links between pages at publication, including links from the home page into
the current documentation. For a direct public link from outside the site,
include the version. The site does not publish redirect pages.
<!-- source: internal/le/site/version.go -- versionRoute, versionPath, isReleaseDirectory -->
<!-- source: internal/le/site/versionlinks.go -- versionPageLinks -->
<!-- source: internal/le/site/catalog.go -- writePublishedPage -->

## Linking a website page from a guide

A guide under `docs/` links a hand-written website page by its repository
path, relative to the guide, as `docs/guide/netlab.md` links the lab page with
`../../website/labs/netlab/index.html#netlab-run-title`. That path resolves
when the Markdown is read on the code host, and the docs producer rewrites it,
in the page and in its Markdown mirror, to the page's route relative to the
guide, keeping the fragment, so a reader of the site or of a private preview
stays on it. The link becomes a site link exactly when the authored producer
publishes the target: `authoredDocLinks` reads the pages `authoredSources`
discovers and adds them to the docs link manifest. Any other `website/` file
is linked as any unpublished file is, to the code host from both the page and
the mirror. Never write the published site's absolute URL for a
page the site itself publishes: it leaves a preview for the live site.
<!-- source: internal/le/site/authored.go -- authoredDocLinks, authoredSources -->
<!-- source: internal/le/site/doctransform.go -- rewriteDocLinks, rewriteDocLinksMarkdown -->

## Rendering tests

Editorial sources own the text and publication dates. An older Pages artifact
does not override an intentional source edit. Blog, weekly-update and homepage
tests render controlled authored inputs instead of freezing the public site's
wording, newest date or article count. Their assertions cover escaped metadata,
external-link isolation, Markdown content and mirrors, shells and media,
date ordering, draft and undated feed exclusions, and page ownership and cleanup.
Do not refresh a prose snapshot to make a source edit pass.

The labs parity test uses captured content with a deliberately stale sidebar
as its authored input. It retains exact visible-text, ordered-link and Markdown
comparisons while allowing the current labs introduction to change. The
Zeledon parity test takes its captured page as input the same way, so the
editorial Zeledon page can change while the shell's parity stays proven.
<!-- source: internal/le/site/authored_test.go -- TestTheLabsIndexPageReadsAsThePublishedPage, TestTheZeledonPageReadsAsThePublishedPage, assertAuthoredPageContentParity -->

Check the painted page as well as its DOM text. The shared reveal animation
starts on any viewport intersection: a long command reference cannot expose a
fixed fraction of its total height. DOM text alone does not prove the section
is visible.
<!-- source: website/assets/js/site.js -->

The fill of `data-ze-stat` figures from `data/site-facts.json` is proven in a
real browser, because the shared header is inserted after the body is filled
and only a loaded page shows that ordering. The test serves a fixture site with
the real `site.js`, drives headless Chrome through chromedp, swaps the snapshot
and reloads, and counts one snapshot fetch per load. It needs Google Chrome or
Chromium and fails when neither is installed; it lives in its own package so
the other site tests run without a browser (`website/AI.md`, "The browser
fill").
<!-- source: internal/le/site/browsertest/fill_test.go -- TestTheBrowserFillsEveryMarkedValueFromTheSnapshot -->

The RFC figure renderer, `assets/rfc-figures.js`, is proven the same way over
fixture `data/rfc/` files: the values and both bars of an RFC and of a profile
tier, the segment order and text, a republished file read with no page
changed, and a missing file named on the page
(`docs/architecture/site-facts.md`, "RFC completion data").
<!-- source: internal/le/site/browsertest/rfcfigures_test.go -- TestTheBrowserDrawsRFCFiguresFromTheirFiles -->

The homepage opening and RFC-map browser tests render their current producers
into test-owned outputs through `RenderProducer`, the operation the normal
producer passes use. `RenderAssets` publishes the same current CSS and scripts
as the full build. These operations do not replace the full build's artifact
validation, ownership record or publication stamps.
<!-- source: internal/le/site/producer.go -- RenderProducer, renderInto -->
<!-- source: internal/le/site/assets.go -- RenderAssets -->

The shared stylesheet transformation preserves quoted text and rejects an
unmatched comment close, an unclosed comment or an unclosed string before
replacing the published asset. These checks apply to the complete expanded
local import tree. The refusal identifies the expanded byte offset and names
the source repair and rebuild command.
<!-- source: internal/le/site/assets.go -- siteStylesheet, minifyCSS, renderCSS -->

The canonical-artifact markup browser tests serve `../gh-pages` after its native
build. They check BFD metadata-card contrast in both themes and at desktop and
phone widths. A translucent card surface laid over black and over white bounds
the luminance a reader can see behind a text: a text inside that range fails,
and one outside it is judged against the nearer bound. They also verify that the firewall and command-reference guides publish
table headers and data cells without raw table-row paragraphs.
<!-- source: internal/le/site/browsertest/markup_test.go -- TestPublishedBFDDetailCardContrast, TestPublishedGuideTablesAreTables, markupBrowser -->

The fixtures retain the complete recorded RFC graph and roadmap rather than
requiring an already-published RFC-map page. Per-RFC figures remain read-only
recorded inputs. The homepage retains only its three required demonstrations,
each verified against the recorded asset digest before staging. A missing or
invalid prerequisite fails the test; no launcher identity or whole-site build
is required, and the viewport, theme and playback assertions remain in place.
<!-- source: internal/le/site/browsertest/rendered_site_test.go -- renderedBrowserSite, stageHomeRecordings -->
<!-- source: internal/le/site/browsertest/rfcmap_test.go -- rfcMapBrowserSite -->
<!-- source: internal/le/site/browsertest/home_opening_test.go -- TestHomeOpeningShowsOverviewAndRecording -->

The corpus tests materialize all registered derived artifacts once per process.
This setup requires the checkout's real Git history, including a resolvable
`HEAD` for the roadmap; a source-only mount is not a substitute. A failed
materialization is reported to every consumer, not replaced by a fake revision.

The RFC site tests still read the complete checkout ledger. Read-only corpus
assertions share process-local source collection, proof input and published
ledger snapshots, rather than rescanning the tree for every rendering assertion.
The helpers refuse a different checkout root. Tests that change a ledger or its source tree
use independent fixtures; production builds do not cache the collection. The
implementer disclosure is checked within each implementation-kind section of
the complete generated HTML page and its Markdown mirror.
<!-- source: internal/le/site/rfcdetail_test.go -- publishedLedgerOfThisCheckout -->
<!-- source: internal/le/site/rfccompliance_test.go -- TestThePublishedPageSaysWhoImplementsEachDocument -->

The two full-checkout facts assertions likewise share one result from the real
facts producer, including its live test-health input. They assert both answered
counts and source provenance; controlled mutation fixtures remain independent.

## Release roadmap

`/project/roadmap/` is generated from committed `HEAD` on every full or partial
build. The `roadmap` producer calls the shared spec collector once and renders
its Markdown through the docs renderer. The page, `index.md`, and
`data/release-roadmap.json` describe that same snapshot. The JSON records the
schema version, full revision, and digest of the plan inputs.
<!-- source: internal/le/site/roadmap.go -- renderRoadmap -->

The output is a classified planning inventory. It separates release fixes,
validation and delivery from post-release features, engineering and proposals,
including unknown metadata and parked states. Priority and release rationale
describe planning intent, not proof of correctness. Counts do not prove readiness
or delivery. Pending edits appear after commit and regeneration.
The feature page links this inventory rather than maintaining pending cards.
<!-- source: internal/le/spec/roadmap/roadmap.go -- Collect -->
<!-- source: internal/le/site/datapages.go -- featuresBody, featuresMirror -->

The feature page's cards come from `website/data/features.json`, but no card
states its own maturity. Each card names the `features/*.md` declarations it
describes, and the build derives its section (`core`, `complete`, or `partial`)
and linked Scope + Evidence-level bubbles from them. A card that no declaration
backs stops the build. The dedicated `feature-status` producer renders
`/reference/feature-status/` directly from `features/*.md`, grouped by the
subsystems declared in `website/data/release-components.json`, with a
`#terminology` definition block that every maturity badge links to, a search
and filter toolbar, and collapsible multi-paragraph feature rows. Each homepage
countdown component in `website/data/release-components.json` also carries a
`summary`, concrete `capabilities` list, and optional `limitations`, combined
with `collectReleaseFeatures` (indexing `features/*.md` by `Subsystem`) and open
release spec buckets into `data/release-history.json` for the hover/focus/click
cell overlay (`initReleaseCellOverlays` in `website/assets/js/site.js`). The
rules are in `docs/contributing/feature-maturity.md`, "The published surfaces".
<!-- source: internal/le/site/datapages.go -- loadFeatureData -->
<!-- source: internal/le/site/featurestatus.go -- renderFeatureStatus -->
<!-- source: internal/le/site/home_release.go -- collectReleaseFeatures -->
<!-- source: internal/le/site/home_release_view.go -- releaseViewCells, releaseFeatureLine, releaseRemainingLine -->

The Milestones page groups `website/data/milestones.json` into one card per
month, newest first, with landmarks and reports also newest first.
Landmark titles form the short key points; long blurbs remain in the source
data. A compact header introduces the landmark timeline, followed by a
two-column card grid on desktop and one column on mobile. Related navigation
follows the timeline instead of occupying a sidebar column.
Each card's footer links every report whose
`covers:` starts in that month, read from `website/changes/posts/`. A report
that spans months appears only under its starting month. Report-only months
state that no milestone is recorded. HTML and Markdown use the
same monthly groups. Category filters hide individual key points and empty
month cards; resetting the filter restores report-only months too.
<!-- source: internal/le/site/datapages.go -- renderMilestones, milestoneMonthHTML, milestonesMirror -->
<!-- source: website/assets/js/site.js -- initCategoryFilter, initTimelineFilters -->

Card colors identify subjects across the website. Use the existing categories
`operate`, `routing`, `services`, `automate`, `observe`, `secure`, and `platform`;
use `meta` for mixed subjects, general editorial or project work. The
[style guide](../../website/style-guide/index.html#sg-category) defines the
palette and examples. When a card names a feature already in
`website/data/features.json`, keep that feature's category. A category does not
express maturity, health, test success or RFC compliance; those remain separate
labels and status treatments.

All producer inputs use the shared category vocabulary in `docpage.go`.
`cardCategory` makes an omitted optional category neutral and rejects unknown
values. Feature and milestone inventories use `validateSubjectCategory` to
retain their seven-subject filters and reject neutral entries.
Blog front matter can state `category:` for a clear subject. Weekly cards use a
subject colour only when all their topics agree, while every topic chip retains
its own category. Reordering a list never changes a card's colour. Plugin cards
use their generated area's subject independently of their navigation filter
bucket. Do not add presentation tones, position cycles, hashes, or inline hues.
<!-- source: internal/le/site/docpage.go -- cardCategory, validateCategory, validateSubjectCategory -->
<!-- source: internal/le/site/changes.go -- cardCategory -->
<!-- source: internal/le/site/plugins.go -- pluginGroupCategory, pluginBucketOf -->

The feature catalog uses the shared category palette. Its filter rail combines
text, category and maturity, with one reset action and a live result count.
Every card states its maturity in words as well as its border treatment. Those
labels and filter values come from the same derived state that places the card
in its section; the page never freezes a mockup's counts. The sections, cards,
bullets, chips and links stay in source order, and the full catalog and category
counts remain readable without JavaScript. The Markdown mirror carries the same
maturity labels and complete card content.
<!-- source: internal/le/site/datapages.go -- featuresBody, featureCardHTML, featuresMirror -->
<!-- source: website/assets/js/site.js -- initFeatureFilters -->

The build does not read a local `plan/release/roadmap.md`. Source links name the selected
commit, and an unreadable or missing `plan/` stops the build. Verify privately
with `./le site build output <session-scratch-directory>`, then inspect the
roadmap with JavaScript disabled and a narrow viewport.
<!-- source: internal/le/site/roadmap.go -- renderRoadmap -->

## Homepage countdown to the first release

The homepage section "Road to the first release." counts down the specs left
to the first release. `homeReleaseProgress` renders it into the
`{release_progress}` slot of `homeTemplate`, directly before "Recent
development updates.". The section shows:

- the number of release specs open at committed `HEAD`, read through the same
  spec collector as the release roadmap, and the last spec closed. Its button
  opens a popover that lists every spec closed since the quarter began,
  grouped by day, newest first.
- four flow tiles: the release specs open when the quarter began, and the
  specs added, closed and moved after the release since then.
- one cell per component: the share of its work closed since the quarter
  began (closed, over closed plus left), a sparkline of that share, and a
  color on the scale from far (orange) to near (green). The cells run from
  the fewest specs left to the most. A component with no spec left keeps its
  cell.
  A component at zero only because the quarter moved its specs after the
  first release reads "Post-release" in place of a percentage, and every cell
  names how many of its specs are post-release.
- a link to the release roadmap, and one strip for each component after the
  first release, which the count leaves out.

The owner rulings that fix this presentation, and the test that pins each
one, are in `website/AI.md`, "Owner rulings".
<!-- source: internal/le/site/home_release.go -- homeReleaseProgress -->
<!-- source: internal/le/site/home_release_view.go -- publishReleaseProgress, releaseViewOf, releaseViewCells, releaseViewLog, releaseMarkup -->

The section holds no figure of its own. `releaseViewOf` computes every value it
shows, once, into the `view` section of `data/release-history.json`: each count,
percentage and date as the text the page prints, each cell's color, and the
SVG paths of its sparkline. `releaseMarkup` writes the section with a
`data-ze-history` marker for each value, `publishReleaseProgress` publishes the
file and fills the markers from the file it has just written, and `site.js`
fills them again from the file at load. A page therefore shows the file's
values, and keeps the last build's when the file cannot be read. The markers
are those of the size history, extended (`docs/architecture/site-facts.md`,
"One published copy of each value"):

| Marker | What the build and `site.js` do with it |
|--------|------------------------------------------|
| `data-ze-history-file="<artifact path>"` on the section | Names the file whose `view` the markers inside read |
| `<span data-ze-history="<subject>:<field>"></span>` | The value is the element's text |
| `data-ze-history-<attribute>="<subject>:<field>" <attribute>=""` | Sets a sparkline path's `d` or a cell's `style` or `title` |
| `data-ze-history-list="<subject>"` | One row per entry of the list. The element's first child is a `<template>` holding one row whose markers name it `<subject>.#`; the build writes the rows after it, and `site.js` replaces them with one clone of the template per entry of the file's list, in the file's order |

A subject is a dotted path into the view, such as `countdown`, `cells.3`,
`log.0.specs.2` or `after.0`. The browser reads the cells and the closed-spec
log in the order and at the length the file declares. A cell reads its
percentage and unit, or "Post-release",
from three values of which the unused ones are empty, and an empty `delayed`
hides its mark, so one row template serves every cell. The build includes
the log when at least one spec has closed. It takes the name and note of each
component after the release from `website/data/release-components.json`.
<!-- source: internal/le/site/home_release_view.go -- releaseView, releaseViewCell, releaseCellMarkup, releaseLogMarkup -->
<!-- source: internal/le/site/historyview.go -- historyFill, historyView, readHistoryView, historyAttributeHTML, historyListHTML, historyFileHTML -->
<!-- source: website/assets/js/site.js -- fillHistoryViews, expandHistoryList, placeHistoryValues -->

`website/data/release-components.json` declares the components. It is the
only place a component is named; the counts come from the specs. Its one
reader is the leaf package `internal/le/site/components`, which the site build
and the commit gate both call, and which refuses an unknown key, an id held
twice, a spec listed twice and a `closed-before-rows` entry naming no release
component.

| Field | What it declares |
|-------|------------------|
| `quarter` | The day, written `YYYY-MM-DD`, from which progress is measured. The specs open on the day before it are the start. When the history holds no day before it, the build stops and names this field |
| `release` | The components of the first release. Each has an `id`, a `short` name for its cell, a `title` for the cell's tooltip, and `specs`: the proposals under `plan/proposals/` that declare the component here rather than by a Subsystem row (each name is the file name without `spec-` and `.md`). A spec under `plan/release/` or `plan/post-release/` declares it by its row alone |
| `after` | The components after the first release, each with a `note` that its strip shows. Fleet management is there, with the note "Planned for after the first release". Their specs are counted in the strip, never in the headline |
| `closed-before-rows` | Each release spec the quarter closed before specs carried a Subsystem row, with its component. It only shrinks |
<!-- source: internal/le/site/components/components.go -- Catalog, Component, Parse -->

Each spec declares its component once (`components.Declared`), and the tree
it is filed in decides what it owes (`components.PlacementOf`). A spec under
`plan/release/` names it in its `Subsystem` header row, which must name one
release component. A spec under `plan/post-release/` names it in that row
too, which may name any component, a release one or one after the release:
the row is ready for the objective the next release sets. A proposal under
`plan/proposals/` names it in that row when it has one, or else by its name
in one `specs` list, or not at all. A spec both carrying a row and listed is
refused. The build stops, naming the spec and the fix, on a release or
post-release spec with no row, an empty or unknown id, a release spec
naming a component after the release, and a spec declared twice;
`./le commit create` refuses the same commit first (`specSubsystemRefusal`,
`docs/contributing/committing.md`).

The countdown counts only the release specs. A post-release spec changes no
counted figure (the headline, the flow tiles, a cell's share
closed and its specs left and closed): it shows only in the marks the count
leaves out, the post-release count of its component's cell, and of a
component after the release, that component's strip. A cell with no release
spec left or closed reads "Post-release" in place of 100% only when the
quarter moved a release spec of its component after the release
(`releaseOnlyDelayed`); a component whose release work closed before the
quarter began reads 100% with its post-release count, as the owner ruled
(`website/AI.md`). A proposal shows
nowhere. A cell
counts as closed only the specs the quarter's history saw close for the
component. Every status a spec may declare has a stage, and a spec with any
other status stops the build by name.
<!-- source: internal/le/site/home_release.go -- homeReleaseProgress, releaseStageOf -->
<!-- source: internal/le/site/components/components.go -- Declared -->

A closed spec counts for the component the `Subsystem` row of its last text
names: the blob the day before its closure held, or, for a spec written and
closed within one day, the last text that day wrote. A spec closed with no
row counts for its `closed-before-rows` entry. The build stops on a closed
spec declared by both or by neither, and on a `closed-before-rows` name the
quarter's history never closes, misspelled or closed in an earlier quarter;
when `quarter` moves forward, the names closed before it are deleted.
<!-- source: internal/le/site/home_release_history.go -- releaseClosureComponents -->
<!-- source: internal/le/site/components/components.go -- Closed -->

The history is derived from git at every build, and nobody records it by hand.
`collectReleaseHistory` walks the first-parent history from `HEAD` and reads
the tree of the last commit of each UTC day since the quarter began, with the
day selection of the size history (`sitehistory.SelectDays`). A release spec
is a `spec-*.md` file under `plan/release/`, or under `plan/immediate/` and <!-- doc-links: ignore (a directory that held specs before 23 October 2026, read from git history) -->
`plan/pre-release/`, where the release's specs were before 23 October 2026. <!-- doc-links: ignore (a directory that held specs before 23 October 2026, read from git history) -->
From one day to the next, a release spec that left the release paths and is
absent from the whole plan tree closed, one still in the plan tree moved after
the release, and a new one was added. A spec written at a release path and
deleted again within one UTC day is in neither day's tree, so
`releaseSpecsWritten` reads the first-parent changes under `plan/` of the
whole quarter in one `git log` (`objects.FirstParentChanges`). A spec a day
wrote at a release path counts as added and closed that day when the
previous day's release did not hold it and the day's plan tree holds it
nowhere. One the day's tree still holds elsewhere in the plan moved, and is
neither.
<!-- source: internal/le/site/home_release_history.go -- collectReleaseHistory, releaseSpecsWritten, readReleaseTree, releaseSpecPath -->

The build writes that history into the artifact as `data/release-history.json`:
for each day, the release specs open and the specs closed and added since the
quarter began; every closed spec with its day and component, newest day first
and by name within a day; the counts at the start, added and moved out; and
for each component, its closed specs counted up to each day; and `view`, every
value the section shows, described above. The file is not
committed, so no command updates it. Uncommitted edits to `plan/` do not reach
it. `namedArtifacts` lists it, so `./le site check` refuses an artifact without
it.
<!-- source: internal/le/site/home_release.go -- releaseHistory, releaseHistoryArtifact -->

## Homepage scenario card

The homepage section "Where the scenarios are defined." is a card like the
countdown, and one container: the section itself is the card, and nothing
inside it draws a second box. `homeTemplate` writes its eyebrow ("The
scenarios behind the figure"), its heading and the lab link;
`homeInteropScenarios` renders the rest into the `{interop_scenarios}` slot
and publishes `data/interop-history.json`. The card states no second eyebrow
or heading above its total. It shows:

- the scenario total in the countdown's large gradient figure, and three
  tiles: the lab suites, the areas holding at least one scenario, and the
  scenarios added since the quarter began.
- two zones below the tiles, side by side on wide screens. The first gives
  the `test/interop/` image count (`interop.target_display`) and links to the
  interoperability targets and Docker peer checks. The second gives the date
  range for the daily scenario graphs. The interoperability targets and BGP
  comparisons list the implementations below the scenario card and link to
  their evidence.
- a legend of the families and the three column names.
- one row per area in two columns, most scenarios first and then by label.
  On the left a short box holds the area's name and its count, lying over a
  graph of its number of scenarios on each day of the quarter, on the area's
  own scale from zero; the text is part transparent, so the line shows under
  it. A box takes the color of its area's family, the same for every area of
  the family: its edge, its gradient and its graph. A scenario count has no
  target, so the card never uses the countdown's far-to-near completion scale,
  and no color on it says done. On the right is what the area's cases cover,
  always visible. The area of unreviewed cases has a row only while it holds a
  scenario.
- the "All scenarios" line with the total and the rule that a scenario counts
  toward one category only.

Each value has one home. The total, the suite count and each area's count are
values of `data/site-facts.json` and keep their `data-ze-stat` markers, so the
rows are ordered from the snapshot at build time. What the quarter's history
adds is computed by `interopViewOf` into the `view` section of
`data/interop-history.json` and placed through the countdown's
`data-ze-history` markers: `card` (`area-count`, `added`, `quarter-day`,
`span`) and `areas.<id>` (the graph's `area` and `line` paths, and no color). A
day whose areas are unknown breaks the graph; it is never drawn at zero. When
the committed facts describe no day of the quarter, the graphs run to the last
day and `span` says the counts were recorded on a day the graphs do not show:
the card ends visibly, and the build does not stop.

The styles sit beside the countdown's in `website/assets/css/30-components.css`
and reuse its card and tiles, never its completion scale. The large total
restates the countdown's gradient under the evidence section's id, because
that section colors every paragraph. A family's color is the `--f` of its
`.scenario-family-<id>` rule; a family the areas file gains needs that rule,
and `TestScenarioFamiliesShowAsALegend` goes red without it. The owner rulings
that fix this presentation are in `website/AI.md`, "Owner rulings".
<!-- source: internal/le/site/home_interop.go -- homeInteropScenarios, interopSnapshotCounts, interopRows, interopViewOf, interopSparkline, countSparkline, interopMarkup, interopHistoryArtifact -->
<!-- source: website/assets/css/30-components.css -- .site-home .scenario-card, .site-home .scenario-area, .site-home .scenario-box -->

`collectInteropHistory` reads the same days as the countdown, from the day
before `quarter` in `website/data/release-components.json`, and refuses a
quarter the history holds no day before. It classifies each day's tree with
`sitefacts.InteropScenarios`, the function the committed facts are counted
with, so every past day is counted in today's areas. The series ends at the
last day whose total and partition equal the committed facts
(`interop.scenarios` and `interop.protocols.*`). When no day does, the series
keeps every day, names no end day, and carries the reason "the recorded facts
describe no committed day; run ./le site facts update". A day holding a suite
the area map does not know and today's tree no longer holds has no area
counts, null rather than zero, and a gap that names the suite; its total still
counts every scenario. The scenarios added since the quarter began are those
present on the last day and absent on the day before the quarter, not the net
change, because scenarios were deleted during the quarter.
<!-- source: internal/le/site/home_interop_history.go -- collectInteropHistory, quarterDays, readInteropTree, interopGapReason, interopDifference -->

`data/interop-history.json` holds `quarter`, `through` (the end day, or
null), `unmatched` (the reason, when there is no end day), `start` (the
scenarios of the day before the quarter), `days`, `totals`, `areas` (one
series per area, in step with `days`), `added`, `removed` (scenario
directories), `gaps` (each day without area counts, and why) and `view`, what
the card shows of them. `encodeInteropHistory` writes those bytes, and
`namedArtifacts` lists the file.
<!-- source: internal/le/site/home_interop_history.go -- interopHistory, encodeInteropHistory -->

## Homepage evidence cards

The evidence section ("Tests that catch bugs") holds, after its role strip,
three kinds of card on one surface: the RFC card, the scenario card above and
the three test layer cards. Each takes the countdown card's background, one
border and one radius, and none holds a boxed panel. The owner rulings that
fix this are in `website/AI.md`, "Owner rulings".

The card "Testing Ze against network standards" compares two sets of mandatory
RFC requirements. The left bar covers features Ze ships. The right bar adds
requirements for features Ze has yet to build. A segment shows its count when
the whole number fits. The left legend gives the shared counts and the right
legend gives the additional category. On narrow screens the two bars stack
in the same order.
<!-- source: internal/le/site/homebody.go -- homeTemplate -->
<!-- source: internal/le/site/home_rfc.go -- homeRFCBar -->
<!-- source: website/assets/css/30-components.css -- .site-home .rfc-top, .site-home .rfc-share .rfc-seg -->

The report link opens the compliance page filtered to the RFCs Ze implements.
The caption gives the size of that selection and, when applicable, the number
of RFCs whose requirement lists still await review. The card also links to
the RFC coverage map. Two expandable sections explain how a test proves a
requirement and how the counting rules have changed.
<!-- source: internal/le/site/homebody.go -- homeTemplate -->
<!-- source: internal/le/site/home.go -- renderHome -->
<!-- source: internal/le/site/home_rfc.go -- homeRFCReportURL, homeRFCNonzero -->

In dark mode the large figures on the countdown, scenario and RFC cards all
use the same pale violet to pale blue gradient. In light mode the countdown
and scenario totals use four stops from deep purple through indigo to blue.
The RFC percentages use two stops from deep purple to blue.
<!-- source: website/assets/css/30-components.css -- --release-figure-stops, .site-home .release-big -->

Under each percentage is a slot, `{rfc_graph_built}` or `{rfc_graph_all}`, for
its daily history. `homeRFCShareGraphs` fills both from the view of `data/rfc/history.json`
when the artifact holds that file and its view holds a `home` subject:
`home.all` and `home.built`, each an `area` and a `line` path on a 100 by 30
canvas, as `countSparkline` writes them. No build publishes that file yet, so
the slots are empty and the card shows no graph and no frame. A percentage
whose `line` is published empty (a history with nothing to draw yet) shows no
frame either, so the writer publishes empty `area` and `line` paths for a
subject until its history holds two adjacent counted days: `countSparkline`
itself writes a zero-width path for a run of one day. A view that
holds `home` and lacks one of the four paths stops the build.
<!-- source: internal/le/site/home_rfc.go -- homeRFCShareGraphs, rfcShareGraph, rfcShareGraphMarkup, rfcHistoryArtifact -->
<!-- source: internal/le/site/homebody.go -- homeTemplate -->

The test layer cards (Go tests, End-to-end tests, Fuzz targets) are rendered
by `homeTestLayers` into the `{test_layers}` slot. Each shows its published
count (`tests.unit_display`, `tests.e2e_display`, `tests.fuzz_display`, in its
`data-ze-stat` marker) lying over a graph of that count on each day since the
quarter began, then the signed change since the day before the quarter. A
test count has no target, so a card takes no completion color. A graph runs
from its layer's lowest day to its highest, because a count in the thousands
drawn from zero is a flat line; the sentence under the cards says so, and says
that the figure counts the tree the site was built from while the graph
counts each day's last commit.

`collectTestHistory` reads the days the countdown reads (`quarterDays`), from
the day before `quarter` in `website/data/release-components.json`. It lists
each day's tree once and selects files with `testhealth.InventoryFileOf`, then
reads each distinct Go test blob of the quarter once through one `git
cat-file --batch` and counts it with `testhealth.GoTestDeclarations`. Those
two functions are the rule the test-health inventory counts git's index with
(`collectInventory`, the producer of the published counts), so a day and the
published figure cannot follow two rules. On 2026-11-30 the quarter held 61
days and 23,231 distinct Go test blobs (269 MB): about 5 seconds to list the
trees and 2 seconds to read and count the blobs, about 0.1 second per day.

`data/test-history.json` holds `quarter`, `start` (each layer's count on the
day before the quarter), `days`, `layers` (one series per layer, `unit`,
`e2e` and `fuzz`, in step with `days`) and `view`: `card` (`quarter-day`,
`span`) and `layers.<id>` (the graph's `area` and `line` paths and `change`).
`namedArtifacts` lists the file.
<!-- source: internal/le/site/home_testlayers.go -- homeTestLayers, collectTestHistory, readTestTree, testViewOf, testLayersMarkup, testHistory, testHistoryArtifact -->
<!-- source: internal/le/test/health/inventory.go -- InventoryFileOf, GoTestDeclarations -->
<!-- source: website/assets/css/30-components.css -- #proof.index4-evidence .index4-test-trend, .site-home .rfc-top, .site-home .rfc-share-trend -->

`website/data/interop-areas.json` describes each area of the partition: the
`families` the card colors alike, each an `id` and a `label`, and the
`areas`, each an `id` (a key of the partition), a `label`, a `family` and
`covers`, the sentence the card shows beside the area's box, word for word
the "What the cases cover" column of the table the card replaced.
`other` names no family. `readInteropAreas` refuses a key of the partition
with no entry, an entry naming a key the partition does not have, and a family
the file does not declare.
<!-- source: internal/le/site/home_interop_areas.go -- interopAreas, readInteropAreas -->


## Plugin catalog

The website plugin catalog at `../gh-pages/reference/plugins/` is
generated, not hand-authored. Its data source is each plugin's
`registry.Registration`: name, description, config roots, dependencies,
optional dependencies, startup ordering, and the YANG schema it registers.
<!-- source: internal/component/plugin/registry/registry.go -- Registration metadata -->

Two facts the catalog shows are DERIVED rather than declared, so do not look for
a field to fill in. The source directory is the package the plugin's engine
function is defined in the selected committed source. The YANG file list is every `.yang` file in the
directory that holds the module the registration carries, and beside the
package when it carries none.
<!-- source: internal/le/repo/inventory/registrations.go -- engineSource, yangFiles -->

A build reads the plugin registrations, writes
`../gh-pages/data/plugin-registry.json`, and renders the catalog plus one local
detail page per plugin.

The published registrations come from one resolved commit and retained blob
batch. The reader follows `cmd/ze` imports under the declared Linux/amd64 le
context: `ze_le`, every committed feature gate and cgo disabled. It resolves
reachable registrations and their metadata from those same source bytes, never
from the publishing process's registry or dirty working-tree files. This works
on a Mac without compiling or staging a Linux executable or starting Docker.
Unreadable, empty or unresolved membership stops publication before the daemon
compile; it never falls back to a partial host population.
<!-- source: internal/le/repo/inventory/source.go -- ReadCommitted, normalizeLinuxContext -->
<!-- source: internal/le/site/pluginregistry.go -- committedPluginRegistry -->

The build publishes the DECLARED registrations (`repoinventory.DeclaredPlugins`).
Building the website renders data and never runs a check, so none of the
three checks that make that list complete (the registry seal, `./le plugin
registration-sites check` and `TestBuiltZeRegistersTheDeclaredPlugins`, in
`docs/architecture/plugin/feature-gates.md`, "What makes the declared list
complete") is a step of `./le site build`. The `plugin gated-table check` and
`plugin coupling check` stages and the inventory report read the same
declared list.
<!-- source: internal/le/repo/inventory/plugins.go -- DeclaredPlugins -->
<!-- source: internal/le/verify/engine/stages.go -- fullStages -->

The command catalog and the configuration tree below need no container: a
command whose handler is Linux-only registers a non-Linux stub under the same
name, so a darwin daemon answers both byte for byte as a linux one does
(compared on 2026-10-29).

The build reads the daemon's own configuration schema, writes
`../gh-pages/data/yang-config-tree.json`, and renders the configuration
reference from that tree and the same registrations. Do not add a parallel
hand-written plugin list.
<!-- source: internal/le/site/build.go -- refreshNativeSurfaces -->
<!-- source: internal/le/site/plugins.go -- renderPluginCatalog -->
<!-- source: internal/le/site/config.go -- renderConfiguration -->

Startup ordering is published as `start_after` in the site registry JSON.
The catalog and detail pages label it **Start after**, and the target's detail
page labels the reverse relationship **Starts before**. These are order-only
edges when both plugins are selected, not required or optional dependencies;
they never auto-load the target. The Markdown mirrors and generated `llms.txt`
retain this distinction.

A plugin the catalog no longer carries loses its page: a build removes every
detail directory whose plugin is not in the registry it just read.

A config root that names no node of the configuration schema STOPS the build.
The owning plugin's section would otherwise publish as core, with its owner and
its YANG source silently absent.

When adding or changing a plugin, update the registration metadata in the
plugin's `register.go`. If the website needs another fact, add a structured
field to `registry.Registration` first, then render from that data. Regenerate
the site with `./le site build`.

## Command surfaces

Every published command page is generated from one file. A build compiles
`cmd/ze` once, with `ze_core` and every gate `feature-gates.txt` declares, into a
temporary directory it removes afterwards. `publishCommandCatalog` asks
`internal/le/doc/yangcontract.CommandCatalog` for the answer that binary's
`ze help command '|' json` gives, and writes it to
`../gh-pages/data/cli-commands.json`. The configuration tree above is read from
the same binary. The producers below read that file and nothing else.
`yangcontract.BuildDaemon` performs the compile, under a 15-minute bound of its
own, and the documentation drift check (`./le doc check all`) compiles its
live catalog the same way. This allows compilation and linking on a loaded host
to finish while retaining a bounded compile and the caller's earlier cancellation.
Each run of the compiled binary has a 2-minute bound
that covers the command alone, so a slow compile on a loaded host does not kill
the catalog.

The native build and extraction APIs take the caller's context. The `site build`
and `site config-tree` actions root that context in SIGINT and SIGTERM, so the
phase bounds do not detach native work from an interrupted invocation. The shared
process owner stops the owned group and joins its sole reaper before temporary
files are removed. A canceled compile starts no catalog or schema extraction; a
canceled catalog stops the refresh before schema extraction or a success verdict.
These actions do not acquire a second scheduler slot: any caller's existing job
ownership remains in force.
<!-- source: internal/le/site/actions.go -- runBuild, runConfigTree -->
<!-- source: internal/le/site/build.go -- refreshNativeSurfaces, publishCommandCatalog, liveCommandCatalog -->
<!-- source: internal/le/site/yang.go -- liveDaemon, runYANGConfigTree -->
<!-- source: internal/le/doc/yangcontract/command_surfaces.go -- BuildDaemon, loadLiveCommandCatalog, runCommandCatalog -->
<!-- source: internal/le/site/catalog.go -- catalogFile, loadCommandCatalog -->

| Published route | Producer | What it renders |
|-----------------|----------|-----------------|
| `reference/cli/` | `internal/le/site/commands.go` -- `renderCLIReference` | One row per command, plus the pipe-operator table `renderOperatorGuide` writes into the same page |
| `reference/command-equivalents/` | `internal/le/site/equivalents.go` -- `renderCommandEquivalents` | The vendor map index, joined with `website/data/command-equivalents.json` |
| `reference/command-equivalents/<slug>/` | `internal/le/site/equivalentdetail.go` -- `renderEquivalentDetail` | One detail page per mapped command |
| `llms.txt` | `internal/le/site/derived.go` -- `renderLLMS` | One line per command, for a machine reader |

A `ze` spelling in `website/data/command-equivalents.json` is a live command,
optionally followed by pipe stages that select a view of it
(`show bmp | sessions`). The build refuses a spelling whose command the live
catalog lacks, or whose stage names an operation that command does not answer
after a pipe, and joins the entry to the detail page of the command before the
first pipe, since one page is published per live command.

The build also refuses a repeated id, intent, Ze command or configuration task,
an entry with no intent or no command, a vendor command with no source, a source
nothing cites, and a key the site does not read. A pipe stage must carry a value
exactly when the catalog says its operation takes one, and an operation that
belongs to one protocol needs that protocol selected with `| limit protocol`.
Under `configuration`, a `set` line must name a path in
`data/yang-config-tree.json`, and any other Ze line must be one
`ze config edit --help` lists. The pages write "(configuration mode)" beside a
vendor command whose `mode` is `configuration-mode`.
<!-- source: internal/le/site/equivalenttasks.go -- equivalentNames.checkEntry, catalogCommand.checkPipeStage, equivalentMapping.validateConfiguration, configurationModeNote -->
<!-- source: internal/le/site/equivalents.go -- equivalentCommandPath, equivalentMapping.validate, equivalentMapping.rows -->

A command carries two help texts, and each surface reads the one it has room
for. `short-help` is the one-line summary, and all four producers print it
whole. `description` is the explanation, and only `renderEquivalentDetail` prints
it, as the detail page body. No producer derives one text from the other, and
none cuts either one. `docs/architecture/api/commands.md` holds the same table
for every other surface.

Registry help is literal text, not authored Markdown or HTML. The Markdown
mirrors and `llms.txt` escape Markdown punctuation rather than stripping it, so a
placeholder such as `<destination>` remains visible and a leading `-` stays text
rather than starting a list. Usage stays in a code
span, where prose escapes would change the displayed command. The drift reader
compares visible text: neutral emphasis, links and HTML wrappers are allowed,
but an unescaped tag that hides a placeholder is lost contract text.
Detail mirrors render literal code with `markdownCode`; table producers use
`markdownCellCode`, which escapes pipes for GFM cells. Shared pipe, alias and
code-list producers receive the caller's code renderer, so a detail bullet
does not inherit a table's literal backslash.
<!-- source: internal/le/site/commands.go -- markdownProse, commandMirrorDescription -->
<!-- source: internal/le/site/commands.go -- markdownCode, markdownCellCode, markdownCodeList -->
<!-- source: internal/le/site/equivalentdetail.go -- equivalentDetailMirror, commandPipeMirrorList, aliasMirrorList -->
<!-- source: internal/le/site/derived.go -- writeLLMSCommands -->
<!-- source: internal/le/doc/yangcontract/command_surfaces.go -- markdownInlineVisibleText, validatePrimaryMarkdownContract, validateLLMSCommandContract -->

The command directory presents the complete catalog beside a group navigation
rail. Search still offers command suggestions and jumps to a stable `cmd-`
anchor; a group selector, result count, reset action and expand/collapse actions
help narrow a long reference. Search reads the complete command row, including
arguments and pipe details. Arguments and output details use native disclosures,
and the four table columns retain the shared column controls. Every group is
open in the generated HTML, so the complete catalog and its disclosures work
without JavaScript. A direct command link opens the containing group when the
interactive directory is active. The global pipe guide and JSON download remain
available beside the generated commands.
<!-- source: internal/le/site/commands.go -- cliReferenceBody, writeCommandGroup, writeCommandFacts -->
<!-- source: website/assets/js/site.js -- initCliCatalogFilter -->

`internal/le/doc/yangcontract` publishes no page. Its unexported `renderCommandSurfaces`
writes a contract fixture into a temporary tree, and the documentation drift
gate reads that fixture and each published page with one reader, so a fixture
the reader rejects is a reader defect and a page it rejects is a page defect.
The fixture therefore carries the shape the site writes: the usage line after
the summary, the command facts after the usage line, the detail page's Ze card
as the `details` element `equivalentZeCard` writes, the detail page's pipe
labels on both detail surfaces, the command's own pipes and aliases as the
detail mirror lists them, and the `usage` segment on the `llms.txt` line. The
reader reads the mirrors' stated absences (`not declared`, `none`, the bare
`Pipes` term) as absences, and counts a command's index row once, under the
full catalog heading, though the index lists a mapped command twice. It reads the
Ze card whether the page shows it closed or open. The symbol
was exported until 2026-08-29, and a build that called it overwrote 396 pages
with the fixture.
<!-- source: internal/le/doc/yangcontract/command_render.go -- renderCommandSurfaces -->
<!-- source: internal/le/doc/yangcontract/command_surfaces.go -- validateGeneratedCommandSurfaces, htmlDescriptionAndUsage, equivalentMarkdownCommandIdentities -->

## Comparison evidence

The tables on the BGP, IGP and network OS comparison pages come from the JSON
files in `website/data/comparisons/`. Every cell shows an info button with its
source link and review date. An explanation and further sources follow when the
cell has them. The Markdown mirror carries the same text and links in the cell.

The build refuses a cell that has neither a source nor an explanation. Give an
N/A cell an explanation of why the operation does not apply to the product.
`website/AI.md` describes the fields.
<!-- source: internal/le/site/comparison.go -- comparisonCell.reviewState, comparisonCell.evidence -->

## Quality pages

`../gh-pages/quality/health/` and `../gh-pages/quality/rfc-compliance/` are
rendered from the tree being built, through the two packages that own those
numbers. Neither page computes a figure of its own.

The testing-health page reads `internal/le/test/health.Render`, which answers the
metric record and the Markdown mirror in one pass. The build hands it the RFC
corpus it has already read (`Paths.readRFCCorpus`), so the RFC metrics of this
page and the requirement ledger count one reading of the tree. The mirror it publishes is
`docs/features/test-health.md`'s own bytes, so the site is never a second author
of that document. Every figure the page itself prints is read back from the
`health` and `health_trends` sections of `data/site-facts.json`, which
`healthFacts` derives from the same record, and printed as a marked element
(`docs/architecture/site-facts.md`, "One published copy of each value").
<!-- source: internal/le/site/health.go -- renderTestHealth -->
<!-- source: internal/le/site/rfccorpus.go -- rfcCorpus, collectRFCCorpus -->

`../gh-pages/reference/rfcs/` is rendered from the same tree, and it is the one
page of the docs producer that is. Every other published Markdown source is
authored and is read from the checkout; `docs/features/rfc-status.md` is
generated from each summary's `## Meta` table and is not tracked, so the site
asks `rfc.StatusPage` for it instead. The renderer, the link rewriting and the
Markdown mirror are the docs producer's own, unchanged: only where the bytes
come from differs, and `liveDocSources` is the one table that says so.
<!-- source: internal/le/site/docs.go -- liveDocSources -->
<!-- source: internal/le/rfc/render_ledger.go -- StatusPage -->

The RFC compliance report reads `internal/le/rfc`: `Collect` for the
requirements and the test tags, `NewRenderInput` for the public ledger and the
recorded audit verdicts, and `Check` for the verdict and the open issues. The
first two come from the corpus the whole build shares (`Paths.readRFCCorpus`),
and `Check` reads the tree for itself. The report
writes `../gh-pages/data/rfc-compliance.json`, which is the same answer in
machine-readable form and is linked from the page.

`../gh-pages/quality/rfc-compliance/profiles/` is the priority tree in public:
one page per file under `standards/rfc/profiles/`, each use-case profile and each
technology aggregate, and an index listing them with the release profiles
first, then the other use cases, then the aggregates. Each index row carries
the required tier's MUST bar and overview bar, the RFC and not-walked counts,
and whether the mandatory register is complete, so a full bar beside an
unwalked RFC cannot read as done. A row's RFC count links to the compliance index with the profile's
counted RFCs named in the link (`?profile=<name>&rfc=<stem>,<stem>#rfc-list`).
There a script shows only those rows of the enrolled and not-enrolled tables,
names any listed RFC with no summary, and offers a text filter by RFC number
or title; without scripts every row stays visible. Such a link also moves both
RFC tables to the top of the page, under its title, so the reader does not
scroll past the gate cards to reach them. Above the rows, an overview
carries the MUST bar and the overview bar over the subject `all`, then a Total
row: each MUST bar section, the MUST rows not owed and the MUST total, with a
check line that adds every column before the last to the last, and the count of RFCs and
of those not walked. The filter script sets `data-ze-rfc-stems` on the
overview to the stems of the rows it shows and asks `rfc-figures.js` to fill
it again, so a profile's link reads that profile's own counts. Without
scripts the overview holds the last build's totals over every RFC listed.
Every row of both tables carries the RFC's MUST bar and overview bar, drawn
from `data/rfc/<stem>.json` as on the profile pages. The enrolled table uses
short column names, and its legend says what each counts.

A profile page carries its required tier's MUST bar and overview bar, then a
table of every count the RFC data holds for that tier: the RFCs, the
not-walked count, the mandatory register, each MUST bar segment, the rows not
owed by kind, and the SHOULD / MAY counts. Its RFCs follow, grouped by DAG
level, roots first, each with its own two bars. For a use case those are its
required RFCs, the only tier its figures count. Its optional RFCs follow in a
separate "Optional (not counted)" section with their own bars and figure
table, and so do an aggregate's members whose summary writes
`| Aggregate tier | optional |`. An RFC that is not walked shows "not walked"
in place of its bars. Every value and bar is a `data-ze-rfc` or
`data-ze-rfc-bar` element that `rfc-figures.js` fills from `data/rfc/`
(`docs/architecture/site-facts.md`, "RFC completion data"). The build writes
the last build's value inside each one as fallback text, read back from the
files it has just published, and the page's mirror states the same values
with links to those files. The producer refuses a profile whose tree rows and
published tier list different RFCs, and a page whose data file it cannot read.
The prose names the keywords each bar counts from `rfc.MandatoryKeywords` and
`rfc.OptionalKeywords`. A use case's rows also name the summary whose
`Use cases` or `Optional use cases` row declares each RFC. The `rfc-profiles`
producer reads the `profiles` of the published requirement ledger, which
`rfc.PriorityOf` fills, so a page counts what `./le rfc tree profile <name>`
counts. It refuses a ledger with no profile, and it retires a page of a profile
that no longer exists by the marker its pages carry, never by name. The
compliance index links to it under "Coverage by profile", the first section
after the gate verdict, which makes the compliance index the all-RFCs view.

A use-case page under `website/use-cases/` declares which profile measures it
by linking to that profile's page. The producer reads those links and gives
each profile page a link back to every use-case page that names it, so the
pairing is written once and the two directions cannot disagree. A link to a
profile no file under `standards/rfc/profiles/` declares refuses the build. The homepage
regression-prevention block and the Examples menu both link to the profile
index.
<!-- source: internal/le/site/rfcprofiles.go -- renderRFCProfiles, rfcProfileGroups, rfcProfileTiersAgree, rfcProfileFigures, removeRetiredRFCProfilePages, rfcProfileUseCases, rfcProfileUseCasesKnown -->
<!-- source: internal/le/site/rfcfallback.go -- loadRFCFigureSet, fillHTML, fillMirror -->
<!-- source: internal/le/site/rfcfilter.go -- rfcProfileListHref, rfcFilterHTML, rfcFilterScript, rfcIndexLegend -->

No RFC page states a ceiling or a proven percentage: every page reads its
figures from `data/rfc/`, as above.
<!-- source: internal/le/site/rfcfilter.go -- rfcListOverviewHTML, rfcListTotalColumns, rfcFigureRowCells, rfcFilterScript -->
<!-- source: internal/le/site/rfcledger.go -- rfcLedgerStem, requirementLedgerFrom -->
<!-- source: internal/le/site/rfcprofiles.go -- rfcProfileBody, rfcProfileMirror -->
<!-- source: internal/le/site/rfcdetail.go -- rfcDetailFiguresHTML, rfcDetailFiguresMirror -->

One page per RFC sits under that route, one for every summary in `standards/rfc/short/`.
The compliance page itself is the index over them: two link tables, one for the
enrolled summaries and one for the summaries that are not enrolled, so no page
of the family is reachable only through search. 39 stems carry no row in
`docs/features/rfc-status.md`, which is why the index lives here rather than on
the mirror of that page.

The compliance index opens with the enrolled RFCs' sections: the MUST bar and
the overview bar over the subject `enrolled`, its Total row and check line, and
a sentence naming the enrolled RFC count, the unwalked ones, how many of them
Ze implements (`enrolled:implemented`, the files' `implemented` flags, which
are `rfc.Implements`: the population the retired proof share took), and the
corpus behind them (`all:rfcs` summary files, every file under `standards/rfc/short/`, those
with no requirement included, so not the site facts' `rfc.summaries`, and
`all:requirements` rows). The mechanism table and the exclusion coverage carry
the same marks. The cards after it are the proof count, the gate verdict and
the semantic verdicts. The Gated MUSTs card, the Proven by test share, the
Requirement buckets tape and table, and every percentage left the index with
the owner's information-preservation approval of 2026-10-31.
<!-- source: internal/le/site/rfccompliance.go -- rfcEnrolledSectionsHTML, rfcEnrolledScope, rfcComplianceCards -->

Each detail page opens with a card grid over that RFC's own
numbers. **Scale leads, then standing**: `Gated MUSTs` and `Out
of scope`, then the counts that partition the binding population, then the proof
count. Every card carries its value, the population under it, and a sentence
saying what the measure means. `rfcCardsHTML` renders the grid for both pages
and `rfcCardsMirror` states it in both mirrors.

A detail page's Figures section carries that RFC's MUST bar and overview bar
and the same figure table a profile page carries for a tier, each a
`data-ze-rfc` or `data-ze-rfc-bar` element whose subject is the RFC's stem, so
`rfc-figures.js` fills them from `data/rfc/<stem>.json`, the file the RFC's row
on a profile page reads. The build writes the last build's values inside them,
and the mirror states the same values with a link to the file. A summary the
published index does not list refuses the build by stem. The section replaced
the attainable ceiling statement.
<!-- source: internal/le/site/rfcdetail.go -- writeRFCDetailPage, rfcDetailFiguresHTML, rfcDetailFiguresMirror -->

**The standing cards partition their population.** `rfcStanding` groups every
binding bucket into exactly one card, so the counts add up to the gated MUSTs
and a reader who adds them lands on the whole. Publishing two parts of a
four-part split once left part of RFC 4271 unexplained. The cards were
percentages until the owner's information-preservation approval of 2026-10-31. `rfcLedgerCoverage.Bucket` is the one translation
between the index's bucket keys and a stem's own counters, so the two pages
cannot publish different partitions of one idea. The proof ratio is over TAGGED
UNITS, a different population, and the sentence under the grid says so.

The `linux_limit` bucket is labeled **Linux cannot do this** and has a neutral
tone. Its obligation still binds Ze and remains unmet. It is neither proven
nor removed from any denominator. The stem coverage JSON counts it under
`linux-cannot`, separately from ordinary gaps and scope classifications; the
row's annotation names the Linux Limitations Register entry.
<!-- source: internal/le/site/rfccompliance.go -- rfcSatisfaction, rfcStanding, rfcLedgerCoverage.Bucket -->
<!-- source: internal/le/site/rfcledger.go -- rfcLedgerCoverage, rfcLedgerCoverageOf -->

The one bucket in no card is `rollup`, marked `Derived` in `rfcSatisfaction`. A
`{rollup}` row carries no obligation of its own, and `rfc.CoverageRows` never
counts it. So the bucket is outside the gated population, and it enters no
card, no tape segment and no row of the bucket table. The gate derives each
such row's state from the rows it names. `rollupDeriver.fill` writes `Requirement.Derived`
for the gate and for `rfc.NewRenderInput`, so every renderer reads the state
the gate reported.

The stem page lists those rows under `Derived from other rows`, apart from the
parts and marked as outside the population. Each row's marks carry a `derived`
mark beside the `{rollup}` reason that names its targets. The mark reads `met`,
or `gap` or `unproven` with the cause naming the target that decided it.

**A color names what the measure MEANS, never how well Ze scores on it.** Green
is a good outcome at any value, red a bad one above zero, and neither a
population nor a scope count is an outcome, so both take the neutral tone. The
number under the label already carries the performance; a color that graded as
well as labeled put an amber card on the measure that is the good news.

**The grid reads in four movements**: Positive, Negative, Neutral, Totals,
declared once in `rfcCardGroups` for the index, every RFC page and their
Markdown mirrors. A card's movement is DERIVED from its tone, `rfcCardsIn`, so
a heading and a color cannot disagree: a card under "Negative" is red because
that is the only way it lands there. A scale card declares itself with
`rfcCard.Total` and lands under "Totals", what the cards above are counted
against. A movement with no card renders nothing, heading included, so the
index, which has no total card, shows no "Totals" heading. **The grid holds measures only.** How the gate is enforced -- the
pre-commit stage count, the reproduce command, the inputs it reads, the
artifacts it publishes -- is one section, "How this is checked". `Pre-commit
gate / ON` was a card until 2026-09-01; it answers how, not where Ze stands.

**The index is written for a reader who is not a contributor.** Under the
title it carries "How to read this page", two paragraphs and a glossary that
explains each project term once (gated, tagged unit, recorded break, escaped,
lapsed, walked, each annotation kind), followed by "How compliance is
calculated" (a plain-English engineering guide covering the two headline
percentages, fault-checked tests, default-path scope vs. custom operator
overrides, superseded RFCs, exclusions, and the dated Counting history). Every
section opens with one plain paragraph saying what it shows and why it matters
to someone choosing a router. The words live in `rfcreader.go`, and each
glossary entry restates what a card, legend or section already says, so it adds
no claim of its own.
<!-- source: internal/le/site/rfcreader.go -- rfcGlossary, rfcReaderIntroHTML, rfcCalculationHTML, rfcCalculationMirror, rfcCountingHistory, rfcLeadHTML -->

**Check results leads with one plain line for each group of checks**: its
name, Passed or the number of problems, what the group verifies, and for a
failed group what that means for the figures. The groups are declared once in
`rfc.CheckGroups`, and every check `rfc.Check` runs files its findings under
one through `inGroup`, which `rfc.Finding.Check` carries, so nothing on the
page parses a message to learn which check raised it. A finding that names no
group is counted on an "Other checks" line rather than under a guess. Under the
list, a collapsed block for contributors carries the table, one row per finding:
the RFC, the requirement id linked to its own page and row, the level, what is
wrong, and the requirement's own text. Those columns come from `rfc.Finding`,
which carries the parts each check had BEFORE it formatted its line.
`CheckReport.Findings` is the one list and `Violations` is rendered from it. A
finding about a file, a ratchet or a ledger row carries no requirement and
states itself in the column it fills.
<!-- source: internal/le/rfc/checkgroups.go -- CheckGroups, inGroup -->
<!-- source: internal/le/site/rfcreader.go -- rfcCheckLines, rfcCheckLinesHTML -->

**Two mechanisms take an obligation off the gated ledger, and the index
publishes both.** `{not-applicable}` annotates a requirement that EXISTS, and
the Out of scope card carries it. An excluded site never becomes a requirement:
a reviewer walked the RFC's text sentence by sentence and declined to map that
one. The Exclusion disclosure section counts those by kind, reads the vocabulary
and each kind's meaning from `rfc.ExclusionKinds` and `rfc.ExclusionKindMeaning`,
and links every summary that used a kind to its own page where the reason is.
It states its own coverage on its face, because sign-offs exist for a minority
of summaries, and it states that `ai/rules/rfc-conformance.md` treats
`binds-another-role` as PRESUMED WRONG until justified -- publishing the largest
kind without that context would be the flattery failure one layer down.

**The kinds do not all mean the same thing, and the section splits on that.**
Five say the obligation never bound Ze. `relocated-to-spec` says the opposite:
it is real, Ze owes it, it is unbuilt, and a named spec owns it, which
`./le rfc check` verifies still reserves the requirement id. Those sit under
their own heading with the reserved id, the quoted sentence and the owning spec,
and no count sums them into "declined". The split is `ExclusionKindGroup`, so a
seventh kind lands in one group or reddens a test rather than defaulting to
scope.

**The page names where a fact is AUTHORED.** `standards/rfc/enrolled.txt`,
`standards/rfc/not-enrolled.txt` and `docs/features/rfc-status.md` are generated by
`./le rfc update` from each summary's `## Meta` table, so the published
prose names that table and the ledger reads `RenderInput.Metas` rather than the
generated copies. The enrolment and disposition renderers carry no fallback
branch: `ParseMeta` refuses a summary with no `| Enrolment |` row and refuses a
kind with no reason, and `loadRequirementLedger` refuses the state by name at
the artifact boundary rather than printing a placeholder for it.

**Every ratio is taken over the GATED population**, and no annotation takes an
obligation out of that denominator. `{not-applicable}` is scope rather than
coverage, so it is a named slice with a neutral card of its own rather than a
subtraction: removing it flattered every share above it, and the owner ruled
against that on 2026-09-02. `{lower-layer}` is a second neutral slice, added on
2026-09-03: the obligation binds Ze and a layer under Ze meets it, on state Ze
installs, so it is neither proven by Ze nor work Ze owes.
`{feature-declined}` is a third, added the same day: the obligation is
conditional on a feature the RFC makes optional and Ze does not offer, so its
condition is false and nothing is owed. That one is counted with
`{not-applicable}` in the `Out of scope` card, whose note names both kinds and
what each one says (`docs/contributing/rfc-conformance-gates.md`). That card,
and the `Not applicable, so out of scope` row of the at-a-glance table, count
only the rows the figures judged excluded (`rfcOutOfScopeValue`, reading
`rfc.StemFigures` `Mandatory.Excluded`): an annotation whose evidence fails
stays among the rows Ze owes in the figures, as exclusion unchecked
(`openSectionOf`), so neither surface calls it out of scope. The bucket
cards beside them still count the annotations, and their notes say which ones
stay owed. The gated count is the accounting total, and the bucket table states
it as the sum of the two populations. The page led with that count until
2026-09-01, when the owner called the arrangement deceptive: a count of
obligations judged reads as a count of obligations met. It stays after the
ratios, as decided then. Since 2026-11-13 it sits under its own "Totals"
heading, last, instead of under "Neutral", because a total is not a measure,
and the label no longer says "checked": the card reads "Mandatory requirements (MUST level)",
its count says how many of all the requirements the summary lists, at every
level, and its note says these are the rows `./le rfc check` holds Ze to. Every
card counted out of it ends its count line "of N mandatory requirements"
(`rfcMandatoryDenominator`), and the at-a-glance row and the bucket table's
total row take the same label (`rfcGatedCardLabel`).

The mapping from annotation kind to site bucket comes from
`rfc.AnnotationTraitsOf`, the same declaration that drives the RFC gate's
coverage and rollup rules. `rfcAnnotationBucket` reads that mapping rather than
enumerating kinds again. A kind the declaration does not know is counted as
unmapped, never silently dropped from the accounting.
<!-- source: internal/le/site/rfccompliance.go -- rfcAnnotationBucket -->
<!-- source: internal/le/site/rfcledger.go -- rfcLedgerCoverageOf -->

**The proof ratio sits immediately after the shares it corrects**, because a
test pair is not a proof. A break is observed ONCE and never re-run: what
`verifyOneDiscrimination` (`internal/le/rfc/discriminate.go`) re-checks on every
run is that nothing the red rested on has moved, so the unit still carries the
tag and the unit's behavior, the tag's claim and the producer's behavior still
hash to what the record stored. The card says that in its own words. An escape
claiming no break exists is not a proof, and neither is a LAPSED record whose
ground has moved: both are counted apart, and each appears under its own
requirement id in the proof-state section. The card also counts the tests linked
to requirements that have no fault record, meaning nobody has recorded them
failing on broken code or a reason why no such test exists: the compliance index
counts them over the enrolled RFCs, and a detail page over its own RFC.
<!-- source: internal/le/site/rfccompliance.go -- rfcProofCard, rfcLedgerTotals.Unrecorded, rfcTotalsOf -->
<!-- source: internal/le/site/rfcdetail.go -- rfcDetailCards -->

Under it the page carries the requirement table `standards/rfc/requirements/<stem>.md`
carries, cell for cell, plus the requirement text, the per-RFC coverage
counters, every declared gap (naming the test that demonstrates it, where one
does) and every gated MUST with no test, the recorded
audit verdict and its freshness, what stands behind each tagged unit, the
extraction sign-off, and where a superseded obligation now lives.

Five shapes are load-bearing on that page:

- **A requirement id is never bare.** Its own row carries the anchor
  `id="<lowercased rid>"`, and every other mention -- a coverage bucket, a gap
  row, a proof-state heading, a superseded row -- links to it and carries the
  requirement's text where the mention is a row.
- **The proof state is one row per tagged unit**, with the polarity, the test
  file, the test function, the `kind/tier` carrier and the proof state each in
  its own cell. The sentence that explains `unproven` is a legend above the
  table, stated once.
- **Prose is not a table cell, and not one blob either.** The enrolment reason
  and the public ledger's facts sit under their own headings. The public
  ledger states four labelled facts: the authored Area, then the Proof,
  Evidence and Unmet cells derived from the stem's figures, the same cells
  `docs/features/rfc-status.md` prints.
  <!-- source: internal/le/site/rfcdetail.go -- rfcPublicLedgerFacts -->
- **Every table scrolls inside its own container**, `div.rfc-table-wrap`, the
  convention `.cmd-eq-table-wrap` already holds for the command family. A test
  path is one unbreakable token, so the page body would scroll sideways without
  it.
- **The requirement's sentence LEADS its row**, always visible, with no
  disclosure. Each requirement is two rows: the anchored id and its quoted
  sentence beside it spanning the rest of the row, then the level, the section
  and the tests. The
  sentence is what the row is ABOUT and everything else is metadata on it;
  hiding the subject while showing its attributes is inside out. It stays a
  TABLE rather than a block per requirement because the Proof state section
  already renders one block per requirement, and two lists of the same shape on
  one page help nobody. The colspan comes from `rfcRequirementColumns`, so a
  column added or removed cannot leave it wrong.
- **The tests read in carrier order**: kind first, tier within a kind, then
  polarity within a group, positive before negative. So every `unit/verify` row
  comes first, then `functional/verify`, then `interop/nightly`, and a reader
  sees at a glance whether an obligation is carried by unit tests or by a
  nightly interop run. The order is `rfc.CarrierRank`, declared in
  `internal/le/rfc/carriers.go` beside the kinds and tiers it orders, so a kind
  added to the carrier table cannot sort last on this page in silence;
  `TestEveryCarrierTheVocabularyDeclaresIsRanked` holds that over the real
  table. The full order is unit, functional, editor, interop, unknown by kind,
  and verify, nightly, unrun within each. A carrier the vocabulary does not rank
  sorts after every ranked one rather than at rank zero, and an absent-polarity
  row takes the rank of the requirement's best carrier so the gap shows inside
  the group the eye is already reading.
- **The requirement id sits beside its sentence**, in a narrow left cell, with
  the sentence in a cell spanning the rest of the row.
- **One table convention for the whole family, and no opt-out.**
  `.md-content td:first-child` is bold and sticky for every table on the site,
  which reads an identity into a first column. Eight of the eleven tables this
  family renders put a LABEL there instead, so the family drops the weight for
  all of them and keeps the stickiness that earns its place in a horizontally
  scrolling container. Every table goes through `rfcTableHTML`, which is what
  makes that true by construction rather than by discipline; 228 bold rows read
  as shouting, and two conventions on one page read as an accident.
- **Each stem page proves its own arithmetic.** Its coverage table carries a
  total row saying whether the partitioning buckets account for the gated
  population, and each bucket says whether the count the gate produced and the
  membership the page names agree. The counts come from `rfc.CoverageRows` and
  the membership from a second walk over the same requirements, so the two can
  disagree; the index carries the same shape of check against the gate's own
  gated total.
- **A page for a summary the gate does not hold never says it does.**
  `evaluate` (`internal/le/rfc/check_core.go`) skips every requirement of an
  un-enrolled RFC, so on those pages the population card reads "Mandatory
  requirements (MUST level), not checked", names what the summary DECLARES, and
  states that the gate holds none of it.
- **An un-enrolled kind is published with its meaning.** The five enrolment
  dispositions are `non-normative`, `backlog`, `blocked`, `source-restricted`
  and `out-of-scope`. The last says the extraction is DONE and the owner
  declined the feature, which is a scope decision rather than a conformance
  gap, and its public row may read only `Future` or `Unsupported`. A summary
  whose implementation takes it out of the count instead publishes
  `third-party` or `foundation` and its implementation reason. The declined
  index's rows and counts use the same `Meta.Disposition` as its reader;
  each kind's sentence comes from `rfc.DispositionKindMeaning`.
- **Retiring a page is keyed on the marker this family writes**, never on a
  directory name absent from the live set. The output of a real build is the
  `../gh-pages` checkout, so a name test would delete any directory under
  `quality/rfc-compliance/` that another producer or an author put there.
- **The tests are a grid of divs**, one row per citation: the polarity, the kind
  and tier, then the test. The TIER LEADS, because a fixed-width token in front
  of a variable-width name wraps cleanly and lets the tiers align down the page.
  Divs rather than a nested table: a table inside a cell inherits the outer
  table's width pressure, which is what the restructure exists to remove. The
  block carries table roles so a screen reader meets data rather than a run of
  text, and it stacks per citation on a narrow viewport. A polarity with no test
  keeps its row and says so, because an absent polarity is a disclosed fact and
  a missing row reads as an oversight.
- **There is no Note column.** It carried four marks and each went where it
  explains something. The `{kind} reason` annotation and the nightly-only mark
  render beneath the tests they explain. The audit verdict and the superseded
  pointer are already rendered per requirement id under Proof state and
  Superseded, so they are not repeated. That was measured before the column
  went, not assumed: all 4 audit marks and all 310 superseded marks had those
  homes, while 374 of 375 `{single-polarity}` reasons and 14 of 851
  `{not-applicable}` reasons had none, which is why the annotation is rendered
  rather than dropped. `TestNothingTheNoteCarriedWasLost` holds it.
- **The Markdown mirror diverges here, and has to.** Markdown cannot nest a
  table inside a cell, so the mirror keeps labeled lines with the tier still
  leading each citation. Same population, same order, one shape it can express.

**A test is cited by NAME, never by the file it lives in.** The page printed
`internal/component/bgp/message/rfc4271_test.go` beside
`TestRFC4271MarkerAllOnesOnSend` until 2026-09-01; the path is machinery,
the link already resolves to the exact line, and the path cost width and gave
nothing. `internal/le/site/rfccitation.go` renders all three shapes: a Go test
and an interop checker by their function, a `.ci` or `.et` scenario by its own
file name, because the scenario IS the file. The whole path stays reachable as
the link's `title`, and as the link target in the mirror. Where TWO units on one
page share a test name -- three such collisions exist in this corpus, all three
with both units on one page -- the package directory is prefixed to both, and
only there, because rendering two different tests identically is the one thing
that change must not do.

The citations are built from the tagged units rather than from the shard's own
markdown, so the file, the line and the carrier are read as fields.
`TestEveryShardCitationIsATaggedUnit` holds that the two populations agree, over
10,768 cells.

Two links leave the page. A proof-state row links the TEST, not the path, to
`blob/main/<file>#L<line>` built from the line `rfc.Tag` records, so a reader
lands on the assertion. `repositoryBlobURL` and `repositoryLineURL`
(`internal/le/site/rfcmarkup.go`) answer every such URL, for this family and for
the documentation renderer, so the repository is spelled once.

The card colors are a vocabulary of four: `ok`, `neutral`, `warn`, `bad`. Every
card declares the RULE that chose its tone beside the tone, and
`rfcToneLegendHTML` publishes those rules under the grid. A number with no good
or bad direction -- a population, for instance -- takes `neutral` and gets no
color, because a color on a number is a verdict.

A total card keeps the `neutral` tone but is not drawn as a neutral measure.
`rfcCardLook` derives its class from `rfcCard.Total`, not from a fifth tone:
`rfc-total-card` is the style guide's inset surface (`--bg-soft`, a 1px
`--line-strong` outline all round, no shadow, no colored edge). On a grid that
carries one, the legend adds "An outlined card with no colored edge, under
Totals, is a total the other cards are counted against, not a measure." and
the card's row reads `outlined`. The Markdown mirror has no color, so the
"Totals" heading sets the card apart there and the mirror's legend states the
same sentence.

The index page carried a requirement bucket tape and table until 2026-10-31;
the enrolled RFCs' sections replaced them (AC-13).

A section with nothing to show says so in one sentence. An omitted section and
an empty one read the same to a reader, and only one of them is a fact.

The gate verdict on the index page is a status block, `div.rfc-verdict`, tinted
by the same tone vocabulary as the cards. It was a `<pre>` block until
2026-09-01, which gave a one-line verdict terminal styling and the copy button
`website/assets/js/site.js` attaches to every `pre`; both told a reader to paste
a status into a shell. The invocation that reproduces the check is the only
thing on that block a reader runs.

The disclosure is FULL, by owner ruling of 2026-09-01. A gated MUST with no
test, an audit verdict of `weak`, `wrong` or `unimplemented`, a verdict that is
stale or shifted, a tagged unit with no discrimination record, and a `no-break`
record are each named on the page under the requirement id they belong to. A
count may accompany the list and never stands in for it.

For a partial requirement, the proof block states that the records cover only
scoped tag claims and give zero whole-requirement credit. The compliance index
publishes no proof percentage: its sections count the MUST rows of the walked
enrolled RFCs. The homepage RFC card states two, from
`rfc.ImplementedSectionsOf` through the site facts, by owner ruling of
2026-11-23 (`website/AI.md`, "Owner rulings"). Both use the same verified
requirements from the reviewed RFCs Ze implements, including those met by
the operating system. The first divides them by the mandatory requirements of
what Ze builds. The second includes requirements for features Ze has yet to
build in its denominator. "Homepage evidence cards" describes the two bars
and the report link. A row not owed (not applicable, declined, OS blocked) is on neither side,
and a row counts not owed only when its evidence passes the exclusion evidence
check (`docs/contributing/rfc-conformance-gates.md`).
The gated-binding partition still spans every implemented RFC, walked or not,
and every row in it, so its total exceeds the card's denominator. Rollup rows
belong to neither count. These figures come from the native RFC collector, not
hand-maintained totals.
<!-- source: internal/le/rfc/implemented.go -- ImplementedSectionsOf, ImplementedSections.ProvenPercent, ImplementedSections.ProvenBuiltPercent -->
<!-- source: internal/le/site/homebody.go -- homeTemplate -->

The input is `../gh-pages/data/rfc-requirements.json`, derived once per build by
`publishRFCLedger` before any producer runs, in the way the plugin registry and
the command catalog already are. Beside the per-stem entries it carries the
dependency graph (`graph`: nodes with level, cycle and both figures, edges with
their kind) and one priority tree per profile (`profiles`), from
`rfc.PriorityOf` over the same render input. It is one reading of the checkout through
`rfc.Collect` and `rfc.NewRenderInput`. It never calls `rfc.Check`, which is a
second full pass that also type-checks every tagged package; the aggregate page
pays for that once and publishes the verdict it answers.

Two figures the retired renderer published are gone rather than ported. It
counted a per-check error total, which the Go gate does not answer: it returns
one list of open issues, and the page publishes that list. It also grepped a
marker string out of a hook file, a Makefile target and a status script, all
three of which were deleted with the interpreter, to claim an agent guard was
ON. The page states the live verification wiring instead, read from the declared
pre-commit stage population.
<!-- source: internal/le/site/health.go -- renderHealth -->
<!-- source: internal/le/site/rfccompliance.go -- collectRFCCompliance -->
<!-- source: internal/le/site/rfcledger.go -- collectRequirementLedger -->
<!-- source: internal/le/site/rfcdetail.go -- writeRFCDetailPage -->
<!-- source: internal/le/site/rfcevidence.go -- rfcProofHTML -->
<!-- source: internal/le/site/rfcmarkup.go -- rfcTableHTML -->
<!-- source: internal/le/verify/engine/stages.go -- fullStages -->

## Facts

What GitHub's hosting answers and allows, and what the website branch holds,
as observed. The homepage router lab reads files from a second GitHub Pages
site (`third_party/unkernel/README.md`), so these answers decide what a page
and a browser guest can fetch, and what a workflow that builds that site can
use.

| Fact | Source | Status | Date |
|------|--------|--------|------|
| The GitHub Pages response for `https://ze-software.net/` carries `access-control-allow-origin: *` and no `Access-Control-Expose-Headers`; the same page requested with `Accept-Encoding: gzip` is answered with `content-encoding: gzip`. | https://ze-software.net/ 2026-12-16 response-headers | verified: `curl -4 -sSI https://ze-software.net/` answered HTTP/2 200 from server GitHub.com with `access-control-allow-origin: *` and no `access-control-expose-headers` header, first in the session that opened `spec-router-lab-nightly-ze` on 2026-12-15 and again on 2026-12-16; on 2026-12-16 the same request with `-H "Accept-Encoding: gzip"` carried `content-encoding: gzip` | 2026-12-16 |
| A GitHub Release asset download carries no CORS header: the `github.com/<owner>/<repo>/releases/download/<tag>/<file>` URL answers 302 to `release-assets.githubusercontent.com`, and neither that redirect nor the 200 answer carries `access-control-allow-origin`, even when the request sends an `Origin` header. | https://github.com/cli/cli v2.63.0 releases/download/v2.63.0/gh_2.63.0_checksums.txt | verified: first checked in the session that opened `spec-router-lab-nightly-ze` on 2026-12-15; on 2026-12-16 `curl -4 -sSIL -H "Origin: https://ze-software.net" https://github.com/cli/cli/releases/download/v2.63.0/gh_2.63.0_checksums.txt` answered 302 then 200, with no `access-control-allow-origin` on either response | 2026-12-16 |
| Before the first Pages deployment of `ze-software/nightly`, its custom domain `nightly.ze-software.net` answers plain HTTP with 404 and HTTPS with GitHub's default certificate (subject `*.github.io`, carrying no name for the custom domain), so an HTTPS client refuses the connection. | https://nightly.ze-software.net/ 2026-12-16 TLS-certificate | verified: on 2026-12-16 `curl -4 -sS http://nightly.ze-software.net/` answered 404, `curl -4 -sS https://nightly.ze-software.net/` failed with "no alternative certificate subject name matches target host name", and `openssl s_client -servername nightly.ze-software.net` showed subject `CN = *.github.io` with the names `*.github.com`, `*.github.io`, `*.githubusercontent.com`, `github.com`, `github.io` and `githubusercontent.com` | 2026-12-16 |
| GitHub did not issue the Pages custom domain's own HTTPS certificate after the repository's first Pages deployment; clearing the custom domain and setting it again through the Pages API started the request, and the certificate was approved within minutes. | https://nightly.ze-software.net/ 2026-12-16 TLS-certificate | verified: the first deployment did not settle it. Run 49876151694 of `ze-software/nightly` deployed the placeholder page at 18:55 UTC on 2026-12-16; at 19:32 UTC `curl -sS http://nightly.ze-software.net/` answered 200 with `Access-Control-Allow-Origin: *`, `curl -sS https://nightly.ze-software.net/` still failed with "no alternative certificate subject name matches target host name", and `gh api repos/ze-software/nightly/pages` showed no `https_certificate` and `https_enforced: false`. At 22:19 UTC the same day the main session found it still unsettled: `curl -4 -sSI https://nightly.ze-software.net/` failed with "SSL: no alternative certificate subject name matches target host name 'nightly.ze-software.net'", `openssl s_client` showed subject `CN = *.github.io` (notBefore Nov 28 23:45:45 2026, notAfter Feb 26 23:45:44 2027), and the same request with `-k` answered HTTP/2 200. Settled on 2026-12-17: at about 00:02 UTC, on the owner's order, `gh api -X PUT repos/ze-software/nightly/pages -F cname=` and then `-f cname=nightly.ze-software.net`; `https_certificate` went from none to `authorization_pending`, `authorized` and, by 00:07:38 UTC, `approved` (expires 2027-03-16); `curl -4 -sSI https://nightly.ze-software.net/` answered HTTP/2 200 with `access-control-allow-origin: *`, and `openssl s_client` showed subject `CN = nightly.ze-software.net`, issuer Let's Encrypt YR2, notBefore Dec 16 23:08:54 2026. `https_enforced` was then set to true; `http://nightly.ze-software.net/` answers 301 to the HTTPS address | 2026-12-17 |
| A Pages workflow whose one job runs `actions/upload-pages-artifact` and then `actions/deploy-pages` can fail to deploy: the upload succeeds, and the deploy step that follows it in the same job finds no artifact; a rerun of the same job deploys. The cause is not known. GitHub's starter `pages/static.yml` uses that one-job layout, and its `pages/jekyll-gh-pages.yml` uploads in a `build` job and deploys in a `deploy` job that `needs: build`. | https://github.com/ze-software/nightly 64c1dbd .github/workflows/pages.yml, https://github.com/actions/starter-workflows e3c451d60f pages/static.yml, https://github.com/actions/starter-workflows e3c451d60f pages/jekyll-gh-pages.yml | verified: on 2026-12-16 the first attempt of run https://github.com/ze-software/nightly/actions/runs/49876151694 (18:47 UTC, job `deploy`, `upload-pages-artifact@fc324d35` then `deploy-pages@368f8252`) logged the upload's success, then "Fetching artifact metadata for "github-pages" in this workflow run", "Found 0 artifact(s)" and `No artifacts named "github-pages" were found for this workflow run`, and failed; its second attempt (18:55 UTC, the same job) succeeded and created deployment 8610100805 in `github-pages`. The two starter files were read through `gh api repos/actions/starter-workflows/contents/pages/` the same day | 2026-12-16 |
| A GitHub Pages deployment is created for one repository from an Actions artifact of that same repository, which holds the site's static files, so a workflow publishes only the Pages site of the repository it runs in. | https://docs.github.com/en/rest/pages/pages 2026-12-16 create-a-github-pages-deployment | verified: read on 2026-12-16 in GitHub's REST documentation, "Create a GitHub Pages deployment": "Create a GitHub Pages deployment for a repository."; its `artifact_id` is "The ID of an artifact that contains the .zip or .tar of static assets to deploy." and "The artifact belongs to the repository." | 2026-12-16 |
| Publishing a Pages site from a GitHub Actions workflow takes the site from an uploaded artifact and needs no branch holding the built files. | https://docs.github.com/en/pages/getting-started-with-github-pages/configuring-a-publishing-source-for-your-github-pages-site 2026-12-16 publishing-with-a-custom-github-actions-workflow | verified: read on 2026-12-16 in GitHub's Pages documentation: a workflow is the choice when you "do not want a dedicated branch to hold your compiled static files", and it should "Use the actions/upload-pages-artifact action to upload the static files as an artifact" | 2026-12-16 |
| A Pages deployment from an Actions artifact replaces the whole published site and adds no commit to any branch: a file the previous artifact held and the new one lacks is no longer served. | https://docs.github.com/en/pages/getting-started-with-github-pages/using-custom-workflows-with-github-pages 2026-12-16 artifact | unverified: GitHub's documentation, read on 2026-12-16, describes the artifact ("a compressed `gzip` archive containing a single `tar` file") and states neither part; settles on the first two deployments of `ze-software/nightly`, when `git ls-remote https://github.com/ze-software/nightly` lists the same refs before and after each, and a file only the first artifact held answers 404 after the second | 2026-12-16 |
| GitHub Pages answers a CORS preflight with 405 and no `Access-Control-Allow-*` header. | https://ze-software.net/ 2026-12-16 OPTIONS-preflight | verified: on 2026-12-16 `curl -4 -sSI -X OPTIONS -H 'Origin: https://example.org' -H 'Access-Control-Request-Method: GET' -H 'Access-Control-Request-Headers: range' https://ze-software.net/` answered `HTTP/2 405` from `server: Varnish` with no `access-control-allow-origin`, `access-control-allow-methods` or `access-control-allow-headers` header | 2026-12-16 |
| GitHub Pages serves a `.mjs` file with `content-type: text/javascript; charset=utf-8` and `access-control-allow-origin: *`. | https://ze-software.net/assets/router-lab/web.mjs 2026-12-16 response-headers | verified: on 2026-12-16 `curl -4 -sSI https://ze-software.net/assets/router-lab/web.mjs` answered `HTTP/2 200` with `content-type: text/javascript; charset=utf-8` and `access-control-allow-origin: *`, and `assets/router-lab/web/worker.mjs` answered with the same content type | 2026-12-16 |
| GitHub Pages answers a stylesheet, a `.mjs` module and a `.wasm` file alike with `cache-control: max-age=600`, an `etag` and a `last-modified` header, so a browser may reuse a file it fetched for up to ten minutes without asking again. | https://ze-software.net/assets/site.css 2026-12-16 response-headers, https://ze-software.net/assets/router-lab/web.mjs 2026-12-16 response-headers, https://ze-software.net/assets/router-lab/unkernel.wasm 2026-12-16 response-headers | verified: on 2026-12-16 `curl -4 -sSI` of each of the three URLs answered `HTTP/2 200` with `cache-control: max-age=600`, an `etag` (`"6b172d5a-2ed8c"`, `"6b172d5b-16cc"`, `"6b172d5a-2ec4f8f"`) and a `last-modified` of Mon, 07 Dec 2026; the stylesheet's `expires` was ten minutes after its `date` | 2026-12-16 |
| Across every commit of the website branch `gh-pages` (tip 0d6585feb0), 120 distinct blobs have been stored under `assets/router-lab/`, totalling 51,670,180 bytes; the one `unkernel.wasm` blob is 49,041,295 bytes and the two `image-sizes.json` blobs are 244 bytes each, so every other file of that directory's history totals 2,628,397 bytes. | 0d6585feb0 | verified: on 2026-12-16 in the `../gh-pages` checkout at 0d6585feb0, `git rev-list --all --objects -- assets/router-lab/ \| git cat-file --batch-check='%(objecttype) %(objectname) %(objectsize) %(rest)'`, keeping the blob lines whose path starts `assets/router-lab/` and counting each object once, gave 120 blobs summing to 51,670,180 bytes; `git log --oneline -- assets/router-lab/unkernel.wasm` names one commit, 0d6585feb0 | 2026-12-16 |
| Asked with `Accept-Encoding: gzip, br`, GitHub Pages answers a `.wasm` file, a `.mjs` module, a 6,867-byte `.json` file and a `.txt` file with `content-encoding: gzip`, and a 244-byte `.json` file and a 15-byte file served as `application/octet-stream` with no `content-encoding`; asked with no `Accept-Encoding`, it answers the same `.wasm` and `.txt` files uncompressed. | https://ze-software.net/assets/router-lab/unkernel.wasm 2026-12-16 response-headers, https://ze-software.net/assets/router-lab/web.mjs 2026-12-16 response-headers, https://ze-software.net/data/audience.json 2026-12-16 response-headers, https://ze-software.net/llms.txt 2026-12-16 response-headers, https://ze-software.net/assets/router-lab/image-sizes.json 2026-12-16 response-headers, https://ze-software.net/CNAME 2026-12-16 response-headers | verified: on 2026-12-16 `curl -4 -sSI -H 'Accept-Encoding: gzip, br'` answered `unkernel.wasm` (`application/wasm`) with `content-encoding: gzip` and `content-length: 42786763`, `web.mjs` (`text/javascript; charset=utf-8`) with `content-encoding: gzip` and 2006, `data/audience.json` (6,867 bytes in `../gh-pages`, `application/json; charset=utf-8`) with `content-encoding: gzip` and 1776, `llms.txt` (`text/plain; charset=utf-8`) with `content-encoding: gzip` and 66571, `image-sizes.json` (`application/json; charset=utf-8`) with no `content-encoding` and 244, and `CNAME` (`application/octet-stream`) with no `content-encoding` and 15; `curl -4 -sSI` with no `Accept-Encoding` answered `unkernel.wasm` with 49041295 and `llms.txt` with 341537, neither carrying `content-encoding`. The website publishes no `.gz` file (`git ls-files` in `../gh-pages` lists none), so no gzip archive was measured | 2026-12-16 |
| GitHub Pages serves a `.tar.gz` file and a `SHA256SUMS` file of a few hundred bytes with no `content-encoding`, whatever `Accept-Encoding` the request sends. | https://nightly.ze-software.net/ 2026-12-16 response-headers | unverified: the website publishes no gzip archive and no extensionless text file of that size, and Pages compresses some files of a type and not others (the row above: a 6,867-byte `.json` compressed, a 244-byte one not); settles when a test `.tar.gz` and a test `SHA256SUMS` deployed to `ze-software/nightly` are each asked with `curl -4 -sSI -H 'Accept-Encoding: gzip, br'` and answer with no `content-encoding` | 2026-12-16 |
| A standard GitHub-hosted Linux runner of a public repository (`ubuntu-latest` and `ubuntu-24.04` on x64, `ubuntu-24.04-arm` on arm64) has 4 processors, 16 GB of memory and 14 GB of SSD storage, and each job on a GitHub-hosted runner may run for up to 6 hours. GitHub states the storage size, not the free space the runner image leaves. | https://docs.github.com/en/actions/reference/runners/github-hosted-runners 2026-12-16 standard-github-hosted-runners-for-public-repositories, https://docs.github.com/en/actions/reference/limits 2026-12-16 existing-system-limits | verified: read on 2026-12-16 in GitHub's documentation. "GitHub-hosted runners", the table "Standard GitHub-hosted runners for public repositories" under the columns "Processor (CPU)", "Memory (RAM)", "Storage (SSD)": "Linux 4 16 GB 14 GB x64" (`ubuntu-latest, ubuntu-24.04, ubuntu-22.04, ubuntu-26.04`) and "Linux 4 16 GB 14 GB arm64" (`ubuntu-24.04-arm, ubuntu-22.04-arm, ubuntu-26.04-arm`); the page states no free-space figure. "Actions limits", "Existing system limits", for all GitHub-hosted runners: "Each job in a workflow can run for up to 6 hours of execution time." | 2026-12-16 |
| GitHub Pages limits a published site to 1 GB and fails a deployment that takes longer than 10 minutes; it sets a soft bandwidth limit of 100 GB a month and may answer a request with HTTP 429 under its rate limits; its soft limit of 10 builds an hour does not apply to a site published by a custom GitHub Actions workflow. | https://docs.github.com/en/pages/getting-started-with-github-pages/github-pages-limits 2026-12-16 usage-limits | verified: read on 2026-12-16 in GitHub's documentation, "GitHub Pages limits", "Usage limits": "Published GitHub Pages sites may be no larger than 1 GB."; "GitHub Pages deployments will timeout if they take longer than 10 minutes."; "GitHub Pages sites have a soft bandwidth limit of 100 GB per month."; "GitHub Pages sites have a soft limit of 10 builds per hour." and "This limit does not apply if you build and publish your site with a custom GitHub Actions workflow."; rate limits "may apply", answered with an HTTP status code of 429 | 2026-12-16 |
| The website branch `gh-pages` (tip 0d6585feb0) holds 321 commits and 101,530 objects totalling 7,082,098,596 bytes uncompressed; packed in the Ze checkout they take 209,333,691 bytes, and in the separate `../gh-pages` clone, packed less tightly, 341,041,447 bytes. That clone's 1.01 GiB pack also holds the Ze `main` history. | 0d6585feb0 | verified: on 2026-12-16 in the Ze checkout, `git rev-list --count origin/gh-pages` gave 321, and `git rev-list --objects origin/gh-pages \| cut -d' ' -f1 \| git cat-file --batch-check='%(objecttype) %(objectsize) %(objectsize:disk)'`, summed, gave 101,530 objects, 7,082,098,596 bytes and 209,333,691 bytes on disk; the same command in `../gh-pages` (a separate clone, `git rev-parse --git-common-dir` answering `.git`) gave 341,041,447 bytes on disk; there `git count-objects -vH` reported `size-pack: 1.01 GiB` over 22 packs, and `git rev-list --all --objects`, which reaches `main` and the dependabot branches as well, summed to 834,749,027 bytes on disk | 2026-12-16 |
