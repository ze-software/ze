# Spec: router-lab-nightly-ze

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Website and build tooling: the homepage router lab already works with Ze inside its image, so no shipped feature depends on this. It removes the image rebuild from every Ze refresh of the lab and stops lab refreshes from growing the website's git history |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-15 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

<!-- Held at skeleton on 2026-12-15: the spec write hook's daemon-proof gate
     judges `third_party/unkernel` and `website/assets/js` as daemon code and
     refuses this spec at `design` without a test/ .ci file. That is a hook
     defect (neither tree is linked into ze); its fix in
     internal/le/hookruntime/specproof.go `daemonProofExempt` is the next step,
     then Status moves to `design`. -->

## Task

The homepage router lab (`third_party/unkernel/`, published under
`assets/router-lab/` of the website) boots one Linux guest in the visitor's
browser and runs two Ze daemons in it. Ze is compiled into the guest's
initramfs, inside `unkernel.wasm`. Every Ze change the lab should show
therefore needs a rebuild of the image with the whole LLVM, Zig and kernel
toolchain, and every refresh is a new 49 MB commit on the website branch,
which lives in the Ze repository and already holds a 1 GiB pack. So the lab
is refreshed rarely and shows an old Ze.

Goal, in Thomas's words (transcribed by voice): a nightly build of the code,
always under the same name, produced by CI/CD, and the lab image downloads Ze
when it starts instead of carrying it. The image compresses better and the
start is slower, because Ze is downloaded at start.

Rulings Thomas gave in the session that opened this spec (2026-12-15):

| Ruling | What it settles |
|--------|-----------------|
| No extra infrastructure | No relay server, no virtual machine, no object bucket run by the project. Only what GitHub hosts |
| Ze is downloaded by a program inside the guest image, not by the page | The guest launcher fetches Ze at start |
| The nightly lives in a new public repository `ze-software/nightly`, local checkout `../../nightly` from the Ze checkout, named without a `ze-` prefix | Created 2026-12-15, GitHub Pages enabled with the "GitHub Actions" publishing source, so a deployment writes no git history. Default address `https://ze-software.github.io/nightly/` |
| "we can then have more than just ze" | The repository is the home of nightly builds of several projects. Ze's files live under `ze/` on the site, and the layout leaves room for other projects beside it |
| Landing (voice-transcribed): "when we land this work, we will first need to remove the old image from the respository, no reason to keep it, rewriting history, and then add the new file. It may be better to have the new image under a new name so we can do all the work, update the site and later perform the cleanup of the old name" | The image without Ze is published under a new name, `assets/router-lab/unkernel-base.wasm`, beside the old `unkernel.wasm`, and the site switches to it. Only after the site works on the new name is the old `unkernel.wasm` removed, and the website branch's history rewritten to drop every old image blob. The rewrite ends in a force push, which no agent may run (AGENTS.md hard bans). Thomas then said (voice-transcribed): "no you do the work normally and later give me the command to remove the old image from the repository and history": every other step is done as ordinary work, and at the end the agent gives him the exact commands for the removal and the history rewrite, which he runs |

What this spec delivers:

1. A scheduled workflow in `ze-software/nightly` that builds Ze from the tip
   of `ze-software/ze` main each night, through Ze's existing preview
   producer, and deploys the result to that repository's Pages site under
   fixed file names in `ze/`. It deploys nothing when the source commit is
   the one already published.
2. A lab image without Ze: the guest carries the kernel, the base userland
   and the launcher, and the launcher downloads Ze and the two lab
   configurations from the nightly site at start, verifies them against the
   published checksums, and starts the daemons as today.
3. The lab page switches on the emulator's guest network with exactly one
   mapped host name answered by the browser from the nightly site, and no
   relay.

The rolling build is a development build. It is not the signed, dated,
immutable nightly channel that `plan/release/delivery/spec-release-distribution.md`
and `plan/post-release/features/spec-release-repositories-and-nightlies.md`
design, it creates no GitHub Release and no tag, and no page calls it a
release.

The site layout, agreed with Thomas on 2026-12-15 ("ok"). Each project
directory holds only the latest successful build, under fixed names; the lab
uses the normal arm64 archive and needs only its configs on top, so no second
arm64 build is published:

