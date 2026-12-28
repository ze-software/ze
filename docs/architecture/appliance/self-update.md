# Self-update: the device pulls its own release archive

`selfUpdater` verifies a signed update statement, downloads the signed release
`.tar.gz` archive bounded to its signed length into a dot-prefixed file inside
the Ze home (`<prefix>/lib/ze/`), verifies its SHA-256, unpacks a new version
directory (`<prefix>/lib/ze/<release>/`) beside the running version without
touching any running file or the installed launcher, and optionally restarts
through the prefix launcher (`<prefix>/bin/ze`). It targets direct `/usr/local`
Linux deployments; package-managed installs refuse self-update, and a gokrazy
appliance has its own update mechanism.

<!-- source: internal/component/config/system/selfupdate.go -- selfUpdater, downloadArchive, attemptStage, restart, Rollback, updateResultConfigIncompatible -->
<!-- source: internal/component/config/system/selfupdate_archive.go -- stageVersionDirectory, extractReleaseArchive, defaultVerifyStagedBinary, defaultValidateStagedConfig, defaultUnpackStagedVPP, errConfigIncompatible, errVPPUnpackFailed, activeConfigUsesVPP -->
<!-- source: internal/component/config/system/register_doctor_codes.go -- codeUpdateConfigIncompatible -->
<!-- source: internal/component/config/cli/validate_route.go -- judgeConfigWithLocal -->
<!-- source: internal/component/config/system/update_verify.go -- fetchAndVerifyManifest, verifyManifestResponse, resolveTrustedKeys -->
<!-- source: internal/plugins/update-cmd/cmd/serve.go -- the standalone update server that publishes the signed manifest and release archive; it answers each path itself and sends no redirect to another origin -->
<!-- source: internal/plugins/update-cmd/cmd/serve_daemon.go -- daemon-managed update serve lifecycle using Ze's shared listener -->
<!-- source: internal/plugins/update-cmd/yang/ze-update-serve-cmd.yang -- update serve command schema (address-only listen leaf) -->
<!-- source: internal/plugins/update-cmd/cmd/firmware.go -- update system firmware CLI handlers -->
<!-- source: internal/plugins/update-cmd/cmd/show.go -- update status CLI handler -->

## Decisions

- **`selfUpdater` is its own type, not a mode flag on the version checker.** The
  state machine differs: download, verify, stage, and restart, against
  fetch-and-compare. The hub picks between them from config. Auto-apply or a
  restart policy selects the self-updater; otherwise the checker runs unchanged.
- **Spread is deterministic per device and per version.** An FNV-1a hash of the
  device identity and the version string yields a delay inside the configured
  spread. The delay is stable across restarts for one device and version pair,
  so a restart loop cannot collapse a fleet onto the same instant. Device
  identity comes from `/etc/machine-id`, then the hostname, then crypto-random.
- **The maintenance window gates version-directory installation only.** Download
  and verification run at any time into a dot-prefixed temp file inside the Ze
  home, so the archive is ready the moment the window opens. `attemptStage`
  re-hashes the held archive immediately before unpacking it, refusing with
  `failed-checksum` and removing the held file if it changed on disk during the
  wait.
