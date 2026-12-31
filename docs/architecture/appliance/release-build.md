# Release build and packaging

`./le build release` turns a signed release tag (`YY.WW.DR`: ISO week-year, ISO week, ISO weekday, release `1-9` within that day)
into reproducible per-target release archives, Debian (`.deb`) and GPG-signed
RPM (`.rpm`) packages, per-target signed update statements, a Homebrew formula
(`ze.rb`), a news-fragment `CHANGELOG.md`, and GPG-signed `checksums.txt`.
Every Linux and macOS install channel (tarball, `.deb`, `.rpm`, Homebrew) uses
one versioned directory layout (`<prefix>/bin/ze` launcher script and
`<prefix>/lib/ze/<release>/ze`), while the gokrazy appliance stays immutable
and takes images only through `gokrazy-ab`.

## Architecture

### Versioned install layout and launcher

`internal/core/installlayout` is the single core-leaf declaration of the
installed layout:

- `<prefix>/bin/ze` -- embedded POSIX `sh` launcher (`launcher.sh`), never a
  symlink, selecting the newest valid release under `<prefix>/lib/ze/` unless
  `ZE_VERSION` names another installed release, and carrying the file-work
  hooks `ze install release <tarball>`, `ze uninstall version <release>`, and
  `ze uninstall all`. `install release` extracts into the launcher's own prefix,
  dropping the archive's `usr/local`. That prefix is found from the launcher's
  real path, after every symbolic link. The check and the extraction read one
  private copy of the archive. The version goes into a hidden directory
  first, and only a complete one is renamed into place. `uninstall all`
  deletes only when the version answers exit status 10, "removal completed", and
  tells the version so in `ZE_REMOVAL_REPORT`
  (`docs/architecture/cli/plugin-modes.md`, "Native installation commands").
- `<prefix>/lib/ze/<release>/ze` -- real `ze` executable per release
  (`YY.WW.DR`, validated by `internal/core/version`; every field has a fixed
  width, so the launcher and Go order names field by field and that order
  equals their text order). Version directories carry `ze`, `LICENSE`, and
  `README.md` with no loose `vpp/` directory: VPP is supported in the first
  release (`3c5ba4d6da`), and every Linux release target embeds the pinned VPP
  bundle into `ze` via `ze_vpp_runtime` ("The VPP pin" below). Release builds
  fetch the bundle and LGPL source archives strictly by SHA-256
  (`VPPBundlePin` in `vppbundle.go`) without ever
  building VPP during the release build, publish LGPL source archives into
  `checksums.txt`, `SHA256SUMS`, and `release-manifest.json`, include zero VPP
  binaries/libraries directly as package/tarball members, and add
  `ze-vpp@.service` companions plus `/usr/share/doc/ze/copyright` naming all
  bundled VPP components on DEB and RPM (`IncludeVPP`,
  `PackageServiceFilesWithVPP`, `RenderPackageCopyrightWithVPP`).
- `<prefix>/share/ze/install-method` -- optional package-manager ownership
  marker (`deb`, `rpm`, or `homebrew`).

`internal/core/paths` classifies versioned binaries and Homebrew Cellar paths
(`<brew>/Cellar/ze/<ver>/...` -> `<brew>/etc/ze` and `<brew>/var/lib/ze`) so
upgrades never lose configuration. `internal/plugins/local` owns
`ze show version list` and daemon-in-use checks, and `internal/plugins/systemd`
generates `ze.service` targeting the launcher and accepts `root`- or
`ze`-owned version directories under `/usr/local/lib/ze`.
<!-- source: internal/core/version/version.go -- ParseRelease, IsValidRelease, CompareReleases -->
<!-- source: internal/core/installlayout/layout.go -- PrefixFromBinary, ListVersions, SelectVersion, InstallMethod, LauncherScript -->
<!-- source: internal/core/installlayout/launcher.sh -- select_version, handle_install_release, handle_uninstall_version, handle_uninstall_all -->
<!-- source: internal/core/paths/paths.go -- classifyBinary, homebrewPrefix, ConfigDirFromBinary -->
<!-- source: internal/plugins/local/versions.go -- version listing and daemon-in-use checks -->
<!-- source: internal/plugins/systemd/unit.go -- BuildUnitFile -->
<!-- source: internal/plugins/systemd/native_trust.go -- trustedExecutable -->