| Path | Holds |
|------|-------|
| `index.html` | One row per project: version, commit, build date, link. Generated from every project's `build.json` |
| `index.json` | The same list, for scripts |
| `ze/index.html` | What the build is (an unsigned development build of `main`, rebuilt each night, not a release), its commit, its files with size and SHA-256, and how to verify and install. Generated from `build.json` |
| `ze/build.json` | Project, commit, preview version, build date, and each file's size and SHA-256. Every project uses this name |
| `ze/SHA256SUMS` | Checksums of every file of the directory, in `sha256sum`'s format (published as `SHA256SUMS.gz` instead if A-1 finds Pages compresses it) |
| `ze/preview-manifest.json` | The preview bundle's `manifest.json`, unchanged |
| `ze/ze-linux-amd64.tar.gz` | The preview's amd64 archive, byte for byte |
| `ze/ze-linux-arm64.tar.gz` | The preview's arm64 archive, byte for byte; the lab unpacks `ze` from it |
| `ze/ze-lab-configs.tar.gz` | The two lab configs derived from the quickstart of the same commit |

Only gzip archives and small descriptors are published: no raw binary, both
because Pages may compress it and because a raw binary is 114 MB against about
40 MB compressed.

A Pages deployment replaces the whole site. So the workflow assembles every
project's directory into the one deployment: when a second project joins, its
build adds its own directory to the same artifact, and a project whose build
fails keeps its previous files by copying them from the live site.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - the platform door
  → Constraint: nothing here touches `pkg/`, plugins or the command registry; the only outside parties are website visitors and people who download the nightly by hand
- [ ] `third_party/unkernel/README.md` - how the lab image is built, refreshed and published
  → Decision: the image is a kernel plus two concatenated initramfs archives, the clean base and a Ze payload (`build-image.sh`); this spec removes the Ze payload archive and keeps the base
  → Constraint: the runtime (kernel, base, SDK) is rebuilt only when its recorded inputs change (`build.sh --runtime-inputs`); adding BusyBox applets changes `build-guest.sh`, so the next image build needs a fresh build directory once
  → Constraint: the README documents "Refresh Ze after a checkout change" and the startup log; both sections become wrong and are rewritten in the same work
- [ ] `docs/contributing/preview-artifacts.md` - the preview producer
  → Decision: `./le build preview run output <dir>` already builds static Linux amd64 and arm64 daemons with the default feature tags and the patched Go toolchain, and writes per-architecture binaries and archives, `manifest.json` and `SHA256SUMS`; `./le build preview check path <dir>` checks the bundle. The nightly reuses both and builds nothing of its own
  → Constraint: the page says "A prepared preview must stay labeled preview until the owner authorizes the separate publication step". Thomas's ruling above is that authorization for this rolling publication; the page gains a section on it
  → Constraint: file names carry the preview version (`ze-preview-<commit12>-<digest12>-linux-<arch>`, `previewVersion`), so the fixed names are copies made by the publication step, never a change to the preview bundle
- [ ] `docs/architecture/testing/ci-workflows.md` - where every CI job runs
  → Constraint: every workflow is listed with its trigger; the nightly runs in another repository, so the page gains a row naming it
- [ ] `website/AI.md` - the homepage design page, which holds the router lab's design rows
  → Constraint: the start card shows the download estimate per component before boot; the Ze component moves from a static figure to one read from the nightly site
- [ ] `ai/META-DECISIONS-SITUATIONAL.md`, "Website design" - lab artifacts regenerated only on explicit demand, replaced rather than accumulated; CI does not generate the website
  → Constraint: the nightly workflow publishes Ze builds to another repository's Pages site; it generates no page of the website. The image itself stays an explicit-demand artifact
- [ ] `third_party/unkernel/upstream/.agents/js.md`, "Network" - the emulator's guest network
  → Constraint: `fetchRoutes` answers plain HTTP on port 80 to a mapped name with the browser's `fetch()`; other ports on that name go to the relay and are refused without one. The guest therefore downloads over `http://` from a mapped name, never `https://`
  → Constraint: "one that compresses must expose Content-Encoding (... unseen, the decoded body goes out with the encoded length)". GitHub Pages sends no `Access-Control-Expose-Headers` (checked 2026-12-15 on ze-software.net), so every file the guest downloads must be one Pages does not compress: gzip archives and short text only
  → Constraint: the wisp backend is always built under the routes; with an empty server list a connection to an unmapped name must be refused promptly, which A-3 validates

