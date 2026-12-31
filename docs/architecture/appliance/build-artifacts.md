# Build artifacts: kernel and initrd resolution

An ISO build needs an installer kernel and an installer initrd. Operators used
to build both artifacts by hand and track their system-package dependencies.
`ze appliance kernel` and `ze appliance initrd` own that pipeline now.

<!-- source: internal/appliance/cmd_kernel.go -- installer kernel resolution -->
<!-- source: internal/appliance/cmd_initrd.go -- installer initrd resolution and cpio packing -->
<!-- source: internal/appliance/cache.go -- resolveCacheDir, downloadAndVerify, kernelCacheVariant, initrdCacheVariant -->

## Three-tier resolution

Each command tries the tiers in order and stops at the first success:

| Tier | Source |
|------|--------|
| 1 | XDG cache hit under `~/.cache/ze/` |
| 2 | Download from the release server, SHA-256 verified before caching |
| 3 | Local native Go build for the kernel and initrd |

A downloaded artifact is also copied into the `build/kernel/` build directory, so <!-- doc-links: ignore (build/kernel/ is an untracked local build output directory) -->
`ze appliance iso` finds it with no extra flag. `defaultISOKernelPath` checks
the XDG cache before the `build/kernel/` path, which makes a cached download visible to <!-- doc-links: ignore (build/kernel/ is an untracked local build output directory) -->
the ISO command automatically.

Download URLs come from `ze.appliance.kernel.url` and `ze.appliance.initrd.url`,
with compiled-in defaults. Partial downloads are removed rather than cached.

The download deadline covers the response body, not only the headers.
`defaultHTTPGet` transfers cancellation to the response body: its caller
must close that body after reading, which releases the request context.

## Decisions

- **Doctor checks test for the artifact, not for the build tool.** The artifact
  is the result; a build tool is one path to it. An operator who downloads
  pre-built artifacts gets clean doctor output with no Docker installed. Build
  tools are checked only when the build fallback is the tier in use, which for
  the runtime kernel means a cold cache.
- `ze appliance iso --check` calls the same resolution functions as the ISO
  build itself, so the readiness report cannot drift from the build.
- The build-host surface is registered by `internal/appliance`: kernel,
  initrd, appliance init/build/ISO, and PXE provisioning.
- Doctor checks register from the package `init()`, the same way the plugin
  doctor registers.
- Function variables (`httpGetFn`, `initrdMakeBuildFn`, and their siblings) make
  every tier testable with no Docker and no network.

<!-- source: internal/appliance/doctor_checks.go -- artifact presence checks and their hints -->
<!-- source: internal/appliance/register_doctor_codes.go -- doctor-appliance-no-signing-key registration -->

## Signed image artifacts and SPDX 2.3 SBOMs

Every `ze appliance build <name>` publishes four sidecar files beside
`ze-<timestamp>.img` using atomic staging-and-rename publication:

| Artifact | Purpose |
|----------|---------|
| `<img>.sha256` | Whole-image SHA-256 sidecar retained for `ze appliance iso` |
| `<img>.spdx.json` | SPDX 2.3 JSON SBOM listing every Go module (with version and SHA-256 sum) read from the Go build info of ELF binaries in the SquashFS root plus the runtime Linux kernel version |
| `<img>.statement` | Exact-bytes JSON `ze-image-statement-1` binding appliance name, arch, monotonic UTC `issued` timestamp, whole-image and `readPushImage` partition (`root`, `boot`, `mbr`) digests/sizes, and `<img>.spdx.json` SHA-256 |
| `<img>.statement.sig` | OpenSSH 70-column armored SSHSIG (`ecdsa-sha2-nistp384` or `ssh-mldsa-87`) over `<img>.statement` under namespace `ze-image@ze-software.net` |