### Package-managed update backend and archive self-update

On non-gokrazy hosts, `system.NewBackend` probes
`<prefix>/share/ze/install-method` beside the resolved binary and selects
`package-managed` (`backend_package.go`) whenever a marker is present or
unreadable (fail-closed), refusing all update mutations with `*opererr.Error`
naming the upgrade path. Direct installs without a marker select
`ze-self-update`, which verifies signed statements, unpacks release archives
into a dot-prefixed staging directory under `<prefix>/lib/ze/`, atomically
renames the version directory into place, and restarts through the launcher.
`internal/component/config/system/doctor.go` checks install-method validity
(`doctor-install-method`, `doctor-install-method-unknown`), Ze home writability
(`doctor-ze-home-not-writable`), launcher freshness (`doctor-launcher-outdated`),
and package-managed auto-apply conflicts (`doctor-update-package-managed` when
`system/update-check/auto-apply` is enabled on a package-managed host).
<!-- source: internal/component/config/system/backend.go -- NewBackend, BackendPackageManaged -->
<!-- source: internal/component/config/system/backend_package.go -- packageManagedBackend, newPackageManagedBackend -->
<!-- source: internal/component/config/system/doctor.go -- checkInstallMethod, checkZeHomeWritable, checkLauncherOutdated, checkUpdateBackendConfig -->
<!-- source: internal/component/config/system/register_doctor_codes.go -- codeUpdatePackageManaged -->
<!-- source: internal/component/config/system/selfupdate.go -- selfUpdater -->

### Release build tooling and site key publication

`internal/le/build/release/` implements `./le build release` with one
authoritative target matrix (`targets.go`), pre-build gates (`gate.go`: clean
tree, signed tag, a tag release digit of `1-9` (`0` is only ever the day's
first nightly), the tag's day not after the current UTC day, green
`verify.yml`, fresh output dir),
clean `git archive` compilation with `CGO_ENABLED=0`, `-trimpath`,
`-buildvcs=false`, `feature-gates.txt` daemon tags, and pinned `GOAMD64`,
`GOARM`, `GOARM64`, and `GO386` (`build.go`), deterministic USTAR `.tar.gz` /
`.zip` assembly (`archive.go`), deterministic pure-Go SPDX 2.3 binary SBOMs
(`ze_<T>_linux_<arch>.spdx.json` via `appliance.WriteBinarySBOM` stamped with
`meta.CommitTime`), deterministic `.deb` (stdlib GNU `ar` + USTAR
`tar` + zero-`ModTime` `gzip`) and `.rpm` (`github.com/google/rpmpack@v0.7.1`)
packaging (`packages.go`, `completions.go`, `scripts.go`, and embedded POSIX
`/bin/sh` maintainer scripts under `scripts/{preinstall,postinstall,preremove,postremove}.sh`).
`PackageUnitContent` renders `/usr/lib/systemd/system/ze.service` via
`systemd.BuildUnitFile` with `WritableZeHome: ""` and
`LoadKernelModulesPreStep: true` so root-owned `/usr` package installs run
`ExecStartPre=+/usr/bin/ze kernel module load` and the matching `ExecReload`
pre-step before SIGHUP while keeping the daemon unprivileged. Both `.deb` and
`.rpm` packages ship `/usr/lib/sysusers.d/ze.conf`, `/usr/lib/tmpfiles.d/ze.conf`
and `ze-package.conf`, bash/zsh/fish vendor completions generated from a
host-native tagged `ze` binary (`completions.go`, never from `le`), dependency
headers (`Depends`/`Requires`), and crash-safe maintainer scripts that snapshot
prior systemd state into `/var/lib/ze-package/transaction.json` (`0600 root:root`,
`schema=1`), run `ze init --automatic` on fresh install, preserve `/etc/ze`,
admin drop-ins, `/dev/null` masks, `policy-rc.d`, and RPM presets across
install/upgrade/downgrade/retry/remove, and delete `/etc/ze` only on DEB purge;
`.rpm` packages also ship `/usr/lib/systemd/system-preset/50-ze.preset` and
`/usr/share/licenses/ze/LICENSE` (`%license`). Release builds emit GPG detached
signatures + per-target `ssh-agent` SSHSIG update statements (`sign.go`), RPM
signature-header-skipping hashing and CI hash-list comparison (`compare.go`),
sorted SHA-256 `checksums.txt{,.asc}`, closed `release-manifest.json{,.asc}`,
`SHA256SUMS{,.asc}`, and `VerifyReleaseEnvelope` (`checksums.go`, `envelope.go`),
Homebrew `ze.rb` rendering derived from the target table (`formula.go`),
news-fragment `CHANGELOG.md` generation (`changelog.go`), GitHub `draft`/`publish`
+ Contents API Homebrew tap update (`github.go`), and Debian 12 / Fedora 45 /
macOS formula smoke verification (`smoke.go`). Maintainer runbook:
[docs/contributing/releasing.md](../../contributing/releasing.md).

