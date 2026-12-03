# Release build and packaging

`./le build release` turns a signed CalVer tag (`YY.MM.DD` or `YY.MM.DD.N`)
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
  `ze uninstall all`.
- `<prefix>/lib/ze/<release>/ze` -- real `ze` executable per CalVer release
  (`YY.MM.DD` or `YY.MM.DD.N`, validated and ordered numerically by
  `internal/core/version`). First-release directories carry `ze`, `LICENSE`,
  and `README.md` with no `vpp/` directory (VPP is post-release).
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
<!-- source: internal/plugins/systemd/unit.go -- buildUnitFile -->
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
(`doctor-ze-home-not-writable`), and launcher freshness
(`doctor-launcher-outdated`).
<!-- source: internal/component/config/system/backend.go -- NewBackend, BackendPackageManaged -->
<!-- source: internal/component/config/system/backend_package.go -- packageManagedBackend, newPackageManagedBackend -->
<!-- source: internal/component/config/system/doctor.go -- checkInstallMethod, checkZeHomeWritable, checkLauncherOutdated -->
<!-- source: internal/component/config/system/selfupdate.go -- selfUpdater -->

### Release build tooling and site key publication

`internal/le/build/release/` implements `./le build release` with one
authoritative target matrix (`targets.go`), pre-build gates (`gate.go`: clean
tree, signed tag, UTC date <= today, green `verify.yml`, fresh output dir),
clean `git archive` compilation with `CGO_ENABLED=0`, `-trimpath`,
`-buildvcs=false`, `feature-gates.txt` daemon tags, and pinned `GOAMD64`,
`GOARM`, `GOARM64`, and `GO386` (`build.go`), deterministic USTAR `.tar.gz` /
`.zip` assembly (`archive.go`), sorted SHA-256 `checksums.txt` (`checksums.go`),
Homebrew `ze.rb` rendering derived from the target table (`formula.go`), and
news-fragment `CHANGELOG.md` generation (`changelog.go`). Maintainer runbook:
[docs/contributing/releasing.md](../../contributing/releasing.md).

`internal/le/site/build.go` (`publishReleaseKey`) stages
`website/release/ze-release.asc` atomically into `<out>/release/ze-release.asc`
when present and excludes retired `install.sh` (`internal/le/site/paths.go`).
<!-- source: internal/le/build/release/actions.go -- Actions, Answer -->
<!-- source: internal/le/build/release/targets.go -- AllTargets, SupportedTargets -->
<!-- source: internal/le/build/release/gate.go -- CheckReleaseGate -->
<!-- source: internal/le/build/release/build.go -- Build, Rebuild -->
<!-- source: internal/le/build/release/archive.go -- WriteArchive -->
<!-- source: internal/le/build/release/checksums.go -- WriteChecksums -->
<!-- source: internal/le/build/release/formula.go -- RenderFormula -->
<!-- source: internal/le/build/release/changelog.go -- GenerateChangelog -->
<!-- source: internal/le/site/build.go -- publishReleaseKey -->

## Facts

Each row below states one upstream toolchain, packaging, distribution, or
standards behavior that `plan/release/delivery/spec-release-build.md` relies
on. External specifications whose texts are not kept in this repository are
tracked as source-restricted summaries under `standards/fhs/short/fhs-3.0.md`,
`standards/debian/short/debian-policy.md`, and
`standards/rpm/short/rpm-file-format.md`. Every row whose Status begins with
`unverified:` is quoted in `plan/release/delivery/spec-release-build.md` under
`### Choices for Thomas` until its settlement test or source inspection runs.

