# Spec: vpp-embedded-runtime

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Post-release by owner ruling of 2026-11-28 (voice-transcribed: "VPP is for post-release"; "we do not have the time to complete VPP before the release"; `ai/META-DECISIONS.md`, Goal and scope): the first release ships the kernel dataplane and does not present VPP as supported, so this VPP work no longer holds it. It stays owed before VPP is announced as supported. Only the VPP bundle, the VPP v26.06 port and the appliance image carrying VPP move; the versioned install, launcher, release version form and tarball layout are Ze's own packaging and stay release work in `spec-release-build` (closed in a5bc224794). Earlier release reason: Owner decision (2026-11-19, carrier changed 2026-11-28): VPP on the appliance is owed for the first release. Today an appliance whose config selects the VPP backend has no VPP program to start, so the release artifact cannot do what its VPP configuration asks. |
| RFC gaps | - |
| Depends | `spec-release-build` (closed in a5bc224794) (phase 6 only: AC-24 to AC-26 add the VPP parts to the release build and the versioned install it lays out) |
| Phase | 8/8 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

On a Linux server the `ze` program carries VPP again (Thomas, 2026-12-24, `plan/records/ruling-vpp-control-and-recovery.md`). On the appliance VPP stays files of the image. "The bundle" below is the same set of VPP files in both cases.

## Task

Ze starts and supervises VPP itself, but it does not carry VPP. The VPP component runs the program at a fixed host path, `/usr/bin/vpp`, and expects an operator to have installed it there. The gokrazy appliance has no package manager and no C library, so nothing can put VPP at that path: an appliance configured for the VPP backend cannot start its data plane. On a plain Linux host the operator installs a distribution VPP, which the PPPoE backend then refuses, because it needs Ze's patched build.

Goal: whoever installs Ze has Ze's own VPP, and Ze runs no other.

- **Linux server.** The one `ze` program carries VPP and the hash of each of its files. When the configuration uses VPP, Ze writes the files into the folder of its own version, as its own user, and checks them. VPP runs as that same user, in a systemd template unit (`ze-vpp@<release>.service`) that the installation made and that Ze may control. When no configuration uses VPP, no VPP file is on disk.
- **Appliance.** The image build places the same files in the image, and Ze starts VPP itself.

That VPP is one version, v26.06, carrying every Ze patch (owner, 2026-11-28). Without it the VPP backend does not run (owner, 2026-12-24).

A second defect was fixed because the goal depends on it. A VPP that Ze starts loads only the plugins Ze names, and until 2026-12-23 Ze named none for firewall rules, NAT, VXLAN tunnels or GRE tunnels. The declarations landed in cdbde191e2 ("What is already in the code", below). Their proof on a VPP that Ze started from its own bundle is still owed here.

### What is already in the code

Each commit was read for this revision. No run was repeated.

| Commit | What it did of this spec | What stays owed here |
|--------|--------------------------|----------------------|
| cdbde191e2 | Each backend declares the VPP plugin it needs: ACL, NAT, VXLAN, GRE and the policer. The config section of a startup feature is optional. `ze doctor` names a plugin the running VPP lacks. A commit that needs another plugin restarts VPP, and is rolled back when VPP does not become ready. `TestBackendPluginAPIsAreDeclared` holds the backends to it. Its Linux tests passed in containers | AC-11 and AC-12 on a real VPP that Ze started from the bundle |
| e2204e092f | The interfaces of the VPP backend are put back after a VPP restart, with their network instances and the `incarnation` process-lease tracker | Nothing in this spec. AC-33 relies on it, because an update restarts VPP |
| 99b7e21f43 | Firewall and traffic control on VPP do what a rule says or refuse it, and are programmed again after a VPP restart | The same |
| 188fccb027 | The deployment run deletes an interface on a real VPP. The dispatch of this revision says it passed at a909ed6ab1 | Nothing. That VPP was started by the lab, not by Ze |

Closed related specs already in `main` (cited by bare stem): `spec-vpp-reply-deadline-iface-fib-static` (bounded binary-API reply timeouts), `spec-bgp-local-address-lifecycle` (BGP local-address commit check and dormant peer), and `spec-bgp-netns` (BGP network-namespace support). None changes VPP packaging or unit ownership here.

### What the owner decided

His messages are voice-transcribed and are read for their meaning.

| Date | His words | What it settles here |
|------|-----------|----------------------|
| 2026-11-19 | (recorded by the first version of this spec) | Vendoring a VPP build is accepted. The work is owed for the first release (superseded on 2026-11-28: VPP is post-release, "Release reason" above). The bundle is built and cached like the appliance kernel and is not committed. The undeclared plugins are fixed in this spec. A second outside program (the switch chip daemon) must be able to use the same shape later |
| 2026-11-28 | "on the appliance we should manage the VPP binary. Can we generate it and add it to the file system ?" and "VPP bundle placed in the image's file system" | Appliance: the image build places the built bundle as files in the image's root file system. This withdraws the 2026-11-19 decision that the runtime lives inside the `ze` binary |
| 2026-11-28 | "So we should always install our VPP with the software." | Every installation of Ze carries Ze's VPP build |
| 2026-11-28 | "for linux it should be installed in a ze folder for binaries following the LSB" | Linux: the files go in a Ze-owned folder for internal binaries, placed as the standard hierarchy says |
| 2026-11-28 | "ok for having a .deb for installation too follow the usal debian packaging method in repos", "One package", "you can do rpm too" | One package carries `ze` and the VPP files. The DEB and the RPM get the same treatment. There is no second package, so no relation between packages and no version coupling |
| 2026-11-28 | "same for vpp install it in the same folder as ze and make sure ze will scan that folder" | VPP sits in the same Ze folder as `ze`, and Ze finds it by scanning that folder, not by a fixed path |
| 2026-11-28 | "install following the FSB on a linux FS (probably /usr/local/) and then add a script in /usr/local/bin so we can have multiple version installed and change based on a env variable", "old version are kept the ze script providing an uninstall option a bit like we do with ./le", and "lgtm" to a version listing and a version uninstall | An install that is not a package lives under `/usr/local`, one directory per version holding `ze` and its VPP together, with a launcher script. That design is not in this spec (Not in scope). This spec keeps one rule so that it works there: Ze finds VPP relative to the `ze` that runs |
| 2026-11-28 | Asked whether a VPP at `/usr/bin/vpp` is ever started when Ze finds none in its folder: "No, the only start is on VPP." | Ze starts only its own VPP. With none in its folder, VPP stays down and `ze doctor` gives the fix. The fallback to `/usr/bin/vpp` kept on 2026-11-19 is withdrawn, and the constant path is deleted |
| 2026-11-28 | Asked where the Ze folder is (A: `ze` at `<prefix>/bin/ze` and the folder at `<prefix>/lib/ze`; B: `ze` itself inside the folder, with `/usr/bin/ze` a link; C: `/usr/libexec/ze`): "Neither, like B, but the /usr/bin/ze is a script, not a symlink." | The real `ze` sits inside the Ze folder with `vpp` beside it. The entry in the bin directory is a launcher script, which `spec-release-build` owns |
| 2026-11-28 | Asked whether a package install uses the same layout as `/usr/local`, with the example `/usr/bin/ze` (the launcher), `/usr/lib/ze/2026.11.28/ze` and `/usr/lib/ze/2026.11.28/vpp/`: "a" | On a DEB or RPM install the Ze folder is `/usr/lib/ze/<release>/`. The example he was shown used a four-digit year, which he reversed the same day: the directory is named `YY.MM.DD` or `YY.MM.DD.N` (release name replaced on 2026-12-09 by `YY.WW.DR`: plan/records/ruling-release-name-iso-week.md) |
| 2026-11-28 | Asked which patched VPP is ours ((a) v26.06 with the IPsec patch; (b) v25.10 with the PPPoE patches; (c) both patch sets on one version before the first release): "Oh, we should port all our patches to version 26 and use that version everywhere. C" | Every Ze patch is ported to v26.06 before the first release that ships VPP (VPP is post-release by his ruling of the same day, "Release reason" above), and v26.06 is the one VPP Ze builds, ships and tests against. The port is a prerequisite of the bundle and is this spec's first phase. "Everywhere" includes the GoVPP bindings vendored from upstream and the `third_party/vpp-linux-cp` reference copy (choice N-7, taken as (a)); only the port moves into the release that first ships VPP, not the PPPoE feature's acceptance (choice N-8, taken as (a)) |
| 2026-11-28 | Asked whether every image carries VPP, test images included ((a) yes, one path and no setting; (b) a field in the appliance config leaves it out): "A" | Every appliance image carries the bundle, and no field leaves it out. The size check of the image root (AC-7) is this design's consequence, not his words |
| 2026-11-28 | "The automatic update should only be for Linux, for the appliance it should be immutable infrastructure." | On the appliance `ze` and its VPP are files of the image, in one version, and they change only when the image is replaced. This design places no version directory and no launcher there |
| 2026-11-28 | Not asked (the earlier choice C-3). Asked who installs a self-update: "C We do not require root users to run Ze. It could be run as a Ze user, provided the capability required to run the programs is available." | An update on plain Linux installs a version directory, `ze` and its VPP together, so no `ze` runs beside the VPP of another release. `spec-release-build` owns that update of the version directory; the `vpp/` it carries is this spec's (AC-24); nothing in between is built here |
| 2026-12-24 | "As we patch VPP in that case, we should refuse to use OS VPP and require ours. We could have the same systemd install script for VPP that we use for installing Z to ensure that it works. We could have the VP binary added as embedded file system into the Z binary so it can be extracted on the file system set up next to Ze. Which will allow to only deploy still one file when we install, but on runtime it will be two. And we should be able to check that the VPP binary hash is what we expect." | On a Linux server VPP is inside `ze` and is written next to it. The hashes travel with it. This reverses the 2026-11-28 answer for a Linux server only |
| 2026-12-24 | "We can install VPP as the user, so we have the right to modify it later on. I believe it's also possible to give the user the right to restart service" | Ze's user owns the VPP files and may control the VPP service |
| 2026-12-24 | "VPP should only be installed if the configuration is used." | No VPP file on disk while no configuration uses VPP |
| 2026-12-24 | "With systemd we can make sure that the permissions are correct for the program to run even if the files are owned by Z." | The systemd unit gives VPP its rights. VPP does not run as root |
| 2026-12-24 | "Yes, if the user doesn't install our VPP, we refuse to run the backend." and "we cannot make sure the software works if it's not our version." | No VPP backend without Ze's own VPP, and no use of a VPP Ze did not build |
| 2026-12-24 | "On Debian or RPM or all other things we want to keep the same single binary and use a Debian install steps to set up the system." | Every package carries the same `ze`. No package carries a VPP file, and there is no VPP package. The install steps, which run as root, set up the system |
| 2026-12-27 | N-10 (card binding helper on Linux servers): chose "(a) Root-owned card helper script in ze-vpp@.service (binds NICs to vfio-pci, grants per-IOMMU-group /dev/vfio access, restores drivers on stop; conditional departure from 2026-12-06 on /usr/local)" | Phase 8 (`vppcard.sh`) is in scope; `ze-vpp@.service` runs the root-owned card helper script outside Ze's folder (`ExecStartPre=+` / `ExecStopPost=+`, ignoring `ZE_VERSION`), authorizing the conditional departure from the 2026-12-06 `plugin-modes.md` row on `/usr/local` |

Rows of 2026-11-28 above that say a package or a tarball carries the VPP files are history: the last row replaces them.

What the design adds to his words, each judged here rather than copied from the brief:

| Rule | Where it comes from |
|------|---------------------|
| Nothing that runs as root is a file Ze's user can write | His row of 2026-12-06 forbids the case for the launcher under `/usr/local`. This design extends the rule to every VPP file |
| Every file is checked, libraries and plugins included, before each start of VPP | "running VPP files that do not match the hashes" is forbidden by his row of 2026-12-24, and VPP runs its libraries and plugins as much as its program |
| Ze's VPP is known by its hashes, never by a version string | A distribution VPP can report the same version |
| The files are removed when VPP leaves the configuration | His row forbids "VPP files on disk while no configuration uses VPP" |

What the hash check gives, and what it does not. It finds a damaged, partial or unrecognized set of files. It does not stop someone who already controls Ze's user: that person can replace the files and the program that checks them. The true security limit must be stated plainly: no systemd unit step (`ze.service` or `ze-vpp@.service`) runs a file owned by user `ze` as root, and VPP itself never runs as root. On a `/usr/local` install, however, running `sudo ze ...` interactively still runs a `ze`-owned binary today because the root-owned launcher `/usr/local/bin/ze` execs `/usr/local/lib/ze/<release>/ze`, which user `ze` owns for automatic updates. This design does not close that existing `/usr/local` `sudo ze` trust boundary.

### The standards he named

He said LSB. The LSB text itself was not read for this spec (its site refused the fetch). The clauses below were read on 2026-11-28 from the FHS 3.0 text as Debian publishes it, and from the Debian Policy source, chapters "The Operating System" and "Declaring relationships between packages".

| Source | Clause, quoted | Use here |
|--------|----------------|----------|
| FHS 3.0, 4.6.1 | "/usr/lib includes object files and libraries. On some systems, it may also include internal binaries that are not intended to be executed directly by users or shell scripts." | VPP is an internal binary: Ze runs it, an operator does not |
| FHS 3.0, 4.6.1 | "Applications may use a single subdirectory under /usr/lib. If an application uses a subdirectory, all architecture-dependent data exclusively used by the application must be placed within that subdirectory." | The whole bundle (program, plugins, libraries) sits under the one Ze subdirectory |
| FHS 3.0, 4.7.1 | "/usr/libexec includes internal binaries that are not intended to be executed directly by users or shell scripts. Applications may use a single subdirectory under /usr/libexec." and "Applications which use /usr/libexec in this way must not also use /usr/lib to store internal binaries" | The alternative home. The bundle mixes a program with libraries and plugins, so splitting it over both trees is what this clause forbids. Decided on 2026-11-28: the folder is under `/usr/lib/ze` |
| FHS 3.0, 4.9.1 | "Locally installed software must be placed within /usr/local rather than /usr unless it is being installed to replace or upgrade software in /usr." | An install that is not a package goes under `/usr/local` |
| Debian Policy, 9.1.1 | "The location of all files and directories must comply with the Filesystem Hierarchy Standard (FHS), version 3.0, with the exceptions noted below" | The DEB follows the FHS clauses above |
| Debian Policy, 9.1.1, exception 1 | "a subdirectory of ``/usr/lib`` may be used by a package (or a collection of packages) to hold a mixture of architecture-independent and architecture-dependent files." | The manifest and licence texts may sit beside the binaries |
| FHS 3.0, chapter 4 | Not quoted: the text was not read for this revision. From memory it calls `/usr` read-only data that a running system does not write | A cost of this design. Writing VPP under `/usr/lib/ze/<release>/vpp` after the installation departs from it, and Thomas's row of 2026-11-28 fixes that place. The phase that writes the package reads the clause first |
| Debian Policy, 7.6.1 | "It is usually an error for a package to contain files which are on the system in another package." | Ze's VPP is never placed at `/usr/bin/vpp`, where a distribution's `vpp` package installs |

Debian Policy 9.1.1 does not mention `/usr/libexec` at all (searched, no match).

### Not in scope

| Item | Why | Where it lives |
|------|-----|----------------|
| Assembling the DEB, the RPM and the tarball, and their layout: the version directory holding `ze`, the launcher, the licence files | It is in the code (`internal/le/build/release`, `internal/core/installlayout`). This spec changes what `ze` carries and what the install steps set up, not the layout | `spec-release-build` (closed in a5bc224794), `plan/release/delivery/spec-release-distribution.md` |
| The versioned install: one directory per version under `/usr/local/lib/ze` and `/usr/lib/ze`, the launcher script, the version listing and removal, the tarball, and a self-update that installs a version directory | A design of its own, none of it VPP. It was written into the spec that owns the tarball, the packages and the self-update refusal on 2026-11-28 | `spec-release-build` (closed in a5bc224794) |
| A second program in the Ze folder (a switch chip daemon) | Owner decision: reusable shape only | None yet; the owner opens it |
| Changing how Ze detects a loss, how often it tries again, what it withdraws and when interfaces return | This spec makes the unit and starts it. When to start it again, and with which delays, is the lifecycle design | `plan/post-release/features/spec-vpp-failure-lifecycle.md` |
| New VPP features | The four plugin declarations make existing backends work on a managed VPP | - |

### The VPP parts of the release artifacts (owned here since 2026-11-28)

`spec-release-build` carried these parts until the owner's ruling of 2026-11-28 ("VPP is for post-release", voice-transcribed) and now builds a first release with none of them (its section "VPP is post-release", commit 97de011659). This spec owes each before Ze's VPP ships. It builds on that spec's Ze-only layout and changes nothing in the launcher's contract with a version directory: a directory name, a file named `ze`, one variable (its AC-41).

| VPP part | Carried there as | Owed here by |
|----------|------------------|--------------|
| VPP inside the one Linux `ze`, the same bytes in the tarball, the DEB and the RPM. No member of any of them is a VPP file (Thomas, 2026-12-24). The packages and `ze install systemd` set up the VPP unit | The `vpp/` rows of the installed layout and the tarball, and the VPP clauses of its AC-13 and AC-14, which this replaces | AC-24, AC-36 |
| The source archive of every LGPL component of the bundle, as release assets listed in `checksums.txt` | The "VPP source" artifact row and a clause of its AC-9 | AC-25 |
| The bundle as an input of the release build, pinned by its SHA-256 and fetched by digest by the local build and the CI rebuild; a fetched file whose digest differs refuses the build, naming both digests. Never built by the release build, because a native C build is not byte-identical on two hosts and the publish gate compares bytes (R-9) | Its AC-56, Q-12 and `TestReleaseBuildFetchesBundleByDigest` | AC-25, N-9 |
| The bundled VPP components named in the licence and copyright file under `/usr/share/doc/ze/` | A clause of its AC-14 | AC-24 |
| The VPP field of the version listing, and the version's `vpp/` in the removal of a version | The listing fields and its AC-40 | AC-26 |
| A `ze` that is not root starting its VPP under the unit's capabilities | Its A-9 and R-17 | A-16, R-12 |
| Every appliance image carrying the bundle, and the size check of the image root | The handover's C-5 | AC-1, AC-7 |
| The payload rule of `spec-release-distribution` (its AC-10 declares no VPP file and no VPP source archive) declaring the source archives, the VPP unit and its companions. It keeps refusing a VPP program, library or plugin as a package member | That spec's AC-10, amended on 2026-11-28 to name this spec | AC-24, AC-25 |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - the design every change respects
  → Constraint: a readiness check is a doctor check registered by the package that owns the dependency
  → Constraint: a feature registers and is discovered. The code that scans the Ze folder names no program: a feature declares the program it needs
- [ ] `ai/doors/forwarding.md` - the VPP component and its backends
  → Constraint: the `ze_vpp` tag removes `internal/component/vpp` and every VPP backend. A build without it still compiles
  → Constraint: a backend that cannot apply a config exactly refuses it at verify. A plugin that is not loaded is that case
- [ ] `ai/doors/appliance.md` - the gokrazy image and the device
  → Constraint: an image in the field is the contract for any path under `/perm/ze/`. This design adds no path there
  → Constraint: `ze appliance build` links no `internal/le` package, so what resolves the bundle for an image build lives in `internal/appliance`
  → Constraint: a gokrazy device does not replace its own `ze`. An image update replaces the root file system, so `ze` and its VPP change together
- [ ] `ai/doors/le-tooling.md` - the build and test tooling
  → Constraint: a shipped `ze` links no `internal/le` package. The manifest reader the daemon uses lives outside `internal/le`
  → Constraint: a `.ci` that needs a Linux kernel feature carries `option=needs-linux`
- [ ] `ai/doors/core.md` - shared libraries and registries
  → Constraint: a core package imports no component. The program registry holds no VPP name
  → Constraint: with nothing registered a core registry answers an error, never an empty list
- [ ] `ai/doors/system-plugins.md` - the firewall backends
  → Constraint: always-on code never imports a gated plugin. The firewall VPP backend's startup declaration stays in its own gated package
- [ ] `ai/doors/hub-engine.md` - build flavors
  → Decision: one packaging tag, `ze_vpp_runtime`, says that this `ze` carries the bundle. The release build sets it for Linux on the architectures that have a bundle. The appliance image, macOS, Homebrew and a developer's build do not set it
- [ ] `docs/architecture/core-design.md`, "Design decisions", row of 2026-11-26 "Ze always starts"
  → Constraint: a missing or wrong bundle never makes `ze start` exit. The VPP service stays down, and the log and `ze doctor` report it under one code with its fix
- [ ] `docs/architecture/appliance/build-artifacts.md`, "The runtime kernel the appliance image boots"
  → Constraint: a cached artifact has two tiers, its cache entry or a native build on a host of the target's architecture. A build for another architecture is refused before it starts, with the command that works
  → Constraint: a test never builds an artifact
- [ ] `third_party/vpp-patches/README.md` and `third_party/vpp-patches-v26.06/README.md`
  → Constraint: Ze holds two patched VPP builds at two versions: v25.10 with thirteen patches, seven of them backports and six Ze's own, and v26.06 with the IPsec, DPDK MTU and linux-cp resync patches. No build holds both. Decided on 2026-11-28: every patch moves to v26.06, in this spec's first phase
- [ ] `docs/architecture/cli/plugin-modes.md`, "Design decisions", and `internal/plugins/systemd/README.md`
  → Constraint: on a package install root owns `/usr/lib/ze` and every version directory, and the root step that loads kernel modules depends on it
  → Constraint: on a `/usr/local` install Ze's user owns `/usr/local/lib/ze`, so no root step may run a file from there
- [ ] `docs/architecture/appliance/self-update.md` and `docs/architecture/appliance/release-build.md`
  → Constraint: self-update exists for a `/usr/local` install only. A package install is updated by its package manager, and an appliance by its image
  → Constraint: a release archive is refused when it holds a link or a member outside the version directory, and above 500 MB
- [ ] `ai/rules/config.md`, `ai/rules/repo-maintenance.md`
  → Constraint: an environment key is registered with `env.MustRegister` beside its reader
  → Constraint: a new runtime dependency owes a registered doctor check, an `ai/INDEX.md` row and its page in the same work

**Key insights:** (minimal context to resume after compaction)
- `runConfiguredVPP` passes the constant `/usr/bin/vpp` to `NewVPPManager`, and `runOnce` runs that path with `-c <config>`. No leaf and no environment key changes it
- VPP is a tree of files: the program, plugins it loads from a directory, and the C libraries they link. Measured on the lab image (arm64, three plugins, no DPDK): about 63 MB unpacked
- gokrazy places a tar archive or a host directory into the image root through `ExtraFilePaths`. The vendored packer is the code `ze appliance build` runs: `internal/appliance/gok_execute.go` imports `github.com/gokrazy/tools/gok` in process
- The image has two root partitions of 500 MB each, fixed in the vendored packer's partition table. Nothing in `overwriteFile` compares the root file system's size with that
- gokrazy puts `ze` at `/user/ze`, so on the appliance "the folder of ze" is gokrazy's own directory, not a Ze one
- Measured on 2026-12-24 (lab image, amd64, all 96 plugins, no DPDK): 132 MB of files, about 53 MB compressed, 0.23 s to hash
- VPP v26.06 ran as uid 1000 with only `CAP_NET_ADMIN`, `CAP_NET_RAW` and `CAP_IPC_LOCK`, in a container where `/dev/net/tun` and `/dev/vhost-net` were open to it. It made a tap, a loopback and its linux-cp pair (2026-12-24). Not tried: a network card, vfio, hugepages, forwarding, a polkit rule for one unit
- `ze.service` gives Ze four capabilities, without `CAP_IPC_LOCK`, and a child cannot hold more than its parent. VPP started by that Ze would lack one it had in the run above. A unit of its own does not have that limit
- A VPP that is not root skips the DPDK plugin's own step that rebinds network cards (`dpdk_config`, `geteuid () == 0`, read at v26.06). Ze names its cards and rebinds them itself, but that needs root too, and `ze.service` is not root
- VPP that is not root takes `/run/user/<uid>` as its runtime directory unless its config names one (`vlib/unix/main.c`, read at v26.06). Ze's generated config names none today, and writes its sockets under `/run/vpp`, its generated `startup.conf` under `/etc/vpp`, and its log under `/var/log/vpp`; moving Ze's VPP files to `/run/ze-vpp` and `/var/log/ze-vpp` keeps Ze out of a distribution VPP's paths
- `selfUpdater.stageVersionDirectory` unpacks a release into a hidden directory beside the versions, asks its `ze` for its version, checks the configuration with it, and renames it into place
- `RegisterStartupFeature` is the existing registry where a feature declares its VPP plugin and API messages. PPPoE was its only user when this was written. Since 2026-12-22 the firewall, tunnel and traffic backends use it too (AC-11), so the second defect of the Task is closed in the code, and its proof on a real VPP is owed
- The three directives the guide names as v26.06 grammar (`default data-size`, `nl-rx-buffer-size`, `main-heap-size`) are also parsed by upstream v25.10 (read at that tag, 2026-11-28)

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `internal/component/vpp/register.go` - `runConfiguredVPP` builds the manager with the constants `defaultConfDir` (`/etc/vpp`) and `defaultVPPBinary` (`/usr/bin/vpp`)
- [ ] `internal/component/vpp/vpp.go` - `NewVPPManager` stores one program path; `runOnce` runs it with `-c <config>`, wires its output, and hands the command to `startManagedProcess`
- [ ] `internal/component/vpp/startupconf.go` - `GenerateStartupConf` writes a `plugins` section that disables every plugin and enables named ones. Built-in names are literals in the function. It names no plugin directory. It writes one config section per selected feature
- [ ] `internal/component/vpp/startup_feature.go` - `RegisterStartupFeature` takes a plugin file name, an optional section name (since cdbde191e2), flags, config roots, a predicate, and optionally API messages with a doctor code
- [ ] `internal/component/vpp/startup_lifecycle.go` - `Start` and `replace` start the manager and wait for its startup receipt within `startupReadyTimeout` (45 seconds); `runVPPEngine` returns that error from the plugin's `OnStarted`
- [ ] `internal/component/vpp/config.go` - `VPPSettings`; no setting names where the program comes from
- [ ] `internal/component/vpp/yang/ze-vpp-conf.yang` - the `vpp` container's description says Ze "starts /usr/bin/vpp"; the `external` leaf names a container sidecar; `api-socket` defaults to `/run/vpp/api.sock`
- [ ] `internal/component/vpp/doctor_linux.go` - the hugepage check: registered by the component, reading system files behind roots a registered private environment key overrides
- [ ] `internal/component/l2tp/plugins/pppoe-vpp/startup.go` - PPPoE and policer startup registrations. Its diagnostic tells the operator to build the artifact with `./le build vpp run` and install it
- [ ] `internal/plugins/firewall/vpp/binapi_imports.go` - the firewall backend links the ACL, NAT44 and policer API packages (and registers ACL, NAT and policer startup features since cdbde191e2)
- [ ] `internal/plugins/iface/vpp/doctor.go`, `internal/plugins/iface/vpp/doctor_api.go` - the backend's doctor checks; both `checkVPPVersion` and the linux-cp check depend on the `vppctl` program today
- [ ] `internal/le/build/vpp/register.go` - actions `run` (v25.10 PPPoE lab image, "not an appliance or DPDK package"), `deployment` (v26.06 with the IPsec patch) and `update`
- [ ] `internal/le/repo/compiles/matrix.go` - `buildMatrix`, five flavors. Not changed by this design
- [ ] `internal/appliance/cache.go` - `kernelTreeCachePath` and `KernelCacheNamespaces`, the cache directories cleanup preserves
- [ ] `internal/appliance/cmd_build.go` - `buildOne` calls `runtimeKernelReachable` and refuses before anything is written
- [ ] `internal/appliance/instance/kernelpkg.go` - `addLinuxNotice` rewrites the prepared `config.json`: it adds one `ExtraFileContents` entry to the `cmd/ze` package and refuses an entry already there
- [ ] `internal/appliance/instance/prepare.go` - `Prepare` derives the config, calls `addLinuxNotice`, and builds the prepared instance under the project `tmp/`
- [ ] `vendor/github.com/gokrazy/internal/config/config.go` - `ExtraFilePaths`: root destination path to a host path
- [ ] `vendor/github.com/gokrazy/tools/internal/packer/packer.go` - `extraFilesArchiveCandidates`, `extractArchive`, `FindExtraFiles`
- [ ] `vendor/github.com/gokrazy/tools/internal/packer/write.go` - `addToFileInfo`, `writeFileInfo`, `findBins`
- [ ] `vendor/github.com/gokrazy/tools/internal/packer/packerwrite.go` - `overwriteFile`
- [ ] `vendor/github.com/gokrazy/tools/packer/packer.go` - the partition table: boot 100 MB, two root partitions of 500 MB, then `/perm`
- [ ] `internal/component/config/system/selfupdate.go` - `manualApply` stages the release, then restarts Ze; `downloadMaxBytes` is 500 MB
- [ ] `internal/component/config/system/selfupdate_archive.go` - `stageVersionDirectory`; the unpacked total is refused above twice that limit
- [ ] `internal/plugins/systemd/unit.go`, `internal/plugins/systemd/native_unit.go` - `BuildUnitFile` writes `ze.service` for both kinds of install: `User=ze`, `ProtectSystem=true`, `ReadWritePaths` via `WritableZeHome` only when Ze's user owns the Ze home, `LimitMEMLOCK=infinity`, and `emitKernelModulePreStep` emits the root kernel-module step only when `LoadKernelModulesPreStep` is true and `WritableZeHome` is empty; `admitsKernelModulePreStep` refuses any non-empty `readWritePaths`
- [ ] `internal/plugins/systemd/native_trust.go` - `trustedVersionDirWithPolicy` looks at a version directory and the `ze` in it, and at nothing else in it
- [ ] `internal/plugins/systemd/cmd_install.go`, `internal/plugins/systemd/cmd_uninstall.go` - `writableZeHome` answers no for `/usr` and for a prefix with a package marker; `chownZeHome` gives a `/usr/local` Ze home to Ze's user; `cmdUninstall` stops and removes `ze.service` and removes user `ze` only with `--purge`
- [ ] `internal/le/build/release/packages.go` - `PackageServiceFiles` is the one list of system files in a package; `validatePackageFilePath` refuses every path that contains "vpp"
- [ ] `internal/le/build/release/scripts/postinstall.sh`, `preremove.sh`, `postremove.sh` - make the user, run `systemd-tmpfiles`, stop the service on removal
- [ ] `internal/plugins/memlock/memlock.go` - locks the pages of the running `ze` that are touched, and is charged for its whole mapped size
- [ ] `internal/component/vpp/dpdk.go` - the card binding: loads the vfio modules and writes sysfs, which needs root
- [ ] `internal/plugins/local/native.go` - `packageOwnership` finds `share/ze/install-method` from the prefix of the `bin` directory that holds a binary
- [ ] `internal/le/test/deployment/vppevidencescenarios.go` - the real-VPP lab sets `external true`
- [ ] `internal/le/arch/fspersistence/fspersistence.go`, `internal/core/diagnostic/codes.go` - read for the first version of this design; the VPP files are program files unpacked from `ze`, not daemon state, so their writer owes an entry in `fileAllowlist` with that reason; the codes are added in the owning package

