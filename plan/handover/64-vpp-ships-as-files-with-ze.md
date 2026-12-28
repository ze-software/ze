> **Status (2026-12-28):** Historical handover — superseded by `plan/records/ruling-vpp-control-and-recovery.md` and completed with the closure of `spec-vpp-embedded-runtime` (`spec-vpp-embedded-runtime-deferred-proofs.md` owns only the remaining deferred live proofs).

# Handover: VPP ships as files with Ze (design reopened 2026-11-28)

**Update (2026-12-03):** The first-release split is done: `plan/release/delivery/spec-release-build.md` is approved and `ready` (`c0774410b8`) with release build wiring landed (`efda30d83d`), and `spec-vpp-embedded-runtime` (closed) owned the VPP artifact pieces (`493add97bf`, `e4c469b81c`). Only the post-release design judgment and approval remained at that date.

## VPP is post-release (owner ruling, 2026-11-28)

Later the same day Thomas ruled (voice-transcribed): "VPP is for post-release", then "yes we do not have the time to complete VPP before the release" (`ai/META-DECISIONS.md`, Goal and scope). No first-release artifact (tarball, DEB, RPM, appliance image) requires or carries Ze's VPP. The decisions below split as follows.

| Stays release work, in `plan/release/delivery/spec-release-build.md` | Post-release, in `spec-vpp-embedded-runtime` (closed) |
|-----------------------------------------------------------------------|-------------------------------------------------------------------------------|
| Decisions 7, 9 and 10: the `/usr/local` versioned install, the launcher, kept versions, the listing and the removal of one version | Decisions 1 to 3 and 8: Ze manages its own VPP, the bundle in the image's file system, VPP in the folder of `ze` |
| C-2, L-3 and N-2: the real `ze` inside the version directory, a launcher script at the bin path, one layout for packages and `/usr/local` | C-1: Ze starts only its own VPP |
| C-3: a self-update installs a whole version directory | C-4 and N-7: the port of every Ze patch to VPP v26.06, and the bindings generated from it |
| L-1, L-2, L-4 to L-7 and N-1: latest version unless the variable names another, the unit runs the launcher, the removal refusals, the complete removal, the grammar's spelling, nFPM with Debian Policy | C-5: every appliance image carries the VPP bundle, and the size check of the image root |
| N-3 to N-6 and the scope of N-3: Ze runs as the `ze` user, the release form `YY.MM.DD[.N]`, no install.sh with a tarball at final paths, root runs the latest | N-8: PPPoE on VPP stays post-release, with the port |
| Decisions 5 and 6: one DEB and one RPM, carrying `ze` alone in the first release | The VPP half of decisions 4 to 6: the VPP files in the Ze folder and in the one package, with the LGPL source archives and the digest-pinned bundle input of the release build |

Of the amendments that "Remaining work" item 3 lists, those of the two release specs are made: they now state the VPP part as post-release and owned by `spec-vpp-embedded-runtime`. That spec still names `spec-release-build` as the owner of package placement and owes the matching amendment.

Written from the Mac session that reopened `spec-vpp-embedded-runtime` (closed).
The owner ordered the work moved to this server's main checkout. The three edited
files were applied here by patch, byte-identical to the Mac copies, uncommitted.

## State of the tree

| File | State |
|------|-------|
| `spec-vpp-embedded-runtime` (closed) | Rewritten whole for the files-in-a-Ze-folder design. Status `design`. `./le spec design check` printed only "no judge has judged this design" on the Mac |
| `docs/research/vpp-deployment-reference.md` | One row appended to `## Design decisions`, dated 2026-11-28. The owner has not yet been shown its wording |
| `docs/guide/vpp.md` | Sidecar bullet removed; new subsection "Where the VPP program comes from" |

Nothing is committed. No spec is claimed. The file name of the spec stays, about ten specs cite it.

## Owner decisions of 2026-11-28 (voice-transcribed, read for meaning)

1. "on the appliance we should manage the VPP binary. Can we generate it and add it to the file system ?"
2. "So we should always install our VPP with the software."
3. "VPP bundle placed in the image's file system"
4. "for linux it should be installed in a ze folder for binaries following the LSB"
5. "ok for having a .deb for installation too follow the usal debian packaging method in repos"
6. "One package" and "you can do rpm too"
7. "install following the FSB on a linux FS (probably /usr/local/) and then add a script in /usr/local/bin so we can have multiple version installed and change based on a env variable"
8. "same for vpp install it in the same folder as ze and make sure ze will scan that folder"
9. "old version are kept the ze script providing an uninstall option a bit like we do with ./le"
10. Approved ("lgtm") as an operator-facing shape: `ze version list` shows installed versions and the selected one; `ze version uninstall 26.11.2` removes that version's directory, ze and VPP together.
11. "we want to do this work in the main tree on the claude linux server"