- **Updates install a version directory beside the running version, with no
  `.prev` backup.** `stageVersionDirectory` unpacks only members under
  `usr/local/lib/ze/<release>/` (or `lib/ze/<release>/`) into a dot-prefixed
  staging directory inside `<prefix>/lib/ze/`, skipping the archive's
  `usr/local/bin/ze` launcher member so the unprivileged daemon never writes the
  root-owned launcher (Q-6 (a)). Any member outside the version directory
  (traversal, absolute path, wrong release), any symlink or hardlink, any device
  node or FIFO, any setuid (`04000`) or setgid (`02000`) mode bit, or a missing
  or version-mismatched `ze` binary (verified by running `<staging>/ze version`)
  is refused before any directory takes a version name, removing the staging
  directory and recording `failed-stage` in history. Immediately after the
  version check and before `os.Rename`, `defaultValidateStagedConfig` validates
  the daemon's active configuration using the staged binary so breaking syntax
  or validator refusals cannot take down the router on restart. It runs
  `<staging>/ze [--plugin <name>...] config validate --local <file|->` with
  `ZE_VERSION` removed, `cmd.Dir` set to the daemon's `ConfigDir`, and a
  15-second timeout (`validateConfigTimeout`). `--local` forces the staged
  binary to evaluate with its own schema and local external-plugin declare mode
  instead of forwarding over SSH to the running old daemon. Explicit-file
  daemons pass the file path; stored-config daemons read active configuration
  bytes read-only through the hub-supplied `ReadConfigBytes` callback and pipe
  them via stdin (`-`), taking no store write lock. Stdin-launched daemons with
  no persistent configuration source skip this check. If validation fails or
  times out, `summarizeConfigRefusal` strips control characters and redacts
  secrets (private-key PEMs, quoted values, password hashes, credential-key
  values, and URL userinfo) before bounding the summary length;
  `stageVersionDirectory` removes the staging directory without renaming,
  records `failed-config-incompatible` in history (in both `attemptStage` and
  `manualApply`), raises `doctor-update-config-incompatible` on the report bus
  with its fix, and returns an `*opererr.Error` wrapping
  `errConfigIncompatible`. When validation passes and the active configuration
  uses VPP (`activeConfigUsesVPP`), `stageVersionDirectory` runs
  `unpackVPPFunc` (`defaultUnpackStagedVPP`) into `<staging>/vpp/runtime` BEFORE
  publishing; any VPP unpack error (`errVPPUnpackFailed`) deletes the staging
  directory without renaming or touching the running version's VPP files. Once
  both validation and optional VPP unpacking succeed, it clears any prior
  `doctor-update-config-incompatible` warning and publishes the directory
  atomically via `os.Rename` from the staging directory to
  `<prefix>/lib/ze/<release>`, leaving every file of the running version and
  earlier versions (including their `vpp/` files) untouched; forwarding restarts
  only if the new release switches `ze-vpp@<release>.service` to a different
  bundle. An unwritable Ze home stops after manifest verification, records
  the failure in history, and returns an operator error naming the Ze home, its
  owner, `sudo ze install systemd`, and `ze doctor`. Restart re-executes the
  prefix launcher `<prefix>/bin/ze` with `ZE_VERSION` removed from the
  environment so the restarted daemon runs the latest installed release. No
  `.prev` file is ever created; `update system firmware rollback` returns an
  operator error naming the three rollback commands (`sudo systemctl stop
  ze.service`, `ze uninstall version <running>`, `sudo systemctl start
  ze.service`), because a running daemon cannot remove the version directory it
  runs from.
- History is a circular buffer of 20 events, published through the daemon's
  owning store under `meta/config/update-history`. Startup reads the same key
  from the selected tree. A missing or malformed value starts empty. Signature
  refusals are recorded as `failed-signature` and raised on the report bus under
  `doctor-update-signature-invalid`.
- **Every update path verifies an OpenSSH SSHSIG signature (`ecdsa-sha2-nistp384`
  or `ssh-mldsa-87`) over exact statement bytes before downloading or
  advertising a release.**
  `check`, `manualDownload`, `manualApply`, and `UpdateChecker` share one
  verification helper (`verifyManifestResponse` calling `updatesig.VerifyBinary`
  with namespace `ze-update@ze-software.net`). Manual apply and manual download
  still bypass server-side pause, spread, and the maintenance window; they never
  bypass signature, target (OS/arch/flavor), version-ordering, size, or SHA-256
  verification, and no unverified fallback path exists.
- **Configured `system update-check trusted-key` entries replace compiled-in Ze
  release keys rather than adding to them.** When no `trusted-key` is
  configured, Ze falls back to `pkg/updatesig/releasekeys.Keys()`, failing
  closed if that set is empty. The manifest wire envelope keeps only `paused`
  and `download-url` outside the signed statement (`statement` base64 bytes +
  `signature` armored SSHSIG); downloads are bounded to `size + 1` bytes and
  refused if oversized.