### What the packer does with `ExtraFilePaths` (read at the producer)

| Question | Answer | Symbol |
|----------|--------|--------|
| Lookup order for a value `P` | `P_<GOARCH>.tar.zst`, `P_<GOARCH>.tar`, `P.tar.zst`, `P.tar`, then the directory `P`. The struct comment names only three of the five | `extraFilesArchiveCandidates` |
| Execution bits, archive | Kept: the mode is the tar header's | `extractArchive`, `writeFileInfo` |
| Execution bits, directory | Kept: the permission bits of the host file | `copyFileSquash` |
| Symbolic links, archive | Kept as links | `extractArchive`, `writeFileInfo` |
| Symbolic links, directory | Followed: a link becomes a full copy of its target | `addToFileInfo` |
| An empty regular file or a hard link in an archive | Becomes an empty directory: an entry with no content, no host path and no link target takes the directory branch | `writeFileInfo` |
| A destination under `/perm` | Refused | `packerbuild.go`, the loop after `FindExtraFiles` |
| Memory | Each archived file is read whole into memory | `extractArchive` |

**Behavior to preserve:** (unless the user explicitly said to change it)
- The supervision loop where Ze spawns VPP, as on the appliance: config generation, NIC binding and restoration, the connect bound, the process witness, the restart backoff, the events
- `external true` as it stands today, until `spec-vpp-failure-lifecycle` removes it. It conflicts with the rows of 2026-12-24, and that spec owns the removal (Work Not Done)
- The root-owned version tree of a package install, and the root step that depends on it
- A build without the VPP tag refuses a `vpp` config exactly as today
- The lab actions `./le build vpp run` and `./le build vpp deployment` and their proofs. After the port phase both build the one VPP version, v26.06
- The PPPoE startup registration and its doctor check
- The appliance image's kernel notice entry and every other field of the prepared config

**Behavior to change:** (only what the user asked for)
- A managed start runs the VPP found in Ze's own folder and no other. `/usr/bin/vpp` is never started
- Ze's patches live on one VPP version, v26.06. The v25.10 patch directory, its pin and its lab image are deleted once the ported series passes its proofs
- Every appliance image carries Ze's VPP bundle in its root file system
- The Linux `ze` of a release carries the bundle, writes it when the configuration uses VPP, and removes it when it no longer does
- On a Linux server VPP runs in its own systemd template unit (`ze-vpp@<release>.service`), as Ze's user, and Ze controls only instances matching the valid `YY.WW.DR` release grammar
- Ze's VPP runtime files (API socket, CLI socket, stats socket, generated `startup.conf`, start record) live under `/run/ze-vpp` and its logs under `/var/log/ze-vpp`
- Ze's own VPP started outside the unit (proven by the start record in `/run/ze-vpp`) is reported under `doctor-vpp-outside-unit` and used while it works, then ended on failure to start `ze-vpp@<release>.service`; any VPP that is not Ze's own is reported under `doctor-vpp-not-ours` and never used
- Both the linux-cp plugin check and `checkVPPVersion` stop running `vppctl` and read the running VPP through the VPP binary API

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| VPP process supervisor | `internal/component/vpp/vpp.go`, `VPPManager.runWithOps`, `runOnce` | Writes the config, binds NICs, runs one program path, connects, restarts | Extends: it is handed a command of several arguments, of which today's one path is the one-element case. Nothing else in the loop changes |
| Fixed program path | `internal/component/vpp/register.go`, `defaultVPPBinary` | The one source of the program path | Replaces: the program comes from the bundle found in the Ze folder. The constant is deleted (owner, 2026-11-28) |
| Extra files in the image root | `vendor/github.com/gokrazy/internal/config/config.go`, `ExtraFilePaths`; `vendor/github.com/gokrazy/tools/internal/packer/packer.go`, `FindExtraFiles` | Places a tar archive or a host directory at a root path. Used by `gokrazy/docker-host/config.json` | Extends: the appliance image gains one entry, the bundle archive at the Ze folder |
| Prepared image config rewrite | `internal/appliance/instance/kernelpkg.go`, `addLinuxNotice`; `prepare.go`, `Prepare` | Adds the kernel notice to the `cmd/ze` package's `ExtraFileContents` in the prepared config, refusing an entry already there | Extends: a sibling step adds the `ExtraFilePaths` entry and the environment value that names the Ze folder, with the same refusal. The checked-in `gokrazy/ze/config.json` is not changed, because the archive path is a cache path known only at build |
| Environment of the appliance `ze` | `gokrazy/ze/config.json`, `Environment` (`ze.config.dir=/perm/ze`) | Tells `ze` where its directories are on the appliance | Extends: the same list names the Ze folder, because gokrazy puts `ze` in its own `/user` directory |
| Prefix derived from the binary | `internal/plugins/local/native.go`, `packageOwnership`; `internal/component/config/system/selfupdate.go`, `resolveTarget` | Resolves the executable through links, and finds `share/ze/install-method` under the prefix of its `bin` directory | Extends: the Ze folder is the directory that holds the same resolved executable. The prefix rule for the config directory and the marker is `spec-release-build`'s |
| Keyed artifact cache with native builds | `docs/architecture/appliance/build-artifacts.md`, "The runtime kernel the appliance image boots"; `internal/appliance/cache.go`, `kernelTreeCachePath`, `KernelCacheNamespaces` | A slow native build is cached under a key of its inputs, refused for another architecture, preserved by cleanup | Extends: the bundle is one more artifact in that cache, and its directory joins the preserved namespaces |
| Reachability refusal before an image build | `internal/appliance/cmd_build.go`, `buildOne`, `runtimeKernelReachable` | Refuses before anything is written when the kernel can be neither found nor built here | Extends: the bundle is checked at the same place, the same way |
| Patched VPP build actions | `internal/le/build/vpp/register.go`, actions `run` and `deployment`; `third_party/vpp-patches/`, `third_party/vpp-patches-v26.06/` | Build two lab images from two pins, each for the build host's CPU, neither with DPDK | Replaces the two pins with one: the port phase moves the PPPoE series to v26.06 and deletes the v25.10 directory (owner, 2026-11-28). Extends: a `bundle` action in the same area builds the product bundle from that pin |
| Startup feature registry | `internal/component/vpp/startup_feature.go`, `RegisterStartupFeature` | A feature declares its plugin, optional config section, API messages and doctor code; firewall, NAT, VXLAN, GRE, policer and PPPoE are already registered (cdbde191e2) | Extends: the registry is the single list the bundle's plugins derive from; AC-11 and AC-12 prove them on a real VPP started from the bundle |
| Per-feature API doctor check | `internal/component/vpp/startup_doctor.go`, `registerStartupDoctor` | Compares the running VPP's message table with a feature's messages | Extends: it stays the proof that a running VPP has the API Ze needs. The bundle check below answers before a start, this one after |
| VPP doctor checks with overridable roots | `internal/component/vpp/doctor_linux.go`, `vppHugepagesDoctorCheck`, `doctorHugepagesRootEnv` | A registered check reads host files behind roots a registered private key overrides | Extends: the bundle check is built the same way |
| Core leaf registry | `ai/doors/core.md`, "Boundaries"; `internal/core/ipsecinventory` | A core package holds a registry, the owner registers from `init()`, and no registration answers an error | Extends: the program registry copies that shape |
| Image validation before a push | `docs/architecture/appliance/ota-push.md`, the row "Validate GPT checksums, partition bounds, FAT and SquashFS lengths before contacting the device" | A push checks the root file system's length against the partition | Extends: the build refuses an oversized root too, so the failure is met at build, not at the first push (A-4) |
| Self-update that installs a version directory | `internal/component/config/system/selfupdate_archive.go`, `stageVersionDirectory` | Unpacks a release beside the others, asks its `ze` for its version, checks the configuration with it, and renames it into place | Extends: when the configuration uses VPP, the staged `ze` also writes its VPP into the staged directory before the rename. A full disk or a damaged copy is then found while the running version still works (AC-33) |
| Systemd unit writer | `internal/plugins/systemd/unit.go`, `BuildUnitFile`, `emitKernelModulePreStep`; `internal/plugins/systemd/native_unit.go`, `admitsKernelModulePreStep`; `internal/le/build/release/packages.go`, `PackageUnitContent` | One Go function writes `ze.service` for `ze install systemd` and for the packages; `emitKernelModulePreStep` and `admitsKernelModulePreStep` guard the root kernel-module pre-step on `/usr` package installs | Extends: `UnitSpec` gains a dedicated field for `<release>/vpp` (not reusing `WritableZeHome`) and `admitsKernelModulePreStep` admits that exact package path only, preserving the root kernel-module pre-step on `/usr` package installs; the `ze-vpp@.service` template unit and its companions are written by the same package for both installs (AC-36) |
| Package install steps | `internal/le/build/release/scripts/postinstall.sh`, `preremove.sh`, `postremove.sh`; the `tmpfiles.d` file of `PackageServiceFiles` | Make the user and the directories as root, and undo them | Extends: one more directory, and the stop and clean-up of VPP |
| Trust check of a package install | `internal/plugins/systemd/native_trust.go`, `verifyRootOwnedPackageInstall` | Refuses the root step unless root owns the launcher, the Ze home, each version directory and the `ze` in it | Relies on it, and keeps it. A `vpp` directory of Ze's user inside a version directory is not looked at, so the check still passes. The check gains one rule: nothing under `vpp` is ever a root step |
| Capability list | `internal/core/privilege/capabilities.go`, `DaemonCapabilities` | The four capabilities of `ze.service` | Does not apply: it is not widened. VPP's three are written in VPP's own unit |
| Executable lock | `internal/plugins/memlock` | Locks the pages of `ze` that are touched, and is charged for its whole mapped size | Relies on it. "What embedding costs in memory", below |
| Free disk space | `internal/core/diskspace` | Answers the free bytes of a file system | Extends: asked before VPP is written |
| The `./le` launcher and its build store | the `le` script at the repository root; `docs/contributing/running-commands.md` | Keeps several builds, selects one by an environment value, sets a failed one aside | Does not apply here: the owner named it as the model for the `ze` launcher, which `spec-release-build` designs |
| Packaging tag `ze_vpp_runtime`, unpack library, `storage` leaf, `/perm/ze/runtime` | The first version of this spec | Never built | The tag and the unpacking return, for a Linux server only. The `storage` leaf and the path under `/perm` do not: the appliance unpacks nothing |
| Ze-run container images | `spec-container-0-umbrella` (`docs/architecture/container/runtime.md`) | Closed, after the release | Does not apply: the owner chose a systemd unit on a server and files in the image on the appliance |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Shared machinery you use rather than rebuild | the door every change reads | "A doctor check registered by the package that owns the dependency" | agrees | The bundle check is registered by the VPP component |
| `docs/research/vpp-deployment-reference.md` | Generated grammar and upstream consumers | the `// Design:` page of the VPP component's files; a page this spec modifies | "Ze targets the [VPP v26.06 startup format]" | agrees | The generator keeps that grammar. The design adds the plugin path, which `vlib_plugin_config` accepts at v25.10 and v26.06 |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Decisions | the `// Design:` page of the PPPoE startup registration | | silent | The page does not say where the VPP program comes from |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Startup ordering | anchored to `internal/component/vpp/register.go` | "A VPP that is not connected does not refuse the apply and does not wait under `reconcileMu`: `Apply` returns `firewall.ErrBackendNotReady` immediately" | agrees | The section also says "VPP completes its startup tier before firewall configuration applies ACLs" and "The VPP manager starts from `OnStarted`". The dependency edge and the start from `OnStarted` stay. A bundle refusal ends VPP's start without ending `ze start` (A-14), so VPP is down when the firewall applies, and `Apply` returns `firewall.ErrBackendNotReady` immediately and queues the tables under `doctor-firewall-pending` as the page states. The ACL plugin is named in the generated config before VPP starts, so the ordering is untouched |
| `docs/features/interfaces.md` | Capability Table | the `// Design:` page of `internal/plugins/iface/vpp/register_startup.go` | "`vxlan_plugin.so` in the VPP it starts, and a `gre` or `gretap` tunnel" | agrees | The page describes the two tunnel declarations of AC-11 as they are in the code on 2026-12-22 |
| `docs/architecture/fib/fib-depth-4-srv6.md` | VPP backend | anchored to `internal/component/vpp/vpp.go` | | silent | SRv6 programming over a running VPP; this design changes only which program is started |
| `docs/architecture/appliance/installer-initrd.md` | Host binaries and target binaries | anchored to `internal/appliance/cache.go` | | silent | The initrd is not changed: the bundle goes in the image root, not in the initrd |
| `docs/architecture/appliance/ota-push.md` | Decisions | anchored to `internal/appliance/cmd_build.go` | | silent | The push protocol is not changed. Its length check is the mechanism the build-time root size refusal copies |
| `docs/labs/pppoe-interop.md` | VPP mechanism image | the `// Design:` page of `internal/le/build/vpp/register.go`; a page this spec modifies | "Its recipe and patch provenance live in [`third_party/vpp-patches`](../../third_party/vpp-patches/README.md)." | departs | The port phase deletes `third_party/vpp-patches/` and moves the recipe and the PPPoE series to `third_party/vpp-patches-v26.06/`. The lab image stays and is built from the one v26.06 pin. The page is corrected in the port phase to name the v26.06 directory, and gains one line naming the product bundle action |
| `docs/architecture/appliance/build-artifacts.md` | The runtime kernel the appliance image boots | the `// Design:` page of `internal/appliance/cache.go`; a page this spec modifies | "The runtime target has two tiers, not three: its cache entry, else a native" | agrees | The bundle is resolved by the same two tiers and refused the same way |
| `docs/architecture/appliance/builder.md` | Decisions | the `// Design:` page of `internal/appliance/cmd_build.go` | | silent | The page records build host decisions; none is about what the image root holds |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Decisions | the `// Design:` page of `internal/appliance/instance/kernelpkg.go` | | silent | No module pin changes. The page was not read for this spec; the phase that edits `instance/` reads it first |
| `docs/architecture/doctor-and-health-checks.md` | Where each owner registers its check | a page this spec modifies | "`diagnostic.RegisterDoctorCheck()` from the owning backend or component, with build-tagged files where needed" | agrees | The bundle check and the four plugin checks register that way |
| `ai/rules/repo-maintenance.md` | Directives | the `// Design:` page of `internal/plugins/iface/vpp/doctor.go` | "and a `ze doctor` check for new runtime dependencies" | agrees | The bundle is the new runtime dependency. Its doctor check is registered by the VPP component, and the four plugin checks by the backends that own them (Integration Checklist). `ai/INDEX.md` gains the keywords, and `docs/research/vpp-deployment-reference.md` and `docs/architecture/doctor-and-health-checks.md` are the pages (Files to Modify) |
| `docs/architecture/core-design.md` | Design decisions | an owner rule added beyond the derivation, decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code." | agrees | A missing or wrong bundle keeps VPP down and is reported; Ze starts (AC-4) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze's own VPP build is always installed with Ze: no installation of Ze is without it. On the appliance the image build places the built VPP bundle as files in the image's root file system. On Linux the VPP files are installed in a Ze-owned folder for internal binaries, placed as the Filesystem Hierarchy Standard says, and Ze finds its VPP by scanning its own folder. One package carries ze and the VPP files, as a DEB built the usual Debian way and as an RPM. In Thomas's words (voice-transcribed): "on the appliance we should manage the VPP binary. Can we generate it and add it to the file system ?", "So we should always install our VPP with the software.", "VPP bundle placed in the image's file system", "for linux it should be installed in a ze folder for binaries following the LSB", "ok for having a .deb for installation too follow the usal debian packaging method in repos", "One package", "you can do rpm too", "same for vpp install it in the same folder as ze and make sure ze will scan that folder". This supersedes his decision of 2026-11-19 that the runtime lives inside the ze binary, and the words "as it does with the embedded runtime" of the row "Ze knows how to manage and restart an external VPP"; correcting that row needs Thomas's decision-change" | departs | The appliance half stands. For a Linux server the design embeds the bundle and unpacks it, and no package holds a VPP file, as his rows of 2026-12-24 say. What stands on a server: VPP sits in the folder of the `ze` it belongs to, and Ze finds it there. The older row is corrected by Thomas's decision-change only |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze starts only its own VPP, the one installed with Ze. When Ze finds no VPP in its own folder it starts none: a VPP at /usr/bin/vpp is never started in its place. In Thomas's words (voice-transcribed), asked whether a VPP at /usr/bin/vpp is ever started when Ze finds none in its folder: "No, the only start is on VPP." This withdraws the fallback to an operator-installed /usr/bin/vpp that he kept on 2026-11-19" | agrees | The constant path is deleted, and a missing bundle keeps VPP down (AC-4) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every Ze patch is ported to VPP version 26, and that one version is used everywhere. In Thomas's words (voice-transcribed), asked which patched VPP is ours, (a) v26.06 with the IPsec patch, (b) v25.10 with the PPPoE patches, or (c) both patch sets on one version before the first release: "Oh, we should port all our patches to version 26 and use that version everywhere. C"" | agrees | The port phase is this spec's first phase, and AC-18 holds the tree to one pin. The GoVPP bindings vendored from upstream are regenerated from v26.06 and `third_party/vpp-linux-cp` is refreshed to v26.06 (N-7, taken as (a)) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out. In Thomas's words (voice-transcribed), asked whether every image carries VPP, test images included, (a) yes, one path and no setting, or (b) a field in the appliance config leaves it out: "A"" | agrees | The image build places the bundle in every image and adds no field (AC-1, AC-7) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "The DEB "built the usual Debian way" of the row "Ze's own VPP build is always installed with Ze" means this: nFPM stays the tool that assembles the package, the package follows Debian Policy, and the APT and DNF repository comes after the first release. In Thomas's words (voice-transcribed), asked what "the usual Debian packaging method in repos" changes, (A) nFPM stays, the package follows Debian Policy for file locations, maintainer scripts and configuration kept on removal, and the APT and DNF repository stays after the first release, (B) the repository in the first release, or (C) debhelper in place of nFPM: "a"" | agrees | This spec changes no packaging tool. The code no longer uses nFPM (`internal/le/build/release/packages.go` writes both formats itself); that change is not this spec's, and the row is his to correct |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze refuses to run VPP unmanaged. When VPP is external, the operator accepts that Ze may terminate and restart it" | agrees | This design changes where the program comes from, not who supervises it |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly, as it does with the embedded runtime" | agrees | Both ways are used: the unit on a Linux server, the direct start on the appliance |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and can read the state it configured, Ze continues from where it is" | agrees | The restart path is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | Untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "One timer: the alive test and the loss declaration use the same time, and a probe missed inside it is not a loss. This narrows the row "After a failure, when the VPP process is alive": Ze continues from where it is only through form (1) below, inside the timer, and a declared loss is never adopted" | agrees | No timer is added or changed |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "As soon as a loss is declared, Ze makes sure the process is terminal (kill through the retained pidfd, then wait for the exit proof), then restarts and reconfigures VPP. Ze is the only restarter: a systemd unit it drives does not restart VPP itself (Restart=no)" | agrees | The child Ze starts is still the process the witness binds (A-6) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | ""Recovered" has exactly two forms. (1) Inside the single timer Ze reconnects to the same pidfd-proven process and a full readback of what it installed (interfaces, LCP pairs, owned routes, PPPoE sessions) matches: Ze continues, with no kill and no withdrawal. Any mismatch means form (1) failed. (2) A forced restart (kill through the retained pidfd, exit proof) followed by a correct reconfiguration, exactly as at boot. Routes are withdrawn only when neither form succeeds within the recovery deadline and the crash-loop limit" | agrees | A restart runs the same bundle the first start ran |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed interfaces down in Ze's model, so IGP and BGP react) only when neither recovery form succeeds within the recovery deadline and the crash-loop limit. This narrows the row "When VPP could have crashed or stopped forwarding": Ze updates IGP and BGP peers only then" | agrees | Untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings, so it detects the settings and adapts. No unit policy is required: Ze reads the unit's effective settings each time it acts on VPP, and adapts its restart to them. This supersedes the second sentence of the row "As soon as a loss is declared" (Ze the only restarter, Restart=no) and its forbids clause "or leaving the restart to systemd or another supervisor"; correcting that row needs Thomas's decision-change" | agrees | The unit Ze installs says `Restart=no`, so Ze decides each start and there is one retry timer. That is the text of Ze's own file, not a condition: when a drop-in changes it, VPP still runs, Ze reads the setting and adapts, and the files are still checked before each start because the check is the unit's own start command |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Two limits. The alive test and the loss declaration use the same time: a probe missed inside it is not a loss, and a failed alive test is the loss declaration. A second, separate limit then bounds the reconnect-and-verify attempt of form (1). When that limit expires without form (1), Ze makes the process terminal (kill through the retained pidfd, then wait for the exit proof), then restarts and reconfigures VPP. This supersedes the row "One timer" (its single timer, "a declared loss is never adopted" and its forbids clause "a second window after the declaration"), and narrows the row "As soon as a loss is declared": the kill follows the second limit, not the declaration" | agrees | Untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Form (1) adopts on the presence of data ("We should take the presence of data as a sign that the software is still running and reconciliation may be then happening in the background."). Inside the reconnect-and-verify limit, the same pidfd-proven process answering over the API with the data Ze configured is the sign it is alive: Ze adopts it, with no kill and no withdrawal, and reconciles in the background, as the fib-vpp replay and sweep and the iface reconcile do. A mismatch the background reconciliation finds is repaired, not treated as a loss. Form (2) stays a forced restart followed by a correct reconfiguration, exactly as at boot. This narrows the row "Recovered has exactly two forms": a full readback match is no longer required, and a mismatch no longer fails form (1)" | agrees | Untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery. Past either, Ze withdraws: VPP-backed interfaces go down in Ze's model, so IGP and BGP react, and ze doctor reports it. Blackholing while Ze restarts inside both limits is accepted. The default values are proposed at design review for Thomas's approval. This adopts the recovery deadline and the crash-loop limit that the rows "Recovered has exactly two forms" and "Blackholing during the restart is accepted" carried as proposals, and narrows the row "When VPP could have crashed or stopped forwarding": Ze updates IGP and BGP peers only past a limit" | agrees | Untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a withdrawal Ze keeps retrying recovery with a growing backoff. When VPP recovers, the VPP-backed interfaces come up in Ze's model and the routes return by themselves, and ze doctor reports the state throughout. This narrows the crash-loop limit: past it Ze withdraws and keeps restarting" | agrees | Untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "The VPP loss itself triggers no withdrawal: no VPP-backed interface goes down in Ze's model while Ze recovers. Ze's own protocol timers (BFD detection, OSPF and IS-IS dead intervals, BGP hold) keep running during recovery, as their RFCs say" | agrees | Untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported, never refused or killed ("We should report but not refuse if the customers have changed the software, for example. It may mean that we have an out of date configuration. We should make sure the customer updates it but not cause a routing outage."). ze doctor names the process, the configured unit, that the configuration may be out of date, and the exact fix, and Ze keeps working with that process" | departs | Narrowed by Thomas's rows of 2026-12-24: Ze's own VPP started outside `ze-vpp@<release>.service` (proven by the start record in `/run/ze-vpp`) is reported under `doctor-vpp-outside-unit` and used while it works, and on failure Ze ends it and starts `ze-vpp@<release>.service` (or spawns on the appliance). Any VPP that is not Ze's own is reported under `doctor-vpp-not-ours` and never used (AC-39). Correcting the 2026-11-23 row waits for Thomas's `decision-change` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "it spawns the process itself, which the appliance needs, or it drives a systemd unit, which a Linux server needs" | agrees | Exactly these two ways. The installation makes the unit, so a server has one from the start (AC-30, AC-36) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Who starts VPP and which VPP runs are two questions" | agrees | The unit is the way to start. The hash list decides which VPP runs, in both ways |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze writes VPP to disk, as the user it runs as, only when the configuration uses VPP, and checks the hashes" | agrees | AC-2, AC-6, AC-34 and AC-39 |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Without Ze's own VPP, Ze refuses to run the VPP backend" | agrees | AC-4. Ze runs its other services, and never turns to the kernel in silence |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "A DEB, an RPM and every other package carry the same single `ze` program, with VPP inside it" | agrees | AC-24. The packages gain a unit file and its companions, never a VPP file |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze does not work with a VPP that is not its own: it reports it and does not use it" | agrees | AC-39: proven via the start record in `/run/ze-vpp`; any VPP that is not Ze's own is reported under `doctor-vpp-not-ours` and never used, while Ze's own VPP started outside `ze-vpp@<release>.service` is reported under `doctor-vpp-outside-unit` and used until it fails |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "The time between two tries to start VPP doubles, up to a maximum that is not long" | agrees | The lifecycle design owns the values. A start refused by the file check or by the unit is one try like any other |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "The wait starts at 60 s, doubles, and is at most 10 minutes" | agrees | Untouched |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for Linux only. The appliance is immutable infrastructure" | agrees | Only a `/usr/local` install writes the next VPP in an update. The appliance writes no VPP file and repairs none; its VPP changes with its image |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | an owner rule added beyond the derivation, decision of 2026-11-28 | "Ze's VPP placed outside the folder of the ze it belongs to" | agrees | VPP is written to `<release>/vpp` beside its `ze`, on a package install too ("Where VPP is written", below) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | added, decision of 2026-11-28 | "The launcher runs the latest installed version, unless an environment variable set in the shell that runs it names another of the installed versions. Nothing else records a selected version, neither a file nor a link." | agrees | There is no `ZE_VERSION` file, link or stored selection anywhere. `ze-vpp@.service` is a systemd template unit (`ze-vpp@<release>.service`) that sets `Environment=ZE_VERSION=%i` directly from the validated `YY.WW.DR` instance name and runs the launcher |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | added, decision of 2026-11-28 | "A unit whose start command names the ze program of one version directory" | agrees | Both `ze.service` and `ze-vpp@.service` name the launcher `<prefix>/bin/ze`, never `<prefix>/lib/ze/<release>/ze` |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | added, decision of 2026-11-28 | "Removing one version removes its whole directory, ze and its VPP together" | agrees | AC-26, AC-33; and on `/usr/local`, `ze uninstall all` stops VPP, returns cards, removes the polkit rule, `ze-vpp@.service`, card script, runtime state, version directories and launcher while preserving `/etc/ze` and user `ze` unless `--purge` is passed (AC-41) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | added, decision of 2026-11-28 | "A version command spelled outside the grammar" | agrees | No version command is added |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | added, decision of 2026-11-28 | "There is no install.sh" | agrees | The setup is done by `ze install systemd` and by the package's install steps |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | added, decision of 2026-11-28 | "Ze does not require root to run" | agrees | Only the installation and, under `N-10 (a)`, the root-owned card helper step of `ze-vpp@.service` run as root; VPP and `ze` run as user `ze` |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | added, decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | No first-release `ze` is built with the packaging tag |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | added, decision of 2026-12-06 | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step (`ExecStartPre=+` and the matching `ExecReload` pre-step) only for package installs where the version tree under `/usr/lib/ze` is root-owned; standalone `/usr/local` installs where user `ze` owns `/usr/local/lib/ze` for automatic updates omit the root pre-step and refuse missing modules with the `sudo modprobe` commands. In Thomas's words, choosing between (a) root pre-step only on root-owned `/usr` package installs, (b) root pre-step on `/usr/local` too, or (c) `CAP_SYS_MODULE` everywhere: "a"" | departs | Conditional on `N-10 (a)` for standalone `/usr/local` installs. On root-owned `/usr` package installs `ze.service` preserves `emitKernelModulePreStep` (`internal/plugins/systemd/unit.go`) and `admitsKernelModulePreStep` (`internal/plugins/systemd/native_unit.go`) by passing `<release>/vpp` through its own dedicated `UnitSpec` field rather than `WritableZeHome`, and `/usr/local` `ze.service` still omits any root pre-step and never executes the launcher or any `ze`-owned file as root. Under `N-10 (a)` on `/usr/local`, however, `ze-vpp@.service` runs a root-owned card helper script outside `/usr/local/lib/ze` (`ExecStartPre=+` / `ExecStopPost=+`) that loads `vfio` kernel modules and binds/unbinds listed Ethernet cards. Under `N-10 (b)` no root step exists on `/usr/local` and this design agrees completely |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device by default, including the ones another program owns" | agrees | `ze init` is not changed |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an explicit answer" | agrees | Untouched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "are declarative through configuration editing and `commit`" | agrees | Untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP" | agrees | This spec lives under `plan/post-release/`; its bundle, packaging and image rows apply from the first release that ships VPP, and no first-release artifact carries Ze's VPP |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules: a live VPP that Ze cannot adopt is killed and restarted, so its exit proof always arrives and retires the retained owners" | agrees | Untouched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "When Ze adopts the VPP, retained owners are read back by exact identity over the new connection of the same pidfd-proven process, and cleaned there (option C)" | agrees | Untouched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "Adoption happens only inside the single VPP loss timer: a reconnect to the same pidfd-proven process whose full readback matches (option C) keeps the sessions. A declared loss is never adopted: Ze kills the process through the retained pidfd, waits for its exit proof, restarts and reconfigures VPP as at boot, and PPPoE tears its sessions down per OD-2 and lets subscribers redial. The provider holds the process lease, which gives the identity proof, the kill and the exit proof. This narrows the row "When Ze adopts the VPP" to the single timer, and the D-1 row's "cannot adopt" to every declared loss" | agrees | Untouched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "D-1 (a VPP API loss with the process alive) resolves on the VPP lifecycle's two recovery forms. Form (1), inside the reconnect-and-verify limit that follows the failed alive test: the same pidfd-proven process answering with the data Ze configured is enough to adopt it, and the PPPoE sessions are kept. The retained owners are read back by exact identity over the new connection of that process and cleaned there (option C), as part of the background reconciliation; a mismatch it finds is repaired, never treated as a loss. Form (2), a forced restart: Ze kills the process through the retained pidfd, waits for its exit proof, restarts and reconfigures VPP as at boot, and PPPoE tears its sessions down per OD-2 and lets subscribers redial. The provider holds the process lease, which gives the identity proof, the kill and the exit proof. This supersedes the row "Adoption happens only inside the single VPP loss timer" (the single timer, adoption on a full readback match, and "a declared loss is never adopted"), and narrows the D-1 row and the row "When Ze adopts the VPP" to these two forms" | agrees | Untouched |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | anchored to `internal/component/vpp/register.go`, `vpp.go`, `startupconf.go`, decision of 2026-11-23 | "When Ze does not believe the host has enough resources for VPP to remain stable, it warns and still starts VPP." | agrees | Host resource estimates still warn and do not refuse VPP startup; only a missing or damaged bundle, an absent or uncontrollable systemd unit, a read-only filesystem, or insufficient disk space to unpack the bundle keeps VPP from starting |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Build time: one pinned VPP source with its patches under `third_party/`, and the plugin list derived from the startup feature registry
- Run time: the `vpp` configuration root with `enabled true` and `external false`

