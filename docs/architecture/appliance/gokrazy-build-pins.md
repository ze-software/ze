# Derived parent instances keep the builddir pins

An appliance config that asks for hugepages cannot be built from the tracked
gokrazy instance directly, because the kernel command line has to change. The
build therefore prepares a temporary "derived parent" instance and runs `gok`
inside it.

Two instances exist: `deploy/appliance/ze` (the appliance) and `deploy/appliance/docker-host`
(the lab Docker host, `docker-host.md`). `Prepare` copies the instance its
caller names in `Options.Instance` and refuses an empty name or one that is not
a single directory: there is no default instance. `le build gokrazy` takes the
name from gok's `-i` flag and refuses a build that names a parent dir and no
instance. Each instance carries its own `builddir`, and `./le build gosum`
judges the go.sum files under every `deploy/appliance/<instance>/builddir/`.

<!-- source: internal/appliance/instance/prepare.go -- Options.Instance, checkInstanceName -->
<!-- source: internal/le/build/gokrazy/gokrazy.go -- instanceOf -->
<!-- source: internal/le/build/gosum/gokrazygosum.go -- inInstanceBuilddir -->

<!-- source: internal/appliance/instance/prepare.go -- Prepare, copyBuildDir, absolutizeReplaces -->
<!-- source: internal/appliance/kernelargs.go -- hugepageKernelArgs, the caller that needs a derived parent -->

`gok` resolves the builddir relative to the instance directory it changes into.
A derived parent that omits the builddir therefore has no module pins at all:
`gok` synthesizes an empty module and resolves every package by fetching it. The
result is an image built from whatever upstream happened to hold that day.

That happened. The appliance's upstream kernel module was pinned from the day
the appliance landed, and the module cache still held two later kernel versions, each fetched
one to two minutes before a build. Hugepage appliance images from those days
shipped an unpinned Linux kernel.

## Decisions

- The derived parent **copies** the builddir and rewrites each `go.mod`
  filesystem-path replace to an absolute path. A symlink and a plain copy both
  break, because the self-replace is a relative path seven levels up and is
  therefore depth-sensitive. Synthesizing a module was rejected too: `gok`
  cannot reproduce the self-replace, and the tracked module is what makes the
  dependency cache populate.
- The rewrite is generic, driven by `modfile.IsDirectoryPath`. It is not a
  special case for the Ze module. Version replaces are left alone.
- **A builddir that yields no `go.mod` is an error, not a quiet copy.** The
  failure being defended against is silent: a missing pin does not fail a build,
  it changes what the build produces.
- The derived parent materializes under the project `tmp/`, not the system
  temporary directory.

## Traps

**The module cache is evidence.** The pin escape ran for at least five days and
no gate saw it, because a missing pin makes the build succeed against a newer
version. Disk usage is what noticed. Timestamps under `cache/download/*/@v/`
reconstruct which build fetched what, to the minute. A
`github.com/ze-software/ze@...` directory, or an off-pin copy of a pinned
module, means some path is preparing an instance without the builddir. Tracked
files live inside `third_party/gokrazy/modcache`, so deleting it is never the answer.

**A green test can encode the defect.** The old test asserted that the builddir
was absent from the derived directory, and carried a comment explaining why that
was deliberate. The comment was written by the same hand that made the mistake.
Both replacement assertions were mutation-verified: re-adding the exclusion, and
disabling the replace rewrite, each turn the test red.

## Proving a boot, and three ways it lied

Getting the QEMU boot proof to run turned up three defects stacked behind one
misleading message. Each is a general trap.

- **An accelerator probe must test access, not existence.** `/dev/kvm` exists
  for every user and is `root:kvm` 0660. Outside the group, QEMU does not fall
  back, it exits with a permission error. The probes use
  `os.access(..., R_OK|W_OK)`, and macOS takes an explicit `hvf` branch.
- **The appliance's SSH server is the Ze CLI, not a Unix shell.** A proof that
  ran `cat /proc/cmdline` over SSH got `unknown command`, and the harness read
  the non-zero exit as "not booted yet". It retried for 180 seconds and blamed
  the boot. That proof had never passed and could not have. It asks
  `show host | kernel | json` now.
- **A SKIP is not a pass.** The scenario accepted `PASS|SKIP`, so the vacuous
  proof never showed as a failure. Under a hardware accelerator, an appliance
  that never answers is a FAIL now; only the `tcg` case may skip. When a skip
  path is reachable in normal operation, its reason must name the exact missing
  prerequisite.
- **A diagnostic that guesses is worse than one that reports.** The old message
  named the wrong subsystem twice, "did not reach SSH" and "slow tcg?", when SSH
  answered in 10 seconds under KVM. The rewritten one prints the last SSH error
  verbatim.

<!-- source: internal/le/test/qemu/actions.go -- Answer -->
<!-- source: internal/le/setup/actions.go -- Answer -->
<!-- source: internal/le/setup/actions.go -- Answer -->

`./le setup check` reports `kvm-access` as `present`, `pending`, `missing`, or
`n/a`. `pending` means the user is in the `kvm` group but the running session
predates it. That difference is the difference between "run this" and "log back
in".

**A page count is not kilobytes.** `HugePages_Total` is a count and
`Hugepagesize` is in kB. The meminfo parser multiplied everything by 1024, so
counts needed their own map. 64 pages would otherwise report as 65536.

<!-- source: internal/component/host/memory_linux.go -- meminfoCounts against meminfoFields -->


## Why a module cache is checked in

The pinned runtime source carries three reviewed patches under `third_party/gokrazy/patches/`, and the pinned `github.com/gokrazy/internal` module carries one:

- `third_party/gokrazy/patches/reboot-ack.patch`: its synchronous reboot handler
  acknowledges the request before stopping services that can remove management
  connectivity, and still completes shutdown before the power operation. The
  canonical diff includes HTTP and retained-extent tests.
- `third_party/gokrazy/patches/signed-update.patch`: advertises `ze-signed` on
  `/update/features`, adds `PUT /update/ze-statement` to verify OpenSSH SSHSIG
  image statements against `/etc/ze/image-signing.pub` and the monotonic floor
  at `/perm/ze/image-statement.json`, hashes `/update/root` while streaming,
  buffers and verifies `/update/boot`, `/update/bootonly`, and `/update/mbr`
  before disk write, refuses `/update/switch` and `/update/testboot` until every
  listed payload has matched (atomically persisting `/perm/ze/image-statement.json`
  on commit), refuses every update request from the moment a switch or testboot
  starts until the device reboots, accepts no statement while the device runs a
  testboot from the root slot an update writes, keeps the active root in the
  boot command line on `/update/boot` as on `/update/bootonly`, and disables
  `/divert` and `/uploadtemp/` with HTTP 403. It removes the `/update/device-specific/<name>` handlers. Upstream registers one
  for each raw-disk bootloader file of the board it runs on (Odroid HC1,
  Rock64, NanoPi Neo), chosen by the model the device reports rather than by
  the image's config, and each wrote the request body to the disk with no
  signature check. Ze ships no such file and has no hardware model for these
  boards, so the paths answer HTTP 404.
  `TestGokrazyRuntimeUpdateHandlersAreVerified` refuses any `/update/` handler
  the signature verifier does not serve, `/update/features` aside. The patch
  imports stdlib-only `pkg/updatesig` through the reserved `ze.invalid/updatesig`
  bridge module assembled during instance preparation.
- `third_party/gokrazy/patches/relative-partitions-update.patch`: re-targets
  BIOS MBR boot code inside `signedUpdateVerifier.handleMBR` after signature
  verification and before disk write by adding the boot partition's sector shift
  (from `deviceconfig.DefaultBootPartitionStartLBA`, 8192) to both 32-bit LBA
  fields and writing only the first 440 bytes on a relocated disk while keeping
  `writeUpdateDigest` over the received signed payload.
- `third_party/gokrazy/patches/relative-partitions-rootdev.patch` (against
  `github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44`): extends
  `gpt.readPartitionEntries` to decode every entry declared by the GPT header
  (bounded to 128-byte entries and at most 128 entries) and updates `rootdev`
  to match the boot partition at any GPT entry index and number `Boot`,
  `Root2`, `Root3`, and `Perm` relative to that base entry.

