# Releasing Ze

This runbook covers cutting, verifying, and publishing a Ze release through
`./le build release`. Maintainers build and sign locally on a trusted machine;
a read-only GitHub Actions workflow rebuilds the same tag unsigned as an
independent witness, and `./le build release publish` releases the draft only
after every artifact hash matches.
<!-- source: internal/le/build/release/actions.go -- Actions, Answer -->
<!-- source: internal/le/build/release/build.go -- Build, Rebuild -->

## Prerequisites and Key Setup

Two separate signing keys protect two different trust boundaries. Neither
private key ever enters CI or the repository.

### 1. Hardware GPG key (archives, checksums, RPMs)

1. Generate or load the release signing subkey on a hardware token (YubiKey or
   similar OpenPGP card) and configure Git to sign tags with it
   (`git config user.signingkey <KEYID>`, `git config tag.gpgSign true`).
2. Export the ASCII-armored public key and commit it at
   `website/release/ze-release.asc`:

```bash
gpg --armor --export <KEYID> > website/release/ze-release.asc
```

3. Run `./le site build` and publish the site so operators and `rpm --import`
   can fetch `https://ze-software.net/release/ze-release.asc`
   (`internal/le/site/build.go`, `publishReleaseKey`).
<!-- source: internal/le/site/build.go -- publishReleaseKey -->

### 2. OpenSSH `ssh-ed25519` release update key (signed update statements)

Official per-target update statements (`ze_<T>_<os>_<arch>.ze-update.json` and
`.sig`) use OpenSSH SSHSIG under namespace `ze-update@ze-software.net`
(`updatesig.NamespaceBinary`), signed via `ssh-agent`:

1. Load the release `ssh-ed25519` key into `ssh-agent` (`ssh-add`) so the
   private key stays in the agent or hardware token.
2. Add the corresponding `ssh-ed25519 ...` public key line (plus a next-key
   line during key rotation) to `pkg/updatesig/releasekeys/keys.go` before
   tagging so built binaries verify official statements against
   `releasekeys.Keys()` without requiring an operator-configured `trusted-key`.
<!-- source: pkg/updatesig/releasekeys/keys.go -- compiledKeys, Keys -->

### 3. GitHub CLI and repository settings

1. Authenticate `gh` with push/release permissions on `ze-software/ze` and
   `ze-software/homebrew-tap`:

```bash
gh auth status
```

2. Enable **Immutable releases** in the `ze-software/ze` GitHub repository
   settings (`Settings -> General -> Releases`). Once a release is published,
   its tag cannot move and its assets cannot be added, changed, or deleted.
3. Create the public `ze-software/homebrew-tap` repository (once) with a
   `Formula/` directory on its default branch (`main`). `./le build release
   publish` writes `Formula/ze.rb` there through the GitHub Contents API.

### 4. The VPP pin

Every Linux download carries Ze's own VPP, so `build` and `rebuild` refuse a
Linux target unless the tagged commit holds a VPP pin,
`deploy/release/vpp-bundle.json`, written for its VPP patches. The pin names <!-- doc-links: ignore (the pin file does not exist until the first bundles are hosted) -->
files that are already online when the release is built. Write it again after
each change to the patches, the build recipe or the plugin list in
`third_party/vpp-patches-v26.06/`:

1. Build the bundle on a host of each architecture, at the commit you will
   release from. The command reuses a bundle that is already in the cache:

```bash
./le build vpp bundle
```

2. On the host that writes the pin, copy the cache entry of the other
   architecture out of that host's `~/.cache/ze/vpp-bundle/`. Keep the
   directory's name.
3. Write the pin. Replace the URL with the location that will serve the files,
   and the last value with the directory you copied:

```bash
./le build release vpp-pin base-url https://example.org/ze-vpp assets tmp/vpp-assets bundle tmp/v26.06-amd64-0123456789abcdef
```

4. Upload every file of `tmp/vpp-assets/` to that location, under its own name. <!-- doc-links: ignore (tmp/vpp-assets/ is the output directory of the step above) -->
   The CI rebuild fetches them without credentials while the release is still a
   draft, so they cannot be assets of that draft.