Decisions 7, 9 and 10 (the /usr/local versioned install, the launcher, kept versions, list and uninstall) are NOT recorded in any page or spec yet.

## Open questions for the owner, one at a time, each with an example

| Id | Question | Recommendation |
|----|----------|----------------|
| C-1 | Is a VPP at /usr/bin/vpp ever started when Ze finds none in its folder? Asked on 2026-11-28, not yet answered | No: the 2026-11-19 fallback is withdrawn, VPP stays down, doctor gives the fix |
| C-2 | Where is the Ze folder? Debian Policy forbids subdirectories in /usr/bin, so "the same folder as ze" cannot be literal on a package install | ze stays at <prefix>/bin/ze, folder <prefix>/lib/ze |
| C-3 | What does an in-place self-updated Ze do about VPP until version directories replace that updater? | Nothing new: the start check refuses the old bundle |
| C-4 | Which VPP is ours? Ze holds two patched VPPs: v25.10 with the PPPoE series (`third_party/vpp-patches/`) and v26.06 with the IPsec patch (`third_party/vpp-patches-v26.06/`). No one build carries both | v26.06 for the first release |
| C-5 | Does every image, test images included, carry VPP? | Yes, cached like the kernel |
| L-1 | Which version runs when the variable is unset | A current link that install, update and rollback move |
| L-2 | What the unit from `ze install systemd` executes | The launcher |
| L-3 | Whether a DEB or RPM install uses the launcher | No, ze runs directly |
| L-4 | Uninstalling the running or selected version | Refuse, with the command that works |
| L-5 | Uninstalling the last version | Remove the launcher too |
| L-6 | Command spelling: `version` is already a root handler, and `ai/rules/cli.md` wants a keyword before a value and `list` for enumeration. Read the rule whole before putting a respelling to him | - |
| L-7 | Whether "usual Debian method" means debhelper in place of nFPM, which `spec-release-build.md` uses | - |

## Conflicts found with what the owner was told

- "In repos": `spec-release-build.md` says no APT or DNF repository in that spec; repositories are post-release. The first release ships a downloaded .deb.
- The package-managed update backend that refuses self-update does not exist in code, only in the two release specs.
- A natively built C bundle can enter the release build only as a digest-pinned cached input: `spec-release-build.md` requires byte-identical artifacts from a macOS host and Linux CI.
- With one directory per version under /usr/local the bundle path varies, and an ELF file cannot name its loader by a relative path, so the bundled loader is run directly with a library directory.

## Verified at the producer

- `internal/component/vpp/register.go` `runConfiguredVPP` passes the constants `defaultVPPBinary` and `defaultConfDir`; `vpp.go` `runOnce` runs that path with `-c`.
- gokrazy packer (vendored, used in process through `internal/appliance/gok_execute.go`): `extraFilesArchiveCandidates` tries P_<GOARCH>.tar.zst, P_<GOARCH>.tar, P.tar.zst, P.tar, then directory P. An archive keeps modes and symlinks. A directory keeps exec bits and FOLLOWS symlinks. An empty regular file or a hard link in an archive becomes an empty directory. A destination under `perm` is refused.
- Partition table: boot 100 MB, two roots of 500 MB each, /perm after. No size check when the root is written. Current root use not measured.
- gokrazy puts ze at /user/ze, so the bundle cannot be assumed beside it: the design tells the appliance its Ze folder through the `Environment` list of `gokrazy/ze/config.json`.
- `internal/appliance/instance/kernelpkg.go` `addLinuxNotice` rewrites only `ExtraFileContents`; placing a directory or archive is new wiring.
- `selfupdate.go` `resolveTarget` uses os.Executable then EvalSymlinks; `stageBinary` renames one file.
- `internal/plugins/local/native.go` `packageOwnership` finds the install marker only when the binary's directory is named bin: a hazard if the binary moves.

## Not verified