The patch guard checks both instance pins, verifies each patch's review stamp
and target scope, reverses `relative-partitions-update.patch`,
`signed-update.patch`, then `reboot-ack.patch` for `github.com/gokrazy/gokrazy`,
reverses `relative-partitions-rootdev.patch` for `github.com/gokrazy/internal`,
and compares both complete maintained sources and assets with upstream. It
excludes only the upstream top-level `docs/` and `website/` directories, which
`third_party/gokrazy/modcache/.gitignore` intentionally leaves out of the tracked runtime.
Embedded assets and nested directories named `docs` remain checked. A pin change
requires a patch review against the new source. `TestGokrazyInternalGPTLimitsMatchGptdisk`
compares the patched `gpt` reader's entry bounds with `internal/core/gptdisk/gptdisk.go`,
`TestBootcodePackerSectorMatchesDeviceconfig` compares `internal/core/bootcode.PackerBootStartLBA`
with `vendor/github.com/gokrazy/internal/deviceconfig/config.go`, and
`TestRetargetAgreesWithTheRuntimePatch` verifies both copies of `retarget-vectors.txt`
match byte for byte.

The patches carry tests of the runtime package itself, which compiles for Linux
only and is outside the root module. `TestPatchedGokrazyRuntimeTestsPass` runs
all of them on a Linux host, offline in a prepared builddir, and requires a pass
from each declared test. It needs the module cache filled: with an empty one it
fails under `ZE_VERIFY_MODE=1`, as in CI, and skips otherwise.
<!-- test: internal/appliance/instance/runtime_test_linux_test.go TestPatchedGokrazyRuntimeTestsPass -->
<!-- source: third_party/gokrazy/patches/reboot-ack.patch -- pinned runtime reboot and testboot change -->
<!-- source: third_party/gokrazy/patches/signed-update.patch -- device-side signed OTA verification and /divert refusal -->
<!-- source: third_party/gokrazy/patches/relative-partitions-update.patch -- MBR boot-code sector re-targeting in handleMBR -->
<!-- source: third_party/gokrazy/patches/relative-partitions-rootdev.patch -- relative GPT/rootdev lookup for shared disks -->
<!-- source: internal/le/vendorpatch/gokrazy_runtime_patch_test.go -- TestGokrazyRuntimeRebootPatchApplied, TestSignedUpdatePatchApplies, TestGokrazyRuntimeUpdateHandlersAreVerified, TestGokrazyRuntimeRelativeUpdatePatchApplied, TestGokrazyInternalRelativeRootdevPatchApplied, TestPinnedGokrazyRuntimeMatchesUpstream, TestGokrazyInternalGPTLimitsMatchGptdisk, TestBootcodePackerSectorMatchesDeviceconfig -->
<!-- source: internal/le/vendorpatch/gokrazy_retarget_test.go -- TestRetargetAgreesWithTheRuntimePatch -->

Go subprocesses use `GODEBUG=goindex=0` while building from this tracked module
cache. These sources can change after a reviewed patch, so Go must scan them
instead of reusing its immutable-module file index. Other debug settings remain
in place.
<!-- source: internal/appliance/cmd_build.go -- SetGokGoEnv -->


`gok` (`./le build gokrazy`, wrapping `github.com/gokrazy/tools`) compiles every
appliance package in module mode and fetches with `go get`. It has no vendor
support: a `vendor/` tree in a builddir is ignored. The system and kernel
modules resolve through `third_party/gokrazy/modcache/`, with `GOMODCACHE` set by
`buildgokrazy.Run` (`internal/le/build/gokrazy/gokrazy.go`). Ze's prepared build module binds its dependencies to the
canonical root vendor tree as described below.

Both gok entry points, `ze appliance build` and `./le build gokrazy`, set the
go environment through one function, `appliance.SetGokGoEnv`: `GOMODCACHE` is
`third_party/gokrazy/modcache/`, `GOFLAGS` gains `-modcacherw`, `GOPROXY` is `off` unless
set explicitly, and `GOTOOLCHAIN` is `local`. The image builds with the go on
PATH. le pins `GOTOOLCHAIN` to go.mod's version for its linter, and a host go
of another version would then fetch the pinned toolchain from a module cache
that does not hold it with the proxy off: every go command answers
"toolchain not available", and gok reports the failed `go list` as
`go get ze.invalid/kernel`. A host go older than go.mod's `go` directive
cannot switch up, so `ze appliance build` and `./le build gokrazy` refuse it
before anything long starts (the runtime kernel resolves first, and a cold
cache builds for about 30 minutes), naming both versions and where to install
a newer go. `ze appliance build` also refuses, at the same point, a run from
outside the ze source tree root, where `third_party/gokrazy/modcache` is absent.

The registered `./le build gokrazy` boundary discovers the checkout once and
passes it to `buildgokrazy.Run(root, args)`. Library callers supply their selected
source root: its `go.mod`, default `third_party/gokrazy/modcache/` and runtime-kernel inputs
stay together even when the invocation directory belongs to another checkout.
An explicit relative `GOMODCACHE` still belongs to the invocation directory and
is made absolute before gok runs. Image preparation resolves `--parent_dir`
from that directory before preparing its copy. Mutating commands pass their
arguments through to gok, which interprets their parent directory itself.
<!-- source: internal/appliance/gokpreflight.go -- checkGokHost, CheckGoToolchain -->

With the proxy off, every module an image needs must already be downloaded
into `third_party/gokrazy/modcache/`, and git holds only module source there, never the
`cache/download` entries a build reads first. `./le setup appliance-modules`
runs `go mod download all` in every module of every `deploy/appliance/<instance>/builddir`
(the appliance's `deploy/appliance/ze` and the docker host's `deploy/appliance/docker-host`),
skipping the reserved kernel module. `./le setup install` ends with the same
fill. A machine that builds an image and installs nothing else, such as the
`evidence-nightly` runner before `./le test qemu docker-lab`, runs the action on
its own; without it the docker-host build fails with "module lookup disabled by
GOPROXY=off".
<!-- source: internal/le/setup/install.go -- downloadApplianceDeps, downloadInstanceDeps, FillApplianceModules -->

`third_party/gokrazy/modcache/.gitignore` ignores everything except the gokrazy init source
(`github.com/gokrazy/gokrazy@*/**`). That committed source carries upstream's
own `go.mod`, and GitHub's dependency graph scans every `go.mod` in the
repository as a manifest. When upstream's `go.mod` names a version with a later
advisory, the alert fires on that file even though the image never builds the
vulnerable version: the builddir modules pin the fix and minimal version
selection takes the maximum. A Dependabot alert on a `go.mod` under
`third_party/gokrazy/modcache/` is therefore almost always a stale vendored upstream
manifest rather than the real dependency graph.

<!-- source: internal/appliance/cmd_build.go -- SetGokGoEnv: GOMODCACHE, -modcacherw, GOPROXY=off, GOTOOLCHAIN=local -->
<!-- source: third_party/gokrazy/modcache/.gitignore -- the init-source whitelist -->

### Binding the appliance to vendored product sources

Host builds use the root `vendor/` tree, which carries product patches such as
the netlink library XFRM readback fixes and the text-input cursor correction. Resolving
the same upstream version from a module cache loses those patches.

`bindVendoredModules` reads `vendor/modules.txt` through Ze's absolute
self-replacement. It creates a private module directory for each declared
module that provides a vendored package, the build list Go itself derives from
`modules.txt`, with a minimal `go.mod` that preserves the declared Go language
version. A module the root `go.mod` replaces (`# path version => path version`
or `=> ./dir`) keeps its original path and version, because its sources sit
under `vendor/<original path>`. Records that only document a replacement, such
as the trailing `# path => ...` line for a wildcard replace, provide no package
and bind nothing. A header in any other shape stops preparation.
Regular source and asset files are hardlinked to the canonical vendor files.
Directories are private; nested modules are excluded from their parent module
to preserve import ownership. Hardlinks also keep embedded assets regular:
Go rejects symlinks in `go:embed` matches.

The copied Ze build module requires the declared vendor versions and replaces
them with these private directories. Go ignores replacements in dependency
modules, so the replacements belong in the build module itself. The other
seven builddir modules retain their system and kernel pins unchanged.
No generated manifest is written into `vendor/` or the module cache, and no
patched source is copied into a second maintained tree.

The build requires a complete vendor tree and a project `tmp/` on the same
filesystem as those sources. A missing source or failed hardlink stops
preparation and reports the path. The prepared directories share the existing
instance cleanup lifecycle and are regenerated for each build. Vendor refreshes
still require the existing patch-reapplication procedure.

Normal root vendor builds are unchanged. Arbitrary root `-mod=mod` builds do
not receive these appliance replacements and remain outside this binding.