**Key insights:**
- The guest has a network only when the page asks for one; today it boots without.
- GitHub Release downloads carry no CORS header (checked 2026-12-15), so the browser cannot fetch them; Pages sends `access-control-allow-origin: *`.
- The guest's BusyBox has no downloader, no `tar`, no `gunzip`, no `sha256sum`.
- The preview producer already makes exactly the binaries the nightly needs.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `third_party/unkernel/build-image.sh` - builds the Ze payload (binary, licence, `ze-lab` launcher, two configs derived from `examples/quickstart/r1.conf` and `r2.conf` by an embedded Python transform), appends it as a second cpio to the base, gzips, bundles with the kernel into `dist/unkernel.wasm`, refuses an image over 100 MiB, writes `dist/image-sizes.json` with `sha256`, `imageBytes`, `kernelBytes`, `filesystemBytes`, `baseArchiveBytes`, `zeBytes`, `configBytes`
- [ ] `third_party/unkernel/build-ze.sh` - compiles Ze for linux/arm64 `GOARM64=v8.0` with `ze_core,ze_distro` plus every feature gate, patched GOROOT, `-s -w`, `-buildvcs=true`, date-based version
- [ ] `third_party/unkernel/build-guest.sh` - BusyBox `allnoconfig` plus an explicit applet list; it has `UDHCPC` and `IP` but no `WGET`, `TAR`, `GUNZIP` or `SHA256SUM`
- [ ] `third_party/unkernel/ze-lab.sh` - the guest launcher: under a lock, starts Ze1, follows its log until the readiness file appears, then Ze2; logs each command with a UTC timestamp to the startup log; `running_router` checks the exact argv `/usr/bin/ze start /etc/ze-lab/<router>/ze.conf`
- [ ] `website/assets/js/router-lab.js` - `boot()` calls the SDK's `createKernel` with worker, CPUs, memory, the kernel URL keyed by the image digest, and no `net`; pause saves a snapshot keyed by image digest, CPU count and memory
- [ ] `internal/le/site/home.go` - `homeRouterLabDownload` reads the staged image and `image-sizes.json`, refuses a manifest whose sizes do not match or whose `zeBytes` or `configBytes` is not positive, and renders the breakdown including `{ze}` and `{configs}`
- [ ] `internal/le/build/preview/preview.go` - `prepare` builds amd64 and arm64 through `compile.BuildDaemon`, inspects each binary, archives it, writes `manifest.json` (schema, channel `preview`, `published: false`, version, source identity, artifacts with SHA-256) and `SHA256SUMS` covering the artifacts and the manifest, then runs `check`

**Behavior to preserve:**
- The lab's user-visible flow: Start lab boots Linux, runs `ze-lab start`, opens Ze1's CLI when ready, Ze2 connects, the startup log shows every command with timestamps
- The derived lab configurations (ports, host names, the stored `lab` password verifier, Ze1 passive and Ze2 active)
- Pause and resume in the same browser
- The preview bundle's contract, names and checks (`docs/contributing/preview-artifacts.md`)
- The image's 100 MiB refusal and its recorded SHA-256

