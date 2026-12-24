# Linux, QEMU and the Appliance

**When:** writing Linux-only code, finding Linux or a library cannot do what a feature needs, bumping the kernel or an appliance dependency, or changing the initrd
**Severity:** blocking
**Related:** completion, testing, git-safety

## Directives

**Test Linux-only paths inside QEMU against Ze's runtime kernel — never skip them for lack of hardware or hide them behind `skip-os`.**
- **Build tags and markers:** use `//go:build integration && linux` for tests touching the kernel (bare `linux` only for Linux-only types with no syscall), `t.Skip` when a prerequisite is absent, virtual devices instead of physical hardware, and add every new integration package to `integrationPackages` in `internal/le/test/qemu/alltests.go` (update `run.go` and `alltests.go` together when VM contracts change). For `.ci` tests hitting real kernel features, mark `option=needs-linux` (and `caps=` when unprivileged CI lacks the capability) — never `option=skip-os:value=darwin`, which runs the test unprivileged on Linux CI where it fails. `caps=` moves coverage to the scheduled QEMU nightly (`TestCapabilityGatedTestsHaveANativeVMHome`), which is advisory, so run focused QEMU locally and report the full pass. Give every registered `./le test qemu` or `./le test integration` action a real caller (`docs/architecture/testing/ci-workflows.md`, `docs/architecture/testing/qemu-integration.md`).
- **Runtime kernel, always:** boot Ze's staged runtime kernel through `./le test qemu docker-lab kernel <vmlinuz> harness command "<command>"` (or `./le test qemu run kernel <vmlinuz> command "<command>"` for guests not yet off Alpine). Both refuse any kernel other than `internal/appliance/kernel.version`; stock Alpine proves nothing about Ze.
- **Dataplane counters:** a counter tied to remote-peer state (such as `ip xfrm`) stays zero on self-addressed traffic. Send traffic over real remote-peer egress (two netns, VMs, or containers), include a positive control, and prefer the receiver's inbound counter over the sender's outbound counter.

**Every VM and test guest MUST run Ze's own system (its kernel and base as the appliance builds them) and MUST NOT be built on Alpine (`ai/META-DECISIONS.md`).** For any guest still booting Alpine, an Alpine-only problem is out of scope: fix it by moving that guest to Ze's system — never ask Thomas about it and never work around it in Ze, tests, or harnesses.

**Record Linux or library limits once in `docs/architecture/linux-limitations.md`** with the source file, function, quoted line, and kernel/module version read (mark `unverified` if you could not read the source, naming what settles it). RFC gap notes, guides, comments, and errors cite the entry ID instead of restating it. When bumping `internal/appliance/kernel.version` or a named module, re-read every affected entry and update its `Checked` line so `TestLinuxLimitsCheckedAtShippedVersions` (`internal/appliance/linux_limits_test.go`) stays meaningful.

## Interop Labs and Docker-Based Tests Need a QEMU Runner Too

**Pair every host-kernel Docker interop lab with a QEMU runner in the same change.** Docker Desktop and colima VMs lack host-kernel features, so Docker-only labs cannot run on a dev machine. Build:
1. A native netns lab under `internal/le` (Ze and peer daemon in separate netns joined by veth, no Docker), registered under `./le test deployment` or `./le test qemu` and listed in `docs/architecture/testing/qemu-integration.md`.
2. The same packaged peer where Alpine supplies it (`packages` on `./le test qemu run`), or Ze's docker-host image via `./le test qemu docker-lab`.
3. Ze's runtime kernel, adding every required `CONFIG_*` symbol to `deploy/kernel/runtime/runtime.config` and `deploy/kernel/runtime/runtime.require` so silent demotion to `=m` fails the build. Never use a stock Alpine kernel probe to skip `--kernel`.

## Initrd: Prefer Procfs/Sysfs Over External Commands

**Keep the installer initrd pure Go and never cross-compile host binaries.** `cmd/ze-installer` runs as a single static PID 1 binary with zero external tools (no busybox, no `exec.Command`): read `/proc` and `/sys`, use in-process Go replacements (`docs/architecture/appliance/installer-initrd.md`), isolate unavoidable syscalls in `_linux.go` helpers testable behind fakes, and verify with `./le test qemu installer`. Apply `GOARCH=<target>` only when building target binaries (or `ze appliance initrd`), never host tools like `bin/ze-host`.

## Appliance Dependency Bumps

**Bump vendored gokrazy pins through the runbook — never dismiss alerts, merge bot PRs, run `go mod vendor`, hand-edit `go.sum`, or `rm -rf third_party/gokrazy/modcache`.** (60 tracked init files live inside `third_party/gokrazy/modcache/.gitignore`.) Always download with `GOFLAGS=-modcacherw`, delete only named `@version` directories plus matching `cache/download/` files, and treat unexpected directories (like `ze@v0.0.0-...` or off-pin versions) as network-resolution defects to fix rather than noise. Keep pseudo-versions until upstream cuts a tag.

1. Fetch the candidate `.mod` from `proxy.golang.org` and confirm it requires the fixed dependency.
2. Bump the version in all 6 builddir modules under `deploy/appliance/ze/builddir/` (`gokrazy`, `cmd/{dhcp,ntp,heartbeat,randomd}`, and the `replace` RHS in `serial-busybox`; `ze.invalid/kernel` pins nothing). <!-- doc-links: ignore (cmd/{dhcp,ntp,heartbeat,randomd} are gokrazy submodules under deploy/appliance/ze/builddir/github.com/gokrazy/gokrazy/, not top-level cmd/) -->
3. Remove obsolete workaround pins once `go list -m <dep>` confirms resolution `>=` the fix.
4. Remove affected builddir `go.sum` files (filesystem delete, never `git rm`) and run `go mod download all` to regenerate them cleanly.
5. Remove the old `@<old>` directory and refresh docs/specs naming the old path. Stage the full re-vendor in one commit via `./le commit create`.
6. Verify the old version is gone, `ze appliance build` succeeds, and `./le test deployment gokrazy-l2tp-ppp` boots the appliance (never accept `SKIP` as boot evidence; fix KVM/group access via `./le setup check`). See `docs/architecture/appliance/gokrazy-build-pins.md`.

**Review builddir pins once per release cycle (at minimum quarterly):** check upstream gokrazy init for security fixes and `kernel.org` for the latest stable kernel (bumping `internal/appliance/kernel.version` and `kernelSourceSHA256` together with zero patch fuzz), run the bump runbook or record the review date, re-read every affected `kernel` entry in `docs/architecture/linux-limitations.md`, and re-confirm the GPLv2 source-offer sign-off. Before distributing the appliance image to third parties, a GPLv2 source-offer sign-off is required (`docs/architecture/appliance/gokrazy-build-pins.md`; none is recorded today, and it is a licensing decision).
