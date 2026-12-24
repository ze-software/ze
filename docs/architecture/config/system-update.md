# System Update: the backend, and the version check

`docs/architecture/core-design.md` Section 20 states what the update surface is.
This page states why it has that shape, and what the version check inside it
must keep doing.

<!-- source: internal/component/config/system/backend.go -- UpdateBackend, the factory registry, ActiveBackend -->
<!-- source: internal/component/config/system/update.go -- UpdateChecker -->

## The backend

Ze had two independent globals: `UpdateChecker` (a passive version check) and
`selfUpdater` (download, verify, stage, restart). Neither carried backend
identity or platform awareness, so a gokrazy appliance, where the image is
managed by gokrazy, answered a firmware command with "not configured".

**One `UpdateBackend` interface with a factory registry.** `NewBackend(platform,
cfg, opts)` selects at startup from both `host.DetectPlatform()` and, on Linux
and Darwin, the `<prefix>/share/ze/install-method` marker beside the resolved
binary (`installlayout.PrefixFromBinary` and `installlayout.InstallMethod`):
`gokrazy-ab` on gokrazy, `package-managed` whenever the marker is present (valid
`deb`, `rpm`, or `homebrew`) or unrecognized/unreadable (fail-closed), and
`ze-self-update` otherwise. Factories register through `init()`, the same
pattern the traffic backends and the firewall backends use.
<!-- source: internal/component/config/system/backend_package.go -- packageManagedBackend, newPackageManagedBackend -->

**`BackendName` is a string type, not an enum**, because the value appears
directly in JSON output.

**The implementation is split by build tag.** `backend_ze_distro.go` (tag
`ze_distro`) wraps `UpdateChecker` and `selfUpdater`. `backend_ze_appliance.go`
(tag `!ze_distro`) is a stub that answers "unsupported in minimal build". A
minimal build then compiles without the self-update dependency chain and still
registers the `ze-self-update` name. `BackendOptions` carries optional
config-authority fields (`ConfigFilePath`, `ReadConfigBytes`, `ConfigDir`, and
`CLIPlugins`) populated by `cmd/ze/hub/main_system.go`
(`setUpdateConfigAuthority`, `startBackend`) so `internal/component/config/system`
can validate the active configuration with a staged binary before publishing it,
without importing `cmd/ze/hub` or `config/storage`. When a staged release
refuses the configuration, `attemptStage` and `manualApply` record
`failed-config-incompatible` in update history and raise
`doctor-update-config-incompatible` (registered in both `doctorDiagnosticCodes`
and `doctorEventCodes` in `register_doctor_codes.go`), clearing the warning
when a later validation passes.
<!-- source: internal/component/config/system/backend.go -- BackendOptions -->
<!-- source: internal/component/config/system/backend_ze_distro.go -- newZeBackend -->
<!-- source: internal/component/config/system/backend_ze_appliance.go -- minimal-build stub -->
<!-- source: internal/component/config/system/register_doctor_codes.go -- codeUpdateConfigIncompatible -->
<!-- source: cmd/ze/hub/main_system.go -- setUpdateConfigAuthority, startBackend -->

**The gokrazy backend probes the management socket over HTTP rather than
importing the gokrazy management library.** The socket path and the auth header
live in `internal/core/gokrazyutil/`, so the backend does not couple to the
gokrazy web proxy.
<!-- source: internal/component/config/system/backend_gokrazy.go -- gokrazyBackend -->
<!-- source: internal/core/gokrazyutil/gokrazyutil.go -- socket path and auth header -->

It refuses the firmware check, download, apply, restart and rollback commands
as unsupported, because gokrazy manages the image. The help of
`update system firmware` says so.
<!-- source: internal/component/config/system/backend_gokrazy.go -- gokrazyBackend.Check, gokrazyBackend.Apply -->
<!-- source: internal/plugins/update-cmd/yang/ze-update-firmware-cmd.yang -- the firmware container -->

**Platform detection runs once, through `sync.OnceValues`.** The platform does
not change at runtime.