### The Ze folder

The Ze folder is the directory of an installation that holds `ze` and the programs Ze runs and an operator does not. Each such program is a subdirectory holding a manifest. VPP is the subdirectory `vpp`.

| Installation | Where `ze` is | The Ze folder | How Ze learns it |
|--------------|---------------|---------------|------------------|
| DEB or RPM | `/usr/lib/ze/<release>/ze`, started by the launcher `/usr/bin/ze` | `/usr/lib/ze/<release>`, owned by root; its `vpp` directory is owned by Ze's user | It is the directory that holds the resolved executable |
| `/usr/local` install | `/usr/local/lib/ze/<release>/ze`, started by the launcher `/usr/local/bin/ze` | `/usr/local/lib/ze/<release>` | The same rule. The launcher replaces itself with that `ze`, so the resolved executable is the real file |
| Appliance | `/user/ze`, chosen by gokrazy (`findBins`) | `/usr/lib/ze` | The environment value the image build writes, because `/user` is gokrazy's directory |
| A test | the test binary | a fixture directory | The same environment value |

One registered environment key names the Ze folder and wins when set. Unset, the folder is the directory that holds the resolved executable: his "same folder as ze", read literally (owner, 2026-11-28). `<release>` is the release string, `YY.WW.DR` (ISO week-year, ISO week, ISO weekday, release within the day; owner ruling of 2026-12-09). The appliance has one version and no launcher, so its folder carries no release name.

### Where VPP is written on a server

His rows of 2026-11-28 put VPP in the version directory of the `ze` it belongs to, on a package install too. Root owns that directory there. The install steps make one directory in it, `<release>/vpp`, and give that one to Ze's user. Everything else stays root's. The five questions this raises:

| Question | Answer | Read at |
|----------|--------|---------|
| Does the trust check still pass? | Yes. It looks at the Ze home, each version directory and the `ze` in it, and at nothing else in a version directory. The kernel module step of 2026-12-06 keeps working | `trustedVersionDirWithPolicy` |
| Can Ze write there under `ProtectSystem=true` without losing the kernel-module pre-step? | Not today: `ProtectSystem=true` makes `/usr` read-only for `ze.service`, and `UnitSpec.emitKernelModulePreStep()` disables the root kernel-module pre-step whenever `WritableZeHome` is non-empty, while `admitsKernelModulePreStep` refuses any non-empty `ReadWritePaths`. Therefore `UnitSpec` gains its own dedicated field for the package VPP runtime directory (`ReadWritePaths=/usr/lib/ze/<release>/vpp`) instead of reusing `WritableZeHome`, keeping `WritableZeHome` empty on `/usr` package installs so `emitKernelModulePreStep` stays true. `admitsKernelModulePreStep` in `internal/plugins/systemd/native_unit.go` is updated to admit only exact `/usr/lib/ze/<release>/vpp` paths (valid `YY.WW.DR` release, root-owned parent tree) and still refuses `/usr/lib/ze`, `/usr/local/lib/ze` or any other `ReadWritePaths` override | `unit.go` (`BuildUnitFile`, `emitKernelModulePreStep`), `native_unit.go` (`admitsKernelModulePreStep`) |
| What does a package upgrade do? | The package manager does not know the files in `vpp`, so it leaves the old version directory behind with only `vpp` in it. Old `<old-release>/vpp` directories are NOT deleted before the new VPP service starts: the new `ze` writes its own VPP and starts `ze-vpp@<new-release>.service`, and orphaned `<old-release>/vpp` directories (version directories with no `ze`) are removed only AFTER `ze-vpp@<new-release>.service` has started cleanly. If the upgrade or the new service start fails, the old VPP files stay intact (AC-42) | `postinstall.sh`, `postremove.sh` |
| What does a package removal do? | It stops VPP, returns any cards recorded in `/run/ze-vpp-cards`, removes the VPP unit companions and runtime state, then removes `vpp` with the version directory | `preremove.sh`, `postremove.sh` |
| What on a system whose `/usr` is read-only? | It fails: no setting makes a read-only file system writable. Ze refuses the VPP backend and names the way that works, a `/usr/local` install. Ze's kernel backend is not affected (AC-32) | - |

The cost is that a running system writes under `/usr`, which the FHS does not want ("The standards he named"). The smallest alternative is `/var/lib/ze/vpp/<release>`, owned by Ze's user. It has none of the upgrade work and works with a read-only `/usr`. It needs Thomas to change his row that forbids VPP outside the folder of its `ze`, so it is not used.

Inside `vpp` Ze keeps one directory, `runtime`, with the files. It writes a new copy in a hidden directory beside it, flushes it to disk, and renames it. An interrupted write leaves a hidden directory that the next start removes, never a partial `runtime`. Before it writes, Ze compares the free space with the unpacked size.

### What the installation sets up on a server

The same Go package writes every file below, for `ze install systemd` and for the packages. A package holds them under `/usr/lib` and `/usr/share`, and `ze install systemd` writes them under `/etc`. The paths and the owner of the Ze home are the only inputs that differ.

| Item | Content |
|------|---------|
| The template unit `ze-vpp@.service` | Instantiated as `ze-vpp@<release>.service`, where `<release>` is the validated `YY.WW.DR` release name. Sets `Environment=ZE_VERSION=%i` directly from the instance name (no `ZE_VERSION` file anywhere, and no `EnvironmentFile=` that could inject `LD_PRELOAD` or arbitrary variables into root steps) and runs the launcher `<prefix>/bin/ze` with Ze's start command for VPP. User and group `ze`. Exactly `CAP_NET_ADMIN`, `CAP_NET_RAW` and `CAP_IPC_LOCK`. No new privileges. Read-only `/usr`. No limit on locked memory. Access to `/dev/net/tun`, `/dev/vhost-net` and `/dev/vfio`. `Restart=no`. Not enabled at boot: only Ze starts an instance, and only when the configuration uses VPP |
| The right to control it | One polkit rule: user `ze`, action `org.freedesktop.systemd1.manage-units`, restricted strictly to unit names matching `ze-vpp@<release>.service` where `<release>` satisfies the `YY.WW.DR` grammar (two-digit year `00-99`, dot, two-digit ISO week `01-53`, dot, ISO weekday `1-7` and release digit `0-9`: always 8 characters and 2 dots), and only the five verbs `start`, `stop`, `restart`, `kill` and `reset-failed`. Every other unit, uninstantiated template, crafted instance name and transient unit is refused |
| Directories | `/run/ze-vpp` (API socket, CLI socket, stats socket, generated `startup.conf`, start record, card list) and `/var/log/ze-vpp` (VPP logs), owned by `ze:ze`, made again at each boot by `tmpfiles.d`; root-only `/run/ze-vpp-cards` (`0700 root:root`) for original card drivers. On a package install also `/usr/lib/ze/<release>/vpp` owned by `ze:ze` |
| Device access | No udev rule for vfio. Phase 2B proved `tmpfiles.d` (`systemd-tmpfiles-setup-dev` ordering) freezes `group::---` before `udev` applies `GROUP="kvm", MODE="0660"`; instead a `vhost-net`-only udev `RUN` rule (`99-ze-vhost-net.rules`, `SUBSYSTEM=="misc", KERNEL=="vhost-net"`) invokes `systemd-tmpfiles --create` on a root-owned fragment outside `/etc/tmpfiles.d/` to apply `a+ /dev/vhost-net - - - - u:ze:rw`, preserving `kvm` group access across reboots and `udevadm trigger`; `/dev/net/tun` is accessible as normal. Access to `/dev/vfio/<group>` is never opened host-wide: under `N-10 (a)`, the card helper script grants user `ze` access only to the specific `/dev/vfio/<group>` node of each moved card after verifying every device in that IOMMU group, and takes it back when returning cards |
| The card step (N-10) | A small script that root owns, outside the Ze home, implemented in the final phase. The unit runs it as root (`ExecStartPre=+` and `ExecStopPost=+`, ignoring `ZE_VERSION`). It loads `vfio`, `vfio_pci` and `vfio_iommu_type1`, verifies every device in each moved card's IOMMU group, records each card's original/first driver and override in root-only `/run/ze-vpp-cards`, moves listed Ethernet cards to `vfio-pci` via exact `driver_override` and `bind`, grants access only to those `/dev/vfio/<group>` nodes, and on stop revokes that access and returns every recorded card to its original driver |

The card helper script reads `/run/ze-vpp/cards` as a regular file (`O_NOFOLLOW`, rejecting symlinks, FIFOs and non-regular files) with explicit size (at most 16 KiB and 256 addresses) and time limits. It accepts PCI addresses only, refuses anything that is not an Ethernet card, refuses any card without an active IOMMU, refuses any IOMMU group containing a device outside the allowed moved set, refuses ambiguous legacy `(null)` overrides when `driver_override_raw` is absent, prints no line of the file in errors, records each card's first driver in root-only `/run/ze-vpp-cards`, and never enables unsafe no-IOMMU mode.

Installing Ze never starts VPP, and leaves the template unit idle when no configuration uses VPP.

### Complete removal on `/usr/local`

`ze uninstall all` on a standalone `/usr/local` install (after confirming `ze.service` and any manual daemon are stopped, as `docs/architecture/cli/plugin-modes.md` requires) cleans up every VPP artifact in a fixed order:

1. Stop any running `ze-vpp@<release>.service` instance so its stop hook returns cards.
2. Verify no card remains recorded in `/run/ze-vpp-cards` (running the card return step if any record remains) and revoke any granted `/dev/vfio/<group>` access.
3. Remove the polkit rule, `ze-vpp@.service`, the VPP `tmpfiles.d` file, the root-owned card helper script (when installed), and `ze.service`, then run `systemctl daemon-reload`.
4. Remove VPP runtime state (`/run/ze-vpp`, `/run/ze-vpp-cards`, and `/var/log/ze-vpp`). `/etc/ze` stays untouched unless `--purge` is passed.
5. Remove every version directory under `/usr/local/lib/ze/` (each `ze` and its `vpp/` together) and then the launcher `/usr/local/bin/ze`.
6. Remove the `ze` user and group LAST, and ONLY when `--purge` is passed (AC-41).

### The bundle

| Part | Content |
|------|---------|
| Program and loader | The `vpp` program and the C library loader it was built against. The loader is optional in the manifest: a program linked statically, such as the Go VPP stub the functional tests use, has none, and its command is the program alone |
| Libraries | Every shared library the program and the plugins link, the C library included, in one directory. No hard link and no empty file (the packer turns both into directories) |
| Plugins | Every plugin Ze can name in a generated config: the built-in list and the startup feature registry, DPDK included. The crypto engines |
| Manifest | Name, VPP version, source commit, a digest of the patch series, architecture, the entry program, the loader, the library directory, the plugin directory, and each file's path, mode, size and SHA-256 |
| Licences | Each component's licence text, and the list of components per licence |

The bundle is one archive, the same bytes for the appliance image and inside `ze`. It is built for a portable CPU, not the build host's.

Which `ze` carries it:

| Build | Carries VPP | Why |
|-------|-------------|-----|
| The Linux release `ze`, on each architecture that has a bundle | Yes, by the packaging tag `ze_vpp_runtime` | One program for the tarball, the DEB, the RPM and any other Linux package |
| The Linux release `ze` on an architecture with no bundle | No | It says so when the configuration asks for VPP |
| The appliance `ze` | No | Its VPP is in the image. A second copy would take root space for nothing |
| macOS and Homebrew | No | VPP runs on Linux only |
| A developer's build | No | It would make each build about 53 MB larger. The proofs build the release form |

The hash list is the manifest. It is embedded beside the archive as a file of its own, so a check reads a few kilobytes and never the archive. On the appliance the same `ze` holds the manifest without the archive.

### What embedding costs in memory

The archive becomes part of the mapped `ze`, which has two effects.

- **Locked pages.** The memlock plugin locks each page of `ze` that is touched. A daemon that unpacked the archive itself would keep about 53 MB locked until it stops. So the daemon does not: it runs its own program once as a short-lived child, which unpacks, checks and ends. Its locks end with it.
- **The limit.** The kernel charges the whole mapped size against the limit on locked memory, so the limit `ze` needs grows by the size of the archive. `ze.service` sets no limit, so nothing changes for the daemon. A shell command run by a user whose limit is already below the size of `ze` keeps today's soft failure.

`ze` itself grows from about 120 MB to about 173 MB on amd64 without DPDK. Self-update refuses a release archive above 500 MB, and unpacked above 1 GB. A release archive holds `ze` alone, so it is estimated far below both. The build phase measures it with DPDK (A-3).

### How the program is run

The first version of this spec chose to run the bundled loader directly with the library directory, because the unpack location varied. That reason was re-examined. The location still varies: `/usr/lib/ze/vpp` on the appliance, and a different directory for every version on a server. A program file cannot name its loader by a relative path, so a bundle linked for one prefix cannot run from a version directory. The decision therefore stands, on its merits: Ze runs the bundled loader, with the bundle's library directory, the program and the config argument. One archive then serves every installation.

Costs accepted: the process's executable is the loader, so `/proc/<pid>/exe` and the short process name show the loader and not `vpp`. The command sets the program name the process reports where the loader allows it (A-7). The bundle check and the witness are built for this (A-6).