<!-- source: internal/appliance/instance/vendor.go -- bindVendoredModules, parseVendorModules, linkVendorModule -->
<!-- source: internal/appliance/instance/prepare_test.go -- TestPrepareBindsCanonicalVendorSources -->

### The eight builddir modules

`deploy/appliance/ze/builddir/` holds eight modules (`deploy/appliance/docker-host/builddir/`
holds the same set less `heartbeat`, `ntp` and `serial-busybox`). Six are tracked locks whose
`go.sum` shows a diff on a bump:

```text
github.com/gokrazy/gokrazy
github.com/gokrazy/gokrazy/cmd/dhcp
github.com/gokrazy/gokrazy/cmd/heartbeat
github.com/gokrazy/gokrazy/cmd/ntp
github.com/gokrazy/gokrazy/cmd/randomd
github.com/gokrazy/serial-busybox
```

The seventh, `ze.invalid/kernel`, requires ze's runtime kernel and has no
`go.sum`. Its path sits under `.invalid` (RFC 2606), so it never resolves on its
own: preparation assembles the kernel package from the resolved runtime kernel
cache entry and adds `replace ze.invalid/kernel => <prepared>/kernel` to its
private copy, and refuses to prepare an instance without a resolved kernel.
`./le setup install` skips it, because there is nothing to download.

The same `.invalid` bridge pattern connects the patched gokrazy runtime to
stdlib-only `pkg/updatesig`. Preparation assembles `<prepared>/updatesig` with
`module ze.invalid/updatesig` (zero external requires), hardlinks every regular
non-test `.go` file from `pkg/updatesig/`, and injects both
`require ze.invalid/updatesig v0.0.0` and
`replace ze.invalid/updatesig => <prepared>/updatesig` into every prepared
builddir module that references `github.com/gokrazy/gokrazy` (Go reads a cached
module's `go.mod` from `GOMODCACHE/cache/download/.../@v/*.mod`, which is the
unpatched upstream manifest, so the prepared builddir module carries the
`require` alongside the `replace`). Because `github.com/gokrazy/gokrazy` never
replaces `github.com/ze-software/ze`, `bindVendoredModules` stays scoped
strictly to `github.com/ze-software/ze`, all seven other builddir modules keep
their upstream system and kernel pins unchanged, and
`TestPreparedModulesResolveIdenticallyToTracked` still compares their full
upstream dependency graphs (binding only the local `ze.invalid/updatesig`
bridge on a temporary copy of the tracked baseline).

<!-- source: internal/appliance/instance/kernelpkg.go -- KernelModule, assembleKernelPackage -->
<!-- source: internal/appliance/instance/updatesigpkg.go -- UpdatesigModule, assembleUpdatesigPackage, replaceUpdatesig -->
<!-- source: internal/appliance/instance/prepare.go -- Prepare, replaceKernel -->
<!-- source: internal/appliance/instance/prepare_test.go -- TestPrepareAssemblesUpdatesigBridge -->
<!-- source: internal/appliance/instance/prepare_repo_test.go -- TestPreparedGokrazyRuntimeBuildsOffline -->
<!-- source: internal/le/setup/install.go -- downloadApplianceDeps -->

The eighth, `github.com/ze-software/ze`, has a tracked `replace ze => <repo root>`.
Preparation adds the vendor module bindings only to its private copy. Its
`go.sum` is gitignored (`.gitignore`); regeneration produces no tracked sum diff.

### Dependabot is off for these paths

`.github/dependabot.yml` scopes version updates to the root module. The builddir
modules and the checked-in cache are excluded on purpose: an automated PR would
fight the hand-pin, because the maximum minimal-version-selection answer is
chosen deliberately, and a bot bump reopens the stale-manifest churn. A
proactive review replaces the bot. Security-alert scanning is always on and
cannot be suppressed there, which is why the alert still arrives.

## Module cache hygiene

`third_party/gokrazy/modcache/` is a real Go module cache and Go never garbage-collects it.
Two kinds of growth are expected, and one is a defect.

Expected: superseded versions after a pin bump, which the bump runbook removes,
and the breadth of `go mod download all`, which is the whole module graph
including test-only dependencies and their fixtures (`pierrec/lz4` is 75 MB of
`testdata/`, `klauspost/compress` 46 MB). A `golang.org/toolchain@...` entry
(roughly 310 MB with its zip) is from before the build ran `GOTOOLCHAIN=local`,
or from a hand-run go command with `GOTOOLCHAIN=auto`; the image build never
writes one now.

A defect, because each one means a build resolved over the network instead of
through the pins:

| What you find | What it means |
|---------------|---------------|
| `github.com/ze-software/ze@v0.0.0-<date>-<hash>` | Ze was fetched from the proxy. The builddir replaces Ze with the working tree, so a build that reached the proxy for Ze did not read the builddir and compiled a PUSHED commit rather than your tree |
| A version of a builddir-pinned module that is not the pinned one | `gok` fell back to `go get` and took whatever upstream had. For a module the image runs, that is code nobody reviewed |

Timestamps under `cache/download/*/@v/` reconstruct which build fetched what, to
the minute. A reappearance is a regression in whatever new path prepares an
instance: find that path rather than deleting the directory.
`TestPrepareRealInstanceCarriesEveryModule` and
`TestPreparedModulesResolveIdenticallyToTracked` gate preparation against the
real eight-module instance. The second compares complete module graphs for the
system and kernel modules and selected vendor versions for Ze. Minimal vendor
bridge manifests omit upstream-only test dependencies from Ze's graph.

<!-- source: internal/appliance/instance/prepare_repo_test.go -- TestPrepareRealInstanceCarriesEveryModule, TestPreparedModulesResolveIdenticallyToTracked -->

### Cache permissions

Go's default cache permissions leave directories `r-x`, which makes git unable
to delete or overwrite modcache files on a later checkout or rebase. Anything
that downloads into `third_party/gokrazy/modcache/` carries `-modcacherw`
(`GOFLAGS=-modcacherw`). `ze appliance build` and `./le build gokrazy` both
set it through `SetGokGoEnv` (`internal/appliance/cmd_build.go`). Keep the flag when running `go mod download` by hand. A
cache written before the flag existed needs a one-time
`chmod -R u+w third_party/gokrazy/modcache`.

<!-- source: internal/appliance/cmd_build.go -- ensureModcacheRW -->

## Which boot proof asserts what

| Proof | What it does | Use it for |
|-------|--------------|------------|
| `./le test qemu vpp-hugepages` | Builds a real image through `ze appliance build`, boots it in QEMU, asserts the kernel command line and the reserved hugepage count | The default boot proof |
| `./le test qemu mpls-boot` | Builds a real image whose seed adds `set fib kernel` and `set ldp`, boots it in QEMU, asserts `show ldp neighbor \| json` answers over the Ze CLI | The appliance kernel carries MPLS, so the kernel capability gate lets Ze start |
| `./le test qemu container-boot` | Builds a real image whose seed adds `set container instance boot-probe image probe`, boots it in QEMU, asserts `show doctor \| json` carries a `diagnostics` array with no `doctor-container-cgroup-unavailable`, `doctor-container-seal-copies-binary`, or `doctor-container-not-privileged` finding | The appliance exposes healthy cgroup v2 controllers, zero-copy overlay exe sealing, and root privilege for Ze's container runtime |
| `./le test qemu appliance-hostname` | Builds an image whose seed adds `set system host cpe-lab` and one that leaves it unset. Boots the first in QEMU, asserts `show host \| json` reports `cpe-lab`, uploads the same config with `cpe-lab2` through the web UI's `/config/upload` and asserts the name changes without a reboot, then boots the second and asserts the name stays the `Hostname` of `deploy/appliance/ze/config.json` | The kernel host name follows `system host` at start and on reload (`reconcileKernelHostname`, `cmd/ze/hub/main_system_hostname.go`) |
| `./le test deployment gokrazy-l2tp-ppp` | Builds the appliance and boots it against a real LAC | The L2TP path |
| `test/appliance/serial-login.ci` | Boots nothing. Its header says the QEMU plan applies "when appliance serial test infrastructure is ready"; it asserts the argv[0] shell-invocation gate offline | Never a boot proof |
<!-- source: internal/le/test/qemu/hostname.go -- Hostname.Run, hostnameOf, imageHostName, Hostname.upload -->

An image build alone is not a boot proof.