### The VPP pin

`deploy/release/vpp-bundle.json` is the VPP pin. `build` and `rebuild` read it
from the extracted tree of the tag, never from the working tree, so the
maintainer and the CI witness embed the same VPP. It holds the VPP version, the
source commit, the patch digest, the bundle key, name, URL and SHA-256 of the
archive and the manifest for each Linux architecture, the source archives, and
the component licences with their texts.

A Linux target is refused before any target compiles when:

- the tag has no pin, or the pin is malformed or has an unknown key,
- the pin has no bundle for the target's architecture, or
- the bundle was built from other inputs than the tag holds.

The last check recomputes the bundle cache key (`appliance.VPPBundleCacheKey`)
from the tag and compares it with the pin's. The key covers the VPP commit and
the patches, and also the build recipe and the plugin list, which the patch
digest leaves out. So each change to any of them needs new bundles and a new
pin before the next release, and before the next nightly. A target that is not Linux needs no pin.

`./le build release vpp-pin` writes the pin, so nobody types a digest. It takes
each bundle from this host's cache, or from a directory copied from the host
that built it (`bundle <directory>`). A copied directory must keep the name of
its cache entry: the bundle's manifest records only the commit and the patch
digest, and the name carries the key of every input. The action copies the
files to publish into the `assets` directory under names that differ for each
architecture, and publishes the pin last, by atomic rename. It uploads nothing.
<!-- source: internal/le/build/release/vpppin.go -- LoadVPPBundlePin, checkPinMatchesTree, pinnedBundleFor -->
<!-- source: internal/le/build/release/vpppin_write.go -- WriteVPPBundlePin -->
<!-- source: internal/le/build/release/vppbundle.go -- StageEmbeddedVPPBundle, CopyPinnedVPPSources -->
<!-- test: internal/le/build/release/vpppin_test.go TestVPPPinFromBundlesBuildsEveryLinuxTarget, TestLinuxReleaseWithoutAUsableVPPPinIsRefused -->

### The nightly preview

