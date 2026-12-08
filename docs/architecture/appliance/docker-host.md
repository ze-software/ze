# The docker-host image

Ze's lab Docker host is a gokrazy image built from Ze's runtime kernel and a
second instance, `deploy/appliance/docker-host`. It boots as a Lima/Colima guest on
macOS (the `ze` Colima profile) and as the QEMU `docker-lab` guest, so every lab
Docker daemon runs on Ze's kernel and Ze's system (owner decision in
`ai/META-DECISIONS.md`). This page describes what is built; the design was
spec-ze-image-docker-host, closed on 2026-10-22, whose record is in git history.

## The instance

`deploy/appliance/docker-host/config.json` packs one Ze program, `cmd/ze-docker-host`,
plus gokrazy's `randomd` and `dhcp`. It bakes no `/etc/machine-id`: the program
generates one per disk on the first boot. `Update.NoPassword` is set, so
gokrazy's web server listens only on its unix socket
(`/run/gokrazy-http.sock`, gokrazy `listeners.go` `updateListeners`) and never
on TCP port 80: Lima forwards every TCP port a guest listens on to the Mac,
and the guest exposes nothing there but sshd (Lima's own channel) and,
through it, the Docker socket. The kernel command line names both
consoles, `hvc0` (vz, virtio console) and `ttyS0` (QEMU), so either boot logs.
The third-party binaries (busybox, a static musl OpenSSH built without OpenSSL,
a static musl sudo, legacy iptables, iproute2's `ip`, nftables' `nft`, libcap's
`setcap` and `getcap`, and Docker's static release) reach
the image as the extra files tar
`extrafiles_<arch>.tar`, under `/usr/lib/ze-docker-host/`. The tar is assembled
at build time and never committed.

<!-- source: cmd/ze-docker-host/main.go -- main -->

The image includes an empty `/workspace` mountpoint because its root filesystem
is read-only. A root command can bind the shared checkout there before running
`le test qemu all`.
<!-- source: internal/le/setup/docker/host/extrafiles.go -- extraFileDirs -->
<!-- test: internal/le/setup/docker/host/extrafiles_workspace_test.go -- TestExtraFilesCarriesTheFunctionalWorkspace -->

## What the program does at boot

`ze-docker-host` does cloud-init's part of the Lima guest contract in Go, then
runs Lima's own `boot.sh` unchanged under busybox `sh`. Its first console line
is `ze-docker-host: kernel ` followed by `/proc/version`, because under vz the
serial log (`serialv.log` in the Lima instance directory) starts about one
second into the boot, after the kernel printed its own banner. Then it:

1. mounts a 64 MB tmpfs over `/etc` and copies back what the squashfs held
   there (`hosts`, the `resolv.conf` and `localtime` symlinks, `ssl`): on a
   squashfs root gokrazy's `/etc` is read-only (its tmpfs `/etc` exists only
   for old FAT roots, `mount.go` `mountCompat`), and Lima and Colima write
   accounts, configs and unit files there;
2. covers `/mnt` and `/Users` with an empty tmpfs, because both are read-only
   squashfs directories and Lima's mount points live under them (`/mnt` holds
   the cidata and Rosetta mounts, `/Users` a macOS host's home; a Linux host's
   home lands under `/home`), mounts `binfmt_misc` on
   `/proc/sys/fs/binfmt_misc` (systemd does that on a distribution, nothing
   does on gokrazy, and Lima's `05-lima-mounts.sh` registers Rosetta through
   its `register` file: without it Colima warns "unable to enable rosetta"),
   then finds the disk whose ISO 9660 volume id is
   `cidata` (there is no udev, so no `/dev/disk/by-label`) and mounts it
   read-only at `/mnt/lima-cidata`, the path Lima's scripts read;
3. parses `lima.env`, `meta-data` and `user-data`, refusing a user, host name,
   home, key or mount point that would split a passwd or sudoers line or leave
   its directory;
4. keeps the machine id in `/perm/machine-id` and copies it to
   `/etc/machine-id`;