**Behavior to change:**
- Ze and the lab configs leave the image; the launcher downloads them
- The page gives the guest one mapped host name
- The download estimate reads Ze's size from the nightly site at runtime

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Preview producer and checker | `internal/le/build/preview/preview.go` `prepare`; `docs/contributing/preview-artifacts.md` | Builds and checks amd64 and arm64 Linux daemons with checksums and a manifest | extends: the nightly workflow runs it unchanged, and a new publication step copies its files under fixed names. No second build recipe |
| Daemon compile | `internal/le/build/compile/daemon.go` `BuildDaemon` | The one recipe for a shipped daemon binary (tags from the feature manifest, toolchain, flags) | extends through the preview; `third_party/unkernel/build-ze.sh` is deleted, so the lab no longer carries its own compile recipe |
| Lab image assembly | `third_party/unkernel/build-image.sh` | Builds Ze, derives configs, appends the Ze cpio, bundles the image, records sizes | replaces its Ze half: the image keeps the base and the launcher only; the config transform moves to the publication step |
| Emulator guest network | `third_party/unkernel/upstream/js/core/net-fetch.ts` `fetchRoutes`; `js/core/devices.ts` net spec | Answers plain HTTP to mapped names with the browser's `fetch()` | extends: the lab page uses it with one route and no relay |
| Homepage download estimate | `internal/le/site/home.go` `homeRouterLabDownload` | Static breakdown from the staged image and `image-sizes.json` | extends: the static part keeps kernel, filesystem and browser code; the Ze part is filled at runtime from the nightly descriptor |
| Preview CI workflow | `.github/workflows/preview.yml` | Manual run, Actions artifact, read-only token | does not apply: it stays as it is; the nightly workflow lives in `ze-software/nightly` because Pages deploys only the repository the workflow runs in |
| Release nightly channel | `plan/release/delivery/spec-release-distribution.md`, "Nightly Entry Point" | Designed signed, immutable, dated nightly releases | does not apply: a different product (signed release channel); this spec publishes an unsigned rolling development build and names it so |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/contributing/preview-artifacts.md` | Preparing a Ze preview | the preview producer the nightly reuses | "A prepared preview must stay labeled preview until the owner authorizes the separate publication step" | agrees | Thomas authorized this rolling publication; the published descriptor keeps the preview version and channel, and the page gains a section describing the publication |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A schedule in `ze-software/nightly` (once a day) and a manual dispatch
- A visitor pressing Start lab on the homepage

### Transformation Path
1. Nightly workflow checks out `ze-software/ze` main (public, no token) and the pinned Go
2. It reads the commit in the live site's `ze/build.json`; if it equals the checked-out commit it copies the live `ze/` files into the new site directory unchanged and builds nothing
3. Otherwise `./le build preview run` then `./le build preview check` produce the checked bundle
4. The Ze publication step (a script in `third_party/unkernel/`) builds `ze/` from the bundle, as the site layout in the Task lists: fixed-name copies of both architecture archives, the lab configs archive (the two configs derived from the quickstart), `SHA256SUMS` over the published files, the preview manifest, `build.json` (commit, preview version, build date, size and SHA-256 of each file) and `index.html` generated from `build.json`
5. The workflow regenerates the root `index.html` and `index.json` from every project's `build.json`, uploads the site directory as the Pages artifact and deploys it, only when some project's files changed
6. On page load the lab page fetches `ze/build.json` from the nightly site to show Ze's size and version; on Start lab it boots the guest with the network route
7. In the guest, `ze-lab start` brings up the network, downloads `SHA256SUMS`, `ze-linux-arm64.tar.gz` and `ze-lab-configs.tar.gz` over `http://` from the mapped name, verifies both archives' lines, unpacks `ze` and the configs, logs the Ze version and commit, and starts the daemons as today

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `ze-software/nightly` workflow ↔ Ze checkout | Public clone of main, then `./le` commands and the publication script | No |
| GitHub Pages ↔ browser | HTTPS GET, `access-control-allow-origin: *`, no exposed headers | No |
| Browser ↔ guest | `fetchRoutes` plain HTTP server on port 80 of the mapped name | No |

### Changed-Wire Census