Host `ze doctor` includes the `appliance-signing-key` pre-config check
(`doctor-appliance-no-signing-key`), scanning every initialized instance under
the appliance directory and warning with `Fix: ze appliance key generate <name>`
whenever `secrets/image-signing.pub` is missing or holds no valid
`ecdsa-sha2-nistp384` or `ssh-mldsa-87` public key. Both local-key and
SSH-agent-key instances satisfy this check. `WriteBinarySBOM` exports the same
pure-Go `debug/buildinfo` SPDX 2.3 builder with an explicit deterministic
`createdAt` timestamp so `./le build release` emits byte-identical per-binary
`ze_<tag>_linux_<arch>.spdx.json` SBOMs without external tools.
<!-- source: internal/appliance/sbom.go -- writeImageSBOM, WriteBinarySBOM, inspectSquashFSRoot -->
<!-- source: internal/appliance/statement.go -- writeImageStatement, verifyImageStatement -->
<!-- source: internal/appliance/doctor_checks.go -- checkApplianceSigningKeys -->

## Trap

**Cache invalidation for downloads is manual.** There is no staleness check and
no expiry. The kernel cache variant folds in registry-derived hashes so a
profile, config, manifest, or builder change invalidates a stale kernel; a
plain download has no such signal.

## The runtime kernel the appliance image boots

The runtime target has two tiers, not three: its cache entry, else a native
build on a host of the target's architecture. It has no download tier.
`ze appliance build` and `./le build gokrazy` resolve it for the image's
architecture through the same resolver as `ze appliance kernel --target
runtime`, so a warm cache starts no container or VM and a cold one builds and
caches the kernel first. A cold cache for another architecture than the
host's is refused before any build starts, because a kernel built elsewhere
fills that host's cache, never this one. `ze appliance build` refuses it
before it writes anything (`runtimeKernelReachable`): the error names the cache
path, the two moves that work, building the image on a host of that
architecture or setting `image.arch` to the host's in the appliance's own
config file, and ends with the `./bin/ze-host appliance --dir <dir> build <name>` command
on its own line. An appliance that names a hardware model gets the first move
alone (`forModel`), because the model fixes the architecture. The other host does
not hold the appliance, so that error ends with the `export`, `import` and
`build` commands, and names a config-base file that the archive does not hold.
`./le build gokrazy` asks the same question before it
resolves the kernel (`GokrazyRuntimeKernelReachable`), and its refusal ends
with `GOARCH=<host> ./le build gokrazy <args>`, with each argument quoted for
the shell. A bare `ze appliance kernel --target runtime` for that
architecture ends with the kernel command to run on a host of it. An
architecture Ze builds no kernel for at all (`kernelbuilder.SupportedArches`,
the arches the Docker backend names a platform for) never reaches a host's
cache or builder. `ze appliance kernel --arch` refuses it first, ending with
`./bin/ze-host appliance kernel --target <target> --arch <host>`; the appliance config's
`image.arch` is refused when the config is validated, which
`ze appliance build <name>`, `ze appliance kernel <name>`,
`ze appliance iso <name>` and `ze appliance init --config <file> <name>` do
before they read the arch, each naming the config file and ending with the
`"image": {"arch": "<host>"}` line to set, or, when `image.model` names a
hardware model, with the model's architecture to set in place of the host's; and
`./le build gokrazy`, whose
`GOARCH` arrives unchecked, is refused by `runtimeKernelReachable` before the
cache is asked, ending with the `GOARCH=<host>` command. Each refusal names
the arches Ze builds and offers only the host's own, never a host of the
unsupported one. The host's
architecture is declared once, `kernelbuilder.HostArch`, and the arch check
(`kernelbuilder.CheckArch`) runs before the installer firmware is fetched. When
the architecture came from the config of a named appliance,
`ze appliance kernel <name>` offers no kernel of this host's architecture for the
installer target. It ends with the command that builds the appliance's kernel on the other host
(`forConfig`). A cold cache that cannot build on this
host, for example with no network for the kernel.org tarball, fails with the
cache path and the command that fills it here.
<!-- source: internal/appliance/cmd_iso.go -- resolveISOInput -->
<!-- source: internal/appliance/config.go -- checkArchAgainstModel, modelRefusal -->
<!-- source: internal/appliance/cmd_init.go -- runInit -->
<!-- source: internal/appliance/cmd_kernel.go -- resolveRuntimeKernel, runtimeKernelReachable, forModel, forConfig, runKernel -->
The image's kernel package is assembled from the keyed cache entry, never from
the operator's `tmp/kernel/build` stage. Library resolution takes an explicit
source root: profiles, shared includes, manifests, patches and builder sources
are read there, while cache hashes retain repository-relative labels so the
checkout's absolute path does not change the key. Requirement enforcement keeps
selected-root absolute manifest paths; it cannot read a decoy in the caller's
working directory. The Linux release stays the binary's own, because its source
digest is compiled in with it, so `RuntimeKernelTree` refuses a selected root
whose `internal/appliance/kernel.version` pins another release rather than build
one release from another's config.

