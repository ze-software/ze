# Installation

Choose a deployment path for the environment you want to evaluate. Ze is
pre-release software; start with an isolated lab.

To try Ze without compiling it, [download a nightly Linux build](https://nightly.ze-software.net/ze/).
Choose the download for the target host (`amd64` or `arm64`). These builds are unsigned.
<!-- source: third_party/unkernel/nightly.py -- ZE_ARCHIVES, ze_index -->

## Choose a deployment path

| Goal | Guide | Success check |
|------|-------|---------------|
| Exchange routes on one Linux host | [Build Ze and run the two-peer lab](../quickstart/index.md#build-from-source) | Both peers establish and each received RIB contains the other peer's prefix. This checks the control plane. |
| Run a Linux service | [Local installation](#local-installation) and [build prerequisites](../ubuntu-build-install/index.md) | The service is active, authenticated management connects, and repeat installation retains configuration and credentials. |
| Run a daemon in Docker | [Docker Compose](../docker/index.md) | A committed configuration change and the same login survive container recreation on the same named volume. |
| Install a VM or dedicated router | [Appliance build](../appliance/index.md#build-an-image) and [ISO installation](#appliance-iso-install) | After removing installer media, the written disk boots and authenticated SSH reports the selected image. |
| Run a protocol topology | [netlab and containerlab](../netlab/index.md) | The [live check](../../labs/netlab/) passes adjacencies, kernel routes, traffic between all three nodes and teardown. It last passed on arm64 on 2026-11-14. |
<!-- source: examples/quickstart/r1.conf -- local lab endpoints and originated prefix -->
<!-- source: examples/quickstart/r2.conf -- local lab endpoints and originated prefix -->
<!-- source: internal/plugins/local/native.go -- nativeRuntime.install -->
<!-- source: deploy/docker/compose.yaml -- named volume and bare start -->
<!-- source: internal/le/test/qemu/install_iso.go -- executeISO -->
<!-- source: internal/le/test/netlab/live.go -- runLive -->

Completed deployment checks covered native systemd installation and removal,
two-peer route exchange, and container configuration retention after recreation.
The container check used a prepared runtime image without verified source
identity. A separate private preview run prepared and checked Linux amd64 and
arm64 binaries and archives, plus amd64 deployment and lab container exports,
with source identity and checksums. That artifact check does not extend the
container recreation proof to those images. See [preview preparation](https://github.com/ze-software/ze/blob/main/docs/contributing/preview-artifacts.md);
these pages do not provide a public release download.
<!-- source: internal/test/fixture/register_native_install.go -- nativeInstallLifecycle -->
<!-- source: internal/plugins/systemd/native.go -- nativeService.installSelected, nativeService.Uninstall -->
<!-- source: internal/plugins/systemd/cmd_uninstall.go -- serviceRuntime.cmdUninstall -->
<!-- source: internal/test/fixture/deployment_quickstart.go -- deploymentQuickstart -->
<!-- source: deploy/docker/compose.yaml -- named volume and bare start -->
<!-- source: deploy/docker/Dockerfile.runtime -- prepared runtime images -->
<!-- source: internal/le/build/preview/preview.go -- prepare -->

The appliance installation and update checks passed on amd64 with KVM. They
covered selected-disk installation, preservation of an extra disk, installed-disk
SSH access, and an image update followed by recovery to the previous root slot.
Configuration and login survived the update and recovery. Arm64 boot and physical
hardware installation remain unverified by these checks. See
[appliance updates](../appliance/index.md#updating) for retention and recovery checks.
<!-- source: internal/le/test/qemu/install_iso.go -- executeISO -->
<!-- source: internal/le/test/qemu/install_ota.go -- executeApplianceOTA -->

Once `ze` is installed, `ze create agent skill` sets Claude Code or Codex up
to test it: see [Use Ze with an AI agent](../ai-agent/index.md).
<!-- source: internal/plugins/skills/agent_skill.go -- harnesses, localRun -->

## Linux Packages (.deb and .rpm)

For an isolated lab on Debian or Ubuntu, follow the
[nightly package instructions](../quickstart/index.md#debian-and-ubuntu-deb).
Other Linux distributions can use a
[nightly archive](https://nightly.ze-software.net/ze/#verify-and-install)
or [build from source](../quickstart/index.md#build-from-source).
<!-- source: third_party/unkernel/nightly.py -- ZE_ARCHIVES, ze_index -->
<!-- source: internal/le/build/release/packages.go -- WriteDebPackage, WriteRPMPackage -->

Linux `.deb` (Debian 12+, Ubuntu 24.04+) and GPG-signed `.rpm` (Rocky Linux 9+,
Fedora 41+) packages install Ze under `/usr` (`/usr/bin/ze` launcher,
`/usr/lib/ze/<release>/ze`, `/usr/lib/systemd/system/ze.service`,
`/usr/share/ze/install-method`, `sysusers.d`, `tmpfiles.d`, vendor bash/zsh/fish
completions, and RPM `50-ze.preset` + `%license`).

For [signed releases](https://github.com/ze-software/ze/blob/main/docs/contributing/releasing.md), verify the release
envelope (`SHA256SUMS.asc` or `release-manifest.json.asc`)
against the Ze release signing key before installing, then install or upgrade
with the system package manager:

```bash
# Verify downloaded package integrity
gpgv --keyring ./ze-release.gpg SHA256SUMS.asc SHA256SUMS
sha256sum -c --ignore-missing SHA256SUMS

# Debian / Ubuntu
sudo apt install ./ze_<version>_<arch>.deb

# Rocky Linux / Fedora (import ze-release.asc first with: sudo rpm --import ze-release.asc)
sudo dnf install ./ze-<version>-1.<arch>.rpm
```

On fresh installation, the package creates the locked `ze:ze` system account,
runs `/usr/bin/ze init --automatic` (bootstrapping a loopback-only `127.0.0.1:2222`
store in `/etc/ze` with a 32-byte CSPRNG `admin` credential stored hashed only),
and configures `ze.service` if systemd is running and the unit is unmasked.
The Debian package enables the service. The RPM applies the host's systemd
preset. The installer starts the enabled service unless local policy
(`/usr/sbin/policy-rc.d`) blocks startup. Check readiness before you try
to start the service yourself.
<!-- source: internal/le/build/release/scripts/postinstall.sh -- run_ze_init_automatic, policy_allows_start, is_unit_masked -->

```bash
sudo runuser -u ze -- ze doctor
systemctl status ze.service
```

Package upgrades and downgrades snapshot prior service state atomically into
`/var/lib/ze-package/transaction.json` (`0600 root:root`), preserve `/etc/ze`,
administrator drop-ins under `/etc/systemd/system/ze.service.d/`, and `/dev/null`
masks byte-identically, restart `ze.service` only if it was active before the
transaction, and survive interrupted-transaction retries.

An upgrade leaves a running VPP alone and does not wait for it. The new Ze then
keeps that VPP, or replaces it once when the new release carries another VPP.
Run `ze doctor` after the upgrade: it reports a VPP that did not start.

VPP is inside `ze`, so a package creates and deletes no
`/usr/lib/ze/<release>/vpp` folder. An older nightly may have left one. When VPP
runs from a newer release, you can delete that folder.

Removing the package
(`apt remove ze` / `dnf remove ze`) stops `ze.service` and any active
`ze-vpp@*.service` instance, and removes the VPP runtime directories
(`/run/ze-vpp`, `/var/log/ze-vpp`, `/run/ze-vpp-cards`) and the package's files
under `/usr/lib/ze`. It keeps
`/etc/ze` and the user `ze`; only `dpkg --purge ze` / `apt purge ze` removes `/etc/ze` and
`/var/lib/ze-package`. Because the package manager owns binary upgrades,
`system { update-check { auto-apply true; } }` emits
`doctor-update-package-managed` and `update system firmware` refuses in-place
replacement.
<!-- source: internal/le/build/release/packages.go -- WriteDebPackage, WriteRPMPackage, PackageUnitContent -->
<!-- source: internal/le/build/release/scripts.go -- MaintainerScripts -->
<!-- source: internal/le/build/release/envelope.go -- WriteReleaseManifest, VerifyReleaseEnvelope -->
<!-- source: internal/plugins/init/automatic.go -- runAutomatic, validateExistingAutomaticDir -->
<!-- source: internal/component/config/system/backend_package.go -- packageManagedBackend -->
<!-- source: internal/component/config/system/doctor.go -- checkUpdateBackendConfig -->

## Local Installation

A standalone Linux installation uses a versioned directory layout under
`/usr/local` (and `/usr` for `.deb` and `.rpm` packages):

| Path | Purpose |
|------|---------|
| `<prefix>/bin/ze` | POSIX `sh` launcher script (regular file, never a symlink) |
| `<prefix>/lib/ze/` | Ze home holding one directory per installed release |
| `<prefix>/lib/ze/<release>/ze` | Real `ze` binary for `<release>` (`YY.WW.DR`: ISO week-year, ISO week, ISO weekday, release within the day) |
| `<prefix>/lib/ze/<release>/LICENSE`, `README.md` | Release licence and documentation pointer |
| `<prefix>/share/ze/install-method` | Package marker (`deb`, `rpm`, or `homebrew`); absent on `/usr/local` installs |
<!-- source: internal/core/installlayout/layout.go -- LauncherScript, ZeHome, VersionDir, LauncherPath -->

No symlink or marker file records the selected version. The launcher always
runs the latest installed release by release-name order unless `ZE_VERSION`
names another installed release:

```bash
ze show version list
ZE_VERSION=26.48.61 ze show version
```

If `ZE_VERSION` names a release that is not installed, the launcher refuses
with exit 2, lists the installed releases, and prints the command with
`ZE_VERSION` unset.

### Quick Start

For a nightly build, use the [nightly installation instructions](https://nightly.ze-software.net/ze/#verify-and-install).
A nightly has no signature, so `ze install release` refuses it once a version is
installed. To update a nightly, [extract the newer archive](#upgrading) as you did the first one.
The steps below apply to signed release archives.
<!-- source: third_party/unkernel/nightly.py -- ze_index -->
<!-- source: internal/plugins/local/versions.go -- versionRuntime.verifyRelease, readReleaseSidecars -->

Extract a release tarball at `/` to place the launcher and version directory,
then run `sudo ze install` to initialize `/etc/ze` and configure `ze.service`:

```bash
sudo tar -C / -xzf ze_26.48.61_linux_amd64.tar.gz
sudo ze install
```

Once one release is installed, later release tarballs can be verified and
installed through the launcher:

```bash
sudo ze install release ze_26.50.31_linux_amd64.tar.gz
```

`ze install release` asks the installed `ze` (`ze install verify-release`) to
verify the tarball's signed statement, SHA-256 digest, size, and safe archive
members before extracting anything. It checks and extracts a private copy beside
the launcher and deletes it afterwards, so the disk needs room for that copy. A plain `sudo tar -C / -xzf` remains
available for the first install (verify `checksums.txt.asc` with `gpgv` and
`sha256sum` before extracting).

A fresh `sudo ze install` asks for management credentials and creates a
loopback-only SSH configuration under `/etc/ze` without configuring host
interfaces. Follow the connection command printed by the installer, then run
`ze doctor` and inspect the service with `systemctl status ze.service`.
<!-- source: internal/plugins/local/native.go -- RunNativeInstall, nativeRuntime.install, selectNativeTarget -->
<!-- source: internal/plugins/local/versions.go -- RunInstallVerifyRelease -->
<!-- source: internal/plugins/init/main.go -- runInstallInit -->

To see the selected paths without changing anything, or to install without a
service, use one of these commands instead:

```bash
sudo ze install --dry-run
sudo ze install --no-service
```

The installer copies no program, so another prefix needs its own copy of the
archive. The archive stores its files under `usr/local/`, which
`--strip-components=2` drops:

```bash
sudo mkdir -p /opt/ze &&
sudo tar -C /opt/ze --strip-components=2 -xzf ze_26.48.61_linux_amd64.tar.gz &&
sudo /opt/ze/bin/ze install --prefix /opt/ze
```
<!-- source: internal/plugins/local/placement.go -- requirePlacedZe, placementFix -->

### Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--prefix` | `/usr/local` | Installation prefix (launcher at `<prefix>/bin/ze`, versions under `<prefix>/lib/ze/`) |
| `--no-service` | | Initialize for foreground operation without a service |
| `--dry-run` | | Print what would be done without making changes |

Without systemd, installation prints the foreground start command. Re-running
`ze install` keeps existing configuration, credentials, and compatible service
customizations. Conflicting paths or service definitions are refused before
any change. See [Upgrading](#upgrading) and [Operations](../operations/index.md) for
upgrades and recovery.
<!-- source: internal/plugins/local/native.go -- nativeRuntime.install, nativeRuntime.selectedService, nativeTarget.preflight -->

### What It Does

1. Checks the launcher, Ze home, configuration directory, package markers, and service policy before changing anything.
2. Initializes the private store only when it is absent.
3. Creates the `ze` user and group, hands `/etc/ze` and `/usr/local/lib/ze` to `ze:ze`, and enables `ze.service` running the launcher.
<!-- source: internal/plugins/local/native.go -- nativeRuntime.install -->

The config directory is resolved from either the launcher or a version binary
following GNU prefix conventions:

| Binary location | Config directory |
|-----------------|-----------------|
| `/usr/local/bin/ze` or `/usr/local/lib/ze/<release>/ze` | `/etc/ze` |
| `/usr/bin/ze` or `/usr/lib/ze/<release>/ze` | `/etc/ze` |
| `/opt/ze/bin/ze` or `/opt/ze/lib/ze/<release>/ze` | `/opt/ze/etc/ze` |

The installer creates a missing config parent with mode `0755`, so the service
account can traverse it after ownership of the private `0700` config directory
transfers. Existing parent permissions are preserved.
<!-- source: internal/plugins/local/native.go -- nativeRuntime.install -->

The explicit `ze install local` command creates the config directory scaffold
without service setup. It copies no program. When the prefix holds no launcher
or no version, it refuses, changes nothing, and prints the `tar` command that
places them. Run `ze init` and `sudo ze install systemd` as separate
steps when configuring manually.
<!-- source: internal/plugins/local/cmd_install.go -- cmdInstall -->
<!-- source: internal/plugins/local/placement.go -- requirePlacedZe -->

### Ownership and Security Model

After a first tarball extraction by root, `/usr/local/bin/ze` and
`/usr/local/lib/ze/<release>/` are root-owned. When you run
`sudo ze install systemd` (or `sudo ze install`), Ze creates the `ze` account
and transfers ownership of `/usr/local/lib/ze` and its version directories to
`ze:ze`, while adding `ReadWritePaths=/usr/local/lib/ze` to `ze.service` under
`ProtectSystem=true`. The launcher `/usr/local/bin/ze` and every directory
above `/usr/local/lib/ze` stay root-owned.

Because the `ze` service user can write `/usr/local/lib/ze` so automatic
updates install new version directories without root, and the launcher runs the
latest installed version for every caller without checking caller identity:
**running `sudo ze ...` executes the latest version under `/usr/local/lib/ze`,
including a version written by the `ze` user.** A compromised `ze` daemon
therefore controls the binary that a subsequent root `ze` invocation runs. On
package installs (`.deb`/`.rpm`), `/usr/lib/ze` stays root-owned, the unit
carries no `ReadWritePaths=`, and self-update is refused; because root owns the
entire `/usr/lib/ze` version tree, packaged `ze.service` units safely run a
short-lived root pre-step (`ExecStartPre=+/usr/bin/ze kernel module load` and
matching `ExecReload`) to load required kernel modules on vendor kernels,
whereas standalone `/usr/local` units omit that root pre-step so a `ze`-writable
binary is never executed as root.
<!-- source: internal/plugins/systemd/cmd_install.go -- serviceRuntime.chownZeHome -->
<!-- source: internal/plugins/systemd/native_trust.go -- nativeService.trustedExecutable -->
<!-- source: internal/plugins/systemd/unit.go -- UnitSpec, BuildUnitFile, KernelModuleLoadCommand -->

### Systemd Service

The default `ze install` command handles systemd setup. For an existing manual
installation, `ze install systemd` remains available:

```bash
sudo tar -C / -xzf ze_26.48.61_linux_amd64.tar.gz
sudo ze init
sudo ze install systemd --start
```

The generated service-management unit file for a standalone `/usr/local` install:

```ini
[Unit]
Description=Ze Network OS
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=ze
Group=ze
ExecStart=/bin/sh -c 'trap "" HUP; exec /usr/local/bin/ze start'
ExecReload=/bin/sh -c 'kill -HUP $MAINPID'
Restart=on-failure
SuccessExitStatus=75
RestartForceExitStatus=75
RestartSec=5
TimeoutStopSec=90
KillMode=mixed
LimitNOFILE=65536
LimitCORE=infinity
LimitMEMLOCK=infinity
WorkingDirectory=<config-dir>
Environment=ZE_CONFIG_DIR=<config-dir>
Environment=XDG_RUNTIME_DIR=/run/ze
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_BPF
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_BPF
# Host tuning may need CAP_SYS_NICE. Future support for network namespaces may need CAP_SYS_ADMIN.
# Add those capabilities only when the configured feature requires them.
NoNewPrivileges=true
ProtectSystem=true
ReadWritePaths=/usr/local/lib/ze
ProtectHome=true
RuntimeDirectory=ze

[Install]
WantedBy=multi-user.target
```

An intentional daemon restart exits 75 after teardown. `SuccessExitStatus=75`
keeps it from being reported as a daemon failure, and `RestartForceExitStatus=75`
starts the next process even with `Restart=on-failure`. Ordinary shutdown exits
0 and stays stopped; startup and plugin failures still exit 1 and restart under
the failure policy. This describes the generated policy; a supervisor restart
roundtrip must be verified on the deployment host.
`ze doctor` checks the effective restart properties, including drop-ins, under
`doctor-service-restart`. An older unit missing this policy needs
`sudo ze install systemd --force` followed by `sudo systemctl daemon-reload`;
remove any overriding drop-in shown by `systemctl cat ze.service`.
<!-- source: internal/plugins/systemd/unit.go -- UnitSpec, BuildUnitFile -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: internal/plugins/systemd/doctor.go -- checkServicePolicy, checkServiceRestartOutput -->

`CAP_BPF` lets ze load the eBPF programs of the IPsec ESP form fast path, the
IPsec application override guard and traffic-usage; without it the kernel
refuses each load, so a unit written by an older ze is rewritten with
`sudo ze install systemd --force` while the daemon is stopped.
<!-- source: internal/plugins/systemd/unit.go -- writeCapabilities -->

`TimeoutStopSec=90` and `KillMode=mixed` serve the stop drain. On a stop, ze
first drains its routing protocols for up to 60 s, then tears down for up to
30 s, so systemd waits 90 s before its SIGKILL. `mixed` sends the stop SIGTERM
to ze alone, so ze can drain its external plugins before it stops them; the
SIGKILL at the timeout still reaches the whole unit. `ze doctor` reads the
values systemd actually applies, drop-ins included, and warns under
`doctor-service-stop` when either is weaker.
<!-- source: internal/plugins/systemd/unit.go -- stopTimeoutSeconds -->
<!-- source: internal/plugins/systemd/doctor.go -- checkServiceStop -->

The shell in `ExecStart` starts ze with SIGHUP ignored, then execs it, so ze
keeps the main PID. A `systemctl reload` during the first few hundred
milliseconds, before ze can register a handler, is then lost instead of killing
the daemon (`docs/architecture/behavior/signals.md`). `ExecReload` sends that
SIGHUP with the same shell's builtin `kill`, so the unit runs no program beyond
`/bin/sh` and ze: `/bin/kill` comes from `procps`, which a minimal host does not
install. `ze doctor` checks the programs `ExecStartPre`, `ExecStart`, and `ExecReload`
run, and reports a missing one under `doctor-service-executable`.
<!-- source: internal/plugins/systemd/unit.go -- BuildUnitFile -->
<!-- source: internal/plugins/systemd/doctor.go -- checkServiceExecutable -->

#### Automatic kernel module loading (vendor kernels)

On Ze's own `-ze` kernel (appliances and Ze lab kernels), every networking
feature is built in and Ze never invokes `modprobe`. On standard Linux
distribution kernels (Debian, Ubuntu, Fedora, RHEL and its rebuilds, Arch
Linux, and Alpine), kernel networking features are shipped as loadable modules:

- **Distribution packages (`.deb` / `.rpm` under `/usr`):** `/usr/lib/ze` is
  root-owned, so `/usr/lib/systemd/system/ze.service` includes
  `ExecStartPre=+/usr/bin/ze kernel module load` before `ExecStart` and
  `ExecReload=+/usr/bin/ze kernel module load` before the SIGHUP `ExecReload`.
  systemd runs that short-lived step as root so the required modules load before
  the daemon starts or reloads, while the long-lived `ze` process stays
  unprivileged (`User=ze`, no `CAP_SYS_MODULE`).
- **Standalone installs (`/usr/local`):** `/usr/local/lib/ze` is owned by user
  `ze` so automatic updates need no root, so `ze.service` omits the root
  pre-step. When a configured feature's module is not yet loaded, Ze refuses the
  start or reload and prints the exact `sudo modprobe -- <module>` commands (or
  you can run `sudo ze kernel module load` explicitly).
- **Per-distribution notes:** RHEL/Rocky 9 ship `l2tp`, `mpls`, and `ppp`
  modules in `kernel-modules-extra` rather than the base kernel package; Ubuntu
  omits `CONFIG_XFRM_MIGRATE` (MOBIKE); Alpine `linux-virt` omits `pppoe` and
  Alpine kernels omit flow sampling (`act_sample`, `psample`). Distributions
  not in the supported list are attempted with a warning and carry no tested
  guarantee.
<!-- source: internal/plugins/systemd/unit.go -- UnitSpec, BuildUnitFile, KernelModuleLoadCommand -->
<!-- source: internal/le/build/release/packages.go -- PackageUnitContent -->

The install refuses a
binary or config path holding a character that systemd or `/bin/sh` interprets:
a quote, a backslash, `$`, `%`, `;`, `&`, `|`, `<`, `>`, parentheses, a
backtick, or a glob character.

`ze install systemd` requires `<config-dir>/database/` and refuses while another
process owns the store. It creates the `ze` user and group if missing,
recursively transfers the store to `ze:ze`, transfers `/usr/local/lib/ze` to
`ze:ze` on standalone installs, writes `/etc/systemd/system/ze.service` along
with the VPP runtime setup (`ze-vpp@.service`, `/etc/polkit-1/rules.d/50-ze-vpp.rules`,
`/etc/tmpfiles.d/ze-vpp.conf`, `/usr/local/libexec/ze-vhost-net.tmpfiles`,
`/usr/local/libexec/ze-vpp-cards`, and
`/etc/udev/rules.d/99-ze-vhost-net.rules`), runs `systemd-tmpfiles --create`,
reloads udev, runs `systemctl daemon-reload`, and enables `ze.service` (leaving
`ze-vpp@.service` disabled until Ze starts an instance). Storage ownership is strict
even for root: after transfer, offline maintenance runs as `ze` with the daemon
stopped. Use `--dry-run` to print the unit file without root or systemd,
`--config <dir>` to override its config directory, `--force` to overwrite an
existing unit, and `--start` to start the service after enabling it.
<!-- source: internal/plugins/systemd/cmd_install.go -- serviceRuntime.cmdInstall -->
<!-- source: internal/plugins/systemd/cmd_uninstall.go -- serviceRuntime.installVPPSetup -->
<!-- source: internal/plugins/systemd/vppunit.go -- BuildVPPUnitFile, BuildVPPCardHelper, BuildVPPPolkitRule, BuildVPPTmpfiles, BuildVPPVhstUdevRule -->

The unit sets `XDG_RUNTIME_DIR=/run/ze`. Systemd creates that directory for
the `ze` account. Keep write access with the service account. To use stored
credentials for the local SSH connection, run the CLI as `ze` with the same
directories. This example assumes that the store is in `/etc/ze`.

```bash
sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze ze cli
```
<!-- source: internal/plugins/systemd/unit.go -- BuildUnitFile -->
<!-- source: internal/component/cli/sshclient/client.go -- readCredentials -->
<!-- source: internal/component/cli/client/main.go -- runInteractiveCLI, runLocalInteractiveSession -->

## Upgrading

Install a newer release beside existing versions through the launcher or by
extracting its tarball:

```bash
sudo ze install release ze_26.50.31_linux_amd64.tar.gz
sudo systemctl restart ze.service
```

`ze install release` needs a signed release. A nightly has no signature, so
extract the newer nightly archive instead, then restart the service:

```bash
sudo tar -C / -xzf ze-linux-amd64.tar.gz &&
sudo systemctl restart ze.service
```
<!-- source: internal/plugins/local/versions.go -- versionRuntime.verifyRelease, readReleaseSidecars -->

Older versions remain under `/usr/local/lib/ze/`. A running daemon stays on
the version it started with until it restarts, when the launcher runs the new
latest version. When `ze install release` replaces the version the service runs
with a build of the same number, `ze show version list` prints `unknown` for the
daemon until you restart the service. The listing and its JSON output also report
each installed release's embedded VPP bundle (`vpp-bundle`: `none`, or
`<vpp-version> commit=<source-commit> patches=<digest>`).
`ze uninstall version <release>` deletes the whole folder of that release and
leaves all other versions intact. Configuration and credentials in `/etc/ze` are untouched.
Inspect installed versions and which one the daemon runs with:

```bash
ze show version list
ze show version list | ze pipe json
```

To roll back from a bad latest release (`26.50.31`), stop the service, remove
that release directory, and start the service again (it automatically runs the
previous version):

```bash
sudo systemctl stop ze.service
sudo ze uninstall version 26.50.31
sudo systemctl start ze.service
```

Removing a version while the daemon is running from it is refused, naming
`sudo systemctl stop ze.service` on the last line and the two follow-up commands.
<!-- source: internal/plugins/local/versions.go -- RunCheckUninstallVersion, RunUninstallVersion -->
<!-- source: internal/plugins/local/native.go -- nativeRuntime.install -->
<!-- source: internal/plugins/local/native_replace.go -- nativeRuntime.recoverInstall -->
<!-- source: internal/plugins/systemd/native.go -- nativeService.Stop, nativeService.installSelected -->

The installer checks the selected paths before it changes anything. It refuses
and changes nothing in these cases:

| Condition | The message says |
|-----------|------------------|
| A component of the launcher, Ze home, or configuration path is a symbolic link | `selected path <path> is a symbolic link; select a real installation path` |
| The prefix holds no launcher or no version | `Ze is not in place under <prefix>`, each missing path, and the `tar` command that places them |
| The launcher path is not a regular file, or the Ze home or configuration path is not a directory | `... is not a regular file` or `... is not a directory; select a real installation path` |
| A `ze init --from` import did not finish | `existing import artifact <path> requires recovery; complete ze init --from before installing` |
| The store is not a private directory | `store <path> is not private; restore its mode to 0700 before installing` |
| A distribution package owns the binary or `/etc/ze` | `package-managed installation marker <path> exists` and names the package manager command |
| The command runs without root while a service is in use | `service installation requires root; run sudo ze install or use --no-service with a writable --prefix` |
| `ze.service` is masked, differs from the policy systemd loaded, or another service definition supplies Ze | the problem and the `systemctl cat`, `systemctl show` or `systemctl daemon-reload` command to run |

A refusal that has no command of its own starts with `Ze install did not
finish` and names the `ze doctor` command for the selected configuration
directory.
<!-- source: internal/plugins/local/native.go -- nativeTarget.preflight, nativePath, packageOwnership, packageMarkerOwnership, nativeRuntime.refuse -->
<!-- source: internal/plugins/systemd/native.go -- nativeService.Preflight, nativeService.compatibleUnit -->

After the upgrade, confirm the new release and the same login:

```bash
/usr/local/bin/ze show version list
systemctl status ze.service --no-pager
ssh -p 2222 YOUR_USERNAME@127.0.0.1
```

`show version` answers without the daemon and prints `ze <release> (built <date>)`.
`ze version` followed by an unknown word (such as `ze version list`) is refused
with exit 1 and directs you to `ze show version list`.
<!-- source: cmd/ze/ze_core_dispatch.go -- dispatchVersionRoot -->
<!-- source: test/ui/native-install-upgrade.ci -- changed-version upgrade keeps configuration and login -->
<!-- source: internal/test/fixture/register_native_install_upgrade.go -- nativeInstalledRelease, nativeReportsUpgrade -->

For configuration rollback and checks before and after a software change, see
[Lifecycle](../lifecycle/index.md#software-updates).

### Settings and commands renamed in December 2026

A build made after 7 December 2026 refuses the old names in these tables. Before you
install one, run `ze config validate <file>` with the new build. It names each refused
setting. An `ssh` block starts the service only with `enabled true`, so add
`set environment ssh enabled true` before you upgrade a router that you reach over SSH.
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- environment ssh enabled, default false -->

| Old setting | New setting |
|-------------|-------------|
| `from { ... }` in a firewall term or a policy route rule | `when { ... }` |
| `tcp-mss-set` | `tcp-mss` |
| `firewall domain-group <name>`, and `set` in a firewall table | `policy address-group <name>`, used as `@<name>` |
| `order` in a policy route rule | Removed. The rules run in the order you write them |
| `routing-table <name>` | `routing { table <name> { ... } }` |
| `l2tp { shaper { ... } }` with rates | `policy shaper <name>`, then `l2tp { shaper <name>; }` |
| `shared-key` of an L2TP RADIUS server | `key` |
| `environment log` | `system log` |
| OSPF `timers` leaves ending in `-ms` | The same names without `-ms`, still in milliseconds |
| OSPF `enable` | `enabled` |
| BFD profile leaves ending in `-us` | The same names without `-us`, still in microseconds |
| `bfd-profile <name>` on a static next hop | `bfd { profile <name>; }` |
| IS-IS `auth-key-chain` | `key-chain` |
| `private { key ...; }` of a PKI certificate | `private-key` |
| BGP `session irr enable` | `session irr enabled` |
| `--mcp-token`, `ze.mcp.token` | `--mcp-secret`, `ze.mcp.secret` |
| BGP `connection md5 ip`, `vpp external`, `ntp persist-path`, and `auth-mode none` for MCP and gNMI | Removed |
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- when, tcp-mss -->
<!-- source: internal/plugins/policyroute/yang/ze-policyroute-conf.yang -- rule -->
<!-- source: internal/component/l2tp/plugins/shaper/yang/ze-l2tp-shaper-conf.yang -- list shaper, leaf shaper -->
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- container timers, leaf enabled -->
<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- leaf key-chain -->

| Old command | New command |
|-------------|-------------|
| `show bgp rib` | `show rib bgp` |
| `show bgp rib best` | `show rib bgp \| best` |
| `show bgp health` | `show bgp \| status` |
| `show ospf route`, `show isis route`, `show static` | `show rib ospf`, `show rib isis`, `show rib static` |
| `show nexthop-table` | `show rib nexthop` |
| `show ecmp-groups` | `show rib \| ecmp` |
| `show interface brief` | `show interface \| summary` |
| `show l2tp sessions`, `show l2tp tunnels`, `show pppoe sessions` | `show l2tp session`, `show l2tp tunnel`, `show pppoe session` |
| `show system triage` | `show system diagnostics` |
| `\| display <fields>` | `\| select <fields>` |
<!-- source: internal/component/command/tail_judgment.go -- CanonicalLine -->

The [command reference](../command-reference/index.md) lists every command.

## Uninstalling

Bare `ze uninstall` is refused. Choose explicitly between removing one release
and removing the entire `/usr/local` installation:

```bash
# Remove one stopped release:
sudo ze uninstall version 26.48.61

# Remove every installed release, the launcher, and the systemd service (keeps /etc/ze):
sudo systemctl stop ze.service
sudo ze uninstall all
```

`ze uninstall all` refuses while `ze.service` is running, or while a manual daemon
holds the store of this prefix (`/etc/ze` for `/usr/local`). It does not find a
manual daemon that uses another configuration directory, so stop such a daemon
yourself. A refusal changes nothing and ends with `sudo systemctl stop ze.service`. Once stopped,
ordinary removal stops any active `ze-vpp@<release>.service` instances, returns
any recorded DPDK cards via the root card helper (`/usr/local/libexec/ze-vpp-cards`
on standalone installs; `/usr/lib/ze/vpp-cards` on package removal), removes
`ze.service`, `ze-vpp@.service`, `/usr/local/libexec/ze-vpp-cards`, the VPP
polkit/tmpfiles/udev setup and runtime directories (`/run/ze-vpp`, `/var/log/ze-vpp`,
`/run/ze-vpp-cards`), every version directory under `<prefix>/lib/ze/`,
and `<prefix>/bin/ze`, while keeping `/etc/ze`,
credentials, and the `ze` service account. Pass `--purge` to also remove `/etc/ze`
and remove user and group `ze` last after all VPP processes have stopped and
all files are gone.

The default `/usr/local` prefix shares `/etc/ze` with distribution packages.
Standalone installation and purge refuse while a package owns that shared
state, including with `--no-service`. Remove a packaged installation with its
package manager (`sudo apt remove ze`, `sudo dnf remove ze`, or
`brew uninstall ze`). On an appliance, version removal is refused and names
`./bin/ze-host appliance push <name>`.
<!-- source: internal/plugins/local/native.go -- RunBareUninstallRefusal, RunUninstallAll, nativeRuntime.uninstallAll, packageStateOwnership -->
<!-- source: internal/plugins/systemd/cmd_uninstall.go -- serviceRuntime.returnRecordedVPPCards -->

```bash
sudo ze uninstall all --dry-run
sudo ze uninstall all --yes
```

Choose a matching alternative instead of the ordinary removal above when the
installation uses another prefix or its state must also be removed:

```bash
sudo /opt/ze/bin/ze uninstall all
# Or, for the default prefix with all selected installation state removed:
sudo ze uninstall all --purge
```

### Flags (`ze uninstall all`)

| Flag | Default | Description |
|------|---------|-------------|
| `--prefix` | the prefix of the launcher you ran | Confirm the installation prefix; any other is refused |
| `--no-service` | | Remove a foreground installation without a service. Refused while a `ze.service` file still starts it |
| `--purge` | | Also remove config directory and database |
| `--dry-run` | | Print what would be done without making changes |
| `--yes` | | Skip confirmation prompt |

Without `--yes`, `ze uninstall all` shows what will be removed and asks for
confirmation before proceeding.
<!-- source: internal/plugins/local/native.go -- nativeRuntime.uninstallAll -->

The lower-level `ze uninstall systemd` and `ze uninstall local --purge` commands
remain available for manual cleanup. Unlike `ze uninstall all`,
`ze uninstall systemd --purge` also removes the `ze` user and group.
`ze uninstall local --purge` refuses to delete shared package-owned state even
when the standalone launcher is absent.
<!-- source: internal/plugins/systemd/cmd_uninstall.go -- serviceRuntime.cmdUninstall -->
<!-- source: internal/plugins/local/cmd_uninstall.go -- cmdUninstall -->
<!-- source: internal/plugins/local/native.go -- packageStateOwnership -->

To check the service status, use `systemctl status ze.service` directly.

## What an Appliance Install Erases

> **Warning: a whole-image install erases the entire target disk.** Every
> partition, filesystem and operating system on it is lost. Back up what you
> need and check which disk you name before you boot the installer.

This applies to the ISO and to the network install. Before the first write, the
installer looks at the target disk and prints what it found:

| The disk holds | What the installer does |
|----------------|-------------------------|
| Nothing: no partition table, and zeros in the first and last 16 MiB | Writes the whole image without asking |
| Only the boot partition that an uninstall of Ze left | Writes the whole image without asking. It checks both partition tables, but not the space they show as free |
| A first install of Ze that did not finish | Writes the whole image again without asking |
| A finished Ze install with a usable `/perm` | Updates it in place and keeps `/perm`, whatever the answer (one exception is below) |
| Another operating system, partitions, a filesystem, LVM or RAID, or a Ze install whose `/perm` cannot be used | Follows `ze.reformat`: `accept` erases the disk, `refuse` stops with nothing written, `ask` prompts on the console |
| Ze partitions that are not one whole install, with a usable `/perm` among them | Refuses, under every answer, to keep that `/perm`. Copy its configuration to another place, or name another disk with `ze.target` |
| ONIE, or something the installer cannot read | Refuses, under every answer |

A disk keeps two copies of its partition table, one at each end. An install that
was stopped can leave them different, and the installer knows the differences
that a stopped install of Ze leaves:

- A first install that stopped continues without asking, also when the second
  copy still lists the boot partition of an earlier Ze install. If the first or
  last 16 MiB also hold data that the stopped install did not write, the
  installer follows `ze.reformat`. Old files of an uninstalled Ze can count as
  such data.
- A disk with only the boot partition of Ze follows `ze.reformat` when a copy
  names partitions of another system, or when the first copy is damaged in a way
  that a stopped install does not leave.
- A finished install with a damaged first copy is repaired from the second copy
  and then updated.

The installer does not repair the first copy, and follows `ze.reformat`, when
one of these is true:

- The damaged copy still names partitions of another system.
- The two copies disagree on where a partition ends. The one exception is a
  `/perm` that ends later in the second copy, which a stopped growth leaves.

In these cases `accept` erases everything on the disk, the usable Ze install and
its configuration included. If a sector of the damaged copy also cannot be read,
the installer refuses instead, under every answer, because that sector can name
an ONIE partition. It also refuses when a sector cannot be read and the header of
that copy does not show that both copies are the same table.

On a switch, the installer repairs the first copy only when both copies list the
ONIE partitions in exactly the same way. Otherwise it refuses, under every
answer.

If the disk is disconnected after the image is written, and another disk takes
its name, the installer stops and does not change the other disk. The image is on
the disk that had the name when the install started. Do not clear the disk that
has this name now. Check the disk connections, and find the written disk by its
model, serial number or size. What to do then depends on the install:

- **ISO:** name the written disk with `ze.target`, and start the installer
  again. It updates the written disk in place. Then run
  `request system storage grow` on the installed system.
- **Network:** the written system has no login, unless your image carries one,
  and another install over it does not add one. Clear the first and the
  last 34 sectors of the written disk from another system, give the `accept`
  answer, name that disk with `ze.target`, and start the installer
  again. The disk is then written whole, and everything on it is lost.

Use the network steps also when the installer prints `database injection failed`,
because the written system then has no login either.

A disk that ran another system therefore needs your acceptance. Give it in the
way that matches your install:

| Install | Default | To accept the erase |
|---------|---------|---------------------|
| ISO | `ask` | Answer `y` at the prompt, or build the ISO with `./bin/ze-host appliance iso --reformat accept <name>` |
| `./bin/ze-host install remote` | `refuse` | Start it with `--reformat accept` |
| Your own `service image-server` | `refuse` | `set service image-server reformat accept` |
| Your own boot script | `refuse` | Put `ze.reformat=accept` on the installer kernel command line |

`accept` applies to every machine that boots that ISO or that server. The blank
check does not read the middle of the disk, so do not use it as proof that a
disk holds nothing you need. Writing the `.img` file yourself with `dd` asks
nothing and always erases the disk.

A disk with 4096-byte sectors is refused under every answer, also when it is
blank. The partition table of the Ze image is written for 512-byte sectors, so
the installed system could not start. Use a disk with 512-byte sectors.

Some other disks are refused even with `accept`, because the installer cannot tell
that they hold nothing of ONIE or of a switch vendor. To install on one of
them, boot another system, check that you need nothing on the disk, and prepare
it:

| The disk | What to do |
|----------|------------|
| An MBR disk with an NTFS, FAT, swap, LVM or extended partition | Remove those partitions |
| A FAT or NTFS filesystem on the whole disk, with no partition table | Clear the first sector of the disk |
| A disk whose start was cleared and whose backup partition table remains at its end, or whose two partition tables are both damaged | Clear the first and the last 34 sectors of the disk |
| A disk with a Ze install in its second partition table, and a sector of the damaged first one that cannot be read | Clear the first and the last 34 sectors of the disk. This also gives up that Ze install |

After that, the installer usually still finds old data on the disk, so give the
`accept` answer too. On a switch, do not prepare the disk this way, because it
can remove ONIE. Ze has no installer for a switch that boots ONIE yet.
<!-- source: internal/install/disk/judge.go -- judgeDisk, judgeRunLayout, sectorSizeRefusal, unreadableEntriesRefusal, checkMSDOSRecordsForONIE, unreadableGPTRefusal -->
<!-- source: internal/install/disk/content.go -- firstDataByte, describeUncertainTable, readDamagedPrimary, damagedPrimary.repairLosesNothing, resolveOtherData -->
<!-- source: internal/install/disk/judge.go -- judgeZeOutsideRun, checkRepairKeepsONIE -->
<!-- source: internal/install/disk/stopped.go -- diskDecision.resolveMark, leftByFirstInstall -->
<!-- source: internal/install/disk/written.go -- diskDecision.confirmWritten, unfinishedInstallFix, writtenDiskLostFix -->
<!-- source: internal/core/installarg/installarg.go -- DefaultKernel, DefaultPXE, DefaultISO -->
<!-- source: internal/plugins/provision/main.go -- Run, generateConfig -->

## Installing on Real Hardware (End to End)

This walkthrough uses the target's firmware to boot iPXE, then loads
the installer kernel and initrd. The installer writes the image to disk.
After the target restarts, log in over SSH.
<!-- source: internal/plugins/provision/main.go -- Run, generateConfig -->
<!-- source: internal/plugins/imageserver/handler.go -- serveBootIPXE -->
<!-- source: internal/install/disk/run.go -- runHTTP -->

### 1. Build the disk image

Use the structured appliance builder (full reference:
[appliance guide](../appliance/index.md), "./bin/ze-host appliance"):

```bash
./le build host-driver
GOROOT="$(./le go stdpatch goroot)"
export GOROOT GOTOOLCHAIN=local PATH="$GOROOT/bin:$PATH"
./bin/ze-host appliance init prod
# For real hardware: set image.kernel-profile to "hardware" and
# image.arch to match the target CPU in appliance.json before build.
# The build runs under Ze's patched Go tree (see below).
./bin/ze-host appliance build prod
```

Run these build-host commands from the source checkout after installing Go and
Git. `./bin/ze-host` contains `appliance` and `install remote`; the normal `./ze`
launcher builds the daemon and does not contain the appliance builder. Keep the
patched environment above for the remaining image-build steps.
<!-- source: internal/le/build/compile/build.go -- HostTags, HostBinary, hostPlan -->
<!-- source: cmd/ze/setup_features_setup.go -- appliance and provisioning imports -->

The image's ze compiles only against Ze's patched standard library, so
`./bin/ze-host appliance build` refuses unless its environment selects the patched
GOROOT: the line before it sets `GOROOT`, `GOTOOLCHAIN=local` and the tree's
`bin` first on `PATH`. Why, and every other build route:
[patching the standard library](https://github.com/ze-software/ze/blob/main/docs/contributing/patching-the-standard-library.md).

This produces `~/.config/ze/appliances/prod/ze-<timestamp>.img` with TLS, SSH
credentials, and a seed config baked into `/perm/ze/database.zefs`. Match
`image.arch` in `appliance.json` to the target CPU.

### 2. Build the installer kernel and initrd

The target PXE-boots a kernel + initrd, *not* the disk image. Build both for the
target architecture:

```bash
./bin/ze-host appliance kernel prod                     # reads arch + profile from appliance.json
./bin/ze-host appliance initrd                          # build/initrd/initrd.img.gz (pure Go)
```

Choose the profile and architecture through the native command:

```bash
./bin/ze-host appliance kernel --profile hardware --arch amd64 prod
./bin/ze-host appliance kernel --profile hardware --arch arm64 prod
./bin/ze-host appliance initrd
```

The installer `PROFILE` selects added driver requests: `qemu` (default, virtio) or
`hardware` (EFI stub, framebuffer, Intel/Realtek/Broadcom/Mellanox NICs,
AHCI, NVMe). A stock distro kernel will **not** boot the module-free initrd;
see [Installer Kernel](#installer-kernel).

`image.kernel-profile` selects this installer profile, not the running appliance
kernel. Runtime images currently use the shared `runtime` profile with both
physical and virtual drivers. Both builders start from Linux `defconfig`, so a
profile fragment is not an exhaustive list of the drivers in the result.
<!-- source: internal/appliance/cmd_kernel.go -- runKernel -->
<!-- source: internal/appliance/runtimekernel.go -- RuntimeKernelTree -->
<!-- source: internal/appliance/kernelbuilder/worker.go -- RunWorker -->

### 3. Start the provisioning server

Use a Linux host on an isolated provisioning network. Prepare the
[iPXE boot files](#ipxe-boot-files) in `./ipxe-boot` before you start.
Set `ZE_IMAGE` to the image path from step 1.
<!-- source: internal/plugins/provision/main.go -- Run -->

```bash
ZE_IMAGE="$HOME/.config/ze/appliances/prod/ze-YYYYMMDD-HHMMSS.img"
sudo ./bin/ze-host install remote \
  --interface eth0 \
  --network 192.168.50.0/24 \
  --image "$ZE_IMAGE" \
  --kernel build/kernel/Image \
  --initrd build/initrd/initrd.img.gz \
  --ipxe-dir ./ipxe-boot \
  --ssh-username admin \
  --ssh-password-stdin
```
<!-- source: internal/plugins/provision/main.go -- parseFlags, Run -->

Ze copies the kernel and initrd to `build/pxe/boot/`. It copies only missing
iPXE files to `build/pxe/tftp/`. If all four files are already in place,
omit `--kernel`, `--initrd` and `--ipxe-dir`.
<!-- source: internal/plugins/provision/staging.go -- stageArtifacts -->

At the prompt, enter a password for the bootstrap database. Ze hides
what you type. The image from step 1 already has credentials and keeps
them. See [SSH credentials](#ssh-credentials).
<!-- source: internal/plugins/provision/password.go -- readPasswordLine -->
<!-- source: internal/install/disk/system.go -- injectDB -->

This runs DHCP (with PXE options and iPXE chainloading), TFTP (bootloaders),
and the HTTP image server on `eth0`, the Linux name of the card on this host. It serves the image at
`/install/image/<filename>`, a dynamically generated iPXE boot script at
`/install/boot/boot.ipxe`, and a credential `database.zefs` (generated from
`--ssh-*`, password stored hashed) at `/install/database.zefs`.
See [Remote Provisioning (PXE)](#remote-provisioning-pxe).
<!-- source: internal/plugins/imageserver/handler.go -- serveBootIPXE -->

### 4. Net-boot the target

> **Warning: this step erases the target disk** unless it already holds a usable
> Ze install. If the disk holds other data, the installer stops with nothing
> written. To erase it, add `--reformat accept` to the command in step 3. See
> [What an Appliance Install Erases](#what-an-appliance-install-erases).

Set the target firmware to network boot. It then:

1. DHCPs an address and TFTP bootfile, chainloads iPXE.
2. iPXE sends a second DHCP request; the server detects iPXE via option 77 and
   responds with the HTTP boot script URL instead of the TFTP bootfile.
3. iPXE fetches `boot.ipxe` from the image server, which contains the kernel
   command line with `ze.server`, `ze.image`, and `ip=dhcp`.
4. iPXE loads the installer kernel + initrd via HTTP and boots.
5. The initrd writes the selected fixed disk (`/dev/sda`, `/dev/nvme0n1`,
   `/dev/mmcblk0` ...). It preserves a baked `database.zefs` or an existing
   `database/` tree on the written partition. Only a seedless partition receives
   `/install/database.zefs`, then the device reboots.
6. Ze explicitly imports the seed into `/perm/ze/database/`, retains the seed as
   `database.zefs.replaced-*`, and serves its configuration. A credential-only
   seed enters [bootstrap mode](#bootstrap-mode).

A device that already runs Ze can take the same seed without reinstalling:
`ze init --from http://<server>/install/database.zefs --sha256 <hex>` fetches
it with the installer's download helper, checks the digest and every entry
before a key is written, imports it into `database/`, and removes the fetched
copy. A TFTP server works too:
`ze init --from tftp://<server>[:port]/install/database.zefs --sha256 <hex>`
fetches the blob with Ze's own TFTP client, in octet mode, from port 69 unless
you name another. TFTP authenticates nothing, so always give `--sha256` with a
TFTP source. A local path (`ze init --from ./backup.zefs`) imports a file in
place and retires it as `.replaced-<stamp>`, as the appliance does with its
seed.
<!-- source: internal/plugins/init/main.go -- runImport, runFetchImport -->
<!-- source: internal/core/fetch/tftp.go -- tftpToFile, parseTFTPURL -->

### 5. Log in and configure

Use the SSH port, username and credentials configured for the appliance.
Only a target that imported the bootstrap database uses the username
and password supplied to `install remote`.

```bash
ssh -p <ssh-port> <username>@<target-ip>
```
<!-- source: internal/appliance/cmd_assemble.go -- assembleZeFS -->
<!-- source: internal/install/disk/system.go -- injectDB -->

ze's SSH endpoint is the network-OS CLI. Configure with `ze config edit` and
commit; the committed config replaces the bootstrap config on the next restart.


### Troubleshooting

- **Installer stops** on a bad `ze.server`, no writable disk, or a download that
  fails 3 times. Read the serial/VGA console for the `[ze-install] FATAL:` line.
  `./bin/ze-host install remote` prints a rescue token when it starts; type it to
  open the [recovery menu](#error-handling).
- **Installer refuses the disk** because it holds other data. The message names
  what it found and how to accept the erase. See
  [What an Appliance Install Erases](#what-an-appliance-install-erases).
- **No disk chosen**: with more than one non-removable disk and no `ze.target`,
  the installer stops and names the candidates rather than picking one. Pass
  `ze.target=/dev/vda` in the cmdline, or detach the extra fixed disks.
- **Download stalls / non-standard port**: confirm the image server's port and
  pass `ze.port=` in the iPXE cmdline.
- **Dry-run first**: `./le test qemu installer` reproduces the whole chain and
  reports a broken image, kernel, or initrd before hardware is touched.

## Appliance ISO Install

> **Warning: booting the ISO erases the target disk** unless it already holds a
> usable Ze install. If the disk holds other data, the installer names it and
> asks before it writes. See
> [What an Appliance Install Erases](#what-an-appliance-install-erases).

For appliances built with `./bin/ze-host appliance build`, ISO media is an offline
install transport for the gokrazy image. The image is gzip-compressed inside the
ISO; the installer initrd decompresses it during installation. Create it with:
<!-- source: internal/appliance/cmd_iso.go -- runIso -->

```bash
./le build host-driver
GOROOT="$(./le go stdpatch goroot)" && export GOROOT GOTOOLCHAIN=local PATH="$GOROOT/bin:$PATH"
./bin/ze-host appliance build prod                       # under the patched Go tree, see "Build the disk image"
./bin/ze-host appliance kernel --profile hardware prod   # download or build installer kernel (reads arch from config)
./bin/ze-host appliance initrd                           # download or build installer initrd
./bin/ze-host appliance iso prod
```

Use `./bin/ze-host appliance iso --check prod` to check the named appliance's prerequisites
before building. This checks the GRUB EFI modules for its target architecture,
as well as the executable, kernel, initrd and xorriso. Omitting the name checks
the host architecture. On Debian or Ubuntu, install `grub-efi-amd64-bin` for
amd64 EFI modules or `grub-efi-arm64-bin` for arm64 EFI modules.
<!-- source: internal/appliance/cmd_iso.go -- runIso, checkISOPrerequisites -->
<!-- source: internal/appliance/iso_modules.go -- checkISOGRUBModules -->

The `kernel` and `initrd` commands
download pre-built artifacts when configured, then fall back to the native
local QEMU or Docker kernel builder and the Go initrd builder. Cached artifacts
are stored under `$XDG_CACHE_HOME/ze/`.

The installer searches optical and removable media for its matching ISO.
Optical devices can supply the image but cannot be selected as the disk to
overwrite. On completion, the installer powers off; remove the installation
media before booting the written disk.
<!-- source: internal/install/disk/iso.go -- findISOMedia, isISOMediaDisk -->
<!-- source: internal/install/disk/run.go -- runISO -->

For arm64 targets, run on an arm64 build host and set `image.arch` to `arm64`
in the named appliance's config first. The kernel version is single-sourced in
`internal/appliance/kernel.version`; `--version` only overrides it and must be a
kernel >= 7:

```bash
./bin/ze-host appliance kernel --profile hardware --arch arm64 prod
./bin/ze-host appliance iso --kernel build/kernel/Image prod
```

The ISO installer decompresses and writes the embedded image to the target disk.
Unlike PXE provisioning, it does not download `/install/database.zefs` or write a
separate database after the disk image, because the appliance build already
injected `/perm/ze/database.zefs` into the image.
<!-- source: internal/install/disk/run.go -- runISO -->
<!-- source: internal/appliance/cmd_build.go -- injectZeFS -->

The ISO bootloader target follows `image.arch`: amd64 images produce
`BOOTX64.EFI`, arm64 images produce `BOOTAA64.EFI`. By default the command
checks for a cached kernel under `$XDG_CACHE_HOME/ze/installer-kernel/` then
falls back to `build/kernel/Image`. Pass `--kernel` to use a
specific kernel path.
<!-- source: internal/appliance/cmd_iso.go -- isoGRUBTarget, defaultISOKernelPath -->

If the target has more than one fixed disk, create the ISO with an explicit
whole-disk target. The initrd rejects ambiguous implicit disk selection in ISO
mode, excludes the ISO source media from target candidates, and requires a
builder-generated media id match before it trusts a mounted installer volume.
<!-- source: internal/install/disk/detect.go -- findTargetDisk; internal/install/disk/iso.go -- find ISO media -->

```bash
./bin/ze-host appliance iso --target /dev/vda prod
```

The generated ISO includes the installer kernel, initrd, the selected image,
its checksum, and metadata. It contains the full provisioned appliance image, so
handle it like the `.img` artifact.

**USB write method:** the ISO can be written with `dd`, Etcher, or Rufus in DD
mode. This erases the USB drive, so check the device name first. Ventoy is also supported when the installer kernel includes loop device
and FAT, exFAT, or ext4 filesystem support. The `hardware` kernel profile has
this, and the kernel ext4 driver also mounts ext2 and ext3. The initrd detects
the ISO file on the Ventoy data partition, loop-mounts it, and proceeds with
the installation. When using the `qemu` kernel profile, Ventoy is not supported.

ISO installs power off after the disk write so the removable installer media can
be removed before the next boot. They do not auto-reboot while the ISO is still
present.
<!-- source: internal/install/disk/run.go -- runISO -->

<!-- source: internal/appliance/cmd_iso.go -- stageISO -->

## Remote Provisioning (PXE)

`./bin/ze-host install remote` is a one-command provisioning server that PXE-boots
target machines with a gokrazy image containing ze.

> **Warning: a machine that boots from this server gets its disk overwritten.**
> A usable Ze install keeps its `/perm`. A disk that holds other data is refused,
> or erased if you passed `--reformat accept`. See
> [What an Appliance Install Erases](#what-an-appliance-install-erases).

> **Warning: the provisioning network MUST be isolated.** Run
> `./bin/ze-host install remote` only on a dedicated segment with no other DHCP server. On a shared
> network a foreign DHCP server (for example a corporate one) can win the
> boot-time race and hand the target a lease with no route back to `ze.server`;
> the installer then probes an unreachable server until `ze.wait` expires and
> stops with an error, and the disk is never written. The initrd now
> re-validates the kernel lease and recovers when a reachable interface exists
> (see [Kernel Command Line](#kernel-command-line)), but a second DHCP server on
> the same L2 segment is unsupported and can still break provisioning.

### How It Works

1. The operator runs `sudo ./bin/ze-host install remote` on a Linux provisioning
   host connected to the provisioning network.
2. Ze generates a config enabling DHCP (with PXE extensions), TFTP, and
   an HTTP image server, then forks itself (`ze -`) with the config piped
   to stdin.
3. A target machine PXE-boots: DHCP assigns an IP and directs it to the
   TFTP bootloader, which chain-loads the installer kernel and initrd
   via HTTP.
4. The installer checks what the disk holds, writes the gokrazy image to it and
   reboots.
5. The target boots into ze in bootstrap mode: discovers all interfaces,
   enables DHCP client on each ethernet NIC, and starts SSH for operator
   access.

### Quick Start

This example assumes that the kernel and initrd are in `build/pxe/boot/`.
Supply the [iPXE boot files](#ipxe-boot-files) in `./ipxe-boot`.
<!-- source: internal/plugins/provision/staging.go -- stageArtifacts, validateStaging -->

```bash
sudo ./bin/ze-host install remote \
  --interface eth0 \
  --network 192.168.1.0/24 \
  --image /path/to/gokrazy.img \
  --ipxe-dir ./ipxe-boot \
  --ssh-username admin \
  --ssh-password-stdin
```
<!-- source: internal/plugins/provision/main.go -- parseFlags, Run -->

Enter the [bootstrap password](#ssh-credentials) at the prompt. Ze then starts three servers on `eth0`, the Linux name of the card on the provisioning host.
<!-- source: internal/plugins/provision/main.go -- Run, generateConfig -->

| Protocol | Port | Purpose |
|----------|------|---------|
| DHCP | 67/udp | IP assignment with PXE options (bootfile, next-server) |
| TFTP | 69/udp | Bootloader delivery (iPXE for BIOS/UEFI) |
| HTTP | 80/tcp | Disk image and boot file serving |

The server IP is resolved from the interface's first IPv4 address.
If the interface has no IPv4 address, the address from `--network` is
added via netlink and removed on exit (if `--network` is a network
address like `192.168.1.0/24`, the first host `192.168.1.1` is used).
Use `--address` to override.

### Flags

| Flag | Required | Default | Description |
|------|----------|---------|-------------|
| `--interface` | Yes | | Network interface to bind all servers |
| `--network` | Yes | | Provisioning subnet CIDR (/8 to /30) |
| `--image` | Yes | | Path to gokrazy disk image file |
| `--ssh-username` | Yes | | Admin username for the installed target |
| `--ssh-password-stdin` | Yes | | Read the bootstrap password from standard input. The flag takes no value. |
| `--address` | No | First IPv4 on interface (or from `--network` if none) | Server IP override |
| `--kernel` | No | | Path to installer kernel (copied to boot directory) |
| `--initrd` | No | | Path to installer initrd (copied to boot directory) |
| `--ipxe-dir` | No | See [iPXE boot files](#ipxe-boot-files) | Source directory for missing `ipxe.pxe` and `ipxe.efi` files |
| `--reformat` | No | `refuse` | Answer when the target disk holds other data or an unusable `/perm`: `accept` erases it, `refuse` stops, `ask` prompts on the target's console |
| `--pxe-dir` | No | `build/pxe` | PXE serve root: boot files under `<dir>/boot`, TFTP under `<dir>/tftp` |
<!-- source: internal/plugins/provision/main.go -- parseFlags, validateFlags, Run -->

### DHCP Pool

The DHCP pool range scales with the subnet size. The server IP is
excluded from the pool. Examples:

| Network | Server | Pool Start | Pool Stop |
|---------|--------|------------|-----------|
| 10.0.0.0/24 | 10.0.0.1 | 10.0.0.2 | 10.0.0.254 |
| 192.168.1.0/28 | 192.168.1.1 | 192.168.1.2 | 192.168.1.14 |
| 10.1.1.0/30 | 10.1.1.1 | 10.1.1.2 | 10.1.1.2 |

### PXE Boot

The DHCP server detects PXE clients via option 60 (`PXEClient:`) and
reads option 93 (client architecture) to select the bootfile:
<!-- source: internal/plugins/dhcpserver/handler.go -- appendPXEOptions -->

| Architecture | Bootfile |
|-------------|----------|
| UEFI x64 (type 7) | `ipxe.efi` |
| Everything else, including BIOS (type 0) and UEFI types 6 and 9 | `ipxe.pxe` |

When the PXE client is iPXE (detected via option 77 user-class prefix "iPXE")
and `boot-script-url` is configured, the DHCP server sends the HTTP boot script
URL as the bootfile instead of the TFTP binary. This two-stage chainload
(firmware -> iPXE via TFTP -> boot.ipxe via HTTP) eliminates the need for
custom-embedded iPXE builds.
<!-- source: internal/plugins/dhcpserver/handler.go -- isIPXE -->

Both `service tftp-server` and `service image-server` accept `allow-from` and
`deny-from` from `policy:source-access` to restrict which provisioning clients
may fetch boot files or disk images (refused TFTP clients receive TFTP `ERROR 2`,
refused HTTP image-server connections close at `Accept`; counted in
`ze_tftp_server_source_refused_total` and
`ze_image_server_source_refused_total`). See
[Service source access lists](../source-access-lists/index.md).
<!-- source: internal/plugins/tftpserver/yang/ze-tftp-server-conf.yang -- uses policy:source-access -->
<!-- source: internal/plugins/imageserver/yang/ze-image-server-conf.yang -- uses policy:source-access -->

The image server generates `boot.ipxe` dynamically at `/install/boot/boot.ipxe`
with the correct `ze.server`, `ze.image` (lexicographically last `.img` file),
`ze.reformat` (`accept`, `refuse`, or `ask`; default `refuse` via
`service image-server reformat`), and `ze.port` (when not 80). A static
`boot.ipxe` file in the boot directory takes precedence over dynamic generation
for operator customization; omitting `ze.reformat` reads as `refuse`.
<!-- source: internal/plugins/imageserver/handler.go -- serveBootIPXE -->
<!-- source: internal/plugins/imageserver/yang/ze-image-server-conf.yang -- leaf reformat -->

### iPXE boot files

Supply both `ipxe.pxe` for BIOS and `ipxe.efi` for UEFI. The files in
`third_party/ipxe/` are text placeholders. To build both files for x86
from the Ze checkout, start in the repository root.
<!-- source: third_party/ipxe/README.md -- Building from Source -->

```bash
git clone https://github.com/ipxe/ipxe.git
make -C ipxe/src bin/ipxe.pxe bin-x86_64-efi/ipxe.efi
mkdir -p ipxe-boot
cp ipxe/src/bin/ipxe.pxe ipxe/src/bin-x86_64-efi/ipxe.efi ipxe-boot/
```
<!-- source: internal/plugins/provision/staging.go -- ipxeBuild -->

Use `--ipxe-dir ./ipxe-boot` to supply the files. If you omit this option,
Ze looks for `third_party/ipxe/` one level above the directory that contains
the executable. Ze does not download boot files.
<!-- source: internal/plugins/provision/staging.go -- locateIPXEDir, stageArtifacts -->

By default, Ze serves iPXE from `build/pxe/tftp/` and the kernel and initrd
from `build/pxe/boot/`. These paths start at the working directory.
Use `--pxe-dir` to change the root of both directories.
<!-- source: internal/plugins/provision/staging.go -- pxeDirs, defaultPXEDir -->

**Files already in the TFTP directory take precedence.** If Ze reports a
placeholder there, replace that file or choose a new `--pxe-dir`.
Changing `--ipxe-dir` alone leaves the placeholder in place. A symbolic
link in the TFTP directory must point to a file inside that directory.
<!-- source: internal/plugins/provision/staging.go -- stageArtifacts, validateStagedIPXE -->

Ze checks the size and format of both files before it starts the servers.
Only a boot on the target confirms that its firmware accepts the files.
<!-- source: internal/plugins/provision/staging.go -- validateStaging, validateIPXEBinary -->

### SSH Credentials

The password applies when the installer downloads the bootstrap database.
If the target already has a live store or the image contains a seed database,
the installer keeps those credentials. The command still requires a password
for the bootstrap database that it serves.
<!-- source: internal/install/disk/system.go -- injectDB, bakedSeedPresent -->
<!-- source: internal/plugins/provision/main.go -- validateFlags, Run -->

Use `--ssh-password-stdin` without a value. At a terminal, Ze prompts
for the target password and hides the input. For automation, pipe one line
from a secret manager or redirect a protected file into the command.
Keep that file outside the image, boot and TFTP directories.
<!-- source: internal/plugins/provision/password.go -- readPasswordLine -->
<!-- source: internal/plugins/provision/main.go -- generateConfig -->

Use 1 to 72 bytes without a NUL byte. Ze preserves spaces and reads only
the first line. The line can end with LF, CRLF or the end of the file.
<!-- source: internal/plugins/provision/password.go -- readPassword, readPasswordLine -->

Ze refuses the old `--ssh-password` option. It passes only the bcrypt hash
of the password to the server through a pipe. The installation database
uses that hash for SSH and the local administrator.
<!-- source: internal/plugins/provision/main.go -- parseFlags, Run, generateConfig, forkAndServe -->
<!-- source: internal/plugins/provision/password.go -- hashPassword -->
<!-- source: internal/plugins/imageserver/handler.go -- buildZefsDB -->

### Generated Config

`./bin/ze-host install remote` generates a standard ze config in brace format and
pipes it to a child `ze` process. The generated config enables three
plugins:

- **dhcpserver** with PXE options, a shared-network, and the computed pool
- **tftpserver** bound to the provisioning interface
- **imageserver** bound to the provisioning interface with SSH credentials

The same provisioning setup can be achieved by writing the config
manually and running `ze start <config-file>`.

Each of the three services must name the interfaces it listens on when it is
enabled. Name one interface, or repeat `listen-interface` for each network. This
image server serves two install networks. Declare both interfaces under `interface`:

```ze
service {
    image-server {
        enabled true
        listen-interface install-a
        listen-interface install-b
        image-directory /srv/images
    }
}
```

The image server answers without a login and can serve a password hash, so it
never listens on an interface you did not name. An `allow-from` list does not
replace `listen-interface`.

If an enabled image server names no interface, `ze config validate`, a commit
and a reload refuse the configuration. `ze start` still starts Ze, but leaves
the image server stopped. The log and `ze doctor` then give the command to run,
with the name of the interface to serve:

```ze
set service image-server listen-interface install-a
```

`ze doctor` also warns, under `doctor-image-listen`, about a named interface
that does not exist or has no IPv4 address.

You can tie an interface name to one card with `os-name` or `mac match`. When
that names no present card, or several, the image server does not serve the
interface and never uses another card in its place. If this happens when Ze
starts, the other interfaces are served, and the log and `ze doctor` give the
fix. Correct the interface, then restart Ze. A reload that changes the image
server is refused until the interface is correct.
<!-- source: internal/component/iface/listen_device.go -- ListenDevice -->
<!-- source: internal/plugins/imageserver/register.go -- resolveInterfaceIPv4, bindImage -->
<!-- source: internal/plugins/imageserver/listen_interface.go -- validateImageServerTree, errNoListenInterface -->
<!-- source: internal/component/doctor/checks_listener_image.go -- imageListeners -->

### Watching Provisioning Activity

`./bin/ze-host install remote` runs the install servers at `info` log level by default, so the
terminal shows the live boot sequence with no extra flags:

- **dhcpserver** logs each lease: `dhcpserver: lease request=DISCOVER reply=OFFER mac=… ip=… bootfile=…`
- **tftpserver** logs each bootloader fetch: `tftpserver: read request file=ipxe.efi client=…`
- **imageserver** logs each HTTP request (`boot.ipxe`, `vmlinuz`, `initrd.img.gz`, the
  disk image, `database.zefs`) and, at startup, the image it will serve with its build
  identity: `imageserver: image to install image=ze-<ts>.img built=<ts> ze-version=… sha256=…`

Set `ze.log` to change verbosity (`ze.log=debug`, `ze.log=warn`); an explicit `ze.log`
or per-subsystem `ze.log.{dhcpserver,tftpserver,imageserver}` overrides the info default.
<!-- source: internal/plugins/provision/main.go -- withInstallLogDefaults -->

If you see the iPXE downloads (`boot.ipxe`, `vmlinuz`, `initrd.img.gz`) but never an
`/install/image/<name>` request, the target booted the kernel but its initrd could not
reach the server to pull the image (commonly a foreign DHCP lease on a non-isolated
network) and the install did not complete.

### Confirming Which Image Is Installed

A PXE install that stops before the image download, or that refuses the disk, writes
nothing, so the target reboots into whatever was on it before (for example a previous ISO install) and can look unchanged. To confirm the
build actually running, `./bin/ze-host appliance build` bakes a manifest into the image at
`/perm/ze/build.json`, which `ze version` reports:

```
ze 26.25.31 (built …)
  …
  image:    ze-20260617-160000.img (built 20260617-160000)
  appliance: prod
```

The baked manifest omits the image checksum (it would be self-referential, since
baking changes the image); the full `sha256` is in the external `build.json` next
to the image and in the provisioning server's `imageserver: image to install` log.
Compare the `image:`/`built` line on the target with that server log line to verify
the latest image installed.
<!-- source: internal/core/version/version.go -- Extended, ReadManifestFile -->
<!-- source: internal/appliance/cmd_build.go -- injectZeFS baked manifest -->

### Requirements

- An **isolated** provisioning network: no second DHCP server on the L2
  segment, or a foreign lease can leave the target with no route to `ze.server`
- Root privileges (DHCP, TFTP, and HTTP bind to privileged ports;
  interface auto-configuration uses netlink sockets)
- Disk image at the path specified by `--image`
- Installer kernel and initrd: pass `--kernel` and `--initrd` on first run,
  or pre-stage files in `build/pxe/boot/`
- Both [iPXE boot files](#ipxe-boot-files) in the TFTP directory or a
  source directory selected with `--ipxe-dir`
<!-- source: internal/plugins/provision/staging.go -- stageArtifacts, validateStaging -->

### Shutdown

SIGTERM or SIGINT sent to `./bin/ze-host install remote` is forwarded to the child
ze process. The child shuts down cleanly (closes listeners, drains
connections). Closing the parent also sends EOF on the stdin pipe,
which ze treats as a shutdown signal.

## Bootstrap Mode

When Ze starts with a live store but no config file and no template, it enters
bootstrap mode automatically. A PXE credential-only seed reaches this state
after the first boot imports it into `/perm/ze/database/`.

### What Happens

1. Ze detects no config in the store (no `file/active/ze.conf`, no `file/template/ze.conf`).
2. Interface discovery enumerates all OS network interfaces.
3. A minimal config is generated: DHCP client enabled on every ethernet
   interface, SSH server enabled.
4. Ze starts with this config. DHCP clients acquire addresses, SSH becomes
   reachable.

### Operator Workflow

1. SSH into the device using the credentials pre-provisioned by `./bin/ze-host install remote`.
2. Configure ze via the CLI (`ze config edit`, then commit).
3. The committed config replaces the bootstrap config. On the next restart,
   ze starts in normal mode.

### Constraints

- Only ethernet interfaces get DHCP. Bridge, veth, dummy, loopback,
  wireguard, and xfrm interfaces are skipped.
- SSH credentials come from the live tree, imported from the seed installed
  by the initrd.
- Bootstrap mode is only intended for trusted/provisioning networks.
  SSH is enabled on all interfaces.
- If no ethernet interfaces are found (or the kernel backend is not
  available), bootstrap mode does not activate and ze falls through to
  the next startup path (error; use `--web-only` for standalone web UI).

### Limitations

- Single image: all targets receive the same gokrazy image
- No per-MAC image selection (future)
- No post-install hooks (future)
- Assumes an isolated provisioning network (no proxy DHCP)

## Installer Initrd

The installer initrd is a minimal Linux image that performs the actual
disk write on target hardware. It is the final step in the PXE chain:
the bootloader fetches the kernel and initrd via HTTP, the kernel boots,
and the initrd's init script installs ze.

### What It Does

1. Parses `ze.source`, `ze.server`, `ze.port`, `ze.image`, `ze.target`,
   `ze.media-id`, and `ze.reformat` from the kernel command line (refusing any
   value other than `accept`, `refuse`, or `ask` before choosing a disk)
2. Judges the chosen target disk before any write:
   - **Finished Ze install with usable `/perm`:** keeps partition 4 untouched
     (never mounts, grows, or writes it) and updates only boot, both root slots,
     and the re-targeted first 440 bytes of MBR boot code. If a power cut tore
     the primary GPT header beside a valid backup, it repairs the primary table
     from the backup first and then updates in place. It asks before a repair
     that would lose a partition. See
     [What an Appliance Install Erases](#what-an-appliance-install-erases).
   - **Blank disk, only the boot partition an uninstall left, or a first
     install that did not finish:** writes the whole image without asking. Blank
     means no partition table and zeros in the first and last 16 MiB. The other
     two follow `ze.reformat` when the disk also names another system, or when
     either end of it holds data that a stopped install does not leave.
   - **Unusable `/perm`, or any other data on the disk:** prints what it found
     and follows `ze.reformat`: `refuse`
     (default on PXE/kernel lines) writes nothing and prints the fix command;
     `ask` (default on ISO) prompts `[y/N]` only when an interactive TTY is
     attached and refuses immediately without hanging when non-interactive;
     `accept` announces the erase and writes the whole image.
   - **ONIE or unreadable disk:** refuses under every answer (`accept`
     included) before writing a single byte over `ONIE-BOOT`, `-DIAG`,
     unreadable non-ext MSDOS partitions, unreadable GPTs, or failed reads.
     The message says what to do instead.

   The installer writes the image to the disk it judged. It keeps that disk open
   from the judgment to the last write, so a disk that takes the same device
   name in between is not written.
3. In HTTP mode, downloads the gokrazy disk image from
   `http://<server>:<port>/install/image/<name>`
4. In ISO mode, mounts local ISO media read-only and selects the embedded
   compressed image
5. On a whole-image write (blank disk, lone boot partition, or accepted
   reformat), holds the persistent superblock sector behind an in-progress mark
   until EOF and SHA-256 verification, then extends partition 4 to fill the disk.
6. After a whole-image write in HTTP mode only, re-reads the partition table
   and mounts partition 4 (ext4, `/perm`). It preserves an existing `database/`
   tree or non-empty `database.zefs`; otherwise it downloads the bootstrap seed
   to `/perm/ze/database.zefs`. In-place updates skip this step entirely.
7. In HTTP mode, reboots. In ISO mode, powers off so the operator can remove
   the installer media before the next boot (ISO updates also finish through
   sync and partition-table reread).
<!-- source: internal/install/disk/judge.go -- judgeDisk, writeWholeImageFromStream, updateFromStream -->
<!-- source: internal/install/disk/content.go -- judgeDiskWithoutGPT, resolveOtherData -->
<!-- source: internal/install/disk/run.go -- runHTTP, runISO -->

### Building the Initrd

Prerequisites: the Go toolchain only. The initrd is built in pure Go, so no
`busybox`, `cpio`, or `gzip` host tools are required.

```bash
./bin/ze-host appliance initrd
```

This cross-compiles `cmd/ze-installer` for the target architecture and packs the
single static binary into `build/initrd/initrd.img.gz` (the `/init` entry of a
pure-Go newc cpio written through `compress/gzip`). Copy it
alongside a Linux kernel to the boot directory served by the image
server (`build/pxe/boot/`).

### Kernel Command Line

The bootloader sets these parameters:

| Parameter | Required | Default | Purpose |
|-----------|----------|---------|---------|
| `ze.source` | No | `http` | Source mode: `http` for PXE or `iso` for local ISO media |
| `ze.server` | HTTP only | | IPv4 address of the ze-install server |
| `ze.port` | No | `80` | TCP port of the install HTTP server (1-65535) |
| `ze.image` | No | `ze.img` | Name of the disk image to install |
| `ze.target` | No | | Explicit whole-disk target such as `/dev/vda` |
| `ze.wait` | No | `30` | Max server probe attempts before giving up (0 = skip probe) |
| `ze.media-id` | ISO only | | Builder-generated 32-hex token that identifies the booted installer ISO |
| `ze.reformat` | No | `refuse` (PXE/kernel), `ask` (ISO) | Whether the installer may erase a disk that holds other data, or a `/perm` that cannot be used: `accept`, `refuse`, or `ask` (`ask` prompts `[y/N]` only on an interactive TTY and refuses without hanging otherwise) |
| `ip=dhcp` | HTTP only | | Kernel-level network configuration (with userspace fallback) |

Examples (one option with the same spelling on every disk):

```text
ze.reformat=refuse   # unattended safe default: write nothing over existing data
ze.reformat=accept   # erase other data or an unusable /perm, after naming it
ze.reformat=ask      # ISO default: prompt [y/N] on TTY before erasing, refuse if non-TTY
```

Every value keeps a usable `/perm` and installs to a blank disk.
<!-- source: internal/core/installarg/installarg.go -- Param, Mode, DefaultKernel, DefaultPXE, DefaultISO, Parse -->

`ze.port` exists for install servers that cannot bind the privileged port 80
(for example an unprivileged HTTP server, or a QEMU test harness that serves on
an ephemeral port). ISO mode does not use `ze.server`, `ze.port`, or `ip=dhcp`.

On some hardware (e.g. Intel I226-V) the kernel `ip=dhcp` autoconfiguration
races against NIC carrier detection and times out before the link comes up; on a
non-isolated network it can also win a lease from a foreign DHCP server (for
example a corporate one) whose default route cannot reach `ze.server`. The initrd
guards against both. It trusts the kernel-provided default route only when
`ze.server` actually answers an HTTP probe; if there is no default route, or the
route present cannot reach the server, it brings up all non-loopback interfaces,
waits up to 10 seconds for carrier, and runs an in-process DHCP client
(`nclient4`) on each interface,
verifying the server is reachable before accepting the lease. Interfaces that
obtain a lease but cannot route to `ze.server:ze.port` are flushed and skipped.
If no interface produces a working route, the installer drops to the recovery console.
(A foreign DHCP server on a shared segment can still defeat this if it also wins
the per-interface lease race, which is why the provisioning network must be
isolated.) Even after the network is configured, the install server may not be
reachable yet (switch STP port transitions can block traffic for 30-50 seconds
after a reboot). The initrd probes the server with a 2-second timeout, retrying
up to 30 times. Each probe distinguishes "TCP unreachable" from "HTTP error
response" so a server that returns 404 is still considered reachable. Interface
state and routing tables are logged every 10 attempts for diagnostics.
<!-- source: internal/install/disk/network.go -- ensureNetwork -->

The installer fans its progress and `FATAL` lines to every console listed in
`/sys/class/tty/console/active`, not just the single `/dev/console` the kernel
marks preferred. On a headless box the preferred console can be a dead VGA tty
while kernel messages still reach the serial line, which would otherwise hide all
installer output. The generated `boot.ipxe` also selects the console set per
client architecture via iPXE's `${buildarch}`: x86 clients get `console=tty0
console=ttyS0`, while arm64 also keeps `console=ttyAMA0` (the ARM PL011 UART,
which never registers on x86 and can dead-end `/dev/console` if left on an x86
cmdline).
<!-- source: internal/install/disk/console_linux.go -- setupConsoles; internal/plugins/imageserver/handler.go -- serveBootIPXE -->
Existing `./bin/ze-host install remote` deployments need no `ze.source` change because the
default source is `http`.
<!-- source: internal/install/disk/cmdline.go -- parseCmdline -->

The installer selects a non-removable block device via sysfs. Virtual devices
(loop, ram, dm, zram, md), optical drives (sr), floppies (fd), and firmware/CFI
flash (`mtdblock`, the QEMU `virt` machine's pflash) are skipped.

The installer refuses to choose implicitly when more than one fixed candidate
remains, in both HTTP and ISO mode, and names the candidates it found. ISO mode
also excludes the ISO source media before it counts them. Use
`ze.target=/dev/vda` to name an explicit whole disk.

Supported target disk forms include `/dev/sda` (SATA/SCSI), `/dev/vda`
(virtio-blk, used by QEMU/KVM), `/dev/nvme0n1` (NVMe), and `/dev/mmcblk0`
(eMMC).
<!-- source: internal/install/disk/detect.go -- findTargetDisk -->
### Error Handling

If the installer encounters an error (missing server IP, no disk found,
download failure), it does not silently reboot. It opens a Go recovery console
on every active console (preferring a serial console, since headless installs
are driven over serial) so the operator can diagnose network or hardware issues.
The recovery console is a fixed menu (retry network, diagnostics, reboot, power
off), not a shell. Its policy has three branches: with `ze.rescue-auth` set the
console is gated on a rescue token; with no credential on ISO media it opens
ungated (the operator is physically present); with no credential on a network
install it prints the error, waits ~30 seconds, and reboots, so an unattended
box never hangs waiting for a credential nobody can supply.
<!-- source: internal/install/disk/rescue_linux.go -- fatalInitrd, rescueOnConsoles -->

`./bin/ze-host install remote` mints the rescue token, prints it once, and writes only
its salted argon2id digest into the generated config as `rescue-auth`. The image
server puts that digest on the installer kernel cmdline as `ze.rescue-auth`, and
the installer derives the typed token under the same salt to compare. Record the
token when provisioning: it is not recoverable afterwards, and without it a
failed network install does not open the recovery menu.

The credential is deliberately a dedicated token rather than the admin password.
The iPXE script carrying it is served unauthenticated over plain HTTP on the
provisioning network, so the digest is a public value; committing it to the
admin password would put that password within reach of anyone on that network.

Verifying a typed token costs **64 MiB of RAM** for the duration of the
derivation (measured: 67,120,208 bytes, the configured argon2id arena plus
scratch). The installer initrd must have that much free at the rescue prompt,
which is worth knowing because that prompt appears on a machine that has just
failed to install. A malformed `ze.rescue-auth` is never gated on: the installer
reboots instead, so a typo in the credential can neither open the menu without
authentication nor strand an unattended box at a prompt nobody can answer.
<!-- source: internal/core/rescueauth/rescueauth.go -- argonMemory, digestOf -->
<!-- source: internal/install/disk/rescue_linux.go -- selectFatalBranch -->
<!-- source: internal/core/rescueauth/rescueauth.go -- Value, Check, NewValue -->
<!-- source: internal/plugins/imageserver/handler.go -- serveBootIPXE, rescueAuth -->

### Running Tests

The installer logic has Go unit tests alongside each source file in
`internal/install/disk` (cmdline parsing, disk detection, the netlink address lease
apply, the stall-timeout download, the partition-node wait, and the recovery
console / fatal policy):

```bash
CGO_ENABLED=0 go test ./internal/install/disk/...
```

End-to-end boot and install are covered by the QEMU evidence harness, which
boots the real Go initrd:

```bash
./le test qemu installer       # HTTP PXE install
./le test qemu installer-iso   # ISO install
```

### No External Binaries

The initrd contains exactly one file: the `cmd/ze-installer` Go binary as
`/init` (PID 1). There is no busybox and no shell. Every operation the old shell
init shelled out to (mount, DHCP, HTTP download, link/address/route, reboot) is
an in-process `golang.org/x/sys/unix` syscall or a vendored library call, so
there is no applet that can be `not found` at install time. See
`ai/rules/platform-linux.md`.

## Installer Kernel

The initrd carries **no kernel modules**, so the kernel it boots alongside must
have NIC drivers, disk drivers, ext4, devtmpfs, initramfs and `ip=dhcp`
autoconfiguration all built in (`=y`). Stock distro/cloud kernels ship these as
modules and cannot boot the initrd. `ze` deliberately ships no installer kernel:
the right kernel is site-specific.

`deploy/kernel/installer/` builds a reference kernel with two profiles:

| Profile | File | Added driver requests | Use case |
|---------|------|---------|----------|
| `qemu` (default) | `qemu.config` | virtio NIC + block + SCSI | QEMU installer tests |
| `hardware` | `hardware.config` | virtio + EFI + framebuffer + Intel/Realtek/Broadcom/Mellanox NICs + AHCI + NVMe | Bare metal PXE/ISO install |

Both profiles merge onto a shared base (`kernel.config`) that provides IP
autoconfiguration, SCSI, ext4, initramfs, devtmpfs and serial console. The build
starts with Linux `defconfig`, so this table does not enumerate every driver in
the result. These installer profiles do not select a smaller runtime kernel.
<!-- source: internal/appliance/kernelbuilder/worker.go -- RunWorker -->
<!-- source: internal/appliance/cmd_kernel.go -- runKernel -->

```bash
./bin/ze-host appliance kernel prod
./bin/ze-host appliance kernel --profile hardware --arch amd64
./bin/ze-host appliance kernel --builder qemu --arch arm64 prod
```

Set `image.kernel-profile` to `"hardware"` in `appliance.json` so
`./bin/ze-host appliance kernel <name>` picks it up automatically. The CLI selects Docker
first, then the shared QEMU backend, unless `--builder` forces one path.

`./bin/ze-host appliance kernel` resolves the open profile registry in Go and passes the
fragments to `internal/appliance/kernelbuilder`. The worker merges and checks
the config, then rejects any required symbol that is not built in. Docker and
QEMU are native backends of the same Go driver. Output is cached by target,
architecture, profile, config, and kernel version.

A kernel is built only on a host of its own architecture: an arm64 kernel on an
arm64 machine (a Mac), an amd64 kernel on an amd64 machine. A request for the
other architecture is refused before any backend starts, naming the host's
architecture and where to build it, because a build under CPU emulation runs
for hours and fails late. For the same reason the QEMU backend runs only under
a hardware accelerator, `hvf` on macOS or `kvm` on Linux, and refuses rather
than fall back to the `tcg` emulator. When QEMU itself is missing or fails to
start, the error says so and shows QEMU's own message; install or repair QEMU,
then check that `qemu-system-<arch> -accel help` lists `hvf` or `kvm`. That
listing shows what QEMU was built with, not what this host can use, so the
build also checks the host: on Linux, `/dev/kvm` must open for your user
(when the refusal is a permission error, `sudo usermod -aG kvm $USER`, then
log in again; any other error points at the kernel log); on macOS,
`sysctl kern.hv_support` must print `1`. Each of these questions is bounded at
fifteen seconds, so a hung QEMU or Docker daemon is reported, not waited on.
`ze doctor` reports the same condition.

<!-- source: internal/appliance/kernelbuilder/driver.go -- validateRequest, hostGOARCH -->
<!-- source: internal/appliance/kernelbuilder/qemu.go -- hardwareAccelerator, probeKVM, probeHVF, availableAccelerators -->
<!-- source: internal/appliance/kernelreg.go -- resolveKernelProfile -->
<!-- source: internal/appliance/kernelreq.go -- enforceKernelRequirements -->
<!-- source: internal/appliance/kernelbuilder/driver.go -- Build -->
<!-- source: internal/appliance/kernelbuilder/worker.go -- RunWorker -->
<!-- source: internal/appliance/kernelbuilder/qemu.go -- runQEMU -->

## End-to-End QEMU Verification

`./le test qemu installer` builds the initrd and an appliance image, boots the
installer against a blank virtio disk, and transfers the image over HTTP. It
then boots the installed disk and authenticates over SSH. The storage proof
also checks the logged first-boot import, the live tree's seed key values, and
the retired seed. An incomplete staging tree is planted before boot to exercise
restart with an interrupted import.

```bash
ZE_INSTALL_KERNEL=$PWD/build/kernel/Image ./le --name storage-proof test qemu installer
```

`./le test qemu installer-iso` exercises the ISO transport. It creates an ISO
through `./bin/ze-host appliance iso`, boots it, verifies the embedded image is written
without the PXE-only branch, checks safe poweroff and the GPT layout, then logs
in with the embedded ZeFS credentials.
<!-- source: internal/le/test/qemu/actions.go -- Actions -->

```bash
ZE_INSTALL_KERNEL=$PWD/build/kernel/Image ./le test qemu installer-iso
```

The ISO evidence self-skips with `INSTALL-ISO-QEMU: SKIP` when QEMU, a suitable
installer kernel, UEFI firmware, `grub-mkstandalone`/`grub2-mkstandalone`,
`xorriso`, or image-build tooling is unavailable.
<!-- source: internal/le/test/qemu/actions.go -- Answer -->

The test self-skips (does not fail) when `ZE_INSTALL_KERNEL` is unset or a
container runtime / `qemu-system-*` is unavailable, because there is no safe
default installer kernel.

### Environment Knobs

| Variable | Default | Purpose |
|----------|---------|---------|
| `ZE_INSTALL_KERNEL` | none; self-skips | Path to the installer kernel `Image`/`vmlinuz` |
| `ZE_INSTALL_ARCH` | host arch, for every installer kind | Target architecture for QEMU installer evidence and generated appliance config (`arm64`/`amd64`) |
| `ZE_INSTALL_BOOT_TIMEOUT` | `300` | Seconds to wait for the installer to write the disk |
| `ZE_INSTALL_IMAGE_SIZE` | appliance default (2 GiB) | Override image `size-bytes` (must stay large enough for the gokrazy A/B layout) |
| `ZE_INSTALL_SSH_USER` / `ZE_INSTALL_SSH_PASS` | `admin` / `secret` | Power-user credentials provisioned into the image and used for the AC login |
| `ZE_INSTALL_NIC` | `virtio-net-pci` | QEMU NIC model for the installer boot |
| `ZE_INSTALL_KEEP` | unset | Keep the work directory (image, written disk, serial logs) for inspection |
| `ZE_INSTALL_IMAGE` / `ZE_INSTALL_ZEFS` | unset | Reuse a fresh prebuilt image and its matching seed blob instead of building them |

### QEMU Networking Note

The test points the guest at the slirp gateway (`ze.server=10.0.2.2
ze.port=<ephemeral>`) rather than a `guestfwd` forward. A `guestfwd` services
only the first guest connection, which stalls the installer's second and third
downloads (image, zefs); the gateway handles the sequential connections the
installer makes. This is only a test-harness concern; real PXE installs use a
real network and `./bin/ze-host install remote` on port 80.


## Related tasks

- [Network installation](https://ze-software.net/release/master/guides/ze-install/#remote-provisioning-pxe) — Provision a machine with PXE.
- [Boot an appliance](https://ze-software.net/release/master/guides/appliance/) — Prepare a disk image or installer.


## Feature overview

- [ISO and PXE Install](https://ze-software.net/release/master/features/#feature-iso-pxe-install) — Provision a bare-metal router from installation media or the network.


## Implementation evidence

- [Installation](https://ze-software.net/release/master/reference/feature-status/#feature-installation) — This status and test coverage apply to the whole feature.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