The nightly preview (`internal/le/build/preview`) reads the same pin from the
checkout it builds (`LoadVPPBundlePin`), with the same refusals, and every
download it makes carries the pinned VPP. It differs from a release in two ways.
It embeds the bundle through the overlay of a local build
([build-artifacts.md](build-artifacts.md#embedding-the-bundle-in-a-local-build)),
because it compiles the checkout and stages no copy of it. It also builds one
arm64 binary without VPP, for the website's router lab alone. Its Debian packages
use `IncludeVPP`, and `CopyPinnedVPPSources` puts the LGPL sources beside them.
The checks are in
[preview-artifacts.md](../../contributing/preview-artifacts.md#the-vpp-a-preview-carries).

The preview writes its archives
with the same `WriteTarGzArchive`, so a nightly unpacks at `/` into the release
layout, under the numeric release name of its build day. It carries no
signature and no update statement, so `ze install release` refuses it when a
version is installed. In an empty prefix nothing can check an archive, so the
launcher installs a nightly there with a warning.
<!-- source: internal/le/build/preview/archive.go -- writeArchive, membersOf -->
<!-- source: internal/le/build/preview/vpp.go -- loadPin, stageVPP, writeVPPOffer -->
<!-- source: internal/plugins/local/versions.go -- versionRuntime.verifyRelease, readReleaseSidecars -->

`internal/le/site/build.go` (`publishReleaseKey`) stages
`website/release/ze-release.asc` atomically into `<out>/release/ze-release.asc`
when present and excludes retired `install.sh` (`internal/le/site/paths.go`).
<!-- source: internal/le/build/release/actions.go -- Actions, Answer -->
<!-- source: internal/le/build/release/targets.go -- AllTargets, SupportedTargets -->
<!-- source: internal/le/build/release/gate.go -- CheckReleaseGate -->
<!-- source: internal/le/build/release/build.go -- Build, Rebuild, BinarySBOMName -->
<!-- source: internal/le/build/release/archive.go -- WriteArchive -->
<!-- source: internal/le/build/release/completions.go -- GeneratePackageCompletions -->
<!-- source: internal/le/build/release/packages.go -- PackageUnitContent, WriteDebPackage, WriteRPMPackage -->
<!-- source: internal/le/build/release/scripts.go -- MaintainerScripts -->
<!-- source: internal/le/build/release/sign.go -- SignChecksums, SignDetachedASCII, EmitUpdateStatements -->
<!-- source: internal/le/build/release/compare.go -- HashRPMWithoutSignatureHeader, CompareHashLists -->
<!-- source: internal/le/build/release/checksums.go -- WriteChecksums, WriteSHA256SUMS -->
<!-- source: internal/le/build/release/envelope.go -- WriteReleaseManifest, VerifyReleaseEnvelope -->
<!-- source: internal/appliance/sbom.go -- WriteBinarySBOM -->
<!-- source: internal/le/build/release/formula.go -- RenderFormula -->
<!-- source: internal/le/build/release/changelog.go -- GenerateChangelog -->
<!-- source: internal/le/build/release/github.go -- Draft, Publish -->
<!-- source: internal/le/build/release/smoke.go -- Smoke -->
<!-- source: internal/le/site/build.go -- publishReleaseKey -->

## Facts

Each row below states one upstream toolchain, packaging, distribution, or
standards behavior that the release build (`spec-release-build`) relies
on. External specifications whose texts are not kept in this repository are
tracked as source-restricted summaries under `standards/fhs/short/fhs-3.0.md`,
`standards/debian/short/debian-policy.md`, and
`standards/rpm/short/rpm-file-format.md`. Every row's Status records the
verification evidence or source inspection that settled it.

| Fact | Source | Status | Date |
|------|--------|--------|------|
| Vendored `github.com/google/rpmpack@v0.7.1` assembles deterministic `.rpm` packages (with OpenPGP `SetPGPSigner` callback, fixed `BuildHost`, `BuildTime`, sorted files/tags, and fixed-block `pgzip` gzip compression) bringing only 3 transitive modules (`cavaliergopher/cpio`, `klauspost/pgzip`, `ulikunitz/xz`); deterministic `.deb` packages are assembled directly with Go's stdlib (`ar` + USTAR `tar` + zero-`ModTime` `gzip`). (Adopted by owner ruling 2026-12-03 after `nfpm/v2@v2.47.0` and `v2.49.0` failed module resolution against Ze's `gobwas/glob v1.0.0` via `fileglob`.) | vendor/github.com/google/rpmpack/rpm.go, internal/le/build/release/packages.go | verified: vendored at commit 5f8b0dfe51 and verified across Darwin/arm64 and Linux/x86_64 at commit b59eea4349 (all 10 artifacts byte-identical) | 2026-12-03 |
| Explicit file headers (`MTime` fixed to commit time, `BuildHost` fixed to `"ze-release-builder"`, root:root owner/group, sorted entries, zero gzip `ModTime`) produce byte-identical `.deb` and `.rpm` packages across Darwin/arm64 and Linux/x86_64 builders. | vendor/github.com/google/rpmpack/rpm.go, internal/le/build/release/packages.go | verified: on 2026-12-03 at commit b59eea4349, Darwin/arm64 and Linux/x86_64 produced byte-identical SHA-256 digests for `ze_26.12.03_{amd64,arm64}.deb` and `ze-26.12.03-1.{x86_64,aarch64}.rpm` (both full and past signature header) | 2026-12-03 |
| Fedora 45 (Enforcing signature checking by default) and RPM 6.x refuse to install unsigned `.rpm` packages by default unless explicitly overridden with `--nosignature`. | https://fedoraproject.org/wiki/Changes/Enforcing_signature_checking_by_default Fedora-45 Enforcing_signature_checking_by_default, https://rpm-software-management.github.io/rpm/manual/format_v6.html 6.0 format_v6 | verified: on 2026-12-03 in `fedora:45` (RPM 6.1.0), `rpm -i` refused unsigned `ze-26.12.03-1.x86_64.rpm` (`does not verify: no signature`) and installed the GPG-signed RPM cleanly after `rpm --import` | 2026-12-03 |
| An RPM package file consists of a 96-byte lead, a signature header (padded to an 8-byte boundary), a main header, and a payload; `rpmpack` writes OpenPGP signatures only in the signature header, leaving the lead, main header, and payload byte-identical to the unsigned build. | https://rpm-software-management.github.io/rpm/manual/format_v4.html 4.x format_v4, vendor/github.com/google/rpmpack/rpm.go | verified: `TestRealRPMSignedAndUnsignedHashIdentically` and live GPG-signed vs unsigned `ze-26.12.03-1.x86_64.rpm` produced identical `HashRPMFileWithoutSignatureHeader` SHA-256 (`c81d3b8b...`) | 2026-12-03 |
| With CGO_ENABLED=0, -trimpath, -buildvcs=false, pinned GOAMD64/GOARM/GOARM64/GO386, the same Go toolchain, vendored modules, and explicit -X ldflags for version, commit, and build date, a darwin host and a linux host produce byte-identical Go binaries for the same GOOS/GOARCH. | https://go.dev/blog/rebuild 2023-08-14 rebuild, https://go.dev/doc/go1.24 go1.24 buildvcs | verified: on 2026-12-03 at commits aa913e4ccb and b59eea4349, cross-host builds on Darwin/arm64 and Linux/x86_64 produced byte-identical SHA-256 digests across all 4 supported targets (linux/amd64, linux/arm64, darwin/amd64, darwin/arm64) | 2026-12-03 |
| Go's internal linker ad-hoc signs darwin Mach-O binaries with the fixed code-signature identifier a.out, producing deterministic output across hosts without Apple signing tools. | https://github.com/golang/go go1.24 src/cmd/link/internal/ld/macho.go | verified: on 2026-12-03 at commits aa913e4ccb and b59eea4349, darwin/amd64 and darwin/arm64 binaries built on Darwin/arm64 and Linux/x86_64 produced byte-identical SHA-256 digests | 2026-12-03 |
| Go's archive/tar, archive/zip, and compress/gzip packages produce deterministic archives only when callers populate explicit headers (USTAR format, mtime truncated to seconds, uid/gid 0, fixed user and group names, explicit mode, sorted entries, and a zero gzip ModTime) rather than tar.FileInfoHeader or AddFS, which copy host filesystem metadata. | https://github.com/golang/go go1.24 src/archive/tar/writer.go, https://github.com/golang/go go1.24 src/archive/zip/writer.go, https://github.com/golang/go go1.24 src/compress/gzip/gzip.go | verified: TestArtifactsReproducible (internal/le/build/release/build_test.go) and the 2026-12-03 Darwin/arm64 vs Linux/x86_64 4-target archive comparisons produced byte-identical .tar.gz archives across hosts, directories, and umasks | 2026-12-03 |
| In the GitHub Releases API, only users with push access receive listings for draft releases, so a contents: read workflow token cannot read a draft release or its assets. | https://docs.github.com/en/rest/releases/releases 2026-01-01 list-releases | unverified: settles during the Phase 13 scratch GitHub repository rehearsal running release-rebuild.yml with contents: read against a draft release | 2026-12-03 |
| Once a GitHub immutable release (GA 2025-10-28) is published, its assets cannot be added, changed, or deleted and its tag cannot move, so uploading assets to a draft release before publishing is the supported flow. | https://docs.github.com/en/code-security/supply-chain-security/understanding-your-software-supply-chain/immutable-releases 2025-10-28 immutable-releases | unverified: settles during the Phase 13 scratch GitHub repository rehearsal with immutable releases enabled | 2026-12-03 |
| Only a Homebrew formula supports a service do block (brew services / launchd on macOS) and per-OS/per-arch URL and hash blocks in one file; Homebrew casks have no service block and apply macOS Gatekeeper quarantine to downloads, blocking unsigned binaries, whereas formula downloads are not quarantined. | https://docs.brew.sh/Formula-Cookbook 2026-01-01 Formula-Cookbook, https://goreleaser.com/deprecations/ 2026-01-01 homebrew-casks | unverified: formula rendering is unit-tested in TestFormulaCoversSupportedTargets; settles in the macOS Homebrew formula smoke test and Phase 13 rehearsal | 2026-12-03 |
| During a package upgrade, dpkg and rpm unpack the new package's files before removing obsolete files from the old version and run the post-install script after unpacking, so both version directories can exist briefly before post-install restarts a running service. | https://www.debian.org/doc/debian-policy/ch-maintainerscripts.html 4.7.0.0 ch-maintainerscripts, https://rpm-software-management.github.io/rpm/manual/scriptlets.html 6.0 scriptlets | verified: on 2026-12-03, Debian 12 (`dpkg -i`) and Fedora 45 (`rpm -U`) upgrade smoke tests cleanly upgraded `26.12.03` to `26.12.03.1`, removing `/usr/lib/ze/26.12.03` and activating `/usr/lib/ze/26.12.03.1` | 2026-12-03 |
| Filesystem Hierarchy Standard 3.0 places locally installed software not managed by the system package manager under /usr/local (binaries in /usr/local/bin, package libraries and private binaries in /usr/local/lib/<pkg>), vendor-packaged binaries under /usr/bin, private libraries under /usr/lib/<pkg>, architecture-independent data under /usr/share/<pkg>, and host-specific configuration under /etc/<pkg>. | https://refspecs.linuxfoundation.org/FHS_3.0/fhs/index.html 3.0 ch04s09, https://refspecs.linuxfoundation.org/FHS_3.0/fhs/index.html 3.0 ch03s07 | verified: on 2026-12-07 at commit 790264d3bd, booted KVM VMs on Debian 12, Ubuntu 24.04.5, Rocky Linux 9.9, and Fedora 41 installed `/usr/bin/ze`, `/usr/lib/ze/<release>/ze`, `/usr/share/ze/install-method`, and `/etc/ze` cleanly with `ze doctor '\|' json` reporting `ready: true` (summary in `standards/fhs/short/fhs-3.0.md`) | 2026-12-07 |
| Debian Policy places vendor systemd unit files in /usr/lib/systemd/system/, copyright files in /usr/share/doc/<package>/copyright, preserves configuration files under /etc/ on package removal (deleting them only on purge), and treats a hyphen in a Debian package version string as the separator before the Debian revision (and RPM forbids hyphens in the Version tag), whereas dot-separated numeric suffixes like YY.MM.DD.N compare numerically in both dpkg and rpm. | https://www.debian.org/doc/debian-policy/ch-controlfields.html 4.7.0.0 version-numbering, https://www.debian.org/doc/debian-policy/ch-files.html 4.7.0.0 ch-files, https://rpm-software-management.github.io/rpm/manual/spec.html 6.0 version-tag | verified: on 2026-12-03 and 2026-12-07, booted Debian 12, Ubuntu 24.04.5, Rocky Linux 9.9, and Fedora 41 VMs verified `26.12.06` <-> `26.12.06.1` numeric upgrade/downgrade ordering, unit/copyright placement, `/etc/ze` + `ze` user preservation on remove, and `/etc/ze` deletion only on DEB purge | 2026-12-07 |
| Vendored `github.com/google/rpmpack@v0.7.1` exposes `(*RPM).AddPrein`, `AddPostin`, `AddPreun`, `AddPostun`, `RPMMetaData.Requires` (`Relations`), and `rpmpack.LicenceFile` (`FileType`) for deterministic RPM scriptlets, dependency headers, and `%license` file flags. | vendor/github.com/google/rpmpack/rpm.go, vendor/github.com/google/rpmpack/file_types.go | verified: on 2026-12-06/07 at commit 790264d3bd via `TestDebAndRPMPayloadAndScriptsComplete` and live `rpm -qp --scripts -l -L` + install/upgrade/downgrade/erase on `rockylinux:9`, `fedora:41`, and booted Rocky 9.9 & Fedora 41 KVM VMs | 2026-12-07 |
| On systemd Linux hosts, `[ -d /run/systemd/system ]` distinguishes a live PID-1 systemd runtime from chroots and non-PID1 containers, `/usr/lib/sysusers.d/*.conf` and `/usr/lib/tmpfiles.d/*.conf` declare vendor system accounts and state directories, `/usr/lib/systemd/system-preset/*.preset` governs RPM vendor enablement presets, a symlink `/etc/systemd/system/ze.service -> /dev/null` masks the unit (`LoadState=masked`), Debian `policy-rc.d` (exit 101) suppresses service starts, and `systemctl show --property=<P> ze.service` outputs one `Key=Value` line per requested property. | https://www.freedesktop.org/software/systemd/man/latest/systemctl.html 255 systemctl-show, https://www.freedesktop.org/software/systemd/man/latest/sysusers.d.html 255 sysusers.d, https://www.freedesktop.org/software/systemd/man/latest/tmpfiles.d.html 255 tmpfiles.d, https://www.freedesktop.org/software/systemd/man/latest/systemd.preset.html 255 systemd.preset | verified: on 2026-12-06/07 at commit 790264d3bd across 4 non-PID1 containers (`debian:12`, `ubuntu:24.04`, `rockylinux:9`, `fedora:41`) and 4 booted PID-1 KVM VMs (Debian 12 systemd 252, Ubuntu 24.04.5 systemd 255, Rocky 9.9 systemd 252, Fedora 41 systemd 256); note Debian 12 merged-usr reports `FragmentPath=/lib/systemd/system/ze.service` resolving to `/usr/lib/systemd/system/ze.service` | 2026-12-07 |
| Debian `dpkg` invokes `preinst` (`install`, `upgrade`, `abort-upgrade`), `postinst` (`configure`, `abort-upgrade`, `abort-remove`, `abort-deconfigure`), `prerm` (`remove`, `upgrade`, `deconfigure`, `failed-upgrade`), and `postrm` (`remove`, `purge`, `upgrade`, `failed-upgrade`, `abort-install`, `abort-upgrade`, `disappear`); RPM invokes `%pre`, `%post`, `%preun`, and `%postun` with `$1=1` on fresh install, `$1>=2` on upgrade/reinstall/downgrade (`%pre`/`%post`) and `$1>=1` on upgrade (`%preun`/`%postun`), and `$1=0` on final erase. | https://www.debian.org/doc/debian-policy/ch-maintainerscripts.html 4.7.0.0 ch-maintainerscripts, https://rpm-software-management.github.io/rpm/manual/scriptlets.html 6.0 scriptlets | verified: on 2026-12-06/07 at commit 790264d3bd via `TestMaintainerScriptsPOSIXAndTransactions` (`dash -n`/`sh -n`), 4 non-PID1 containers, and 4 booted KVM VMs (Debian 12, Ubuntu 24.04.5, Rocky 9.9, Fedora 41) exercising fresh install, active upgrade, stopped downgrade, interrupted transaction retry, remove/erase, and DEB purge | 2026-12-07 |
| SPDX 2.3 JSON documents require `spdxVersion: "SPDX-2.3"`, `dataLicense: "CC0-1.0"`, `SPDXID: "SPDXRef-DOCUMENT"`, `creationInfo.created` (RFC 3339 UTC), and `documentNamespace`; passing a deterministic commit timestamp (rather than wall-clock `time.Now`) makes `internal/appliance/sbom.go` output byte-identical across repeated builds. | https://spdx.github.io/spdx-spec/v2.3/document-creation-information/ v2.3 document-creation-information, internal/appliance/sbom.go | verified: on 2026-12-06/07 at commit 790264d3bd via `TestWriteBinarySBOMDeterministic`, `TestBuildEmitsSBOMAndClosedEnvelope`, and two real Linux/amd64 builds producing byte-identical `ze_26.12.06_linux_amd64.spdx.json` (`d4da4b5a...`) | 2026-12-07 |
| Linux package vendor shell completion drop-ins live at `/usr/share/bash-completion/completions/ze` (bash) and `/usr/share/fish/vendor_completions.d/ze.fish` (fish) on both DEB and RPM, `/usr/share/zsh/vendor-completions/_ze` on Debian/Ubuntu, and `/usr/share/zsh/site-functions/_ze` on Rocky/Fedora. | https://github.com/scop/bash-completion 2.11 README.md, https://fishshell.com/docs/current/completions.html 3.7 completions, https://zsh.sourceforge.io/Doc/Release/Completion-System.html 5.9 Completion-System | verified: on 2026-12-06/07 at commit 790264d3bd via `TestDebAndRPMPayloadAndScriptsComplete` and live package installation on booted Debian 12, Ubuntu 24.04.5, Rocky 9.9, and Fedora 41 KVM VMs | 2026-12-07 |
