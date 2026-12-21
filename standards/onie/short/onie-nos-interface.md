# ONIE Network Operating System Interface

## Meta

| Field | Value |
|-------|-------|
| Spec | ONIE design specification: the NOS interface pages for x86 |
| Title | Network Operating System Interface |
| Author | The ONIE project; the pages' copyright lines name Curt Brune, Pete Bratach and david_yang, among others |
| Date | 2026-08-19, the date of the captured commit; the pages' copyright lines run from 2013 to 2018 |
| Status | Project documentation of ONIE, an Open Compute Project project; not an IETF or industry standard |
| Licence | GPL-2.0, from the `SPDX-License-Identifier: GPL-2.0` line each page carries. The licence text is `standards/onie/full/onie-nos-interface.COPYING`, ONIE's `COPYING` file at commit `ac03c31f5ffd93d1a9f213dda8e962dff42b8355`, because the captured branch holds no licence file |
| Authoritative URL | https://opencomputeproject.github.io/onie/design-spec/nos_interface.html |
| Source repository | https://github.com/opencomputeproject/onie, branch `docs`, whose README publishes the site with `make publish`. At `master`, commit `ac03c31f5ffd`, `docs/design-spec/x86_nos_interface.rst` answered 404 on 2026-11-29. The published `nos_interface.html`, `x86_nos_interface.html` and `x86_uefi.html` answered on 2026-11-29 and carry the sentences the rows quote <!-- doc-links: ignore (a path in ONIE's own source repository, not in this one) --> |
| Source revision | 981f952478ef61553be7299afec35e9cb4710eff |
| Source capture | `cat docs/design-spec/nos_interface.rst docs/design-spec/x86_nos_interface.rst docs/design-spec/x86_boot_loader.rst docs/design-spec/x86_uefi.rst docs/design-spec/discovery.rst docs/cli/index.rst` at the root of a checkout of that revision: the six files joined as they are, nothing added and nothing changed. The summary declares no `Source sections` row, so the text is read as one section, and the prose lines `x86_uefi.rst` opens at column 0 with a dotted number ("2.4 (errata B).", "3.2 of the UEFI specification.", "12.3 of the UEFI specification ...") are not read as RFC section headings |
| Enrolment | enrolled |
| Enrolment reason | ONIE's NOS interface is the contract a NOS installer and a NOS obey on an ONIE switch, and Ze's ONIE installer is to be one. The walk of 2026-11-29 classified all 32 normative sites of the six pages: the rows hold the obligations that bind a NOS installer or a running NOS, the two roles Ze fills, and what ONIE gives the installer that Ze's installer consumes; each site that binds ONIE, its image, a diagnostics installer, a hardware vendor or an operator in a way Ze's installer neither obeys nor consumes is excluded with that role named. The pages write their keywords in lowercase and state much of the interface with none: x-6 and x-10 to x-14 are such statements, declared unsourced in the walk, and x-4 and x-5 take their MUST from "the guidelines by which ONIE and the NOS must abide". No ONIE installer code exists, so every gated row is a gap owed by `plan/post-release/features/spec-onie-3-installer.md` |
| Implementation | ze |
| Implementation reason | Ze's own Go is to implement the NOS side of this interface: the ONIE installer of `plan/post-release/features/spec-onie-3-installer.md` is a static Go program, and none of it exists yet |
| Support | drafts |
| Support area | ONIE's interface to a NOS installer (ONIE installer) |
| Use cases | - |
| Optional use cases | - |

**Purpose:** ONIE (the Open Network Install Environment) is the small Linux
system a whitebox switch ships with. It finds a NOS installer, runs it, and
stays on the disk so the NOS can return to it to reinstall, uninstall, update
ONIE or rescue the switch. These pages state what ONIE gives a NOS installer
and what the NOS installer and the installed NOS must do in return.