The hugepages proof roots cancellation before its native-host compiler starts.
Its host build, appliance init and image build keep their existing phase limits
under that root, and their shared process owner joins each command group before
scratch cleanup. Each command consumes its cached exit and distinct cleanup
failures once, so a build error retains its original exit-status diagnostic.
A canceled build cannot advance to boot or publish a reservation
verdict. This process-lifetime contract does not replace the image-and-boot proof
above; no admission-wait or hardware result follows from a process fixture.
<!-- source: internal/le/test/qemu/actions.go -- runHugepagesHere -->
<!-- source: internal/le/test/qemu/hugepages.go -- Hugepages.Run, buildHostZe, buildImage, appliance -->

The first two proofs boot amd64 with an `e1000` NIC and arm64 with
`virtio-net-pci` on the `virt` machine. The runtime kernel builds the e1000
driver as a module on both architectures and gokrazy loads no NIC module, so a
guest given an e1000 answers SSH only once a loader inserts `e1000.ko`; virtio-net
is built in. arm64 also needs UEFI firmware, named by
`ze.vpp.hp.aarch64.bios` (env `ze_vpp_hp_aarch64_bios`). Unset, the proofs find
it the way `./le test qemu run` does: Homebrew's `share/qemu/edk2-aarch64-code.fd`
under `HOMEBREW_PREFIX`, the `brew` on PATH, `/opt/homebrew` or `/usr/local`,
then the Linux path `/usr/share/qemu/edk2-aarch64-code.fd`, which is also what a
skip names when none is found.

<!-- source: internal/le/test/qemu/boot.go -- Hugepages.qemuArgs -->
<!-- source: deploy/kernel/runtime/runtime.config -- CONFIG_E1000 -->
<!-- source: internal/le/test/qemu/hugepages.go -- BiosKey, DefaultBios, hostArm64BIOS -->

## Root-module pseudo-version pins

Some root `go.mod` direct dependencies are pinned to pseudo-versions
(`v0.0.0-<date>-<hash>`) because their upstreams publish no semver tag. This is
not a defect, and a reviewer should not "fix" it.

| Root dependency | Pin form | Upstream semver tag |
|-----------------|----------|---------------------|
| `github.com/gokrazy/tools` | pseudo-version | none published |
| `github.com/gokrazy/updater` | pseudo-version | none published |
| `github.com/insomniacslk/dhcp` | pseudo-version | none published |
| `github.com/packetcap/go-pcap` | pseudo-version | none published |
| `golang.zx2c4.com/wireguard/wgctrl` | pseudo-version | none published |

Confirm with `go list -m -versions`, `proxy.golang.org/<mod>/@v/list` and
`@latest` before classifying a pseudo-version pin as a defect. A module that
leaves this table has either been tagged or moved; find out which before
re-adding a row.

## GPLv2 source offer for the shipped kernel

The appliance image ships a GPLv2 Linux kernel: ze's runtime kernel, built from
the kernel.org tarball whose version `internal/appliance/kernel.version` names and
whose SHA-256 the builder verifies before extraction (`kernelSourceSHA256`), with
the patch series in `deploy/kernel/runtime/patches/` and the configuration in
`deploy/kernel/runtime/runtime.config`. Distributing a GPLv2 binary obliges the
distributor to make the corresponding source available.

The owner decided on 2026-10-09 how Ze complies: each image carries a notice that
it contains Linux under GPLv2, naming the exact kernel.org version, the tarball
URL and its SHA-256, derived from the same declaration the build uses; the
configuration, patches and build scripts are in the public Ze repository, and the
kernel source is not re-published.

<!-- source: internal/appliance/kernelbuilder/worker.go -- kernelSourceSHA256, verifyKernelSource -->

The notice is the file `/etc/linux-gpl-notice` in the image's root file system.
The build records its source in the `kernel.version` provenance beside each
built kernel: `source-url`, the tarball URL `downloadKernelSource` fetched, and
`source-sha256`, the tracked digest `verifyKernelSource` checked. `instance.Prepare`
reads that record from the resolved kernel tree and adds the notice to the ze
package's `ExtraFileContents` in the prepared `config.json`; gokrazy copies only
`lib/modules` from a kernel package into the root, so the kernel package cannot
carry it. A kernel tree with no provenance, or one built before the build recorded
its source, is refused with the record or field it lacks. The cache serves any
entry that holds a `vmlinuz`, so the refusal prints the `rm -r` of that cache
entry: the next build then finds the cache cold and rebuilds the kernel. A
checked-in `deploy/appliance/ze/config.json` that already places a file at
`/etc/linux-gpl-notice` is refused too, naming the entry
`PackageConfig["github.com/ze-software/ze/cmd/ze"].ExtraFileContents["/etc/linux-gpl-notice"]`
to remove.

<!-- source: internal/appliance/kernelbuilder/driver.go -- writeProvenance -->
<!-- source: internal/appliance/instance/provenance.go -- readProvenance, Provenance.LinuxNotice -->
<!-- source: internal/appliance/instance/kernelpkg.go -- addLinuxNotice, linuxNoticePath -->

## Root-slot kernel build manifest

Each appliance image also carries `/etc/ze/kernel-manifest.json` inside its
read-only root slot beside `/etc/linux-gpl-notice` and
`/etc/ze/image-signing.pub`. `instance.Prepare` places the file through
`PackageConfig["github.com/ze-software/ze/cmd/ze"].ExtraFileContents`. That
placement binds each manifest to its A/B root slot. Upgrades and rollbacks then
carry their own slot's provenance instead of stale state from shared `/perm`.

`instance.Prepare` reads `<kernel-tree>/kernel-manifest.json` up to 1 MiB. It
checks `schema-version: 1`, all required string fields (`kernel-release`,
`architecture`, `config-sha256`, `vmlinuz-sha256`, `upstream-version`,
`source-url`, `source-sha256`, `source-revision`), lowercase hex SHA-256
digests, and target architecture agreement. It then embeds the exact bytes at
`/etc/ze/kernel-manifest.json`. A missing, malformed, oversized, invalid, or
architecture-mismatched manifest fails with an actionable `opererr` naming
`rm -r <kernel-tree>`. A checked-in instance `config.json` that already defines
`/etc/ze/kernel-manifest.json` fails and names the colliding `ExtraFileContents`
key to remove.

<!-- source: internal/appliance/instance/manifest.go -- readKernelManifest, validateKernelManifest -->
<!-- source: internal/appliance/instance/kernelpkg.go -- addKernelManifest, kernelManifestPath -->
<!-- source: internal/appliance/instance/prepare.go -- Prepare -->
<!-- test: internal/appliance/instance/manifest_test.go TestPrepareEmbedsKernelManifestInRootSlot -->

## Facts

What the running device does with partition numbers: the pinned gokrazy
runtime, and in the two rows sourced from the kernel's block layer, the Linux
kernel that resolves the root the runtime's command line names and that
numbers the partitions the runtime addresses. Those rows are here, and
not with the disk formats on `on-device-installer.md`, because they are the
lookup `rootdev.PartitionCmdline` writes for and the numbers
`rootdev.Partition` appends. The runtime is
the pinned `github.com/gokrazy/gokrazy`, which is checked in under
`third_party/gokrazy/modcache/`, and its `rootdev` and `gpt` packages come from
`github.com/gokrazy/internal` at the version that runtime's own `go.mod`
names (`v0.0.0-20260625065634-6994f9152c44`, which the root `go.mod` names
too). Which version each builddir resolves was not read: no `go.mod` under
`deploy/appliance/*/builddir` names that module. That module is not checked in, so its
rows name the upstream commit of the pinned version: the code was read in this
checkout's module cache copy of it.

The rows from the packer's `writeCmdline` to the count of 8250 ports in Ze's
kernels are about the console and the command line that names it: what the
packer writes into the image's command line, what the pinned runtime does with
that line and with the consoles the kernel reports, which console Linux
connects to `/dev/console`, and how the kernel's code reads the port number and
the options of a serial console. They cover two drivers. The 8250 driver
serves `ttyS` ports, and `deploy/kernel/runtime/kernel.config` builds it in
with its console (`CONFIG_SERIAL_8250`, `CONFIG_SERIAL_8250_CONSOLE`). The ARM
PL011 driver serves `ttyAMA` ports. The form the kernel's serial console
document gives the `console=` option is a contract, summarized in
`standards/linux/short/linux-serial-console.md` with its text in
`standards/linux/full/linux-serial-console.txt`, and not a row here.
The packer is
`github.com/gokrazy/tools`, which is not checked in under `third_party/gokrazy/modcache/`
either. Its row names the copy under `vendor/`, which is tracked and holds the
version the root `go.mod` pins.