**Doctor checks are platform-aware and install-method-aware.** An update-check
config present on gokrazy raises a warning (`doctor-config-platform-mismatch`),
because gokrazy ignores it. On package-managed installs (`deb`, `rpm`,
`homebrew`), enabling `system { update-check { auto-apply true; } }` warns under
`doctor-update-package-managed` because the system package manager owns binary
upgrades (`update-backend-config`). On non-gokrazy hosts, `install-method` reports the
installation method (`deb`, `rpm`, `homebrew`, or `direct` when absent) under
`doctor-install-method`, and fails with `doctor-install-method-unknown` when the
marker is unrecognized or unreadable. The retired writable-binary-parent probe
in `internal/component/doctor/checks_storage.go` is replaced by
`ze-home-writable` (`doctor-ze-home-not-writable`) in
`internal/component/config/system/doctor.go`, which checks whether `<prefix>/lib/ze`
is writable by the `ze` service on direct versioned installs and is skipped on
gokrazy and package-managed installs. On versioned installs, `launcher-version`
compares `<prefix>/bin/ze` against `installlayout.LauncherScript` and emits
`doctor-launcher-outdated` when the on-disk launcher differs. On non-gokrazy
hosts with `system update-check url`, `doctor-update-no-trusted-key` warns when
neither `trusted-key` entries nor compiled-in release keys are present. On
gokrazy, `checkImageVerification` probes `/update/features` (parsing both
gokrazy's comma-separated `"features"` string and legacy feature maps) and emits
`doctor-image-verification-inactive` whenever `ze-signed` is absent.
<!-- source: internal/component/config/system/doctor.go -- checkUpdateBackendConfig, checkInstallMethod, checkZeHomeWritable, checkLauncherOutdated -->
<!-- source: internal/component/config/system/register_doctor_codes.go -- codeUpdatePackageManaged -->

## The version check

**It is a system config extension, a YANG container beside host, dns and
tuning. It is not a component.** One goroutine and an HTTP fetch do not earn
one. `system/update-check` is registered via `config.RegisterServiceBlock` so a
malformed `trusted-key` block is isolated at `ze start` under
`doctor-service-not-started` while `ze config validate`, commit, and reload
refuse it.

**It verifies signed manifests through the same verifier as `selfUpdater`.**
`UpdateChecker` calls `fetchAndVerifyManifest` (`update_verify.go`) using
`updatesig.VerifyBinary` over `ecdsa-sha2-nistp384` or `ssh-mldsa-87` OpenSSH
SSHSIG signatures under namespace `ze-update@ze-software.net`. Configured
`trusted-key` entries (read
via `configvalue.LeafList` on reload and `GetSlice` on startup) replace the
compiled-in release keys. On a missing or invalid signature, `UpdateChecker`
clears any active `update-available` warning, records the error in
`UpdateStatus.LastError`, and raises `doctor-update-signature-invalid` on the
report bus with its fix.

**It reports through the report bus**, using `report.RaiseWarning`,
`report.RaiseWarningFix`, and `report.ClearWarning`, not a custom event type.
`show warnings`, `show doctor`, and `show system update` (which also reports
`signing-key-fingerprint`) all surface it with no extra wiring.

**Version comparison uses `version.IsValidRelease` and `version.CompareReleases`.**
Ze releases are named `YY.WW.DR`, exactly 8 characters: the two-digit ISO 8601
week-numbering year `00-99`, the two-digit ISO week `01` through the last week
of that ISO year (`52` or `53`), the ISO weekday `D` (`1` for Monday through
`7` for Sunday), and the build `R` within that day. The nightlies and the
releases of a day share `R`, and each new build takes one more than the
highest digit the day already used: the day's first nightly is `0`, and a
release is never `0`. Wednesday 9 December 2026 has the nightly `26.50.30`,
the release `26.50.31`, a later nightly `26.50.32` and a release after it
`26.50.33` ([Release Tagging Rules](../../contributing/releasing.md#release-tagging-rules)).
Every field has a fixed width, so `CompareReleases`, which orders
by year, week, weekday and release, gives the same order as comparing the
names as text, and both follow time. Unparseable versions on
either side, such as `dev`, `dev-YY.WW.D0`, or `unknown` on a development or
test build, short-circuit to "not newer" via `version.IsValidRelease`. Without
that guard every comparison in a development or test build would fail.

**Each request carries an `X-Ze-Arch` header**, so the server answers 404 for a
mismatched architecture. `ze update serve` is the build-infrastructure side: it
serves a signed release `.tar.gz` archive (given via `--archive` / daemon
`archive`, or discovered at `<exec>.tar.gz`, falling back to `<exec>`) together
with its `.statement` and `.statement.sig` sidecars, refuses to start without
them, and serves `/version.json` with arch validation and `/<goos>/<goarch>` for
the release archive that the self-updater unpacks into a version directory.

**The router's web UI does not expose its version.** This is deliberate
hardening against fingerprinting.

## The URL rule, and the way it was got wrong

`ValidateUpdateCheckURL` requires HTTPS. Plain HTTP is accepted only from the
host itself: `127.0.0.1`, `::1` and `localhost`. The rule is
`config.ValidateFetchURL`, which every URL Ze reads a file from answers to, so
the update manifest and a RIR delegation mirror are held to one rule rather
than to two spellings of it.

The host is compared after parsing, never by prefix. A prefix test reads
`http://127.0.0.1.example.com` as loopback, which is a host the operator does
not own. This function carried that test until 2026-09-03, on the `127.0.0.1`
branch, and it guards a self-update manifest's download URL as well as the
`update-check` leaf. A port is part of the address rather than of the host, so
`http://127.0.0.1:8080` is the same host as `http://127.0.0.1`.
<!-- source: internal/component/config/validators.go -- ValidateFetchURL -->
<!-- source: internal/component/config/system/update.go -- ValidateUpdateCheckURL -->

**An accepted URL can carry a credential, so no site prints it as it arrived.**
A private mirror is reached with `https://user:password@host/`, and the
userinfo is a secret the operator typed. Every place that names the URL writes
`redact.URL`, which replaces the whole userinfo with `<redacted>`, and every
wrapped transport failure goes through `redact.URLError`. That covers the log
line, the refusal the validator writes, and `UpdateStatus.LastError`, which
`show firmware` prints on the operator's terminal.

The whole userinfo goes, not the password half. `(*url.URL).Redacted` and
net/http's own `stripPassword` keep the username and blank the password, which
leaves `https://<token>@host/` in the clear, and a bare token is a credential
too.
<!-- source: internal/core/redact/redact.go -- URL, URLError -->

**The reload path validates too.** It did not at first, so a SIGHUP could
install an HTTP URL that the initial load would have refused.

`fetchVersion` checks the HTTP status code before it parses. Without that check
a 404 or a 500 surfaces as a confusing JSON parse error.

**A redirect is followed only within the scheme and host of the configured
url.** The checker's client comes from `newUpdateClient`, which the
self-updater shares, and its `CheckRedirect` is `fetch.SameOrigin`. A redirect
to another host would carry the request and its userinfo to a server nobody
configured, and one from `https` to `http` would drop the TLS that
authenticates the answer, so either is refused before the target receives a
request. `manifestFetchError` turns the refusal into an operator error that
names the target, redacted, and the fix: `set system update-check url
<target>` for an `https` target, and a server that answers over `https` with no
redirect otherwise (`docs/architecture/appliance/self-update.md`).
<!-- source: internal/component/config/system/update.go -- newUpdateClient, manifestFetchError -->
<!-- source: internal/core/fetch/fetch.go -- SameOrigin, RedirectRefused -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| A Ze release is named YY.WW.DR: the two-digit ISO 8601 week-numbering year, the two-digit ISO week, the ISO weekday D (1 for Monday through 7 for Sunday), and R, the build's number within that day, always exactly 8 characters and 2 dots; the row of 2026-12-17 rules how a build takes R. The year is the ISO week's own year, so Friday 1 January 2027 is 26.53.5R, and names sort in date order as plain text. Go's module version rules do not constrain the name. In Thomas's words (voice-transcribed): "our version number is going to be YYYY.WW.<release in the week> and not based on the month and day. it keeps the time base but make sure we can always express it with 8 chars and 2 dots", read back as YY.WW.NN because a four-digit year cannot fit in 8 characters and he had ruled "We want only two characters for the year."; his answer: "LGTM". This replaces YY.MM.DD with its YY.MM.DD.N day counter, ruled on 2026-11-28 | A month or a day of the month in a release name, a four-digit year, a v prefix, a semantic version, a weekday outside 1-7, or a release name of any length other than 8 characters. A calendar year in place of the ISO week-year | plan/records/ruling-release-name-iso-week.md | 2026-12-09 |
| R in YY.WW.DR is the build's number within its UTC day, and the day's nightlies (named nightly-YY.WW.DR) and releases share these digits. In Thomas's words (voice-transcribed): "start at 0 for nightly so our release will often be 1" and "the number increment if we build more than one image a day". The agent's reading of them: the digit only increases, each new build taking one more than the highest digit a build of that day already used, so the names of one day follow time; the day's first nightly is 0, and a release never takes 0, so it takes one more than the highest digit the day used, or 1 when no build of the day used a digit above 0 (Wednesday 9 December 2026: nightly 26.50.30, release 26.50.31, a later nightly 26.50.32, the next release 26.50.33). This replaces the 2026-12-09 reading that R is 0 for the day's nightly and 1 to 9 for its releases | A release tagged with R 0. A build reusing or going below a digit the day already used. A nightly that takes a fixed digit whatever the day already used. An eleventh build in one day | plan/records/ruling-build-number-of-the-day.md | 2026-12-17 |