**Scope:** x86 only, under legacy BIOS and under UEFI. The U-Boot pages
(`uboot_nos_interface.rst` and the others) are not captured: the switches Ze
targets are amd64 (`docs/architecture/appliance/onie-installer.md`, "Design
decisions"). The UEFI firmware's own variables and boot behaviour are the UEFI
specification's, not ONIE's, and are not this summary's.

## The captured pages

`standards/onie/full/onie-nos-interface.txt` is the six pages below, joined in this order.
Each keeps its own copyright lines and its SPDX line.

| Order | File at the source revision | What it holds |
|-------|-----------------------------|---------------|
| 1 | `docs/design-spec/nos_interface.rst` | The NOS interface: the installer's duties, reinstall, uninstall, rescue, update and embed <!-- doc-links: ignore (a path in ONIE's own source repository, not in this one) --> |
| 2 | `docs/design-spec/x86_nos_interface.rst` | The x86 mechanics: `onie-boot-mode`, the GRUB environment in ONIE-BOOT, the diagnostics partition <!-- doc-links: ignore (a path in ONIE's own source repository, not in this one) --> |
| 3 | `docs/design-spec/x86_boot_loader.rst` | Legacy BIOS: the disk layout, who owns the MBR and ONIE-BOOT, chainloading ONIE <!-- doc-links: ignore (a path in ONIE's own source repository, not in this one) --> |
| 4 | `docs/design-spec/x86_uefi.rst` | UEFI: the ESP, ONIE-BOOT, the NOS installer's steps, `BootNext`, the diagnostics partition <!-- doc-links: ignore (a path in ONIE's own source repository, not in this one) --> |
| 5 | `docs/design-spec/discovery.rst` | Installer discovery and the environment ONIE runs an installer in <!-- doc-links: ignore (a path in ONIE's own source repository, not in this one) --> |
| 6 | `docs/cli/index.rst` | ONIE's commands: `onie-nos-install`, `onie-nos-mode`, `onie-boot-mode` <!-- doc-links: ignore (a path in ONIE's own source repository, not in this one) --> |

## Who implements it

`ze`. The NOS side of the interface (the NOS installer that runs under ONIE,
and the installed NOS that hands the switch back) is Ze's Go, planned in
`plan/post-release/features/spec-onie-3-installer.md`. ONIE implements the
other side: discovery, the execution environment, `onie-boot-mode`,
`onie-nos-mode`, the uninstall.

The checklist holds two kinds of row: what binds the NOS installer or the
installed NOS, and what ONIE gives the installer that Ze's installer consumes
(the execution environment and `onie_exec_url`, the invocation by
`onie-nos-install`, the GRUB environment and its `onie_mode`, the platform
name). Each site that binds ONIE, its image or another party in a way Ze's
installer neither obeys nor consumes is excluded, with that role named.

## Roles

| Role | What the pages oblige it to do | Ze fills it |
|------|--------------------------------|-------------|
| NOS installer | update the boot environment so the NOS boots next; leave ONIE-BOOT and every diagnostics partition alone; install its own boot loader; under UEFI install its loader under `EFI/<OS>/` of the ESP and create its own `Boot####` entry | yes, the ONIE installer |
| NOS (installed) | launch ONIE in a chosen mode; never remove or modify a diagnostics partition | yes, the installed appliance |
| ONIE | discover and run installers, export the installer environment, keep diagnostics partitions through an uninstall, provide the GRUB chainload helper | no |
| Diagnostics (HDOS) installer | name, flag and label its `-DIAG` partition; give its GRUB an ONIE entry | no, a hardware vendor's |
| Operator | type `onie-nos-install`, run the DHCP server ONIE's discovery reads | no |

## Disk layout

### Legacy BIOS, after a NOS installer ran (`x86_boot_loader.rst`)

```
  +========================+
  |                        |
  |  Sector LBA 0 aka MBR  |  <-- 1st stage boot loader in LBA-0.  Installed by CentOS
  |                        |      during grub-install.  Loads additional code from
  |  1st stage boot loader |      /dev/sda1 and configuration from /dev/sda3.
  |                        |
  +========================+
  |                        |
  |  /dev/sda1 GRUB        |  <-- Additional data stored and used by GRUB for GPT disk
  |                        |      labels.  Installed by CentOS during grub-install.
  |  BIOS GRUB             |      MSDOS partition type does not have this.
  |                        |
  +========================+
  |                        |
  |  /dev/sda2 ONIE-BOOT   |  <-- ONIE partition.  Untouched by the CentOS installer.
  |                        |
  |  ONIE Installs GRUB    |
  |                        |
  +========================+
  |                        |
  |                        |
  /  /dev/sda3 CentOS      /  <-- CentOS partition.  Installed by CentOS.  Contains
  |                        |      kernel, initramfs and GRUB configuration.
  |                        |
  +========================+
```

The page's rule for this layout: "The philosophy here is that the installed
NOS **owns** the ``/dev/sda`` MBR for installing the GRUB 1st stage loader.
ONIE **owns** everything in ``/dev/sda2``." The GRUB-BOOT partition,
`/dev/sda1`, keeps its place, and the NOS's own `grub-install` rewrites what
it holds. The page names the disk label choice: "The ``onie-sysinfo -t``
command reports the disk label used by the running machine.  An NOS
installer can use this command to determine how to partition the disk for
itself."

### UEFI, after a NOS installer ran (`x86_uefi.rst`)

```
  +========================+
  |                        |
  |  /dev/sda1 ESP         |  <-- EFI System Partition
  |                        |
  +========================+
  |                        |
  |  /dev/sda2 ONIE-BOOT   |  <-- ONIE partition.  Installed by ONIE.  Contains
  |                        |      kernel and initramfs.
  +========================+
  |                        |
  |                        |
  /  /dev/sda3 CentOS      /  <-- CentOS partition.  Installed by CentOS.  Contains
  |                        |      kernel, initramfs and GRUB configuration.
  |                        |
  +========================+
```

The page lists the NOS installer's steps under UEFI, without a keyword:

1. "Creates partitions(s) and file systems to contain the NOS runtime files."
2. "Installs the NOS files (kernels, initramfs, etc) into its partition(s)."
3. "Installs a UEFI boot loader program into ``/boot/efi/EFI/<NOS>/<NOS loader image>``"
4. "Creates a new UEFI ``Boot####`` entry for ``/boot/efi/EFI/<NOS>/<NOS loader image>``"
5. "Modifies the UEFI ``BootOrder`` variable to boot the NOS first."
6. "For GRUB based operating systems, create a `:ref:chainload_onie` for ONIE."

"GPT is the only partition type supported by ONIE on UEFI."

## Constants

| Name | Value | Where the page states it |
|------|-------|--------------------------|
| ONIE-BOOT GPT type GUID | `7412F7D5-A156-4B13-81DC-867174929325` | `x86_boot_loader.rst`, `x86_uefi.rst` |
| ESP GPT type GUID | `C12A7328-F81F-11D2-BA4B-00A0C93EC93B` | `x86_uefi.rst` |
| ONIE-BOOT volume label | `ONIE-BOOT` | `x86_nos_interface.rst` |
| ONIE-BOOT mount point a NOS uses | `/mnt/onie-boot` | `x86_nos_interface.rst` |
| `onie-boot-mode` inside ONIE-BOOT | `onie/tools/bin/onie-boot-mode` | `x86_nos_interface.rst` |
| ONIE's UEFI loader | `EFI/onie/grubx64.efi` on the ESP | `x86_uefi.rst` |
| ESP mount point | `/boot/efi` | `x86_uefi.rst` |
| Diagnostics partition name and label | ends in `-DIAG` | `x86_nos_interface.rst`, `x86_uefi.rst` |
| Diagnostics partition GPT attribute | bit 0, `system partition` | `x86_nos_interface.rst`, `x86_uefi.rst` |
| ONIE modes `onie-boot-mode -o` sets | `install`, `rescue`, `uninstall`, `update`, `embed`, `diag`, `none` | `x86_nos_interface.rst` |

## The diagnostics partition

A partition is a diagnostics partition, the kind a NOS must never remove or
modify, when it meets the requirements its own installer must implement:

| Disk label | Requirements (`x86_nos_interface.rst`; `x86_uefi.rst` repeats the GPT ones) |
|------------|------------------------------------------------------------------------------|
| GPT | its GPT partition name is `<SOMETHING>-DIAG`; its GPT `system partition` attribute bit (bit 0) is set; its file system label is the same `<SOMETHING>-DIAG` |
| MSDOS | its file system label is `<SOMETHING>-DIAG` ("all we can do is use the file system label") |

The legacy BIOS page says of the GPT form that the suffix and the bit
announce "that the partitions are *precious* and should not be modified"; the
UEFI page says "must not be modified". Both pages then state the MUST NOT of
`ONIE-NOS-INTERFACE-x-2`.

## Installer execution environment (`discovery.rst`)

"Prior to execution, ONIE prepares an execution environment:" `chmod +x` on
the downloaded installer, the export of the variables below, and the run.

| Variable Name | Meaning |
|---------------|---------|
| onie_exec_url | Currently executing URL |
| onie_platform | CPU architecture, vendor and machine name |
| onie_vendor_id | 32-bit IANA Private Enterprise Number in decimal |
| onie_serial_num | Device serial number |
| onie_eth_addr | MAC address for Ethernet management port |

"In addition, any and all DHCP response options are exported, in the style of
BusyBox's ``udhcpc``." The page's sample names `onie_disco_dns`,
`onie_disco_domain`, `onie_disco_hostname`, `onie_disco_interface`,
`onie_disco_ip`, `onie_disco_router`, `onie_disco_serverid`,
`onie_disco_siaddr`, `onie_disco_subnet` and `onie_disco_vivso`.

The installer's arguments: `nos_interface.rst` says of `onie-nos-install`
"It takes one argument, a URL to a NOS installer", and `cli/index.rst` gives
its synopsis as ``onie-nos-install <image URL>``, for `http`, `ftp`, `tftp`
and a local file. None of the six captured pages states what arguments ONIE
passes to the installer it runs.

Discovery, which finds the installer when no operator types a URL, tries a
static `install_url`, local file systems, exact DHCPv4 URLs, partial DHCP
URLs, IPv4 and IPv6 neighbours and a TFTP waterfall, "repeatedly, forever,
until a successful image install occurs". "Even though an installer is
successfully found, the installer can fail, in which case ONIE moves on to
the next discovery method." The default installer file names run from
``onie-installer-<arch>-<vendor>_<machine>-r<machine_revision>`` down to
``onie-installer``, each also tried with `.bin` since ONIE 2017.08.

## Returning to ONIE

| Firmware | How the NOS reboots into ONIE in a chosen mode |
|----------|-----------------------------------------------|
| Legacy BIOS (`x86_nos_interface.rst`) | `grub-reboot ONIE`, then `/mnt/onie-boot/onie/tools/bin/onie-boot-mode -o <mode>`; the NOS's GRUB carries a menu entry named `ONIE` that chainloads `+1` from the partition labelled ONIE-BOOT |
| UEFI (`x86_uefi.rst`) | "To facilitate a one-time reboot into ONIE, a UEFI system sets the UEFI ``BootNext`` variable to the ``Boot####`` boot entry corresponding to ONIE." The mode is set with `onie-boot-mode`, "just as in the legacy BIOS case" |

"On x86 the NOS and ONIE communicate using GRUB environment variables stored
in the ``ONIE-BOOT`` partition." `onie-boot-mode` "is a thin wrapper around
the `grub-editenv <http://man.he.net/man1/grub-editenv>`_ command that sets
the ``onie_mode`` variable to the desired value."

`onie-nos-mode -s` sets the NOS mode, which "indicates that a NOS is
installed". With it set, "entering install mode is no longer sticky", and on
GRUB architectures "the default GRUB menu item now defaults to "rescue" mode,
instead of "install" mode."

## Pitfalls

- **The pages and ONIE's code differ on the installer's arguments.** The pages
  give `onie-nos-install` one argument. ONIE's code at `ac03c31f5ffd` passes
  every argument typed after the URL to the installer
  (`docs/architecture/appliance/onie-installer.md`, "Facts").
- **A `-DIAG` name alone is not the definition.** ONIE's uninstall keeps a
  `-DIAG` partition only when its attribute flags are exactly
  `0000000000000001` (`onie-installer.md`, "Facts"), so a partition named
  `-DIAG` without bit 0 is not one ONIE keeps; the NOS rule, `x-2`, protects
  the partitions that meet the requirements above.
- **Under BIOS the NOS's GRUB replaces ONIE's boot code in the MBR.** The page
  calls ONIE's factory copy "disposable". Returning to ONIE then rests on the
  NOS's own chainload entry, or on the NOS putting ONIE's boot code back.
- **The rule is to launch ONIE; `grub-reboot` and `BootNext` are the pages'
  means, not rows.** `x-7` binds the NOS to launch ONIE in each mode. Ze's
  planned return hands the boot path back instead (`onie-installer.md`,
  "Design decisions"): that is the design's answer to `x-7`, by another
  mechanism, and `x-7` stays a gap until it is built and tested.
- **No page states how much of ONIE-BOOT a NOS may write.** `x86_nos_interface.rst`
  names the GRUB environment as the channel, and `x86_boot_loader.rst` says
  ONIE owns everything in that partition.

## Compliance Checklist

- [ ] [ONIE-NOS-INTERFACE-x-1] [MUST] First, the installer **must** update the boot environment so that the NOS boots at the next reboot. (§x; nos_interface.rst, NOS Installer) {gap: no ONIE installer exists in Ze, so nothing Ze ships updates the boot environment of an ONIE switch; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [ONIE-NOS-INTERFACE-x-2] [MUST NOT] An ONIE compliant NOS must *not* remove or modify partitions that meet the above requirements. (§x; x86_nos_interface.rst, GPT Partition Table and MSDOS Partition Table; x86_uefi.rst, HDOS Disk Partitioning) {partial: tested "remove or modify partitions that meet the above requirements"; gap "An ONIE compliant NOS"; internal/core/gptdisk/place.go::Place removes and modifies no foreign entry and no foreign sector, and internal/install/disk/judge.go::oniePartitionRefusal refuses whole-image ISO/PXE installs over ONIE-BOOT and -DIAG partitions (and unreadable non-ext MSDOS partitions) under every reformat answer; no ONIE installer exists in Ze to place a run on a switch and make the NOS's other writes, which plan/post-release/features/spec-onie-3-installer.md owns}
- [ ] [ONIE-NOS-INTERFACE-x-3] [MUST] For legacy BIOS systems, the philosophy is that the NOS **owns** the boot loader and the NOS **must** install its own GRUB (or some other boot loader) itself. (§x; x86_boot_loader.rst, introduction) {gap: no ONIE installer exists in Ze, so Ze writes no boot loader on an ONIE switch; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [ONIE-NOS-INTERFACE-x-4] [MUST] ONIE **owns** everything in ``/dev/sda2``. As long as the NOS installer leaves ``/dev/sda2`` intact, we are good. (§x; x86_boot_loader.rst, Initial ONIE Install) {partial: tested "leaves ``/dev/sda2`` intact"; gap "the NOS installer"; internal/core/gptdisk/place.go::Place writes no entry and no sector of ONIE-BOOT, and internal/install/disk/judge.go::oniePartitionRefusal refuses whole-image ISO/PXE installs over ONIE-BOOT under every reformat answer; the installer's own writes on a switch are plan/post-release/features/spec-onie-3-installer.md's}
- [ ] [ONIE-NOS-INTERFACE-x-5] [MUST] The philosophy here is that the installed NOS creates whatever partitions it needs and installs its UEFI boot loader program into ``/boot/efi/EFI/<OS>/`` in the ESP. (§x; x86_uefi.rst, Initial ONIE Install) {gap: no ONIE installer exists in Ze, so Ze installs no UEFI boot loader on an ONIE switch; the planned installer adds Ze's partitions beside ONIE's and, under UEFI, mounts ONIE's ESP and writes Ze's loader, the systemd-boot the installer file carries, as \EFI\ze\systemd-bootx64.efi, reads it back against the file's digest, and writes no other file of that partition; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [ONIE-NOS-INTERFACE-x-6] [MUST] Following that the NOS creates a new UEFI ``Boot####`` entry for the NOS. (§x; x86_uefi.rst, Initial ONIE Install) {gap: no ONIE installer exists in Ze, so Ze creates no UEFI boot entry on an ONIE switch; the planned installer, once its loader is on ONIE's ESP, creates one Boot#### entry whose device path names that partition and \EFI\ze\systemd-bootx64.efi, or replaces the entry carrying Ze's description so there is never a second, and puts it first in BootOrder with ONIE's entry kept in the list; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [ONIE-NOS-INTERFACE-x-7] [MUST] To review, the NOS must be able to launch ONIE in following modes: * ``install`` * ``uninstall`` * ``rescue`` * ``update`` * ``embed`` (§x; x86_uefi.rst, UEFI ONIE NOS Interface) {gap: no Ze command returns a switch to ONIE; the planned request onie start mode command takes all five modes, install, uninstall, rescue, update and embed, and for each sets onie_mode to the mode in ONIE's environment block, as onie-boot-mode -o does, hands the boot path back to ONIE (under BIOS ONIE's saved boot code in the first sector, under UEFI ONIE's entry first in BootOrder) and reboots once its answer is written; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [ONIE-NOS-INTERFACE-x-10] [MUST] Prior to execution, ONIE prepares an execution environment: - ``chmod +x`` on the downloaded installer. - Export a number of environment variables, usable by the installer. - Run the installer. (§x; discovery.rst, Execution Environment) {gap: no ONIE installer exists in Ze, so ONIE has no Ze program to make executable and run; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [ONIE-NOS-INTERFACE-x-11] [MUST] onie_exec_url | Currently executing URL (§x; discovery.rst, Execution Environment, Installer Core Environment Variables) {gap: no Ze code reads onie_exec_url; the planned installer prints the URL it was fetched from through redact.URL; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [ONIE-NOS-INTERFACE-x-12] [MUST] ``onie-nos-install`` -- It takes one argument, a URL to a NOS installer. This command downloads and installs from the URL, just as if it had been *discovered*. (§x; nos_interface.rst, Rescue and Recovery) {gap: no ONIE installer exists in Ze, so none is run from a URL typed at onie-nos-install or found by discovery; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [ONIE-NOS-INTERFACE-x-13] [MUST] On x86 the NOS and ONIE communicate using GRUB environment variables stored in the ``ONIE-BOOT`` partition. (§x; x86_nos_interface.rst, x86 NOS Interface) {gap: no Ze code writes ONIE's GRUB environment; the planned return to ONIE writes the mode there; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [ONIE-NOS-INTERFACE-x-14] [MUST] The tool is a thin wrapper around the `grub-editenv <http://man.he.net/man1/grub-editenv>`_ command that sets the ``onie_mode`` variable to the desired value. (§x; x86_nos_interface.rst, x86 NOS Interface) {gap: no Ze code sets onie_mode; the planned return to ONIE writes that variable into ONIE's environment block without the tool; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [ONIE-NOS-INTERFACE-x-15] [MUST] The platform name must remain consistent across all ONIE modes as described in :ref:`nos_interface`. (§x; discovery.rst, Platform Name and Identification) {gap: no Ze code reads ONIE's platform name; the planned installer checks it against the image's hardware model; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [ONIE-NOS-INTERFACE-x-8] [SHOULD] Second, at the conclusion of a successful NOS install, the install *should* call ``onie-nos-mode -s``. (§x; nos_interface.rst, NOS Installer)
- [ ] [ONIE-NOS-INTERFACE-x-9] [MAY] A NOS that uses GRUB may find it useful to create a GRUB menu entry for ONIE. (§x; x86_uefi.rst, Chainloading ONIE)