| Fact | Source | Status | Date |
|------|--------|--------|------|
| gokrazy's GPT reader decodes exactly four partition entries from the third 512-byte sector of a disk and reads nothing of the GPT header. | https://github.com/gokrazy/internal 6994f9152c44 gpt/gpt.go readPartitionEntries | verified: the function read in the module cache copy of the pinned version | 2026-11-28 |
| `gpt.PartitionUUIDs` answers no ID for a disk whose read fails. | https://github.com/gokrazy/internal 6994f9152c44 gpt/gpt.go PartitionUUIDs | verified: the function read in the module cache copy of the pinned version | 2026-11-28 |
| `rootdev` compares the boot ID with the first GPT entry of each disk only, walks every disk under `/sys/block` without stopping at a match, and keeps the last disk that matched. | https://github.com/gokrazy/internal 6994f9152c44 rootdev/rootdev.go findGPTPartUUID | verified: the function read in the module cache copy of the pinned version | 2026-11-28 |
| `rootdev.Partition` forms a partition's path by appending its number to the root device's path, and the numbers are constants: 1 for boot, 2 and 3 for the two roots, 4 for the persistent partition. | https://github.com/gokrazy/internal 6994f9152c44 rootdev/rootdev.go Partition | verified: the function and the constants read in the module cache copy of the pinned version | 2026-11-28 |
| `rootdev.ActiveRootPartition` panics unless the root partition is 2 or 3. | https://github.com/gokrazy/internal 6994f9152c44 rootdev/rootdev.go ActiveRootPartition | verified: the function read in the module cache copy of the pinned version | 2026-11-28 |
| `rootdev.PartitionCmdline` names a partition relative to the boot partition, as `PARTUUID=<boot id>/PARTNROFF=<number minus one>`. | https://github.com/gokrazy/internal 6994f9152c44 rootdev/rootdev.go PartitionCmdline | verified: the function read in the module cache copy of the pinned version | 2026-11-28 |
| The pinned runtime's update handler writes what it receives on `/update/mbr` to `rootdev.BlockDevice()`, and what it receives on `/update/root` to `rootdev.Partition` of the inactive root slot. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go initUpdate | verified: the function read | 2026-11-28 |
| The pinned runtime mounts the persistent partition from `rootdev.Partition(rootdev.Perm)`. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/mount.go mountfs | verified: the function read | 2026-11-28 |
| The pinned runtime's `mountfs` mounts the persistent partition on `/perm` as `ext4`, then `vfat`, then `bcachefs`, each with flags 0 and an empty option string, and a mount that fails is logged and the next type is tried. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/mount.go mountfs | verified: the loop over the three types and its `syscall.Mount` call read | 2026-11-28 |
| The pinned runtime's kexec reboot mounts the boot partition from `rootdev.Partition(rootdev.Boot)` and loads the kernel and its command line from the files `vmlinuz` and `cmdline.txt` of that partition. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/reboot_amd64.go kexecReboot | verified: the function read | 2026-11-28 |
| On amd64 the pinned runtime's `/reboot` handler reboots by kexec unless the request's form value `kexec` is `off`, and restarts the machine when the kexec fails; on every other architecture it restarts the machine whatever the request says. The updater's `Target.Reboot` sends `kexec=off` only for a caller that passes `WithKexec(false)`, and `ze appliance push` passes no option, so the reboot that ends a push asks for a kexec. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go initUpdate, third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/reboot_amd64.go reboot, third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/reboot.go reboot, vendor/github.com/gokrazy/updater/updater.go Reboot, internal/appliance/cmd_push.go doPushUpdater | verified: the handler, both `reboot` functions, `Target.Reboot` with its default, and the call in `cmd_push.go` read; no device was rebooted to watch it | 2026-12-22 |
| The pinned runtime's `switchToInactiveRoot` mounts the inactive root slot from `rootdev.Partition(rootdev.InactiveRootPartition())`. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/gokrazy.go switchToInactiveRoot | verified: the function read from its start to that mount call | 2026-11-28 |
| The pinned runtime's `readLastInstalledEepromVersion` opens the boot partition from `rootdev.Partition(rootdev.Boot)`. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/eeprom.go readLastInstalledEepromVersion | verified: the function read from its start to the FAT reader it builds on that file | 2026-11-28 |
| Six Go files of the pinned runtime's root package call `rootdev`: `eeprom.go`, `gokrazy.go`, `mount.go`, `reboot_amd64.go`, `status.go` and `update.go`. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d | verified: a search for `rootdev.` over the Go files of the module's root directory, test files left out, finds calls in these six files and in no other | 2026-11-28 |
| The pinned runtime's `/update/bootonly` handler writes the boot filesystem it receives to `rootdev.Partition(rootdev.Boot)`, then replaces the `root=` argument of `/cmdline.txt` and of `/loader/entries/gokrazy.conf` on that partition, in place, with `root=` and what `rootdev.PartitionCmdline` answers for the active root; it refuses a replacement longer than the file and pads a shorter one with spaces. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go initUpdate, third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go switchRootPartition, third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go modifyCmdline, third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go modifyCmdlineFile | verified: the handler inside `initUpdate` and the three functions read | 2026-11-28 |
| The pinned runtime's status page derives the persistent partition's unique ID from the ID `rootdev.PARTUUID` answers, the boot partition's: when that ID holds a hyphen, it replaces a final `01` with `04`. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/status.go initStatus, https://github.com/gokrazy/internal 6994f9152c44 rootdev/rootdev.go PARTUUID | verified: the handler of `/` inside `initStatus` read, and `PARTUUID` read in the module cache copy of the pinned version | 2026-11-28 |
| The pinned runtime's `mount.go` has a `findGPTPartUUID` of its own, which serves `deviceForSource`, the lookup of an extra mount whose source is written `PARTUUID=<id>`, and which compares every ID `gpt.PartitionUUIDs` answers for each disk. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/mount.go findGPTPartUUID, third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/mount.go deviceForSource | verified: both functions and `mountDevice`, the caller of the second, read | 2026-11-28 |
| The Linux kernel resolves `root=PARTUUID=<id>/PARTNROFF=<n>` by finding the partition whose unique ID matches, whatever its number, and adding n to that partition's number on the same disk. | https://github.com/torvalds/linux v7.3 block/early-lookup.c devt_from_partuuid | verified: the function read at that tag, the version `internal/appliance/kernel.version` names, and no patch under `deploy/kernel/runtime/patches/` names that file | 2026-11-28 |
| The Linux kernel gives a GPT partition the number of its entry's position in the entry array, counting unused entries: entry index i is partition i plus 1. That number ends the partition's device name, is what its `partition` file in sysfs prints, and is what `BLKPG_RESIZE_PARTITION` finds the partition by. | https://github.com/torvalds/linux v7.3 block/partitions/efi.c efi_partition, https://github.com/torvalds/linux v7.3 block/partitions/core.c add_partition, https://github.com/torvalds/linux v7.3 block/ioctl.c blkpg_do_ioctl | verified: the three files fetched at that tag, the version `internal/appliance/kernel.version` names, and read through extracts of the fetched text that quote the lines, not the whole files. `efi_partition` passes index plus 1 to `put_partition` and skips an invalid entry without renumbering the ones after it. In `core.c`, `blk_add_partitions` hands each slot number to `add_partition`, which names the device with it and stores the partition under it; `part_partition_show` prints it; `bdev_resize_partition` loads the partition by it. `blkpg_do_ioctl` hands the caller's `pno` to `bdev_resize_partition`. No patch under `deploy/kernel/runtime/patches/` names any of the three files | 2026-11-28 |
| When no disk's first GPT entry carries the boot ID of a `root=PARTUUID=<id>/PARTNROFF=<n>` command line, `rootdev`'s `findGPTPartUUID` answers the error `PARTUUID=<id> not found`, the ID in lower case, and `findDev` panics with that error, so `BlockDevice`, `ActiveRootPartition` and `Partition` panic. | https://github.com/gokrazy/internal 6994f9152c44 rootdev/rootdev.go findGPTPartUUID, https://github.com/gokrazy/internal 6994f9152c44 rootdev/rootdev.go findDev | verified: both functions, and the three callers of `findDev`, read in the module cache copy of the pinned version | 2026-11-28 |
| The upstream tests of `rootdev` set the kernel command line through the package's `cmdlineFile` variable alone (`setCmdline` writes a temporary file and points the variable at it), and none reaches the walk of `/sys/block`: the tests of `BlockDevice`, `ActiveRootPartition`, `InactiveRootPartition` and `Partition` give `root=/dev/...` and `ubd0=/dev/...` lines, their `PARTUUID` cases commented out, and the one `PARTUUID` case, of `PartitionCmdline`, goes through `findRaw`, which reads the command line only. | https://github.com/gokrazy/internal 6994f9152c44 rootdev/rootdev_test.go, https://github.com/gokrazy/internal 6994f9152c44 rootdev/rootdev.go PartitionCmdline | verified: the test file read whole and `PartitionCmdline` read, in the module cache copy of the pinned version | 2026-11-28 |
| The upstream test of gokrazy's GPT reader, `TestPartitionUUIDs`, reads the IDs from a disk snapshot checked in beside it, `testdata/snapshot.gpt.bin`. | https://github.com/gokrazy/internal 6994f9152c44 gpt/gpt_test.go TestPartitionUUIDs | verified: the test read and the `testdata` folder listed, in the module cache copy of the pinned version | 2026-11-28 |
| In the pinned runtime's `update.go`, `switchRootPartition` has two callers: `nonConcurrentSwitchHandler`, which `initUpdate` registers for `/update/switch` with the inactive root slot, and the `/update/bootonly` handler, which passes `rootdev.ActiveRootPartition()`. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go nonConcurrentSwitchHandler, third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go initUpdate | verified: a search of the file for `switchRootPartition(` finds the definition and those two calls, and the registrations of `/update/switch` and `/update/bootonly` in `initUpdate` read | 2026-11-28 |
| gokrazy's own FAT package, `github.com/gokrazy/internal/fat`, is what the pinned runtime's `modifyCmdline` reads the boot filesystem with and what the packer's `writeMBR` reads the image's boot filesystem with: each calls `fat.NewReader`. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go modifyCmdline, vendor/github.com/gokrazy/tools/internal/packer/write.go writeMBR | verified: the import of the package in each file, and the `fat.NewReader` call inside each function, found by search; neither function was read past that call | 2026-11-28 |
| The module cache under `third_party/gokrazy/modcache` holds four versions of `github.com/gokrazy/internal`, `v0.0.0-20200407075822-660ad467b7c9`, `v0.0.0-20240629150625-a0f1dee26ef5`, `v0.0.0-20251208203110-3c1aa9087c82` and `v0.0.0-20260625065634-6994f9152c44`, none of them checked in, and the directories of the last two are read-only. The pinned runtime module's `go.mod` requires the last, and every `go.sum` under `deploy/appliance/ze` and `deploy/appliance/docker-host` that names the module names that version alone. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/go.mod, deploy/appliance/ze, deploy/appliance/docker-host | verified: on 2026-11-28 the four directories listed with their modes in this checkout's module cache, where `git ls-files` holds no file of them; the `require` line of the runtime's `go.mod` read; and a search of the `go.sum` files under the two instance directories found 22 lines naming the module, in 11 files, all of that version. A `go.sum` line records a checksum, not the version a module graph resolves | 2026-11-28 |
| Neither of Ze's gokrazy instances declares an extra mount: no file under `deploy/appliance/ze`, `deploy/appliance/docker-host` or `internal/appliance` names the instance config's `MountDevices` field, in any letter case. | deploy/appliance/ze, deploy/appliance/docker-host, internal/appliance, vendor/github.com/gokrazy/internal/config/config.go | verified: a search for `mountdevices` ignoring case found nothing in the three trees on 2026-11-28; the same search finds the field in the vendored `config.go` and in the packer's `packerbuild.go`, the positive control | 2026-11-28 |
| Ze's own code cannot import a package of `github.com/gokrazy/internal`, and the pinned runtime can. The go command makes code in or below a directory named `internal` importable only by code that shares the import path above it, here `github.com/gokrazy/`. The root `go.mod` requires that module as indirect only, at `v0.0.0-20260625065634-6994f9152c44`, and its packages `deviceconfig` and `mbr` are vendored because the vendored packer imports them; no Go file of the root module outside `vendor/` and `third_party/gokrazy/` imports any package of it. The vendored and the module cache copies of `deviceconfig/config.go`, `mbr/mbr.go` and `mbr/bootloader.img` at that version are byte for byte the same. | go.mod, vendor/modules.txt, vendor/github.com/gokrazy/tools/internal/packer/packer.go, vendor/github.com/gokrazy/internal/deviceconfig/config.go DefaultBootPartitionStartLBA, vendor/github.com/gokrazy/internal/mbr/mbr.go Configure | verified: on 2026-11-29, the `require` line of `go.mod` and the module's block of `vendor/modules.txt` read; a search for `"github.com/gokrazy/internal` over the Go files outside `vendor/` and `third_party/gokrazy/` found none, and the same search finds the imports of `deviceconfig` and `mbr` in four files of the vendored packer, the positive control; the three pairs of files compared with `cmp`; the rule read in `go help importpath` "Internal packages" (go1.27.4) | 2026-11-29 |
| The packer's `writeCmdline` writes the image's `/cmdline.txt` as `console=tty1`, then `console=<SerialConsole>` from the instance config, then the kernel package's `cmdline.txt`, then the config's `KernelExtraArgs`; it writes no serial `console=` argument when the value is `disabled` or `off`, writes the value `UART0` as `console=serial0,115200`, and an empty value reads as `serial0,115200`. | vendor/github.com/gokrazy/tools/internal/packer/write.go writeCmdline, vendor/github.com/gokrazy/internal/config/config.go SerialConsoleOrDefault | verified: both functions read in the vendored copies, and the `UART0` case read again on 2026-11-29 in the vendored `writeCmdline`, where a comment calls it backwards compatibility of the versions the root `go.mod` pins, `github.com/gokrazy/tools` at `v0.0.0-20261026191944-942a8faaca93` for `writeCmdline` and `github.com/gokrazy/internal` at `v0.0.0-20260625065634-6994f9152c44` for `SerialConsoleOrDefault`; the module cache copy of that `github.com/gokrazy/tools` version differs in `writeCmdline` by one line, the newline the vendored copy appends after the padding | 2026-11-29 |
| The pinned runtime's `runWithCtty` opens the serial shell's standard input, output and error on the last device listed in `/sys/class/tty/console/active`. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/gokrazy.go runWithCtty | verified: the function read, and `tryStartShell`, which calls it | 2026-11-28 |
| For `console=` arguments that name devices of different types, Linux connects `/dev/console` to the last one, and the last entry of `/sys/class/tty/console/active` is the device connected to `/dev/console`. | https://github.com/torvalds/linux v7.3 Documentation/admin-guide/serial-console.rst, https://github.com/torvalds/linux v7.3 Documentation/ABI/testing/sysfs-tty | verified: both documents fetched at that tag, the version `internal/appliance/kernel.version` names, and read through an extract of the fetched text, not the whole files; the kernel code that fills the file was not read | 2026-11-28 |
| The pinned runtime's `testbootCmdline` appends `gokrazy.try_boot_inactive=1` to the command line unless an argument already equals it, and leaves every other argument as it finds it. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go testbootCmdline | verified: the function read | 2026-11-28 |
| The kernel's `console_setup` splits a `console=` value at its first comma into the device name and the options, and reads the console's index from the first digit of the device name. | https://github.com/torvalds/linux v7.3 kernel/printk/printk.c console_setup | verified: the function read in the file fetched at that tag; no patch under `deploy/kernel/runtime/patches/` names the file | 2026-11-29 |
| The kernel's `uart_parse_options` reads a serial console's options as a decimal speed, then one character of parity, one character of bits and one character of flow control, each only while the string goes on, and reads nothing after them; `uart_set_options` sets 7 data bits for `7` and 8 for any other value, odd parity for `o` or `O`, even parity for `e` or `E` and no parity for any other character, and RTS/CTS flow control for `r` only. | https://github.com/torvalds/linux v7.3 drivers/tty/serial/serial_core.c uart_parse_options, https://github.com/torvalds/linux v7.3 drivers/tty/serial/serial_core.c uart_set_options | verified: both functions read whole in the file fetched at that tag; no patch under `deploy/kernel/runtime/patches/` names the file | 2026-11-29 |
| The 8250 driver's `serial8250_console_setup` starts from 9600 baud, no parity, 8 bits and no flow control, and replaces them with what `uart_parse_options` reads when the console has options. | https://github.com/torvalds/linux v7.3 drivers/tty/serial/8250/8250_port.c serial8250_console_setup | verified: the function read whole in the file fetched at that tag; no patch under `deploy/kernel/runtime/patches/` names the file | 2026-11-29 |
| For a port without the magic multiplier, the 8250 driver allows speeds from `uartclk / 16 / UART_DIV_MAX` up to `(uartclk + uartclk / 100) / 16`; for a requested speed outside that range `uart_get_baud_rate` answers another speed, and `uart_set_options` still returns 0, so a serial console asked for a speed its port's clock cannot run starts at another speed with no error. | https://github.com/torvalds/linux v7.3 drivers/tty/serial/8250/8250_port.c serial8250_get_baud_rate, https://github.com/torvalds/linux v7.3 drivers/tty/serial/serial_core.c uart_get_baud_rate, https://github.com/torvalds/linux v7.3 drivers/tty/serial/serial_core.c uart_set_options | verified: the three functions read in the files fetched at that tag; every return of `uart_get_baud_rate` for a speed outside the range is another value, and `uart_set_options` returns 0 on every path. The clock (`uartclk`) of no box's port was read, so the top of the range on a given box is not known | 2026-11-29 |
| In Linux v7.3 the ARM PL011 driver's `pl011_console_setup` starts a `ttyAMA` console from 38400 baud, no parity, 8 bits and no flow control. When the port's vendor data does not set `fixed_options`, it replaces them with what `uart_parse_options` reads from the console's options, or, for a console with no options, with the speed, parity and bits `pl011_console_get_options` reads from a port that is already enabled. When the vendor data sets `fixed_options`, it takes the port's `fixed_baud` as the speed and does not read the console's options. In each case it hands the result to `uart_set_options`. | https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c pl011_console_setup, https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c pl011_console_get_options | verified: both functions read whole in the file fetched at that tag; no patch under `deploy/kernel/runtime/patches/` names the file. The row this one replaces gave the default as `9600n8` and did not name `fixed_options`; the source shows both were wrong | 2026-12-22 |
| In Linux v7.3 two vendor data entries of the PL011 driver set `fixed_options`: `vendor_sbsa`, the UART of Arm's Server Base System Architecture, and `vendor_qdt_qdf2400_e44`. For such a port `sbsa_uart_probe` sets `fixed_baud` to the device tree's `current-speed`, or to 115200 when the port has no device tree node, and `sbsa_uart_set_termios` reports that speed with 8 bits, no parity and no hardware flow control, whatever it is asked for. The driver writes no baud-rate register (`REG_IBRD`, `REG_FBRD`) and no line control register for such a port, at console setup, at startup or when the console writes, so the hardware keeps the speed its firmware set, and `fixed_baud` is only the speed the driver reports. A comment in `sbsa_uart_set_termios` says that the SBSA UART supports only 8 bits, no parity and 1 stop bit, without hardware flow control. | https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c vendor_sbsa, https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c vendor_qdt_qdf2400_e44, https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c sbsa_uart_probe, https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c sbsa_uart_pops, https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c sbsa_uart_set_termios, https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c sbsa_uart_startup, https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c pl011_hwinit, https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c pl011_set_termios, https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c pl011_console_setup, https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c pl011_console_write_atomic, https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c pl011_console_write_thread | verified: a search of the file fetched at that tag finds `fixed_options` set to true in those two entries only, and only `sbsa_uart_probe`, itself or through `qpdf2400_erratum44_workaround`, gives a port either entry, with the operations `sbsa_uart_pops`. The same file's only writes of `REG_IBRD` and `REG_FBRD` are in `pl011_set_termios`, which only the other operations table, `amba_pl011_pops`, names; the functions that write the line control register (`pl011_write_lcr_h`, `pl011_break_ctl`, `pl011_shutdown_channel`) are reached from that table only. `sbsa_uart_set_termios`, `sbsa_uart_startup`, `pl011_hwinit`, `pl011_console_setup`, both console write functions and `pl011_console_putchar` read: none writes either register. No patch under `deploy/kernel/runtime/patches/` names the file. The speed the firmware of a given box sets was not read | 2026-12-22 |
| In Linux v7.3 `pl011_console_setup` changes a console index at or above `UART_NR` to 0, and `amba-pl011.c` defines `UART_NR` as 14, so `ttyAMA0` to `ttyAMA13` keep their own index, and `ttyAMA14` and above name port 0 with no error. | https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c pl011_console_setup, https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c UART_NR | verified: the function and the definition read in the file fetched at that tag; no patch under `deploy/kernel/runtime/patches/` names the file | 2026-12-22 |
| In Linux v7.3 `pl011_console_setup` answers `-ENODEV` when no PL011 port is registered at the console's index, so a `ttyAMA` number below `UART_NR` that the box has no port for sets up no console, and is not changed to another port. | https://github.com/torvalds/linux v7.3 drivers/tty/serial/amba-pl011.c pl011_console_setup | verified: the function read in the file fetched at that tag; no patch under `deploy/kernel/runtime/patches/` names the file. What the 8250 driver does for a number below its own count with no hardware behind it was not read | 2026-12-22 |
| In Linux v7.3 the 8250 driver's `univ8250_console_setup` changes a console index below 0, or at or above `UART_NR`, to 0, and `8250.h` defines `UART_NR` as `CONFIG_SERIAL_8250_NR_UARTS`, which `x86_64_defconfig` sets to 32 and the arm64 `defconfig` sets to 8. With 8 ports, `ttyS8` and above name port 0 with no error. | https://github.com/torvalds/linux v7.3 drivers/tty/serial/8250/8250_core.c univ8250_console_setup, https://github.com/torvalds/linux v7.3 drivers/tty/serial/8250/8250.h UART_NR, https://github.com/torvalds/linux v7.3 arch/x86/configs/x86_64_defconfig, https://github.com/torvalds/linux v7.3 arch/arm64/configs/defconfig | verified: the function, the definition and the two `CONFIG_SERIAL_8250_NR_UARTS` lines read in the files fetched at that tag; no patch under `deploy/kernel/runtime/patches/` names the driver or a `defconfig` | 2026-12-22 |
| In Linux v7.3 `config SERIAL_AMBA_PL011` is a tristate that depends on `ARM_AMBA`, and `config SERIAL_AMBA_PL011_CONSOLE` is a bool that depends on `SERIAL_AMBA_PL011=y`; neither entry names an architecture, and only `arch/arm/mach-versatile/Kconfig` selects either. `config ARM_AMBA` is a bool with no prompt and no default, so it is set only when another symbol selects it, and nothing an x86 configuration can set selects it: no Kconfig file under `arch/x86` names `ARM_AMBA`, and two files outside `arch/` select it, `drivers/hwtracing/coresight/Kconfig` in `CORESIGHT`, which depends on `ARM` or `ARM64`, and `drivers/soc/renesas/Kconfig` in `ARCH_RZN1`, a bool with no prompt that only `ARCH_R9A06G032` selects, inside `if ARM && ARCH_RENESAS`. So on x86 a fragment that asks for the two PL011 symbols sets neither. | https://github.com/torvalds/linux v7.3 drivers/tty/serial/Kconfig, https://github.com/torvalds/linux v7.3 drivers/amba/Kconfig, https://github.com/torvalds/linux v7.3 arch/x86/Kconfig, https://github.com/torvalds/linux v7.3 drivers/hwtracing/coresight/Kconfig, https://github.com/torvalds/linux v7.3 drivers/soc/renesas/Kconfig | verified: the entries read, and every use of the three symbols found by a search of the 1943 `Kconfig*` files of `linux-7.3.tar.xz`, whose SHA-256 is the one `internal/appliance/kernelbuilder/worker.go` pins; the same search finds `select ARM_AMBA` in `arch/arm64/Kconfig`, the positive control. The first three files, fetched at the tag, are byte for byte those of the tarball. No patch under `deploy/kernel/runtime/patches/` names `AMBA`. The last sentence follows from these entries: the emitted configuration of an amd64 kernel was not read for either symbol | 2026-12-22 |
| Ze's kernels keep the `CONFIG_SERIAL_8250_NR_UARTS` of the `defconfig` they start from: `RunWorker` runs `make ARCH=<arch> defconfig` for the runtime and the installer kernel alike, with `arm64` or `x86_64` as the architecture, and no file under `deploy/kernel` names the symbol. The emitted configuration of the arm64 runtime kernel holds `CONFIG_SERIAL_8250_NR_UARTS=8`, `CONFIG_SERIAL_AMBA_PL011=y` and `CONFIG_SERIAL_AMBA_PL011_CONSOLE=y`. | internal/appliance/kernelbuilder/worker.go RunWorker, internal/appliance/kernelbuilder/worker.go workerArch, deploy/kernel | verified: the `make` calls of `RunWorker`, and `workerArch`, read; a search of `deploy/kernel` for `SERIAL` finds other serial symbols and not this one; the three values read by grep in the `config` of each of the five arm64 7.3 runtime kernels whose configuration the Mac's cache holds (`~/.cache/ze/runtime-kernel/`, keys `c860ed8b-5d7f6651`, `e0a36e96-7b397530`, `5e173f07-da6ddff0`, `e1aaea85-da6ddff0` and `027373e2-da6ddff0`). The emitted configuration of an amd64 kernel, and of an installer kernel, was not read for this symbol | 2026-12-22 |
| Gokrazy's vendored packer `writeBoot` copies `boot.scr` and `*.dtb` from the kernel package (`kernelGlobs`) onto the FAT16B boot partition, and embeds `systemd-bootx64.efi` and `systemd-bootaa64.efi` from `vendor/github.com/gokrazy/tools/third_party/systemd-250.5-1`. | vendor/github.com/gokrazy/tools/internal/packer/write.go writeBoot, vendor/github.com/gokrazy/tools/third_party/systemd-250.5-1/systemd.go | verified: `kernelGlobs`, `writeBoot` and `systemd.go` read | 2026-12-21 |
| `internal/thirdparty/fat` writes FAT16B filesystems with 512-byte sectors and 4 sectors per cluster (2048-byte clusters, bounded to ~128 MiB), which fits a boot partition holding kernel, initrd, EFI loader and U-Boot scripts, but cannot hold a 200+ MiB compressed appliance image in one FAT16B partition. | internal/thirdparty/fat/writer.go | verified: `sectorSize`, `sectorsPerCluster` and `clusterSize` constants read | 2026-12-21 |
| `internal/appliance/kernelbuilder/worker.go` walks `arch/arm64/boot/dts/` for `*.dtb` in `copyRuntimeOutputs` (not in `copyInstallerOutputs`), while `RunWorker` invokes `make ARCH=arm64 Image` (and `modules` for runtime) without a `dtbs` target. | internal/appliance/kernelbuilder/worker.go RunWorker, internal/appliance/kernelbuilder/worker.go copyRuntimeOutputs, internal/appliance/kernelbuilder/worker.go copyInstallerOutputs | verified: `makeArgs`, `copyRuntimeOutputs` and `copyInstallerOutputs` read | 2026-12-21 |
| `systemd-boot` 250.5 reads `/loader/loader.conf` (`default <entry>`, `timeout <seconds>`) and `/loader/entries/<entry>.conf` (`title`, `linux`, `initrd`, `options`) from the EFI System Partition to boot a Linux kernel and initrd automatically. | vendor/github.com/gokrazy/tools/third_party/systemd-250.5-1/systemd.go, https://github.com/systemd/systemd v250.5 docs/BOOT_LOADER_SPECIFICATION.md | unverified: upstream `systemd` v250.5 Boot Loader Specification docs were not fetched verbatim; reading them at tag `v250.5` and booting `.usb.img` in `./le test qemu installer-usb` under UEFI settles it | 2026-12-21 |
| GPT partition attribute bit 2 (`Legacy BIOS Bootable`, mask `0x04`) marks a GPT partition as bootable in U-Boot's EFI partition table reader (`part_get_info_efi` / `distro_bootcmd` / `bootstd`) alongside the EFI System Partition type GUID (`C12A7328-F81F-11D2-BA4B-00A0C93EC93B`). | https://source.denx.de/u-boot/u-boot master disk/part_efi.c | unverified: upstream U-Boot `disk/part_efi.c` and the UEFI GPT partition attributes table were not fetched verbatim; reading them at a pinned U-Boot tag and booting `.usb.img` in `arm64` `u-boot-qemu` settles it | 2026-12-21 |
| U-Boot's `booti` command boots an `arm64` Linux `Image` via `booti <kernel_addr> <initrd_addr or -> <fdt_addr>` (using `${kernel_addr_r}`, `${ramdisk_addr_r}` or `-`, and `${fdt_addr_r}` or `${fdtcontroladdr}`), and U-Boot's `extlinux` parser (`sysboot` / `bootmeth_extlinux`) accepts `label` blocks with `linux`, `initrd`, optional `fdt`, and `append` directives so placing `fdt` above the final `append` line leaves the kernel command line as the last line. | https://source.denx.de/u-boot/u-boot master doc/usage/cmd/booti.rst, https://source.denx.de/u-boot/u-boot master boot/pxe_utils.c | unverified: upstream U-Boot `doc/usage/cmd/booti.rst` and `boot/pxe_utils.c` were not fetched verbatim; reading them at a pinned U-Boot tag and booting both the `arm64` appliance image and `.usb.img` in `arm64` `u-boot-qemu` settles it | 2026-12-21 |
| U-Boot's legacy script image (`boot.scr`, `IH_TYPE_SCRIPT = 6`) starts with a 64-byte big-endian `legacy_img_hdr` (`IH_MAGIC = 0x27051956`, `IH_OS_LINUX = 5`, `IH_ARCH_ARM64 = 22`, `IH_COMP_NONE = 0`, CRC32 over header with `ih_hcrc = 0`, CRC32 over payload in `ih_dcrc`) followed by an 8-byte multi-image script-size prefix (`uint32_t len`, `uint32_t 0`) ahead of the plain-text script bytes (`ih_size = 8 + len`). | https://source.denx.de/u-boot/u-boot master include/image.h, https://source.denx.de/u-boot/u-boot master boot/image-board.c | unverified: upstream U-Boot `include/image.h` and `boot/image-board.c` were not fetched verbatim; reading them at a pinned U-Boot tag and booting a pure-Go `boot.scr` in arm64 `u-boot-qemu` settles it | 2026-12-21 |
| U-Boot's `distro_bootcmd` and `bootstd` (`bootmeth_extlinux`, `bootmeth_script`, `bootmeth_efi`) scan storage partitions for `/extlinux/extlinux.conf`, `/boot.scr`, and `/EFI/BOOT/BOOTAA64.EFI`, exporting `devtype`, `devnum`, `distro_bootpart`, and `prefix` to `boot.scr`, and `env import -t <addr> <size>` parses newline-terminated `KEY=VALUE` lines where `VALUE` may contain spaces and `=` (such as `bootargs=...`). | https://source.denx.de/u-boot/u-boot master doc/develop/bootstd/script.rst, https://source.denx.de/u-boot/u-boot master doc/usage/cmd/env.rst | unverified: upstream U-Boot docs were not fetched verbatim; reading them at a pinned U-Boot tag and running a QEMU arm64 `u-boot-qemu` boot and OTA test settles it | 2026-12-21 |
| gokrazy's `heartbeat` program, started with `-gus_server <address>`, posts the machine id, the host name, the model, the kernel and the list of packages (SBOM) to that server every minute. With the option empty, which is its default, it exits with status 125, which tells gokrazy not to start it again, and it opens no connection. It feeds no watchdog. | https://github.com/gokrazy/gokrazy a4a45a20149d cmd/heartbeat/heartbeat.go main, third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/cmd/heartbeat/heartbeat.go main | verified: the file read whole in the checked-in copy of the pinned version | 2026-12-22 |
| The pinned runtime's `supervise` starts a program that ended as a new process, except after status 0 or status 125, which both stop it. It waits 1 second before each new start and sets no limit on the number of starts. When the last restart request on its web page carried `supervise=once`, the next end of the program is final, whatever its status. It builds the environment from the one configured for the program, or from its own when none is configured, and adds `HOME`, and `PATH` and `USER` when they are not set. The first start also gets `GOKRAZY_FIRST_START`. Nothing that the ended process had set in its own environment reaches the new one. | third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/supervise.go supervise, third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/supervise.go isDontSupervise, third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/supervise.go stopstartHandler | verified: `supervise`, `isDontSupervise`, `restart` and `stopstartHandler` read whole. Nothing was run | 2026-12-31 |
| Ze's appliance configuration builds `heartbeat` into the image and passes it no option. | deploy/appliance/ze/config.json GokrazyPackages | verified: the file read; it lists the package and holds no `-gus_server` | 2026-12-22 |