| Fact | Source | Status | Date |
|------|--------|--------|------|
| nFPM v2.47.0 assembles .deb and .rpm packages from an nfpm.Info struct in Go through the registered deb and rpm packagers without YAML, uses google/rpmpack v0.7.1 for RPMs (newer nFPM main switched RPM backends on 2026-09-15), and brings about 38 third-party modules into vendor/. | https://github.com/goreleaser/nfpm v2.47.0 nfpm.go, https://github.com/goreleaser/nfpm v2.47.0 rpm/rpm.go, https://github.com/goreleaser/nfpm v2.47.0 deb/deb.go, https://github.com/google/rpmpack v0.7.1 rpm.go | unverified: pending Phase 9 vendoring of github.com/goreleaser/nfpm/v2@v2.47.0 and go.mod/vendor inspection | 2026-12-03 |
| nFPM v2.47.0 produces byte-identical .deb and .rpm outputs across builders only when MTime is fixed to the commit time, RPM.BuildHost is set to a constant (otherwise defaulting to os.Hostname()), and every file is declared as an explicit content entry with fixed mode, mtime, owner, and group. | https://github.com/goreleaser/nfpm v2.47.0 rpm/rpm.go, https://github.com/goreleaser/nfpm v2.47.0 deb/deb.go | unverified: two-host binary and archive reproducibility (F-3) is verified; two-host .deb and .rpm reproducibility settles in Phase 9 after nFPM v2.47.0 lands | 2026-12-03 |
| Fedora 45 (Enforcing signature checking by default) and RPM 6.0 refuse to install unsigned .rpm packages by default unless explicitly overridden with --nosignature. | https://fedoraproject.org/wiki/Changes/Enforcing_signature_checking_by_default Fedora-45 Enforcing_signature_checking_by_default, https://rpm-software-management.github.io/rpm/manual/format_v6.html 6.0 format_v6 | unverified: settles when the Fedora 45 smoke test asserts rpm -i refuses an unsigned .rpm and installs the signed one (AC-17) | 2026-12-03 |
| An RPM package file consists of a 96-byte lead, a signature header (padded to an 8-byte boundary), a main header, and a payload; rpmpack writes OpenPGP signatures only in the signature header, leaving the lead, main header, and payload byte-identical to the unsigned build. | https://rpm-software-management.github.io/rpm/manual/format_v4.html 4.x format_v4, https://github.com/google/rpmpack v0.7.1 rpm.go | unverified: settles when TestRPMHashSkipsSignatureHeader runs against signed and unsigned Phase 9 builds | 2026-12-03 |
| With CGO_ENABLED=0, -trimpath, -buildvcs=false, pinned GOAMD64/GOARM/GOARM64/GO386, the same Go toolchain, vendored modules, and explicit -X ldflags for version, commit, and build date, a darwin host and a linux host produce byte-identical Go binaries for the same GOOS/GOARCH. | https://go.dev/blog/rebuild 2023-08-14 rebuild, https://go.dev/doc/go1.24 go1.24 buildvcs | verified: on 2026-12-03 at commit aa913e4ccb, cross-host builds on Darwin/arm64 and Linux/x86_64 produced byte-identical SHA-256 digests across all 4 supported targets (linux/amd64, linux/arm64, darwin/amd64, darwin/arm64) | 2026-12-03 |
| Go's internal linker ad-hoc signs darwin Mach-O binaries with the fixed code-signature identifier a.out, producing deterministic output across hosts without Apple signing tools. | https://github.com/golang/go go1.24 src/cmd/link/internal/ld/macho.go | verified: on 2026-12-03 at commit aa913e4ccb, darwin/amd64 and darwin/arm64 binaries built on Darwin/arm64 and Linux/x86_64 produced byte-identical SHA-256 digests | 2026-12-03 |
| Go's archive/tar, archive/zip, and compress/gzip packages produce deterministic archives only when callers populate explicit headers (USTAR format, mtime truncated to seconds, uid/gid 0, fixed user and group names, explicit mode, sorted entries, and a zero gzip ModTime) rather than tar.FileInfoHeader or AddFS, which copy host filesystem metadata. | https://github.com/golang/go go1.24 src/archive/tar/writer.go, https://github.com/golang/go go1.24 src/archive/zip/writer.go, https://github.com/golang/go go1.24 src/compress/gzip/gzip.go | verified: TestArtifactsReproducible (internal/le/build/release/build_test.go) and the 2026-12-03 Darwin/arm64 vs Linux/x86_64 4-target archive comparison at commit aa913e4ccb produced byte-identical .tar.gz archives across hosts, directories, and umasks | 2026-12-03 |
| In the GitHub Releases API, only users with push access receive listings for draft releases, so a contents: read workflow token cannot read a draft release or its assets. | https://docs.github.com/en/rest/releases/releases 2026-01-01 list-releases | unverified: settles during the Phase 13 scratch GitHub repository rehearsal running release-rebuild.yml with contents: read against a draft release | 2026-12-03 |
| Once a GitHub immutable release (GA 2025-10-28) is published, its assets cannot be added, changed, or deleted and its tag cannot move, so uploading assets to a draft release before publishing is the supported flow. | https://docs.github.com/en/code-security/supply-chain-security/understanding-your-software-supply-chain/immutable-releases 2025-10-28 immutable-releases | unverified: settles during the Phase 13 scratch GitHub repository rehearsal with immutable releases enabled | 2026-12-03 |
| Only a Homebrew formula supports a service do block (brew services / launchd on macOS) and per-OS/per-arch URL and hash blocks in one file; Homebrew casks have no service block and apply macOS Gatekeeper quarantine to downloads, blocking unsigned binaries, whereas formula downloads are not quarantined. | https://docs.brew.sh/Formula-Cookbook 2026-01-01 Formula-Cookbook, https://goreleaser.com/deprecations/ 2026-01-01 homebrew-casks | unverified: formula rendering is unit-tested in TestFormulaCoversSupportedTargets; settles in the macOS Homebrew formula smoke test and Phase 13 rehearsal | 2026-12-03 |
| During a package upgrade, dpkg and rpm unpack the new package's files before removing obsolete files from the old version and run the post-install script after unpacking, so both version directories can exist briefly before post-install restarts a running service. | https://www.debian.org/doc/debian-policy/ch-maintainerscripts.html 4.7.0.0 ch-maintainerscripts, https://rpm-software-management.github.io/rpm/manual/scriptlets.html 6.0 scriptlets | unverified: settles in the Debian 12 and Fedora 45 upgrade smoke tests (A-8) | 2026-12-03 |
| Filesystem Hierarchy Standard 3.0 places locally installed software not managed by the system package manager under /usr/local (binaries in /usr/local/bin, package libraries and private binaries in /usr/local/lib/<pkg>), vendor-packaged binaries under /usr/bin, private libraries under /usr/lib/<pkg>, architecture-independent data under /usr/share/<pkg>, and host-specific configuration under /etc/<pkg>. | https://refspecs.linuxfoundation.org/FHS_3.0/fhs/index.html 3.0 ch04s09, https://refspecs.linuxfoundation.org/FHS_3.0/fhs/index.html 3.0 ch03s07 | unverified: no copy of FHS 3.0 is held in this repository (standards/fhs/short/fhs-3.0.md); reading FHS 3.0 chapters 3 and 4 settles it | 2026-12-03 |
| Debian Policy places vendor systemd unit files in /usr/lib/systemd/system/, copyright files in /usr/share/doc/<package>/copyright, preserves configuration files under /etc/ on package removal (deleting them only on purge), and treats a hyphen in a Debian package version string as the separator before the Debian revision (and RPM forbids hyphens in the Version tag), whereas dot-separated numeric suffixes like YY.MM.DD.N compare numerically in both dpkg and rpm. | https://www.debian.org/doc/debian-policy/ch-controlfields.html 4.7.0.0 version-numbering, https://www.debian.org/doc/debian-policy/ch-files.html 4.7.0.0 ch-files, https://rpm-software-management.github.io/rpm/manual/spec.html 6.0 version-tag | unverified: settles in the Debian 12 and Fedora 45 install/upgrade/remove smoke tests (AC-14 to AC-16) | 2026-12-03 |