**Search evidence:** scope is the Ze checkout (Go, JavaScript, shell, Python, templ) excluding `vendor/` and `third_party/unkernel/upstream/`, plus the new `ze-software/nightly` repository; terms `image-sizes`, `zeBytes`, `configBytes`, `baseArchiveBytes`, `imageDigest`, `unkernel.wasm`, `manifest.json`, `ze-lab`. Positive control: `zeBytes` is found at its writer (`third_party/unkernel/build-image.sh`) and its one reader (`internal/le/site/home.go` `homeRouterLabDownload`). The lab page reads only the digest (`data-image-sha256`), never the size manifest.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `image-sizes.json` | writer | `third_party/unkernel/build-image.sh`, the size Python block | writes `zeBytes`, `configBytes` from the payload | change: drop both fields, since the image carries no Ze |
| `image-sizes.json` | reader | `internal/le/site/home.go` `homeRouterLabDownload` | requires `zeBytes > 0` and `configBytes > 0` | change in the same commit: stop requiring them; Ze's row comes from `build.json` at runtime |
| Nightly site files | writer | the new publication script in `third_party/unkernel/` | new | new contract, declared once in that script and documented in `third_party/unkernel/README.md` |
| Nightly site files | reader | `third_party/unkernel/ze-lab.sh` (the arm64 archive, the lab configs archive, `SHA256SUMS`) | new | new |
| Nightly site files | reader | `website/assets/js/router-lab.js` (`build.json`) | new | new |
| Nightly site files | reader | `ze-software/nightly` workflow (`build.json` commit for the skip; every project's `build.json` for the root index) | new | new |
| Preview `manifest.json` | writer | `internal/le/build/preview/preview.go` `prepare` | unchanged | preserve: published verbatim as `preview-manifest.json`; its `published` field stays as the producer wrote it |
| Preview `manifest.json` | reader | `internal/le/build/preview/check.go` `check` | unchanged | preserve |
| Preview `manifest.json` | reader | the new publication script | new | reads the versioned file names it copies |
| Mapped host name and nightly base URL | writer | `internal/le/site` (renders the base URL and the host name into the start card) | new | declared once in Go |
| Mapped host name and nightly base URL | reader | `website/assets/js/router-lab.js` (the route) | new | new |
| Mapped host name and nightly base URL | reader | `third_party/unkernel/ze-lab.sh` (the download URL) | new | checked against the Go declaration by `TestNightlyHostNameAgrees` |

### Integration Points
- `createKernel` options in `router-lab.js` gain `net`
- BusyBox applet list in `build-guest.sh` gains the download, unpack and checksum applets (subject to C-1)

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The binary comes from the preview producer, the only compile recipe left |
| No unintended coupling (components stay isolated) | Yes | Shipped Ze is untouched |
| No duplicated functionality (extends existing, does not recreate) | Yes | `build-ze.sh` is deleted; preview reused |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No hot path |
| Registration over hardcoding, outbound | N-A | No Ze feature, command or plugin is added |
| Registration over hardcoding, inbound | N-A | No switch or list in Ze learns a name |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | GitHub Pages serves every file the guest downloads (`.tar.gz` archives and `SHA256SUMS`) without `Content-Encoding`, whatever `Accept-Encoding` the browser sends | Pages compresses by content type; gzip data is not recompressed. Unknown for a small text file such as `SHA256SUMS` | The guest receives a body with the wrong length (js.md, Network). For `SHA256SUMS`, it is then published gzipped as `SHA256SUMS.gz` and the launcher reads that | First implementation step: deploy a test archive and a test `SHA256SUMS` and read the response headers with and without `Accept-Encoding` | unvalidated |
| A-2 | The base initramfs configures `eth0` with DHCP when the page supplies a net device | `UDHCPC` is in the applet list for "network setup" (`build-guest.sh`) | The launcher must run `udhcpc` itself | Boot the local preview with net on and run `ip addr` | unvalidated |
| A-3 | With an empty relay list, a connection to an unmapped name fails promptly | `wispBackend` with zero URLs; `connectWs` not yet read to its end | A guest program (Ze's NTP, DNS lookups) could hang a socket | Read `net-wisp.ts` `connectWs` fully; if it hangs, register a refusing backend through `extendDevices` | unvalidated |
| A-4 | Pause and resume work with a net device attached | Snapshot code carries device state (`snapshot.ts`) | Resume fails after this change | Browser test of pause then resume | unvalidated |
| A-5 | A GitHub-hosted runner builds both architectures within the job limit | `preview.yml` runs the same producer with a 90 minute timeout | Nightly times out | First workflow run | unvalidated |
| A-6 | Pages bandwidth (soft limit about 100 GB a month) covers lab starts at about 40 MB each | GitHub Pages usage limits | Pages throttles the site | Watch the repository's Pages usage after launch | unvalidated |
| A-7 | The preview binary behaves in the lab as the lab's own build did | Both use the feature manifest's daemon tags, the patched GOROOT and `GOARM64=v8.0`; the preview uses `-buildvcs=false` and a `preview-...` version where the lab used VCS info and a date version | The startup log or `ze version` reads differently | `TestRouterLabLauncherDownloadsNightly` reaches Established on the preview binary | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Nightly build fails and the site keeps serving yesterday's Ze | Failed workflow run | Deploy happens only after `preview check` passes, so the last good build stays live; the run failure is visible in the repository |
| R-2 | Main is broken at night and the published Ze starts but misbehaves in the lab | Ze2 never reaches Established | The launcher's readiness reports already surface it in the startup log; Thomas can dispatch the workflow on a chosen commit |
| R-3 | A newer Ze rejects the lab configs | Launcher log shows a config refusal | Configs are derived from the same commit as the binary and published in the same deployment, never kept in the image |
| R-4 | Visitor's network or GitHub is down | Download step fails | The launcher says what failed, why, and the address to check, and starts nothing |
| R-5 | Tampered or truncated download | Checksum line mismatch | Verify before unpacking; refuse and start nothing |
| R-6 | Lab start becomes noticeably slower (40 MB download plus unpack under emulation) | Startup log timings | Log the download and unpack durations; the image itself shrinks from 49 MB to about 11 MB and stays cached |
| R-7 | The mapped host name differs between page and launcher | Download fails with a name error | One Go declaration renders the page's value, and a test compares it with the launcher |
| R-8 | A second project joins the repository and one project's failed build removes the other's files from the site | A project directory missing after a deploy | Each run copies the live files of any project it did not rebuild into the new deployment |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | The homepage lab fails to start for visitors; shipped Ze is untouched |
| How is it reverted? | Republish the previous image and page assets to the website; the nightly repository can stay |
| Who else touches this path? | Website sessions editing `website/assets/js/router-lab.js` and `internal/le/site/home.go` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Start lab click on the generated homepage | → | `router-lab.js` `boot` passes the net route for the nightly site | `TestHomepageRouterLabStartsOnClick` extended to assert the `net` option and its route base |
| `ze-lab start` in the guest | → | download, verify, unpack, start | `TestRouterLabLauncherDownloadsNightly` (new, in `internal/le/site/browsertest`) boots the real image in a browser against a locally assembled nightly site served by the test |
| Nightly publication step on a preview bundle | → | site directory with the declared files | `TestNightlySiteLayout` (new; exercises the script on a fixture bundle) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The nightly workflow runs on a main commit not yet published | The Pages site serves the root `index.html` and `index.json`, and `ze/index.html`, `ze/build.json`, `ze/SHA256SUMS`, `ze/preview-manifest.json`, `ze/ze-linux-amd64.tar.gz`, `ze/ze-linux-arm64.tar.gz` and `ze/ze-lab-configs.tar.gz`, each at a fixed URL, with `access-control-allow-origin: *`; `build.json` and `ze/index.html` name that commit, and `ze/index.html` says it is an unsigned development build of `main`, not a release | The workflow file and README are the only files in the repository's git history, because the deployment is an Actions artifact |
| AC-2 | The workflow runs when the published commit equals main's tip | The run succeeds, says the build is current, and the site keeps serving the same files | None: an unchanged source has no reason to rebuild |
| AC-3 | `build-image.sh` builds the image | `unkernel.wasm` contains the kernel, the base initramfs and the launcher, and no `ze` binary and no lab config; `image-sizes.json` has no `zeBytes` or `configBytes` | The launcher stays in the image because it runs before any download |
| AC-4 | A visitor presses Start lab with the nightly site reachable | The startup log shows the download from the nightly site with its size and duration, the checksum check passing, the Ze version and commit, then Ze1 and Ze2 start and the BGP session reaches Established as today | The image's own base userland is unchanged |
| AC-5 | A downloaded archive does not match its `SHA256SUMS` line | The launcher prints that the download failed its checksum, the expected and received digests, and that pressing Start lab again retries; no daemon starts | None: an unverified binary is never run |
| AC-6 | The nightly site is unreachable | Within 60 seconds the launcher prints the address it tried, the error, and the fix (open the address in a browser tab, then Start lab again); no daemon starts | None |
| AC-7 | The homepage start card before boot | Kernel, filesystem and browser sizes come from the staged image as today; Ze's size and version come from `build.json` at runtime; when `build.json` cannot be read the card says Ze's size is unavailable rather than showing zero | The static part stays static because the image changes only on explicit demand |
| AC-8 | A guest program connects to any name other than the mapped one | The connection is refused promptly | The mapped name on port 80 is the only reachable destination, by Thomas's no-infrastructure ruling |
| AC-9 | Pause after both daemons are ready, reload, resume | The lab resumes with the Ze it downloaded, both CLIs reconnect | A resumed lab keeps its older Ze until the next fresh start, because the saved VM is self-contained |
| AC-10 | The publication step on a checked preview bundle | Each fixed-name archive is byte-identical to the versioned archive the preview manifest lists, and `SHA256SUMS` covers every published file | None |
| AC-11 | The documentation | `third_party/unkernel/README.md`, `docs/contributing/preview-artifacts.md` and `docs/architecture/testing/ci-workflows.md` describe the rolling build, its address, that it is not a release, and how to refresh the image | None |
| AC-12 | A run where Ze is current and another project's directory exists on the live site | The deployment still serves that directory unchanged | Every project's last good files survive a run that did not rebuild them |
| AC-13 | The new image is live under `unkernel-base.wasm` and tested on the site, then Thomas runs the cleanup commands the agent gave him | The website branch serves the lab from `unkernel-base.wasm`, holds no `unkernel.wasm` in any commit of its history, and a fresh clone of the Ze repository is smaller by the old images' size | The current `unkernel-base.wasm` stays: it is the one image the lab boots |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRouterLabDownloadWithoutZe` | `homeRouterLabDownload` accepts a manifest without `zeBytes` and `configBytes` and renders the breakdown with Ze's row left for runtime | |
| `TestRouterLabDownloadRefusesMismatch` | Existing refusal of a manifest that does not match its image still holds | |
| `TestNightlySiteLayout` | Publication step output: file set, fixed names byte-identical to versioned archives, `SHA256SUMS` lines, `build.json` fields, `index.html` generated from `build.json` | |
| `TestNightlyHostNameAgrees` | The launcher's download host and base equal the Go declaration the page renders | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Image size | 1 byte to 100 MiB | 100 MiB | 0 (empty image) | above 100 MiB |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `TestHomepageRouterLabStartsOnClick` | `internal/le/site/browsertest/` | Start lab passes the net route | |
| `TestRouterLabLauncherDownloadsNightly` | `internal/le/site/browsertest/` | Real guest downloads, verifies and starts both daemons from a local nightly site | |
| `TestRouterLabLauncherRefusesBadChecksum` | `internal/le/site/browsertest/` | A corrupted archive is refused with the AC-5 message | |
| `TestRouterLabPauseResumeWithNetwork` | `internal/le/site/browsertest/` | AC-9 | |

### Interop Tests (Scope: protocol)
N-A: tooling, no wire protocol of Ze changes.

## Subsystems changed

- `third_party/unkernel` - image without Ze; BusyBox gains the download, unpack and checksum applets; launcher downloads and verifies Ze; the config transform and the new publication step; `build-ze.sh` deleted; README rewritten for the new flow
- `website/assets/js` - the lab page boots the guest with one network route and reads `build.json` for the start card
- `internal/le/site` - the download estimate without Ze, the nightly base URL and host name declared once, and the browser tests

Outside this repository: `ze-software/nightly` gains `.github/workflows/nightly.yml` and its README.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No Ze config |
| YANG validation constraints | N-A | No Ze config |
| YANG custom validators | N-A | No Ze config |
| CLI commands/flags | N-A | No Ze or le command is added |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | N-A | No command |
| Functional test for new RPC/API | N-A | No RPC |
| Pipe completeness | N-A | No command output |
| Env var registration | N-A | No env var |
| Doctor check for runtime dependencies | N-A | The dependency is the website lab's, not the daemon's |
| Doctor code per problem class | N-A | Launcher messages follow `ai/rules/user-facing-errors.md` in the guest log |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | The lab is a website surface, not a Ze feature |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `third_party/unkernel/README.md` |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/ci-workflows.md` |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `website/AI.md` start card rows; `docs/contributing/preview-artifacts.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors` at implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The README's refresh commands |

## Design presentation

### What changes

Ze leaves the lab image. Each night a workflow in the new public repository
`ze-software/nightly` builds Ze from main with the existing preview producer
and publishes it to that repository's GitHub Pages site under fixed names in
`ze/`, with no git history; other projects can later publish beside it. When
a visitor starts the lab, the guest's launcher downloads Ze and the two lab
configurations over the emulator's network, checks them against the
published checksums and starts the daemons. The page maps one host name to
the nightly site and gives the guest no other network. The image shrinks to
the kernel and base system and is rebuilt only when the kernel or emulator
changes.

### Before and after

1. Refreshing Ze in the lab. Before: rebuild the image with
   `bash third_party/unkernel/build-image.sh tmp/browser-router-lab`, copy
   `dist/` into the website checkout, commit 49 MB, push. After: nothing; the
   next night's build is used by every new lab start.
2. The start card. Before: the Ze executable's size, fixed at image build
   time. After: the Ze row shows the size and version of the current nightly,
   read when the page loads.
3. The startup log. Before: starts with the Ze1 launch. After: starts with
   the download of `http://nightly.ze/ze-linux-arm64.tar.gz` and
   `ze-lab-configs.tar.gz`, their size
   and duration, the checksum passing, and the Ze version and commit, then
   the Ze1 launch as before.
4. Downloading Ze by hand. Before: no public build. After:
   `https://nightly.ze-software.net/ze/ze-linux-amd64.tar.gz` always
   holds the latest successful build of main.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A rolling GitHub Release on `ze-software/ze` | Release downloads carry no CORS header, so the browser cannot fetch them for the guest; it would also appear as a release before the release evidence gate |
| A relay server so the guest reaches GitHub directly | Extra infrastructure, ruled out by Thomas |
| Unkernel's own relay or mirror | Their allow lists exclude ze-software.net, and the lab would depend on a third party |
| Committing the nightly to the website branch | About 38 MB a night in the Ze repository's history, against the ruling that lab artifact history is not kept |
| The page downloads Ze and hands it to the guest as a second initramfs | Works without guest networking, but Thomas ruled the download happens in the guest image |
| Keeping `build-ze.sh` as the lab's compile recipe | A second recipe beside `BuildDaemon` that can drift; the preview already builds the same binary |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The downloader in the guest | (a) BusyBox's own `wget`, `tar`, `gunzip` and `sha256sum` applets (recommended: BusyBox is already built from source here, adds a few kilobytes, no new third-party code or licence); (b) a static `curl` built from its release source like `strace` (a new third-party archive, licence notice and build recipe, larger) | (a). In Thomas's words (voice-transcribed), 2026-12-15: "BusyBox's own wget" |
| C-2 | The address | (a) `https://ze-software.github.io/nightly/` (recommended for now: works today); (b) `https://nightly.ze-software.net/`, which needs one DNS record Thomas adds | (b). Thomas first answered "The default GitHub address", then (voice-transcribed, 2026-12-15) "give me the IP/cname i should use for nightly.ze-software.net"; read as choosing (b). The record is a CNAME from `nightly` to `ze-software.github.io.` |

## Implementation Steps

1. **Phase: Wiring** -- the page boots with the net route; the launcher's download step exists and fails against an empty site
   - Tests: `TestHomepageRouterLabStartsOnClick` (extended), `TestRouterLabLauncherDownloadsNightly`
   - Verify: A-1, A-2 and A-3 settled first, by a test archive on the nightly site and a local boot
2. **Phase: Publication step** -- the script that turns a checked preview bundle into the `ze/` directory, with the config transform moved out of `build-image.sh`
   - Tests: `TestNightlySiteLayout`, `TestNightlyHostNameAgrees`
3. **Phase: Image without Ze** -- `build-image.sh` drops the Ze payload, BusyBox gains the applets, `build-ze.sh` is deleted, `image-sizes.json` loses two fields, the site reader follows
   - Tests: `TestRouterLabDownloadWithoutZe`, `TestRouterLabDownloadRefusesMismatch`
4. **Phase: Launcher** -- download, verify, unpack, log, refuse with the AC-5 and AC-6 messages
   - Tests: `TestRouterLabLauncherDownloadsNightly`, `TestRouterLabLauncherRefusesBadChecksum`, `TestRouterLabPauseResumeWithNetwork`
5. **Phase: Nightly workflow** -- `ze-software/nightly` workflow: schedule and dispatch, skip when current while keeping every project's live files, preview run and check, publication step, Pages deploy
   - Verify: AC-1, AC-2 and AC-12 on consecutive runs
6. **Phase: Docs and publication** -- README, preview page, CI page, `website/AI.md` rows; rebuild the image once and publish it to the website under the new name `assets/router-lab/unkernel-base.wasm`, beside the old `unkernel.wasm`, with the lab page booting the new name
7. **Phase: Cleanup of the old image (after the site is proven on the new name)** -- remove `assets/router-lab/unkernel.wasm` from the website branch and rewrite that branch's history so no old image blob remains. The agent gives Thomas the exact commands, ready to paste, for the removal, the history rewrite and the force push, with the expected repository size before and after; he runs them, because a force push is a hard ban for agents
   - Verify: the website branch holds no `unkernel.wasm` blob in any commit, the live lab still starts, and the fresh clone size drops by the old images' size

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation |
| Correctness | No published file is compressed by Pages (A-1); checksum checked before unpack |
| Data flow | Binary built only by the preview producer; no second compile recipe remains |
| Operator errors | Launcher failures name what failed, why, and the fix |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Nightly site live | `curl -sSI https://nightly.ze-software.net/ze/build.json` shows 200 and `access-control-allow-origin: *` |
| Image without Ze | `image-sizes.json` has no `zeBytes`; image about 11 MB |
| `build-ze.sh` removed | file absent |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | The launcher verifies each downloaded archive's SHA-256 against `SHA256SUMS` fetched over the same route; both come over HTTPS from Pages to the browser. This detects truncation and corruption, not a compromised `ze-software/nightly` repository, which is the trust root of an unsigned rolling build |
| Workflow permissions | `contents: read`, `pages: write`, `id-token: write` only; no secrets; third-party actions pinned by SHA |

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

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Pages deployed from Actions in `ze-software/nightly` | Rolling GitHub Release; website branch; bucket | The only GitHub-hosted option the browser can fetch from with no git history and no infrastructure |
| Ze's files under `ze/` | Files at the site root | Thomas wants the repository to carry other projects' nightlies too |
| Guest downloads through `fetchRoutes` over plain HTTP | Relay; page-side download | No infrastructure, and the download stays in the guest as ruled |
| Reuse the preview producer | Keep `build-ze.sh` | One compile recipe for every shipped-flavour binary |
| Configs travel with the binary | Configs in the image | Repository configs follow the latest syntax, so they must come from the same commit |

## Known Limitations
- The rolling build is unsigned; its trust root is the `ze-software/nightly` repository and GitHub Pages' HTTPS.
- A resumed lab keeps the Ze it downloaded when it was started.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/le/site/` and `./le test unit pkg path ./internal/le/site/browsertest/`
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)
