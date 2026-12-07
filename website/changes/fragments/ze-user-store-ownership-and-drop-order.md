---
spec: ze-user-store-ownership-and-drop-order
topic: Security
found-by: review
---

## Before
Starting `ze start <file>` as root with `ze.user` configured (via `ZE_USER` or `environment { daemon { user ...; } }`) initialized crash logging, opened or created the configuration store (`database/` and `database.lock`), and forked initial external plugins while still running as UID 0, dropping privileges only after engine startup and PID file creation. On real disk storage, strict store ownership checks then rejected post-drop writes (boot records, commits, runtime state) when the store had been created as root, rejected startup immediately when the store was already owned by the target user, left initial external plugins running as root for the daemon's lifetime, and failed PID file cleanup on shutdown when the PID directory was root-owned.

## After
When started as root with `ze.user` configured in the environment or in `environment { daemon { user ...; } }` of an explicit config file or stdin, `ze start` now drops root privileges early—before crashlog initialization, store open or creation, external plugin forks, engine startup, and PID file creation—while keeping Linux daemon capabilities (`CAP_NET_BIND_SERVICE`, `CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_BPF`) across all threads and forked external plugins. The configuration database, lock file, crash directory, PID file, and external plugins all run under the configured user. On bare `ze start` as root without `ZE_USER`, Ze refuses to switch users under an already-open root-owned database and prints explicit ownership guidance; unwritable PID directories fail startup with guidance to use a daemon-writable path such as `/run/ze/ze.pid`.

## Corrects
none

## Exposure
Configurations that started `ze start` as root with `ze.user` or `environment { daemon { user ...; } }` configured and declared external plugins left those initial external plugin processes running as UID 0 for the lifetime of the daemon. Deployments started directly as the unprivileged `ze` user (such as the generated `ze.service` systemd unit) and configurations without `ze.user` were not affected.

## Upstream
none

## Asked by
none