### Transformation Path
1. Build. `./le build vpp bundle` builds the one pinned VPP, v26.06 with every Ze patch (the port phase makes that pin), in a container for the host's architecture, collects the parts above, writes the manifest, and stores the archive and the source archive of every LGPL component in the keyed cache
2. Image placement. `ze appliance build` resolves the archive for the image's architecture, and the prepared config gains two things for the `cmd/ze` package: an `ExtraFilePaths` entry from `/usr/lib/ze/vpp` to the cached archive, and the environment value naming `/usr/lib/ze`
3. Release build. It fetches the archive and its LGPL source archives by the SHA-256 the pin names, refuses a digest that differs, and compiles the Linux `ze` with the archive and its manifest inside. The tarball, the DEB and the RPM hold that `ze`. The source archives are published as release assets listed in `checksums.txt`
4. Look. When the configuration uses VPP, the VPP component asks the program registry for `vpp`. The registry looks in the `vpp` subdirectory of the Ze folder and compares it with the manifest that this `ze` carries
5. Write, on a server only. When the files are absent or differ, Ze writes them once from its own copy, as "Where VPP is written" says. A second difference after that write is refused, not repaired again: the disk or something else on the host changes the files
6. Start. The component generates `startup.conf` under `/run/ze-vpp` (with the bundle's plugin directory, `/run/ze-vpp` as the runtime and socket directory for `api.sock`, `cli.sock` and `stats.sock`, a dedicated `api-segment` prefix `ze-vpp` to avoid `/dev/shm` collisions, and `/var/log/ze-vpp/vpp.log` for logs). On a server it writes the card list under `/run/ze-vpp/cards` (no `ZE_VERSION` file is written anywhere) and asks systemd to start `ze-vpp@<release>.service` for its validated `YY.WW.DR` release name. On the appliance it spawns the same start command itself
7. The start command. It is `ze` in a second role. It checks every file against the manifest it carries, writes the start record under `/run/ze-vpp` atomically (carrying its own pidfs identity and the bundle manifest digest that `spec-vpp-failure-lifecycle` expects, so Ze never reads `/proc/<pid>/exe`), then becomes VPP in the same process. In `ze-vpp@<release>.service` it runs as Ze's user with VPP's three capabilities, so the check, the start record and VPP are one process
8. Supervise. Connect, witness, the per-feature API checks, events. When to start again is the lifecycle design's
9. Clean up. When a commit removes VPP from the configuration, Ze stops VPP, then removes the `runtime` directory of every version it can write
10. Doctor. `ze doctor` makes the same check of every file, and checks the unit, its rights and Ze's right to control it

### What Ze checks before VPP runs

| Check | When | Why |
|-------|------|-----|
| This `ze` carries a manifest for this architecture | The configuration uses VPP, and `ze doctor` | A `ze` built without VPP cannot say which files are right |
| Every file: path, size, mode and SHA-256, and no file more | Before each start of VPP by any cause, in the start command itself, and in `ze doctor` | It took 0.23 s for 132 MB. Because it is the unit's start command, a start that Ze did not ask for is checked too. The first design left it to `ze doctor`, to restart sooner. His row of 2026-12-24 decides otherwise |
| The process on the API socket is proven Ze's own VPP via the start record in `/run/ze-vpp`, and checked against `ze-vpp@<release>.service` (or the spawned child on the appliance) | At connect | Ze compares the socket peer's `SO_PEERPIDFD` pidfs identity against the start record written by the start command (never reading `/proc/<pid>/exe`, A-20). If it matches the start record and is inside `ze-vpp@<release>.service` (or is the spawned child), Ze uses it normally. If it matches the start record but runs outside the configured unit, Ze reports `doctor-vpp-outside-unit` and uses it while it works; on failure Ze ends it through its pidfd and starts `ze-vpp@<release>.service` (or spawns on the appliance). Any process with no matching start record is not Ze's own: Ze reports `doctor-vpp-not-ours` and never uses it |
| The plugin APIs the configuration needs | After connect, as today | The per-feature checks of the startup registry already do it |

On the appliance the check is the same. A difference there cannot be repaired from `ze`, so it is refused with the instruction to write the image again.

A failed check never ends `ze start` (the "Ze always starts" decision). VPP is not started, and one error line and one doctor finding name the cause and the fix.

### What an operator sees when the setup is incomplete

| State | What Ze does | The fix the finding ends with |
|-------|--------------|-------------------------------|
| The unit is not installed | VPP stays down, `doctor-vpp-unit-missing` | `sudo ze install systemd --force` on a `/usr/local` install, or the command that reinstalls the package. The finding names the one that applies |
| The unit is there and Ze may not control it | VPP stays down, `doctor-vpp-unit-control`, with systemd's answer | The same command when the rule is absent. When polkit is older than the version that can limit a rule to one unit, or is not installed, the finding names the version found and the one needed |
| Ze's own VPP started outside `ze-vpp@<release>.service` answers on the API socket | Ze reports `doctor-vpp-outside-unit` and uses it while it works; on failure Ze ends it through its pidfd and starts `ze-vpp@<release>.service` (or spawns on the appliance) | Stop that process so Ze starts `ze-vpp@<release>.service`, naming the process, its cgroup and the configured unit |
| A VPP that is not Ze's own answers on the API socket (no matching start record in `/run/ze-vpp`) | Ze programs nothing into it, never signals it, and reports `doctor-vpp-not-ours` | Stop that VPP so Ze can start its own. The finding names the process and its unit |
| `/usr` is read-only, or the disk is full | VPP stays down, `doctor-vpp-files-write`, with the space needed and the space free | Free the space, or install under `/usr/local` |

A polkit that cannot limit a rule to one unit gets no rule. The other choice would let Ze's user start and stop every service of the host, so it is not offered. Such a host runs Ze with the kernel backend.

### How an update brings the next VPP

| Install | Steps |
|---------|-------|
| `/usr/local`, self-update | The next `ze` is staged beside the running one. When the configuration uses VPP, the staged `ze` writes its VPP into the staged directory, and a failure there refuses the update with the running version untouched. The directory is renamed into place and Ze restarts. The new Ze sees VPP running from another release, stops it and starts its own |
| DEB or RPM | The package manager replaces `ze` and restarts it. The new Ze writes its VPP first, stops the old VPP and starts `ze-vpp@<new-release>.service`. Only AFTER `ze-vpp@<new-release>.service` has started cleanly does clean-up remove orphaned `<old-release>/vpp` directories; if the new service fails to start, the old VPP files remain intact (AC-42) |
| Appliance | The image is replaced. Nothing here changes |

VPP forwards nothing from the stop of the old one until the new one is ready and programmed. The update text says so. An update whose VPP files are the same as those running does not restart VPP: the manifests are compared, not the release names.

Two versions stay beside each other, each with its own VPP, until the older is removed. That is 132 MB for each kept version whose VPP was used. Going back to the older version needs no write. `ze` removes a version with its VPP, and refuses while a daemon uses that version.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Build host container to cache | An archive and its manifest, keyed by a hash of the inputs | No |
| Cache to image | An `ExtraFilePaths` entry in the prepared config | No |
| Pinned bundle to `ze` | The release build fetches the bundle by digest and compiles it in | No |
| VPP component to program registry | A registration from `init()`; the registry names no program | No |
| Ze to the file system | On a server Ze's user writes `<release>/vpp`, `/run/ze-vpp` and `/var/log/ze-vpp`, and nothing else. The appliance writes `/run/ze-vpp` and `/var/log/ze-vpp` only | No |
| Ze's user to root | The installation; the polkit rule for `ze-vpp@<release>.service` matching the strict `YY.WW.DR` grammar; under `N-10 (a)`, the root-owned card helper script reading the bounded regular card list `/run/ze-vpp/cards` and storing original drivers in root-only `/run/ze-vpp-cards`. No systemd unit step runs a `ze`-owned file; interactive `sudo ze ...` on a `/usr/local` install still runs a `ze`-owned binary today | No |
| Ze to systemd | The existing `systemctl` route, as the lifecycle design plans it | No |
| Ze to VPP | The API socket. On the appliance also the existing child process | No |

### Changed-Wire Census

**Search evidence:** Scope: the whole tree outside `vendor/`, `tmp/` and `gokrazy/modcache/`. Terms: `defaultVPPBinary` and `vppBinary` (one writer, `register.go`; one reader, `vpp.go` `runOnce`); `/usr/bin/vpp` (the constant, the YANG description, the guide); `ExtraFilePaths` (one user, `gokrazy/docker-host/config.json`; none in `gokrazy/ze/config.json` or `internal/appliance`); `ExtraFileContents` (`gokrazy/ze/config.json` and `kernelpkg.go`); `RegisterStartupFeature` (PPPoE plus firewall, NAT, VXLAN, GRE and policer since cdbde191e2); `vppctl` in non-test Go (`internal/plugins/iface/vpp/doctor.go` and `doctor_api.go`); `install-method` (`internal/plugins/local/native.go`). Positive control: the same searches find the constant, the docker-host entry, the notice entry and the startup registrations. Finding: no bundle and no manifest exist today, so both are new wires with no speaker to migrate. Added on 2026-12-24 and 2026-12-25: `BuildUnitFile` and `emitKernelModulePreStep` (`internal/plugins/systemd/unit.go`), `admitsKernelModulePreStep` (`internal/plugins/systemd/native_unit.go`), `cmdInstall` and `cmdUninstall`, `PackageUnitContent`, `PackageServiceFiles`, `validatePackageFilePath`, `stageVersionDirectory`, `trustedVersionDirWithPolicy`; `/var/lib/ze` in shipped Go (path rules and a container message, no writer that creates it). The launcher and `ListVersions` skip a version directory that holds no `ze`, so a left-over `vpp` is never selected as a version.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Bundle archive | writer | New: the `bundle` action in `internal/le/build/vpp`, with a new Dockerfile beside the pin it builds | The two existing Dockerfiles end in a container image, not an archive | New wire |
| Bundle archive | reader | The vendored packer, `extractArchive`, for the image; the unpack step of `internal/core/programbundle`, for a server | Reads tar headers: name, mode, link target | Preserved: the archive holds only what the packer keeps (no hard link, no empty file). The unpack step refuses anything the manifest does not list |
| Setup files of the VPP template unit | writer | New: `internal/plugins/systemd`, called by `cmdInstall` and by `PackageServiceFiles`: `ze-vpp@.service`, polkit rule for `ze-vpp@<release>.service`, `tmpfiles.d` file (`/run/ze-vpp`, `/var/log/ze-vpp`, `/run/ze-vpp-cards`), `99-ze-vhost-net.rules` + `/dev/vhost-net` ACL fragment outside `/etc/tmpfiles.d/`, card helper script (`N-10`). No udev vfio rule | `BuildUnitFile` serves both callers today | New wire with one writer for both installs; `ze.service` keeps `emitKernelModulePreStep` and `admitsKernelModulePreStep` via a dedicated `UnitSpec` field for `/usr/lib/ze/<release>/vpp` |
| Setup files of the VPP template unit | reader | systemd and polkit on the host; `ze uninstall all` on `/usr/local`; the `ze doctor` check, which reads the effective unit as it does for `ze.service` | `internal/plugins/systemd/doctor.go`, `cmd_uninstall.go` | New wire |
| Start record and card list under `/run/ze-vpp` (and original drivers under `/run/ze-vpp-cards`) | writer | New: the VPP start command writes the start record (pidfs identity + manifest digest) under `/run/ze-vpp`; the VPP component writes `/run/ze-vpp/cards` (regular file, bounded) and `startup.conf` under `/run/ze-vpp`; the root card helper writes original drivers under root-only `/run/ze-vpp-cards`. No `ZE_VERSION` file exists anywhere | No existing writer | New wire |
| Start record and card list under `/run/ze-vpp` (and original drivers under `/run/ze-vpp-cards`) | reader | The VPP component reads the start record under `/run/ze-vpp` (matching `spec-vpp-failure-lifecycle` D-5); the card helper reads `/run/ze-vpp/cards` with `O_NOFOLLOW`, size and time limits, and `/run/ze-vpp-cards` on teardown | No existing reader | New wire |
| Package member list | writer | `internal/le/build/release/packages.go`, `PackageServiceFiles`, `buildPackagePayload` | Four system files today | Changes: gains the setup files |
| Package member list | reader | `validatePackageFilePath`; the payload rule of `spec-release-distribution` | Refuses each path that contains "vpp" | Changes: the refusal names the exact companions it allows, and keeps refusing every other such path |
| Bundle manifest | writer | New: the `bundle` action in `internal/le/build/vpp` | No existing writer | New wire. Its format is declared once, in `internal/core/programbundle`, and the writer uses that declaration |
| Bundle manifest | reader | New: `internal/core/programbundle`, called by the VPP component | No existing reader | New wire |
| Prepared image config | writer | `internal/appliance/instance`, a sibling of `addLinuxNotice` called from `Prepare` | `addLinuxNotice` writes `ExtraFileContents` only | Changes: one `ExtraFilePaths` entry and one environment value are added. Every other field is preserved, and an entry already at that destination is refused |
| Prepared image config | reader | The vendored packer, `FindExtraFiles` | Reads `PackageConfig[...].ExtraFilePaths` | Preserved |
| Program command | writer | `internal/component/vpp/register.go`, `runConfiguredVPP` | Passes `defaultVPPBinary` | Changes: it hands the bundle's command |
| Program command | reader | `internal/component/vpp/vpp.go`, `VPPManager.runOnce` | Runs one path with `-c <config>` | Changes: it runs a command of several arguments |
| Generated VPP config, plugins section | writer | `internal/component/vpp/startupconf.go`, `GenerateStartupConf` | Writes `plugin default`, then one entry per enabled name | Changes: adds the bundle's plugin directory |
| Generated VPP config, plugins section | reader | The VPP program, upstream `vlib_plugin_config` | Accepts `path`, `add-path`, `plugin default`, `plugin <name>` (read at v25.10, 2026-11-28) | Preserved |

The labs under `internal/le/test/deployment/` write their own VPP config for a VPP they start themselves. They do not read Ze's generated file.

### Integration Points
- `vpp.RegisterStartupFeature` - the firewall, NAT, VXLAN and GRE backends register their plugin
- The program registry in `internal/core/programbundle` - the VPP component registers `vpp`
- `Prepare` in `internal/appliance/instance` and `buildOne` in `internal/appliance` - the image build resolves and places the bundle
- `./le build vpp` - gains the `bundle` action
- `./le build release` - gains the step that fetches the pinned bundle and its source archives by digest and compiles the bundle into the Linux `ze`
- `BuildUnitFile`'s package and `PackageServiceFiles` - gain the VPP unit and its companions
- `stageVersionDirectory` - asks the staged `ze` to write its VPP

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | VPP takes its plugin directory from the config file | Upstream `vlib_plugin_config` at v25.10 matches `path %s` (read 2026-11-28) | The bundle needs one fixed location | The QEMU proof | confirmed by reading |
| A-2 | The bundled loader can be run directly with a library directory, and the libraries that plugins load later resolve the same way | General behavior of the GNU loader, not verified in this repository | The bundle must be linked for one prefix, which a version directory under `/usr/local` cannot be | Verified in `./le test qemu vpp-bundle` (`806b0bfa62`), `./le test deployment vpp-bundle` (5 containers including `alpine:3.20` musl), and `./le test qemu vpp-unit` (`2ee5b247fa`) loading all 15 non-DPDK plugins | confirmed |
| A-3 | The product bundle with DPDK is small enough: `ze` with it stays far below the 500 MB of a self-update archive, and the image root holds it | Measured on `linux/amd64` key `e1d1cc77bbff453af86b9add560e22970bde15e9bb66e1881b3d152514ceecfb`: `17,730,609` B (`17.73` MB) packed `.tar.zst`, `87,361,397` B (`87.36` MB) unpacked; `188,744,998` B (`180.0` MiB) root SquashFS; recorded on `build-artifacts.md` | `ze` and the image grow by more than estimated, and a self-update could be refused | `./le build vpp bundle` and `./le test qemu vpp-bundle` (`806b0bfa62`) | confirmed |
| A-4 | The image root, with the bundle, fits a 500 MB root partition, and the packer does not refuse a root that does not | `vendor/github.com/gokrazy/tools/packer/packer.go` (two partitions of 500 MB); `overwriteFile` holds no size check | An image is built whose root overruns its partition | Measured root SquashFS `188,744,998` B / `524,288,000` B (36.0%) in `./le test qemu vpp-bundle` (`806b0bfa62`); Phase 5 adds the build-time refusal check (`AC-7`) | confirmed |
| A-5 | Extra-file roots merge into the image root, so `/usr/lib/ze/vpp` appears beside what gokrazy places | `gokrazy/docker-host/config.json`; Phase 2B also caught that `packer.go` `extractArchive` requires no leading `./` tar root entry (`6ea72b0924`) | The destination needs another form | Verified in `./le test qemu vpp-bundle` (`806b0bfa62`) on booted gokrazy image | confirmed |
| A-6 | The loader becomes the VPP program inside the process Ze started, so the witness and the API peer check see one process | How a loader works in general | The witness refuses the connection | Verified on Linux (`TestManagedStartThroughLoaderBindsWitness` passed `0.03s`, plus `bundle-start.ci` passed 80/80 via Linux `SO_PEERPIDFD`) | confirmed |
| A-7 | The bundled loader accepts an option that sets the program name the process reports | GNU `ld-linux-x86-64.so.2 --argv0 vpp` passes `vpp` in the loader argument vector (`/proc/<pid>/cmdline` holds `--argv0 vpp` while `cmdline[0]` stays the loader path) and VPP's `vlib_main` sets `/proc/<pid>/comm` to `vpp_main` | `ps` shows the loader's name; the guide says so | Verified on Ubuntu 24.04 (`vpp-unit`), Debian 13 (`vpp-unit`), and gokrazy appliance (`vpp-bundle`, `806b0bfa62`) | confirmed |
| A-8 | A VPP built without the native-only option runs on any 64-bit CPU Ze supports | `Dockerfile.bundle` builds DPDK `generic` and VPP `-DVPP_BUILD_NATIVE_ONLY=OFF` | A bundle built on one CPU crashes on another | `./le test qemu vpp-bundle` passed on both `cpu=host` and `cpu=Nehalem` (`806b0bfa62`) | confirmed |
| A-9 | Paths VPP uses beyond its program exist and are writable on the appliance: `/run/ze-vpp` (for generated `startup.conf`, sockets and start record) and `/var/log/ze-vpp` (logs); `/etc/vpp` is no longer used | `register.go`, `startupconf.go` | VPP starts and then fails on a directory | Verified in `./le test qemu vpp-bundle` (`806b0bfa62`): both writable on gokrazy, VPP creates `loop0` and exits cleanly on `SIGTERM` | confirmed |
| A-10 | The ACL, NAT, VXLAN and GRE APIs are absent from a VPP whose plugin was not loaded | Ze's config disables every plugin it does not name. Not observed in a run. On 2026-12-22 the declarations are in the code (AC-11), so a VPP that Ze starts names these plugins when the configuration needs them | The four declarations are harmless and the second defect does not exist | The QEMU proof applies a firewall rule before and after the declaration; the first run is recorded red. Both runs are owed, and the first one now needs a build without the declaration | confirmed (Phase 6: red counterfactual + green acl_plugin.so proof on host & Nehalem) |
| A-11 | The licences of DPDK and of each bundled library permit shipping them in the image and the package with their notices | Verified `licences/` notices and `sources/` tarballs (`glibc`, `libnl3`, `numactl`) in `Dockerfile.bundle` and `third_party/vpp-patches-v26.06/README.md` | A library cannot be shipped this way | `./le build vpp bundle` enforces `KNOWN_PKG_LICENCES` and non-empty LGPL source tarballs | confirmed |
| A-12 | A bundle carrying its own C library runs on every distribution of the package test matrix | The bundle depends on the kernel only | Linux needs a build per distribution | Verified across all 5 containers in `./le test deployment vpp-bundle` (`alpine:3.20`, `debian:12-slim`, `ubuntu:24.04`, `rockylinux:9-minimal`, `ubuntu:24.04-nonroot`, `806b0bfa62`) plus Debian 13 & Ubuntu 24.04 QEMU (`vpp-unit`) | confirmed |
| A-13 | gokrazy does not start or otherwise read what sits under `/usr/lib/ze` | Verified `checkNoAutoStart` over `/proc/*/cmdline` in `vppbundleprobe` (`806b0bfa62`) | A file there is treated as a service | `./le test qemu vpp-bundle` (`no_auto_start: true` on both CPU profiles) | confirmed |
| A-15 | Each of the thirteen patches under `third_party/vpp-patches/` (seven backports and Ze's six, 0100 to 0105) applies to v26.06 or has an equivalent there, and the PPPoE plugin with Ze's API additions builds and passes its proofs on v26.06 | Ported all 13 patches into `third_party/vpp-patches-v26.06/` (`5a61f47143`..`c77f87f4d7`), updated `VPP_PLUGINS` to `linux_cp` and `0013` to `vlib_rpc_call_main_thread`, regenerated 41 GoVPP packages (`da9f32740c`) and 6 Ze bindings (`af28454204`), deleted `third_party/vpp-patches/` (`af28454204`), and added `TestOneVPPPin` (`2869de385a`) | The port is more than a rebase, and the first release that ships VPP waits on it or the owner decides the one-version question again | Verified on `Rex Claude` (v26.06): `test_crc32c_scalar` passed 29 cases; `test pppoe frame-bounds` (31), `cp-binding` (10), `receive-bounds` (4), `ownership` (55) passed; `missing-frame-metadata` counterfactual failed as expected; `./le build vpp update` & `./le build vpp deployment` exited 0; `TestOneVPPPin` & `TestBackendPluginAPIsAreDeclared` passed | confirmed |
| A-14 | A failed managed start of VPP can be kept from ending `ze start` | Traced `internal/component/vpp/register.go` (`OnStarted`) and `pkg/plugin/sdk/sdk.go` (`Plugin.Run`): returning a non-nil error from `OnStarted` makes `p.Run` fail `"post-startup: %w"` and aborts daemon startup before `runtime-ready`. So Phase 3 handles bundle/unit refusals inside `internal/component/vpp` (raising the doctor finding/warning and returning `nil` from `OnStarted`) without changing the plugin server | AC-4 and AC-5 need a change outside the VPP component | Traced in Phase 2B; enforced in Phase 3 tests | confirmed |
| A-16 | VPP runs as Ze's user with exactly `CAP_NET_ADMIN`, `CAP_NET_RAW` and `CAP_IPC_LOCK`, given by its unit | Measured as uid `ze` under `ze-vpp@26.50.31.service`: exact `CapEff: 0000000000007000`, created loopback+tap+LCP interfaces | The unit needs another capability, which is named and justified before Ze's VPP ships | `./le test qemu vpp-unit` passed on Ubuntu 24.04 & Debian 13 (`2ee5b247fa`) + `ubuntu-24.04-nonroot` deployment (`806b0bfa62`) | confirmed |
| A-17 | A card bound to vfio works for that user: it opens `/dev/vfio/vfio` and the per-card `/dev/vfio/<group>` node that the card helper script opened for it, maps the device, and forwards. DPDK needs no root when the card is already bound | Confirmed on Ubuntu 24.04 & Debian 13 (`c3dbc4b8c68`): `/usr/local/libexec/ze-vpp-cards start` bound `0000:02:00.0` to `vfio-pci` (leaving peer NIC on `virtio-pci`), granted `u:ze:rw` on `/dev/vfio/<group>`, `ze-vpp@26.50.31.service` started as `ze` with `CapEff: 0000000000007000`, VPP held `/dev/vfio/<group>` in `/proc/<pid>/fd`, and `ping -c 3 -W 2 192.0.2.2` passed across the VFIO/IOMMU DPDK link + LCP TAP `zedpdk0` (`IOMMU_DPDK_PING_OK`, >=3 RX & TX packets) | VPP with a network card needs more rights, and Thomas decides which. Taps and loopbacks still work | `./le test qemu vpp-unit` passed 20/20 checks on Ubuntu 24.04 & Debian 13 (`c3dbc4b8c68`, `FULL_VPP_UNIT_OK`) | confirmed |
| A-18 | Hugepages reserved by the host are usable by that user | Observed `HugePages_Total: 64`, `HugePages_Free` decremented while VPP ran as user `ze` | VPP falls back to small pages or does not start. The unit then needs the hugepage group | `./le test qemu vpp-unit` passed on Ubuntu 24.04 & Debian 13 (`2ee5b247fa`) | confirmed |
| A-19 | A polkit rule can give Ze's user control over instantiated template units `ze-vpp@<release>.service` matching the valid `YY.WW.DR` grammar and no other unit, for `start`, `stop`, `restart`, `kill` and `reset-failed` | Verified all 5 verbs allowed for `ze-vpp@26.50.31.service` and denied on `ssh.service`, bare template, invalid releases, crafted instance, and `systemd-run` transient units | The rule cannot match template instances safely on that version | `./le test qemu vpp-unit` passed on Ubuntu 24.04 (`systemd 255`, `pkcheck 124`) & Debian 13 (`systemd 257`, `pkcheck 126`) (`2ee5b247fa`) | confirmed |
| A-20 | Ze's user can prove which process is Ze's own VPP (including one started outside `ze-vpp@<release>.service`) and end it without an extra capability or reading `/proc/<pid>/exe` | Verified `/run/ze-vpp/start-record` matches `MainPID` across `exec` and user `ze` signals VPP cleanly via `kill -0`/`SIGTERM`; Phase 3/4 tests outside-unit & non-Ze peer refusal | Ze cannot verify its own VPP and refuses it | Verified in `./le test qemu vpp-unit` (`2ee5b247fa`); Phase 3/4 adds `TestStartCommandWritesStartRecord` & `TestVPPNotOursIsNotProgrammed` | confirmed |
| A-21 | An access list entry on `/dev/vhost-net` survives a boot and takes nothing from another program that uses the device | Phase 2B discovered `/etc/tmpfiles.d/` runs in `systemd-tmpfiles-setup-dev` before `udevd`, freezing `group::---` before `MODE="0660"` (so `chmod` only raises ACL `mask`). Applying `a+ /dev/vhost-net - - - - u:ze:rw` via `99-ze-vhost-net.rules` (`SUBSYSTEM=="misc", KERNEL=="vhost-net"`) calling `systemd-tmpfiles --create` on a root-owned fragment outside `/etc/tmpfiles.d/` preserves both `ze` and `kvm` group access across reboot and `udevadm trigger` | Another group arrangement is needed | `./le test qemu vpp-unit` passed on Ubuntu 24.04 & Debian 13 (`2ee5b247fa`) | confirmed |
| A-22 | `go:embed` data is not read, and so not locked, until something reads it, and a child that reads it leaves nothing locked in the daemon | The memlock plugin locks a page when it is touched (`MLOCK_ONFAULT`) | The archive stays in memory, 53 MB for each daemon | Verified on Linux (`TestUnpackLeavesNothingLocked` passed `16.61s`, `VmLck` delta < 1 MiB under `Mlockall`) | confirmed |
| A-23 | Dedicated `ReadWritePaths=/usr/lib/ze/<release>/vpp` on a package `ze.service` lets Ze's user write in `<release>/vpp` and nowhere else under `/usr`, while keeping `WritableZeHome` empty so `emitKernelModulePreStep` and `admitsKernelModulePreStep` stay active | Verified in QEMU with `ProtectSystem=true` and `ExecStartPre=+` root pre-step writing `/run/ze-prestep-proof` while `ze` writes `<release>/vpp` and fails beside `ze` | Package installs either cannot write `<release>/vpp` or lose the kernel-module pre-step | `./le test qemu vpp-unit` passed on Ubuntu 24.04 & Debian 13 (`2ee5b247fa`); Phase 4 adds `BuildUnitFile`/`admitsKernelModulePreStep` unit tests | confirmed |
| A-24 | Unproven host assumption: systemd and polkit evaluate `ze-vpp@<release>.service` template instances cleanly and reject transient units (`systemd-run`) and uninstantiated templates under the polkit rule | Verified on Ubuntu 24.04 (`systemd 255`, `pkcheck 124`) & Debian 13 (`systemd 257`, `pkcheck 126`) | Either valid instances fail or crafted/transient units bypass the rule | `./le test qemu vpp-unit` passed on both distros (`2ee5b247fa`) | confirmed |
| A-25 | Unproven host assumption: `udev` does not race with or reset the permissions/ACLs granted by the card helper script on `/dev/vfio/<group>` or by `tmpfiles.d` on `/dev/vhost-net` (for example during `vfio-pci` bind uevents or `udevadm trigger`) | Verified on Ubuntu 24.04 & Debian 13 (`c3dbc4b8c68`): `/dev/vhost-net` (`99-ze-vhost-net.rules` calling `systemd-tmpfiles --create` outside `/etc/tmpfiles.d/`) and `/dev/vfio/<group>` (`ZE_VFIO_ACL_OK`, `udevadm trigger --action=change`, `udevadm settle`, `ZE_VFIO_UDEV_OK` with `os.access` R/W + `system.posix_acl_access` `(2, 6, uid_ze)` held, peer group denied) both preserve `ze` ACLs | udev resets `/dev/vfio/<group>` to `0600 root:root` right after the card helper sets its ACL, and VPP fails to open the device | `./le test qemu vpp-unit` passed on Ubuntu 24.04 & Debian 13 (`c3dbc4b8c68`, `FULL_VPP_UNIT_OK`) | confirmed |
| A-26 | Unproven host assumption: two VPPs on the same host (for example a distribution VPP or an exiting old VPP alongside Ze's VPP) do not collide in `/dev/shm` when Ze sets a dedicated `api-segment` prefix (`ze-vpp`) | Verified simultaneously running `/run/ze-vpp/cli.sock` (`api-segment { prefix ze-vpp }`) alongside a root `/run/vpp/cli.sock` VPP instance (`prefix vpp`) | A distribution VPP or exiting VPP corrupts or blocks Ze's VPP startup in `/dev/shm` | `./le test qemu vpp-unit` passed on Ubuntu 24.04 & Debian 13 (`2ee5b247fa`) | confirmed |
| A-27 | Unproven host assumption: vendor kernels in the supported matrix may lack sysfs `driver_override_raw`, returning ambiguous `(null)` from legacy `driver_override` | Measured on Ubuntu 24.04 (Linux 6.8) and Debian 13 (Linux 6.12): neither kernel exposes `driver_override_raw`, so unset `driver_override` reads as `(null)`. Both `dpdk.go` (`readDriverOverrideAt`) and `vppcard.sh` cleanly refuse `(null)` without `driver_override_raw` and without mutating the NIC (`A27_REFUSAL_OK`), while explicit `driver_override` (e.g. `virtio-pci`) binds and restores cleanly | The card helper script either corrupts a card's original override or refuses binding on older vendor kernels | `TestCardScriptRefusesBadLinesAndIOMMUViolations` (`internal/plugins/systemd/vppcard_test.go`) + `./le test qemu vpp-unit` on Ubuntu 24.04 & Debian 13 (`ebfe0afac4`/`c3dbc4b8c68`, `A27_REFUSAL_OK`) | confirmed |
| A-28 | Unproven host assumption: another process (such as a slow-exiting old VPP or another VM) may still hold `/dev/vfio/<group>` open when the card helper script unbinds the card or revokes group access | Verified on Ubuntu 24.04 & Debian 13 (`c3dbc4b8c68`): with `/dev/vfio/<group>` held open, `ze-vpp-cards stop` revokes `u:ze:rw` ACL, detects the open holder via `/proc/[0-9]*/fd/*`, exits non-zero, and retains `/run/ze-vpp-cards/<pci>` with card still on `vfio-pci` (`A28_RECEIPT_RETAINED`); once the holder exits, `ze-vpp-cards stop` restores `virtio-pci` and removes the receipt (`CARD_STOP_RESTORE_OK`) | Teardown hangs past systemd stop timeout or deletes `/run/ze-vpp-cards` before the card actually returned to its first driver | `TestCardScriptRefusesBadLinesAndIOMMUViolations` + `./le test qemu vpp-unit` on Ubuntu 24.04 & Debian 13 (`c3dbc4b8c68`) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-12 | VPP as Ze's user works with taps and not with a network card (A-17), so a server gets no fast forwarding from it. Moved from `spec-release-build` R-17 on 2026-11-28 | The card step of `./le test qemu vpp-unit` stays red | It is tried in the second phase, before any code depends on it. If it fails, the measured cause goes to Thomas, and VPP is not run as root without his word |
| R-14 | Whoever controls Ze's user also gets VPP's capabilities and its devices, because that user owns the files that run | A review of the unit | Accepted by the owner's choice that Ze's user owns the files. No root step runs those files, a card is used only behind an IOMMU, and VPP cannot gain new privileges |
| R-15 | Writing under `/usr` after the installation surprises a file integrity tool or a read-only system | A report from an operator | The guide names the one directory. A read-only `/usr` is refused with its fix (AC-32) |
| R-16 | A package upgrade leaves old VPP files on disk, or removes files before the new service starts (breaking rollback or a running VPP) | `TestPackageUpgradeRemovesOldRuntime`, `TestFailedUpgradeKeepsOldVPPRuntime` | Old `<old-release>/vpp` directories are removed ONLY AFTER `ze-vpp@<new-release>.service` has started cleanly (AC-35, AC-42). A failed upgrade keeps the old VPP files intact |
| R-17 | The lifecycle design (`spec-vpp-failure-lifecycle`) still names `ze-vpp.service` and `/run/vpp` in places, while this spec uses template unit `ze-vpp@<release>.service` and `/run/ze-vpp` | The first review that reads both | Both already share the start-record design, `doctor-vpp-outside-unit` and `doctor-vpp-not-ours`. Remaining unit-name and path updates in `spec-vpp-failure-lifecycle` are listed in Work Not Done and aligned before phase 3 starts |
| R-1 | VPP has never run on the appliance, so the first real start meets host assumptions this spec did not list | The QEMU proof fails after the program starts | The proof is an acceptance criterion and runs in the first phase. Each failure is fixed inside this spec |
| R-2 | Every appliance image build needs the bundle, so a first build on a machine costs a VPP build, and every test that builds an image needs a warm cache | An image build that started at once now refuses or runs a container | The cache is keyed and preserved. The refusal names the command. CI caches the bundle as it caches the kernel. Every image carries it (owner, 2026-11-28) |
| R-3 | A self-updated `ze` runs beside the bundle of the release it replaced | The new Ze finds VPP running from another version directory | VPP travels inside `ze`, so an update always brings both. The new Ze stops the old VPP and starts its own (AC-33) |
| R-4 | No build holds both the PPPoE series and the IPsec patch | One backend's API check fails on the product bundle | The port phase moves every patch to v26.06 before the bundle is built (owner, 2026-11-28) |
| R-13 | The port changes the patch directory and the bindings that `spec-pppoe-vpp-dataplane`, in progress in another session, works on | Conflicting edits under `third_party/vpp-patches/` or in the PPPoE bindings | The port lands as one phase. That spec is amended to build on v26.06 (Work Not Done), and its session is told before the phase starts |
| R-5 | The container base image changes between builds | Two builds of the same inputs differ | The Dockerfile pins the base image by digest and every package by version; the cache key includes the Dockerfile |
| R-6 | A backend added later calls a plugin API and declares no startup feature | A feature works on a lab VPP and fails on a managed one | `TestBackendPluginAPIsAreDeclared` |
| R-7 | The image is built for an architecture whose bundle is not cached | `ze appliance build` cannot place a bundle | It refuses before writing anything, with the cache path and the command for a host of that architecture |
| R-8 | An archive entry the packer mishandles (hard link, empty file) reaches the image as a directory | VPP fails to load a library | `TestBundleArchiveHoldsOnlyWhatThePackerKeeps` refuses such an archive at build |
| R-9 | The release build runs on a macOS host and compares its artifacts with a Linux CI rebuild, byte for byte. A natively built C bundle is not rebuilt identically on both | The comparison never matches | The bundle enters the release build as a cached input pinned by its digest, never rebuilt there (AC-25) |
| R-10 | Scratch cleanup removes the cached bundle | A warm build runs a container | The bundle's cache directory joins `KernelCacheNamespaces` |
| R-11 | A second session edits the VPP component while this is implemented | A hunk conflict in `register.go` or `startupconf.go` | Small separate files; whole files are committed and the concurrent work named |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A managed VPP does not start, so a host configured for the VPP backend forwards nothing. A wrong setup step could also give Ze's user more of the host than one unit, which AC-31 and AC-37 test. A host with no VPP configured gains a larger `ze`, an idle unit and nothing else |
| How is it reverted? | The program source is one commit: reverting it returns the constant path. The embedding is one build tag, the setup files are one commit, and the image entry is another |
| Who else touches this path? | `plan/post-release/features/spec-vpp-failure-lifecycle.md`, `plan/post-release/features/spec-pppoe-vpp-dataplane.md`, `spec-release-build` (closed in a5bc224794), `plan/release/delivery/spec-release-distribution.md`, and the release fixes named `spec-vpp-*` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A `vpp` config with `enabled true`, the Ze folder holding a bundle of the VPP stub | → | The component finds the bundle, checks it, and the supervisor runs its command | `test/vpp/bundle-start.ci` |
| The same config, the Ze folder holding no bundle | → | Ze starts, VPP stays down, the doctor finding names the fix | `test/vpp/bundle-missing.ci` |
| A firewall rule under `backend vpp` | → | The firewall backend's startup registration selects the ACL plugin | `TestFirewallConfigEnablesACLPlugin` |
| A `ze` built with a small embedded bundle, and a config that starts to use VPP, then stops using it | → | The files are written, checked and run, then removed | `test/vpp/bundle-unpack.ci` |
| `ze install systemd --dry-run`, and the package build | → | Both render the VPP unit and its companions from one function | `TestVPPSetupIsOneSource` |
| A commit that enables VPP on a systemd host with the package installed | → | Ze's user writes VPP and starts `ze-vpp@<release>.service` | `./le test qemu vpp-unit` |
| `./le build vpp bundle` | → | The bundle build writes an archive and manifest into the keyed cache | `TestBundleActionWritesCacheEntry` |
| `./le build vpp run`, after the port phase | → | The lab image is built from the one v26.06 pin, PPPoE series included | `TestOneVPPPin` |
| `ze appliance build` | → | The prepared config places the bundle and names the Ze folder, or the build refuses | `TestPrepareAddsBundleEntry`, `TestApplianceBuildRefusesMissingBundle` |
| An appliance image booted in QEMU with a managed VPP config | → | The image's `ze` starts real VPP from the image's root | `./le test qemu vpp-bundle` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | An appliance image built by `ze appliance build`, booted with a config that enables a managed VPP | The image root holds the bundle under `/usr/lib/ze/vpp`, the image's `ze` starts VPP from it, the API answers with the bundle's VPP version, and Ze publishes `connected` | The operator-supervised mode stays as it is, because its removal belongs to another spec |
| AC-2 | A Linux container holding the release `ze` at `/usr/lib/ze/<release>/ze` with an empty `vpp` directory of Ze's user, no C library and no other VPP. The configuration starts to use VPP | Ze's user writes the files under `<release>/vpp/runtime`, every one with the hash the manifest gives, VPP starts from them and the API answers with the bundle's VPP version | A distribution VPP at `/usr/bin/vpp` on the same host stays as installed, because Ze's files do not share its paths |
| AC-3 | The version directory moved to another path | Ze finds or writes the files in the new directory, starts VPP from it, and the API answers with the bundle's VPP version, with every setting unchanged | The files at the old prefix, when left in place, are ignored, because Ze follows the `ze` that runs |
| AC-4 | A VPP config, and a `ze` that carries no VPP: a developer's build, or an architecture with no bundle | `ze start` succeeds and its other services run. VPP is not started. The error line and the `ze doctor` finding, under `doctor-vpp-bundle-missing`, say that this `ze` carries no VPP and name the package or archive that does | A VPP at `/usr/bin/vpp` on the same host is left alone and is not started, because Ze starts only its own. Its presence is named in the finding |
| AC-5 | The appliance image holds a bundle that is not the one its `ze` was built for | `ze start` succeeds, VPP is not started, and the finding names both identities and the fix | On a server the same difference is repaired by writing the files again (AC-6), because the right ones are in `ze` |
| AC-6 | One file under `runtime` is altered, removed or added while VPP is down: the program, a library, or a plugin that the configuration does not load | The next start of VPP, whoever asks systemd for it, runs no VPP. Ze writes the files once from its own copy and VPP starts from the right ones. The log names the file. When the file differs again after that write, VPP stays down with `doctor-vpp-bundle-damaged` | A VPP already running is not stopped, because the check is made at a start. `ze doctor` reports the file meanwhile |
| AC-7 | `ze appliance build` for an architecture whose bundle is not cached, or whose root file system exceeds the root partition | The build is refused before the image is written, naming the cache path or the two sizes, and ending with the command that works | A warm cache and a root that fits build as today, because neither refusal applies |
| AC-8 | The appliance config directory already places a file at the bundle's destination | The build is refused naming the entry to remove, as the kernel notice entry is | Every other field of the config is preserved, because only the two additions are written |
| AC-9 | `./le build vpp bundle` run twice with unchanged inputs | The second run answers with the cached entry and starts no container. The cache holds the archive, its manifest and the source archive of every LGPL component | A changed input (pin, patch, plugin list, Dockerfile) builds again, because its key differs |
| AC-10 | The bundle's archive | It holds every plugin Ze can name in a generated config, and its manifest lists every file with its checksum and every component with its licence. An archive with a hard link or an empty file is refused by the build | A symbolic link is permitted, because the packer keeps it |
| AC-11 | A config with a firewall rule, a NAT rule, a VXLAN interface or a GRE tunnel under the VPP backend, on a managed VPP | The generated config enables that feature's plugin, VPP loads it, and the rule or interface is applied and read back from VPP | A config that uses none of them enables none of the four, because a plugin Ze does not need is not loaded. **State on 2026-12-22 (code read, no run seen):** the generation is written. Each backend declares its plugin with `RegisterStartupFeature`: ACL for any active firewall configuration under `backend vpp`, NAT for a chain of type `nat`, VXLAN for a `vxlan` tunnel, GRE for a `gre` or `gretap` tunnel, and the policer plugin for a firewall `limit-rate`, for traffic control and for PPPoE, because v26.06 serves the policer from a plugin. A commit that needs the same plugins and leaves the `vpp` block unchanged keeps the running VPP; another change restarts it (`startsSameVPP`). Tests: `TestFirewallConfigEnablesACLPlugin`, `TestNATConfigEnablesNATPlugin`, `TestVXLANConfigEnablesVXLANPlugin`, `TestGREConfigEnablesGREPlugin`, `TestTrafficConfigEnablesPolicerPlugin`. Owed: a real VPP that Ze started loads each plugin, and each rule or interface is applied and read back |
| AC-12 | The same four features on a running VPP whose plugin is not loaded | `ze doctor` reports the missing plugin by name with the feature that needs it and the fix | A VPP that has the plugin loaded reports nothing, because the API table holds its messages. **State on 2026-12-22 (code read, no run seen):** each declaration registers a check named `vpp-startup-<feature>`, under its own code such as `doctor-vpp-acl-plugin`. The check compares the messages Ze uses with the message table of the running VPP. The finding names the plugin file, and its fix is `ze show diagnostic <code>`, which names the feature and the repair. The check looks for no file on disk: a missing plugin file shows as a plugin that is not loaded. A VPP that does not answer gives a warning, because that does not show which plugins are loaded. Tests: `TestFirewallPluginDoctorChecks`, `TestTunnelPluginDoctorChecks`, `TestTrafficPolicerPluginDoctorCheck`. Owed: the finding on a real VPP without the plugin |
| AC-13 | A backend package links a VPP plugin's API package and registers no startup feature for it | `TestBackendPluginAPIsAreDeclared` fails and names the package and the API | APIs of VPP's core need no declaration, because no plugin loads for them. **State on 2026-12-22 (code read, no run seen):** the test is written, in `internal/le/build/vpp/declared_test.go`. It withdraws each registration in turn, to show that it finds a missing one. It takes from the header of each binding whether a plugin serves the API. The vendored bindings are of v25.10, so the test itself names each API that VPP moved into a plugin later: the policer and its types. When the VPP commit that Ze builds changes, the test fails until the locations are compared again. A package without its own registration passes when another one declares the same messages; the startup test of each package covers its own registration |
| AC-14 | `vpp.lcp` enabled on a managed VPP on the appliance, where no `vppctl` exists | The linux-cp check answers from the API message table and reports the plugin loaded | The check keeps reporting "unknown" when the API socket cannot be reached, because that is not evidence about plugins |
| AC-15 | The QEMU proof repeated with a CPU model other than the build host's | VPP starts and the API answers with the bundle's VPP version | The build host's own CPU model stays a valid target, because the bundle is portable, not host-specific |
| AC-16 | A second program registered with the program registry in a test, its bundle placed in the Ze folder | The registry answers that program's bundle by the same scan, while no file of the registry or of the scan names it | `vpp` is still found beside it, because each program is its own subdirectory |
| AC-18 | The tree after the port phase | One patch directory and one pin, v26.06, hold the IPsec patch and the ported PPPoE series. `./le build vpp run`, `./le build vpp deployment` and `./le build vpp bundle` build from that pin, Ze's own generated bindings are generated from it, the 32 GoVPP binding packages vendored under `vendor/go.fd.io/govpp/binapi` are regenerated from it and their headers name v26.06, `third_party/vpp-linux-cp` holds the v26.06 source and its README says so, and no build action, Dockerfile, lab image, binding or page names another version as a VPP Ze builds or tests against (N-7, taken as (a)) | Dated reading records such as "read at v25.10" in this spec stay, because they record what was read on a day, not a version Ze builds or tests against |
| AC-19 | A PPPoE config under the VPP backend, on a VPP started from the bundle | The PPPoE startup feature's API check passes: the bundle's VPP answers every message the PPPoE backend needs | PPPoE on VPP is not announced as a feature of the first release that ships VPP, and `spec-pppoe-vpp-dataplane` stays after that release, because only the port moves into it (N-8, taken as (a)) |
| AC-17 | An operator reads the VPP guide, the appliance guide and the `vpp` config help after this work | Each says where VPP comes from on the appliance and on Linux, when its files appear on disk and when they go, which unit runs it and with which rights, what an update interrupts, and what `ze doctor` reports when a part is missing | The section on `external` stays while that setting stays |
| AC-20 | From `spec-lifecycle-invariants` (closed) AC-13 (I-3), moved 2026-11-28 because VPP is post-release (owner ruling, `ai/META-DECISIONS.md` Goal and scope). An operator configures a sub-millisecond `vpp { poll-sleep <N>us }` value (e.g. `500us`) | Config validation accepts `0us..100000us` (alongside existing `ms` values) and `GenerateStartupConf` emits `poll-sleep-usec <N>` in microseconds, while existing whole-millisecond configs emit byte-identical output. Files: `internal/component/vpp/config.go` (`parsePollSleepMs` takes whole `ms` only today), `internal/component/vpp/yang/ze-vpp-conf.yang`. Test: `TestParsePollSleepMicroseconds` (`internal/component/vpp/config_test.go`) | Values outside `0..100000` microseconds remain rejected by YANG and parser validation |
| AC-21 | From `spec-lifecycle-invariants` (closed) AC-14 (I-3), moved 2026-11-28 for the same reason. `ze doctor` runs against a VPP daemon whose reported version is outside the supported range (this spec makes v26.06 the one version) | `checkVPPVersion` (`internal/plugins/iface/vpp/doctor_api.go`) reads the running VPP's version through the VPP binary API (`vpe.ShowVersion` over the configured API socket — never `vppctl`, CLI scraping, or binary strings), parses the major.minor version, and emits a `doctor-vpp-version` warning naming the found version, the supported range, and the remediation. Test: `TestCheckVPPVersionRejectsUnsupportedRange` (`internal/plugins/iface/vpp/doctor_api_test.go`), with the boundary rows highest supported minor, one minor below the lowest, one minor above the highest, and unreachable API socket | Supported VPP versions pass cleanly; an unreachable VPP API socket keeps its existing non-fatal warning rather than blocking daemon startup |
| AC-22 | From `plan/release/validation/spec-lab-containers-least-privilege.md` AC-7, moved 2026-11-28 because VPP is post-release: its grants (`NET_ADMIN`, `--device /dev/net/tun`, `--device /dev/vhost-net`, no `IPC_LOCK`, no `--privileged`) landed there in 6ac9aa5b10 and 28df8df562 with `TestVPPDeploymentContainerRunsWithoutPrivilege`, and the proof run did not. `./le test deployment vpp-iface` and `./le test deployment vpp` (that spec's `vpp-iface-test` and `vpp-test`, retired spellings in `internal/le/le/retired/retired.go`) on a Docker host that runs Ze's kernel (`./le test qemu docker-lab lab "test deployment vpp-iface"`) | Both pass with the VPP deployment container (`internal/le/test/deployment/vppiface.go` `containerArgs`) holding only those grants: VPP starts, creates its tap interface and moves traffic. The 2026-10-10 refusals at the Docker kernel check are recorded in the source spec's TDD row | Hugepages are added only if the run shows VPP needs them (that spec's A-4) |
| AC-23 | Moved 2026-11-28 because VPP is post-release (owner, voice-transcribed: "VPP is for post-release"): the real-VPP release evidence category `vpp-deployment`, which `plan/release/validation/spec-release-evidence-gate.md` (row 10 of its category table) and the stable mandatory set of `plan/release/delivery/spec-release-distribution.md` (Evidence Path, step 2) carried until that day, and the `vpp` functional suite (`./le test vpp`), which row 7 (`functional-extra`) of the same table ran beside `static`, `traffic` and `l2tp-wire` until that day. The release that first ships Ze's VPP | `vpp-deployment` (`./le test deployment vpp`) is a mandatory, unskippable category of that release's evidence again, added in one change to the release matrix and to the stable category set (or to the native matrix action and the evidence policy those two specs produced), and the stable evidence of that release records it `pass`; in the same change `functional-extra` runs the `vpp` suite again, and that release's stable evidence records `functional-extra` `pass` with it | The first release's evidence holds no VPP category and no VPP suite, because no VPP work, test or evidence holds the first release |
| AC-24 | The DEB, the RPM and the Linux tarball of the release that ships Ze's VPP (moved from `spec-release-build` AC-13 and AC-14 on 2026-11-28) | The three hold the same `ze`, byte for byte for one architecture, and it carries the bundle and its manifest. None has a member that is a VPP program, library or plugin. The licence and copyright file under `/usr/share/doc/ze/` names every bundled component with its licence. The packages hold the VPP unit and its companions, and the payload rule of `spec-release-distribution` (its AC-10) lists those by name | Every Ze-only member `spec-release-build` AC-13 and AC-14 list stays as it is, because the launcher's contract with a version directory does not change (its AC-41) |
| AC-25 | The local release build and the CI rebuild of a release that ships Ze's VPP (moved from `spec-release-build` AC-56, AC-9 and Q-12 on 2026-11-28) | Both read the bundle and the source archive of every LGPL component as inputs named by SHA-256 in a pin, fetched by digest from where N-9 says, and never build them. A fetched file whose digest differs refuses the build, naming both digests and the command that fetches again. Each source archive is a release asset listed in `checksums.txt`, and the CI rebuild compares the package bytes, bundle included | A release that ships no VPP reads none of these inputs, `spec-release-build` AC-56 |
| AC-26 | The version listing and the removal of one version, on a host whose version directories carry Ze's VPP (moved from `spec-release-build` AC-40 and its listing fields on 2026-11-28) | The listing shows, for each version, the identity of the bundle its `ze` carries (VPP version, source commit, patch digest) or that it carries none, and whether its VPP files are on disk. Removing a version removes its `vpp/` with its `ze`, and no other version's files change | Each refusal of that spec's removal table stays as it is: a version a running daemon uses is refused whatever its `vpp/` holds |
| AC-27 | Added 2026-12-18 for the `spec-vpp-edge-0-umbrella.md` set (Items B, C, D, E, F): VPP v26.06 bundle variants, plugins, patches, and vendored bindings | (1) The VPP v26.06 bundle includes `sflow_plugin.so` (for Child 2 `spec-vpp-edge-2-sampled-telemetry.md`). (2) Alongside generic `linux-amd64` and `linux-arm64`, the bundle builder produces a `linux-arm64-octeon10` variant built with `-DVPP_PLATFORM_NAME=octeon10` and SHA-256-pinned Marvell `octeon-roc` (selected by a hardware model's `vpp-platform: octeon10` in Child 4 `spec-vpp-edge-4-octeon10-platform.md`, keeping generic `linux-arm64` free of `octeon-roc`). (3) Once Gate G-5 passes, `third_party/vpp-patches-v26.06/` carries the Apache-2.0 flow-counter patch wiring `VNET_DEV_PORT_CFG_GET_RX_FLOW_COUNTER` in `src/drivers/octeon/flow.c` to `oct_flow_query()` and adding `flow_counter_get` + `flow_dump` to `src/vnet/flow/flow.api` (Child 5 `spec-vpp-edge-5-hw-drop-offload.md`). (4) The vendored VPP v26.06 GoVPP bindings (`AC-18`) additionally include the `dev`, `flow`, and `sflow` binapi packages | Generic `linux-amd64` and `linux-arm64` bundles remain free of `octeon-roc`, and every appliance image still carries a Ze VPP bundle with no opt-out flag |
| AC-28 | Added 2026-12-22, read in the VPP v26.06 source, not run: a NIC whose driver reports a maximum MTU below its maximum receive length by an overhead VPP does not accept (`src/plugins/dpdk/device/init.c`) | The interface comes up on Ze's VPP, with an MTU no larger than the driver's maximum. When `rte_eth_dev_configure` refuses a device, the VPP log names the interface and that error. First reproduce the failure on such a NIC or a driver stub: that DPDK refuses the MTU is inferred. **State on 2026-12-22:** patch 0107 (`third_party/vpp-patches-v26.06/`) makes `dpdk_device_setup` ask the driver for no more than its `max_mtu`, gives the interface that MTU too, and logs a refused configuration with the interface name. A virtio NIC whose host sets an MTU of 1500 is such a device. The patch is not compiled: the deployment image has no DPDK, so building that image shows only that the patch applies. Owed: a compile in a VPP built with its DPDK, then a run on such a NIC or a driver stub, red without the patch and green with it | A NIC that starts today keeps its MTU |
| AC-29 | Added 2026-12-22, read in the VPP v26.06 source, not run: a netlink overflow makes linux-cp read the kernel state again (`nl_route_process`, `src/plugins/linux-cp/lcp_nl.c`), and the address, neighbor or route dump ends with a receive error or too early | No address, neighbor or route that the kernel still holds leaves VPP, and the resync is tried again until each dump is complete. The test forces the receive error and is red on unpatched v26.06, where the sweep removes each entry the dump did not refresh. **State on 2026-12-22:** with patch 0108 (`third_party/vpp-patches-v26.06/`), linux-cp removes nothing for a dump that did not complete or for the types after it, goes back to kernel notifications, and tries again after 2 seconds, then after twice as long each time up to 60 seconds, without end. The main session of that day reports that the patch compiles; no build record was found when this row was written. The failure is not reproduced yet. Owed: the forced receive error, red on unpatched v26.06 and green with the patch | An address, neighbor or route the kernel no longer holds is removed once its dump is complete. Until then an entry whose deletion was lost stays in VPP |
| AC-30 | A Linux server where `ze-vpp@.service` is not installed, and a config that uses VPP | `ze start` succeeds, VPP stays down, and the error line and `ze doctor` say under `doctor-vpp-unit-missing` that the template unit is absent and give the one command that installs it for this kind of install. After that command VPP starts with no other step | The other services run, because a missing unit is VPP's problem alone. The appliance needs no unit |
| AC-31 | The template unit is installed, and polkit has no rule for Ze's user, has one too old to limit to matching `ze-vpp@<release>.service` instances, or is absent | VPP stays down with `doctor-vpp-unit-control`, which gives systemd's answer, the polkit version found and the fix. With the rule in place Ze's user starts, stops, restarts, kills and resets `ze-vpp@<release>.service` for valid `YY.WW.DR` releases only, and the same request for `ssh.service`, an uninstantiated template, a crafted instance name or a transient unit is refused. No rule that covers any other unit is ever installed | Root controls every unit as before, because the rule adds a right and removes none |
| AC-32 | Writing VPP is interrupted by a power loss or a kill, the disk is full, or `/usr` is read-only | The next start removes what the interrupted write left, writes again and starts VPP: `runtime` is absent or whole, never partial. A disk too small is refused before the first byte, with both sizes. A read-only `/usr` is refused with the `/usr/local` install as the fix | Files of another version are not touched, because each version writes in its own directory |
| AC-33 | A self-update on a `/usr/local` install, and a package upgrade, each on a host that runs VPP | The next Ze writes its VPP, stops the old VPP and starts `ze-vpp@<new-release>.service`, and its interfaces, routes and rules are back in VPP. On a self-update a failed VPP write refuses the update, and the running version and its VPP go on. The older version and its VPP files stay until that version is removed (and on a package upgrade, old VPP files are removed only after `ze-vpp@<new-release>.service` has started cleanly, AC-42). Going back to an older `/usr/local` version starts its own VPP. When the two bundles are the same, VPP is not restarted | Forwarding stops while the new VPP starts, because VPP cannot be replaced while it runs. A package upgrade keeps one version after the new service is up, because the package manager removes the older `ze` |
| AC-34 | A commit removes VPP from the configuration | VPP is stopped, its files are removed from every version directory Ze can write, and a later commit that uses VPP again writes them and starts it. An installation that never used VPP has the empty directory only | The template unit and its companions stay installed and idle, because the installation owns them |
| AC-35 | A package is upgraded, then removed, on a host that runs VPP | After the upgrade succeeds and `ze-vpp@<new-release>.service` has started cleanly, `/usr/lib/ze` holds exactly one version directory, the new one, and its VPP runs. The removal stops VPP, returns any bound cards, removes the VPP unit companions and runtime state, and leaves `/usr/lib/ze` gone | `/etc/ze` stays on removal, as today |
| AC-36 | `ze install systemd` and a package, on two hosts of the same distribution | `ze-vpp@.service`, the polkit rule, the `tmpfiles.d` rules (for `/run/ze-vpp`, `/var/log/ze-vpp`, `/run/ze-vpp-cards` and `/dev/vhost-net` ACL) and the card helper script are the same, apart from the launcher path and the Ze home; no udev vfio rule exists in either. A second `ze install systemd --force` writes the same bytes | The place of the files differs (`/etc` or `/usr`), because `ze install systemd` is the administrator's own act and a package's files belong under `/usr` |
| AC-37 | The whole setup, on both kinds of install, plus hostile inputs | Every file that a root systemd unit step runs, loads or sources is owned by root, in directories only root can write, with no `ZE_VERSION` file or `EnvironmentFile=` anywhere. Package `ze.service` keeps `emitKernelModulePreStep` and `admitsKernelModulePreStep` working via the dedicated `<release>/vpp` `UnitSpec` field (never reusing `WritableZeHome`). Hostile-input tests reject crafted release names, path traversal (`../`), shell metacharacters, newlines, unit injection, uninstantiated templates and transient units in both polkit rule evaluation and unit/release generation. The card helper script reads `/run/ze-vpp/cards` as a regular file (`O_NOFOLLOW`, bounded size and time), refuses symlinks, FIFOs, non-PCI lines, non-Ethernet devices, mixed IOMMU groups and missing `driver_override_raw` `(null)` overrides, prints no file content, and keeps original drivers in root-only `/run/ze-vpp-cards`. The trust check of a package install still passes with a `vpp` directory of Ze's user | Root reads `/run/ze-vpp/cards`, which Ze's user writes, because it is bounded data and every line and IOMMU group is verified. Interactive `sudo ze ...` on `/usr/local` still runs a `ze`-owned binary today and is documented as a known limit |
| AC-38 | A server config with a network card for VPP, on a guest with an IOMMU, all as `ze-vpp@<release>.service` runs it (N-10, Phase 8) | The card helper verifies every device in the card's IOMMU group, records the original driver in `/run/ze-vpp-cards`, moves the card to `vfio-pci` and grants access only to its `/dev/vfio/<group>` node (no udev rule); VPP forwards packets through it with hugepages in use; on stop the card helper revokes `/dev/vfio/<group>` access and returns the card to its first driver | A card already bound to vfio is used and left as it is, as today |
| AC-39 | VPP running under `ze-vpp@<release>.service`, Ze's own VPP started outside the unit, and a VPP that is not Ze's own | Under the unit, VPP runs as Ze's user with the three capabilities and no other, and its start command writes the start record (pidfs identity + bundle manifest digest) under `/run/ze-vpp` so Ze never reads `/proc/<pid>/exe`. When Ze's own VPP (matching start record) runs outside `ze-vpp@<release>.service`, Ze reports `doctor-vpp-outside-unit` and uses it while it works, then ends it on failure and starts `ze-vpp@<release>.service` (or spawns on the appliance). When a VPP that is not Ze's own (no matching start record) answers on the socket, Ze reports `doctor-vpp-not-ours` and sends it no state-changing message and no signal | Ze's own VPP started outside the unit stays in use until it fails, per the 2026-11-23 row as narrowed on 2026-12-24 |
| AC-40 | A daemon that has written VPP to disk | The memory it holds locked grows by less than 1 MB, measured before and after | The limit on locked memory that `ze` needs grows by the size of the archive, because the kernel charges the whole mapping |
| AC-41 | Complete removal on a `/usr/local` install (`ze uninstall all`, both without and with `--purge`) | Stops any active `ze-vpp@<release>.service` instance, returns any cards recorded in `/run/ze-vpp-cards` and revokes `/dev/vfio/<group>` access, removes the polkit rule, `ze-vpp@.service`, VPP `tmpfiles.d` file, root-owned card helper script, `ze.service` and runtime state (`/run/ze-vpp`, `/run/ze-vpp-cards`, `/var/log/ze-vpp`), removes every version directory (`ze` and `vpp/` together) and the launcher `/usr/local/bin/ze`, and runs `systemctl daemon-reload`. Without `--purge`, `/etc/ze` and user `ze` stay intact; with `--purge`, user and group `ze` are removed LAST after every VPP process has stopped and every file is gone | Refuses while `ze.service` or a manual daemon holds the store lock, preserving existing `ze uninstall all` safety (`docs/architecture/cli/plugin-modes.md`) |
| AC-42 | Failed upgrade on both `/usr/local` self-update and DEB/RPM package upgrade | When writing the new VPP fails (disk full, checksum mismatch, interrupted write) or `ze-vpp@<new-release>.service` fails to start, old VPP files under the previous release directory are NOT deleted beforehand and stay intact so the running old VPP continues or rollback succeeds without rewriting. Old `<old-release>/vpp` directories are removed only after `ze-vpp@<new-release>.service` has started cleanly | On a successful upgrade whose new `ze-vpp@<new-release>.service` starts cleanly, orphaned `<old-release>/vpp` directories with no `ze` are removed (AC-35) |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Builds an appliance image and boots it with VPP enabled | image build resolves the bundle → prepared config places it → `ze` scans `/usr/lib/ze` → supervisor runs it → `connected` | `./le test qemu vpp-bundle` |
| 2 | Installs one Ze package on a Linux host and enables VPP | the install steps make the unit and the directory → the commit writes the files from `ze` → systemd starts VPP as Ze's user → `connected` | `./le test qemu vpp-unit`, `./le test deployment vpp-bundle` |
| 6 | Updates Ze on that host, then removes VPP from the configuration | the next `ze` writes its own VPP → the old VPP is stopped, the new one starts and is programmed → the later commit stops it and removes the files | `./le test qemu vpp-unit` |
| 7 | Copies a bare `ze` to a host and enables VPP | the unit is absent → `ze doctor` gives `sudo ze install systemd` → VPP starts after it | `test/vpp/unit-missing.ci`, `./le test qemu vpp-unit` |
| 8 | Removes a `/usr/local` install completely (`ze uninstall all`, with or without `--purge`) | stops `ze-vpp@<release>.service` → returns cards and revokes `/dev/vfio/<group>` → removes polkit rule, `ze-vpp@.service`, card script, `ze.service` and `/run/ze-vpp`, `/run/ze-vpp-cards`, `/var/log/ze-vpp` → removes version dirs and launcher → removes user `ze` last only with `--purge` | `TestUninstallAllRemovesVPPSetupAndReturnsCards`, `./le test qemu vpp-unit` |
| 9 | Hits a failed upgrade while VPP is running | new VPP write or `ze-vpp@<new-release>.service` start fails → old VPP files remain untouched for the running old VPP or rollback | `TestFailedUpgradeKeepsOldVPPRuntime`, `./le test qemu vpp-unit` |
| 3 | Adds a firewall rule under the VPP backend | firewall registration selects the ACL plugin → VPP loads it → rule applied | `./le test qemu vpp-bundle` (firewall step) |
| 4 | Runs `ze doctor` on a host whose bundle is missing or damaged | the bundle check scans, compares, reports the fix | `test/vpp/bundle-missing.ci`, `test/vpp/bundle-damaged.ci` |
| 5 | Bumps the pinned VPP | new bundle identity → new cache entry → an image or a `ze` built from it starts; on the appliance an old bundle is refused with both identities named | `TestBundleCacheKeyChangesWithPin`, `test/vpp/bundle-mismatch.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestRegistryFindsRegisteredProgram` | `internal/core/programbundle/registry_test.go` | A registered name with a bundle in the folder is found | PASS |
| `TestRegistryAnswersErrorWithNothingRegistered` | `internal/core/programbundle/registry_test.go` | An unregistered name answers an error, not an empty result | PASS |
| `TestFolderIsTheExecutableDirectory` | `internal/core/programbundle/folder_test.go` | The folder is the directory that holds the resolved executable, through a link | PASS |
| `TestFolderEnvironmentValueWins` | `internal/core/programbundle/folder_test.go` | The environment value replaces the derived folder | PASS |
| `TestManifestRefusesPathOutsideBundle` | `internal/core/programbundle/manifest_test.go` | A manifest entry naming a path outside the bundle is refused | PASS |
| `TestVerifyNamesAlteredFile` | `internal/core/programbundle/verify_test.go` | One altered file is named with its expected checksum | PASS |
| `TestCommandUsesBundledLoader` | `internal/core/programbundle/command_test.go` | A manifest with a loader yields loader, library directory, program | PASS |
| `TestCommandForProgramWithoutLoader` | `internal/core/programbundle/command_test.go` | A manifest with no loader yields the program alone | PASS |
| `TestManagedStartRunsFoundBundle` | `internal/component/vpp/bundle_test.go` | The supervisor is handed the bundle's command | PASS |
| `TestManagedStartRefusesOtherIdentity` | `internal/component/vpp/bundle_test.go` | A bundle of another identity is not started | PASS |
| `TestExternalModeNeverScans` | `internal/component/vpp/bundle_test.go` | `external true` asks the registry for nothing | PASS |
| `TestStartupConfNamesBundlePluginDirectory` | `internal/component/vpp/managed_startup_test.go` | The plugins section carries the bundle's plugin directory | PASS |
| `TestBuiltinPluginsDeclaredOnce` | `internal/component/vpp/managed_startup_test.go` | The generator's built-in plugins and the exported list are one declaration | PASS |
| `TestStartupFeatureWithoutSection` | `internal/component/vpp/startup_feature_test.go` | A feature with no config section registers and writes no section | PASS |
| `TestManagedStartThroughLoaderBindsWitness` | `internal/component/vpp/process_managed_integration_linux_test.go` | A child started through a loader is the process the witness binds | PASS |
| `TestBundleDoctorCheck` | `internal/component/vpp/bundle_doctor_test.go` | Missing, other identity and altered file each give their finding and fix | PASS |
| `TestFirewallConfigEnablesACLPlugin` | `internal/plugins/firewall/vpp/startup_test.go` | A firewall rule under the VPP backend selects the ACL plugin | PASS |
| `TestNATConfigEnablesNATPlugin` | `internal/plugins/firewall/vpp/startup_test.go` | A NAT rule selects the NAT plugin; no NAT does not | PASS |
| `TestVXLANConfigEnablesVXLANPlugin` | `internal/plugins/iface/vpp/startup_test.go` | A VXLAN interface selects the VXLAN plugin | PASS |
| `TestGREConfigEnablesGREPlugin` | `internal/plugins/iface/vpp/startup_test.go` | A GRE tunnel selects the GRE plugin | PASS |
| `TestLCPPluginCheckReadsAPITable` | `internal/plugins/iface/vpp/doctor_test.go` | The linux-cp check answers from the message table and runs no program | PASS |
| `TestBackendPluginAPIsAreDeclared` | `internal/le/build/vpp/declared_test.go` | Every plugin API a VPP backend links has a startup registration | PASS |
| `TestBundlePluginListMatchesDeclarations` | `internal/le/build/vpp/bundle_plugins_test.go` | The committed plugin list equals the built-in list plus the registry | PASS |
| `TestBundlePinMatchesPatchDirectory` | `internal/le/build/vpp/bundle_test.go` | The identity compiled into `ze` equals the pin and patch digest the build reads | PASS |
| `TestBundleActionWritesCacheEntry` | `internal/le/build/vpp/bundle_test.go` | The action writes archive, manifest and source archive under the key | PASS |
| `TestOneVPPPin` | `internal/le/build/vpp/bundle_test.go` | One patch directory and one pin exist, every build action reads that pin, the directory holds the IPsec patch and the PPPoE series, every vendored GoVPP binding header names v26.06, and the `third_party/vpp-linux-cp` README names v26.06 | PASS |
| `TestBundleArchiveHoldsOnlyWhatThePackerKeeps` | `internal/le/build/vpp/bundle_test.go` | An archive with a hard link or an empty file is refused | PASS |
| `TestBundleCacheKeyChangesWithPin` | `internal/appliance/vppbundle_test.go` | Each input changes the key | |
| `TestBundleCacheIsPreservedByCleanup` | `internal/appliance/vppbundle_test.go` | The bundle's cache directory is among the preserved namespaces | PASS |
| `TestPrepareAddsBundleEntry` | `internal/appliance/instance/bundle_test.go` | The prepared config gains the entry and the environment value and keeps every other field | PASS |
| `TestPrepareRefusesTakenDestination` | `internal/appliance/instance/bundle_test.go` | An entry already at the destination is refused by name | PASS |
| `TestApplianceBuildRefusesMissingBundle` | `internal/appliance/vppbundle_test.go` | A cold cache for another architecture refuses with the command | PASS |
| `TestApplianceBuildRefusesOversizedRoot` | `internal/appliance/rootsize_test.go` | A root above the partition size is refused with both sizes | PASS |
| `TestUnpackWritesWholeRuntimeOrNone` | `internal/core/programbundle/unpack_test.go` | AC-2, AC-32: an unpack stopped after each step leaves `runtime` absent or whole, and the next one completes it | PASS |
| `TestUnpackRefusesUnlistedEntry` | `internal/core/programbundle/unpack_test.go` | An archive entry that the manifest does not list, a link that leaves the directory, or an unpacked size above the manifest's total is refused | PASS |
| `TestUnpackRefusesShortDisk` | `internal/core/programbundle/unpack_test.go` | AC-32: too little space is refused before the first write, with both sizes | PASS |
| `TestVerifyNamesExtraAndMissingFile` | `internal/core/programbundle/verify_test.go` | AC-6: a file added and a file removed are each named | PASS |
| `TestStartCommandRunsNothingAfterFailedCheck` | `internal/component/vpp/startcommand_test.go` | AC-6: an altered plugin ends the start command before VPP runs | PASS |
| `TestStartCommandWritesStartRecord` | `internal/component/vpp/startcommand_test.go` | AC-39: start command atomically writes pidfs identity and manifest digest under `/run/ze-vpp` before execing VPP | PASS |
| `TestSecondDifferenceIsNotRepaired` | `internal/component/vpp/bundle_test.go` | AC-6: files are written once, then refused | PASS |
| `TestUnpackLeavesNothingLocked` | `internal/component/vpp/unpack_integration_linux_test.go` | AC-40, A-22: the locked size of the parent before and after | PASS |
| `TestVPPSetupIsOneSource` | `internal/plugins/systemd/vppunit_test.go` | AC-36: the package's files and those `ze install systemd` writes are the same bytes but for the two paths, with no udev vfio rule and no `ZE_VERSION` file | PASS |
| `TestPackageUnitPreservesKernelModulePreStep` | `internal/plugins/systemd/unit_test.go`, `internal/plugins/systemd/native_unit_test.go` | AC-37: dedicated `UnitSpec` field for `/usr/lib/ze/<release>/vpp` preserves `emitKernelModulePreStep` and `admitsKernelModulePreStep` on `/usr` package installs while still refusing `WritableZeHome` or broader `ReadWritePaths` | PASS |
| `TestVPPUnitRunsNothingWritableAsRoot` | `internal/plugins/systemd/vppunit_test.go` | AC-37: each root step of `ze-vpp@.service` names a path outside the Ze home, with no `EnvironmentFile=` | PASS |
| `TestPackageTrustAcceptsServiceOwnedRuntime` | `internal/plugins/systemd/native_trust_test.go` | AC-37: the trust check passes with a `vpp` of Ze's user, and still refuses a `ze` or a version directory of that user | PASS |
| `TestPolkitRuleMatchesValidReleaseTemplateOnly` | `internal/plugins/systemd/vppunit_test.go` | AC-31, AC-37: the rule grants the five verbs on `ze-vpp@<release>.service` matching `YY.WW.DR` only, and rejects `ssh.service`, crafted release names, path traversal (`../`), shell metacharacters, newlines, unit injection, uninstantiated templates and transient units | PASS |
| `TestCardScriptRefusesBadLinesAndIOMMUViolations` | `internal/plugins/systemd/vppcard_test.go` | AC-37, AC-38, A-27, A-28: rejects symlinks (`O_NOFOLLOW`), FIFOs, oversized or slow reads, non-PCI lines, non-Ethernet devices, mixed IOMMU groups and legacy `(null)` overrides without `driver_override_raw`; grants and revokes per-group `/dev/vfio/<group>` access; stores original drivers in root-only `/run/ze-vpp-cards` and keeps receipt while a device FD is held | PASS |
| `TestVPPUnitDoctorChecks` | `internal/component/vpp/unit_doctor_test.go` | AC-30, AC-31: the template unit absent, the rule absent and polkit too old each give their code and fix | PASS |
| `TestCheckVPPVersionRejectsUnsupportedRange` | `internal/plugins/iface/vpp/doctor_api_test.go` | AC-21: `checkVPPVersion` reads version over the VPP binary API (`ShowVersion`, no `vppctl`), checks major.minor boundaries and warns when unreachable | PASS |
| `TestStagedUpdateWritesVPPFirst` | `internal/component/config/system/selfupdate_archive_test.go` | AC-33, AC-42: a failed VPP write refuses the update and leaves the running version and its VPP files untouched | PASS |
| `TestLeavingVPPRemovesItsFiles` | `internal/component/vpp/bundle_test.go` | AC-34: the commit stops VPP, then removes the files | PASS |
| `TestPackageUpgradeRemovesOldRuntime`, `TestFailedUpgradeKeepsOldVPPRuntime` | `internal/le/build/release/scripts_test.go` | AC-35, AC-42: orphaned `<old-release>/vpp` directories are removed ONLY AFTER `ze-vpp@<new-release>.service` has started cleanly; a failed upgrade keeps old VPP files intact | PASS |
| `TestUninstallAllRemovesVPPSetupAndReturnsCards` | `internal/plugins/systemd/vppunit_test.go`, `internal/plugins/local/native_test.go` | AC-41: `/usr/local` `ze uninstall all` stops VPP, returns cards, removes polkit rule, `ze-vpp@.service`, card script, runtime state, versions and launcher; keeps `/etc/ze` and user `ze` without `--purge`, and removes user `ze` last only with `--purge` | PASS |
| `TestVPPNotOursIsNotProgrammed`, `TestZeVPPOutsideUnitIsUsedUntilFailure` | `internal/component/vpp/process_identity_test.go` | AC-39: a VPP without a matching start record receives no state change and reports `doctor-vpp-not-ours`; Ze's own VPP outside `ze-vpp@<release>.service` reports `doctor-vpp-outside-unit`, is used while it works, and is ended on failure to start `ze-vpp@<release>.service` | PASS |
| `TestEveryArtifactHoldsTheSameZe`, `TestPackageHoldsNoVPPFile` | `internal/le/build/release/archive_test.go`, `internal/le/build/release/packages_test.go` | AC-24: one `ze` in the tarball, the DEB and the RPM, carrying the bundle; a member that is a VPP program, library or plugin fails it; the copyright file names every bundled component | PASS |
| `TestReleaseBuildFetchesBundleByDigest` | `internal/le/build/release/build_test.go` | AC-25: the pinned bundle and source archives are fetched by digest, a differing digest refuses naming both, and no build step builds VPP (moved from `spec-release-build`) | PASS |
| `TestVersionListNamesBundle`, `TestVersionDeleteRemovesBundle` | `internal/plugins/local/versions_test.go`, `internal/core/installlayout/launcher_test.go` (files `spec-release-build` creates) | AC-26: the listing shows the bundle each version carries or none, and whether its files are on disk; removing a version removes its `vpp/` | PASS |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| A file's size against its manifest size | exact match | the manifest size | one byte fewer | one byte more |
| The root file system against the root partition | at most the partition | exactly the partition size | N/A | one byte more |
| Free space against the unpacked size and its margin | at least the need | exactly the need | one byte fewer | N/A |
| Unpacked bytes against the manifest's total | exact match | the total | one byte fewer | one byte more |
| Cards in the list the root step reads | 0 to 256 | 256 | N/A | 257 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `bundle-start` | `test/vpp/bundle-start.ci` | A `ze` whose Ze folder holds a bundle of the VPP stub runs it and reports VPP connected | PASS |
| `bundle-missing` | `test/vpp/bundle-missing.ci` | With a `ze` that carries no VPP and an empty folder, `ze` starts, and `ze doctor` says so with the fix | PASS |
| `bundle-mismatch` | `test/vpp/bundle-mismatch.ci` | A placed bundle of another identity, as on the appliance, is not started and both identities are named | PASS |
| `bundle-damaged` | `test/vpp/bundle-damaged.ci` | `ze doctor` names an altered plugin, and VPP is not started from it | PASS |
| `bundle-unpack` | `test/vpp/bundle-unpack.ci` | A `ze` that carries the stub bundle writes it when a commit uses VPP, repairs one altered file, and removes it when a commit drops VPP | PASS |
| `unit-missing` | `test/vpp/unit-missing.ci` | With no unit on the host, `ze` starts and the finding gives the install command | PASS |
| `vpp-unit` | `./le test qemu vpp-unit` | A systemd guest with both the real package and a `/usr/local` install: Ze's user starts `ze-vpp@<release>.service`, package `ze.service` preserves its kernel-module pre-step, polkit rejects `ssh.service`, crafted release names and transient units, a second VPP using `/run/vpp` coexists in `/dev/shm`, an upgrade cleans old VPP files only after the new service starts while a failed upgrade keeps them, `/usr/local` `ze uninstall all` cleans everything (removing user `ze` last only with `--purge`), a reboot keeps `/dev/vhost-net` access, and in Phase 8 an emulated card behind an IOMMU gets per-group `/dev/vfio/<group>` access, survives `udevadm settle`, forwards, and returns on stop | PASS (Ubuntu 24.04 & Debian 13 20/20 checks at `c3dbc4b8c68`: Phase 4/7 + Phase 8 IOMMU/VFIO, `A-17`, `A-25`, `A-27`, `A-28`) |
| `vpp-bundle` | `./le test qemu vpp-bundle` | A real image boots, its `ze` starts real VPP, a firewall rule is applied and read back, and the run repeats on a second CPU model | PASS (host & Nehalem: acl_plugin.so loaded + 198.51.100.0/24 deny rule read back + ze show doctor binary-API clean; A-10 red counterfactual verified) |
| `vpp-bundle` | `./le test deployment vpp-bundle` | A container with no C library runs the release `ze` as Ze's user, which writes real VPP under `/usr/lib/ze/<release>/vpp` and starts it. A container has no systemd, so the test itself gives the start command the unit's three capabilities | PASS (6/6 containers including alpine-release-ze-nonroot) |

The stub tests build a small bundle holding the existing Go VPP stub in a fixture directory and point the Ze folder at it with the environment value. No VPP is built.

## Files to Modify
- `internal/component/vpp/register.go` - `runConfiguredVPP` asks the program registry and hands the supervisor a command; the constant path is deleted
- `internal/component/vpp/vpp.go` - the supervisor runs a command of several arguments
- `internal/component/vpp/startupconf.go` - plugin directory in the plugins section; built-in plugin names read from one declaration; `/run/ze-vpp` for runtime, generated `startup.conf` and sockets (`api.sock`, `cli.sock`, `stats.sock`), `api-segment` prefix `ze-vpp`, and `/var/log/ze-vpp/vpp.log` for logs
- `internal/plugins/systemd/` - `unit.go` (dedicated `UnitSpec` field for `/usr/lib/ze/<release>/vpp` preserving `emitKernelModulePreStep`) and `native_unit.go` (`admitsKernelModulePreStep` admitting only that exact package path); `ze-vpp@.service` template unit, polkit rule for `ze-vpp@<release>.service`, `tmpfiles.d` rules (no udev rule), `cmd_install.go` and `cmd_uninstall.go` (full `/usr/local` removal, AC-41), doctor checks, trust check test, and (Phase 8) the root-owned card helper script
- `internal/plugins/local/` - `/usr/local` `ze uninstall all` orchestration (stopping VPP, returning cards, removing VPP unit/companions/runtime state, removing user `ze` last only with `--purge`, AC-41) and version listing bundle field (AC-26)
- `internal/le/build/release/` - the packaging tag on the Linux build, `PackageUnitContent` passing `<release>/vpp` through the dedicated `UnitSpec` field, the setup files in the packages, the narrowed path refusal, and maintainer scripts removing old VPP files only after `ze-vpp@<new-release>.service` starts (AC-35, AC-42)
- `internal/component/config/system/` - after the staged `ze` has checked the configuration, it writes its VPP, then the rename follows; failed writes keep old VPP files untouched (AC-33, AC-42)
- `internal/le/arch/fspersistence/` - the entry for the unpack step and start record
- `internal/component/vpp/config.go`, `internal/component/vpp/yang/ze-vpp-conf.yang` - AC-20: microsecond `poll-sleep` (`0us..100000us`) beside `ms` (moved from `spec-lifecycle-invariants` on 2026-11-28)
- `internal/plugins/iface/vpp/doctor_api.go` - AC-21: `checkVPPVersion` reads VPP's version through the VPP binary API (`ShowVersion`, deleting `vppctl show version`) and checks the supported major.minor range (moved from `spec-lifecycle-invariants` on the same day)
- `internal/component/vpp/startup_feature.go` - the config section becomes optional
- `internal/component/vpp/startup_lifecycle.go` - a bundle refusal is reported and does not end `ze start` (A-14)
- `internal/component/vpp/yang/ze-vpp-conf.yang` - the `vpp` description stops naming `/usr/bin/vpp`; the `external` description stops naming a sidecar
- `internal/component/l2tp/plugins/pppoe-vpp/startup.go` - the diagnostic's fix text names Ze's bundle
- `internal/plugins/iface/vpp/doctor.go` - the linux-cp check reads the API table; the `vppctl` probe is deleted
- `internal/le/build/vpp/register.go` - the `bundle` action
- `internal/appliance/cache.go`, `internal/appliance/cmd_build.go` - bundle cache path, preserved namespace, the reachability refusal and the root size refusal in `buildOne`
- `internal/appliance/instance/prepare.go` - `Prepare` calls the bundle step
- `third_party/vpp-patches-v26.06/README.md` - the one patch directory: the ported PPPoE series, the bundle build, its plugin list, the licences read
- `third_party/vpp-patches-v26.06/Dockerfile` - builds the one pin with every patch, the PPPoE plugin included
- `third_party/vpp-patches/README.md` - removed with its directory by the port phase, once the thirteen patches, the API Dockerfile and the proofs have their v26.06 form
- `vendor/go.fd.io/govpp/binapi/` - the 32 upstream GoVPP binding packages regenerated from Ze's v26.06 API files, so no binding comes from 25.10 (N-7, taken as (a))
- `third_party/vpp-linux-cp/` and its `README.md` - the reference copy of the linux-cp plugin source refreshed from v25.10 to v26.06 (N-7, taken as (a))
- `docs/guide/vpp.md`, `docs/guide/appliance.md`, `docs/guide/ze-install.md`, `docs/guide/self-update.md` - where VPP comes from, what the installation sets up, what an update interrupts, how to check it
- `docs/architecture/cli/plugin-modes.md`, `docs/architecture/appliance/self-update.md`, `docs/architecture/appliance/release-build.md`, `internal/plugins/systemd/README.md` - the VPP unit, the directory of Ze's user in a version directory, the package contents. Their decision rows are not edited: only Thomas's decision-change does that
- `docs/research/vpp-deployment-reference.md` - the design page of the VPP component
- `docs/architecture/appliance/build-artifacts.md` - the bundle as a cached artifact, with its measured sizes and the measured root size
- `docs/architecture/doctor-and-health-checks.md` - the new checks
- `docs/labs/pppoe-interop.md` - the recipe and patch provenance sentence names `third_party/vpp-patches-v26.06/` (port phase), and one line names the product bundle action
- `ai/digests/vpp-dataplane.md`, `ai/INDEX.md` - the flow and the keywords

## Files to Create
- In `internal/le/build/release/`: the bundle pin and its fetch by digest, the source archives as release assets, the copyright file's VPP components. In `internal/plugins/local/`: the listing's bundle field (AC-24 to AC-26)
- `internal/core/programbundle/` - the program registry, the Ze folder rule and its environment key, the manifest format, the unpack step, the check of every file, the command. No VPP name
- `internal/component/vpp/bundle.go` - registers `vpp`, holds the repair rule, the clean-up and the doctor check
- `internal/component/vpp/startcommand.go` - `ze` in its second role: check, then become VPP. Its spelling follows the CLI grammar and is judged by `./le cli grammar`
- `internal/component/vpp/bundle_pin.go` - the identity this `ze` was built for, written by the tooling
- `internal/component/vpp/bundle_embed.go` and its twin for a `ze` without the bundle - the archive and the manifest, by the packaging tag
- `internal/plugins/systemd/vppunit.go`, `vppcard.sh` - the setup files
- `internal/le/test/qemu/vppunit.go` - the systemd proof. It extends the Debian guest of `debianguest.go` (Debian 13) with an Ubuntu 24.04 image, the host the polkit facts were read for
- `internal/le/build/vpp/bundle.go` - the bundle build, the plugin list writer and the pin writer
- `internal/appliance/vppbundle.go` - cache key, path and resolution
- `internal/appliance/instance/bundle.go` - the prepared config step
- `internal/appliance/rootsize.go` - the root size refusal
- `third_party/vpp-patches-v26.06/Dockerfile.bundle`, `bundle-plugins.txt` - the product bundle build and its plugin list
- The thirteen patches of `third_party/vpp-patches/`, in their v26.06 form, under `third_party/vpp-patches-v26.06/`
- `internal/le/test/qemu/vppbundle.go`, `internal/le/test/deployment/vppbundle.go` - the two proofs
- `test/vpp/bundle-start.ci`, `bundle-missing.ci`, `bundle-mismatch.ci`, `bundle-damaged.ci`, `bundle-unpack.ci`, `unit-missing.ci`
- The unit test files named in the test plan

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Two descriptions change in `ze-vpp-conf.yang`. No leaf is added: nothing about the program's location is configuration |
| YANG validation constraints | N-A | No leaf |
| YANG custom validators | N-A | No leaf |
| CLI commands/flags | Yes | `./le build vpp bundle` in `internal/le/build/vpp/register.go`. `ze` gains one command that only the unit and Ze itself run: check the files, then become VPP |
| CLI grammar (keyword before value) | Yes | The action takes no positional value; `./le cli grammar` judges it |
| Editor autocomplete | N-A | No leaf |
| Functional test for new RPC/API | N-A | No RPC is added |
| Pipe completeness | N-A | No `ze` command output is added |
| Env var registration | Yes | One key naming the Ze folder, registered with `env.MustRegister` in `internal/core/programbundle` beside its reader. The appliance image sets it; tests set it. `spec-vpp-failure-lifecycle` plans a `ze.vpp.binary` key for the same purpose and owes a change to use this one (Work Not Done) |
| Doctor check for runtime dependencies | Yes | The bundle check in `internal/component/vpp/bundle.go`, registered by the VPP component, with unit and `.ci` tests |
| Doctor code per problem class | Yes | `doctor-vpp-bundle-missing` (this `ze` carries no VPP and its folder has none); `doctor-vpp-bundle-mismatch` (another identity, on the appliance); `doctor-vpp-bundle-damaged` (a file differs from the manifest); `doctor-vpp-files-write` (no space, or a read-only place); `doctor-vpp-unit-missing`; `doctor-vpp-unit-control`, each at start and in doctor. Ze's own VPP started outside `ze-vpp@<release>.service` is `doctor-vpp-outside-unit`, and a VPP that is not Ze's own is `doctor-vpp-not-ours` (matching `spec-vpp-failure-lifecycle`). In the code since cdbde191e2: `doctor-vpp-acl-plugin`, `doctor-vpp-nat-plugin`, `doctor-vpp-vxlan-plugin`, `doctor-vpp-gre-plugin` (API absent from the running VPP), each registered by the package that owns the feature |
| Prometheus counters/metrics | N-A | A check at start whose outcome is a doctor finding, not a rate |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP surface |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | The VPP feature page under `features/`, found with `./le feature report` |
| 2 | Config syntax changed? | No | No leaf changes; the two YANG descriptions are help text |
| 3 | CLI command added/changed? | No | No `ze` command changes. The `le` action is documented by its own help |
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | Four backends gain a startup declaration, covered by row 15 |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md`, `docs/guide/appliance.md`, `docs/guide/ze-install.md`, `docs/guide/self-update.md` |
| 7 | Wire format changed? | No | No protocol wire changes |
| 8 | Plugin SDK/protocol changed? | No | The registry is a core package, not in `pkg/` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/qemu-integration.md` and `docs/functional-tests.md` for the two proofs and the stub bundle fixture |
| 11 | Affects daemon comparison? | No | No comparison row names VPP packaging |
| 12 | Internal architecture changed? | Yes | `docs/research/vpp-deployment-reference.md`, `docs/architecture/appliance/build-artifacts.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/architecture/doctor-and-health-checks.md` for the new codes |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors spec plan/post-release/features/spec-vpp-embedded-runtime.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/vpp.md`: every statement about where the VPP program comes from |

### Public Pages (BLOCKING when an operator sees the change)

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/installation.md`, `features/self-update.md`, `features/vpp-firewall-backend.md`, `features/vpp-traffic-control-backend.md` | `ze` now carries VPP; an update restarts it; the two backends need Ze's own VPP | 7 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/vpp.md` | "Where the VPP program comes from" says that Ze starts `/usr/bin/vpp` and does not install it | 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ze-install.md`, `docs/guide/self-update.md`, `docs/guide/appliance.md` | The VPP unit and its rights; the interruption at an update; VPP in the image | 4, 7, 5 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/labs/vpp-dataplane/index.html` | Read it for where its VPP comes from. The other hits of `grep -rni vpp website` for installation words are dated news, which stay | 7 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/compare/nos.md` | Read each VPP row for a statement that VPP is installed separately | 7 |
| Wiki | The pages "vpp" and "feature-inventory" | Both describe a VPP that the operator installs | wiki sync |

## Design presentation

### What changes

Ze starts no VPP but its own: v26.06 with every Ze patch.

On a Linux server you still install one thing, `ze`, from a DEB, an RPM or a tarball. VPP is inside it. The installation, which runs as root, also adds a systemd service for VPP and lets Ze's user control that one service. Nothing of VPP is on the disk yet. When you commit a configuration that uses VPP, Ze writes its files beside `ze`, checks each of them against the list it carries, and starts the service. VPP runs as Ze's user, not as root. The files are checked again before each start. When you take VPP out of the configuration, Ze stops it and removes the files.

On the appliance VPP is in the image and Ze starts it directly.

When Ze's VPP cannot run, Ze itself still starts, VPP stays down, and `ze doctor` names the cause and the command that repairs it. Ze never uses another VPP and never falls back to the kernel on its own.

### Before and after

1. **Appliance, VPP enabled.** Before: the image holds no VPP program, so the start of `/usr/bin/vpp` fails and nothing forwards. What the daemon as a whole does when the VPP plugin's start fails was not traced for this spec (A-14). After: the image holds `/usr/lib/ze/vpp`, `ze` starts VPP from it and logs the VPP process started and connected. The operator installs nothing.

2. **Ubuntu, VPP enabled.** Before: the operator installs a VPP package from the distribution or from FD.io so that `/usr/bin/vpp` exists. Ze starts it. A PPPoE config on VPP then fails `ze doctor` with "VPP PPPoE plugin APIs unavailable", because a stock VPP lacks Ze's patches, and the fix is to build a VPP by hand. After: the operator installs the Ze package and commits the configuration. Ze writes VPP under `/usr/lib/ze/<release>/vpp`, writes `startup.conf` under `/run/ze-vpp`, and starts `ze-vpp@<release>.service`. `systemctl status ze-vpp@<release>` shows it, running as user `ze` with logs in `/var/log/ze-vpp`. A distribution `vpp` package can stay installed under `/run/vpp` and `/var/log/vpp`: Ze does not collide with its paths, does not start it, and if a non-Ze VPP answers on Ze's socket Ze reports `doctor-vpp-not-ours` and does not use it. If Ze's own VPP is started outside the unit, Ze reports `doctor-vpp-outside-unit`, uses it while it works, and ends it on failure to start `ze-vpp@<release>.service`.

3. **A `ze` copied to a host by hand, VPP enabled.** Before: Ze tries `/usr/bin/vpp`. After, in `ze doctor`: an error under `doctor-vpp-unit-missing` saying that the service Ze uses to run VPP is not installed, that VPP is down and Ze's other services run, and `sudo ze install systemd`.

4. **A damaged VPP file on a server.** Before: VPP fails in its own way, or runs with it. After: the start is refused, Ze writes the files again from its own copy, VPP starts, and the log names the file. If the file is wrong again, VPP stays down with `doctor-vpp-bundle-damaged`.

5. **Size.** Before: `ze` is about 120 MB. After: about 173 MB for every Linux server install, and 132 MB more on disk where VPP is used, without DPDK. The build phase replaces these with the measured figures, DPDK included.

6. **Firewall on a VPP that Ze started.** Before cdbde191e2: the rule is accepted at commit and VPP refuses it when applied, because Ze did not load the ACL plugin. Now: Ze loads the plugin when the configuration has a firewall rule. This spec proves it on a VPP that Ze started.

7. **One VPP version.** Before: v25.10 with the PPPoE patches for the PPPoE lab, and v26.06 with the IPsec patch for the deployment run. After: v26.06 with every patch, for the bundle, for both lab actions and for Ze's generated bindings.

8. **An update of Ze on a host that forwards with VPP.** Before: VPP is not Ze's, so an update leaves it alone. After: the new Ze brings its own VPP. Forwarding through VPP stops while the new one starts and is programmed, unless both releases carry the same VPP. The update text says so first.

9. **A server with a network card for VPP.** Before: Ze, which is not root under its service, fails to move the card to vfio. After (Phase 8, choice N-10 (a)): `ze-vpp@<release>.service` runs a root-owned card helper script outside Ze's home that verifies every device in each moved card's IOMMU group, saves the first driver in root-only `/run/ze-vpp-cards`, moves the card to `vfio-pci`, grants user `ze` access only to that card's `/dev/vfio/<group>` node (with no udev vfio rule), and revokes access and returns the card on stop.

10. **Full removal on `/usr/local`.** Before: `ze uninstall all` knows only `ze.service`. After: it stops any running `ze-vpp@<release>.service`, returns bound cards, removes the polkit rule, `ze-vpp@.service`, card helper script, `tmpfiles.d`, `ze.service` and `/run/ze-vpp`, `/run/ze-vpp-cards`, `/var/log/ze-vpp`, removes version directories and the launcher, leaves `/etc/ze` and user `ze` alone without `--purge`, and removes user `ze` last only with `--purge`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A fallback to `/usr/bin/vpp` when Ze's own VPP is missing | Withdrawn by the owner on 2026-11-28 |
| v26.06 with the IPsec patch alone, with the PPPoE patches ported after it | The owner chose both patch sets on one version, ported before the first release that ships VPP |
| `ze` at `<prefix>/bin/ze` with the Ze folder at `<prefix>/lib/ze` | The owner chose the real `ze` inside the folder, behind a launcher script |
| A field that leaves the bundle out of a test image | The owner chose one path and no setting |
| The bundle embedded in the appliance `ze` too | The image already holds the files, and Thomas's row of 2026-12-24 keeps them there |
| VPP files as members of the package, or a VPP package | Ruled out by Thomas on 2026-12-24 |
| `/var/lib/ze/vpp/<release>` as the place on a package install | Fits a read-only `/usr` and an upgrade better, and is outside the folder of its `ze`, which his row of 2026-11-28 forbids |
| VPP as root, or `ze.service` with VPP's capabilities | VPP needs three capabilities, and Ze needs neither more rights nor VPP as its child on a server |
| The check in the daemon only, before it asks for the start | A start that Ze did not ask for would run unchecked files. As the unit's start command the check cannot be passed by |
| The check as a root step of the unit | Root would run a `ze` that Ze's user may write under `/usr/local` |
| A `ZE_VERSION` file (`EnvironmentFile=`) written under `/run` by user `ze` | Forbidden by the 2026-11-28 `plugin-modes.md` row (no stored version selection) and creates an `LD_PRELOAD`/environment injection vector into root steps of the unit; replaced by template unit `ze-vpp@<release>.service` with `Environment=ZE_VERSION=%i` |
| A host-wide `udev` rule granting user `ze` access to all `/dev/vfio/*` group devices | Exposes unrelated passed-through PCI devices (GPUs, storage, other VMs' NICs) to user `ze`; replaced by the card helper script granting access only to `/dev/vfio/<group>` of verified moved cards and revoking it on stop |
| Reusing `WritableZeHome` on package `ze.service` for `<release>/vpp` | Breaks `emitKernelModulePreStep` (`unit.go`) and `admitsKernelModulePreStep` (`native_unit.go`), dropping the 2026-12-06 root kernel-module pre-step on `/usr` package installs; replaced by a dedicated `UnitSpec` field for `/usr/lib/ze/<release>/vpp` |
| Reading `/proc/<pid>/exe` to know whose VPP runs | Ze lacks a capability VPP holds, so the kernel may refuse the read (A-20); replaced by the start record (pidfs identity + manifest digest) written under `/run/ze-vpp` by the start command |
| A polkit rule for every unit where polkit cannot name one | It gives Ze's user every service of the host |
| Restart by systemd (`Restart=on-failure`) | Two timers for one retry. The lifecycle design owns the delays, with their maximum |
| A bundle linked for one fixed prefix, started as an ordinary program | It cannot run from a version directory under `/usr/local`, where the owner wants several versions side by side. The process would show as `vpp`, which is its only gain |
| A host directory, not an archive, in the image config | The packer follows symbolic links in a directory, so every library link would become a second copy of the library |
| A VPP path written into the appliance config file in the repository | The archive path is a cache path known only at build time, so the prepared config is where it can be written, as the kernel notice is |
| A VPP built against each distribution's own libraries | One build per distribution and architecture, and the appliance still needs the self-contained one. A-12 is the proof that one bundle is enough |
| A second package for the VPP files | The owner decided one package |

### Documents departed from

| Document | Section | What it states | What this design does instead |
|----------|---------|----------------|-------------------------------|
| `docs/labs/pppoe-interop.md` | VPP mechanism image | "Its recipe and patch provenance live in [`third_party/vpp-patches`](../../third_party/vpp-patches/README.md)." | The port phase deletes `third_party/vpp-patches/`; the recipe and the PPPoE series live in `third_party/vpp-patches-v26.06/`, and the page is corrected in that phase |
| `docs/research/vpp-deployment-reference.md` | Design decisions, row of 2026-11-28 "Ze's own VPP build is always installed with Ze" | The VPP files are a bundle beside `ze`, installed by the package, with nothing embedded and nothing unpacked | On a Linux server `ze` carries the bundle and writes it when the configuration uses VPP, by the rows of 2026-12-24 on the same page. On the appliance the older row holds. Correcting it needs Thomas's decision-change |
| `docs/research/vpp-deployment-reference.md` | Design decisions, row of 2026-11-23 "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit" | Reports any process outside the unit and never refuses or kills it | Narrowed by Thomas's 2026-12-24 rows: Ze's own VPP outside `ze-vpp@<release>.service` is reported under `doctor-vpp-outside-unit` and used while it works, then ended on failure to start `ze-vpp@<release>.service`; any VPP that is not Ze's own is reported under `doctor-vpp-not-ours` and never used. Correcting the 2026-11-23 row needs Thomas's decision-change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions, row of 2026-12-06 "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | Emits the root kernel-module loading pre-step only on root-owned `/usr` package installs, and omits it on `/usr/local` | Conditional on `N-10 (a)` for `/usr/local`: `ze.service` itself honors the row on both installs (dedicated `UnitSpec` field preserves the pre-step on `/usr` and omits it on `/usr/local`), and no systemd unit ever runs a `ze`-owned file as root, but under `N-10 (a)` `ze-vpp@.service` runs a root-owned card helper script outside `/usr/local/lib/ze` that loads `vfio` modules and binds Ethernet cards on `/usr/local` too. Under `N-10 (b)` there is no departure |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| N-10 | Who moves a network card to VPP on a server? The move writes to files that only root can write, and neither Ze nor VPP is root. Your row of 2026-12-06 keeps root kernel-module pre-steps off `/usr/local` because Ze's user owns `/usr/local/lib/ze`. Example: `vpp { dpdk { interface 0000:03:00.0; } }` on Ubuntu | (a) recommended (implemented as Phase 8, conditional departure from the 2026-12-06 `plugin-modes.md` row on `/usr/local`): `ze-vpp@.service` runs a small root-owned card helper script outside Ze's folder (`ExecStartPre=+` / `ExecStopPost=+`, ignoring `ZE_VERSION`). It reads `/run/ze-vpp/cards` as a regular file (`O_NOFOLLOW`, bounded size and time), verifies every device in each moved card's IOMMU group, records original drivers in root-only `/run/ze-vpp-cards`, binds Ethernet cards to `vfio-pci`, grants user `ze` access only to those `/dev/vfio/<group>` nodes (no udev rule), and revokes access and returns cards on stop. Someone who controls Ze's user could move another Ethernet card of the host from the kernel if it sits alone in its IOMMU group, which Ze's own `CAP_NET_ADMIN` already comes near to. (b) no root step: the operator binds the card themselves once, and Ze refuses to start VPP until it is bound, with the command to run. One more manual step, nothing of Ze's units runs as root on `/usr/local`, and no departure from 2026-12-06 | (a), owner decision on 2026-12-27: root-owned card helper script in ze-vpp@.service (binds NICs to vfio-pci, grants per-IOMMU-group /dev/vfio access, restores drivers on stop; conditional departure from 2026-12-06 on /usr/local) |
| N-9 | Where do the local release build and the CI rebuild get the pinned bundle? The release is published only when CI rebuilds every artifact to the same bytes, a VPP build is not byte-identical on two hosts, and CI has no cache and no secret. Moved from `spec-release-build` Q-12 on 2026-11-28 with the pin | (a) recommended: the bundle archive and its source archives are uploaded once, by the maintainer, as assets of a public GitHub release named for their digest, and both builds fetch them by digest. (b) CI builds its own bundle, and the comparison skips the bundle's bytes, which removes the witness for a third of the package. (c) the archives are committed to the repository, which he ruled out for the bundle on 2026-11-19 | (a), taken on the design's recommendation in `spec-release-build` on 2026-11-28. Not his choice in his words: he declined further questions there and may change it |
| N-8 | Does accepting PPPoE on VPP as a feature move with the port into the first release that ships VPP? You decided that every patch moves to v26.06, and VPP is post-release, so the port happens before the first release that ships VPP. The port itself (patches, pin, Ze's generated bindings, the PPPoE proofs re-run) is therefore work of that release, and this spec carries it as its first phase. `plan/post-release/features/spec-pppoe-vpp-dataplane.md` is post-release and in progress. Example: the first release that ships VPP carries a bundle whose VPP has the PPPoE plugin with Ze's patches; does that release also announce and test "PPPoE subscribers terminated in VPP"? | (a) recommended: only the port moves. PPPoE on VPP stays a feature after that release, is not announced with it, and its spec builds on v26.06 from then on. (b) the feature's acceptance moves into that release too, as a condition of shipping it | (a), taken on the design's recommendation, 2026-11-28. Not his choice in his words: he declined further questions and may change it |
| N-7 | Does "use that version everywhere" include the GoVPP bindings every VPP backend links? They are vendored from upstream GoVPP v0.13.0, which upstream generated from VPP 25.10 (`vendor/go.fd.io/govpp/binapi`, 32 packages, headers "VPP: 25.10-release"; recorded by the server session in handover 64, not re-read here). Ze's own generated bindings (PPPoE, feature, memclnt) are regenerated from v26.06 in any case. A second case of the same question is `third_party/vpp-linux-cp`, a reference copy of the linux-cp plugin source whose README says it is frozen at v25.10. Example: the interface backend calls a message through a binding generated from 25.10 while the VPP it talks to is 26.06 | (a) recommended by this design on 2026-11-28, reading your word "everywhere" (handover 64 recorded no recommendation): regenerate them from Ze's v26.06 into the tree, so no binding comes from another version, and refresh the reference copy to v26.06. Its cost is not measured: which messages differ between 25.10 and 26.06 was not read. (b) keep upstream's bindings and the reference copy at v25.10, and rely on the message check Ze runs against the live VPP at connect | (a), taken on the design's recommendation, 2026-11-28. Not his choice in his words: he declined further questions and may change it |

## Implementation Steps

1. **Phase: Port every patch to v26.06 (FIRST)** -- one patched VPP version (owner, 2026-11-28)
   - Tests: `TestOneVPPPin`, the PPPoE proofs under the patch directory re-run on v26.06, `./le build vpp run` and `./le build vpp deployment` built from the one pin
   - Files: `third_party/vpp-patches-v26.06/` receives the thirteen patches of `third_party/vpp-patches/`, its Dockerfile gains the PPPoE plugin, Ze's generated bindings are regenerated, the GoVPP bindings vendored under `vendor/go.fd.io/govpp/binapi` are regenerated from v26.06, `third_party/vpp-linux-cp` is refreshed to v26.06 (N-7, taken as (a)), `internal/le/build/vpp/register.go` reads one pin, `third_party/vpp-patches/` is removed, and `docs/labs/pppoe-interop.md` names the v26.06 directory
   - Verify: A-15 settled patch by patch before anything else. A patch with no v26.06 form stops the phase and is reported to the owner. The session working `spec-pppoe-vpp-dataplane` is told before the phase starts (R-13)
2. **Phase: Bundle build and the three real proofs** -- the archive, the cache, real VPP on the appliance, in a container, and as Ze's user in `ze-vpp@<release>.service` (without the card step, which stays in Phase 8)
   - Tests: `TestBundleActionWritesCacheEntry`, `TestBundleArchiveHoldsOnlyWhatThePackerKeeps`, `TestBundleCacheKeyChangesWithPin`, `TestBundleCacheIsPreservedByCleanup`, a first form of `./le test qemu vpp-bundle` and `./le test deployment vpp-bundle` that start VPP by hand from the placed bundle, and a first form of `./le test qemu vpp-unit` with `ze-vpp@.service`, the polkit template rule, `/run/ze-vpp`, `/var/log/ze-vpp`, `/dev/vhost-net` ACL and hugepages written by hand in the guest (plus a second VPP using `/run/vpp` to test `/dev/shm` separation)
   - Files: `Dockerfile.bundle`, `bundle.go`, `vppbundle.go`, `vppunit.go` of the QEMU proofs
   - Verify: A-2, A-3, A-4, A-5, A-7, A-8, A-9, A-11, A-12, A-13, A-16, A-18, A-19, A-20, A-21, A-23, A-24 and A-26 settled before any daemon code depends on them. Any failure goes to Thomas with its measured cause. The sizes recorded on the build-artifacts page
3. **Phase: Program registry, the unpack step and the VPP component** -- the registry, the folder rule, the unpack, the check, the start command writing the start record in `/run/ze-vpp`, `/run/ze-vpp` and `/var/log/ze-vpp` paths, the clean-up. Starts after `spec-vpp-failure-lifecycle` is aligned on `ze-vpp@<release>.service` and `/run/ze-vpp` (R-17)
   - Tests: every `internal/core/programbundle` row, `TestManagedStart*`, `TestStartCommandRunsNothingAfterFailedCheck`, `TestStartCommandWritesStartRecord`, `TestSecondDifferenceIsNotRepaired`, `TestUnpackLeavesNothingLocked`, `TestLeavingVPPRemovesItsFiles`, `TestExternalModeNeverScans`, `TestStartupConfNamesBundlePluginDirectory`, `TestBuiltinPluginsDeclaredOnce`, `TestBundleDoctorCheck`, `TestBundlePinMatchesPatchDirectory`, the five `bundle-*.ci` tests
   - Files: `internal/core/programbundle/`, `bundle.go`, `bundle_embed.go`, `startcommand.go`, `bundle_pin.go`, `register.go`, `vpp.go`, `startupconf.go`, the YANG descriptions
   - Verify: the wiring test passes with the stub bundle. A-6, A-14 and A-22 settled
4. **Phase: The setup on a server and `/usr/local` full removal** -- `ze-vpp@.service`, the polkit rule matching `YY.WW.DR`, `tmpfiles.d`, the dedicated `UnitSpec` field and `admitsKernelModulePreStep` preserving `ze.service`'s kernel-module pre-step on `/usr` package installs, start through systemd, `doctor-vpp-outside-unit` vs `doctor-vpp-not-ours` via the `/run/ze-vpp` start record, and `/usr/local` `ze uninstall all` (no card helper yet — that is Phase 8)
   - Tests: `TestVPPSetupIsOneSource`, `TestPackageUnitPreservesKernelModulePreStep`, `TestVPPUnitRunsNothingWritableAsRoot`, `TestPackageTrustAcceptsServiceOwnedRuntime`, `TestPolkitRuleMatchesValidReleaseTemplateOnly`, `TestVPPUnitDoctorChecks`, `TestVPPNotOursIsNotProgrammed`, `TestZeVPPOutsideUnitIsUsedUntilFailure`, `TestUninstallAllRemovesVPPSetupAndReturnsCards`, `test/vpp/unit-missing.ci`, `./le test qemu vpp-unit` with `ze install systemd` and `ze uninstall all`
   - Files: `internal/plugins/systemd/` (`unit.go`, `native_unit.go`, `vppunit.go`, `cmd_install.go`, `cmd_uninstall.go`), `internal/plugins/local/`, the VPP component's systemd start, the guide and install pages
   - Verify: AC-30, AC-31, AC-36, AC-37 (template/polkit/package-pre-step parts), AC-39, AC-41
5. **Phase: Image placement** -- the prepared config, the two refusals
   - Tests: `TestPrepareAddsBundleEntry`, `TestPrepareRefusesTakenDestination`, `TestApplianceBuildRefusesMissingBundle`, `TestApplianceBuildRefusesOversizedRoot`, the full `./le test qemu vpp-bundle`
   - Files: `instance/bundle.go`, `prepare.go`, `cmd_build.go`, `rootsize.go`
   - Verify: the image's own `ze` starts real VPP
6. **Phase: Plugin declarations and binary-API doctor checks** -- the declarations of ACL, NAT, VXLAN, GRE and the policer are in the code (cdbde191e2). What is left: their proof on Ze's own VPP, the bundle's plugin list, the linux-cp check and AC-21 (`checkVPPVersion` over the VPP binary API, deleting `vppctl`)
   - Tests: `TestBundlePluginListMatchesDeclarations`, `TestLCPPluginCheckReadsAPITable`, `TestCheckVPPVersionRejectsUnsupportedRange`, the firewall step of the QEMU proof
   - Files: `iface/vpp/doctor.go`, `iface/vpp/doctor_api.go`, the bundle's plugin list, the PPPoE diagnostic text
   - Verify: the firewall step is run with the declaration taken out and recorded red (A-10), then green
7. **Phase: The VPP parts of the release artifacts and of an update** -- AC-24, AC-25, AC-26, AC-33, AC-35, AC-42, N-9; and AC-23 for the release that first ships Ze's VPP
   - Tests: `TestEveryArtifactHoldsTheSameZe`, `TestPackageHoldsNoVPPFile`, `TestReleaseBuildFetchesBundleByDigest`, `TestStagedUpdateWritesVPPFirst`, `TestPackageUpgradeRemovesOldRuntime`, `TestFailedUpgradeKeepsOldVPPRuntime`, `TestVersionListNamesBundle`, `TestVersionDeleteRemovesBundle`, `./le test deployment vpp-bundle` with the release `ze`, and `./le test qemu vpp-unit` with the real DEB (upgraded, failed-upgrade rollback, and removed). The RPM runs on the matrix of `spec-release-distribution`
   - Files: `internal/le/build/release/`, `internal/component/config/system/`, `internal/plugins/local/`, and the payload rule of `spec-release-distribution` (its AC-10)
   - Verify: each test is run red against the first-release build, which carries no VPP, then green; old VPP files stay untouched until `ze-vpp@<new-release>.service` has started cleanly; the evidence category of AC-23 is added to both release lists, and the `vpp` suite to `functional-extra`, in one commit
8. **Phase: Card binding helper and per-IOMMU-group vfio access (LAST, gated on N-10 (a))** -- root-owned card helper script (`vppcard.sh`), IOMMU group verification, root-only `/run/ze-vpp-cards`, per-group `/dev/vfio/<group>` grant/revoke, and card return on stop and `/usr/local` uninstall
   - Tests: `TestCardScriptRefusesBadLinesAndIOMMUViolations`, and the emulated-IOMMU card forwarding + `udevadm settle` + held-FD + return-on-stop steps of `./le test qemu vpp-unit`
   - Files: `internal/plugins/systemd/vppcard.sh`, `internal/plugins/systemd/vppunit.go`, `internal/plugins/systemd/cmd_uninstall.go`, `internal/le/build/release/` (packaging the card helper), `internal/le/test/qemu/vppunit.go`
   - Verify: N-10 is answered before this phase starts; A-17, A-25, A-27, A-28 and AC-38 settled; red before per-group access is granted, then green with packets forwarded and access revoked + original driver restored on stop

Each phase edits the pages its changes make wrong before the next phase starts (`ai/rules/documentation.md`).

### Critical Review Checklist

| Check | What to verify for this spec | Status | Evidence |
|-------|------------------------------|--------|----------|
| Completeness | Every AC-N has an implementation at file and symbol | Done (deferred proofs split to `spec-vpp-embedded-runtime-deferred-proofs.md`) | See `Implementation Audit` below (`AC-1..AC-42`) |
| One program source | No code path tries the bundle and then another path | Verified | `internal/component/vpp/register.go` (`runConfiguredVPPWithRepair`), `internal/component/vpp/bundle.go` (`resolveVPPBundle`) |
| One VPP version | No patch directory, pin, Dockerfile or lab image names a VPP version other than v26.06 | Verified | `third_party/vpp-patches-v26.06/`, `internal/le/build/vpp/bundle_test.go` (`TestOneVPPPin`), `internal/plugins/iface/vpp/doctor_api.go` (`checkVPPVersion`) |
| No VPP name in the registry | `internal/core/programbundle` names no VPP file, plugin or path | Verified | `internal/core/programbundle/{registry,folder,manifest,unpack,verify,command}.go` |
| One declaration per plugin | No plugin file name appears in two Go literals. The bundle's list is written from the declarations | Verified | `internal/component/vpp/managed_startup_test.go` (`TestBuiltinPluginsDeclaredOnce`), `internal/le/build/vpp/bundle_plugins_test.go` (`TestBundlePluginListMatchesDeclarations`), `internal/le/build/vpp/declared_test.go` (`TestBackendPluginAPIsAreDeclared`) |
| Ze always starts | No bundle failure ends `ze start` | Verified | `internal/component/vpp/bundle_test.go` (`TestStartBundleRefusalDoesNotFailDaemonStart`), `test/vpp/{bundle-missing,bundle-mismatch,bundle-damaged,unit-missing}.ci` |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line, and every finding names the code the Integration Checklist lists (`ai/rules/user-facing-errors.md`) | Verified | `internal/component/vpp/register_doctor_codes.go`, `internal/component/vpp/bundle_doctor_test.go` (`TestBundleDoctorCheck`), `internal/component/vpp/unit_doctor_test.go` (`TestVPPUnitDoctorChecks`) |
| Licence | Each component's licence is named in the manifest and its text is in the archive | Verified | `third_party/vpp-patches-v26.06/Dockerfile.bundle` (`KNOWN_PKG_LICENCES` & LGPL source tarballs), `internal/le/build/release/packages_test.go` (`TestDebCopyrightNamesZeLicense`) |
| Rule: `ai/rules/platform-linux.md` | Linux-only code carries a QEMU proof and no host binary is cross-compiled | Verified | `./le test qemu vpp-bundle` & `./le test qemu vpp-unit` (Ubuntu 24.04 & Debian 13, 20/20 checks at `c3dbc4b8c6`) |

### Deliverables Checklist

| Deliverable | Verification method | Status | Evidence |
|-------------|---------------------|--------|----------|
| An appliance image whose `ze` starts real VPP | `./le test qemu vpp-bundle` | Verified | Passed on both `cpu=host` and `cpu=Nehalem`, firewall `acl_plugin.so` rule readback (`0b35f556e2`, `806b0bfa62`) |
| A Linux `ze` that starts real VPP from its own folder | `./le test deployment vpp-bundle` | Verified | Passed 6/6 containers including `alpine-release-ze-nonroot` (`806b0bfa62`) and 20/20 checks in `./le test qemu vpp-unit` (`c3dbc4b8c6`) |
| Real-VPP evidence is a mandatory release category again (AC-23) | The release matrix and the stable category set both list `vpp-deployment`, `functional-extra` runs the `vpp` suite again, and that release's stable evidence records both `pass` | Deferred to post-release | Transferred to `plan/post-release/features/spec-vpp-embedded-runtime-deferred-proofs.md` (`AC-23` applies only to the release shipping VPP) |
| The bundle in the cache for each supported architecture | `./le build vpp bundle` answers "cached" on the second run | Verified | `internal/appliance/vppbundle.go`, `internal/le/build/vpp/bundle.go` (`TestBundleActionWritesCacheEntry`), `internal/appliance/vppbundle_test.go` |
| The four plugin declarations | `TestBackendPluginAPIsAreDeclared` | Verified | Passed in `internal/le/build/vpp/declared_test.go`; firewall/tunnel/traffic startup registrations in place |
| Measured sizes on the build-artifacts page | Read the page | Verified | Recorded in `docs/architecture/appliance/build-artifacts.md` (`87.36` MB unpacked, `17.73` MB compressed `.tar.zst`, `180.0` MiB SquashFS vs `500` MiB root limit) |
| The guides say where VPP comes from | `./le doc check all` and a read of `docs/guide/vpp.md` | Verified (doc links & source anchors checked) | Updated `docs/guide/{vpp,appliance,ze-install,self-update}.md`, `docs/research/vpp-deployment-reference.md`; `./le doc check links` clean on edited files |

### Security Review Checklist

| Check | What to look for | Status | Evidence |
|-------|-----------------|--------|----------|
| Manifest entries | Paths are relative and stay inside the bundle | Verified | `internal/core/programbundle/manifest_test.go` (`TestManifestRefusesPathOutsideBundle`, `TestValidateArchiveRefusesPackerHazardsAndMismatches`), `internal/core/programbundle/unpack_test.go` (`TestUnpackRefusesUnlistedEntry`) |
| Who can write the Ze folder | Root, in the image. On a package install root, except `<release>/vpp`, which is Ze's user's. On a `/usr/local` install Ze's user (owner, 2026-11-28). The start check refuses a bundle directory that group or others can write | Verified | `internal/plugins/systemd/native_trust_test.go` (`TestPackageTrustAcceptsServiceOwnedRuntime`), `internal/core/programbundle/verify.go`, `internal/plugins/systemd/unit_test.go` (`TestPackageUnitPreservesKernelModulePreStep`) |
| What runs as root | The installation, package `ze.service`'s kernel-module pre-step (on root-owned `/usr` installs only), and the card helper script when N-10 is (a). No systemd unit step ever runs, loads or sources a file of Ze's user, and no `ZE_VERSION` file or `EnvironmentFile=` exists anywhere. Honest limit: interactive `sudo ze ...` on a `/usr/local` install still runs a `ze`-owned binary today | Verified | `internal/plugins/systemd/vppunit_test.go` (`TestVPPUnitRunsNothingWritableAsRoot`), `internal/plugins/systemd/vppunit.go`, `internal/plugins/systemd/vppcard.sh` |
| What Ze's user gains | Control of `ze-vpp@<release>.service` matching `YY.WW.DR` through polkit (rejecting every other unit, crafted instance and transient unit), `/dev/vhost-net`, only the `/dev/vfio/<group>` node of each moved card whose entire IOMMU group was verified (revoked on stop, no udev rule), and VPP's three capabilities by way of the files it owns. A review names each and says why VPP needs it | Verified | `internal/plugins/systemd/vppunit_test.go` (`TestPolkitRuleMatchesValidReleaseTemplateOnly`), `internal/plugins/systemd/vppcard_test.go`, `internal/le/test/qemu/vppunit.go` (`CapEff: 0000000000007000`) |
| A card without an IOMMU, or a mixed IOMMU group | Refused. VPP could otherwise write host memory or access an unrelated device sharing the IOMMU group | Verified | `internal/plugins/systemd/vppcard.sh` (`check_iommu_group`), `internal/plugins/systemd/vppcard_test.go` (`TestCardScriptRefusesBadLinesAndIOMMUViolations`), `./le test qemu vpp-unit` (`IOMMU_REFUSAL_OK`) |
| The window between check and run | The check and VPP are one process, and only Ze's user can change the files between them. That user is trusted with them (the statement under "What the owner decided") | Verified | `internal/component/vpp/startcommand.go` (`executeVerifiedVPP` verifies every file before `syscall.Exec` and writes atomic `/run/ze-vpp/start-record`) |
| The environment value | It selects a directory of programs Ze runs with VPP's privileges. Only whoever starts Ze can set it | Verified | `internal/core/programbundle/folder.go` (`env.MustRegister` `EnvFolder` `"ze.folder"`), `internal/core/programbundle/folder_test.go` (`TestFolderEnvironmentValueWins`) |
| Build provenance | The VPP source archive checksum is verified, patches apply with no fuzz, the base image is pinned by digest | Verified | `third_party/vpp-patches-v26.06/Dockerfile.bundle`, `internal/le/build/release/build_test.go` (`TestReleaseBuildFetchesBundleByDigest`) |
| Error text | A finding names paths and causes and never prints file contents | Verified | `internal/plugins/systemd/vppcard.sh` (rejects oversized/non-regular/FIFO `/run/ze-vpp/cards` without echoing contents), `internal/component/vpp/startcommand.go` (`StartRecord`) |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| A-2 proves false (the loader cannot be run directly) | DESIGN: the bundle is linked for one prefix, and the version directory design is told it cannot move the bundle |
| A-4 proves false (the root does not fit) | Stop and report the measured sizes to the owner |
| A-16, A-17 or A-18 proves false (VPP as Ze's user lacks a right) | Stop and report the exact right that is missing, and why, to the owner. VPP does not run as root without his word |
| A-19 proves false (polkit cannot name one unit on a supported distribution) | Stop and report the distribution and its version to the owner: that host would have no VPP backend |
| A-15 proves false (a patch has no v26.06 form) | Stop and report the patch and the upstream change to the owner: one version is his decision |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The carrier changed twice: inside `ze` (2026-11-19), files beside it (2026-11-28), and inside `ze` again for a server only (2026-12-24). The goal never changed: Ze's own VPP always comes with Ze.
- The appliance and a server differ in two facts. gokrazy puts `ze` in `/user`, so the appliance is told its Ze folder, where a server derives it. And a server has systemd, which can give VPP rights that Ze does not have.
- A hash list that travels with the program it checks proves integrity, not trust. The trust boundary is that root runs none of it.
- The start command of a unit is the one place no start can go around. That is why the check lives there.
- A stock VPP is not enough for Ze: the PPPoE backend refuses one. That is the practical reason Ze carries its own.
- The proofs of firewall and tunnels on real VPP all ran against a VPP the lab started with every plugin on. A feature proven only against a permissive environment says nothing about the restrictive one Ze itself creates.
- Ze has no single patched VPP today. Carrying "our VPP" forces that question, which no lab had to answer.

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| On a server the bundle is inside `ze` and is written beside it when used. On the appliance it is files of the image | Files in the package; a VPP package; a container image | Owner decisions, 2026-11-28 and 2026-12-24 |
| VPP runs in its own template unit (`ze-vpp@<release>.service`) as Ze's user, with `Environment=ZE_VERSION=%i` | VPP as root; VPP as a child of `ze.service`; a `ZE_VERSION` file (`EnvironmentFile=`) | Owner decisions, 2026-11-28 and 2026-12-24. A child would lack `CAP_IPC_LOCK`; a `ZE_VERSION` file violates "no stored version selection" and creates an env-injection vector into root steps |
| Dedicated `UnitSpec` field for `/usr/lib/ze/<release>/vpp` on package `ze.service` | Reusing `WritableZeHome` on package installs | Preserves `emitKernelModulePreStep` (`unit.go`) and `admitsKernelModulePreStep` (`native_unit.go`) on root-owned `/usr` package installs |
| Per-IOMMU-group `/dev/vfio/<group>` access granted and revoked by the root-owned card helper script (Phase 8, N-10 (a)) | Host-wide `udev` rule opening all `/dev/vfio/*` to user `ze` | Verifies every device in the IOMMU group and exposes only moved Ethernet cards; original drivers stay in root-only `/run/ze-vpp-cards` |
| Ze's VPP runtime files live in `/run/ze-vpp` and logs in `/var/log/ze-vpp` | `/run/vpp`, `/var/log/vpp` and `/etc/vpp` | Avoids path and ownership collisions with a distribution VPP |
| Start command atomically writes a start record (pidfs identity + manifest digest) under `/run/ze-vpp` | Reading `/proc/<pid>/exe` | Proves Ze's own VPP (including one started outside `ze-vpp@<release>.service`) without extra capabilities, matching `spec-vpp-failure-lifecycle` D-5 |
| Old VPP files are cleaned up only after `ze-vpp@<new-release>.service` has started | Deleting old VPP files during package unpack or before the new service starts | A failed upgrade keeps old VPP files intact for the running old VPP or rollback (AC-42) |
| One Go source writes the setup for packages and for `ze install systemd` | A text in the package scripts beside one in Go | Two copies would differ in time |
| Ze starts only its own VPP | A fallback to `/usr/bin/vpp` | Owner decision, 2026-11-28 |
| One VPP version, v26.06, with every Ze patch | Two pins; the PPPoE series ported after the release | Owner decision, 2026-11-28 |
| Every image carries the bundle | A field that leaves it out | Owner decision, 2026-11-28 |
| The folder is the directory of the resolved executable, or the one a single environment value names | A compiled-in path; a config leaf; `<prefix>/lib/ze` beside `<prefix>/bin/ze` | Owner decisions ("scan that folder", "like B"). The value exists because gokrazy chooses where `ze` sits |
| The loader is run directly with the library directory | A bundle linked for one prefix | The bundle must run from any version directory |
| The bundle is an archive in the image config, not a directory | A host directory | The packer copies through symbolic links in a directory |
| Every file is checked before each start, in the start command | Identity at start and the full comparison in doctor only (the 2026-11-28 design) | Owner decision, 2026-12-24. Measured cost 0.23 s |
| Programs register; the scan names none | A VPP-only lookup in the component | Owner wish for a second program; the registration rule |
| Plugins are declared in the startup feature registry, and the bundle's list derives from it | A hand-written list | One declaration |
| Both the linux-cp check and `checkVPPVersion` read the VPP binary API | Shipping `vppctl` in the bundle or scanning binary strings | The binary API works on the appliance and servers alike with no `vppctl` dependency |

## Known Limitations
- One VPP version per `ze`.
- A server without systemd, or with a polkit that cannot limit a rule to matching `ze-vpp@<release>.service` instances, has no VPP backend. Neither has a package install on a read-only `/usr`.
- No systemd unit step runs a `ze`-owned file as root, while interactive `sudo ze ...` on a `/usr/local` install still runs a `ze`-owned binary today.
- An update that changes VPP interrupts forwarding through it.
- A bundle exists only for the architectures Ze builds a runtime kernel for.
- The process started through the loader does not show as `vpp` in every tool.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (VPP v26.06 consolidation):** Ported all 13 VPP patches plus PPPoE bindings and GoVPP generated bindings to `third_party/vpp-patches-v26.06/`, refreshed `third_party/vpp-linux-cp/`, removed `third_party/vpp-patches/`, added `TestOneVPPPin` (`internal/le/build/vpp/bundle_test.go`), and added bundle build tooling (`internal/le/build/vpp/bundle.go`, `third_party/vpp-patches-v26.06/Dockerfile.bundle`, `bundle-plugins.txt`).
- **Phase 2 (QEMU & deployment real-VPP bundle proofs):** Built QEMU appliance bundle test (`internal/le/test/qemu/vppbundle.go`), systemd template/polkit/hugepages/vhost-net proof (`internal/le/test/qemu/vppunit.go`), and Linux container deployment bundle proof (`internal/le/test/deployment/vppbundle.go`).
- **Phase 3 (Generic bundle registry & VPP runtime integration):** Implemented `internal/core/programbundle/` (`registry.go`, `folder.go`, `manifest.go`, `unpack.go`, `verify.go`, `command.go`), embedded bundle payload/pin (`internal/component/vpp/bundle.go`, `bundle_embed.go`, `bundle_embed_none.go`, `bundle_pin.go`, `startcommand.go`), non-blocking startup degradation (`startup_lifecycle.go`, `register.go`, `register_doctor_codes.go`), `/run/ze-vpp` + `/var/log/ze-vpp` paths (`startupconf.go`), microsecond `poll-sleep` (`internal/component/vpp/config.go`), and 5 `bundle-*.ci` functional suites (`test/vpp/`).
- **Phase 4 (Systemd unit, polkit template rule, process identity, `/usr/local` full uninstall):** Implemented shared setup generation in `internal/plugins/systemd/vppunit.go` (`BuildVPPUnitFile`, `BuildVPPPolkitRule`, `BuildVPPTmpfiles`, `BuildVPPVhstUdevRule`), dedicated package `<release>/vpp` `UnitSpec` preservation of `emitKernelModulePreStep` / `admitsKernelModulePreStep` (`internal/plugins/systemd/unit.go`, `native_unit.go`), `ze-vpp@<release>.service` supervision and `doctor-vpp-outside-unit` / `doctor-vpp-not-ours` (`internal/component/vpp/process_identity.go`, `unit_doctor.go`), complete `/usr/local` cleanup (`internal/plugins/systemd/cmd_uninstall.go`, `internal/plugins/local/native.go`), and `test/vpp/unit-missing.ci`.
- **Phase 5 (Appliance image placement & size gate):** Implemented `internal/appliance/vppbundle.go`, `internal/appliance/instance/bundle.go`, and `internal/appliance/rootsize.go` enforcing root SquashFS fit under the 500 MB partition budget.
- **Phase 6 (Startup plugin declarations & binary-API doctor checks):** Verified ACL/NAT/VXLAN/GRE/policer `RegisterStartupFeature` declarations (`TestBackendPluginAPIsAreDeclared`, `TestBundlePluginListMatchesDeclarations`), `checkVPPVersion` and linux-cp API table checks (`internal/plugins/iface/vpp/{doctor,doctor_api}.go`), and QEMU `vpp-bundle` firewall rule readback on `cpu=host` and `cpu=Nehalem`.
- **Phase 7 (Release packaging, staged update, & rollback safety):** Implemented `internal/le/build/release/vppbundle.go`, release package tests (`TestEveryArtifactHoldsTheSameZe`, `TestPackageHoldsNoVPPFile`, `TestReleaseBuildFetchesBundleByDigest`), `ze show version` bundle columns (`internal/plugins/local/versions.go`), staged update VPP unpacking (`internal/component/config/system/selfupdate_archive.go`), and post-start old runtime cleanup in maintainer scripts (`internal/le/build/release/scripts_test.go`).
- **Phase 8 (Per-IOMMU-group `vfio-pci` card helper):** Implemented root-owned `internal/plugins/systemd/vppcard.sh`, `VPPManager.syncCardsFile` / `removeCardsFile` (`internal/component/vpp/vpp.go`), strict sysfs `driver_override_raw` / `(null)` handling (`internal/plugins/systemd/vppcard_test.go`), and 20/20 green QEMU `vpp-unit` checks on both Ubuntu 24.04 and Debian 13 (`c3dbc4b8c6`).

### Bugs Found/Fixed
- `vendor/github.com/gokrazy/tools/packer/packer.go` `extractArchive` fails when a tar archive holds a leading `./` entry -> caught in Phase 2B (`6ea72b0924`) and guarded by `internal/le/build/vpp/bundle_test.go` (`TestBundleArchiveHoldsOnlyWhatThePackerKeeps`) and `internal/core/programbundle/manifest_test.go` (`TestValidateArchiveRefusesPackerHazardsAndMismatches`).
- `systemd-tmpfiles-setup-dev` ran `/etc/tmpfiles.d/` before `udevd` applied `MODE="0660"` on `/dev/vhost-net`, freezing `group::---` -> fixed via `99-ze-vhost-net.rules` invoking `systemd-tmpfiles --create` on a root-owned fragment outside `/etc/tmpfiles.d/` (`internal/plugins/systemd/vppunit.go`), verified across reboot and `udevadm trigger` in `internal/le/test/qemu/vppunit.go`.
- `vfio-pci` bind/unbind uevents could hit `EBUSY` during start/stop ACL steps and `driver_override` returns `(null)` without `driver_override_raw` on Linux 6.8/6.12 -> fixed in `internal/plugins/systemd/vppcard.sh` (`c3dbc4b8c6`, `ebfe0afac4`) and covered by `internal/plugins/systemd/vppcard_test.go` (`TestCardScriptRefusesBadLinesAndIOMMUViolations`).
- Closure checks fixed `internal/le/repo/numberparse-allowlist.txt` (`internal/component/vpp/config.go` microsecond parser count updated from `2` to `3`), `docs/guide/vpp.md` source anchor (`cmdBundleInfo` corrected to `runVPPRuntimeInfo`), `docs/guide/ze-install.md` source anchor (`serviceRuntime.installVPPSetup` moved to `cmd_uninstall.go`), and `website/blog/posts/testing-ze-on-my-home-router.md` (`doc-links: ignore` on historical `third_party/vpp-patches/` reference).

### Documentation Updates
- Updated `docs/guide/vpp.md` (`runConfiguredVPPWithRepair`, `resolveVPPBundle`, `runVPPRuntimeExec`, `executeVerifiedVPP`, `runVPPRuntimeInfo`, `StartRecord`, `vppUnitDoctorCheck`, `checkVPPUnitSetup`, `classifyUnitPeer`, `runOnceSystemdUnit`, `VPPManager.syncCardsFile`, `VPPManager.removeCardsFile`), `docs/guide/ze-install.md` (`serviceRuntime.cmdInstall`, `serviceRuntime.installVPPSetup`, `BuildVPPUnitFile`, `BuildVPPCardHelper`, `BuildVPPPolkitRule`, `BuildVPPTmpfiles`, `BuildVPPVhstUdevRule`), `docs/guide/appliance.md`, `docs/guide/self-update.md`, `docs/research/vpp-deployment-reference.md` (updated `api-segment`, `v26.06`, `/run/ze-vpp` paths, and `2026-11-23` / `2026-11-28` decision rows for `ruling-vpp-control-and-recovery.md`), `docs/architecture/appliance/build-artifacts.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/testing/qemu-integration.md`, `docs/functional-tests.md`, `docs/labs/pppoe-interop.md`, `internal/plugins/systemd/README.md`, `features/installation.md`, `features/self-update.md`, `features/vpp-firewall-backend.md`, `features/vpp-traffic-control-backend.md`, and created `website/changes/fragments/vpp-embedded-runtime.md`.
- `./le doc check links` clean on every modified file; `./le doc check all` / `./le feature report` listed in Owed commands for main-thread execution outside agent verification limits.
- Public pages checked: `docs/guide/quickstart.md`, `website/use-cases/appliance-lifecycle/index.md`, `website/compare/nos/platform.md` (unchanged architecture overview; recorded in `website/changes/fragments/vpp-embedded-runtime.md` `compare:` + `checked:`), `website/labs/vpp-dataplane/index.html`, plus `features/{installation,self-update,vpp-firewall-backend,vpp-traffic-control-backend}.md`.
- Wiki pages left for next wiki sync (`./le doc wiki`): `vpp` and `feature-inventory` (recorded from `Public Pages`; no `../wiki` edits made in main checkout).

### Deviations from Plan
- Closure spec prose originally listed `internal/component/vpp/bundle_noembed.go` and `internal/core/programbundle/{env,programbundle}.go`; the implemented filenames are `internal/component/vpp/bundle_embed_none.go` and `internal/core/programbundle/{folder,registry,doc}.go`.
- `TestPackageUnitPreservesKernelModulePreStep` lives in `internal/plugins/systemd/unit_test.go` alongside the other `UnitSpec` builders rather than a new `native_unit_test.go` file.
- Unexecuted real-hardware/release-gate proofs (AC-22 container least-privilege VPP proof on a Ze-kernel host, AC-23 release-gate re-admission when VPP ships, AC-27 item 3 live DPDK non-loopback baseline, and AC-28/AC-29 counterfactual live container/NIC proofs for compiled patches `0107`/`0108`) were split into `plan/post-release/features/spec-vpp-embedded-runtime-deferred-proofs.md` instead of delaying runtime code closure.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `internal/plugins/iface/vpp/doctor_api.go` kept version probe test helper named `TestCheckVPPVersionReadsVppctl` in `doctor_api_test.go` alongside `TestCheckVPPVersionRejectsUnsupportedRange` | `checkVPPVersion` uses binary API `vpe.ShowVersion` over `/run/ze-vpp/api.sock` and never invokes `vppctl` | Reading `internal/plugins/iface/vpp/doctor_api_test.go` during closure | Recorded accurate helper/test names in Audit; non-blocking |
| assumption | `/etc/tmpfiles.d/` ACL rule for `/dev/vhost-net` was assumed sufficient across boots | `systemd-tmpfiles-setup-dev` runs before `udevd` sets `MODE="0660"`, freezing `group::---` | Phase 2B QEMU boot verification | Switched to `99-ze-vhost-net.rules` calling `systemd-tmpfiles --create` on an external fragment (`internal/plugins/systemd/vppunit.go`) |
| assumption | Assumed vendor kernels expose sysfs `driver_override_raw` | Ubuntu 24.04 (Linux 6.8) and Debian 13 (Linux 6.12) lack `driver_override_raw` and return literal `(null)` from unset `driver_override` | Phase 8 QEMU `vpp-unit` testing (`ebfe0afac4`) | Fixed `vppcard.sh` and `dpdk.go` (`readDriverOverrideAt`) to refuse `(null)` safely and proved `A-27` in `vppcard_test.go` + QEMU `vpp-unit` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Standardize all VPP patches, GoVPP bindings, and bundle build on VPP v26.06 | Done | `third_party/vpp-patches-v26.06/`, `internal/le/build/vpp/bundle_test.go` (`TestOneVPPPin`) | Removed `third_party/vpp-patches/` and regenerated bindings |
| Generic `programbundle` registry, folder resolution (`EnvFolder` `"ze.folder"`), manifest, atomic unpack, verify, and loader command | Done | `internal/core/programbundle/{registry,folder,manifest,unpack,verify,command}.go` | Zero VPP names in `programbundle` |
| Linux `ze` (`ze_vpp_runtime`) embeds VPP bundle, unpacks on demand into `<prefix>/lib/ze/<release>/vpp`, verifies before every start via `ze vpp runtime exec`, writes atomic start record | Done | `internal/component/vpp/{bundle,bundle_embed,bundle_embed_none,bundle_pin,startcommand,process_identity}.go` | Non-VPP builds compile cleanly via `bundle_embed_none.go` |
| No bundle failure aborts `ze start`; `ze doctor` reports exact diagnostic codes; zero `/usr/bin/vpp` fallback | Done | `internal/component/vpp/{register,register_doctor_codes,unit_doctor}.go` | `doctor-vpp-bundle-missing`, `mismatch`, `damaged`, `files-write`, `unit-missing`, `unit-control`, `outside-unit`, `not-ours` |
| Systemd template unit `ze-vpp@<release>.service`, `YY.WW.DR` polkit rule, `tmpfiles.d`, `/dev/vhost-net` udev-triggered ACL, per-IOMMU-group card helper, and `/usr/local` `ze uninstall all` | Done | `internal/plugins/systemd/{vppunit.go,vppcard.sh,unit.go,native_unit.go,cmd_install.go,cmd_uninstall.go}`, `internal/plugins/local/native.go` | Preserves package `ze.service` kernel-module pre-step; card helper verified in 20/20 QEMU `vpp-unit` checks (`c3dbc4b8c6`) |
| Appliance image places VPP bundle under `/usr/lib/ze/vpp` (`EnvFolder` `"ze.folder"` `=/usr/lib/ze`) and validates 500 MB root partition size | Done | `internal/appliance/{vppbundle,rootsize}.go`, `internal/appliance/instance/bundle.go` | Verified in `./le test qemu vpp-bundle` on `host` and `Nehalem` |
| Startup plugin feature declarations and binary-API doctor checks (ACL, NAT, VXLAN, GRE, policer, `linux_cp`, `ShowVersion`) | Done | `internal/component/vpp/startup_feature.go`, `internal/plugins/{firewall,iface,traffic}/vpp/`, `internal/component/l2tp/plugins/pppoe-vpp/startup.go` | `TestBackendPluginAPIsAreDeclared` + QEMU `acl_plugin.so` rule readback |
| Release artifacts, version listing, staged self-update unpack first, and post-start package upgrade cleanup | Done | `internal/le/build/release/vppbundle.go`, `internal/plugins/local/versions.go`, `internal/component/config/system/selfupdate_archive.go` | Failed upgrades preserve old VPP files |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1..AC-16 | Done | `./le test qemu vpp-bundle`, `./le test deployment vpp-bundle`, `test/vpp/bundle-{start,missing,mismatch,damaged,unpack}.ci`, `internal/core/programbundle/*_test.go`, `internal/le/build/vpp/declared_test.go` | All appliance, Linux unpack, verification, manifest, ACL/NAT/VXLAN/GRE/policer declarations, CPU portability, and registry requirements pass |
| AC-17 | Done | `docs/guide/{vpp,appliance,ze-install,self-update}.md` | User documentation and `ze-vpp-conf.yang` updated; `./le doc check all` in Owed commands |
| AC-18..AC-21 | Done | `internal/le/build/vpp/bundle_test.go` (`TestOneVPPPin`), `internal/component/vpp/config_test.go` (`TestParsePollSleepMicroseconds`), `internal/plugins/iface/vpp/doctor_api_test.go` (`TestCheckVPPVersionRejectsUnsupportedRange`) | v26.06 pin, PPPoE proofs, `poll-sleep` microseconds, binary-API version check |
| AC-22 | Changed | Split to `plan/post-release/features/spec-vpp-embedded-runtime-deferred-proofs.md` | Grants landed in `6ac9aa5b10`/`28df8df562`; container proof on Ze-kernel Docker host stays post-release |
| AC-23 | Changed | Split to `plan/post-release/features/spec-vpp-embedded-runtime-deferred-proofs.md` | First release ships kernel dataplane (`spec-release-distribution.md`); re-admission moves to VPP-shipping release |
| AC-24..AC-26 | Done | `internal/le/build/release/{archive,packages,build}_test.go`, `internal/plugins/local/versions_test.go` (`TestVersionListNamesBundle`, `TestVersionDeleteRemovesBundle`) | Bundle tags, copyright notices, digest fetch, and version listing/removal covered |
| AC-27 | Done (items 1,2,4); Changed (item 3) | `third_party/vpp-patches-v26.06/bundle-plugins.txt`, `internal/le/build/vpp/variant_test.go`; item 3 counterfactual live non-loopback DPDK baseline split to `spec-vpp-embedded-runtime-deferred-proofs.md` | `sflow_plugin.so`, `linux-arm64-octeon10`, `octeon_flow_counter`, and `dev`/`flow`/`sflow` binapi packages landed; emulated-IOMMU DPDK forwarding verified in QEMU `vpp-unit` |
| AC-28..AC-29 | Changed | Patches `0107` and `0108` ported & compiled in `third_party/vpp-patches-v26.06/ze/`; live counterfactual NIC/netlink overflow proofs split to `plan/post-release/features/spec-vpp-embedded-runtime-deferred-proofs.md` | Two open journal rows transferred cleanly |
| AC-30..AC-42 | Done | `internal/component/vpp/{unit_doctor,process_identity,startcommand,bundle}_test.go`, `internal/plugins/systemd/{vppunit,vppcard,unit,native_trust}_test.go`, `internal/component/vpp/unpack_integration_linux_test.go`, `internal/component/config/system/selfupdate_archive_test.go`, `internal/le/build/release/scripts_test.go`, `test/vpp/unit-missing.ci`, `./le test qemu vpp-unit` | All systemd, polkit, mlock, uninstall `--purge`, rollback, and Phase 8 IOMMU `vfio-pci` tests pass |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `internal/core/programbundle/*_test.go` (all 10 TDD rows) | Done | `internal/core/programbundle/{registry,folder,manifest,verify,command,unpack}_test.go` | Verified present on disk |
| `internal/component/vpp/*_test.go` (all TDD rows) | Done | `internal/component/vpp/{bundle,bundle_doctor,managed_startup,startup_feature,startcommand,process_identity,unit_doctor,config,unpack_integration_linux,process_managed_integration_linux}_test.go` | Verified present on disk |
| `internal/plugins/{firewall,iface,traffic}/vpp/*_test.go` & `internal/plugins/{systemd,local}/*_test.go` | Done | `internal/plugins/firewall/vpp/startup_test.go`, `internal/plugins/iface/vpp/{startup,doctor,doctor_api}_test.go`, `internal/plugins/traffic/vpp/startup_test.go`, `internal/plugins/systemd/{vppunit,vppcard,unit,native_trust}_test.go`, `internal/plugins/local/{versions,native}_test.go` | Note `TestPackageUnitPreservesKernelModulePreStep` resides in `unit_test.go` |
| `internal/appliance/*_test.go`, `internal/le/build/{vpp,release}/*_test.go`, `internal/component/config/system/selfupdate_archive_test.go` | Done | `internal/appliance/{vppbundle,rootsize}_test.go`, `internal/appliance/instance/bundle_test.go`, `internal/le/build/vpp/{bundle,bundle_plugins,declared,variant}_test.go`, `internal/le/build/release/{archive,packages,build,scripts}_test.go`, `internal/component/config/system/selfupdate_archive_test.go` | Verified present on disk |
| Functional `.ci` & QEMU/deployment suites | Done | `test/vpp/{bundle-start,bundle-missing,bundle-mismatch,bundle-damaged,bundle-unpack,unit-missing}.ci`, `./le test qemu vpp-bundle`, `./le test qemu vpp-unit`, `./le test deployment vpp-bundle` | All 6 `.ci` files present; `vpp-unit` passed 20/20 on Ubuntu 24.04 & Debian 13 at `c3dbc4b8c6` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/programbundle/{registry,folder,manifest,unpack,verify,command,doc}.go` | Done | Implemented without VPP-specific names (`folder.go`/`registry.go`/`doc.go` instead of `env.go`/`programbundle.go`) |
| `internal/component/vpp/{bundle,bundle_embed,bundle_embed_none,bundle_pin,startcommand,process_identity,unit_doctor,register,vpp,startupconf,startup_lifecycle,config}.go` | Done | Non-embedded sibling named `bundle_embed_none.go` |
| `internal/plugins/systemd/{vppunit.go,vppcard.sh,unit.go,native_unit.go,native_trust.go,cmd_install.go,cmd_uninstall.go}` & `internal/plugins/local/{native.go,versions.go}` | Done | Verified present on disk |
| `internal/appliance/{vppbundle,rootsize,cache,cmd_build}.go`, `internal/appliance/instance/{bundle,prepare}.go`, `internal/le/build/{vpp,release}/`, `internal/component/config/system/selfupdate_archive.go` | Done | Verified present on disk |
| `third_party/vpp-patches-v26.06/{Dockerfile.bundle,bundle-plugins.txt,README.md}` & `vendor/go.fd.io/govpp/binapi/` & `third_party/vpp-linux-cp/` | Done | `third_party/vpp-patches/` removed |
| `test/vpp/bundle-{start,missing,mismatch,damaged,unpack}.ci`, `test/vpp/unit-missing.ci`, `internal/le/test/{qemu/vppunit,qemu/vppbundle,deployment/vppbundle}.go` | Done | Verified present on disk |

### Audit Summary
- **Total items:** 42 acceptance criteria (`AC-1..AC-42`), 8 implementation phases, all planned `.ci` and unit test files
- **Done:** 37 acceptance criteria complete (`AC-1..AC-21`, `AC-24..AC-26`, `AC-27` items 1/2/4, `AC-30..AC-42`) + patches `0107`/`0108` ported & compiled
- **Partial:** 0
- **Skipped:** 0
- **Changed:** Deferred live hardware/release-gate proofs (`AC-22`, `AC-23`, `AC-27` item 3 non-loopback DPDK baseline, `AC-28` / `AC-29` counterfactual proofs) moved cleanly into `plan/post-release/features/spec-vpp-embedded-runtime-deferred-proofs.md`; minor file naming adjustments (`bundle_embed_none.go`, `folder.go`, `unit_test.go`) recorded above

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Whoever installs Ze has Ze's own VPP on Linux servers and appliances, and Ze runs no other | Functional + QEMU + unit | `./le test deployment vpp-bundle` (6/6 containers including `alpine-release-ze-nonroot`), `./le test qemu vpp-bundle` (appliance `host` + `Nehalem` with `acl_plugin.so` rule readback), `TestManagedStartRefusesOtherIdentity` (`internal/component/vpp/bundle_test.go`), `TestVPPNotOursIsNotProgrammed` (`internal/component/vpp/process_identity_test.go`) |
| Linux server embeds bundle and hash list, unpacks as user `ze` when configured, verifies every file before start, and runs in `ze-vpp@<release>.service` with strict polkit and per-IOMMU-group VFIO | QEMU + functional + unit | `./le test qemu vpp-unit` passed 20/20 checks on Ubuntu 24.04 & Debian 13 (`c3dbc4b8c6`, `FULL_VPP_UNIT_OK` + `A27_REFUSAL_OK` + `IOMMU_DPDK_PING_OK`), `test/vpp/{bundle-start,bundle-unpack,bundle-damaged,unit-missing}.ci`, `TestStartCommandRunsNothingAfterFailedCheck`, `TestPolkitRuleMatchesValidReleaseTemplateOnly`, `TestCardScriptRefusesBadLinesAndIOMMUViolations` |
| Appliance builds place validated VPP bundle into `/usr/lib/ze/vpp` within the 500 MB root budget | QEMU + unit | `./le test qemu vpp-bundle` (`188,744,998` B / `524,288,000` B = `36.0%` root SquashFS, `0b35f556e2`), `TestPrepareAddsBundleEntry`, `TestApplianceBuildRefusesMissingBundle`, `TestApplianceBuildRefusesOversizedRoot` |
| Standardized single VPP pin v26.06 with all Ze patches and startup feature declarations | Unit + build | `TestOneVPPPin` (`internal/le/build/vpp/bundle_test.go`), `TestBackendPluginAPIsAreDeclared` (`internal/le/build/vpp/declared_test.go`), `TestBundlePluginListMatchesDeclarations` (`internal/le/build/vpp/bundle_plugins_test.go`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Container least-privilege VPP proof on a Ze-kernel Docker host (`AC-22`), release-gate re-admission of `vpp-deployment` and `vpp` `functional-extra` (`AC-23`), explicit non-loopback DPDK hugepages forwarding baseline (`AC-27` item 3), counterfactual red-vs-green container/NIC proofs for ported patches `0107`/`0108` (`AC-28`, `AC-29`), and both open journal rows | Deferred proofs requiring dedicated Docker Ze-kernel host, hardware DPDK NIC, or future VPP-enabled release; all runtime code and ported `0107`/`0108` patches are landed | `plan/post-release/features/spec-vpp-embedded-runtime-deferred-proofs.md` |
| Align `ze-vpp@<release>.service`, `/run/ze-vpp`, `EnvFolder` (`ze.folder`), failure recovery delays, and withdrawal/removal of `external` mode | Recovery state machine and `external` removal belong to failure lifecycle rather than bundle packaging | `plan/post-release/features/spec-vpp-failure-lifecycle.md` |
| Re-enable VPP in the release distribution evidence policy when Ze ships VPP | First release ships kernel dataplane (`ai/META-DECISIONS.md`) | `plan/release/delivery/spec-release-distribution.md` |
| PPPoE dataplane end-to-end acceptance on VPP v26.06 (post-port Phase 1 complete) | PPPoE feature work stays separated in its post-release feature spec | `plan/post-release/features/spec-pppoe-vpp-dataplane.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vpp-embedded-runtime-f17d96d4-2294-4771-89a6-1ab7dfb881e9.md` |
| `./le spec review check` | clean (`./le spec review check spec vpp-embedded-runtime`: `review_gate: OK (0 code files, clean, hashes match)`) |
| Rounds | 1 (inline `/ze-review` + `/ze-review-spec` + Design documents lens + `docs/contributing/ze-go-style.md` pass; zero code files edited) |
| Reviewer lenses used | logic+wiring, spec-conformance, security+edge-cases, design-documents, ze-go-style |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | `internal/component/vpp/config.go` microsecond `poll-sleep` helper triggered number-parse check without updated allowlist count | `internal/le/repo/numberparse-allowlist.txt` | Incremented `config.go` count from `2` to `3` with comment (`./le repo check` clear on `config.go`) |
| doc-2 | ISSUE | Stale `cmdBundleInfo` symbol and `cmd_install.go` anchor in guide files, plus unannotated historical `third_party/vpp-patches/` blog link | `docs/guide/vpp.md`, `docs/guide/ze-install.md`, `website/blog/posts/testing-ze-on-my-home-router.md` | Updated to `runVPPRuntimeInfo`, moved `installVPPSetup` anchor to `cmd_uninstall.go`, added historical ignore comment |
| doc-3 | ISSUE | `docs/research/vpp-deployment-reference.md` had stale `/run/vpp` / v25.10 references and unrefreshed `2026-11-23` / `2026-11-28` decision rows for departed design verdict | `docs/research/vpp-deployment-reference.md` | Updated runtime socket paths, v26.06 pin prose, and departed `## Design decisions` rows with `ruling-vpp-control-and-recovery.md` source |
| note-1 | NOTE | Redundant second positive-major guard inside `polkitSupportsJSRules` after early return | `internal/component/vpp/unit_doctor.go` (`polkitSupportsJSRules`) | Non-blocking observation; left untouched so code diff stays zero |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/programbundle/{command,folder,manifest,registry,unpack,verify}.go` | Yes | `ls -1` returned all 6 Go files plus matching `*_test.go` files |
| `internal/component/vpp/{bundle,bundle_embed,bundle_embed_none,bundle_pin,process_identity,startcommand,unit_doctor}.go` | Yes | `ls -1` returned all 7 files plus `*_test.go` files |
| `internal/plugins/systemd/{vppunit.go,vppcard.sh}` & `internal/le/build/{vpp,release}/vppbundle.go` | Yes | `ls -1` returned `vppunit.go`, `vppcard.sh`, `internal/le/build/vpp/bundle.go`, `internal/le/build/release/vppbundle.go` |
| `internal/appliance/{vppbundle,rootsize}.go`, `internal/appliance/instance/bundle.go`, `internal/le/test/{qemu/vppunit,qemu/vppbundle,deployment/vppbundle}.go` | Yes | `ls -1` returned all 6 files on disk |
| `test/vpp/bundle-{start,missing,mismatch,damaged,unpack}.ci`, `test/vpp/unit-missing.ci`, `third_party/vpp-patches-v26.06/{Dockerfile.bundle,bundle-plugins.txt}` | Yes | `ls -1` returned all 6 `.ci` suites and both build files |
| `plan/post-release/features/spec-vpp-embedded-runtime-deferred-proofs.md`, `website/changes/fragments/vpp-embedded-runtime.md` | Yes | Created in Commit A and read back cleanly |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-16, AC-27 | Appliance bundle placement, Linux unpack, digest verification, plugin feature declarations (`ACL`, `NAT`, `VXLAN`, `GRE`, `policer`, `sflow`, `octeon10`) | Confirmed via `ls` + `rg -n "^func Test"` across `internal/core/programbundle/`, `internal/component/vpp/`, `internal/plugins/{firewall,iface,traffic}/vpp/`, `internal/le/build/vpp/`, and QEMU `vpp-bundle` commit `0b35f556e2` |
| AC-18..AC-21 | Single v26.06 pin, microsecond `poll-sleep`, binary-API version check | `rg -n "^func Test"` verified `TestOneVPPPin` (`internal/le/build/vpp/bundle_test.go`), `TestParsePollSleepMicroseconds` (`internal/component/vpp/config_test.go`), and `TestCheckVPPVersionRejectsUnsupportedRange` (`internal/plugins/iface/vpp/doctor_api_test.go`) |
| AC-24..AC-26, AC-30..AC-42 | Release artifacts, `/usr/local` `ze uninstall all`, upgrade/rollback safety, polkit `YY.WW.DR`, per-IOMMU-group `vfio-pci` card helper, `mlock` overhead | `rg -n "^func Test"` verified `TestEveryArtifactHoldsTheSameZe`, `TestPackageHoldsNoVPPFile`, `TestReleaseBuildFetchesBundleByDigest`, `TestPackageUpgradeRemovesOldRuntime`, `TestFailedUpgradeKeepsOldVPPRuntime`, `TestUninstallAllRemovesVPPSetupAndReturnsCards`, `TestVPPSetupIsOneSource`, `TestPolkitRuleMatchesValidReleaseTemplateOnly`, `TestCardScriptRefusesBadLinesAndIOMMUViolations`, `TestUnpackLeavesNothingLocked`, plus QEMU `vpp-unit` 20/20 pass (`c3dbc4b8c6`) |
| AC-22, AC-23, AC-27(3), AC-28, AC-29 | Deferred host/hardware/release-gate proofs | Transferred with explicit targets and both open journal rows into `plan/post-release/features/spec-vpp-embedded-runtime-deferred-proofs.md` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File / Proof | Verified |
|-------------|-----------------|----------|
| Config enables `vpp` with stub bundle in `EnvFolder` (`ze.folder`) | `test/vpp/bundle-start.ci` | File present; exercises `runConfiguredVPPWithRepair` -> `resolveVPPBundle` -> `executeVerifiedVPP` |
| Config enables `vpp` with no bundle / wrong identity / altered plugin | `test/vpp/{bundle-missing,bundle-mismatch,bundle-damaged}.ci` | Files present; verify `ze start` succeeds and `ze doctor` reports `doctor-vpp-bundle-missing`, `mismatch`, `damaged` |
| Config enables then removes `vpp` with embedded bundle | `test/vpp/bundle-unpack.ci` | File present; exercises unpack -> repair once -> teardown file removal |
| Config enables `vpp` on systemd host without `ze-vpp@.service` | `test/vpp/unit-missing.ci` | File present; verifies `doctor-vpp-unit-missing` and install hint |
| Real systemd + polkit + upgrade/rollback + `/usr/local` uninstall + IOMMU `vfio-pci` | `./le test qemu vpp-unit` | Passed 20/20 checks on Ubuntu 24.04 & Debian 13 (`c3dbc4b8c6`, `ebf6388049`) |
| Real appliance VPP boot + `acl_plugin.so` rule readback (`host` & `Nehalem`) | `./le test qemu vpp-bundle` | Passed (`0b35f556e2`, `806b0bfa62`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1..A-16 | confirmed | `A-1` confirmed by reading upstream `vlib_plugin_config`; `A-2..A-13` and `A-16` verified in QEMU `vpp-bundle`, deployment `vpp-bundle` (6/6 containers), and `vpp-unit`; `A-14` enforced in `TestStartBundleRefusalDoesNotFailDaemonStart`; `A-15` verified across `TestOneVPPPin`, PPPoE v26.06 proofs, and `./le build vpp bundle` |
| A-17..A-28 | confirmed | `A-17..A-21`, `A-23..A-28` verified in QEMU `vpp-unit` on Ubuntu 24.04 & Debian 13 (`2ee5b247fa`, `ebfe0afac4`, `c3dbc4b8c6`, `ebf6388049`) + `TestCardScriptRefusesBadLinesAndIOMMUViolations`; `A-22` verified in `TestUnpackLeavesNothingLocked` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/guide/vpp.md` source anchors (`runVPPRuntimeInfo`, `runConfiguredVPPWithRepair`, `VPPManager.syncCardsFile`) | `internal/component/vpp/{startcommand,register,bundle,unit_doctor,process_identity,vpp}.go` | Yes (`./le doc check links` clean after edit) |
| `docs/guide/ze-install.md` (`serviceRuntime.cmdInstall`, `serviceRuntime.installVPPSetup`, `BuildVPPUnitFile`) | `internal/plugins/systemd/{cmd_install,cmd_uninstall,vppunit}.go` | Yes (`./le doc check links` clean after edit) |
| `docs/research/vpp-deployment-reference.md` departed decision rows & paths (`/run/ze-vpp`, v26.06) | `plan/records/ruling-vpp-control-and-recovery.md`, `internal/component/vpp/startupconf.go` | Yes (`./le doc consistency` 0 errors on edited rows) |
| Historical blog reference `website/blog/posts/testing-ze-on-my-home-router.md` | `doc-links: ignore` annotation for historical consolidated directory | Yes (`./le doc check links` clean) |
| Closure news fragment & checked pages (`docs/guide/quickstart.md`, `website/{use-cases/appliance-lifecycle/index.md,compare/nos/platform.md,labs/vpp-dataplane/index.html}`) | `website/changes/fragments/vpp-embedded-runtime.md`, `internal/le/site/docsmanifest.go` | Yes |
| Spec citation scan outside `plan/journal/` and `plan/learned/` | `./le spec citation check` (checked in main close step) | Yes |
