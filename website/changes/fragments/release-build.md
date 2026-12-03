---
spec: release-build
topic: Installer
---

## Before

Ze had no repeatable release pipeline for Linux and macOS artifacts, no `.deb` or `.rpm` packages, no Homebrew formula, and no multi-version layout under `/usr/local`. Direct Linux installations replaced a single binary in place and kept a `.prev` backup file beside it, while packaged installs had no way to tell the daemon not to overwrite package-managed files during self-update. Release versions were checked with a loose pattern that could not compare multi-digit same-day rebuilds numerically.

## After

- **Versioned install layout and POSIX launcher:** Linux tarball installs place each release in its own directory under `/usr/local/lib/ze/<release>/ze` behind a single POSIX shell launcher at `/usr/local/bin/ze`, and `.deb`/`.rpm` packages use the same layout under `/usr/lib/ze/<release>/ze` behind `/usr/bin/ze`. By default the launcher runs the numerically newest installed release; setting `ZE_VERSION=<release>` runs a specific installed release for that invocation.
- **Version management commands:** `ze show version list` lists every installed release with whether it is latest, selected, or running under a daemon, plus its owner and path. `ze install release <tarball>` verifies and extracts a signed release tarball without touching other installed versions. `ze uninstall version <release>` removes one unused version directory (refusing any version a running daemon uses), and `ze uninstall all` removes all `/usr/local` version directories, the launcher, and the systemd unit while preserving `/etc/ze` (refusing if the service is still running). Bare `ze uninstall` refuses and names both commands; `ze version list` refuses and points to `ze show version list`.
- **Package-managed update backend and archive self-update:** On Linux and macOS, Ze checks `<prefix>/share/ze/install-method` (`deb`, `rpm`, or `homebrew`) at startup and selects the `package-managed` update backend whenever a marker is present or unreadable (fail-closed), refusing all self-update mutations with the exact host package-manager upgrade command. On direct `/usr/local` installs without a marker, `ze-self-update` verifies signed release archive statements, unpacks each new release into `<prefix>/lib/ze/<release>/` beside the running version, and restarts through the launcher; rollback is performed by stopping the service, running `ze uninstall version <bad>`, and starting the service again.
- **Diagnostics:** `ze doctor` reports the detected install method, flags unknown or unreadable install-method markers, checks that `<prefix>/lib/ze` is writable by the daemon user for unattended updates, and warns when `<prefix>/bin/ze` is older than the running release's launcher.
- **Reproducible release pipeline:** `./le build release` builds deterministic `linux/amd64`, `linux/arm64`, `darwin/amd64`, and `darwin/arm64` tarballs, `.deb` and GPG-signed `.rpm` packages, `checksums.txt` / `checksums.txt.asc`, per-target signed update statements, Homebrew `ze.rb`, and news-fragment `CHANGELOG.md`, paired with a read-only GitHub Actions CI rebuild witness and Debian/Fedora/macOS smoke checks. No prebuilt packages are published yet until the first public release is cut; operators can build their own packages from source using `./le build release`.

## Corrects

None.

## Exposure

Applies to Linux and macOS installations (tarball, `.deb`, `.rpm`, and Homebrew). Gokrazy appliances remain immutable images managed through `gokrazy-ab` and are unchanged. Operators upgrading an existing direct `/usr/local` install should stop the service before removing old installations and use `ze show version list`, `ze uninstall version <release>`, and `ze uninstall all` instead of bare `ze uninstall` or `update system firmware rollback`.

## Upstream

None.

## Asked by

None.