5. sets `/perm/home` to mode 0755 (gokrazy init creates it 0700, which kept
   sshd from reading `authorized_keys`), binds it on `/home`, and overlays a
   tmpfs on two read-only trees: `/usr/local`, where Lima installs its guest
   agent, and `/lib/modules`, where busybox `modprobe` writes its
   `modules.dep.bb` index on its first call. Without that index busybox's
   modprobe (modprobe-small) reads every module in the tree on each call, and
   Lima's `00-modprobe.sh` makes 21 calls: the boot took 101 s to the guest
   agent, 64 to 89 s of it in that script. With the index the first call
   reads the tree once (about 23 s on a cold page cache) and the other 20
   answer at once: 47 s to the guest agent. Busybox `ash` runs its own
   `modprobe` applet in-process whatever `/sbin` holds, so making the index
   writable is the fix rather than a different `modprobe` binary;
6. writes `passwd`, `group` (a `docker` group, gid 1000, holding the Lima
   user), `shadow` (every account locked), `sudoers` and
   `sudoers.d/90-lima-users`, and the user's `authorized_keys`;
7. sets the host name, mounts each `mounts` entry of `user-data` at its own
   path (the host's home over virtiofs, so a bind mount of a host path such
   as `./le setup docker kernel check` makes resolves in the guest, and
   Rosetta's share), and creates `/run/user/<uid>/systemd/private`, the file
   `boot.sh` waits for before it runs user provisioning scripts. The mount
   options cloud-init would hand to mount(8) are translated: `defaults`,
   `rw`, `auto`, `_netdev`, `comment=` and `x-` words are dropped, `ro` makes
   a read-only mount, and a `nofail` share that fails is reported on the
   console while the boot goes on; any other share failure stops the boot.
   The `/mnt` and `/Users` tmpfs are then remounted read-only. That seal is a
   guard: Colima's provisioning bind-mounts `/mnt/lima-colima-<profile>/docker`
   (and `containerd`, `cni`, `rancher`, `ramalama`) over `/var/lib` when that
   directory exists, and Lima's `05-lima-disks.sh` creates it before the data
   disk mount that fails on this image (no `sfdisk`, no `mkfs.ext4`). On a
   writable `/mnt` Docker's data then lands on the tmpfs and every pulled
   image is gone after `stop`; sealed, it stays on `/perm`;
8. covers `/bin`, `/sbin`, `/usr/bin` and `/usr/sbin` with a tmpfs holding
   links to busybox's applets in those directories (an applet listed
   elsewhere, such as `/linuxrc`, is skipped), sudo, sshd, ssh-keygen and
   the `systemctl` shim, plus `/bin/bash` as busybox `sh`. Full iproute2
   replaces busybox's `ip` alias; `nft`, `setcap` and `getcap` are also on
   `PATH` for the functional harness's namespace and firewall probes;
9. writes `sshd_config` (public keys only, no root login, stream-local
   forwarding for the Docker socket) and a persistent ed25519 host key;
10. starts the supervisor, sshd, and Lima's `boot.sh`, which writes
    `/run/lima-boot-done` itself.

A failure in steps 1 to 9 is printed on the console and the program exits
with status 125, which gokrazy's supervisor reads as "do not restart": the
sequence is half applied by then, and a restart would fail on an earlier step
(the cidata volume is already mounted) and bury the first error. A program
restarted after step 9 completed also exits with status 125, and prints that
the guest needs a reboot, naming both: `colima restart ze` for the Colima
profile, and a rerun of `./le test qemu docker-lab` for the QEMU guest. The
services the first run started outlive it, and a new supervisor that knows none
of them would start a second sshd on the bound port and a second dockerd on the
same data root. The program learns it already ran from a marker on the `/run`
tmpfs, which a reboot clears; a marker it cannot read is refused the same way.

<!-- source: internal/appliance/dockerhost/restart.go -- refuseRestart -->
<!-- source: internal/appliance/dockerhost/boot.go -- Boot, mountShareRoots, mountBinfmtMisc, mountShares, sealShareRoots, shareRequest -->
<!-- source: internal/appliance/dockerhost/etc.go -- mountWritableEtc -->
<!-- source: internal/appliance/dockerhost/applets.go -- appletLinks -->
<!-- source: internal/appliance/dockerhost/cidata.go -- ParseCidata -->
<!-- source: internal/appliance/dockerhost/accounts.go -- writeAccounts -->
<!-- source: internal/appliance/dockerhost/guest_linux.go -- RunGuest, installBinaries, prepareSSHD, FindCidata -->

## The systemctl shim