A warm library lookup does not materialize a shared output. A cold build of a
key runs under that key's lock, the file `.<entry>.lock` beside the entry
(`flock`), held from the cache check to the publication: a second run that asks
for the same key waits, names the pid it waits for, then finds the entry the
first published and reuses it, so one set of inputs is built once. The builder
writes into a staging directory `.<entry>.staging-<random>` in the cache
namespace itself, on the entry's filesystem. After the builder returns, the
resolver validates the emitted kernel, modules and requirements, then publishes
the staging directory by one `os.Rename` onto the entry. Until that rename no
entry exists, and after it the entry is whole, so no timeout, kill or later
failure leaves a partial entry, and a reader that sees `vmlinuz` sees a
complete tree. A staging directory that fails validation is removed. A builder
error does not prove every Docker writer stopped, so that run keeps its staging
directory and names its path. The next build of the key, holding the lock,
reclaims every staging directory an earlier run left. One whose build finished
(the provenance record the builder writes last is there, and the tree
validates) is published instead of being built again, so a run killed between
the end of the build and the rename loses nothing. Every other one is removed;
one that cannot be removed is reported with the command that removes it, and
skipped. An entry path that exists without `vmlinuz` is a partial tree left by
the copy-based publication this replaced, and is removed under the lock before
the rename.
<!-- source: internal/appliance/runtimekernel_publish.go -- publishRuntimeKernel, reclaimRuntimeKernelStaging, installRuntimeKernel, lockRuntimeKernelEntry -->
<!-- test: internal/appliance/runtimekernel_publish_test.go TestRuntimeKernelPublishIsAtomic, TestRuntimeKernelPublishAdoptsAFinishedBuild, TestRuntimeKernelConcurrentResolvesBuildOnce -->

The builder returns only after container teardown, ownership repair, and
`fstrim` on VM-backed Docker daemons (`runDocker`, `kernelbuilder/driver.go`).
For runtime kernels, `RunWorker` stages build metadata in the output directory
before it deletes the temporary workspace. That metadata records
`include/config/kernel.release`, `include/generated/compile.h`,
`include/generated/utsversion.h`, the `vmlinux` ELF `NT_GNU_BUILD_ID`, and the
SHA-256 digests of `config` and `vmlinuz`. It also records ordered patch
metadata from `patches/series` with explicit `CVE:`, `Upstream-Commit:`, and
`Security-Backport:` headers only. It never infers backports from the kernel
version.

`Build` adds the verified upstream source URL, SHA-256, `source-revision`
(`v<upstream>+sha256:<hex>`), backend, and profile. It publishes
`kernel-manifest.json` (`schema-version: 1`) atomically beside `vmlinuz` and
`config`, removes the staging file, and calls `writeProvenance` last.
`kernel.version` therefore remains the final atomic completion marker checked by
`runtimekernel_publish.go`. A kill during those steps leaves a staging directory
with no provenance, which the next build removes and builds again. A build runs
only from an explicit command, never inside a test deadline, so only an
operator's interrupt can land there.
<!-- source: internal/appliance/kernelbuilder/manifest.go -- KernelManifest, writeWorkerManifestMetadata, writeKernelManifest, computeSourceRevision -->
<!-- source: internal/appliance/kernelbuilder/driver.go -- Build -->
<!-- test: internal/appliance/kernelbuilder/manifest_test.go TestWriteKernelManifestMatchesBuildArtifacts -->

### A test boots the cached kernel

