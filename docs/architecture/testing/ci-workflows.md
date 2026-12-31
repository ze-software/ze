# What Actually Runs Each Suite

Validation runs on GitHub Actions (`.github/workflows/`). The repository lives
at github.com/ze-software/ze and is pushed nowhere else. GitHub's
`ubuntu-latest` grants the root and `CAP_NET_ADMIN` the integration suites
need. A unit test that needs kernel privilege does not use that root: it runs
in a user namespace of its own (`userns.Enter`), so it runs the same way on a
developer host.
<!-- source: internal/test/userns/userns_linux.go -- Enter, childSetup, childFailure -->

## Where each suite runs

| Suite | Workflow and job | Trigger | Blocking |
|-------|------------------|---------|----------|
| Every native verification stage. The job reads its list from `./le verify list full` and runs each stage as a native action | `verify.yml`, job `verify` | push and pull_request, except the push of a tag that starts with `vpp-`, which publishes VPP's files and holds a commit its branch push verified | yes |
| `./le test fuzz run` | `evidence-nightly.yml`, job `fuzz` | schedule `17 3 * * *` | advisory |
| `./le test integration docker-peers`: every package test tagged `docker`, on the hosted runner's own Docker, since no container runs Ze | `evidence-nightly.yml`, job `docker-peers` | schedule | advisory |
| `./le test integration live-rpki`, against a real stayrtr on the hosted runner's own Docker | `evidence-nightly.yml`, job `live-rpki` | schedule | advisory |
| `./le build memory-library check`: compiles the library of a program started from memory again with the pinned zig, compares the bytes with the committed files, and runs its C tests | `evidence-nightly.yml`, job `memory-library` | schedule | advisory |
| `./le test integration kernel-module`, `iface`, `fib`, `firewall`, `traffic`, `gtsm`, `as112`, `geodns`. `kernel-module` needs the hosted runner's vendor kernel and skips on Ze's, and `geodns` needs BIND's `dig`, which the QEMU guest image lacks | `evidence-nightly.yml`, job `integration`, under `sudo` | schedule | advisory |
| `./le test integration interop`, inside `./le test qemu docker-lab` | `evidence-nightly.yml`, job `interop` | schedule | advisory |
| `./le test integration interop-ipsec`, inside `./le test qemu docker-lab` | `evidence-nightly.yml`, job `ipsec-interop` | schedule | advisory |
| `./le test integration interop-radius`, inside `./le test qemu docker-lab` | `evidence-nightly.yml`, job `radius-interop` | schedule | advisory |
| `./le test deployment docker-l2tp-ppp`, inside `./le test qemu docker-lab` | `evidence-nightly.yml`, job `l2tp-interop` | schedule | advisory |
| `./le test deployment docker-pppoe-accel`, inside `./le test qemu docker-lab` | `evidence-nightly.yml`, job `pppoe-interop` | schedule | advisory |
| `./le test qemu all`, inside a guest booting the runtime kernel. Its integration phase is where the iface package's PPPoE client end-to-end tests reach a verdict | `qemu-nightly.yml`, job `needs-linux` | schedule `43 4 * * *` | advisory |
| The LDP, IS-IS and VRRP protocol labs, each inside `./le test qemu run`. The LDP and IS-IS guests run a test binary the job builds before they boot | `qemu-nightly.yml`, job `protocol-labs` | schedule | advisory |
| The L2TP appliance proof, the accel-ppp lab and the traffic-usage eBPF proof, plus the PPPoE suite and the plugin namespace subset (ASPA, RFC 2545 replay, route policy and system-RIB placement) inside `./le test qemu docker-lab harness` | `qemu-nightly.yml`, job `runtime-kernel-labs` | schedule | advisory |
| `./le perf track --check` against `test/perf/history/ze.ndjson` | `perf-nightly.yml`, job `perf-regression-check` | schedule `42 3 * * *` | advisory | <!-- doc-links: ignore (the history is recorded on the owner's Mac and committed when available; an absent or empty history, or one with fewer than two runs, fails this job) -->
| `./le verify deps vulnerability` | `govulncheck.yml` | schedule `37 5 * * *` | advisory |
| CodeQL | `codeql.yml` | push, pull_request, schedule `21 16 * * 3` | as configured by the action |
| Re-applying the vendor patches (`internal/le/vendorpatch/patches`) that a Dependabot Go update drops, then dispatching `verify.yml` on the patched commit | `dependabot-vendor-patches.yml`, job `apply` | push to `dependabot/go_modules/**` by Dependabot | yes: a patch that no longer applies fails it |
| The nightly development build, in the repository `ze-software/nightly`, not this one. Job `ze` runs `./le build preview run` and `./le build preview check` on Ze's `main`, then `install-toolchain.sh` for the `llvm-strip` that `third_party/unkernel/nightly.py publish-ze` strips the router lab's arm64 copy with, then `publish-ze`; job `router-lab` runs `install-toolchain.sh`, `build-image.sh` and `nightly.py publish-router-lab` when the lab build identity changed; job `site` copies every project not rebuilt from the live site with `nightly.py carry-forward` and writes the root index, and job `deploy` deploys it to `https://nightly.ze-software.net/`, only when a project's `SHA256SUMS` changed | `nightly.yml` of `ze-software/nightly`, jobs `source`, `ze`, `router-lab`, `site`, `deploy` | schedule `29 2 * * *`, and `workflow_dispatch` with an optional Ze commit | advisory: a failed project keeps its live files, and the run fails |

`./le test qemu appliance-ota` is a manual appliance-delivery proof, outside
the scheduled populations above. It builds two credentialed images, performs
a real update and reboot, and checks persistent configuration and previous-slot
recovery. Run it for changes to the appliance update path; a reboot-only
crash-capture result does not cover this behavior.
<!-- source: internal/le/test/qemu/actions.go -- runApplianceOTAHere -->
<!-- source: internal/le/test/qemu/install_ota.go -- executeApplianceOTA -->

`./le test qemu appliance-storage` is a manual appliance proof too, outside the
scheduled populations. It is for changes to how an appliance grows its
persistent storage: an image copied to a larger disk boots, `ze doctor` reports
the storage smaller than its disk (`doctor-storage-not-grown`),
`show host | storage | json` reports `not-grown`, `request system storage grow`
grows it idempotently, the doctor finding clears, and the grown sizes survive a
reboot. It self-skips when QEMU is absent, and no scheduled job calls it.
<!-- source: internal/le/test/qemu/install_storage_grow.go -- runApplianceStorageHere, executeApplianceStorage -->

"Advisory" means only that the job does not block a push. A job that fails
before its first test is broken, not advisory: nothing it would have run is
judged until it is fixed. A step a job cannot run without (a binary it builds,
a restriction it lifts) is pinned by a test in `internal/le/workflowcheck`,
which goes red when the step leaves the workflow.
<!-- source: internal/le/workflowcheck/qemu_guest_binaries_test.go -- TestQEMUNightlyBuildsEveryGuestDaemon -->
<!-- source: internal/le/workflowcheck/docker_peers_userns_test.go -- TestDockerPeersLiftsTheUsernsRestrictionBeforeItsTests -->
<!-- source: internal/le/workflowcheck/docker_peers_seed_test.go -- TestDockerPeersSeedsContainerImagesBeforeItsTests -->

### CodeQL's Go population

The Go job selects the patched GOROOT with `./le go stdpatch goroot` and builds
the distro, appliance and setup tag contexts. The tree comes from le rather
than from the bootstrap generator because the build step runs `./le` too: the
generator run first made `cache/` a real directory, the launcher moved it aside
to link `cache/` to `~/.cache/ze`, and the exported GOROOT went with it (run
42915194844). Started first, le makes `cache/` the link before the tree is
written behind it. CodeQL initializes after that step, against the Go
executable the traced builds use, so its Go-path capture and tracing wrapper
see the patched toolchain.

`CGO_ENABLED=0` binds the extraction contexts, not the GOROOT selection. The
prepare, build and check steps set it because cgo build constraints decide
which files a package holds, so the prepared population, the traced builds and
the checked database must agree on it, and `codeql_build` refuses any other
assignment. The selection step compiles nothing: it lists the standard library
under both cgo settings itself, and the launcher builds le with cgo off
whatever the caller sets.
<!-- source: .github/workflows/codeql.yml -- Select the patched Go standard library, Initialize CodeQL -->
<!-- source: internal/le/go/stdpatch/gen/tree.go -- listStdlib, embedSet -->
<!-- source: internal/le/repo/codeql/context.go -- CGO_ENABLED -->
<!-- source: le -- ensure_cache_link, build_le -->

Each build passes its actual tag argument to
`./le repo codeql packages tags '<tags>'`; no second tag list or authored-root
list supplies the population. The native selector derives package directories
from tracked Go files in that complete Go build context. Vendor, the
`third_party/gokrazy/modcache` cache, `testdata`, root tool pins, ruleguard data and the
separate-module plugin example are explicit classifications. Unsupported
tracked forms refuse rather than disappear.

Before returning any package arguments, the selector runs strict
`go list -deps` for those roots in the same context and checks canonical package
and source paths. A direct cache root, or an authored dependency or source
symlink resolving into `third_party/gokrazy/modcache`, refuses before the traced build.
The workflow checks the selector's exit status and refuses an empty answer;
there is no `./...` fallback. `paths-ignore` is not extraction evidence.

Before initialization, `./le repo codeql prepare file <manifest> tags ze_setup`
reserves a new manifest, identifies the tracked
`test/codeql/authored_sentinel.go` and creates one tiny sentinel in its own
`third_party/gokrazy/modcache/codeql-extraction-*` directory. It calls the same `Guard` with
that exact cache package and saves the actual refusal, source paths, hashes and
tag context. An occupied manifest refuses before any cache input is created.
The authored package is independent of the launcher bootstrap; only the normal
tracked build population selects it.

After the normal security analysis and upload,
`./le repo codeql check file <manifest> database <database> executable <codeql>`
uses the database and executable reported by the pinned CodeQL actions. It
checks manifest confinement and both source hashes before invoking CodeQL, then
queries every extracted `GoFile` for relative and absolute paths. Files without
a repository-relative path remain in the absolute-path check. The CSV decoder
checks every row through the existing canonical cache boundary, including older
cache files and aliases, before requiring the exact authored sentinel. Empty,
malformed and unresolved answers refuse rather than certify exclusion. The
source hashes are checked again before a successful report is saved.

The query and its tiny QL pack live in a new task-owned directory beside the
manifest. The pack resolves the Go library already in the selected CodeQL
bundle; the checker installs or downloads nothing and a missing library fails
the query. The bundle is the directory that holds the selected executable: the
CodeQL bundle archive unpacks to one `codeql/` directory with the `codeql`
executable and `qlpacks/` side by side, so the tool cache path
`.../CodeQL/<version>/x64/codeql/codeql` reads its library from
`.../x64/codeql/qlpacks/codeql/go-all`. A `qlpacks` that resolves outside that
directory refuses. Compilation caches and intermediate BQRS are removed when
the check ends. The workflow retains only the manifest, query, pack, decoded
CSV and report in `codeql-go-extraction-proof`, with a 14-day artifact
lifetime.
<!-- source: internal/le/repo/codeql/extraction_check.go -- extractionBundlePacks -->

Local fixture builds and synthetic CodeQL-process answers prove these native
admission and checking boundaries. Actual extraction remains proved only by a
successful CI Go database check on the named commit; no local selector result
or synthetic CSV discharges that evidence debt. A manual run keeps its manifest,
owned cache sentinel and small proof directory until that run's evidence is
reviewed, then removes those exact task-owned paths. It never removes another
cache entry or copies the full database as a proof artifact.
<!-- source: internal/le/repo/codeql/population.go -- Select, Guard -->
<!-- source: internal/le/repo/codeql/extraction_prepare.go -- PrepareExtraction -->
<!-- source: internal/le/repo/codeql/extraction_check.go -- CheckExtraction -->
<!-- source: .github/workflows/codeql.yml -- Build Go shipped feature combinations -->
<!-- source: .github/workflows/codeql.yml -- Prepare Go extraction evidence, Check Go extraction evidence, Retain Go extraction evidence -->

### What CodeQL leaves out

`paths-ignore` leaves out `third_party/gokrazy/modcache` (downloaded Go modules) and
`third_party/unkernel/upstream`, a vendored copy of the Unkernel project
pinned at one upstream commit (`third_party/unkernel/README.md`). Its
JavaScript is not Ze's code: a fix for a finding there belongs upstream and
arrives with the next pinned copy, so scanning it here only produces alerts
Ze cannot fix in place. The homepage router lab bundles its `js/core` and
`js/web` modules (`third_party/unkernel/build-browser.mjs`), so a finding
there reaches the website and is worth raising with Unkernel. Ze's own build scripts beside `upstream/` stay
scanned. For the Go job, which builds manually, `paths-ignore` filters only
the results, not what is extracted.
<!-- source: .github/workflows/codeql.yml -- Initialize CodeQL -->

## Which verify events run

Every push, pull request and manual dispatch reaches event selection. A push to
the default branch, a tag, or a manual dispatch always keeps its evidence. A
different branch push is replaced by PR verification only when GitHub reports
an open PR from this repository at that exact pushed SHA and an actual `verify`
run for that PR, repository and SHA. Queued and running verification counts, as
do completed runs with success, failure or timeout verdicts. Cancelled, skipped
and approval-required runs never replace push evidence. The run lookup reads at
most 100 results, filtered by PR event and head SHA. An unavailable or
unreadable API answer keeps the push verification. The selection job holds only
read permissions and does not check out contributed code.

Superseded PR runs share a concurrency group and cancel their older PR run.
Every other event has a group keyed by its run ID, so newer main pushes and
manual dispatches cannot cancel or displace earlier evidence. The shards
still read the full native stage list and retain `fail-fast: false`.
<!-- source: .github/workflows/verify.yml -- concurrency, Select the verification event -->

External workflow actions use full commit SHAs, with the corresponding version
tag in a comment for review. Dependabot's existing GitHub Actions updates remain
enabled. `TestWorkflowActionsUseImmutableCommits` parses every workflow's actual
steps and reusable jobs rather than accepting a pinned example in a comment.
<!-- source: internal/le/workflowcheck/automation_test.go -- TestWorkflowActionsUseImmutableCommits -->

The performance nightly reads committed history and never measures the hosted
runner. `Bench.HistoryRecord` appends existing measurements, while
`Bench.EvidenceRecord` measures Ze, records it and checks the history. A first
run has nothing to be compared with: it is recorded, the command succeeds and
the answer says that no comparison was made. Both write the per-DUT series under `test/perf/history/`.
Both refuse any result produced with a config overlay, so committed history never receives a route-path or filter-overlay figure. Missing or empty Ze history fails
the nightly before comparison; it asks the owner to run
`./le perf record evidence` on the Mac and commit the resulting history. A
history with one run fails the check too, because it cannot detect a regression
until a second run is recorded.
<!-- source: internal/le/perf/bench.go -- Bench.HistoryRecord, Bench.EvidenceRecord, Bench.historyFile -->
<!-- source: .github/workflows/perf-nightly.yml -- Perf regression check -->

## Which shard runs what

`verify.yml` runs thirteen shards, one for each heavy stage. A heavy stage takes
a large part of an hour or more (`HeavyStages`,
[verify-freshness-scope.md](verify-freshness-scope.md), "The heavy stages open
the population"), and those stages open the list the shards are dealt from:

| Shard | Heavy stage | Measured, 17 and 18 December 2026 |
|-------|-------------|-----------------------------------|
| 1 | `go lint run` | 68 and 89 min |
| 2 to 7 | Staticcheck pieces 1 to 6 | 43 to 67 min with a verdict; one killed at its bound after 84 |
| 8, 9 | the cached unit pass, pieces 1 and 2 | undivided: cut off after 45 and 47 min, unfinished |
| 10 to 12 | the race unit pass, pieces 1 to 3 | 97 and 33 min; the third cut off after 67 |
| 13 | the gating functional suites | 63 min, with ui and smoke cut off at their budgets |

Every other stage took 11 minutes or less, and each shard takes three or four
of them. A shard runs its share in reverse, so those have reported before its
heavy stage starts.

One of those stages runs `./le test unit pkg vendor-patches`. It races the
packages where Ze's patches add tests that build on Linux. This covers them
on every verification run even though `./...` skips vendored packages.
<!-- source: internal/le/verify/engine/stages.go -- fullStages -->
<!-- source: internal/le/test/unit/vendorpatches.go -- vendorPatchPackages -->

Until 2026-12-18 six shards shared all of this: shard 1 ran lint, a Staticcheck
piece and the whole cached pass in turn, and the third never finished.

GitHub runs at most 20 jobs at once for a public repository. One push uses 16:
the shards, the selection job and CodeQL's two. A second push close behind
waits for part of its runners.

The gating suites stay one stage. They fit their shard with an hour to spare
now that no Staticcheck piece runs before them, and a run of every gating suite
is what may publish the suite map. What has lost their runner is not known: if
the memory lines below show that suites which fit alone do not fit after one
another, that is the evidence for cutting the stage.
<!-- source: .github/workflows/verify.yml -- strategy, Run this shard's native verify actions -->

## What every verify shard prepares

Any stage can land on any shard, so each `verify` job prepares the runner the
same way before it reads its stage list:

| Step | Why |
|------|-----|
| `git archive` of `origin/gh-pages` into `../gh-pages` | A site build seeds itself from the last published artifact beside the main checkout, and the recorded terminal demos exist only there: a render needs the recorder image, which is built locally and published to no registry. Without the tree, `TestBuildRendersEveryPublishedRoute` refuses with "this checkout holds no rendered terminal demonstrations" |
| `sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0`, when the kernel has the key | Ubuntu 24.04 lets AppArmor restrict unprivileged user namespaces. Every test that calls `userns.Enter` (`internal/test/userns`) builds its own user, network and mount namespace, and most kernel-touching tests do: links, routes, XFRM, nftables, raw sockets, named network namespaces. Under the restriction the child holds no capability, its first setup step fails with `operation not permitted`, and `Enter` fails the test rather than skipping it. Owner decision, 2026-10-17 |
| `linux-modules-extra-$(uname -r)` installed when the archive publishes one, then `sudo modprobe` of every module an enrolled kernel capability declares (`kernelcap.Capability.Modules`) | `ze config validate`, a daemon start and a reload refuse a configuration whose kernel capability is absent, and the tests run ze unprivileged, so it cannot load a module itself. With only the L2TP modules loaded, eleven functional tests failed for `act_police`, `cls_matchall`, `sch_tbf` and seven others. `TestVerifyLoadsEveryEnrolledKernelModule` compares the step's list with the enrolments, on Linux, where they register. The module list also covers network devices, tunnels and the nftables expressions selected by the configuration. Up to 6.17 the azure kernel ships some only in `linux-modules-extra`; from 7.0 Ubuntu publishes no extra package for it, so the install is skipped there rather than failing every shard at setup. Every module the image lacks is named, and the job fails |
| Ubuntu's `llvm` package, in the "Install system packages" step | `TestNightlySiteLayout`, `TestNightlyZeRefusesWithoutStrip` and `TestNightlyZeRefusesAnAlteredStrip`, untagged tests of `internal/le/site`, run `nightly.py publish-ze`, which strips the router lab's copy of the arm64 binary with the `llvm-strip` in the `--bindir` of the `llvm-config` on `PATH`. The package installs `/usr/bin/llvm-config` and `/usr/bin/llvm-strip`; without them the tests fail rather than skip. Any LLVM's `llvm-strip` writes the same file as the pinned 22.1.8 the nightly strips with (`third_party/unkernel/README.md`, Facts) |
| `go install -mod=vendor` of golangci-lint, staticcheck and govulncheck | All three build from `vendor/`, so CI runs the release `go.mod` requires (`govulncheck.yml` installs govulncheck the same way). An `@version` pin is a second copy of that fact, and it drifted twice: golangci-lint v2.13.1 against `go.mod`'s v2.14.0 cannot read Go 1.27 export data, and govulncheck v1.4.0 against v1.7.0 panicked in its x/tools v0.46.0 SSA builder (`ForEachElement called on type containing *types.TypeParam`, run 40867375691) |
| `./le setup appliance-modules` | `TestPatchedGokrazyRuntimeTestsPass` and the other tests of `internal/appliance/instance` that compile the patched gokrazy runtime do it with `GOPROXY=off` over `third_party/gokrazy/modcache`, and git holds only module source there. Under `ZE_VERIFY_MODE=1` the first one fails on an empty cache. The modules are downloaded on every run and never saved |

The race pass is three stages and the cached pass two (`verify-freshness-scope.md`),
because neither finished undivided: the race pass outran what was then a
120-minute job bound, and the cached pass was cut off in every run that reached
it.

## What a verify shard keeps between runs

le builds through `~/.cache/ze/go-cache` and lints through
`~/.cache/ze/golangci-lint-cache` (`gotoolchain.GoCache`, `LintCache`; the
launcher links `cache/` to `~/.cache/ze`). setup-go caches `~/.cache/go-build`,
which le never uses, so until the workflow kept le's own, every shard compiled
and linted from nothing: about 9 minutes of compile before each Staticcheck
piece, and on shard 1 of run 41295105997 a 79-minute `go lint run` that ended
in a cancellation at the 120-minute bound. The job bound is now 180 minutes, so
the first run after a key change, which starts cold, can finish and save.

Every shard restores the build cache. Only a push to the default branch saves,
and only what its stages earn:

| Shard | Saves | Why |
|-------|-------|-----|
| 1 | its lint cache | Its lint results are in no other entry. Its Go cache is not saved: the two together compressed to 5669 MiB, past the limit, so in run 50361754971 the shard saved neither. It starts from shard 2's Go cache |
| 2 | a build cache and its Staticcheck matrix cache | Its Staticcheck piece compiles every package and test variant under the full tag set, so the other shards start from this entry |
| 3 to 7 | its Staticcheck matrix cache | Each judges a piece of its own |
| 8 to 13 | nothing | The build caches of the unit, race and gating stages compressed to 1.4 to 5.6 GB in the runs of 17 and 18 December 2026 |

The shard numbers follow from the stages: the workflow reads them from the list
the shard ran, not from a list of shards.

| Step | What it does |
|------|--------------|
| Restore | The build cache, keyed `ze-go-build-<os>-go<version>-<hash of go.sum and both patch sets>-shard<n>of<count>-<commit>`, falling back to the shard's latest entry, then to shard 2's, then to any entry of the same toolchain. Its path list names the lint directory too, which shard 2 never fills: GitHub matches an entry by its path list as well as its key, so a shorter list would discard the saved entry. The lint cache, `~/.cache/ze/golangci-lint-cache`, is restored under a key of its own, `ze-lint-<os>-shard<n>of<count>-go<version>-<the same hash>-<commit>`, which falls back to that shard's entries alone, so a shard that runs no lint downloads nothing. Both caches are content-addressed, so an entry from an older tree is reused or ignored, never wrong. The Staticcheck matrix cache, `~/.cache/ze/staticcheck-matrix`, is restored under a key of its own that names the shard first and falls back to that shard's entries alone |
| Mark unused | Every restored entry is set two hours back, then a stamp is taken. Go and golangci-lint refresh an entry's mtime when they use one an hour old or more, so at the end an entry newer than the stamp is one the run wrote or used |
| Decide | After the stage loop, a push to the default branch reads the list of stages the shard ran and answers which of the three kinds it keeps, as in the table above. An entry restored under this very commit (a rerun) is already this run's, so it is not saved again |
| Drop unused | On a shard that keeps a build cache or a lint cache, every entry no newer than the stamp is deleted, so the entry saved holds what this shard's stages used and nothing older |
| Measure | On the same shard, what it is about to save, and nothing else, is compressed with zstd, as the cache action does, and compared with `GO_CACHE_SAVE_LIMIT_MIB` (2048). A shard past it does not save that cache and says so. Nor does a shard whose directories hold no entry, as after a `go lint run` that failed before its first pass: every restored entry was then dropped as unused, so saving would replace the earlier entry with an empty one. In run 50361754971 shard 2's build cache compressed to 1015 MiB, and shard 1's lint cache was 1.3 GiB before compression |
| Replace | For each kind it is about to save, the shard deletes every earlier entry it saved of that kind on this branch, whatever toolchain or `go.sum` it was saved under, then saves the new one. An entry the API answers 404 for is already gone, which is the end the delete exists to reach, so the save goes ahead; any other refusal fails the step and nothing is saved |

Two runs of one shard overlap when pushes land close together. Both can list
the same entry, the first to finish deletes it, and the second is answered 404
(shards 4, 5 and 6 of run 47314763648, which then saved nothing until the 404
counted as done). If both delete before either saves, the shard holds two
entries until its next push, which deletes both.

The repository may hold 10 GB, and the caches are sized to stay inside it:

| Cache | At most |
|-------|---------|
| Six Staticcheck matrix entries, 595 MB each, the largest measured | 3.6 GB |
| The build cache entry and the lint cache entry, each at the 2048 MiB limit | 4.3 GB |
| The nightly kernel, CodeQL and setup-go caches | about 0.9 GB |
| Total | 8.8 GB |

The trim is shell in the workflow, not `./le scratch clean`: beside the stages
of its list, verify.yml names no native action but `setup appliance-modules`,
`verify scope` and `verify list` (`TestVerifyWorkflowIsTheFastMergeGate`).
<!-- source: .github/workflows/verify.yml -- Restore the Staticcheck matrix cache, Restore le's Go build cache, Restore the golangci-lint cache, Decide which caches this shard keeps, Measure the build caches against the save limit, Remove this shard's previous cache entries -->
<!-- test: internal/le/workflowcheck/verify_shard_test.go TestVerifyKeepsCachesOfTheShardsThatEarnThem -->
<!-- test: internal/le/workflowcheck/verify_shard_test.go TestVerifyMeasuresWhatTheShardSaves -->
<!-- test: internal/le/workflowcheck/verify_shard_test.go TestVerifyReplacesTheShardsOwnCacheEntries -->
<!-- test: internal/le/workflowcheck/verify_shard_test.go TestVerifySavesEachCacheUnderThePathsItRestores -->
<!-- test: internal/le/workflowcheck/verify_shard_test.go TestVerifyRestoresLintAndStaticcheckEntriesOfTheSameShardOnly -->

### The stage loop stops inside the job bound

Three bounds sit one inside the next:

| Bound | Minutes | What happens there |
|-------|---------|--------------------|
| The stage loop (`STAGE_MINUTES`) | 150 | The loop stops the stage still running, starts no other, prints its table and fails |
| The step | 160 | The step fails, and the cache steps after it still run |
| The job | 180 | The job is cancelled, and a cancelled job runs none of the `!cancelled()` cache steps |

Shard 1 runs `go lint run`. While only the job had a bound it never finished,
so it never saved, so every run restored another shard's entry, which holds no
lint results (each entry keeps only what its own shard's stages used), and was
cancelled again. The step's bound fixed that and left the stage's `go`
processes running: they were still writing when shard 1 of run 50208795881 read
the caches, and its save failed ("file changed as we read it"). So the loop
stops the stage itself, with `timeout`, which signals the stage's whole process
group and kills what is left a minute later.

#### What the log says about each stage

When a stage ends, the loop prints one line: the verdict, the time, the least
memory that was available during the stage, the disk left, and the command. It
prints all the lines again at the end of the step and on the run's summary page.

| Verdict | Meaning |
|---------|---------|
| `pass` | The stage exited 0 |
| `FAIL (exit <n>)` | The stage exited `<n>` before the shard ran out of time |
| `STOPPED (shard out of time)` | The stage was still running at 150 minutes |
| `NOT RUN (no time left)` | The 150 minutes were spent before the stage's turn |

A memory figure of `?` means no sample was taken while the stage ran: memory is
sampled every 10 seconds, so a shorter stage can fall between two samples.

Runners have been lost 70 to 100 minutes into the gating shard with nothing in
the log that says why, and a lost runner prints no table. So the sampler also
writes a `low memory:` line as soon as less than 2048 MiB is available, and
again each time a further quarter is gone. The line gives the memory and disk
left and the five largest processes. A shard that never runs short prints none.
<!-- test: internal/le/workflowcheck/verify_shard_test.go TestVerifyStageLoopReportsEveryStage -->
<!-- test: internal/le/workflowcheck/verify_shard_test.go TestVerifyStageLoopNamesWhatUsesTheMemory -->
<!-- test: internal/le/workflowcheck/verify_shard_test.go TestVerifyStageLoopNamesTheStagesItHadNoTimeFor -->
<!-- test: internal/le/workflowcheck/verify_shard_test.go TestVerifyStageLoopStopsBeforeItsStep -->

#### Lint and the RFC vet use the whole runner

golangci-lint sets its `GOMAXPROCS` to its `-j`, which le derives as one job's
share of a machine several sessions use: a quarter of the cores
(`gotoolchain.CoresPerJob`), one core on the 4-core hosted runner. The host
pass of run 47314763648 linted single-threaded for 80 minutes and ended in
`Timeout exceeded`, and the `linux-integration` pass did the same in 72. A
shard runs its stages one after another and shares the runner with nothing, so
the stage loop exports `ZE_LINT_JOBS` as the runner's cores and
`ZE_LINT_MEMLIMIT` as three quarters of its memory (`gotoolchain.LintJobs`,
`LintMemLimit`). A development machine leaves both unset.

One golangci-lint pass may take 60 minutes (`run.timeout` in `.golangci.yml`),
inside the 150 the loop gives all the stages. A pass that outlives its bound
ends with the exit code of a timeout even when it has printed every finding, so
the stage is red whatever the code says. The host pass of run 50361754971 did
that: it took 37m11s from an empty cache, and the bound was 30 minutes.
<!-- test: internal/le/workflowcheck/verify_shard_test.go TestLintPassEndsInsideTheStageLoop -->

Each test binary may run for 40 minutes: the stage loop sets `GO_TEST_TIMEOUT`,
which le reads in place of its 20-minute default (`gotoolchain.TimeoutKey`). A
push that moves `go.mod` races the whole tree, and under the race detector the
`internal/le/site` tests build the whole website: job 156325236527 was stopped
at 20 minutes while that build wrote its last pages. A test that hangs is still
stopped, inside the 150 minutes of the loop. A development machine leaves the
variable unset.
<!-- source: internal/le/go/toolchain/gotoolchain.go -- timeoutFromEnv, DefaultTestTimeout -->

`./le rfc check` type-checks every package that holds an RFC tag with one
`go vet`, which first compiles what those packages import. It had the same
quarter share, and shard 2 reaches it before its Staticcheck piece, so from a
cold cache it was the first compile of the shard, on one core: run 50361754971
stopped it at its 15-minute bound. The stage loop exports `ZE_VET_JOBS` as the
runner's cores for that vet alone (`VetEnvironment`). Both stages build through
le's Go cache with the same settings, so the Staticcheck piece reuses what the
vet compiled. No functional test child gets the variable (`droppedFromChild`),
because tests that run `rfc check` overlap on one runner.
<!-- source: .github/workflows/verify.yml -- Run this shard's native verify actions -->
<!-- source: internal/le/go/toolchain/gotoolchain.go -- jobsFrom, lintJobsEntry -->
<!-- source: internal/le/go/toolchain/vetjobs.go -- VetEnvironment, vetJobsEntry -->
<!-- source: internal/le/rfc/check_compile.go -- checkCompileCommand, vetTimeout -->
<!-- source: internal/test/runner/harness_exec.go -- droppedFromChild -->

### What a lab and a nightly report

A Docker lab prints one progress line as each scenario starts and ends
(`Suite.Progress`), and under `docker-lab` the host le running the lab streams it as it
arrives, so a lab that hangs names its scenario in the job log before the
deadline kills it. Before its first scenario, `Suite.Run` also prints one line
for each labeled container, network or retained tag it removed or kept from an
earlier lab run, so a job log names what a crashed run left behind.

A nightly is advisory because no merge waits on it. The jobs of
`evidence-nightly.yml`, `perf-nightly.yml` and `qemu-nightly.yml` state their own
verdict: a red suite marks the run failed. A `qemu-nightly.yml` guest may run under
TCG emulation, so it is slower than the merge gate. Run the QEMU target locally
when you add a test, and say so.

## The Docker labs run on Ze's kernel

A Docker lab runs Ze in containers, so the kernel under test is the Docker
host's. Ze enrolls features the hosted runner's kernel lacks, so the five Docker
lab jobs (`interop`, `ipsec-interop`, `radius-interop`, `l2tp-interop`,
`pppoe-interop`) do not run on it. Each restores the amd64 runtime kernel cache entry under the key
`qemu-nightly.yml` uses, builds the entry on a miss with `./bin/ze-host appliance
kernel --target runtime --arch amd64`, and saves it. It then runs its lab as
`./le test qemu docker-lab lab "<le words>"`: Ze's docker-host image for amd64,
built from that kernel on a miss of its own cache, boots under KVM, never TCG;
its Docker socket is forwarded over ssh, and the runner's own le runs
`./le setup docker kernel check` against it and only then the lab. A last step runs the same check against the hosted runner's
own Docker daemon, as information: it may fail without failing the job, and its
log shows the day GitHub's kernel starts to pass. `radius-interop` is among
them although its admin path needs no kernel feature: the lab stages a ze that
enrols every capability, and the interop harness checks that ze against the
Docker kernel for every suite, so on the runner's kernel it would be refused.
`docs/architecture/testing/qemu-integration.md`, "Docker labs on the
docker-host image", is the guest path.

The iface package runs in both places, each proving what its kernel can. On
the hosted runner, `test integration iface` runs the whole package under
`-race`. Its ten PPPoE client end-to-end tests attach PPP channels through
Ze's original-resource PPP support, which only Ze's runtime kernel carries:
on the hosted kernel they failed "The running kernel lacks required
original-resource PPP support" (evidence-nightly, 2026-12-07). They now ask
the client's own probe first (`skipWithoutOriginalPPPSupport`), and skip,
naming that support, only on a vendor kernel (a release without Ze's `-ze`
suffix) whose probe answers the support absent; on Ze's kernel, on a release
that cannot be classified, or when the probe cannot inspect, they fail. They reach their verdict in the integration phase of `test qemu all`,
which the `needs-linux` job of `qemu-nightly.yml` runs in the Ze-kernel
guest, without `-race`, since the guest has no C compiler. There the package
runs under the 600 s cap its `iface` row declares, the cap the hosted run
takes too (`docs/architecture/testing/qemu-integration.md`, "The integration
phase takes each package's own cap"). `TestIfaceIntegrationRunsInTheGuest`
refuses an `integrationPackages` without the package, and a guest cap for it
other than the row's.
<!-- source: internal/component/iface/pppoe_config_integration_linux_test.go -- skipWithoutOriginalPPPSupport -->
<!-- source: internal/component/l2tp/ppp/kernel/original_attachment_linux.go -- OriginalPPPSupportAbsent -->
<!-- source: internal/core/kernelrelease/kernelrelease.go -- Classify -->
<!-- source: internal/le/test/qemu/alltests.go -- integrationPackages, integrationTimeout -->
<!-- source: internal/le/test/qemu/integration_coverage_test.go -- TestIfaceIntegrationRunsInTheGuest -->

The RFC ledger credits a lab run this way to the workflow that schedules it.
`docker-lab` declares its `lab` keyword of kind `words`
(`leaction.KindWords`), and the workflow reader in `internal/le/rfc`
credits the command in that value as well as `docker-lab` itself.

The ASPA and RFC 2545 replay cases run through `qemu netns suites plugin`,
whose closed selection contains the seven `rpki-aspa-*` validation and policy
carriers plus `adj-rib-in-replay-rfc2545-next-hop` and
`redistribute-chain-static-ospf` (static routes judged by the redistribute
import chain into OSPF, a `netns-link` case) and `ddos-detect-internal-blind`
(an armed ddos detector that sees no received traffic is reported blind by
`show doctor`, a `netns-link` case).
It uses per-test namespaces and the existing functional registry's `bgp plugin`
command prefix. `test qemu all` still runs the full plugin suite in the guest root
namespace, where the ASPA cases' `netns-link` prerequisite causes a skip.
The replay carrier instead owns distinct speaker, recipient and next-hop
namespaces and has no `netns-link` prerequisite. It can run when its Linux
privilege requirements are met; the separately scheduled subset remains.

## Why the privileged suites are on GitHub

The native integration actions need `CAP_NET_ADMIN` or
`CAP_NET_BIND_SERVICE`. A GitHub job can run the action with those privileges.

## The cron lives in the workflow

Each schedule is declared in its own workflow file (`on: schedule: - cron:`), so
merging the file to the default branch creates the schedule. Woodpecker kept the
cron as a repository setting that nothing in the repository recorded. One caveat
comes with the GitHub form: GitHub disables a scheduled workflow after 60 days
with no repository activity, so a long quiet period silently stops the nightly.
Each nightly therefore also declares `workflow_dispatch`, which is the re-arm.

## What pins the workflow set

`internal/le/workflowcheck/workflowcheck_test.go` pins the shape of these files.
It asserts that `verify.yml` stays a push and pull_request gate whose only
direct native actions are `setup appliance-modules`, `verify scope` and
`verify list`, that a shard splits each listed stage
name on spaces and slashes into exactly the command words and arguments the
stage declares (a multi-word command such as `go lint` handed over as one word
is an unknown command to le), that every verify shard lifts the
user-namespace restriction and loads the kernel modules, the three L2TP ones
among them, before its first stage,
that every shard installs `llvm` for the strip tests of `internal/le/site`,
that a shard keeps le's build caches as described above (a 404 on the delete
of its previous entry passing, any other refusal failing), that the stage loop
ends inside the job bound and lints on every core of the runner, that every workflow
file parses as YAML,
that each nightly is scheduled-only with every job advisory, that each nightly
invokes the native actions it is supposed to, that a Dependabot Go branch gets
every vendor patch back and a verify run on the result, that the four Docker lab jobs
reach their labs through `docker-lab` on the cached runtime kernel, that every `./le` action a workflow names is registered
in the Go action tables, and that a capability-gated `.ci` test has a VM home.

`verify_shard_test.go`, beside it, pins the shards: no shard runs two heavy
stages, only the shards that earn a cache save one, each cache is saved under the
path list that restores it, and the stage loop, run as
the shell the workflow holds, prints the report described above.
`verify_kernel_modules_linux_test.go` compares the modules the shards load with
every enrolled kernel module. It builds on Linux only, where the capabilities
register.

<!-- source: .github/workflows/verify.yml -- the merge gate -->
<!-- source: internal/le/workflowcheck/verify_shard_test.go -- TestEachHeavyStageHasAShardOfItsOwn, TestVerifyKeepsCachesOfTheShardsThatEarnThem, TestVerifyStageLoopReportsEveryStage -->
<!-- source: internal/le/workflowcheck/verify_kernel_modules_linux_test.go -- TestVerifyLoadsEveryEnrolledKernelModule -->
<!-- source: internal/le/interoplab/lab.go -- Suite.Run, Suite.progress, scenarioLine -->
<!-- source: internal/le/test/qemu/run_exec.go -- Run.sshRun -->
<!-- source: internal/component/l2tp/kernelcap_linux.go -- l2tpKernelCapabilities -->
<!-- source: .github/workflows/evidence-nightly.yml -- fuzz, integration, interop, ipsec-interop, radius-interop, l2tp-interop, pppoe-interop -->
<!-- source: internal/le/test/qemu/dockerlab.go -- runDockerLabHere -->
<!-- source: internal/le/rfc/carriers.go -- nativeActionsIn, actionsInCommand, nestedLeWords -->
<!-- source: .github/workflows/qemu-nightly.yml -- needs-linux, protocol-labs, runtime-kernel-labs -->
<!-- source: internal/le/workflowcheck/workflowcheck_test.go -- TestVerifyWorkflowIsTheFastMergeGate, TestVerifyPreparesTheRunnerKernelBeforeReadingStages, TestVerifyInstallsPinnedNativeTools, TestEvidenceNightlyScheduleActionsAndPrivileges, TestQEMUNightlyScheduleActionsCachesAndBudgets, TestEveryWorkflowNativeActionExists, TestCapabilityGatedTestsHaveANativeVMHome, TestDependabotBranchesGetTheVendorPatches, TestVerifyKeepsLeBuildCachesBetweenRuns, TestVerifyStageLoopEndsInsideTheJobAndLintsOnEveryCore, TestEveryWorkflowParsesAsYAML -->
<!-- source: internal/le/workflowcheck/verify_llvm_test.go -- TestVerifyInstallsLLVMForTheStripTests -->
<!-- source: .github/workflows/dependabot-vendor-patches.yml -- apply -->