- **`ze update serve` serves a signed release archive (with its `.statement` and
  `.statement.sig` sidecars) for version-directory self-updates.** Pass
  `--archive <path>` (or daemon `update serve start archive <path>`) to serve an
  explicit `.tar.gz` release archive, or place `<exec>.tar.gz` beside the binary
  for automatic discovery (falling back to `<exec>` when no archive is present).
  It validates both sidecars and the payload's SHA-256 before opening any
  listener and refuses to start without them, naming
  `ze appliance sign binary <path> version <v>`. Both forms open the TCP socket
  through `network.Listen` and accept only an empty host (`:8080`), an IP
  address, or `localhost`, refusing any other hostname before opening a socket
  so no listener consults DNS.
- **Every update request follows a redirect only within the scheme and host it
  started at.** The manifest and archive requests share `newUpdateClient` with
  the version checker, whose `CheckRedirect` is `fetch.SameOrigin`, the policy
  the installer and `ze init --from` already held. net/http's default follows a
  redirect to any host and from `https` to `http`, so a server, or anyone able
  to answer for it, could send the request and the configured url's userinfo
  to a host nobody configured, or take the TLS away from the bytes about to
  stage a new release. Ze refuses such a redirect before the target receives a
  request. The refusal is an operator error naming the redirect target
  (userinfo redacted) and the fix. For the manifest the fix is
  `set system update-check url <target>`. For the archive it is the manifest
  naming the target as its `download-url`, because the archive's location is
  the server's to publish. A target over `http` gets neither: the fix asks the
  server to answer over `https` with no redirect. A same-origin redirect is
  followed, up to ten. The automatic check reports the refusal as the last
  error (manifest) or in the download status (archive); the manual commands
  return it.
<!-- source: internal/component/config/system/update.go -- newUpdateClient, manifestFetchError, manifestRedirectFix, updateRedirectWhy -->
<!-- source: internal/component/config/system/selfupdate.go -- fetchManifest, downloadArchive, binaryFetchError, binaryRedirectFix -->
<!-- source: internal/core/fetch/fetch.go -- SameOrigin, RedirectRefused -->

The restart fixture generates an ephemeral ECDSA P-384 key pair, configures it via
`trusted-key`, and serves a signed local manifest whose `minimum-version`
constraint the running daemon cannot meet (`99.12.31` requiring `99.12.30`). The
auto-updater records its refusal before any binary download. After stopping both
the daemon and manifest server, the fixture starts a fresh daemon and compares
the event returned by `show system update history`, including its original
timestamp.
The explicit native action is
`le test fixture storage/consumer-restart history`, from a scratch directory
with the selected `ze` on `PATH`. The updater refuses every upgrade comparison
for `dev` and `unknown`, and the suite's daemon is an unstamped development
build, so the fixture sets `ze.test.update.running.version`
(`ZE_TEST_UPDATE_RUNNING_VERSION`) to a release the manifest's minimum
exceeds. The override is read only when the daemon holds no stamp of its own.
Its suite carrier is `test/plugin/storage-history-restart.ci`.
<!-- source: internal/test/fixture/storage_consumer_restart.go -- storageHistoryRestart -->

## Trap

Wire manifest and statement types (`updatesig.BinaryManifest`,
`updatesig.BinaryStatement`) live in `pkg/updatesig` rather than inside
`internal/component/config/`, avoiding the native write hook that rejects
`"version":` struct tags in config-package files (where a version number in a
config struct is nearly always a mistake).
<!-- source: internal/le/hookruntime/writeedit.go -- writeFilePatterns -->

## Related

- `ota-push.md` for the bastion pushing an image instead

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| The automatic update is for Linux only. The appliance is immutable infrastructure. In Thomas's words (voice-transcribed): "The automatic update should only be for Linux, for the appliance it should be immutable infrastructure." | An appliance that installs, replaces or selects its own ze or VPP while it runs. An automatic update on the appliance | plan/release/delivery/spec-release-build.md | 2026-11-28 |