5. Commit `deploy/release/vpp-bundle.json`, and wait for `verify.yml` to succeed <!-- doc-links: ignore (the pin file does not exist until the first bundles are hosted) -->
   on that commit before you tag it.
<!-- source: internal/le/build/release/vpppin_write.go -- WriteVPPBundlePin -->
<!-- source: internal/le/build/release/vpppin.go -- loadVPPBundlePin -->

## Release Tagging Rules

A Ze release is named `YY.WW.DR`, always 8 characters and 2 dots:

- `YY`: the ISO 8601 week-numbering year minus 2000 (`00`-`99`). It is the
  year the ISO week belongs to, never the calendar year: Friday 1 January 2027
  lies in week 53 of ISO year 2026, so a release that day is `26.53.5R`.
- `WW`: the ISO week, `01` through the last week of that ISO year (`52`, or
  `53` in a 53-week year: 2026 has 53 weeks, 2027 has 52, so `27.53.11` is
  refused).
- `D`: the ISO weekday of the release, `1` (Monday) through `7` (Sunday).
- `R`: the build's number within that day, `0`-`9`. The nightlies
  (`nightly-YY.WW.DR`) and the releases of a day share these digits. Each new
  build takes one more than the highest digit a build of that day already
  used, so the names of one day follow time. The day's first nightly is `0`.
  A release is never `0`: it takes one more than the highest digit of the day,
  or `1` when no build of the day used a digit above `0`. A day holds at most
  ten builds.

To pick the next tag, find the digits today already used:

1. `date -u +%g.%V.%u` prints today's `YY.WW.D`.
2. `curl -s https://nightly.ze-software.net/ze/build.json` shows the live
   nightly. Its `version` is `nightly-YY.WW.DR`, sometimes followed by
   `-dirty`. Its digit `R` counts only when its `YY.WW.D` is today's.
3. `git fetch --tags origin`, then `git tag -l "$(date -u +%g.%V.%u)[1-9]"`,
   lists today's release tags.

Tag the next digit: one more than the highest digit of steps 2 and 3, or `1`
when none of them is above `0`. On Wednesday 9 December 2026 (ISO week 50)
the nightly is `26.50.30`, so the first release is `26.50.31`. A nightly
later that day sees that tag and is `26.50.32`, and a release after it is
`26.50.33`. When a build of today already used `9`, no digit is left: tag
the release on the next UTC day. The nightly workflow chooses its digit the
same way, with `python3 third_party/unkernel/nightly.py next-index`
(`third_party/unkernel/README.md`, "Publish the nightly site"). Because
every field has a fixed width, comparing two names as text gives the same
order as comparing them field by field, and both follow time. Four-digit years
(`2026.50.31`), leading `v` prefixes (`v26.50.31`), the superseded day forms
(`26.12.09`, `26.12.09.1`), week `00`, a weekday `0`, `8` or `9`, a week past
the last of its ISO year, and any name that is not exactly 8 characters are
refused by `version.ParseRelease`. `./le build release build` also refuses a
tag whose release digit is `0`, because only the day's first nightly takes
`0`, and a tag that names a day after the current UTC day. Its refusal states
the digit rule with today's first release (`git tag -s 26.50.31` on
Wednesday 9 December 2026), right only when no build of today used a digit
above `0`, and its fix is the command of steps 2 and 3 that lists the digits
today already used. `./le build release draft` refusing a published release
names the same rule and command for the correction, a new release of today.
<!-- source: internal/core/version/version.go -- ParseRelease, DayRelease, IsValidRelease, CompareReleases -->
<!-- source: internal/le/build/release/gate.go -- CheckReleaseGate, stableTagRule, stableTagFix -->
<!-- source: internal/le/build/release/github.go -- Draft, correctionTagWhy, correctionTagFix -->
<!-- source: third_party/unkernel/nightly.py -- next_index, live_nightly_version, build_day -->

Create a signed annotated tag on a clean `main` commit whose GitHub `verify.yml`
workflow has already succeeded:

```bash
git fetch origin
git status --short
git tag -s 26.50.31 -m "Release 26.50.31"
```

Do not push the tag until the local build succeeds and the draft release is
ready (or push it right after `draft` so the CI witness starts immediately).

## Step-by-Step Release Procedure

### 1. Inspect the target matrix

```bash
./le build release targets
```

Supported targets are derived from the single table in
`internal/le/build/release/targets.go` (every unsupported matrix entry prints
its recorded blocker).
<!-- source: internal/le/build/release/targets.go -- AllTargets, SupportedTargets -->

### 2. Build and sign artifacts locally

```bash
./le build release build tag 26.50.31
```

`CheckReleaseGate` (`internal/le/build/release/gate.go`) refuses before
compiling if:

- the working tree is dirty,
- the tag does not exist or its GPG signature does not verify,
- the tag's release digit is `0` (the nightly's), or the tag names a day after
  the current UTC day,
- the tagged commit's GitHub `verify.yml` workflow did not succeed, or
- the output directory (`dist/26.50.31/` by default) already contains files.

When all gates pass, `build` extracts a clean `git archive` of the tag and reads
its [VPP pin](#4-the-vpp-pin). It refuses a Linux target here, before compiling,
if the pin is missing, names no bundle for that architecture, or was written for
other VPP patches. It then cross-compiles every supported target with `CGO_ENABLED=0`, `-trimpath`,
`-buildvcs=false`, the daemon build tags from `feature-gates.txt`, pinned
architecture levels (`GOAMD64`, `GOARM`, `GOARM64`, `GO386`), and explicit
`-X main.version`, `-X main.commit`, and `-X main.buildDate` stamped from the
tag and tagged commit's UTC committer time.

`dist/26.50.31/` receives:

- Per-target archives (`ze_<T>_<os>_<arch>.tar.gz`, or `.zip` for Windows when
  supported) carrying the final-path versioned layout (`usr/local/bin/ze`
  launcher + `usr/local/lib/ze/<T>/ze`, `LICENSE`, `README.md`; no `install.sh`,
  and no `vpp/`, because VPP is inside the Linux `ze`)
- The source archives of the LGPL libraries in the VPP bundle, as the pin names
  them
- Per-Linux-target `.deb` (pure-Go stdlib `ar` + USTAR `tar` + zero-`ModTime`
  `gzip`) and GPG-signed `.rpm` (vendored `rpmpack`) packages (`/usr/bin/ze`
  launcher, `/usr/lib/ze/<T>/ze`, `/usr/lib/systemd/system/ze.service` from
  `internal/plugins/systemd`, `/usr/share/ze/install-method`, `sysusers.d`,
  `tmpfiles.d`, RPM `50-ze.preset` and `%license`, bash/zsh/fish completions
  generated from tagged `ze`, copyright, and crash-safe POSIX maintainer scripts)
- Per-Linux-target deterministic SPDX 2.3 binary SBOMs
  (`ze_<T>_linux_<arch>.spdx.json` via `appliance.WriteBinarySBOM`)
- Per-target signed update statements (`ze_<T>_<os>_<arch>.ze-update.json` and
  `.sig`) signed via `ssh-agent`
- `ze.rb` (Homebrew formula covering every supported macOS and Linux target)
- `CHANGELOG.md` (generated from `website/changes/fragments/*.md` added since
  the previous release tag, grouped by topic — never commit subjects)
- Closed release envelope: `release-manifest.json` (+ `.asc`), `SHA256SUMS`
  (+ `.asc`), and `checksums.txt` (+ `.asc`), validated by `VerifyReleaseEnvelope`
<!-- source: internal/le/build/release/gate.go -- CheckReleaseGate -->
<!-- source: internal/le/build/release/archive.go -- WriteArchive -->
<!-- source: internal/le/build/release/packages.go -- PackageUnitContent, WriteDebPackage, WriteRPMPackage -->
<!-- source: internal/le/build/release/completions.go -- GeneratePackageCompletions -->
<!-- source: internal/le/build/release/scripts.go -- MaintainerScripts -->
<!-- source: internal/appliance/sbom.go -- WriteBinarySBOM -->
<!-- source: internal/le/build/release/formula.go -- RenderFormula -->
<!-- source: internal/le/build/release/changelog.go -- GenerateChangelog -->
<!-- source: internal/le/build/release/checksums.go -- WriteChecksums, WriteSHA256SUMS -->
<!-- source: internal/le/build/release/envelope.go -- WriteReleaseManifest, VerifyReleaseEnvelope -->

### 3. Upload the draft GitHub release

```bash
./le build release draft tag 26.50.31
```

`draft` creates a draft release on tag `26.50.31` with `CHANGELOG.md` as the
release notes and uploads every asset from `dist/26.50.31/`. Re-running `draft`
replaces existing assets while the release is still a draft and refuses if the
release is already published.

### 4. Push the signed tag and let CI rebuild as a read-only witness

Push the tag (explicit maintainer action — agents never push tags):

```bash
git push origin 26.50.31
```

Pushing a release tag triggers `.github/workflows/release-rebuild.yml` with
`contents: read` permissions and zero signing secrets. That workflow:

1. Runs `./le build release rebuild tag 26.50.31`, producing unsigned artifacts
   and `hashes.json` (recording tag, commit, Go version, CI run ID, and the
   SHA-256 of every unsigned artifact, with `.rpm` files hashed past their
   OpenPGP signature header).
2. Uploads `hashes.json` as a workflow artifact.
3. Runs `./le build release smoke tag 26.50.31` on Debian 12 and Fedora 45
   (verifying package installation, `ze version`, locked `ze` user, `/etc/ze`
   preserved on removal, unsigned `.rpm` refusal on Fedora 45, and final-path
   tarball extraction).

Wait for the `release-rebuild.yml` run on `26.50.31` to turn green.

### 5. Verify CI hashes and publish

```bash
./le build release publish tag 26.50.31
```

`publish` downloads the CI `hashes.json` artifact for tag `26.50.31` and checks:

- tag, commit SHA, and Go toolchain version match the local build,
- the artifact set matches `checksums.txt` with no missing or extra files, and
- every artifact SHA-256 matches (hashing local `.rpm` files past their
  signature header).

On any mismatch, `publish` refuses, prints every differing field or artifact
with both values, and leaves the GitHub release as a draft.

When every hash matches, `publish`:

1. Publishes the immutable GitHub release (leaving draft state).
2. Pushes `dist/26.50.31/ze.rb` to `Formula/ze.rb` in
   `ze-software/homebrew-tap` via the GitHub Contents API.

If the release publishes cleanly but the tap push fails (network or auth
error), fix the issue and re-run `./le build release publish tag 26.50.31`:
when the release is already published and its hashes match, `publish` skips
release publication and retries only the Homebrew tap update.

## Corrections and Rollback

Because published releases are immutable, never delete or re-tag a published
release. To fix a regression:

1. Land the fix commit on `main` and wait for `verify.yml` to pass.
2. Tag today's next digit, as "Release Tagging Rules" finds it (`26.50.32`
   after `26.50.31` when no nightly ran between them; on Thursday of that
   week, after its nightly `26.50.40`, `26.50.41`):

```bash
git tag -s 26.50.32 -m "Release 26.50.32"
```

3. Run `build`, `draft`, push the tag, wait for `release-rebuild.yml`, and run
   `publish`. Both `dpkg`, `rpm`, Homebrew, and Ze's `CompareReleases` order
   `26.50.30` < `26.50.31` < `26.50.32` < `26.50.41` < `26.51.11`, the same
   order the names have as text.

On hosts that already installed a bad direct (`/usr/local`) release, operators
roll back without a separate rollback command:

```bash
sudo systemctl stop ze.service
sudo ze uninstall version 26.50.31
sudo systemctl start ze.service
```

The launcher at `/usr/local/bin/ze` automatically starts the previous latest
release in `/usr/local/lib/ze/`.
