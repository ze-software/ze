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

## CalVer Tagging Rules

Ze releases use a two-digit calendar version:

- First release of a UTC day: `YY.MM.DD` (for example `26.12.03`)
- Additional releases on the same UTC day: `YY.MM.DD.N` where `N` is `1`..`999`
  with no leading zero (`26.12.03.1`, `26.12.03.2`, ...)

Four-digit years (`2026.12.03`), leading `v` prefixes (`v26.12.03`), hyphens
(`26.12.03-1`), zero counters (`26.12.03.0`), and invalid calendar dates are
refused by `version.ParseRelease`.
<!-- source: internal/core/version/version.go -- ParseRelease, IsValidRelease, CompareReleases -->

Create a signed annotated tag on a clean `main` commit whose GitHub `verify.yml`
workflow has already succeeded:

```bash
git fetch origin
git status --short
git tag -s 26.12.03 -m "Release 26.12.03"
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
./le build release build tag 26.12.03
```

`CheckReleaseGate` (`internal/le/build/release/gate.go`) refuses before
compiling if:

- the working tree is dirty,
- the tag does not exist or its GPG signature does not verify,
- the tag date is after today UTC,
- the tagged commit's GitHub `verify.yml` workflow did not succeed, or
- the output directory (`dist/26.12.03/` by default) already contains files.

When all gates pass, `build` extracts a clean `git archive` of the tag,
cross-compiles every supported target with `CGO_ENABLED=0`, `-trimpath`,
`-buildvcs=false`, the daemon build tags from `feature-gates.txt`, pinned
architecture levels (`GOAMD64`, `GOARM`, `GOARM64`, `GO386`), and explicit
`-X main.version`, `-X main.commit`, and `-X main.buildDate` stamped from the
tag and tagged commit's UTC committer time.

`dist/26.12.03/` receives:

- Per-target archives (`ze_<T>_<os>_<arch>.tar.gz`, or `.zip` for Windows when
  supported) carrying the final-path versioned layout (`usr/local/bin/ze`
  launcher + `usr/local/lib/ze/<T>/ze`, `LICENSE`, `README.md`; no `vpp/` and
  no `install.sh`)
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
./le build release draft tag 26.12.03
```

`draft` creates a draft release on tag `26.12.03` with `CHANGELOG.md` as the
release notes and uploads every asset from `dist/26.12.03/`. Re-running `draft`
replaces existing assets while the release is still a draft and refuses if the
release is already published.

### 4. Push the signed tag and let CI rebuild as a read-only witness

Push the tag (explicit maintainer action — agents never push tags):

```bash
git push origin 26.12.03
```

Pushing a CalVer tag triggers `.github/workflows/release-rebuild.yml` with
`contents: read` permissions and zero signing secrets. That workflow:

1. Runs `./le build release rebuild tag 26.12.03`, producing unsigned artifacts
   and `hashes.json` (recording tag, commit, Go version, CI run ID, and the
   SHA-256 of every unsigned artifact, with `.rpm` files hashed past their
   OpenPGP signature header).
2. Uploads `hashes.json` as a workflow artifact.
3. Runs `./le build release smoke tag 26.12.03` on Debian 12 and Fedora 45
   (verifying package installation, `ze version`, locked `ze` user, `/etc/ze`
   preserved on removal, unsigned `.rpm` refusal on Fedora 45, and final-path
   tarball extraction).

Wait for the `release-rebuild.yml` run on `26.12.03` to turn green.

### 5. Verify CI hashes and publish

```bash
./le build release publish tag 26.12.03
```

`publish` downloads the CI `hashes.json` artifact for tag `26.12.03` and checks:

- tag, commit SHA, and Go toolchain version match the local build,
- the artifact set matches `checksums.txt` with no missing or extra files, and
- every artifact SHA-256 matches (hashing local `.rpm` files past their
  signature header).

On any mismatch, `publish` refuses, prints every differing field or artifact
with both values, and leaves the GitHub release as a draft.

When every hash matches, `publish`:

1. Publishes the immutable GitHub release (leaving draft state).
2. Pushes `dist/26.12.03/ze.rb` to `Formula/ze.rb` in
   `ze-software/homebrew-tap` via the GitHub Contents API.

If the release publishes cleanly but the tap push fails (network or auth
error), fix the issue and re-run `./le build release publish tag 26.12.03`:
when the release is already published and its hashes match, `publish` skips
release publication and retries only the Homebrew tap update.

## Same-Day Corrections and Rollback

Because published releases are immutable, never delete or re-tag a published
release. To fix a regression found on the same UTC day:

1. Land the fix commit on `main` and wait for `verify.yml` to pass.
2. Tag the next same-day counter (`26.12.03.1`, then `26.12.03.2`, ...):

```bash
git tag -s 26.12.03.1 -m "Release 26.12.03.1"
```

3. Run `build`, `draft`, push the tag, wait for `release-rebuild.yml`, and run
   `publish`. Both `dpkg`, `rpm`, Homebrew, and Ze's `CompareReleases` order
   `26.12.03` < `26.12.03.1` < `26.12.03.2` < `26.12.03.10`.

On hosts that already installed a bad direct (`/usr/local`) release, operators
roll back without a separate rollback command:

```bash
sudo systemctl stop ze.service
sudo ze uninstall version 26.12.03
sudo systemctl start ze.service
```

The launcher at `/usr/local/bin/ze` automatically starts the previous latest
release in `/usr/local/lib/ze/`.
