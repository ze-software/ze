# The docker-host image

Ze's lab Docker host is a gokrazy image built from Ze's runtime kernel and a
second instance, `deploy/appliance/docker-host`. It boots as a Lima/Colima guest on
macOS (the `ze` Colima profile) and as the QEMU `docker-lab` guest, so every lab
Docker daemon runs on Ze's kernel and Ze's system (owner decision in
`ai/META-DECISIONS.md`). This page describes what is built; the design was
spec-ze-image-docker-host, closed on 2026-10-22, whose record is in git history.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| The QEMU test guest carries Python and ExaBGP, as test-only contents of the docker-host image pinned by checksum, and nothing shipped changes. Thomas was asked "may the nightly QEMU test guest carry Python and ExaBGP?", with the choices A (add Python and ExaBGP's latest stable release to the guest image as test-only contents pinned by checksum; nothing shipped changes), B (skip those tests in the guest) and C (rewrite the Python helpers in Go). He answered: "A". | Skipping or gating a functional test in the guest because it runs `python3` or ExaBGP; rewriting a test's Python helper in Go to get it past the guest; a Python or an ExaBGP that a test fetches, installs or builds when it runs, or that no checksum pins; either of them in a shipped Ze image or binary. | plan/records/ruling-qemu-test-guest-python-and-exabgp.md | 2026-12-08 |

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
`setcap` and `getcap`, GNU coreutils' `env`, and Docker's static release) and
the functional tests' Python and ExaBGP ("The functional tests' tools", below)
reach the image as the extra files tar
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
7. sets the host name; when `user-data` sets `manage_resolv_conf`
   (cloud-init's resolv.conf module, which Lima fills with the instance's
   `dns` resolvers, else the gateway's forwarder), replaces the
   `/etc/resolv.conf` link gokrazy ships, to the file its `dhcp` writes from
   the lease, with a file of `resolv_conf`'s nameservers, each one refused
   unless it is an IP address (`dhcp` writes only its own file, so a renewed
   lease leaves this one alone; without `manage_resolv_conf` the link stays);
   mounts each `mounts` entry of `user-data` at its own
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
   `PATH` for the functional harness's namespace and firewall probes. GNU
   `env` replaces busybox's `env` alias, and `/usr/bin/python3` and
   `/usr/bin/exabgp` link to the functional tests' tools;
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
<!-- source: internal/appliance/dockerhost/boot.go -- Boot, mountShareRoots, mountBinfmtMisc, mountShares, sealShareRoots, shareRequest, writeResolvConf -->
<!-- source: internal/appliance/dockerhost/cidata.go -- parseNameservers -->
<!-- test: internal/appliance/dockerhost/boot_test.go -- TestDockerHostBootWritesManagedNameservers -->
<!-- test: internal/appliance/dockerhost/cidata_test.go -- TestCidataReadsManagedNameservers, TestCidataRefusesBadNameservers -->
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
versions and sums: the builder container image (by digest), the downloads
(Docker's static release and the test tools' static Python per arch, and
ExaBGP's source archive, which names no arch and so serves every arch), and
the source tarballs for OpenSSH, sudo, iptables, iproute2, libcap, GNU
coreutils, nftables and nftables' libmnl and libnftnl dependencies. le's
`setup docker host` area (`internal/le/setup/docker/host`) loads it with
`LoadPins`, which refuses an unknown key, a sum that is not 64 lowercase hex
digits, a download for an arch Ze does not build, and a builder not pinned by
digest. `Fetcher.Fetch` downloads into `~/.cache/ze/docker-host/downloads/`
and checks the sha256 on the download and again on every reuse of the cached
copy; a mismatch refuses naming the file, both sums and the pin file, and
leaves nothing in the cache. `ImageKey` digests the builder, every download
the arch's image carries (Docker, Python and ExaBGP), every source pin, the
runtime kernel key and the guest source digest, so the same inputs always give
the same key and a change to any gives a new one. A pin of the other arch
leaves this arch's key alone.

<!-- source: internal/le/setup/docker/host/pins.go -- LoadPins, Pins.Download, ImageKey -->
<!-- test: internal/le/setup/docker/host/testtools_test.go -- TestImageKeyCoversTheTestTools -->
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
`internal/appliance/instance`, `internal/le/build/gokrazy` and `internal/appliance/permformat` (test files and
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
2. OpenSSH, sudo, legacy iptables, the functional harness's networking
   tools and GNU `env` are built as static musl binaries in the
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
   from ze-serial-shell's tar, the static binaries (sudo `04755`), Docker's
   binaries and the functional tests' Python and ExaBGP under
   `/usr/lib/ze-docker-host/`, every member owned by root;
4. gok builds the image through `le build gokrazy`'s path (prepared instance,
   the arch's runtime kernel, `--target_storage_bytes` of the size, 64 GiB by
   default, 2 to 1024 accepted). `start` and the QEMU lab guest always boot
   the default size, and `/perm` holds all of Docker's data, so the default
   has to fit a runtime kernel build beside the lab images: 16 GiB did not.
   The image file is sparse, so the size costs disk only as it fills;
5. `/perm`, partition 4 of the image's GPT, is formatted by `formatPerm` on
   every image build. Because `tune2fs` has no offset option, `formatPerm`
   creates a sparse temporary file sized to whole 4096-byte blocks (rounding
   down past the 33-sector backup GPT), formats it with
   `permformat.FormatArgs()` (`mkfs.ext4`), applies `permformat.QuotaStepArgs()`
   (`tune2fs`), verifies the superblock with `ext4fs.ReadSuperblock` and
   `permformat.VerifySuperblock`, runs required `e2fsck -f -n`, and copies only
   non-zero 1 MiB chunks back at the partition offset from the GPT so the image
   stays sparse.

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

## The functional tests' tools

The `needs-linux` job of `qemu-nightly.yml` boots this image (`./le test qemu
docker-lab ... harness command ...`) and runs every `.ci` test marked
`option=needs-linux` in it. Some of those tests run a Python helper or plugin,
and one runs real ExaBGP as its BGP peer, so the image carries both, as
test-only contents (the decision is in "Design decisions", above). No shipped
Ze image or binary holds any of it: the docker-host image is the lab and test
guest, built on the machine that boots it.

| Tool | In the image | Pinned as | How a test reaches it |
|------|--------------|-----------|-----------------------|
| Python | `/usr/lib/ze-docker-host/python/bin/python3`, one static musl binary holding every extension module, and its library under `python/lib/python<series>/` | download `python`, one per arch: python-build-standalone's `lto+static-full` archive | `python3` on `PATH` (`/usr/bin/python3`), in a `.ci` command, a `run` line of a config, or a `#!/usr/bin/env python3` first line |
| ExaBGP | its package in that Python's `site-packages/exabgp/`, and `python/bin/exabgp`, the command pip writes for the `exabgp = 'exabgp.application.main:main'` script of ExaBGP's `pyproject.toml` | download `exabgp`, with no arch: the GitHub source archive of one commit | `exabgp` on `PATH` (`/usr/bin/exabgp`): `test/plugin/bgpls-vpn-exabgp-single.ci` runs `exabgp server` through `exabgp/pinned-run` when `PATH` holds an `exabgp`, before its `uv` fallback |
| GNU `env` | `/usr/lib/ze-docker-host/env`, linked as `/usr/bin/env` over busybox's alias | source `coreutils`, built static in the builder container | the `#!/usr/bin/env -S python3 -I` first line of an isolated plugin script |

The library leaves out what no test runs and what cannot run: the
interpreter's own test suite, pip and its installer, the static library and
build configuration, and the Tk programs (`pythonLibraryLeftOut`). The image's
root is read-only, so Python writes no bytecode cache and compiles each module
it imports on every start.

Which versions, and why:

- **ExaBGP is the commit `test/plugin/bgpls-vpn-exabgp-single.ci` names**, not
  the latest stable release. That test is the only one that runs ExaBGP in the
  guest. Its header states what it proves about "real ExaBGP at immutable
  commit" of ExaBGP `main`, the 6.0 line, which has no stable release; the
  latest stable release, 5.0.15, is on the `5.0` branch, which diverged from
  that commit. The test takes an `exabgp` on `PATH` to be that commit, so an
  image with any other ExaBGP under that name would make its statement false.
  `TestPinnedTestToolsAreTheOnesTheTestNames` holds the pin to the commit the
  test names, so the two are bumped together.
- **Python is the series that test runs ExaBGP on** (`uv run --python 3.12`,
  the same series `exaBGPPython` names for the ExaBGP compatibility stage),
  at the latest patch release python-build-standalone publishes. The same
  test holds the pin to that series.
- **GNU coreutils is the latest stable release.**

What was observed about these inputs is in "Facts", below. One point no run
has settled yet: the guest runs a test as root, and its `passwd` holds no
`nobody` account, the user a BGP daemon commonly drops to. Whether ExaBGP
started as root there still lets the test's helper write its `exabgp.up` file
is proven only by a guest run of `bgpls-vpn-exabgp-single` on this image.

### Alternatives set aside

| Alternative | Why not |
|-------------|---------|
| Python and ExaBGP in a container on the guest's Docker, seeded by `./le test container-seed fetch` | A test starts `python3` as a child of `ze` or of the runner, with pipes, a working directory and often a network namespace of its own. A `python3` that is `docker run` shares none of them, and ExaBGP must reach `ze` on the test's loopback |
| A tree on the share, as the Go toolchain is (`tmp/qemu/_guest-go`) | It would be outside the image and its cache key, fetched by a workflow step each run. The decision places the tools in the image |
| `uv` in the image, as the host tests use | `uv` downloads the interpreter and builds ExaBGP when the test runs: a network fetch inside a test, pinned by no checksum of Ze's |
| python-build-standalone's `install_only` archive | Dynamically linked against musl, which the image does not carry (Facts, above) |
| CPython built from python.org's source in the builder container | A second, long source build to maintain, for the interpreter the host tests already get from python-build-standalone through `uv` |
| Alpine's `python3` package copied out of the builder container | An `apk` package is pinned by no checksum, and nothing of Alpine's userland runs in the guest |
| An `env` personality in `ze-docker-host`, beside its `systemctl` one | It would re-implement part of GNU `env`'s `-S` parsing. The image already replaces a limited busybox applet with the real tool, as full iproute2 replaces `ip` |
| Rewriting the fourteen `-S` first lines | It changes what the tests run on every host to suit one guest |

<!-- source: internal/le/setup/docker/host/testtools.go -- copyTestTools, copyPython, copyExaBGP, exabgpLauncher, pythonLibraryLeftOut -->
<!-- source: internal/le/setup/docker/host/static.go -- staticRecipe -->
<!-- source: internal/appliance/dockerhost/guest_linux.go -- shippedLinks -->
<!-- test: internal/le/setup/docker/host/testtools_test.go -- TestDockerHostTestToolPayload, TestTestToolsRefuseAnArchiveThatIsNotTheirs, TestPinnedTestToolsAreTheOnesTheTestNames -->
<!-- test: internal/appliance/dockerhost/guest_tools_linux_test.go -- TestFunctionalTestToolsAreOnThePath -->

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| The guest's busybox, version 1.34.1, refuses `env -S` with `env: unrecognized option: S`; its usage is `env [-i0] [-u NAME]... [-] [NAME=VALUE]... [PROG ARGS]`. | cmd/ze-serial-shell/_gokrazy/extrafiles_amd64.tar | verified: its `usr/local/bin/ze-recovery-shell` member, copied under the name `busybox`, was run as `busybox env -S 'echo hi'` and `busybox env --help` | 2026-12-08 |
| Two live tests marked `option=needs-linux` run `python3`, `filter-wire-batch` and `filter-wire-intents`: each starts a plugin whose first line is `#!/usr/bin/env -S python3 -I`. | test/plugin/filter-wire-batch.ci, test/plugin/filter-wire-intents.ci | verified: `grep -rl python3 test --include=*.ci` filtered by `grep -l option=needs-linux`, leaving out `test/draft/` | 2026-12-19 |
| The `musl` `install_only` archive of python-build-standalone is dynamically linked: its `python/bin/python3.12` requests the interpreter `/lib/ld-musl-x86_64.so.1` and needs `libc.so`. | https://github.com/astral-sh/python-build-standalone 20261201 cpython-3.12.16+20261201-x86_64-unknown-linux-musl-install_only_stripped.tar.gz | verified: `file` and `readelf -d -l` on the member, after the archive's sha256 matched the release's stated digest | 2026-12-08 |
| The `musl` `lto+static-full` archive of python-build-standalone holds `python/install/bin/python3.12`, a statically linked executable, the library under `python/install/lib/python3.12/` with a `lib-dynload` holding only `.empty`, build objects under `python/build/`, and no directory member. | https://github.com/astral-sh/python-build-standalone 20261201 cpython-3.12.16+20261201-x86_64-unknown-linux-musl-lto+static-full.tar.zst | verified: `tar -tv` of the archive and `file` on the member, after the archive's sha256 matched the release's stated digest | 2026-12-08 |
| The arm64 `lto+static-full` archive of the same release has the layout of the amd64 one. | https://github.com/astral-sh/python-build-standalone 20261201 cpython-3.12.16+20261201-aarch64-unknown-linux-musl-lto+static-full.tar.zst | unverified: `./le setup docker host build arch arm64`, which checks the pinned sha256 (the digest GitHub's release API states) and refuses an archive without the interpreter or its library | 2026-12-08 |
| ExaBGP at this commit declares `requires-python = ">=3.12"`, `dependencies = []` and the script `exabgp = 'exabgp.application.main:main'`, and its package is the directory `src/exabgp/`, which holds `application/main.py`. | https://github.com/Exa-Networks/exabgp 2d6190a2f55c98ffff6716b97f9a2e021ef8a7b6 pyproject.toml | verified: read `pyproject.toml` and the member list of the commit's source archive | 2026-12-08 |
| ExaBGP's latest stable release is 5.0.15, and GitHub compares this commit with the tag `5.0.15` as `diverged`: the commit is on `main` and in no stable release. | https://github.com/Exa-Networks/exabgp 2d6190a2f55c98ffff6716b97f9a2e021ef8a7b6 compare/2d6190a2f55c98ffff6716b97f9a2e021ef8a7b6...5.0.15 | verified: PyPI's `exabgp` record names 5.0.15 as the latest version, and GitHub's compare API answered `diverged`, 1778 ahead and 3048 behind | 2026-12-08 |
| The guest's `passwd` holds root, sshd and the Lima user, and no `nobody` account. | internal/appliance/dockerhost/accounts.go writeAccounts | verified: read the function | 2026-12-08 |
| In the `ze` profile started without `--dns`, the guest's `/etc/resolv.conf` is gokrazy's link to `/tmp/resolv.conf`, holding `nameserver 192.168.5.2` from the DHCP lease; that forwarder answers A queries and times out on AAAA (`nslookup -type=aaaa dl-cdn.alpinelinux.org 192.168.5.2`), and `apk update` in `alpine:3.24.3` fails with "DNS: transient error" unless the container runs with `--dns 1.1.1.1`. | test/interop/Dockerfile.ze | verified: on the `ze` Colima profile of the owner's Mac (Colima 0.10.3, Lima 2.3.0), `colima ssh --profile ze` read the file; the nslookup and apk runs were observed by the main session, and the image's `apk add` step failed the same way | 2026-12-11 |
| Lima 2.3.0 sets the guest's DNS addresses to its `dns` setting when that is not empty, else to the gateway for a vz or usernet instance, and its user-data template (`pkg/cidata/cidata.TEMPLATE.d/user-data`) writes them as `manage_resolv_conf: true` and `resolv_conf: nameservers:` whenever there are any. <!-- doc-links: ignore (a path in Lima's own source repository, not in this one) --> | https://github.com/lima-vm/lima v2.3.0 pkg/cidata/cidata.go templateArgs | verified: read both files; the guest boot with `--dns` is proven only by a start of the rebuilt image | 2026-12-11 |

## The `ze` Colima profile: `start`, `stop`, `check`

On macOS, `./le setup docker host start` builds the host arch's image when
needed and boots it as the Colima profile `ze`:
`colima start --profile ze --vm-type vz --arch <aarch64|x86_64> --runtime docker
--disk-image <image> --force-disk-image --root-disk <image size>
--mount-type virtiofs --cpus 4 --memory 8 --activate=false --dns 1.1.1.1
--dns 8.8.8.8`, plus `--vz-rosetta` on arm64. The two public resolvers
replace Colima's default, the gateway's DNS forwarder at 192.168.5.2, which
answers A queries and lets AAAA queries time out: Alpine's musl resolver asks
for both and fails the lookup, so `apk add` in an Alpine-based image build
(the interop lab's `test/interop/Dockerfile.ze`) failed with "DNS: transient
error". Lima passes the resolvers to the guest as user-data's `resolv_conf`,
and the boot writes them to `/etc/resolv.conf` ("What the program does at
boot", step 7), which dockerd copies into every container and build step.
`--root-disk` is the image's own size: Colima resizes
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
image. No other record of the start flags is kept: a change to them reaches a
profile that already exists only because the image key digests
`internal/le/setup/docker/host`, where the flags are written, so the next
`start` builds a new image and recreates the profile with the new flags.
Every colima argv is built by `colimaArgv`, which always passes
`--profile ze`: setup never names Colima's `default` profile.

`stop` stops the profile when it runs. `check` reports colima, limactl, docker,
`mkfs.ext4`, `tune2fs` and `e2fsck`, the recorded image, whether the profile runs and whether its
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