A test, a record run or a lab never builds a kernel or an image. It reads the
entry through `CachedRuntimeKernelTree`, under the same key `RuntimeKernelTree`
builds, and on a cold cache refuses before anything starts: the refusal names
the entry's path and ends with the one command that builds it, which runs on
its own, outside any test deadline. The le callers name
`./le setup docker host build arch <arch>`, which builds the kernel when it is
missing and then the docker-host image that boots it: `setupdockerhost.CachedRuntimeKernel`
and `setupdockerhost.CachedImage`, which the docker-lab lab and command
branches, the one-CI route, the VPN kernel proof, `./le feature run` and
`./le rfc record` use. `./le rfc record` asks before its first observation
(`observationRunner.requireCachedGuest`), and refuses a `kernel <path>` whose
bytes are not the cached kernel's. Explicit build commands keep building:
`ze appliance kernel`, `ze appliance build`, `./le build gokrazy` and
`./le setup docker host build`.

The QEMU appliance proofs (the installer, ISO, OTA, Ventoy and config-push
proofs, hugepages, crash capture, MPLS boot and hostname) spawn
`ze appliance build`, whose kernel lookup is `RuntimeKernelTree` and would
build a missing kernel. Each asks the cache first through
`requireCachedRuntimeKernel` (`internal/le/test/qemu/appliance_kernel.go`)
before its first `ze appliance` spawn (the installer proofs before their host
ze build too), and on a cold cache refuses with
the entry's path and `buildhostdriver.RuntimeKernelBuild`'s command:
`./le build host-driver`, then `./bin/ze-host appliance kernel --target runtime
--arch <arch>`. The appliance image those proofs boot is still built in the
run: it carries the run's own seed, credentials and boot settings (a hugepage
reservation, a crash reservation, an MPLS or hostname seed), so it is the run's
artifact, and no cache key could serve it to another run.
<!-- source: internal/appliance/runtimekernel_cached.go -- CachedRuntimeKernelTree, coldRuntimeKernel -->
<!-- source: internal/le/setup/docker/host/build.go -- CachedRuntimeKernel, builder.cachedImage -->
<!-- source: internal/le/test/qemu/appliance_kernel.go -- requireCachedRuntimeKernel, runtimeKernelBuildCommand -->
<!-- test: internal/le/test/qemu/appliance_kernel_test.go TestColdRuntimeKernelRefusesBeforeTheApplianceBuild, TestEveryApplianceImageProofRefusesAColdKernelFirst -->
<!-- source: internal/le/test/qemu/dockerlab_command.go -- dockerLabInputs, CheckDockerLabInputs, GuestRuntimeKernel -->
<!-- source: internal/le/rfc/discriminate_guest.go -- observationRunner.requireCachedGuest -->
<!-- test: internal/appliance/runtimekernel_publish_test.go TestCachedRuntimeKernelTreeRefusesColdCache -->
<!-- test: internal/le/setup/docker/host/build_cached_test.go TestDockerHostCachedImageRefusesAColdImage -->
<!-- test: internal/le/rfc/discriminate_guest_cached_test.go TestRecordRefusesAColdGuestBeforeObserving, TestRecordPreflightAsksOnlyAGuestRun -->

A successful installer or runtime kernel build preserves older cache entries
and staging directories owned by other runs. Active VMs and retained comparisons
can still need those entries. The explicit `--evict-cache` action remains separate
from publication. It selects entries by recency and age, without checking owners,
active readers or retained comparisons. Confirm those entries are disposable
before requesting it.
<!-- source: internal/appliance/cmd_kernel.go -- runKernel, resolveInstallerKernel, resolveRuntimeKernel -->

Only explicit `ze appliance kernel --target runtime` materializes the documented
`tmp/kernel/build` stage after resolution. Cache-print and cache-eviction actions
do not materialize it. There is no public output-path option. The stage is a
copy of the published cache entry, which the copy never changes.
<!-- source: internal/appliance/runtimekernel.go -- RuntimeKernelTree, ImageRuntimeKernelTree -->
<!-- source: internal/appliance/cache.go -- kernelCacheVariantFor, cacheFileHashPaths, copyTree -->
<!-- test: internal/appliance/runtimekernel_ownership_test.go TestRuntimeKernelLibraryWarmPreservesRequestedKernel, TestRuntimeKernelLibraryColdOwnsOutput -->
<!-- test: internal/appliance/runtimekernel_root_test.go TestRuntimeKernelExplicitRootOwnsManifestEnforcement, TestRuntimeKernelCacheIdentityIgnoresCheckoutPrefix, TestRuntimeKernelCLIAloneMaterializesStage -->