- What the plugin server does with a failed managed start (the spec's assumption A-14). Trace it before trusting AC-4 and AC-5.
- How extra-file roots merge into the image root (A-5), and whether gokrazy reacts to extra files under /user or /usr/lib/ze (A-13).
- The Debian Policy section numbers written in the spec come from the rendered page: check them. The LSB text was not read.
- The `./le` script was only grepped; its mapping to the ze launcher is not done.

## Remaining work

1. Show the owner the decision row wording, then an independent `ze-design-judge` run, then his approval from his terminal.
2. The /usr/local versioned-install design (launcher, version variable, list, uninstall, self-update installing a version directory), homed in `plan/release/delivery/spec-release-build.md`. Read first: the `le` script, `docs/contributing/running-commands.md`, `ai/rules/cli.md`, `ai/patterns/cli-command.md`, the `version` root handler in `cmd/ze/ze_core_dispatch.go`, `selfupdate.go`, `docs/architecture/appliance/self-update.md`, `plan/release/fixes/spec-selfupdate-manifest-authenticity.md`.
3. Amendments owed and not made: `spec-release-build.md` AC-14, its Artifacts row and A-1; `spec-release-distribution.md` payload rule and AC-10, plus the LGPL source archive; `spec-vpp-failure-lifecycle.md` R-2, its "Embedded runtime start" row and its `ze.vpp.binary` notes; `spec-pppoe-vpp-dataplane.md` per C-4.
4. Seven specs quote the 2026-11-23 decision row and owe a verdict on the new row at their next edit: `spec-config-bound-authority`, `spec-bgp-netns`, `spec-vpp-reply-deadline-iface-fib-static`, `spec-fault-investigation-0-umbrella`, `spec-lifecycle-invariants`, `spec-vpp-interface-in-use`, `spec-vpp-failure-lifecycle`.
5. Package size before and after is an estimate (120 MB development ze, about 63 MB bundle without DPDK): the first phase measures it.
6. `plan/release/roadmap.md` still carries the old release reason: regenerate it with the roadmap tool.

## Owed commands

- `./le doc check all`: anchors and links after the two docs edits.
- `./le doc consistency`: the new design-decisions row is well formed.
- `./le spec design check` on `spec-vpp-embedded-runtime` (closed): expected only the missing-judge line at that date.

## New choices found on the server

Written by the server session on 2026-11-28, from the install and update code read at the producers. Each is for Thomas, one at a time. N-1 and N-2 amend recommendations this handover gave; N-3 to N-5 are new.

| Id | Question, with an example | Choices | Recommendation |
|----|---------------------------|---------|----------------|
| N-1 (amends L-1) | How is the selected version recorded? The handover recommended a `current` link. The install code refuses every symbolic link on the path of a binary it installs or puts in a systemd unit (`nativePath` in `internal/plugins/local/native.go`, `trustedExecutable` in `internal/plugins/systemd/native_trust.go`). Example: `/usr/local/lib/ze/current -> 2026.11.28` would be refused by `ze install systemd` | (a) a root-owned text file, `/usr/local/lib/ze/selected`, holding one version name, which the launcher reads when the variable is unset. (b) a link, and the trust check learns to accept that one link | (a): no link anywhere, so the trust rule stays as written, and it matches his C-2 answer ("a script, not a symlink") |
| N-2 (amends C-2, L-3) | Does a package install use the same layout as `/usr/local`, with one version directory? Example (a): the DEB installs `/usr/bin/ze` (the launcher), `/usr/lib/ze/2026.11.28/ze` and `/usr/lib/ze/2026.11.28/vpp/`; an upgrade replaces that directory with the next one. Example (b): the DEB installs `/usr/lib/ze/ze` and `/usr/lib/ze/vpp/` with no version directory, and its launcher is a second, simpler script | (a) one layout and one launcher everywhere; on a package install `ze version list` shows the one version, and uninstall is refused with the package manager's command. (b) two layouts and two launchers | (a): one shape, one launcher, one rule for finding the folder (the directory the running `ze` sits in) |
| N-3 | How does a self-update install a version directory when Ze runs as its systemd service? The unit Ze writes runs as user `ze` with `ProtectSystem=true`, so the service cannot write under `/usr/local`. Today's in-place self-update has the same limit: under that unit it answers "self-update not supported on read-only filesystem" (`stageBinary`, `internal/component/config/system/selfupdate.go`; `buildUnitFile`, `internal/plugins/systemd/unit.go`). Example: `system update-check { auto-apply true; }` on a host installed with install.sh and run by systemd | (a) the daemon checks, downloads and verifies the release into its own data directory and reports it ready; root installs it with one command (`ze version install`, run by the operator or by install.sh), which unpacks the version directory and selects it. (b) the same, plus a root-owned systemd unit that `ze install systemd` writes and the daemon triggers, so auto-apply needs no operator. (c) version directories live where user `ze` can write, which breaks the rule that every executable Ze runs is root-owned | (a) for the first release, (b) after it: (b) adds a root helper that takes a file from an unprivileged process, which needs its own security design |
| N-4 | What names a version directory? The examples given to Thomas used `26.11.2`. That is not a release string Ze accepts: today's stamp is `26.11.02` (`IsValidRelease`, `internal/core/version/version.go`) and `spec-release-build.md` (ready) moves releases to `2026.11.28` with `2026.11.28.1` for a same-day rebuild. Two development builds of one day carry the same stamp | (a) the directory is named by the release string of the `ze` in it, in the form `spec-release-build` defines, and only a release build can be installed as a version; a development build is refused with the reason. (b) development builds are installable too, under their stamp plus the commit | (a) |
| N-5 | The tarball. `spec-release-build` AC-13 says it holds exactly `ze`, `LICENSE` and `README.md` under `ze_<T>_<os>_<arch>/`; `spec-release-distribution` says `ze-<id>-linux-<goarch>/` with `ze` and `LICENSE` only. With VPP shipped as files the Linux tarball must also hold the VPP folder, and the two specs disagree on the rest | (a) one layout, written in `spec-release-build`: the tarball's top folder is a version directory as it will sit on disk (`ze`, `vpp/`, licences), so install.sh and `ze version install` unpack it as is; `spec-release-distribution` is corrected to cite it. (b) keep a flat tarball and have the installer build the directory | (a) |
| N-6 | May root run a version that user `ze` installed? It follows from the N-3 answer (the `ze` user installs a version directory) and "latest wins". Example: the daemon, running as `ze`, self-updates to `2026.12.03` under `/usr/local/lib/ze/`; an administrator then types `sudo ze show version`, and the root-owned launcher runs the newest directory, which root did not write. A compromised daemon would so choose the program root runs: an escalation from user `ze` to root, beyond the consequence he was told (a compromised daemon replaces the programs it runs itself). Plain Linux installs only; the appliance is immutable | (a) the launcher, when run by root, runs only a version root owns, and otherwise refuses with the command that makes root install it. (b) root runs whatever is latest, and the risk is accepted and stated in the guide | (a) |
| N-7 | Does "use that version everywhere" (C-4) include the GoVPP bindings every VPP backend links? They are vendored from upstream GoVPP v0.13.0, generated by upstream from VPP 25.10 (`vendor/go.fd.io/govpp/binapi`, 32 packages, headers "VPP: 25.10-release"). Ze's own generated bindings (PPPoE, feature, memclnt) are regenerated in any case | (a) regenerate them from Ze's v26.06 into the tree, so no binding is generated from another version. (b) keep upstream's, and rely on the message check Ze runs against the live VPP at connect | No recommendation yet: the VPP spec agent is reading which messages differ |
| N-8 | Does accepting PPPoE on VPP as a feature move into the first release with the port? The port (patches, pin, bindings, proofs re-run) must, because the one bundle carries every patch. `spec-pppoe-vpp-dataplane.md` is post-release and in progress | (a) only the port moves; PPPoE on VPP stays a post-release feature and is not announced. (b) the feature's acceptance moves too | (a) |

Facts behind these, for whoever presents them:

- Moving `ze` out of a `bin` directory (C-2) changes four things in code, all in this work: the config and data directory rule (`classifyBinary` in `internal/core/paths/paths.go` knows only `bin` and `sbin`, so a `ze` in the Ze folder would find no config directory), the package marker lookup (`packageOwnership` skips a binary whose directory is not named `bin`), the systemd unit (`ze install systemd` writes the resolved real binary into `ExecStart`, which would bypass the launcher), and bare `ze install`, which copies the binary to `<prefix>/bin/ze` and would overwrite the launcher.
- `ze install` and `ze uninstall` already exist (`internal/plugins/local`): they install the running binary under `/usr/local` by default and remove it. The versioned install extends that plugin; it is not a new mechanism beside it.
- The launcher must start the real `ze` with an absolute path whose last element is `ze`: the binary picks its personality from that name, starts its plugins from it, and re-executes it on restart.
- `ze version` today ignores every word after it and exits 0, so `ze version list` already "works" and prints the version line.
- The write hook for a spec edit takes about 26 seconds under load on this server, against its 30-second limit, and timed out twice. Hook defect, reported to Thomas in the server pane.


## Decisions Thomas made with the Mac session, 2026-11-28 (second round)

Written by the Mac session after the server session hit the weekly usage limit, so that the
answers relayed into its pane survive it. His words are voice-transcribed; read them for meaning.
These supersede the "Open questions" table above and answer N-1 to N-5.

| Id | Decision | His words |
|----|----------|-----------|
| C-1 | Ze only ever starts its own VPP. The 2026-11-19 fallback to an operator-installed /usr/bin/vpp is withdrawn | "No, the only start is on VPP." |
| C-2, L-3 | The real ze lives inside the Ze folder with its VPP beside it, and the entry in the bin directory is a launcher script, never a symbolic link. One shape for packages and /usr/local | "Neither, like B, but the /usr/bin/ze is a script, not a symlink." |
| C-3 | Not asked: a self-update installs a new version directory (ze plus its VPP) | - |
| C-4 | Every Ze patch is ported to VPP v26.06, and v26.06 is the one VPP used everywhere: bundle, labs, generated bindings, vendored reference, docs | "Oh, we should port all our patches to version 26 and use that version everywhere. C" |
| C-5 | Every appliance image carries the VPP bundle, with no field to leave it out. The design adds a size check of the image root | "A" |
| L-1, N-1 | No marker, neither file nor link. The launcher runs the latest installed version by version order, unless the environment variable names another installed version; a value naming no installed version is refused with the list. This replaced his first answer (a current marker) | "It should be the latest one, unless an environment value is set in the shell running it setting another version in the list of valid options." |
| L-2 | The unit written by ze install systemd runs the launcher. A running daemon keeps its version until restarted | "A" |
| L-4 | Uninstall refuses only a version a running daemon is using, and names the commands that work. Rollback is: stop the service, uninstall the bad latest release, start. This replaced his first answer (refuse the selected version too) | "A" |
| L-5 | One explicit command removes a /usr/local Ze completely: every version directory, the launcher and the service unit. It refuses while the service runs and leaves /etc/ze alone. Package installs are removed by apt or rpm | "a" |
| L-6 | The version commands take the grammar's spelling (ai/rules/cli.md), not "ze version list / uninstall". Approved behaviour stands: list shows installed versions and which one runs; removal takes one version and removes its whole directory. Owed to him before building: the final spellings | "a" |
| L-7 | nFPM stays. The package follows Debian Policy. The APT and DNF repository stays after the first release | "a" |
| N-2 | A package install uses the same layout: launcher in /usr/bin, /usr/lib/ze/<release>/ze and /usr/lib/ze/<release>/vpp/. Listing shows the one version; uninstall is refused with the apt or dnf command | "a" |
| N-3 | Ze does not require root. It runs as the ze user with the capabilities its programs need, and that user can install a version directory, so auto-apply works unattended. This departs from the root-owned rule in nativePath and trustedExecutable. Mac session's reading, to be shown to him, not yet confirmed: owner is root or the service user only, no group or world write | "C We do not require root users to run Ze. It could be run as a Ze user, provided the capability required to run the programs is available." |
| Scope of N-3 | All of the version-directory, launcher and self-update design is for plain Linux. The appliance is immutable: one version in the read-only image, no launcher, updated only by replacing the image | "The automatic update should only be for Linux, for the appliance it should be immutable infrastructure." |
| N-4, version form | Release form YY.MM.DD with a dot-separated same-day counter .N from 1 (never .0), zero-padded month and day, numeric comparison part by part, a missing counter counting as zero. This REVERSES the four-digit ruling of 2026-09-28 in spec-release-build.md. Version directories are named by it; a development build is refused as a version. dpkg --compare-versions on this server confirmed the order, and that X and X.0 differ | "I thought we had settled on a Calver but adding effectively the day counter", "We want only two characters for the year." |
| Go modules | Go's module version rules are no constraint on the product version | "Ze is not a library, it does not matter." |
| N-5 | No install.sh. The Linux tarball stays, with member paths that are the final locations, so extracting at the root puts every file in place. The ze launcher script carries the install and uninstall functions itself, as ./le does. This REVERSES install.sh as an approved artifact | "I don't think we need an install.sh; we just need a tar with absolute path for installation, and people can get directly files in the right location.", "I don't want an install.sh , That way we have a script for ze so that can be built inside of it." |

Asked the first of the remaining questions (Q-1) on 2026-11-28, Thomas answered (voice-transcribed) "I told you what I wanted to do so stop asking me stupid questions", so the remaining choices (the Q choices of `spec-release-build.md`, and N-6 to N-8) were taken on the design's recommendation, and N-6 then moved to (b), root runs the latest like every caller, to agree with his 2026-11-28 rows on `docs/architecture/cli/plugin-modes.md`.

Not his, do not record as decisions: the Mac session's suggestions for where install.sh's other jobs go
(signature and hash verification, creating the ze user). He objected to them as things he never asked
for. Put any such gap to him as a question with an example.

Still owed to him: the exact wording of every new design-decision row, the final command spellings,
an independent design judge run, then his approval from his own terminal. No product code before that.
The design gate stands: asked whether he also waived it, he answered "No, let's go for the design."
The two-machine rule (ai/owner/machines.md) is set aside for this work: "We do not have a system yet for remote development setup."
