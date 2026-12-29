# Platform, packaging and appliance

## Platform, packaging, and appliance matrix

<!-- comparison:platform -->

<!-- source: internal/le/build/release/packages.go -- WriteDebPackage -->
<!-- source: internal/appliance/cmd_build.go -- buildOne -->
<!-- source: internal/appliance/cmd_iso.go -- runIso -->
<!-- source: internal/install/disk/run.go -- runHTTP, runISO -->
<!-- source: internal/component/config/system/update_verify.go -- fetchAndVerifyManifest, verifyManifestResponse -->
<!-- source: internal/plugins/container/supervise.go -- supervisor.startLocked -->

## Evidence appendix: platform, packaging, and appliance

<details>
<summary>Show evidence tables and source citations</summary>

### Feature inventory

<!-- comparison:platform-evidence -->

<!-- source: internal/le/repo/featuretags/daemontags.go -- DaemonTags -->
<!-- source: internal/appliance/cmd_push.go -- runPush -->
<!-- source: internal/component/config/system/selfupdate.go -- selfUpdater.Rollback -->
<!-- source: internal/component/config/system/backend_gokrazy.go -- newGokrazyBackend -->
<!-- source: internal/component/sysctl/backend_linux.go -- linuxBackend -->
<!-- source: internal/component/host/inventory.go -- PlatformType -->
<!-- source: internal/plugins/systemd/unit.go -- BuildUnitFile -->

### Gaps and unclear items

| Item | Status |
|---|---|
| Ze self-update and gokrazy A/B implementation | Present. [selfupdate.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/config/system/selfupdate.go) and [update_verify.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/config/system/update_verify.go) in [internal/component/config/system](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/internal/component/config/system) check, verify and stage a Linux self-update. On an appliance [backend_gokrazy.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/config/system/backend_gokrazy.go) reports status only, and `ze appliance push` ([internal/appliance/cmd_push.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/appliance/cmd_push.go)) writes the inactive A/B system partition. |
| Ze sysctl implementation | Present. Runtime sysctl component at [internal/component/sysctl](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/internal/component/sysctl) with `register.go`, [backend_linux.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/sysctl/backend_linux.go)/[backend_darwin.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/sysctl/backend_darwin.go), and [sysctl.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/sysctl/sysctl.go). |
| Ze crash reporting implementation | Present. Crash capture, persistence and listing in [internal/core/crashlog](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/internal/core/crashlog) ([crashlog.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/core/crashlog/crashlog.go), [persist.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/core/crashlog/persist.go), [list.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/core/crashlog/list.go), [stderr.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/core/crashlog/stderr.go)). Kernel panics are captured only on an [appliance image built with `image.crash-dump`](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/appliance.md#L494-L508). |
| VyOS image generation | The official [vyos-build repository](https://github.com/vyos/vyos-build/tree/92fd6f152629c8f0708c56c7de5529dbb8af80dd) builds images from packages including `vyos-1x`. |
| VyOS upgrade rollback | Present. Automatic revert to the previous image on a failed upgrade boot at [src/init/vyos-router](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/init/vyos-router) (driven by `system option reboot-on-upgrade-failure`). |
| VyOS crash diagnostics | Present. [`system option kdump`](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions/system_option.xml.in#L416-L453) captures kernel dumps and [`show system kdump dumps`](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/op-mode-definitions/show-system.xml.in#L100-L113) lists them. It needs an installed system, because VyOS [refuses it on a live boot image](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/conf_mode/system_option.py#L345-L349). Support archives can include core dumps. |
| freeRtr package build metadata | Full Debian package sources present at [misc/debian1/{control,rules,changelog,\*.install}](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/debian1) and [misc/debian2](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/debian2), though not wired into the in-tree shell build. |
| freeRtr installer partitioning | Image-build disk partitioning + filesystem + bootloader exist ([misc/image/image.dsk](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/image/image.dsk), [native.sfdsk](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/image/native.sfdsk), [burn2usb.sh](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/image/burn2usb.sh)). We found no interactive installer. |
| freeRtr systemd and init | The [appliance image](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/image/image.jvm#L17) uses a [shell init script](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/image/init.lin#L1) to start the [JVM](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/image/init.jvm#L1). The separate [service installer](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/service/c.sh) supports SysV init and systemd. |
| freeRtr crash diagnostics | Java exceptions go to an error log. [`clear errors`](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/user/userClear.java) also finds core dumps and JVM crash files and can email the log. We found no dedicated crash archive. |
| freeRtr guest containers | The [virtual device launcher](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgVdc.java#L1013) runs another router JVM or a QEMU guest. It has no guest container image manager. The Docker image packages the router itself. |

</details>