`ze doctor` reports a host that cannot produce this kernel, as the warning
`doctor-appliance-runtime-kernel`. The kernel builds only on a host of its own
architecture, so the check asks about this host's: it passes when the cache
entry the resolver would serve holds its `vmlinuz`, and otherwise when the
cold build has a builder: Docker, or QEMU with Go and a hardware accelerator
this host can use (the same choice a build makes, `kernelbuilder.SelectBuilder`).
Otherwise the warning carries the builder's own reason, for example a QEMU that
lists `kvm` on a host whose `/dev/kvm` cannot be opened, then names the cache
entry and the `ze appliance kernel --target runtime --arch <arch>` command to
run once the builder can run. Run outside the Ze source tree,
where the kernel config cannot be read, the check warns rather than pass.

`ze doctor` also reports, as the warning `doctor-appliance-go-toolchain`, a
host whose `go` cannot compile the image: no `go` on `PATH`, or one older than
the `go` directive in `go.mod`. It asks `CheckGoToolchain`, the question
`ze appliance build` asks before it starts, so a host with Docker and an old
`go` is told before a build rather than after its kernel. Outside the Ze source
tree it cannot read `go.mod`, and says to run from the top of the tree. A
`go.mod` that belongs to another module is refused the same way: its `go`
directive says nothing about the `go` Ze needs. Ze's module path is read from
the appliance package's own import path, never from the file being judged.

<!-- source: internal/appliance/doctor_checks.go -- checkGoToolchain -->
<!-- source: internal/appliance/gokpreflight.go -- CheckGoToolchain -->

### Free space before a Docker kernel build

A Docker kernel build that runs out of disk does not fail cleanly: it fills the
store the daemon writes into, fails twenty minutes in, and names a content blob
rather than the disk. So `runDocker` measures free space before it builds the
builder image, and refuses below 40 GiB (`kernelBuildFreeBytesMin`). The figure
is one measurement, rounded: on 2026-09-02 an arm64 runtime build died part way
through `drivers/` with 13G in its build volume and 41G in use under the
daemon's root.

What it measures is the host filesystem that receives the build's writes:

| Host | Path measured | Why |
|------|---------------|-----|
| macOS | `~/.colima`, else `~/Library/Containers/com.docker.docker` | The daemon runs in a VM whose whole disk is one sparse file there; `/var/lib/docker` is a path inside the guest |
| Linux | The daemon's own root, from `docker info --format {{.DockerRootDir}}` | The data root is configurable, and a host that moved it keeps an empty `/var/lib/docker` on a small root disk |
| Linux, daemon not answering | `/var/lib/docker` | The default; the refusal says the daemon could not name its root, and why |

`docker info` is bounded at fifteen seconds. With `DOCKER_HOST` pointing at a
remote daemon, the path that daemon names is measured on this host, which is
the wrong machine; the guard does not detect that case. When no layout matches,
the build prints that free space was not checked and goes on, rather than read
as measured.

The refusal names both numbers, the path and why it was chosen, then two
commands on their own lines: `df -h <path>` to check the reading, and the same
kernel build with `--builder qemu`. The QEMU backend writes its build tree under
`tmp/qemu` in the checkout and has no free-space check of its own. On a VM-backed
daemon the space a build used is handed back to the host afterwards, pass or
fail (`reclaimBuildSpace`), because the VM's sparse disk never shrinks on its
own.
Both the build worker and the output-ownership repair container must first be
confirmed removed; an unknown or failed container teardown refuses reclaim.

<!-- source: internal/appliance/kernelbuilder/space.go -- kernelBuildFreeBytesMin, dockerStoreHostPath, dockerRootDir, checkKernelBuildSpace, kernelBuildSpaceError, reclaimBuildSpace -->

The kernel cache variant hashes the inputs that decide a kernel's bytes, and
nothing else. A cold rebuild costs about thirty minutes per arch, so an edit
that changes no kernel must keep the cache. The key covers:

| Input | Why it decides the bytes |
|-------|--------------------------|
| The kernel version | It names the cache entry; the tarball's SHA-256 pin sits in `kernelbuilder/worker.go` |
| The target, arch and profile | They select the config, and the target decides whether the kernel carries modules (`targetModules`, `recipe.go`) |
| The backend, `docker` or `qemu` | The Docker image compiles with Debian bookworm's gcc, the QEMU guest with Alpine 3.21's, so the two build different bytes from one tree. The `--builder` value names it; with none, the backend a build here would choose (`kernelbuilder.PreferredBackend`: Docker when installed, else QEMU) |
| The profile's config fragments, `.require` manifests, and the target's patch series | They are the config and the source the kernel is built from |
| Every file under `deploy/kernel/builder` | The container definition (toolchain and packages), the worker's `main`, and the shared fragments |
| The `kernelbuilder` files named in `kernelbuilder.BuildSources` | `worker.go` is the build, and holds the `hardware-kms` firmware pins (`hardwareKMSFirmware`: each blob's linux-firmware commit and SHA-256, checked before the blob is compiled in), so a re-pin moves the key (`kernel-profiles.md`). `recipe.go` holds what the host hands it: the `Request` type, the `docker build` and worker-container `docker create` argv, the worker's `go build` argv and environment, the QEMU guest's Alpine release, packages and command line, the request defaults and normalisation, and the provenance record. `manifest.go` extracts and publishes `kernel-manifest.json` deterministically from verified kernel build inputs only (no repo git HEAD or host-side declarations) |
| Every Ze package those Go files import, followed transitively | The worker and the recipe run that code |

The other `kernelbuilder` files are host-side: they select a backend, probe the
accelerator, measure free space, and word refusals. An edit there keeps every
cached kernel. The rule follows: code that changes what the build produces goes
in a `BuildSources` file, never in a host-side one.
The guard runs both ways. `TestKernelCacheKeyCoversEveryBuildInput` type-checks
the package and refuses a `BuildSources` file that uses anything a host-side
file declares (a function, variable, constant, type, method or field), an
`init` outside them, and a hashed file whose Ze import is not hashed.
`TestHostSideNeverWritesTheRequest` refuses a host-side file that assigns to
or increments a `Request` or a `Request` field (a pointer-receiver method's body
included), takes a pointer into one, builds a `Request` of its own, or passes
`sshRun` a guest command that is not `guestBuildCommand(...)` itself.
`TestRunDockerArgvAndOwnershipRepair` and `TestBuildGuestWorkerTakesTheRecipe`
check the Docker and worker builds' argv and environment as they reach the
`runCommand` and `runWorkerBuild` seams, and no further.
`TestKernelCacheKeyIgnoresHostSideEdits` edits each host-side file and checks
the key holds, then edits each `BuildSources` file and checks it moves.

The return direction is checked only for those syntactic writes and those
seams. These host-side channels reach the build with no guard, and a change
through any of them builds different bytes under an unchanged key (each shown
by a mutation that left every guard green, review rounds 4 and 5, 2026-10-10
and 2026-10-11). The table lists what those mutations found; it is not a bound
on what the guard misses:

| Unguarded channel | Where |
|-------------------|-------|
| Arguments the real `runCommand` appends to the `docker` argv | `kernelbuilder/driver.go` |
| Environment `runWorkerBuild` adds, or inherits from the host through `os.Environ` (`GOFLAGS`, `GOEXPERIMENT`, `GOAMD64`), when it compiles the worker | `kernelbuilder/qemu.go` |
| A `Request` slice changed through an alias or a call rather than an assignment to the field (`f := req.Fragments; f[0], f[1] = f[1], f[0]` in `runDocker`, `slices.Reverse` or `slices.Sort` on `req.Fragments`, `copy` into it) | any host-side file |
| The host-computed arguments passed to `guestBuildCommand` (`workerRel`, `shares`, or a `req` rewritten at the call): the `sshRun` check matches the callee's name only | `kernelbuilder/qemu.go` |
| The body of `sshRun`, which can rewrite or extend the command it is given before `ssh` runs it | `kernelbuilder/qemu.go` |
| The bootstrap commands sent over the QEMU serial console before `sshRun` (network setup, `resolv.conf`, `apk add openssh`) | `kernelbuilder/qemu.go` |

`plan/journal/stale-artifact-reused.md` records them. Until a guard covers
them, an edit to one of these channels owes a removal of the cache entry by
hand (`--print-cache-dir`, below).

A key that cannot be computed (a patch directory, a config fragment or a
builder source that cannot be read) is refused with its fix, never replaced by
a shorter key every config would share.

The key does not cover what each backend fetches from upstream, so the
toolchain floats under one key:

| Input not in the key | What drifts |
|----------------------|-------------|
| `FROM golang:1.27-bookworm` and `FROM debian:bookworm-slim` in `deploy/kernel/builder/Dockerfile` | Tags, not digests: a rebuilt image brings a new Go or Debian point release |
| The packages `apt-get install` takes in the image, and `apk add` in the QEMU guest | No versions pinned: gcc, binutils and the rest move with the distribution |
| The Alpine ISO | Its SHA-256 is fetched beside it (`fetchPublishedChecksum`), not pinned in the tree |

The backend in the key is the one the lookup names, so each backend's kernel
has an entry of its own. A lookup with `--builder` is served only that
backend's entry. The image build, `./le build gokrazy`, the `ze doctor` check
and every test, record run and lab look the runtime kernel up with no builder:
they try the entry of the backend a build here would choose
(`PreferredBackend`, Docker when its client is on `PATH`), then the other
backend's entry of the same two input hashes (`runtimeKernelBackends`). Both
backends compile the same inputs, so a kernel built with the other
`--builder`, for example `--builder qemu` on a Mac whose Colima VM cannot
build the Docker one, is served rather than built a second time
(`ai/META-DECISIONS.md`, "Test systems and labs"). The preferred entry wins when
both exist, and a miss on both builds the preferred one. The installer kernel
is not resolved this way: the ISO still finds no installer kernel that the
other `--builder` built.

`plan/journal/stale-artifact-reused.md` records each row. To rebuild against
the current upstream, remove the cache entry that
`ze appliance kernel --target <target> --print-cache-dir` prints. For the
runtime kernel with no `--builder`, that is the entry the lookup is served
from, the other backend's when only it holds a kernel, and the preferred
backend's when neither does; `--evict-cache` keeps both backends' entries of
the current inputs (`servedKernelCachePath`, `servableKernelCachePaths`).

<!-- source: internal/appliance/runtimekernel.go -- RuntimeKernelTree -->
<!-- source: internal/appliance/cmd_kernel.go -- resolveRuntimeKernel -->
<!-- source: internal/appliance/cmd_kernel.go -- servedKernelCachePath, servableKernelCachePaths -->
<!-- test: internal/appliance/runtimekernel_cli_backends_test.go TestKernelPrintCacheDirNamesTheServedEntry, TestKernelEvictCacheKeepsEveryServableEntry -->
<!-- source: internal/appliance/runtimekernel_cached.go -- CachedRuntimeKernelTree, runtimeKernelBackends, publishedRuntimeKernel -->
<!-- test: internal/appliance/runtimekernel_backends_test.go TestCachedRuntimeKernelTreeServesEitherBackend, TestRuntimeKernelTreeAdoptsTheOtherBackendsBuild -->
<!-- source: internal/appliance/doctor_checks.go -- checkRuntimeKernel -->
<!-- source: internal/appliance/kernelbuilder/driver.go -- SelectBuilder -->
<!-- source: internal/appliance/cache.go -- kernelBuilderSources -->
<!-- source: internal/appliance/kernelbuilder/recipe.go -- BuildSources -->

## The docker-host image cache

`./le setup docker host build` keeps its own cache under
`~/.cache/ze/docker-host/`: `downloads/` holds each pinned input checked
against its sha256, `<arch>/static-<key>/` the static OpenSSH, sudo and
iptables binaries the builder container made, and `<arch>/<key>/docker-host.img`
the image. `deploy/appliance/docker-host/binaries.json` is the pin file: the only home of
every third-party URL, version and sha256 the image carries, and of the builder
image digest. The key covers the pins, the runtime kernel key and the source
of every path that shapes the image, so a change to any of them builds a new
entry instead of reusing a stale one (`docker-host.md`, "Building the image").

<!-- source: internal/le/setup/docker/host/build.go -- digestRoots, sourceDigest -->
<!-- source: internal/le/setup/docker/host/pins.go -- LoadPins, ImageKey -->

## The VPP runtime bundle cache

`./le build vpp bundle` caches the self-contained VPP v26.06 + DPDK 26.03
runtime archive under `~/.cache/ze/vpp-bundle/v26.06-<arch>-<key>/` (preserved
by cleanup in `KernelCacheNamespaces`). That command follows the same two-tier
policy as the runtime kernel: a cache hit reuses the published entry without
starting Docker (`cached: true`), while a miss builds natively on a host of the
target architecture (no emulation). Tests never invoke the
builder and refuse cold caches first (`internal/le/test/qemu/vppbundle.go`).

Measured `linux/amd64` figures (DPDK `DPDK_MACHINE=generic`,
`-DVPP_BUILD_NATIVE_ONLY=OFF`, 16 configured plugins, verified on key
`e1d1cc77bbff453af86b9add560e22970bde15e9bb66e1881b3d152514ceecfb`):

| Artifact / Image Metric | Measured Size | Budget / Note |
|-------------------------|---------------|---------------|
| `vpp-bundle.tar.zst` (packed) | `17,730,609` B (`17.73` MB / `16.91` MiB) | Far below 500 MB self-update cap |
| Bundle unpacked (`bin/`, `lib/`, `licences/`, `manifest.json`) | `87,361,397` B (`87.36` MB / `83.31` MiB) | 73 entries (`71` files + symlinks in manifest) |
| Appliance root SquashFS (`./le test qemu vpp-bundle`) | `188,744,998` B (`180.0` MiB) | `524,288,000` B (500 MiB) root partition (36.0%) |

<!-- source: internal/appliance/vppbundle.go -- PublishVPPBundle, ValidateVPPBundleDir -->

### The ready-built bundle

A download fills the same entry. `PinnedVPPBundle` reads the pin of the release
build, `deploy/release/vpp-bundle.json`, and answers it only when its bundle key
equals the key of the checkout. `Download` fetches the manifest, the archive and
the source archives, and checks each SHA-256. It publishes through
`PublishVPPBundle`, so an entry is whole whichever way it was filled.

Two commands download. `./le setup install` and `./le setup tools` do on Linux,
for the host's architecture. `./le build preview run` does on any host, for both
architectures. With no pin, or a stale one, both name `./le build vpp bundle` and
never start it: setup goes on without VPP, and the preview is refused.
<!-- source: internal/appliance/vppdownload.go -- PinnedVPPBundle, PinnedVPPDownload.Download -->
<!-- source: internal/le/setup/vppbundle.go -- Setup.visitVPPBundle -->
<!-- source: internal/le/build/preview/vpp.go -- stageVPP -->
<!-- test: internal/appliance/vppdownload_test.go TestVPPDownloadPublishesThePinnedBundle, TestVPPDownloadRefusesOtherBytes -->

### Embedding the bundle in a local build

On Linux, `./ze` embeds the cached bundle and copies nothing into the checkout.
The launcher asks `internal/le/build/vpp/overlay`, which writes a file for the
`-overlay` option of the Go build under `bin/`. The file maps the two paths that
`internal/component/vpp/bundle_embed.go` embeds onto the cache entry. The build
adds that option and the `ze_vpp_runtime` tag. With no usable bundle the build
line is the plain one, and standard error says that this ze has no VPP. The
nightly preview compiles with the same overlay file, in a temporary directory,
and refuses to go on without a bundle (`BuildDaemon`). The
release build and the deployment tests still stage a copy of the tree.
<!-- source: launcher-lib -- launcher_find_vpp, launcher_build -->
<!-- source: internal/le/build/vpp/overlay/main.go -- noVPPMessage -->
<!-- source: internal/appliance/vppoverlay.go -- WriteVPPOverlay, VPPEmbedPaths -->
<!-- source: internal/le/build/compile/daemon.go -- BuildDaemon, withOverlay -->
<!-- test: internal/le/build/vpp/overlay/main_test.go TestLauncherEmbedsTheCachedVPP, TestGoEmbedReadsTheOverlay -->

## Related

- `kernel-profiles.md` for what goes into a kernel build
- `installer-initrd.md` for the initrd cache-key trap around build tags
- `iso-installer.md` for the consumer of both artifacts
