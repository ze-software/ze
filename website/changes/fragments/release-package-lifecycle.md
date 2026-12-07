---
spec: release-package-lifecycle
topic: Installer
feature: installation
---

## Before

Installing a Ze `.deb` or `.rpm` package left `/etc/ze` uninitialized, required manual interactive `ze init`, lacked `sysusers.d`, `tmpfiles.d`, RPM presets, shell completions, RPM `%license`, and crash-safe transaction state across interrupted upgrades or downgrades, and failed to start `ze.service` when `ExecStartPre=+/usr/bin/ze kernel module load` ran as root against a `ze`-owned `/etc/ze/database`. `ze doctor` only checked `/etc/systemd/system/ze.service` (missing vendor `/usr/lib/systemd/system/ze.service` and drop-in overrides) and did not warn when `system { update-check { auto-apply true; } }` was enabled on package-managed hosts. Release builds emitted `checksums.txt` without per-binary SPDX 2.3 SBOMs, `release-manifest.json`, or `SHA256SUMS`.

## After

Installing a Ze `.deb` or `.rpm` package creates the locked `ze:ze` system account, bootstraps a loopback-only `127.0.0.1:2222` store in `/etc/ze` via `ze init --automatic` (with a 32-byte CSPRNG `admin` credential stored hashed only), installs vendor shell completions for bash, zsh, and fish, and starts `ze.service` cleanly (including the vendor-kernel module pre-step reading `/etc/ze/database` safely as user `ze`) while honoring `/dev/null` masks, `policy-rc.d`, RPM presets, and non-PID1 containers. Upgrades, downgrades, and interrupted-transaction retries preserve `/etc/ze` and administrator drop-ins byte-identically using `/var/lib/ze-package/transaction.json`, and removal preserves `/etc/ze` (deleted only on Debian purge). `ze doctor` inspects systemd's effective vendor unit and ordered drop-ins in one bounded `systemctl show` call (`doctor-service-query` on failure) and warns with `doctor-update-package-managed` when `system { update-check { auto-apply true; } }` is set on a package-managed host. Release builds now emit deterministic pure-Go SPDX 2.3 binary SBOMs (`ze_<version>_linux_<arch>.spdx.json`), `release-manifest.json`, and `SHA256SUMS` alongside `checksums.txt`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