Lima's `lima-guestagent install-systemd` writes
`/etc/systemd/system/lima-guestagent.service` and runs `systemctl --system`
`daemon-reload`, `enable`, `try-restart` and `start`. `/usr/bin/systemctl` is a
link to `ze-docker-host`, which, started under that name, sends its argv to the
supervisor over `/run/ze-docker-host/systemctl.sock`. The supervisor reads a
unit's `ExecStart` and `Restart` when it starts it, expands `%t`, `%N`, `%n`
and `%%`, and refuses any other specifier or `ExecStart` prefix by name. It
answers `daemon-reload`, `enable`, `is-enabled`, `start`, `stop`, `restart`,
`try-restart`, `is-active` and `reload` with systemctl's exit statuses: 3 for a unit
that is not active, 4 when a caller other than root asks for a change (the
kernel's peer credentials decide, never the request), 5 for an unknown unit,
naming the units the guest knows. `reload` sends SIGHUP to the unit's main
process (Lima's `11-colorterm-environment.sh` reloads sshd after adding
`AcceptEnv`); a unit with no running process refuses with exit status 1. A service that exits is started again under
its `Restart=` policy, with a backoff from 1 to 30 seconds. `stop` sends
SIGTERM, then SIGKILL after the unit's grace: 30 seconds for `docker.service`,
which stops its containers first, and 10 seconds for every other unit. A stop
that lands during a restart backoff ends the service without starting the next
process.

<!-- source: internal/appliance/dockerhost/systemctl.go -- verbs, Serve, RunShim -->
<!-- source: internal/appliance/dockerhost/supervise.go -- Supervisor, service.supervise -->
<!-- source: internal/appliance/dockerhost/unitfile.go -- readUnitFile, expandSpecifiers -->

## Docker under the supervisor

The image carries Docker's official static release, unpacked under
`/usr/lib/ze-docker-host/docker/` and linked into `/usr/bin`, and a static
legacy `iptables` (`xtables-legacy-multi`, linked as `iptables`,
`ip6tables` and their `-save` and `-restore` forms). The supervisor knows two
units besides `sshd.service`, so Colima's `systemctl start docker.service`
and `restart containerd.service` work with no unit file:

| Unit | Command |
|------|---------|
| `containerd.service` | `containerd --config /etc/containerd/config.toml` |
| `docker.service` | `dockerd --host=unix:///var/run/docker.sock --group=docker --containerd=/run/containerd/containerd.sock`, plus `--host-gateway-ip=<ip>` when Colima's drop-in names one |

dockerd's argv is fixed. Colima's drop-in
`/etc/systemd/system/docker.service.d/docker.conf` says `-H fd://`, which
assumes systemd socket activation; the supervisor reads only
`--host-gateway-ip` from it, when the unit starts, and refuses a value that
is not an IP address. Every other daemon setting reaches dockerd through
`/etc/docker/daemon.json`, which dockerd reads itself. Both units restart
whenever they exit.

The firewall backend remains dockerd's default, iptables, and the runtime
kernel carries the legacy tables it uses. The image's `nft` is for functional
kernel probes: it accepts noninteractive text commands and uses bundled
mini-GMP, with no JSON or interactive-shell dependency. Its presence does
not select Docker's nftables backend.

The boot writes `/etc/containerd/config.toml` (`version = 2`, containerd's
defaults) when it is absent. Colima backs that file up with `sudo cp` before
it writes its own, and the copy needs a file to copy.

<!-- source: internal/appliance/dockerhost/docker.go -- DockerUnits, resolveDockerd, seedContainerdConfig -->

## The pin file

`deploy/appliance/docker-host/binaries.json` is the only home of the third-party
versions and sums: the builder container image (by digest), Docker's static
release per arch, and the source tarballs for OpenSSH, sudo, iptables,
iproute2, libcap, nftables and nftables' libmnl and libnftnl dependencies. le's
`setup docker host` area (`internal/le/setup/docker/host`) loads it with
`LoadPins`, which refuses an unknown key, a sum that is not 64 lowercase hex
digits, a download for an arch Ze does not build, and a builder not pinned by
digest. `Fetcher.Fetch` downloads into `~/.cache/ze/docker-host/downloads/`
and checks the sha256 on the download and again on every reuse of the cached
copy; a mismatch refuses naming the file, both sums and the pin file, and
leaves nothing in the cache. `ImageKey` digests the builder, the arch's Docker
pin, every source pin, the runtime kernel key and the guest source digest, so
the same inputs always give the same key and a change to any gives a new one.

<!-- source: internal/le/setup/docker/host/pins.go -- LoadPins, ImageKey -->
<!-- source: internal/le/setup/docker/host/fetch.go -- Fetcher.Fetch -->

## Building the image: `./le setup docker host build`

`./le setup docker host build [arch <amd64|arm64>] [size <GiB>] [pins <file>]`
writes the raw image to
`~/.cache/ze/docker-host/<arch>/<key>/docker-host.img` and prints its path. A new
image preserves older shared images, static binaries and staging directories.
A new key does not establish that an older image is unused. A running VM or
retained comparison can still need it.
<!-- source: internal/le/setup/docker/host/build.go -- builder.build -->

The key is `ImageKey` over the pins, the SHA-256 of the runtime kernel's
`vmlinuz` (never the cache entry's name: kernel builds are not reproducible, so
a rebuilt entry keeps its name and changes its bytes, and `docker-lab command`
refuses an image embedding any other kernel) and
a source digest of `cmd/ze-docker-host`, `internal/appliance/dockerhost`,
`deploy/appliance/docker-host` (generated instance artifacts excepted), `internal/le/setup/docker/host`,
`internal/appliance/instance` and `internal/le/build/gokrazy` (test files and
`testdata` excepted, `digestRoots`), the arch's busybox tar,
the builder recipe and the size. When the entry holds the image, the build
answers it and runs nothing. Before anything else it resolves the arch's
runtime kernel (`dockerHostRuntimeKernel`, through
`appliance.ImageRuntimeKernelTree`): from the cache, else a native build on a
host of that arch. On a host of the other arch with no cache entry, it refuses
and names this command on a host of that arch, or the same command for this
host's arch, never a bare kernel build, which would fill the other host's
cache and leave this one refused. A test or a lab never takes this path: it
reads the image through `CachedImage`, which builds neither the image nor its
kernel and refuses a cold cache with this command (`build-artifacts.md`, "A
test boots the cached kernel"). Otherwise, in this order:
<!-- source: internal/le/setup/docker/host/build.go -- dockerHostRuntimeKernel -->
<!-- source: internal/appliance/runtimekernel.go -- ImageRuntimeKernelTree -->

The selected repository is passed through both the initial kernel-key lookup
and the nested gok build. `buildgokrazy.Run` uses that same root for runtime
kernel resolution, the default module cache and the Go toolchain requirement;
it does not rediscover a different checkout from the invocation directory.

1. every pinned input is fetched and checked against its sha256, so a
   mismatch refuses before anything is written;
2. OpenSSH, sudo, legacy iptables and the functional harness's networking
   tools are built as static musl binaries in the
   pinned Alpine builder container (`staticRecipe`), cached under
   `<arch>/static-<key>/`. musl, not glibc: a static musl binary reads
   `/etc/passwd` and `/etc/group` itself, while a static glibc binary still
   loads NSS libraries for `getpwnam` and `initgroups`, which the image does
   not carry, so sshd and sudo would fail at the Lima user's login. Nothing
   from that container runs in the guest except the binaries it outputs. The container is an interoplab one-shot
   (`interoplab.NewBuildToolDocker`, `RunOneShot`), the one route to the
   `docker` binary, and runs on the daemon the CLI reaches by this process's
   own environment (`DOCKER_HOST` or the current context): it is a build tool,
   not a lab, so the lab endpoint rules do not choose it. It runs with `--rm`
   under a one-hour bound and is removed by name when the bound or a cancel
   ends it;
3. `extrafiles_<arch>.tar` is written into the instance directory: busybox
   from ze-serial-shell's tar, the static binaries (sudo `04755`) and
   Docker's binaries under `/usr/lib/ze-docker-host/`, every member owned by
   root;
4. gok builds the image through `le build gokrazy`'s path (prepared instance,
   the arch's runtime kernel, `--target_storage_bytes` of the size, 64 GiB by
   default, 2 to 1024 accepted). `start` and the QEMU lab guest always boot
   the default size, and `/perm` holds all of Docker's data, so the default
   has to fit a runtime kernel build beside the lab images: 16 GiB did not.
   The image file is sparse, so the size costs disk only as it fills;
5. `/perm`, partition 4 of the image's GPT, is formatted ext4 when it carries
   no superblock: gok formats it only where `mkfs.ext4` is on its PATH, which
   a Mac does not have. The offset comes from the partition table.

`build`, `start` and `stop` take an exclusive lock on
`~/.cache/ze/docker-host/setup.lock`; a second run refuses at once naming the
holder's pid.

The image key skips generated instance artifacts (`extrafiles_<arch>.tar` and
the derived `builddir/github.com/ze-software/ze/go.sum`), so clean worktrees
share the cached image with the main checkout.

<!-- source: internal/le/setup/docker/host/build.go -- builder.build, sourceDigest -->
<!-- source: internal/le/setup/docker/host/static.go -- staticRecipe, runBuilderContainer -->
<!-- source: internal/le/setup/docker/host/extrafiles.go -- writeExtraFiles -->
<!-- source: internal/le/setup/docker/host/perm.go -- formatPerm, permPartition -->
<!-- source: internal/le/setup/docker/host/lock.go -- takeLock -->

The image payload test reads the generated extra-files archive and requires
`ip`, `nft`, `setcap` and `getcap` as root-owned executable files. A separate
guest test checks their executable aliases, including replacement of busybox's
limited `ip` applet. Runtime proof still runs the kernel fixtures through
`test qemu all` inside the own-system guest.
<!-- test: internal/le/setup/docker/host/static_test.go -- TestDockerHostFunctionalToolPayload -->
<!-- test: internal/appliance/dockerhost/guest_tools_linux_test.go -- TestFunctionalToolsOverrideTheBusyboxAliases -->

## The `ze` Colima profile: `start`, `stop`, `check`

On macOS, `./le setup docker host start` builds the host arch's image when
needed and boots it as the Colima profile `ze`:
`colima start --profile ze --vm-type vz --arch <aarch64|x86_64> --runtime docker
--disk-image <image> --force-disk-image --root-disk <image size>
--mount-type virtiofs --cpus 4 --memory 8 --activate=false`, plus
`--vz-rosetta` on arm64. `--root-disk` is the image's own size: Colima resizes
the instance disk to that setting, 20 GiB when unnamed, and refuses to shrink,
so an image larger than 20 GiB would never start. Every `start` that
succeeds, the one that finds the profile already running its image included,
then runs `docker context use colima-ze`, so a plain `docker` in the operator's
shell reaches the ze VM, and reports the context as `context` in its JSON.
`--activate=false` keeps Colima from making that switch itself: the no-op path
runs no colima command, so setup's own switch is the one that covers every
path, and its failure names `docker context use colima-ze` as the fix. Colima
creates the `colima-ze` context whenever it starts the profile, whatever
`--activate` says, and `colima stop` removes it again. The Docker socket is
`ze/docker.sock` under Colima's home, which `dockerhost.ColimaHome` resolves
as Colima 0.10.3 does: `COLIMA_HOME` when that directory exists, else
`~/.colima` when it exists, else `$XDG_CONFIG_HOME/colima` when that variable
is set, else `~/.colima` on macOS. Setup and the labs' `dockerhost.Environment`
share that one resolution and the one `dockerhost.ZeProfile` name. The image key and path the profile was started
with are recorded in `~/.cache/ze/docker-host/colima-ze.started`. With the
same key and the profile running, `start` does nothing; with a new key it runs
`colima stop --profile ze`, `colima delete --profile ze --force`, then the
start above, because Colima keeps an existing disk and would ignore a new
image. Every colima argv is built by `colimaArgv`, which always passes
`--profile ze`: setup never names Colima's `default` profile.

`stop` stops the profile when it runs. `check` reports colima, limactl, docker
and `mkfs.ext4`, the recorded image, whether the profile runs and whether its
socket exists, and exits 1 naming the fix for each failure.

<!-- source: internal/le/dockerhost/dockerhost.go -- ColimaHome, ZeSocket, ZeProfile -->
<!-- source: internal/le/setup/docker/host/colima.go -- colimaArgv, colimaStartArgv, colimaHost.start, colimaHost.activate, useDockerContext -->
<!-- source: internal/le/setup/docker/host/actions.go -- checkRows -->

## Kernel

The runtime profile carries what a Lima guest needs beyond the Docker set:
`VSOCKETS` and `VIRTIO_VSOCKETS` (guest agent), `INET_UDP_DIAG` (port
listing), `VIRTIO_FS` (Colima mounts), `VHOST_NET` (VPP, which needs
`MACVTAP=y` so that `TAP` does not cap it at `m`), `BINFMT_MISC` (Rosetta) and
`VIRTIO_CONSOLE` (the vz console). Each is in `deploy/kernel/runtime/runtime.config`
with its reason, and in `runtime.require`.
