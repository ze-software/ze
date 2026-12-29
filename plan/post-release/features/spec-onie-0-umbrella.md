# Spec: onie-0 -- ONIE installer for Ze on whitebox switches (Umbrella)

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | Post-release, in Thomas's words of 2026-11-29 (voice-transcribed): "For clarity that work is post-release". Installing Ze from ONIE on a switch is broader platform support, not a missing first-release installer artifact: the ISO and PXE installers already exist. The set holds no first-release work (Task) |
| RFC gaps | - |
| Depends | no spec outside the set. The specs it rested on are closed ("Closed work" under Children). Two changes that no spec owns come before parts of the set: the move of Ze's kernel to Linux 7.4, and another session's change to the installer. "Implementation Steps" places both and gives the order inside the set |
| Phase | DESIGN (direction approved 2026-11-28, D-1 to D-16. Refreshed on 2026-12-22 for the splits of 2026-11-29 and the specs closed on 2026-12-21, and on 2026-12-23 for Thomas's answers of 2026-12-22 to eight choices of `spec-onie-3-installer.md`. Judged and approved by Thomas on 2026-12-23, digest 726760b916c3. The state tables under Task were written before that approval and before `spec-onie-3-installer.md` was approved the same day: each child's own header gives its state now) |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-12-23 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Give Ze an installer that ONIE runs, the way the bootable ISO is the installer a
PC firmware runs. An operator at the ONIE prompt of a supported switch types
`onie-nos-install` with the URL of one file built by the appliance builder, and
the switch reboots into Ze. ONIE itself, and any vendor diagnostics partition,
stay on the disk, and a Ze command boots the switch back into ONIE, on every
supported switch.

The whole set is post-release. Thomas said so on 2026-11-29 (voice-transcribed):
"For clarity that work is post-release". The open children hold no
first-release work. The closed work is already on `main`: the ISO and PXE
installers update a finished Ze install in place, and every appliance image
carries `metadata_csum`.

Thomas ruled on 2026-11-30 when the remaining design work is done
(voice-transcribed): "it can be done when we pick it, just make sure the
umbrella say so". The set is now picked up, so that work is due. The state of
each item of `git show dc96189b6d:plan/handover/onie-design-2026-11-29.md` is under "The
handover's owed work".

That command hands the boot path back to ONIE and reboots (D-8), in any of the
five modes ONIE's NOS interface requires a NOS to launch ONIE in: install,
rescue, uninstall, update and embed (ONIE-NOS-INTERFACE-x-7). On a BIOS
switch Ze puts back the 440 bytes of ONIE's boot code it saved at install; on
a UEFI switch it puts ONIE's entry first in the boot order. It reads no kernel
version. Its cost is that leaving ONIE's rescue mode does not come back to Ze:
the operator runs `onie-nos-install` again, which keeps the configuration
(D-6).

Every Ze installer, the ISO, PXE and ONIE installers alike, installs the A/B
layout: a boot partition, two root slots and one shared persistent partition
(D-11). An operator who does not want that layout runs Ze from a DEB or RPM
package on another distribution, which is not an installer. Each installer,
run on a disk that already holds a finished Ze install, updates it in place
and keeps a persistent partition that can be used (D-6, D-12). It never
reformats that partition without telling the operator first, and reformats
one that cannot be used only when the operator's answer accepts it. The
answer is one option every install takes, with one spelling whatever the
disk holds, so a script with either answer runs unchanged on any machine
(D-10). The ONIE installer gets that answer when its file is built
(`spec-onie-3-installer.md`, C-19, decided by Thomas on 2026-12-22), because an
install that ONIE's discovery starts passes the file no argument.

Under UEFI, Ze's loader goes where ONIE's NOS interface puts a NOS's loader,
on ONIE's EFI system partition under `\EFI\ze\`, and Ze adds one boot entry of
its own (ONIE-NOS-INTERFACE-x-5, x-6). Ze's kernel stays on Ze's own boot
partition (`spec-onie-3-installer.md`, C-24, decided by Thomas on 2026-12-22;
the choice comes back to him if the proof fails). Under ONIE the installer
grows the persistent partition's table entry only: Ze grows the filesystem by
itself at its first start on the switch (`spec-onie-3-installer.md`, C-15,
decided by Thomas on 2026-12-22).

The first two supported switches are the Dell S4048-ON and the Dell S5232F-ON.

The builder takes the hardware model as an input. The model selects the
per-hardware facts (architecture, kernel profile, console, the modes the
firmware can start a boot program in, the ONIE platform strings the installer
accepts) so that an operator names the box and does not spell those facts
out. The same input covers the one N100 board Thomas uses, the model named
`n100` for now after its CPU: the name is a label, and nothing but the model's
own declaration depends on its spelling (D-13).

The reference studied is NOSaic (`Salvaged-silicon/nosaic-switch`,
`onie.go` in its `internal/boot` package). Only its envelope carries over (one
file: a program followed by an appended payload). Its installer is a shell
script that overwrites the whole disk and sets its boot command in a U-Boot
environment (`onie-installer.md`, "Facts"). On both Dell switches ONIE lives
on the same disk as the NOS (D-1, and an unverified row of `onie-installer.md`,
"Facts", that `blkid` and `sgdisk -p /dev/sda` on each unit settle), so a
whole-disk write would remove it, and D-1 leaves U-Boot machines out.

### Owner decisions (2026-11-28 and 2026-11-29, voice-transcribed, recorded as understood)

| # | Decision | Reading taken |
|---|----------|---------------|
| D-1 | Target hardware: Dell S4048-ON and Dell S5232F-ON | amd64 only. No arm64 or U-Boot ONIE machine is in scope |
| D-2 | "We should be able to pass the model to the builder (same for N100)" | The appliance builder gains a hardware-model input. Models register themselves and are discovered, as kernel profiles are |
| D-3 | "Our solution should be pure Go" | No shell script and no external tool, on the build host or on the switch. The file ONIE runs is a static Go program with the image appended |
| D-4 | ONIE must survive a Ze install | Ze installs beside ONIE and the diagnostics partition and can boot back into ONIE. The whole-disk overwrite NOSaic uses is rejected |
| D-5 | The work is saved on the Linux server, in its shared checkout | One-off authorisation for this spec, given to a session on the Mac |
| D-9 | Asked on 2026-11-28 how to close one case of `spec-onie-2-relative-partitions`, a power cut inside the last sector write of a first install, which leaves a superblock sector that keeps its magic number: turn on ext4 metadata checksums in the persistent format, recommended, or keep the format and add a witness sector. His answer: "yes" | The recommended option: the persistent partition's ext4 format carries `metadata_csum`. Recorded on `docs/architecture/appliance/on-device-installer.md`, "Design decisions", by the session that reworked that child; this row holds the same words so that the page's Source resolves here |
| D-8 | Asked on 2026-11-28 how Ze returns to ONIE: "(a) hand the boot path back and reboot (recommended): on BIOS, Ze puts back the 440 bytes of ONIE's boot code it saved at install; on UEFI, Ze puts ONIE's entry first in the boot order; then reboots into ONIE's mode. Works on every switch, no kernel version check. Leaving rescue does not come back to Ze; the operator runs onie-nos-install again, which keeps the configuration. (b) keep the kernel jump plus (a) for old kernels. (c) keep the kernel jump and require old switches to update ONIE first. Choosing (a) also gives the installer a real ze_onie feature gate declared in the gate list." His answer: "yes" | Option (a), with the `ze_onie` gate. The Ze command that returns to ONIE hands the boot path back and reboots, on every switch, and reads no kernel version. Ze never loads ONIE's kernel itself. The cost is accepted: leaving ONIE's rescue mode does not come back to Ze, and a second `onie-nos-install` brings Ze back with its configuration (D-6). The installer's runtime code is behind `ze_onie`, declared in `feature-gates.txt` |
| D-7 | Asked on 2026-11-28 (then choice C-5 of `spec-onie-3-installer.md`, which D-8 has since settled) what an S4048-ON does, whose ONIE kernel (3.2.69) Ze's kernel refuses to start: "We are going to replace the [system] on the device. So I don't care what [kernel ONIE] is running. [Ze] is going to run 7.3 or later" ("Carnell" transcribed for "kernel"), "any kernel which is not 7.3 have thousands of CVEs", then "A B partition, shared storage partition, like gokrazy, install via ONIE, simple" | ONIE is only the installer. Once installed, the switch runs Ze's own system and kernel (Linux 7.3 or later), with A/B root slots and one shared persistent partition, as gokrazy lays them. The version of ONIE's own kernel does not matter to the design, and Ze carries no code that depends on it |
| D-6 | Asked on 2026-11-28 what a second `onie-nos-install` does to a Ze already on the switch: "can we not have an A/B partition with a share config storage partition like with Gokrazy?", then, of the option that wiped the configuration, that keeping it "is the basis of all router configuration" | A reinstall is an update. It rewrites the boot partition and the two root slots from the new file and never touches the persistent partition, so the configuration, keys and identity survive, as they do across `appliance push`. Only an explicit uninstall removes them. Whether an install keeps the configuration is never a question to put to him |
| D-10 | On 2026-11-29, of what an installer does to the persistent partition: "At installation you should always inform a user before doing any reformatting but if you cannot use it you should ask them to accept the reformatting also make sure the command line do not have different options whether or not the formatting is required so that it can be scripted with both answers without being affected by the state of the machine" | An installer never reformats the persistent partition without telling the operator first. When the partition it finds can be used, it keeps it and says so. When it cannot be used, it says why and reformats only if the operator accepts. The answer is one option the install command always takes, with the same spelling and meaning whether or not a reformat turns out to be needed, so a script that gives either answer runs unchanged on any machine. Recorded on `docs/architecture/appliance/on-device-installer.md`, "Design decisions". How the answer reaches an installer ONIE runs was open here, and Thomas decided it on 2026-12-22: it is given when the file is built, and the build always requires it. `docs/architecture/appliance/onie-installer.md`, "Facts", holds rows that `onie-nos-install` passes every argument after the URL to the installer and that an install ONIE's discovery starts passes it none, and ONIE's NOS interface gives `onie-nos-install` the URL as its one argument (ONIE-NOS-INTERFACE-x-12). The channel is choice C-19 of `spec-onie-3-installer.md`, S-2 under "Choices for Thomas" below; the spelling is choice C-7 of `spec-appliance-perm-grows-at-install` |
| D-11 | On 2026-11-29, of the layout each installer writes: "Both go crazy [gokrazy] and onie Have a partition and AB partition system. The rest are using Linux-like OS so those two are the one you must treat differently", then "The installer showed [should] always install A-B partition and we are going to package Debian and RPM for other distro and other Linux when people do not want that setup" | Every Ze installer (ISO, PXE and ONIE) installs the A/B layout: a boot partition, two root slots and one shared persistent partition. An operator who does not want that layout runs Ze from a DEB or RPM package on another Linux distribution, which is a different case and not an installer. Recorded on `docs/architecture/appliance/on-device-installer.md`, "Design decisions" |
| D-12 | On 2026-11-29, the words of D-11, read with those of D-6 | D-6 widened: its rule holds for every Ze installer, ISO and PXE included, not only ONIE. An install onto a disk that already holds a finished Ze install rewrites the boot partition and both root slots and keeps the persistent partition. With D-10, a persistent partition that can be used is kept. Recorded as the widened first row of `docs/architecture/appliance/on-device-installer.md`, "Design decisions" |
| D-13 | On 2026-11-29, of the `n100` model's name: "The N100 is one board we use. It's a name we give it, so that's a short name. We may change the name later, so make sure that if it's an option, it's not tied to that name. We have a product name for it in the business. I may not want to expose it to the repo, so n100 is what I call it now Because it is the CPU used" | The `n100` model is the one board Thomas uses, the one captured in the fixture `n100-4x-igc`. Its name is a label chosen after its CPU and may change: no code, option, test or page depends on the spelling `n100` other than the model's own declaration. The board's business product name is not written in the repository. Recorded on `docs/architecture/appliance/hardware-models.md`, "Design decisions" |
| D-14 | On 2026-11-29, asked: the SATA disk on the checked unit is an extra drive, not part of the board; (a) the `n100` model keeps naming `SATA_AHCI` and `BLK_DEV_SD` as the board's own SATA controller (the N100 SoC's AHCI controller 8086:54d3, on every unit), so a SATA disk added to any unit works, or (b) drop them as the extra drive's. His answer: "a" | Option (a). The `n100` model names `SATA_AHCI` and `BLK_DEV_SD` for the board's own SATA controller, beside `IGC` and `BLK_DEV_NVME`. The extra SATA disk is not part of the board. Recorded on `docs/architecture/appliance/hardware-models.md`, "Design decisions" |
| D-15 | On 2026-11-29, of the documents that define a contract Ze obeys: "Oh yes, if you have documents which are effectively defining technically those specifications and they are public and can be left in the repository, we should put them and make sure we extract the same information that the RFC. We cannot follow the RFC exact code because they are not RFCs, but the principle should be followed." | The public document that defines a contract Ze obeys (the ONIE NOS interface, the kernel's ext4 on-disk format, the GRUB environment block) is kept in the repository beside the RFC texts when its license allows, and its summary extracts what an RFC summary does, in a form fit for a document that is not an RFC. Recorded as a rule in `ai/META-DECISIONS.md`, "How agents work" |
| D-16 | On 2026-11-29, of the ONIE work: "For clarity that work is post-release" | The whole set, this umbrella, its three children and the sibling `spec-appliance-perm-grows-at-install`, is post-release and holds no first-release work. A scope statement for this set, held here and in the Task; its wording is to be shown to Thomas |

### Children

Thomas approved a cut into three children on 2026-11-28. On 2026-11-29 two of
them, spec-onie-1 and spec-onie-2, and the sibling
`spec-appliance-perm-grows-at-install`, were split by subject.

#### Open children

The implementation order, with the reason for each dependency, is under
"Implementation Steps". The state of each child on 2026-12-23, as its header
says:

| State | Children |
|-------|----------|
| `in-progress` | `spec-onie-1-hardware-model.md`, `spec-onie-1-runtime-fragment-reader.md` |
| `ready`, approved and not started | `spec-onie-1-model-in-appliance-config.md`, `spec-onie-1-model-console-and-iso.md`, `spec-onie-1-shipped-models.md`, `spec-onie-5-stopped-install-recovery.md`, `spec-onie-7-relocated-proof.md` |
| `design`. Thomas answered its C-1 and C-3 (S-13), C-15 (S-8), C-19 (S-2), C-20 (S-10), C-21 (S-11), C-24 (S-9) and C-25 (S-12) on 2026-12-22. Its judge approved the text that carries those answers on 2026-12-23. Small corrections of its examples followed and owe one more judgment, and then it waits for his approval | `spec-onie-3-installer.md` |

A decision row added to a page after a judgment can still owe a verdict. What a
child at `design` owes before Thomas can approve it is what
`./le spec design check` prints for it.

| Child | Subject | Depends on | Acceptance criteria it owns |
|-------|---------|------------|-----------------------------|
| `spec-onie-1-hardware-model.md` | The model file format, its strict decoder, the registry that finds model files by directory scan, `generic`, `model list` and `model show`, the doctor check, and the console rule | nothing | AC-5, AC-9, AC-10, AC-18, AC-24 to AC-27 |
| `spec-onie-1-model-in-appliance-config.md` | `image.model`, `init --model`, the installer profile a model gives, `Validate`, and `appliance show` | hardware-model | AC-1 to AC-4, AC-13, AC-14, AC-16, AC-20, AC-31 to AC-35 |
| `spec-onie-1-runtime-fragment-reader.md` | One ordered reader of the runtime kernel fragments, and the report of a model's drivers against them | hardware-model | AC-6, AC-17, AC-19, AC-22, AC-23, AC-28 to AC-30 |
| `spec-onie-1-model-console-and-iso.md` | The model's serial console in the image and the ISO, and the ISO's refusal of a model without UEFI | hardware-model, model-in-appliance-config, runtime-fragment-reader | AC-7, AC-8, AC-12, AC-15 |
| `spec-onie-1-shipped-models.md` | The `n100`, `dell-s4048-on` and `dell-s5232f-on` model files, and the kernel drivers they need | hardware-model, runtime-fragment-reader | AC-11, AC-21 |
| `spec-onie-5-stopped-install-recovery.md` | Placement's recovery of a first install that stopped: the repair of a torn or an intermediate primary table beside this disk's mark, the order of placement's first header write, and the mark's sector kept out of the zeroing of the old backup | no open spec. It lands after another session's uncommitted change to `internal/install/disk` and `internal/core/gptdisk` (its "Integration Points"), and closes only after the stopped-install leg of spec-onie-7 passed | AC-9, AC-14, AC-18, AC-21, AC-26, AC-27, AC-37, AC-38 |
| `spec-onie-7-relocated-proof.md` | The QEMU proof of a device whose Ze partitions sit after other partitions: a direct action, `./le test qemu installer-relocated`, amd64 only, with no `.ci` carrier | the code of spec-onie-5, for two of the four stops of its stopped-install leg (the torn and the intermediate primary); everything else it runs is closed work | AC-1 to AC-5, AC-12, AC-40 to AC-42 |
| `spec-onie-3-installer.md` | `ze appliance onie`, the self-contained installer and its third source mode, ONIE's boot environment, Ze's loader and boot entry under UEFI, the command that returns to ONIE (D-8), the `ze_onie` gate, the first-start growth, and the proof in ONIE's virtual machine | hardware-model, model-in-appliance-config, model-console-and-iso, shipped-models, spec-onie-5, the same uncommitted change of another session, and closed work | AC-1 to AC-40 and AC-42 to AC-46, all its own |

The parts of a split spec kept their acceptance criteria numbers, and a
criterion added since carries a number no sibling uses, so the numbers of one
child have gaps that its siblings fill. There are three families:

- spec-onie-1: AC-1 to AC-35, each owned by one of its five children.
- The former spec-onie-2, which is spec-onie-2, spec-onie-4 and spec-onie-6
  under "Closed work" with spec-onie-5 and spec-onie-7: AC-1 to AC-42, each
  owned by one spec, except AC-36 and AC-39, which no spec of the family uses.
- spec-onie-3: AC-1 to AC-40 and AC-42 to AC-46, a numbering of its own with no AC-41.
  Its AC-36 and AC-39 are criteria of the ONIE installer, not the two numbers
  the former spec-onie-2 family leaves unused, and its AC-40 and AC-42 are not
  the criteria of the same numbers in spec-onie-7.

`spec-appliance-uboot-boot-and-install.md` is not a child. It reads the model
registry of `spec-onie-1-hardware-model.md` and the console and ISO work of
`spec-onie-1-model-console-and-iso.md`, and serves arm64 appliances. A U-Boot
switch with ONIE stays out of both specs (D-1).

#### Closed work

All of it closed on 2026-12-21. Elsewhere in this umbrella a closed spec named
without its commit means its row here; the text it held is in git before that
commit.

| Closed spec | What is on `main` | Acceptance criteria it owned |
|-------------|-------------------|------------------------------|
| `spec-onie-2-relative-partitions` (closed in bdd0bceb30) | Placement in `internal/core/gptdisk` (`Judge`, `Place`, `Perform`, `BuildMark`): a run of four consecutive entries after the existing ones, or grown from a lone Ze boot partition | AC-7, AC-15, AC-17, AC-22, AC-24, AC-25, AC-29, AC-31, AC-32 |
| `spec-onie-4-update-in-place` (closed in 4ede7a0cfd) | The update of an existing run, the kept persistent partition, and the reformat answer (`JudgePersistent`, `UpdatePlan`, `ReformatAnswer`) | AC-8, AC-13, AC-20, AC-23, AC-28, AC-30, AC-33 |
| `spec-onie-6-relative-runtime` (closed in eefaf626b7) | The patched gokrazy runtime (`third_party/gokrazy/patches`), `internal/core/bootcode`, and `Grow` with the entry number from its caller | AC-6, AC-10, AC-11, AC-16, AC-19, AC-34, AC-35 |
| `spec-appliance-perm-format` (closed in 5968aa892a) | `metadata_csum` in the persistent format, made at image build (D-9) | its own AC-1 to AC-4 |
| `spec-appliance-perm-grows-at-install` (closed in 9b6e1bc6eb) | The five-step table writer, growth at install, and `request system storage grow` | its own AC-1 to AC-11 |
| `spec-appliance-perm-kept-on-reinstall` (closed in 843e3fdc4e) | ISO and PXE update in place, the reformat answer in `internal/core/installarg`, and the refusal to overwrite a disk that holds ONIE's partitions | its own AC-1 to AC-12 |

Work the closed specs handed to open ones:

| Work | From | Now owned by |
|------|------|--------------|
| The QEMU legs of a relocated device | spec-onie-2, spec-onie-4, spec-onie-6 | `spec-onie-7-relocated-proof.md` |
| Enough memory under ONIE to hold the boot partition (A-8 of spec-onie-2) | spec-onie-2 | `spec-onie-3-installer.md` |
| ONIE-NOS-INTERFACE-x-2 for the ONIE installer | spec-onie-2 | `spec-onie-3-installer.md` |

D-9 to D-16 were written before the splits and keep their words. In them, "the
three children" are spec-onie-1, spec-onie-2 and spec-onie-3 as they stood, and
choice C-7 of the sibling is C-7 of `spec-appliance-perm-kept-on-reinstall`.

### The handover's owed work

| Item of `git show dc96189b6d:plan/handover/onie-design-2026-11-29.md` | State |
|---|---|
| Repoint the references the splits broke | done in this umbrella, and in `spec-onie-3-installer.md`, `spec-onie-5-stopped-install-recovery.md` and `spec-onie-7-relocated-proof.md`, which name the closed specs as closed |
| Rework this umbrella | done by this text; its judgment is owed |
| Judge the 13 split children, and spec-onie-3 again | six of the 13 are closed. The other seven passed their design judge on 2026-12-22 and are approved: two are `in-progress` and five are `ready`. spec-onie-3 passed its design judge again on 2026-12-23, with Thomas's answers of 2026-12-22 in its text. Small corrections of its examples followed, so it owes one more judgment, and then it waits for his approval ("Open children") |
| Two stale sentences of `docs/architecture/appliance/onie-installer.md`, found on 2026-12-23 and not in the handover | open. The page's first paragraph names this umbrella "and its three children": eight children are open and six specs are closed ("Children"). Its paragraph on a second `onie-nos-install` says of the ISO and PXE installers that their "code does not follow it yet": both update a finished install in place since 843e3fdc4e. `spec-onie-3-installer.md` rewrites that page when it is implemented (its Documentation Update Checklist, row 12), and corrects both sentences there at the latest |
| Question 1, the splits | answered: the splits are on `main`, and six of the specs they made are closed |
| Question 2, `metadata_csum` before the first release image | answered: `spec-appliance-perm-format` is closed |
| Question 3, the reboot fix | answered: committed in 76adde13b6 on Thomas's word, with its test passing |
| Question 4, the contract-document rule | answered: it is in `ai/META-DECISIONS.md`, "How agents work" |
| Question 5, the open choices | the persistent format, the pure-Go exception and the reformat answer are decided by Thomas. The BIOS version key is decided by the author of `spec-onie-1-shipped-models.md`, not by Thomas (S-16). The SD and eMMC driver is settled by the output of the unit: the model does not name it (S-15). The UEFI texts (S-18) remain ("Choices for Thomas") |
| Question 6, the token cost | not an ONIE item. A decision row may now be cited by a unique span instead of quoted whole |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`
  → Constraint: a feature registers from its own `init()` and is discovered; no switch, table or help string elsewhere learns its name.
  → Constraint: a compile-out-able feature is declared once in `feature-gates.txt`, and always-on code never imports it. The ONIE runtime code is such a feature, under `ze_onie` (D-8).
- [ ] `docs/architecture/appliance/README.md`, "Build-Tag Split and Field Compatibility"
  → Constraint: an image already in the field is the contract; a change to the push protocol or a `/perm/ze/` path must still work against the device running the previous image.
- [ ] `docs/architecture/appliance/iso-installer.md`
  → Decision: "Extend the one initrd with an ISO source mode rather than ship a second init. Disk safety, checksum validation, and success marking are shared concerns." The ONIE installer is a third source mode of the same installer, not a second program.
  → Constraint: a missing checksum sidecar is a hard error with no override; the image is gzip-compressed for transport and the installed bytes do not change.
  → Constraint: the ISO installer powers off, never reboots. Under ONIE the installer ends the other way: on success the program reboots the switch itself, and on failure it exits non-zero, which ONIE reads as a failed install (`spec-onie-3-installer.md`, Data Flow step 7, R-7).
- [ ] `docs/architecture/appliance/installer-initrd.md`
  → Constraint: the initrd is one static Go binary with zero external binaries; a host binary is never cross-compiled, a target binary is.
  → Constraint: mount, block-device ioctls, reboot and network are done in process; `internal/install/disk` and `cmd/ze-installer` hold no `exec.Command` of an external binary.
  → Constraint: PID 1 routes a fatal error to a rescue console. Under ONIE the installer is not PID 1, so its fatal path must exit non-zero instead.
- [ ] `docs/architecture/appliance/on-device-installer.md`
  → Constraint: `internal/core/gptdisk` is the one reader of a GPT; `Grow` extends the entry its caller names.
  → Constraint: a growth step that fails is logged under `doctor-storage-not-grown` and the install goes on, since the written system is complete.
- [ ] `docs/architecture/appliance/ota-push.md`
  → Constraint: a push writes only the first 440 bytes of the MBR (`pushMBRCodeBytes`), and that boot code must match the FAT layout of the pushed image.
- [ ] `docs/architecture/appliance/kernel-profiles.md`, `builder.md`
  → Decision: a kernel profile is a pair of files found by directory scan (`registeredKernelProfiles`); `image.kernel-profile` selects the installer kernel only, and the runtime kernel is one shared profile.
- [ ] `ai/META-DECISIONS-SITUATIONAL.md`, "Test systems and labs"
  → Decision: an ONIE virtual machine image may boot in the QEMU harness as the third party under test, pinned by checksum (owner rule added 2026-11-28); after the install the guest runs Ze's own kernel and system.

**Key insights:**
- ONIE runs the downloaded file directly after `chmod +x`, with no shell. Its one check of the content is `get_image_type`: install mode refuses a file holding its updater marker string in its first 100 lines, and rescue mode accepts it. A static Go program is a valid installer.
- The appliance image is built for a whole disk: four partitions at GPT entries 1 to 4 from sector 8192. ONIE already holds the first entries and those sectors, so placement lays the four after ONIE's, and the running system counts them from the boot partition.
- Under legacy BIOS the image boots through 440 bytes of MBR code that read the kernel from absolute sectors fixed at build time. `internal/core/bootcode` re-targets that code for another offset at install, and the patched gokrazy runtime does at every push.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `third_party/gokrazy/modcache/github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44/rootdev/rootdev.go` - carries `relative-partitions-rootdev.patch`: the boot ID may match any entry the GPT header declares, and `findGPTPartUUID` answers that entry as the base Ze's partitions are counted from.
- [ ] `vendor/github.com/gokrazy/tools/packer/packer.go` - `writePartitionTable` writes a hybrid MBR, and `writeGPT` a GPT with entries 1 (FAT boot, 100 MiB, from the first partition offset it is given), 2 and 3 (root A and B, 500 MiB each) and 4 (persistent, the rest).
- [ ] `internal/core/gptdisk/gptdisk.go`, `grow.go`, `place.go` - `PersistentPartition` is 4, its number on a disk Ze owns whole; `Grow` takes the entry number from its caller and refuses one that is not last; `Place` lays or updates a run at any entry. `Place` refuses a first install unless the primary table is valid. For a disk that holds a run it does not look at which copy of the table was read: it answers a plan that records no table write, also when the primary is torn or intermediate, and never plans the two table repairs `TableWritePrimaryFromBackup` and `TableWriteFinishIntermediate`. The first header a first install writes carries the checksum of an entry array the disk does not hold yet. spec-onie-5 changes both.
- [ ] `internal/install/disk/run.go` - two source modes (HTTP and ISO) chosen by a switch on the source; inputs come only from the kernel command line; each mode judges the disk first (`judgeTargetDisk`), then refuses, updates in place, or writes the whole image; HTTP ends in a reboot, ISO in a poweroff.
- [ ] `internal/appliance/cmd_iso.go` - `ze appliance iso`: name validation, required checksum sidecar, gzip of the image, a staging tree, then two external tools (`grub-mkstandalone`, `xorriso`). The ISO is UEFI only.
- [ ] `internal/appliance/push_image.go`, `cmd_push.go` - a push streams root, boot and the first 440 MBR bytes.
- [ ] `internal/appliance/kernelreg.go`, `config.go` - profiles qemu, hardware, hardware-kms; no build-time model on `main` (`spec-onie-1-hardware-model.md`, in progress, adds the model file and its registry); the console is fixed per image; no fragment builds `ixgbe`.
- [ ] ONIE `rootconf/default/bin/exec_installer` and `rootconf/default/bin/discover`, at commit `ac03c31f5ffd` (the commit `onie-installer.md`, "Facts", pins) - `exec_installer` `run_installer` runs `chmod +x` then executes the installer directly; on exit status 0 `finish_nos_install` calls `reboot` by bare name, and any other status is a failed install. The retry is not in `exec_installer`: the discovery loop of `bin/discover` runs `exec_installer`, sleeps 20 seconds, and runs it again. `onie-nos-install` (`rootconf/default/bin/onie-nos-install`, same commit) has no retry: it stops the discovery service, runs `exec_installer` once for the URL typed, and after a failure the operator types the command again.
- [ ] NOSaic `onie.go` in its `internal/boot` package (read on its `main` branch on 2026-11-28, last changed by commit 1243549daa8e) - shell installer with an appended tar; whole-disk overwrite with `dd`; U-Boot environment handling with `fw_setenv`.
- [ ] `feature-gates.txt` - the one place a gate is declared, one line per gated package; it holds no `ze_onie` line today.

**Behavior to preserve:**
- An image built without a model, and the ISO and PXE installers, do what they do today: they boot, install, update in place, take a push and grow as now. Three changes every image carries have landed with the closed work: `metadata_csum`, the patched gokrazy runtime, and the superblock checksum check of `ext4fs.ReadSuperblock`. The move of Ze's kernel to Linux 7.4 reaches every image too, and comes with no child ("Implementation Steps"). Four more come with the open children:

  | Change every image will carry | From | What it changes on an image with no model |
  |-------------------------------|------|-------------------------------------------|
  | The shared runtime kernel gains `CONFIG_IXGBE=m`, and its fragment states `CONFIG_SATA_AHCI` and `CONFIG_BLK_DEV_SD`, already built in by `defconfig`, with the disk drivers asserted in `runtime.require` | `spec-onie-1-shipped-models.md`: every image boots the one shared runtime kernel, so the drivers of the shipped models reach every image | One more loadable module, `ixgbe`; the built kernel's disk drivers do not change |
  | The shared runtime kernel's `kernel.config` states the two PL011 serial console symbols | `spec-onie-1-model-console-and-iso.md`, so that a test sees them | Nothing in the built kernel: the arm64 `defconfig` already sets both, and neither can be set on amd64. The kernel's cache key changes, so the kernel is rebuilt once per architecture (S-17) |
  | The ONIE runtime package, behind `ze_onie`, which is on in every flavor the gate list feeds: two builtin RPCs and a boot effect, with no plugin engine | `spec-onie-3-installer.md`, C-14 and AC-17 | `show onie` reports that no ONIE is present, `request onie start mode` refuses, saying so, and the boot effect finds no ONIE-BOOT and writes nothing |
  | The command form of the web's admin pages reads the field of an argument of type `empty` as true or false, by the rule REST, gRPC and MCP already apply (`command.NormalizeInvocationFlags`) | `spec-onie-3-installer.md`, step 6 of "The confirmation of a command", and AC-44: without it, `no` typed in the `confirm` field would confirm | It holds for every command in that form with such an argument. Today any text in the field sets the argument, `no` included. After: a true value or the argument's own name sets it, a false value or an empty field leaves it out, and any other text is refused by the argument's name, with nothing sent |
- Three builder commands change their answer with no model in play: `init --batch` refuses any other flag or a name beside it, `init --managed` beside `--config` is written into the config (`spec-onie-1-model-in-appliance-config.md`, AC-1, AC-35), and `iso --check <name>` refuses a config that `Validate` refuses (`spec-onie-1-model-console-and-iso.md`, AC-15).
- This set does not change which disks the ISO and PXE installers refuse. For a switch that came with ONIE, four of their refusals gain the command that builds the ONIE installer: a disk that holds ONIE's or a diagnostics partition, an MSDOS partition they cannot read, a partition table neither copy of which they can read, and a readable backup table beside a damaged primary whose entries they cannot read in full (`spec-onie-3-installer.md`, AC-42). The first three refusals are on `main`. The fourth (`unreadableEntriesRefusal` in `internal/install/disk/judge.go`) exists only in another session's uncommitted work on 2026-12-23, the change "Implementation Steps" puts before spec-onie-5.
- A device already in the field, installed on a whole disk, still boots, takes a push and grows its persistent partition after this work.
- The installer stays one program with no external binary.

**Behavior to change:**
- The builder accepts a hardware model.
- Placement repairs the partition table a stopped first install left torn or intermediate, writes its first header before it changes the entries, and keeps the mark's sector out of the zeroing of the old backup (spec-onie-5). The resume beside a whole primary table, and that Ze's partitions may sit after others, are already on `main`; no installer uses either yet.
- A new builder command produces an ONIE installer file.
- A running Ze gains `show onie` and `request onie start mode`. The interactive session and the web CLI ask for a confirmation before any command whose YANG declares one, which `uninstall`, `update` and `embed` are the first to do (`spec-onie-3-installer.md`, "The confirmation of a command").
- The installer's source modes, chosen today by the source's name in several functions of `internal/install/disk` ("Existing Mechanisms"), become a registered table, and a third mode, registered like the other two, reads the image appended to the running program (`spec-onie-3-installer.md`, AC-19).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The installer and its source modes | `internal/install/disk/run.go` `Run`; `internal/install/disk/initrd_linux.go` `RunInitrd`; `internal/install/disk/validate.go` `validateSource`; `internal/install/disk/rescue_linux.go` `selectFatalBranch`; `iso-installer.md` "Decisions" | Writes an image from an HTTP server or from ISO media, sharing target checks, checksum and write. The two modes are chosen by the source's name: `Run` and `RunInitrd` each switch on `cfg.Source`, `validateConfig` and `validateSource` check it, `selectFatalBranch` picks the fatal path by it, and functions of `judge.go` and `content.go` word a fix by it | replaces every one of these choices: `spec-onie-3-installer.md` makes the modes a registered table, the HTTP and ISO modes registered like any other, and a third mode registers itself and reads the image appended to the running program, with no edit to the files that hold them (its AC-19) |
| The ISO builder command | `internal/appliance/cmd_iso.go` `runIso`, `resolveISOInput`, `compressOpenFileGzip` | Validates the appliance, requires the sidecar, compresses the image, wraps it for a firmware | extends: `ze appliance onie` reuses the validation, sidecar and compression; the GRUB and xorriso half does not apply |
| The installer program | `cmd/ze-installer`, `installer-initrd.md` | One static Go binary, PID 1 of the initrd | extends: the same program is the file ONIE runs, entered as an ordinary process |
| The GPT reader, grower and placement | `internal/core/gptdisk` `Parse`, `Grow`, `Judge`, `Place`, `UpdatePlan`, `Perform`, `BuildMark` | `Grow` extends the entry its caller names, in five synced steps. `Judge` reads a disk alone. `Place` lays a run after the existing entries, grows one from a lone Ze boot partition that ONIE's uninstall left, or updates an earlier run in place. `Perform` copies the image by a plan. The ISO and PXE installers use the judgment, the update plan and the copy; nothing calls `Place` yet | extends: spec-onie-5 makes `Place` repair the table a stopped first install left torn or intermediate and corrects its first header write, and `spec-onie-3-installer.md` is the first caller of `Place`. Before it calls `Place`, that installer judges the disk itself and, when the primary is refused, compares the two copies of the table with `CompareWithBackup`. That function does not exist yet: the spec moves it into `gptdisk` from another session's uncommitted `readDamagedPrimary`, and the ISO and PXE installers call it too, each installer with its own rule. When the comparison passes (S-11, decided) beside a whole backup that lists ONIE-BOOT, the ONIE installer calls `RewritePrimaryFromBackup`, which the ISO and PXE installers use today (its AC-38) |
| Kernel-profile registry | `internal/appliance/kernelreg.go` `registeredKernelProfiles`; `kernel-profiles.md` | Discovers profile file pairs by directory scan | extends: a model is discovered the same way and names the profile it needs |
| Appliance image options | `internal/appliance/config.go` `ImageConfig` | Holds arch, kernel profile, hugepages, isolated CPUs, memory | extends: gains the model. `init --model` writes the model's architecture into the config; the installer kernel profile is never copied, and each command reads it from the model file when the config states none (`spec-onie-1-model-in-appliance-config.md`, AC-1, AC-13). The hugepage, isolated CPU and memory fields stay the operator's |
| gokrazy runtime patch route | `third_party/gokrazy/patches`, `gokrazy-build-pins.md` | Carries Ze's diffs against the pinned gokrazy runtime. `relative-partitions-rootdev.patch` counts Ze's partitions from the entry that matches the boot ID, and `relative-partitions-update.patch` re-targets pushed boot code | extends by use: the ONIE switch runs the patched runtime as it is |
| OTA push | `internal/appliance/push_image.go`; `ota-push.md` | Streams root, boot and 440 bytes of MBR code; the device re-targets that code to its own boot partition | extends by use: a push to a switch installed beside ONIE needs no new code, and spec-onie-7 proves it on QEMU |
| Hardware facts at runtime | `internal/component/host/dmi_linux.go`; `plan/post-release/features/spec-hardware-capacity-profile.md` (skeleton, part P5) | Reads DMI; plans a platform-matched capacity database | does not apply at build time; the model names of this spec and that database must agree, so the child spec cites it |
| Installer QEMU proofs | `internal/le/test/qemu/install.go`, `install_iso.go` | Boot an installer in a VM, install, boot the result, log in | extends: a new proof boots ONIE's virtual machine and runs the installer under it |
| The feature-gate manifest and the generated composition root | `feature-gates.txt`; `docs/architecture/plugin/feature-gates.md`, "Procedure: add a feature gate"; `internal/le/plugin/imports/pluginimports.go` `discoverPlugins` | One line of the manifest declares a gated package. `./le repo update` writes the blank imports of the generated composition root, `internal/component/plugin/all`, from every `register.go` it discovers, and the manifest alone decides which tag gates one | extends (D-8): `spec-onie-3-installer.md` declares `ze_onie` with one manifest line for the ONIE package, `internal/plugins/onie`, and no blank import or tag list is written by hand |
| The reboot command | `internal/core/ipc/yang/ze-system-cmd.yang` `reboot`; `internal/component/plugin/server/system.go` `handleDaemonReboot`; `cmd/ze/hub/drain.go` `requestRebootStop`; `internal/core/reboot/reboot_linux.go` `Reboot` | `request reboot` answers "reboot initiated" once its answer is written, then stops the daemon for a restart; the hub syncs and calls the kernel's restart after the engine and every plugin have stopped, which needs root. The handler needs the server's stop action (`acceptStop`) and no BGP reactor. `runYANGConfig` installs that action on every daemon before the engine starts, and a BGP reactor that starts later replaces it with its own (`commands.md`, "Facts") | extends (D-8): the plugin server exports `CaptureRebootCompletion`, which captures the reboot action without running it, as `CaptureRestartCompletion` captures the restart; `handleDaemonReboot` puts it in its own answer, so `request reboot` behaves as today, and the return command puts the same capture in its answer, so the reboot runs only after the operator's answer, warning included, is written. One reboot path, and no `request reboot` is dispatched (`spec-onie-3-installer.md`, Existing Mechanisms, the reboot row; Data Flow step 8; AC-28). `CaptureRebootCompletion` does not exist yet |
| Builtin command handlers | `pluginserver.RegisterRPCs` (`internal/component/plugin/server/rpc_register.go`); `internal/plugins/as112/register.go`; `docs/architecture/command-ownership.md`, "Handler Registration" | A package registers each RPC's handler from `init()`, and the daemon's dispatcher serves it under its YANG path on every interface, whether or not any plugin engine runs | extends by use: `spec-onie-3-installer.md` registers the handlers of `show onie` and `request onie start mode` from its gated package's `init()`, so they reach every interface through the command registry and the one `ze_onie` line gates them (its C-14). Its package dispatches no command, so `Plugin.DispatchCommand` and the send gate a dispatched command passes do not apply |
| The confirmation of a command | `internal/plugins/pki-cmd/yang/ze-pki-cmd.yang`, the `confirm` leaf of `show pki certificate bundle pem`; `internal/component/cli/model_keys.go` `askQuestion`; `internal/component/web/cli_controls.go` `executeTerminalControl`; `internal/component/web/handler_admin.go` `commandArguments`; `internal/component/config/yang/coreyang/ze-extensions.yang` | The PKI command refuses to run without the word `confirm`. The interactive session asks a question before `stop`, `restart` and an exit, and the web CLI asks before `stop`, `restart` and an exit with pending changes, with Confirm and Cancel. The command form of the web's admin pages asks nothing. The YANG extensions carry facts of a command, such as `ze:help` on an enum value, and none makes a typed command ask | extends (S-13): `spec-onie-3-installer.md` adds one extension, `ze:confirm`, which declares on a value of an argument the text to confirm. The session and the web CLI then ask for any command that declares one, the word `confirm` skips the question, the admin form reads that word as true or false, and the daemon refuses the command without it. The questions of today do not change (its Existing Mechanisms, one row for each of these; "The confirmation of a command"; AC-37, AC-43 to AC-46) |
| Boot effects | `internal/component/plugin/registry/registry.go` `Registration.BootEffect`; `internal/plugins/crashes/register.go` | Runs each registered effect once at daemon start, whether or not the plugin's engine runs, never on a reload | extends by use: the ONIE registration's boot effect only reads whether a partition is labelled ONIE-BOOT, and mounts and writes nothing. When it finds one it starts one worker and returns, so Ze's start never waits; that worker repairs ONIE's environment and grows the persistent filesystem an ONIE install left at the image's size (`spec-onie-3-installer.md`, Data Flow steps 8 and 10; C-15) |
| The ext4 superblock reader | `internal/core/ext4fs/superblock.go` `ReadSuperblock`, `ErrNotExt4`, `Superblock` | Reads the 1024 bytes at byte 1024 of a filesystem, answers `ErrNotExt4` when the magic number is absent, refuses a block-size exponent above 6, and answers the block size, the block count and the feature bits. When `metadata_csum` is set it first verifies the checksum type and the checksum, and answers `ErrInvalidChecksum` when either fails (D-9) | extends by use: placement requires the feature, and every open child reads a superblock through this reader |
| Operator errors | `internal/core/opererr/opererr.go` `New`, `Wrap` | `New` builds an operator error from what went wrong, why, and the exact command that fixes it, all three required; `Wrap` does the same and keeps a cause, which `Unwrap` answers, so `errors.As` sees through to it; `Error()` renders three lines with the fix last | extends by use: placement answers its refusal of a persistent partition under the refusing answer as a typed error of `gptdisk` (`spec-onie-2-relative-partitions`, Data Flow step 8), and the ONIE installer reaches it with `errors.As` and wraps it with `opererr.Wrap`, whose last line is the install command with the accepting answer, never an ONIE uninstall (`spec-onie-3-installer.md`, Data Flow step 5, AC-27). A disk holding a foreign system's partitions is refused with the command that removes them in the mode ONIE was booted in (its AC-12; Integration Points below) |
| The storage grow command | `internal/plugins/host-cmd/cmd/storage_grow_linux.go` `handleStorageGrow`, registered as `ze-host:request-system-storage-grow`; `internal/plugins/host-cmd/yang/ze-host-request-cmd.yang`, `container grow` | `request system storage grow` extends the table entry of the partition mounted on `/perm`, by the number the mount gives, tells the kernel, and resizes the filesystem online | extends by use. After an ONIE install the worker that the boot effect of `spec-onie-3-installer.md` starts runs the same online filesystem resize at Ze's first start, and the command grows the filesystem alone when that resize failed (its AC-22, C-15) |
| Boot code for the first sector | `vendor/github.com/gokrazy/internal/mbr/mbr.go` `Configure`; `internal/appliance/push_image.go` `pushMBRCodeBytes`; `internal/core/bootcode` `Retarget` | `Configure` builds 446 bytes from two absolute sector numbers fixed at build time and a disk signature; a push sends the image's first 440 bytes; `Retarget` adds a run's shift to the two sector numbers of those 440 bytes, and the ISO and PXE update calls it | extends by use: the ONIE installer calls `Retarget` for its boot switch under BIOS (`spec-onie-3-installer.md`, Data Flow step 6) |

## Design documents

The umbrella owns no file, so the derivation owes it the system door alone.
The other rows are added beyond the derivation: Thomas's decisions that this
set of specs exists to keep, and the observed facts its cut and its risks
rest on, each cited from the `## Facts` section of the page of its subject.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | The umbrella adds no code. Each child registers what it adds: a model is a file found by scan (`spec-onie-1-hardware-model.md`). The installer's source modes are not registered today, they are choices on the source's name (`internal/install/disk/run.go` `Run`, and the other functions "Existing Mechanisms" names): `spec-onie-3-installer.md` replaces those choices with a registered table that the HTTP and ISO modes join and the ONIE mode registers into with no edit to a switch (its AC-19), and the two runtime commands of its gated package are declared once, with YANG, registered as builtin RPCs from that package's `init()`, and reach every interface through the command registry |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads; D-8 gives the installer's runtime code a gate | "compile-out-able feature is declared once in `feature-gates.txt`, and" | agrees | The ONIE runtime code is behind `ze_onie`, declared in `feature-gates.txt` by `spec-onie-3-installer.md`, and no always-on file imports it; the umbrella declares nothing itself |
| `docs/architecture/appliance/onie-installer.md` | Design decisions | decision of 2026-11-28 (D-1) | "The hardware the ONIE installer targets is the Dell S4048-ON and the Dell S5232F-ON. Both are amd64 switches whose ONIE lives on the same disk as the network operating system." | agrees | The Task names these two switches and no other, and no child builds an architecture other than amd64 for them |
| `docs/architecture/appliance/onie-installer.md` | Design decisions | decision of 2026-11-28, widened on 2026-11-29 (D-3) | "any external tool other than the Go toolchain and the e2fsprogs tools of the appliance image build" | agrees | On the switch the file is the existing static Go installer program with the image appended, and it runs no shell and no external tool. On the build host `ze appliance onie` runs only the Go toolchain, to cross-compile that program, and the image it appends is built with the e2fsprogs tools, the exception Thomas allowed. It runs neither of the ISO builder's two external tools (`grub-mkstandalone`, `xorriso`) |
| `docs/architecture/appliance/onie-installer.md` | Design decisions | decision of 2026-11-28 (D-4) | "ONIE survives a Ze install. Ze installs beside ONIE and the vendor's diagnostics partition, and a Ze command boots the switch back into ONIE." | agrees | `spec-onie-2-relative-partitions` places Ze's four partitions after the existing entries and never removes or writes one of ONIE's or a diagnostics partition. Outside its own partitions, the partition table and the one sector of its saved boot code record, which lies outside every partition (`spec-onie-3-installer.md`, Data Flow step 4), Ze writes in three places ONIE reads. In the table placement changes no entry of ONIE's or of a diagnostics partition. A refused primary is written again from the backup only after the installer found the same partitions in both copies of the table, but for what a stopped write of Ze's own leaves, so a backup older than the primary never drops or changes an entry of ONIE's or of a diagnostics partition; otherwise the installer refuses and writes nothing (S-11, `spec-onie-3-installer.md`, Data Flow step 5, AC-33, AC-38). Into ONIE-BOOT it writes one file, the GRUB environment block (`onie_mode` on return, the installed mark at install), which is the channel ONIE's NOS interface names (ONIE-NOS-INTERFACE-x-13, x-14, and the Facts row below). Under UEFI it writes one file on ONIE's EFI system partition, its loader at `\EFI\ze\systemd-bootx64.efi`, where ONIE's NOS interface puts a NOS's loader (x-5), and no other file there. Under BIOS it swaps the 440 bytes of first-sector boot code: ONIE's are saved at install, before Ze's replace them, and put back on return; under UEFI it changes the boot order and its own boot entry (x-6; D-8, `spec-onie-3-installer.md`, Data Flow steps 6 and 8). ONIE-BOOT itself, which ONIE owns (x-4), and a diagnostics partition (x-2) keep their entries and sectors. `spec-onie-3-installer.md` owns the command that boots the switch back into ONIE. That command hands the boot path back and reboots (D-8), which needs nothing of ONIE's kernel, so every supported switch has its way back, the S4048-ON included, on one unvalidated condition: ONIE's own kernel, 3.2 on the S4048-ON, still mounts ONIE-BOOT after Ze's own kernel mounted it read-write and wrote the block (A-8, `spec-onie-3-installer.md` A-11). Ze's kernel is 7.3 today and Linux 7.4 is planned for this work ("Implementation Steps"). The reboot itself works on a daemon whose configuration has no `bgp` block (R-7). ONIE's own uninstall, which the command can start, deletes a `-DIAG` partition whose attribute flags are not exactly `0000000000000001` (the Facts row below, `spec-onie-3-installer.md` AC-10): that deletion is ONIE's behaviour, not a write of Ze's |
| `docs/architecture/appliance/onie-installer.md` | Design decisions | decision of 2026-11-28 (D-8) | "The Ze command that returns the switch to ONIE hands the boot path back to ONIE and reboots. On a BIOS switch Ze puts back the 440 bytes of ONIE's boot code it saved at install; on a UEFI switch Ze puts ONIE's entry first in the boot order; the switch then reboots into the ONIE mode asked for. It works on every switch and checks no kernel version. Leaving ONIE's rescue mode does not come back to Ze: the operator runs `onie-nos-install` again, which keeps the configuration. The installer's runtime code is behind a feature gate of its own, `ze_onie`, declared in the gate list." | agrees | The set carries no design that loads ONIE's kernel from Ze: the kernel jump is an alternative set aside. The Task and the Design presentation state the route and its cost, and `spec-onie-3-installer.md` owns the command and declares the gate |
| `docs/architecture/appliance/onie-installer.md` | Design decisions | decision of 2026-11-28 (D-7) | "ONIE is only the installer. Once installed, the switch runs Ze's own system and kernel (Linux 7.3 or later), with A/B root slots and one shared persistent partition, as gokrazy lays them. The version of ONIE's own kernel does not matter to the design. In Thomas's words (voice-transcribed, "Carnell" for "kernel"), asked what an S4048-ON does, whose ONIE kernel (3.2.69) Ze's kernel refuses to start: "We are going to replace the [system] on the device. So I don't care what [kernel ONIE] is running. [Ze] is going to run 7.3 or later", "any kernel which is not 7.3 have thousands of CVEs", then "A B partition, shared storage partition, like gokrazy, install via ONIE, simple"." | agrees | The installed switch boots the appliance image's own kernel from the image's four partitions, laid as the packer lays them; ONIE's kernel only runs the installer program. No Ze code reads or compares the version of ONIE's kernel: the installer runs under whatever kernel ONIE has, and the return to ONIE hands the boot path back without loading that kernel (D-8). The 3.2.69 kernel and the refusal the question names are the two Facts rows cited below |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-28 (D-2) | "The appliance builder takes the hardware model as an input, and the same input covers the Intel N100 mini PC. In Thomas's words (voice-transcribed): "We should be able to pass the model to the builder (same for N100)"." | agrees | `spec-onie-1-hardware-model.md` defines the model, `spec-onie-1-model-in-appliance-config.md` gives the builder the input, and `spec-onie-1-shipped-models.md` ships `n100` beside the two switch models |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-29 (D-13) | "The n100 model is the one board Thomas uses, the one captured in the fixture n100-4x-igc. Its name is a label chosen after its CPU and may change: no code, option, test or page depends on the spelling n100, and renaming the model changes only its own declaration. The board's business product name is not written in the repository." | agrees | The Task names the board as the model `n100` for now and says the name is a label. The umbrella keys nothing to the spelling and names no product. `spec-onie-1-shipped-models.md` keeps the plan free of it ("How the plan stays free of the name `n100`"; its choice 4 on how a test finds the model, decided by that spec's author, S-16 below) |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-29 (D-14) | "The n100 model names `IGC` for its four network ports, `BLK_DEV_NVME` for its NVMe controller, and `SATA_AHCI` with `BLK_DEV_SD` for the board's own SATA controller, so a SATA disk added to any unit works. The SATA disk on the unit that was read is an extra drive fitted to that unit and is not part of the board." | agrees | `spec-onie-1-shipped-models.md` names these four drivers for `n100`, each device read on the unit (that page's verified Facts rows of 2026-11-29). It does not name the driver of the unit's SD and eMMC host: its choice 3, settled on 2026-12-22 (S-15 under "Choices for Thomas" below) |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decisions of 2026-11-28 and 2026-11-29 (D-6, D-12) | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it: it rewrites the boot partition and the two root slots from the new image and never writes the persistent partition, so the configuration, keys and identity survive, as they do across `appliance push`. Only an explicit uninstall removes them. With the row on reformatting below, a persistent partition that can be used is kept." | agrees | Under ONIE, placement updates an earlier Ze run in place and keeps a persistent partition that can be used, whatever the reformat answer (`spec-onie-4-update-in-place`, AC-8, AC-28; this spec's Data Flow step 2). The ISO and PXE installers already do the same, with placement's judgment, update plan and copy (`spec-appliance-perm-kept-on-reinstall`) |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 (D-11) | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout: a boot partition, two root slots and one shared persistent partition, as gokrazy lays them. An operator who does not want that layout runs Ze from a DEB or RPM package on another Linux distribution, which is a different case and not an installer." | agrees | The ONIE installer writes the image's four partitions as one run and offers no other layout (`spec-onie-3-installer.md`, Task). No child designs a DEB or RPM package, and none holds one to this layout |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 (D-10) | "An installer never reformats the persistent partition without telling the operator first. When the partition it finds can be used, it keeps it and says so. When it cannot be used, it says why and reformats only if the operator accepts. The answer is one option the install command always takes, with the same spelling and meaning whether or not a reformat turns out to be needed, so a script that gives either answer runs unchanged on any machine." | agrees | Placement takes the answer on every call and refuses a call without one; it keeps a usable partition whatever the answer, refuses an unusable one under the refusing answer before any write, and under the accepting answer returns a plan its caller announces before any byte of the partition is written (`spec-onie-4-update-in-place`, AC-28). The ONIE installer says what it found and will do before its first write (`spec-onie-3-installer.md`, AC-27). Its answer is `accept`, `refuse` or `ask`, declared once in `internal/core/installarg` for every installer, as Thomas decided on 2026-12-21. ONIE's discovery passes a file no argument, so the ONIE installer's answer is given when the file is built, and the build always requires it (S-2, C-19 of `spec-onie-3-installer.md`, decided by Thomas on 2026-12-22) |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-28 (D-9) | "The ext4 format of the persistent partition carries metadata checksums (`metadata_csum`), so a superblock the installer finds whole is proved whole by its checksum, and a torn one is refused, by the installer and by the kernel at mount. Thomas was asked how to close one case: a power cut inside the last sector write of a first install leaves a superblock sector that keeps its magic number, so the next install reads it as a finished install. Asked whether to turn on ext4 metadata checksums in the persistent format, which was the recommended option, or to keep the format and add a witness sector, he answered "yes" (voice-transcribed), read as the recommended option." | agrees | The persistent format carries `metadata_csum` (`spec-appliance-perm-format`). Placement refuses an image whose persistent superblock lacks the feature, and keeps a run's persistent partition only when its superblock carries the feature, the checksum type crc32c and a checksum that matches; a superblock without the feature or failing its checksum is refused, never read as a finished install from its magic number (this spec's Data Flow step 2). No witness sector is added |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (D-3 is possible) | "ONIE makes the installer file executable with `chmod +x` and executes it directly, naming no interpreter." | agrees | A static Go program is therefore a valid installer, which is what D-3 needs |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (risk R-3) | "The one check ONIE makes of the installer's content is `get_image_type`: a file holding the string `ONIE-UPDATER-COOKIE` in its first 100 lines is an ONIE update image, which install mode refuses and rescue mode accepts." | agrees | The builder refuses to emit a file that holds the string (R-3) |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (the installer's exit) | "When the installer exits with status 0, ONIE calls `reboot` by bare name; any other status is a failed install." | agrees | Under ONIE a failed install exits non-zero, which ONIE reads as a failed install. A successful one does not rely on ONIE's reboot: the program reboots the switch itself (`spec-onie-3-installer.md`, Data Flow step 7, R-7). The ISO installer powers off instead, and PID 1 goes to a rescue console |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (risk R-1) | "ONIE's discovery loop runs `exec_installer`, sleeps 20 seconds, and runs it again." | agrees | When ONIE's discovery found the file, it runs it again 20 seconds after a failure, so every write between the install's first and its last two is repeatable (R-1). An install typed by hand is not run again by ONIE: that is the `onie-nos-install` row below |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (risk R-1, who runs the file again) | "`onie-nos-install` works only when ONIE was booted in install or rescue mode; it stops the discovery service, runs `exec_installer` once for the URL typed, and does not run it again when the install fails." | agrees | After a failure of an install typed by hand, nothing runs the file again: the operator types the command again, and the repeat is safe for the same reason, every write between the first and the last two being repeatable (R-1; `spec-onie-3-installer.md`, R-1 and AC-15). It is also why the way back from ONIE's rescue and install modes is an `onie-nos-install` the operator types (Data Flow step 5) |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (the cut into children) | "On a BIOS machine with a GPT disk, ONIE's own installer creates GRUB-BOOT as partition 1 (2 MiB) and ONIE-BOOT as partition 2 (128 MiB)." | agrees | ONIE holds the first GPT entries and the first sectors, so Ze's partitions cannot stay at entries 1 to 4; that is the whole reason for `spec-onie-2-relative-partitions` |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (the cut into children) | "On a UEFI machine, ONIE's own installer creates the EFI system partition as partition 1 (256 MiB, from sector 2048) and ONIE-BOOT as partition 2 (128 MiB)." | agrees | The same holds on a switch whose ONIE was installed under UEFI: Ze's run starts after ONIE's two partitions |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (the boot code of the first sector) | "Booted in install mode on a BIOS machine while `onie_nos_mode` is not `yes`, ONIE reinstalls its own GRUB in the MBR and sets install mode for the next boot." | agrees | The first sector's boot code is shared with ONIE, and ONIE reinstalls its own only while no operating system is marked installed (the row below). So the installer orders its writes in two halves (`spec-onie-3-installer.md`, Task; R-1). On a disk that already holds Ze, the first write hands the boot path back to ONIE, where it is not ONIE's already, and clears ONIE's installed mark, before anything of the installed system is rewritten. At every install, the boot switch to Ze and then the installed mark are the last two writes. `spec-onie-3-installer.md` owns leaving install mode |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (risk R-1, the first half of the write order) | "Booted in install mode while `onie_nos_mode` is `yes`, ONIE unsets `onie_mode` and neither reinstalls its boot code nor puts its boot entry first." | agrees | On a disk that holds Ze, ONIE in install mode leaves Ze's boot code in place, so the installer itself hands the boot path back to ONIE before it rewrites anything (R-1) |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (the proof, C-1) | "ONIE's `kvm_x86_64` machine builds a recovery ISO, `onie-recovery-x86_64-kvm_x86_64-r0.iso`, which its INSTALL file says can be used with both legacy BIOS and UEFI firmware." | agrees | The proof boots that image, pinned by checksum (C-1), under legacy BIOS, the mode the S4048-ON's ONIE is inferred to boot in (the unverified row below, R-5), and under UEFI; the one image serves both runs |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (risk R-5) | "ONIE's `kvm_x86_64` machine is built with UEFI support, Secure Boot and a secured GRUB enabled." | agrees | The proof machine differs from the upstream machine taken for the S4048-ON, which is built without `UEFI_ENABLE`; in which mode that switch's ONIE boots is inferred, not read on the unit. That is why a pass on the real unit is recorded separately (R-5, AC-2) |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (assumption A-2) | "ONIE's `dell_s4000_c2338` machine is built on Linux 3.2.69, without `UEFI_ENABLE`, with its console on the first serial port at 115200 and `bcm` as its switch ASIC vendor." | agrees | The installer program must start under a 3.2 kernel (A-2). That this ONIE boots from disk in BIOS mode is not in the file: it is inferred from the missing `UEFI_ENABLE` and is the unverified row below, and the same upstream files say the machine's firmware starts a UEFI program over PXE (`onie-installer.md`, "Facts", the `PXE_EFI64_ENABLE` row). The front-panel ports are outside this set (R-4) |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (assumption A-2) | "Go's minimum requirements give Linux kernel 3.2 or later for Go 1.24 and later, and the Go 1.24 release notes say Go 1.24 requires Linux kernel version 3.2 or later." | agrees | The installer is a Go program that ONIE's kernel runs, and 3.2.69, the kernel upstream builds that ONIE on, is above Go's floor (A-2). The installer checks no kernel version: a kernel below the floor fails to start the program at all, which `uname -r` on the unit settles beforehand |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact behind the question of D-7 and an alternative set aside | "The file-based kernel loader of Linux 7.3 on x86-64, `bzImage64_probe`, refuses a kernel image whose boot protocol is older than 2.12 ("Must be at least protocol version 2.12"), and the kernel's boot protocol document dates protocol 2.12 to Linux 3.8." | agrees | This is what "Ze's kernel refuses to start" means in the question of D-7, read with the 3.2.69 row above: an inference from the two rows, tried on no unit. No design of this set meets the refusal: Ze never loads ONIE's kernel (D-8), and the kernel jump that did is under "Alternatives set aside" |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (the reference studied) | "NOSaic's ONIE installer is a shell script (`#!/bin/sh`) followed by a marker line and an appended tar; it writes the whole disk image, partition table included, with `dd`, and sets its boot command in the U-Boot environment with `fw_setenv`." | agrees | Only the envelope carries over, one file holding a program and an appended payload. The shell script is what D-3 rules out, the whole-disk write what D-4 rules out, and the U-Boot handling is for machines D-1 leaves out |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (assumption A-1) | "Upstream ONIE holds no machine directory for the Dell S5232F-ON." | agrees | Nothing upstream says how that switch's ONIE is built, so its model ships SONiC's values until the unit is read (A-1) |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (assumption A-4) | "The installer file ONIE downloads can be no larger than half the RAM of the switch, the default limit of a tmpfs mounted with no size option." | agrees | Placement's copy holds the image's boot partition whole in memory beside the downloaded file, so the builder refuses a file whose size, added to the size of the image's boot partition (100 MiB from the packer), exceeds half the model's stated memory (A-4; `spec-onie-3-installer.md`, AC-4). Listed under "Choices for Thomas" |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (assumption A-3) | "ONIE keeps working when a NOS leaves GRUB-BOOT, ONIE-BOOT and the EFI system partition in place and adds its own partitions after them." | agrees | The whole placement design assumes it; the ONIE virtual machine proof installs Ze, boots back into ONIE and runs its uninstall (A-3). ONIE's NOS interface states the NOS's side of the rule, that ONIE owns ONIE-BOOT and that the NOS creates the partitions it needs and puts its UEFI loader under `EFI/<OS>/` (ONIE-NOS-INTERFACE-x-4, x-5, the two rows below), and does not state that ONIE keeps working. Listed under "Choices for Thomas" |
| `standards/onie/short/onie-nos-interface.md` | Compliance Checklist | the obligation placement and the installer keep (ONIE-BOOT is never written but for its environment block) | "[ONIE-NOS-INTERFACE-x-4] [MUST] ONIE **owns** everything in ``/dev/sda2``. As long as the NOS installer leaves ``/dev/sda2`` intact, we are good." | agrees | Placement changes no entry that exists and writes no sector of ONIE-BOOT (`spec-onie-2-relative-partitions`). The one file Ze writes inside it is the GRUB environment block, the channel x-13 names; whether that write leaves the partition intact in the sense of x-4 is A-8 |
| `standards/onie/short/onie-nos-interface.md` | Compliance Checklist | the obligation the UEFI boot switch meets (`spec-onie-3-installer.md`, step 6, C-24) | "[ONIE-NOS-INTERFACE-x-5] [MUST] The philosophy here is that the installed NOS creates whatever partitions it needs and installs its UEFI boot loader program into ``/boot/efi/EFI/<OS>/`` in the ESP." | agrees | Ze adds its four partitions after ONIE's and, under UEFI, writes its loader onto ONIE's EFI system partition as `\EFI\ze\systemd-bootx64.efi`, and no other file there, on the default path (`spec-onie-3-installer.md`, AC-6). That loader reaches Ze's entry and kernel on Ze's own boot partition by the Extended Boot Loader type of that partition (that spec's C-24, decided by Thomas on 2026-12-22; it comes back to him if the proof fails) |
| `standards/onie/short/onie-nos-interface.md` | Compliance Checklist | the obligation the UEFI boot switch meets (`spec-onie-3-installer.md`, step 6) | "[ONIE-NOS-INTERFACE-x-6] [MUST] Following that the NOS creates a new UEFI ``Boot####`` entry for the NOS." | agrees | The installer creates one boot entry of Ze's, naming that loader, or replaces the one carrying Ze's description, and puts it first with ONIE's entry kept in the order |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (assumption A-1) | "The Dell S4048-ON runs the ONIE machine `dell_s4000_c2338`." | agrees | The `dell-s4048-on` model takes its platform strings from that upstream machine until the unit is read. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (assumptions A-1, A-2) | "The factory ONIE of the Dell S4048-ON boots in legacy BIOS mode on a 3.2.69 kernel." | agrees | The S4048-ON path is taken to be the BIOS path, with boot code in the first sector, on the inference this row records: upstream builds that ONIE without `UEFI_ENABLE`, and no file read says in which mode it boots from disk. The installer reads the mode on the switch, so a unit whose ONIE booted under UEFI takes the UEFI path. The Go program must run on that kernel. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (assumptions A-6, A-7) | "The disk of the Dell S4048-ON is a SATA CFast module that appears as a SCSI disk." | agrees | On this row the `dell-s4048-on` model names `BLK_DEV_SD` as boot-critical, the SCSI disk driver, because the upstream machine looks its internal CFast device up at a SCSI address; it names the SATA controller's driver, `SATA_AHCI`, on the AHCI row below, not on this one (`spec-onie-1-shipped-models.md`, A-5). The disk's size is read on the unit with the rest (A-6, A-7). Listed under "Choices for Thomas" |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (assumptions A-6, A-7) | "The SATA controller behind the disk of the Dell S4048-ON is an AHCI controller." | agrees | The `dell-s4048-on` model names `SATA_AHCI` as boot-critical on this inference alone (`spec-onie-1-shipped-models.md`, A-5); the runtime kernel already builds it in (Behavior to preserve). If the controller is not AHCI, the installed switch finds no disk until the model names the controller's driver. `lspci -nn` on the unit settles it, by the controller's class code and PCI ID. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (assumption A-1) | "The ONIE of the Dell S5232F-ON reports the platform `x86_64-dellemc_s5232f_c3538-r0` and boots under UEFI." | agrees | The `dell-s5232f-on` model accepts that platform string and takes the UEFI path. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (assumptions A-6, A-7) | "The Dell S5232F-ON has an Intel Atom C3538 CPU, 16 GB of RAM, an SSD and two 10G management ports." | agrees | The RAM bounds the installer's size only if the unverified half-of-RAM row above holds (A-4). This row names no driver: which driver the two 10G ports use is the `ixgbe` row below, itself unverified. No upstream file read says the two 10G ports are management ports, so the driver of the management port stays open until `lspci -nn` is read on the unit (A-7). Listed under "Choices for Thomas" |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (assumption A-7) | "The two 10G ports of the Dell S5232F-ON use the `ixgbe` driver." | agrees | The `dell-s5232f-on` model may name `ixgbe` only on this inference, which the runtime kernel does not build today (the `kernel-profiles.md` row below); `lspci -nn` on the unit settles both the chip and whether the ports are management ports (A-7). Listed under "Choices for Thomas" |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (the Task, D-1, D-4) | "On the Dell S4048-ON and on the Dell S5232F-ON, ONIE lives on the same disk as the network operating system it installs." | agrees | This is why a whole-disk write would remove ONIE on these switches, and why Ze's partitions are placed after ONIE's on one disk (`spec-onie-2-relative-partitions`). D-1's row on that page states it too; no unit was read. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (assumption A-5) | "The Dell S5232F-ON starts unsigned boot code: Secure Boot does not enforce signatures on it." | agrees | Ze's boot code is unsigned, so the UEFI path works only if this holds (A-5). Listed under "Choices for Thomas" |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (the D-4 row above, the uninstall of Data Flow step 5) | "ONIE's uninstall keeps a partition whose name ends in `-DIAG` only when `sgdisk` reports its attribute flags as exactly `0000000000000001`, bit 0 set and every other bit clear; a `-DIAG` partition with any other flags is deleted." | agrees | A diagnostics partition survives ONIE's uninstall only with exactly those flags, which is ONIE's rule and not Ze's: Data Flow step 5 and the Design presentation say so, `spec-onie-3-installer.md` AC-10 keeps a diagnostics partition only when it carries them, and `sgdisk -i` on each switch reads the flags its vendor set (Commands for the switches) |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (what a diagnostics partition is, the D-4 row above) | "ONIE's design specification says an ONIE compliant NOS must not remove or modify a diagnostics partition: on a GPT disk, one whose GPT partition name ends in `-DIAG`, whose GPT `system partition` attribute bit (bit 0) is set, and whose file system label is that same name; on an MSDOS disk, one whose file system label ends in `-DIAG`." | agrees | A diagnostics partition is defined by three properties, not by its name alone. Placement changes no entry that exists, whatever its name, attribute bits or label, so such a partition keeps its entry, number and sectors without placement reading any of the three (`spec-onie-2-relative-partitions`, its row on this fact). Placement writes no MSDOS table |
| `standards/onie/short/onie-nos-interface.md` | Compliance Checklist | the obligation the D-4 row keeps | "[ONIE-NOS-INTERFACE-x-2] [MUST NOT] An ONIE compliant NOS must *not* remove or modify partitions that meet the above requirements." | agrees | No Ze write lands in a partition that exists: placement appends after the existing entries or updates Ze's own run (`spec-onie-2-relative-partitions`). The ISO and PXE installers refuse to write a whole image over a disk holding ONIE's partitions, under every answer (`spec-appliance-perm-kept-on-reinstall`), so neither removes them. A deletion by ONIE's own uninstall, the row above, is ONIE's, not Ze's, and so is the reformat of the whole disk that an ONIE updater image makes when it completes in embed mode, a mode x-7 requires a NOS to be able to start. Before the return command writes anything for that mode, the operator is asked to confirm what will be lost, or typed the word `confirm`, or the command is refused with that warning (`spec-onie-3-installer.md`, AC-37, AC-43 to AC-45) |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (the D-4 row above, the one write into ONIE-BOOT) | "ONIE's x86 design specification says that the NOS and ONIE communicate through GRUB environment variables stored in the ONIE-BOOT partition, which a NOS sets with `onie-boot-mode` after mounting ONIE-BOOT read-write; the page states no rule about the other files of ONIE-BOOT. <!-- doc-links: ignore (a path in ONIE's own source repository, not in this one) -->" | agrees | The one file Ze writes in ONIE-BOOT is that environment block, at install (the installed mark) and on return (`onie_mode`), which is the channel the page names; Ze writes the block in Go where the page names ONIE's `onie-boot-mode` tool, and writes no other file of ONIE-BOOT. The contract rows are the two below |
| `standards/onie/short/onie-nos-interface.md` | Compliance Checklist | the obligation the installed mark and the return command keep | "[ONIE-NOS-INTERFACE-x-13] [MUST] On x86 the NOS and ONIE communicate using GRUB environment variables stored in the ``ONIE-BOOT`` partition." | agrees | The installed mark at install and `onie_mode` on return are GRUB environment variables in ONIE-BOOT's block, the only state Ze hands ONIE through ONIE-BOOT (`spec-onie-3-installer.md`, Data Flow steps 6 and 8) |
| `standards/onie/short/onie-nos-interface.md` | Compliance Checklist | the obligation the return command keeps | "[ONIE-NOS-INTERFACE-x-14] [MUST] The tool is a thin wrapper around the `grub-editenv <http://man.he.net/man1/grub-editenv>`_ command that sets the ``onie_mode`` variable to the desired value." | agrees | The return command sets `onie_mode` to the mode asked, as the tool would, by editing the block in Go to GRUB's format (`standards/grub/short/grub-envblk.md`), with no external tool (D-3) |
| `standards/onie/short/onie-nos-interface.md` | Compliance Checklist | the obligation the return command meets (the Task, Data Flow step 4) | "[ONIE-NOS-INTERFACE-x-7] [MUST] To review, the NOS must be able to launch ONIE in following modes: * ``install`` * ``uninstall`` * ``rescue`` * ``update`` * ``embed``" | agrees | `request onie start mode` takes the five modes. Its answer opens with the warning of the mode, which the operator reads after the command's two writes and before the reboot; before the writes the warning is only logged (`spec-onie-3-installer.md`, AC-28, AC-29, AC-35). Thomas decided its command words on 2026-12-22, and that `uninstall`, `update` and `embed` are confirmed first, before any write (that spec's C-1, AC-37); the five modes were never a choice |
| `standards/onie/short/onie-nos-interface.md` | Compliance Checklist | the obligation the reformat answer's channel meets (D-10) | "[ONIE-NOS-INTERFACE-x-12] [MUST] ``onie-nos-install`` -- It takes one argument, a URL to a NOS installer. This command downloads and installs from the URL, just as if it had been *discovered*." | agrees | An install typed at `onie-nos-install` and one ONIE's discovery found behave the same under the channel Thomas decided on 2026-12-22, the answer carried in the file from its build (`spec-onie-3-installer.md`, C-19 (a)), which rests on nothing after the URL |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (assumption A-8, which kernel writes the environment block) | "At boot ONIE mounts ONIE-BOOT read-write on `/mnt/onie-boot` (`init_onie_boot`, an fstab line with the options `defaults,rw,errors=remount-ro`), and `exec_installer` unmounts only a local partition it copied an installer from, so ONIE-BOOT stays mounted read-write while a NOS installer runs." | agrees | At install the installer program writes the environment block through ONIE's own mount, under ONIE's kernel, so only the writes Ze's running kernel makes, on a return and at the daemon's start, rest on A-8 |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (the proof, C-1; risk R-5) | "The ONIE commit the published recovery ISO named by the SONiC build was made from, and the version of its kernel, are recorded in no file read." | agrees | The proof boots that image, so the ONIE functions it exercises are known only as read at commit `ac03c31f5ffd`, not at the image's own commit, and its kernel's version is not known. `spec-onie-3-installer.md`'s proof logs `onie-sysinfo -v` and `uname -r` from the virtual machine, which settles it. Listed under "Choices for Thomas" |
| `docs/architecture/api/commands.md` | Facts | a fact the design rests on (the reboot the return command captures, Existing Mechanisms) | "A daemon with an installed host reboot action accepts `request reboot` even when the plugin server has no BGP reactor. The transport releases that action after delivering the successful response." | agrees | The return command's reboot is not refused on a switch that runs no BGP, and it runs only after the operator's answer is delivered, as `request reboot` does |
| `docs/architecture/api/commands.md` | Facts | a fact the design rests on (risk R-7) | "`request reboot` answers "reboot not available" unless the plugin server's reboot function is set. Two places set it: `infraSetup`, inside the post-start callback it registers on the BGP reactor, which the BGP config loader reaches through `infra.Run`, and `runYANGConfig`, beside the restart function, for a daemon whose config holds no `bgp` block. On such a daemon the function records the host reboot request and the drain cause `reboot` and stops no session, and `runYANGConfig` calls the host reboot (`rebootHost`) after teardown. A daemon with a `bgp` block refuses `request reboot` until its reactor has started." | agrees | The return command's captured reboot finds a reboot function on a switch whose configuration has no `bgp` block. Where none is installed, the command refuses with no write (`spec-onie-3-installer.md`, AC-26). The code now goes further than this row: `runYANGConfig` installs the function on every daemon before the engine starts, so a daemon with BGP has one before its reactor starts (R-7) |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (the cut into children) | "The packer takes its first partition's sector from `deviceconfig.DefaultBootPartitionStartLBA`, which is 8192, unless the instance names a device type." | agrees | The image is built for sector 8192, which ONIE's partitions already cover on a switch, so the image's partitions are placed elsewhere and everything computed from 8192 is re-targeted |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (the cut into children) | "The GPT header the packer writes declares 128 partition entries of 128 bytes each, and the packer fills four of them." | agrees | The image owns entries 1 to 4 of a table that has room for ONIE's entries and Ze's, which is what lets a run of four start at a later entry |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (risk R-2) | "`mbr.Configure` returns 446 bytes: 432 bytes of boot loader, the absolute sector numbers of the kernel and of the command line as two little-endian 32-bit values at bytes 432 to 439, the four-byte disk signature, and two zero bytes." | agrees | Boot code built for a whole-disk layout names sectors inside ONIE's partition on a switch, so the device re-targets pushed boot code to its own offset (R-2) |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the cut into children) | "`rootdev` compares the boot ID with the first GPT entry of each disk only, walks every disk under `/sys/block` without stopping at a match, and keeps the last disk that matched." | agrees | The runtime as pinned cannot find a boot partition that is not entry 1, so Ze patches it (`relative-partitions-rootdev.patch`, `spec-onie-6-relative-runtime`) |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact the design rests on (assumption A-7) | "The emitted configuration of the runtime kernel records `# CONFIG_IXGBE is not set` on arm64 and on amd64, and no runtime fragment names the symbol." | agrees | A switch whose management NIC needs `ixgbe` finds no driver for it in today's runtime kernel (A-7); `spec-onie-1-shipped-models.md` adds it |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact the design rests on (assumption A-7) | "The runtime fragment sets `CONFIG_IGB=m`, so the runtime kernel is asked to build the `igb` driver as a module, and the installer's `hardware` fragment sets `CONFIG_IGB=y`." | agrees | For a switch whose management NIC uses `igb`, both fragments ask for the driver, as a module in the runtime kernel; the emitted configuration was not read for it, and which NIC each switch has is unverified (A-7) |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (the Task, Data Flow step 3: the growth under ONIE) | "Linux 3.2 mounts an ext4 filesystem that carries `metadata_csum` read-only only: the feature is not in its supported read-only compatible set (`EXT4_FEATURE_RO_COMPAT_SUPP`), and `ext4_feature_set_ok` accepts every read-only mount before it refuses a read-write mount of a filesystem with a read-only compatible feature outside that set ("couldn't mount RDWR because of unsupported optional features"). The feature is defined at v3.4 and joins the supported set at v3.5." | agrees | ONIE's 3.2 kernel cannot grow the persistent filesystem, which carries `metadata_csum` (D-9), so the ONIE installer grows the table entry only and Ze's first start grows the filesystem (`spec-onie-3-installer.md`, Data Flow step 10, C-15) |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (D-10, the channel of the reformat answer, S-2) | "An install ONIE starts by itself passes the installer no argument: `exec_installer` empties `onie_installer_parms` after it reads its parameter file, sets it only from the arguments typed after the URL of `onie-nos-install` or of `onie-self-update`, and runs every other installer it finds (a static URL from the kernel command line, a local partition, a URL that DHCP, HTTP or TFTP discovery found, the waterfall) with that empty list." | agrees | An answer typed after the URL would not reach a discovered install, so the file carries the answer from its build (`spec-onie-3-installer.md`, C-19 (a)), as Thomas decided on 2026-12-22 (S-2) |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (Data Flow step 5, the uninstall under UEFI) | "Under UEFI, ONIE's uninstall deletes from its EFI system partition every directory under `EFI` except `onie`, `BOOT` and one whose name ends in `-DIAG`, and deletes each firmware boot entry whose loader file does not exist on that partition." | agrees | ONIE's uninstall deletes `\EFI\ze\` and then Ze's boot entry, whose loader is gone. Ze's boot partition goes too, because of C-24 (a) of `spec-onie-3-installer.md`, decided by Thomas on 2026-12-22, which types it as an Extended Boot Loader partition (Data Flow step 5) |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (the environment block's size, which no design now depends on) | "GRUB 2.04 reads an environment block of any size from 26 bytes up that starts with the signature: `grub_envblk_open` checks only the signature and that minimum, and 1024 bytes is the size GRUB's tools give a block they create (`DEFAULT_ENVBLK_SIZE`), not a size any GRUB 2.04 code checks." | agrees | The environment-block code of `spec-onie-3-installer.md` accepts every block GRUB 2.04 reads and writes it back at its own size, so the size of ONIE's file, an unverified row of the same page, decides nothing (Commands for the switches) |

## Research findings (2026-11-28)

The observed facts of this section are now rows of
`docs/architecture/appliance/onie-installer.md`, "Facts", each with the
upstream commit and file it was read in and whether it is verified. That page
is the record, and where it differs from the table below the page is
right. Each row below names what it was read in; a statement no file read
supports is marked unverified in the row, as on the page.

### ONIE's contract for a NOS installer on x86

ONIE's contract is not restated here. Its requirement rows are
`standards/onie/short/onie-nos-interface.md` (ONIE-NOS-INTERFACE-x-1 to x-15, extracted
from ONIE's design pages read whole at `981f952478ef`, kept in the repository
as `standards/onie/full/onie-nos-interface.txt`, D-15), and the rows this set rests on
are cited in "Design documents". What ONIE's code does beyond that contract
(how it fetches, runs and checks the file, its disk layouts, its install-mode
and uninstall behaviour, its virtual machine image), as read at
`ac03c31f5ffd`, is the Facts of `docs/architecture/appliance/onie-installer.md`.

### The two switches

| Fact | S4048-ON | S5232F-ON |
|------|----------|-----------|
| ONIE machine | `dell_s4000_c2338` upstream, taken for it (no machine directory names the S4048-ON, upstream also holds a separate machine `dell_s4048t_c2338`, and the unit was not read) | none upstream; SONiC names it `x86_64-dellemc_s5232f_c3538-r0` |
| CPU | Intel Atom C2338 | Intel Atom C3000 family (C3538 inferred from the SONiC name) |
| Firmware as ONIE uses it | legacy BIOS mode, inferred and unverified on the unit: upstream builds ONIE for the machine on kernel 3.2.69 without `UEFI_ENABLE`, and no file read says in which mode it boots from disk. The same upstream files say the machine's firmware starts a UEFI program over PXE (`PXE_EFI64_ENABLE = yes`, a UEFI64 PXE client) | UEFI (unverified) |
| Disk | SATA CFast, appears as a SCSI disk; size unverified | SSD; type and size unverified |
| Console | first serial port at 115200 | first serial port (SONiC platform file) |
| Management NIC | unverified | two 10G ports reported, and no upstream file read says they are management ports; chip unverified |
| RAM | unverified | 16 GB reported |
| Switch ASIC | Broadcom: the upstream machine names `bcm` as its switch ASIC vendor | not read: no file read names it |
| ONIE on the NOS disk | yes, unverified: ONIE's installer puts ONIE on the internal CFast device of the upstream machine, and no file read says which disk a NOS goes on | unverified: nothing read |

## Risks & Assumptions

### Assumptions

| # | Assumption | Basis | If wrong | Validation |
|---|------------|-------|----------|------------|
| A-1 | The factory ONIE on each switch behaves as upstream ONIE at commit `ac03c31f5ffd` does | Only upstream source was read, at that commit | The installer may be refused or misread the machine facts | The commands of "Commands for the switches" below, run by Thomas |
| A-2 | A Go 1.27 static program runs on the S4048-ON's ONIE kernel | Go's minimum requirements give Linux 3.2 for Go 1.24 and later, and upstream ONIE for this machine uses 3.2.69 (both rows of `onie-installer.md`, "Facts") | Pure Go cannot run under that ONIE at all, and D-3 needs a different route on this switch | `uname -r` on the switch, then running a trivial static Go program there |
| A-3 | ONIE's partitions keep working when later entries hold Ze's partitions | ONIE's own demo installer adds its partition after the last one, but no source or design page read states the rule (an unverified row of `onie-installer.md`, "Facts"); NOSaic, the reference studied, overwrites the whole disk and says nothing of it | ONIE may fail to update or uninstall | The ONIE virtual machine proof: install Ze, boot back into ONIE, run its uninstall |
| A-4 | The compressed installer, with the image's boot partition that placement's copy holds in memory beside it (100 MiB from the packer), fits in half the S4048-ON's RAM | The default image is 2 GiB and mostly empty; no measured compressed size exists | The download fails with a short write, or the copy runs out of memory | Measure the compressed size at build; refuse at build when that size plus the boot partition's is above half the model's stated memory (`spec-onie-3-installer.md`, AC-4) |
| A-5 | The S5232F-ON runs without Secure Boot enforcing signatures | Unverified | Unsigned boot code does not start | Secure Boot state read on the switch |
| A-6 | Both switches have a disk large enough for ONIE plus a 2 GiB image | Unverified | The installer must refuse, naming the space it needs | Partition table read on the switch |
| A-7 | The management NIC of each switch has a driver in Ze's kernels | No runtime fragment builds `ixgbe`, and the runtime fragment sets `igb` as a module (both rows of `kernel-profiles.md`, "Facts"); the NIC of neither switch's management port is read | The installed switch has no management port | NIC identity read on the switch; the model names the driver it requires |
| A-8 | ONIE's own kernel (3.2 on the S4048-ON, inferred from the upstream machine) still mounts ONIE-BOOT after Ze's kernel (Linux 7.4, the version planned for this work; `internal/appliance/kernel.version` says 7.3 until that change lands, "Implementation Steps") mounted it read-write and wrote the environment block: the mount and the write turn on no ext4 feature ONIE's kernel lacks. Ze's kernel does so only from the running daemon (`spec-onie-3-installer.md`, Data Flow step 8): on every return, when it unsets a mode after a failed hand-back, and when it repairs the environment at start. At install the installer program writes the block under ONIE's own kernel, through ONIE's own mount (`onie-installer.md`, "Facts", the mount row), so an install does not rest on this. Every supported switch's way back into ONIE rests on it (the D-4 row) | ONIE formats ONIE-BOOT as ext4 (a Facts row of `onie-installer.md`); that a mount and a small write by Linux 7.4 set no feature flag ONIE's kernel lacks was read in no source, and the feature flags of a filesystem ONIE made were not read. It is `spec-onie-3-installer.md`'s A-11, unvalidated | ONIE cannot mount ONIE-BOOT, and with it loses its environment and its kernel: the switch no longer reaches ONIE, which D-4 forbids | The return leg of the ONIE virtual machine proof (ONIE boots and reads its environment after Ze wrote the block), and on each unit the filesystem features of ONIE-BOOT read before and after a return, which must be equal (`tune2fs -l` in Commands for the switches), as `spec-onie-3-installer.md` A-11 names |

### Risks

| # | Risk | Early signal | Mitigation |
|---|------|--------------|------------|
| R-1 | A failed install leaves neither ONIE nor Ze bootable | Any write before the last step fails | Order the writes in two halves, so ONIE is in charge whenever an install is not complete (`spec-onie-3-installer.md`, Task). On a disk that already holds Ze, the first write hands the boot path back to ONIE, where it is not ONIE's already, and clears ONIE's installed mark, before anything of the installed system is rewritten. At every install, the boot switch to Ze and then the installed mark are the last two writes. Every write between is repeatable, because the file runs again after a failure: when ONIE's discovery found it, discovery runs it again 20 seconds later; when the operator typed `onie-nos-install`, which stops discovery and runs the file once, the operator types the command again (`onie-installer.md`, "Facts", the `onie-nos-install` row; `spec-onie-3-installer.md`, R-1 and AC-15) |
| R-2 | A push to a switch installed beside ONIE writes boot code computed for a whole-disk layout and the switch no longer boots | The pushed MBR code names sectors inside ONIE's partition | The device recomputes the code for its own offset; an acceptance criterion pushes to such a device and boots it |
| R-3 | The installer program happens to contain ONIE's updater marker string and is refused | ONIE reports an update image in install mode | The builder refuses to emit a file that contains the string |
| R-4 | The front-panel ports do not forward | Only the management port carries traffic after install | Outside this set: it needs a datapath for the switch ASIC, Broadcom on the S4048-ON's upstream machine and not read for the S5232F-ON. That datapath is `plan/post-release/features/spec-sai-switch-dataplane.md`'s, as `spec-onie-1-shipped-models.md` and `spec-onie-3-installer.md` say. The feature status of each model says management only |
| R-5 | The proof VM differs from the S4048-ON: ONIE's `kvm_x86_64` machine is built with UEFI support and Secure Boot, the upstream machine taken for the switch without `UEFI_ENABLE`, and the mode the switch's ONIE boots in is inferred, not read on the unit | A pass in the VM and a failure on the unit | Run the VM under legacy BIOS, the mode inferred for that switch, and under UEFI, so that either reading of the unit has a proof; record a pass on the real unit separately |
| R-6 | An operator returns to ONIE's rescue mode expecting a reboot to bring Ze back, and the switch stays in ONIE (the cost of D-8) | The switch boots ONIE after the visit | The command's answer says so. `spec-onie-3-installer.md` carries it: its Data Flow step 8 builds the warning for the mode asked, logs it before the first write and puts it at the head of the command's answer. The operator reads that answer after the command's two writes, and the captured reboot runs only once the answer is written (its AC-28). So the warning tells how to come back and stops nothing. Only `uninstall`, `update` and `embed` are confirmed before any write (S-13; its AC-37). For `rescue` and `install` the warning says that the switch will boot ONIE and stay there, that a reboot from ONIE's rescue prompt does not come back to Ze, and that the way back is `onie-nos-install <url of the installer file>` typed at the ONIE prompt, which updates Ze in place and keeps its configuration (D-6); for `update`, that ONIE runs only its own updater there and refuses Ze's file, that a completed update starts rescue mode, where the same `onie-nos-install` brings Ze back with its configuration, and that with no updater run `onie-boot-mode -o rescue && reboot` comes first; for `uninstall`, that the configuration, keys and identity are erased and the way back is a new install with no configuration; for `embed`, that a completed embed reformats the whole disk, Ze, its configuration and the diagnostics partition with it, that the way back is then a new install with no configuration, and that with no updater run nothing is erased and the way back is that of `update`. Its AC-29 states the warning for the five modes, and `TestONIEStartWarnsBeforeItWrites` proves, for each mode, that the answer opens with that mode's warning and that the warning's log line precedes the first write a write recorder sees |
| R-7 | On a switch whose configuration has no `bgp` block, the return command could not reboot: `request reboot` answered "reboot not available" because the server's reboot function was set only from the BGP reactor's post-start callback | The return command's answer reports a refused reboot | Closed: fixed in 76adde13b6, whose message records `TestReactorlessDaemonRebootReachesHostReboot` passing. `runYANGConfig` now sets the function on every daemon before the engine starts. The return command captures the same reboot action (`CaptureRebootCompletion`, which `spec-onie-3-installer.md` adds), and refuses before any write when none is installed (its AC-26, AC-28) |

## Commands for the switches (for Thomas, at the ONIE prompt of each)

These settle A-1, A-2, A-5, A-6, A-7 and, read before and after a return to
ONIE, A-8. They also settle three unverified rows of `onie-installer.md`,
"Facts", that are no assumption of this spec: the size of ONIE's GRUB
environment file, on which no design of this set now rests, because the
environment-block code of `spec-onie-3-installer.md` accepts every size GRUB
2.04 reads; and two rows that only the
spec-onie-1 children rest on, whether the S4048-ON's
firmware starts a UEFI program from a USB stick, read in its firmware setup,
and the S5232F-ON's console speed, read from the `console=` argument of
`/proc/cmdline`. An agent never runs a command on a network
device.

| Command | What it settles |
|---------|-----------------|
| `cat /etc/machine.conf` | the platform string, `onie_platform`, which the model accepts; any other value ONIE wrote there is read as found, since only `onie_platform` is a Facts row |
| `uname -r` | the kernel against Go's 3.2 floor |
| `ls /sys/firmware/efi/efivars` | whether ONIE's own kernel was started under UEFI with EFI support; it does not say which modes the firmware can start |
| On the S4048-ON, no command: the Boot menu of the firmware setup, opened at power-on with a USB stick inserted | whether the firmware offers a `UEFI:` entry for the stick, which is whether it starts a UEFI program from one |
| `blkid` | partition labels, and any diagnostics partition; with the next command, whether ONIE-BOOT sits on the disk that has room for Ze, which is whether ONIE lives on the NOS disk |
| `sgdisk -p /dev/sda` | the partition table and the free space |
| `sgdisk -i <n> /dev/sda`, with `<n>` each entry number the `sgdisk -p /dev/sda` row shows for a partition whose name ends in `-DIAG` | its attribute flags, which ONIE's uninstall must find exactly `0000000000000001` to keep the partition; any other value means an uninstall started from Ze deletes it (the D-4 row, Data Flow step 5) |
| `tune2fs -l` of the ONIE-BOOT device that `blkid` names, before and after a return to ONIE from Ze, if the tool exists | the filesystem features of ONIE-BOOT, which must be equal, and which ONIE's kernel must still mount (A-8) |
| `ls -l /mnt/onie-boot/grub/grubenv` | the size of ONIE's GRUB environment file, which tells the proof which block it meets; the environment-block code of `spec-onie-3-installer.md` accepts any size from 26 bytes (GRUB-ENVBLK-x-2) |
| `free -m` | RAM, which with `mount` settles whether half of it bounds the installer's size, the unverified row behind A-4 |
| `mount` | the tmpfs options and where ONIE-BOOT is mounted |
| `lspci -nn` | the management NIC and disk controller |
| `cat /proc/cmdline` | the console a unit's running system uses, read from its `console=` argument |
| `efibootmgr -v` | on a switch whose ONIE was started under UEFI, the boot entries and their order, which is where ONIE's entry is put first to return to it (D-8); it answers nothing where ONIE was started under legacy BIOS |
| `mokutil --sb-state` | on the S5232F-ON, Secure Boot state, if the tool exists |

## Open design questions (to settle at the design gate)

| # | Question |
|---|----------|
| C-1 | DECIDED 2026-11-28: the QEMU harness may boot ONIE's own virtual machine image, pinned by checksum, as the third party under test. Recorded in `ai/META-DECISIONS-SITUATIONAL.md`, "Test systems and labs" |
| C-2 | DECIDED 2026-11-28 (D-8): Ze returns to ONIE by handing the boot path back and rebooting. Under BIOS it puts back the 440 bytes of ONIE's boot code, saved at install; under UEFI it puts ONIE's entry first in the boot order. It works on every switch and reads no kernel version. Leaving ONIE's rescue mode does not come back to Ze; `onie-nos-install` again does, and keeps the configuration. The design that loaded ONIE's kernel and jumped to it is set aside (see "Alternatives set aside") |
| C-3 | DECIDED 2026-11-28: three children. Two of them were split on 2026-11-29 ("Children") |
| C-4 | DECIDED by Thomas on 2026-12-22, as choice C-3 of `spec-onie-3-installer.md` (that spec's C-4 is another question, a kernel older than 3.2 on the S4048-ON): (a), the install runs under ONIE's own kernel. Raised by Thomas: "Can we update the kernel when we do an onie install?" The installed switch always runs Ze's kernel. The question was whether the installer itself jumps to Ze's installer kernel before writing, so that the install runs under Ze's kernel. The program must start under ONIE's kernel either way, and the jump from ONIE's 3.2 kernel needs a hand-built hand-off. Set aside: (b) design the jump now |
## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

The umbrella owns no code path. Each child states its own flow; this is how they join.

### Entry Point
- Build host: `ze-host appliance init --model <switch> <name>`, `build`, then `ze-host appliance onie --reformat <answer> <name>` (`spec-onie-1-model-in-appliance-config.md`, `spec-onie-3-installer.md`).
- Switch: `onie-nos-install <url>` at the ONIE prompt, then the running Ze (`spec-onie-3-installer.md`).

### Transformation Path
1. The model names the switch and its facts. The appliance config holds the model's name and its architecture; the builder reads the installer kernel profile and the serial console from the model file at each command (`spec-onie-1-model-in-appliance-config.md`, `spec-onie-1-model-console-and-iso.md`).
2. The ONIE installer calls placement's placing operation (`Place`; "Closed work", and spec-onie-5 for a first install that stopped) with the operator's reformat answer, which every call carries (D-10). The operation judges the disk first, reading no byte of the image, and takes one of three routes, decided by what is on the disk:
   - No Ze partition: a first install, which lays Ze's four partitions after ONIE's and the diagnostics.
   - A lone Ze boot partition, the one ONIE's uninstall leaves under BIOS, last on the disk by sector with the three entry numbers after its own unused: a first install grown from it, which keeps that entry as the run's boot partition and appends the other three after it (its AC-25).
   - An earlier Ze run, last on the disk: an update in place, which rewrites boot and both roots and writes no table. The run's persistent partition decides the rest. One that holds an ext4 superblock carrying `metadata_csum`, with the checksum type crc32c and a checksum that matches, is kept, whatever the answer (D-6, D-9, D-12). One whose superblock sector still holds this disk's in-progress mark, left by a first install that stopped, is written from the image. Any other content cannot be used: a sector of zeros, a damaged filesystem or one that is not ext4, a superblock without `metadata_csum` or one that fails its checksum, a mark written for another disk or another position, or a sector that cannot be read. The refusing answer refuses it before any write. The accepting answer returns a plan to reformat it, which the installer announces before its first write; performed, the plan writes a reformat's own in-progress mark first, so a reformat cut part way resumes only under an accepting answer (its AC-28, AC-31).

   One case of an earlier run does write the table, once spec-onie-5 has landed. When the primary table is torn or intermediate and the run's persistent partition holds one of this disk's marks, placement finishes the primary first, beside a reformat's mark only under the accepting answer. Placement refuses a torn primary beside anything else before any write. The ONIE installer judges the disk before it calls placement: it hands over a disk whose primary is refused only when the two copies of its table hold the same partitions, but for what a stopped write of Ze's own leaves. For a refused primary beside no mark of a stopped install, Thomas decided S-11 on 2026-12-22: when the comparison passes, the installer repairs the primary from the backup; otherwise it refuses, names no command and writes nothing.

   Where the plan writes the persistent partition (a first install, a resumed one, an accepted reformat), placement refuses before any write an image whose persistent superblock does not prove itself whole: one without `metadata_csum`, or whose checksum type is not crc32c, or whose checksum does not match (D-9, its AC-17). An update writes no byte of the image's persistent partition and is not refused for it. Any other disk, where a partition carrying gokrazy's ID prefix, or one of the image's own IDs, sits outside a whole run that is last on the disk and is not such a lone boot partition, is refused before any write. Placement answers the refusal of a persistent partition as a typed error naming what it found, the disk and the entry, and the ONIE installer turns it into the operator's message, whose last line is the install command with the accepting answer (Integration Points). No partition is removed. A table placement writes goes through the five synced steps growth uses. The plan placement returns carries the persistent partition's entry number and what the call wrote of the table.
3. The installed switch finds its partitions by counting from its boot partition, at boot and at a push. Growth extends the entry its caller names: the ONIE installer passes the number from placement's plan and grows the table entry only, since ONIE's 3.2 kernel mounts a `metadata_csum` filesystem read-only; at Ze's first start, the worker that the package's boot effect starts grows the filesystem into the grown partition, and the start does not wait for it (`spec-onie-3-installer.md`, Data Flow step 10, C-15). `request system storage grow` passes the number of the partition mounted on `/perm`.
4. A Ze command hands the boot path back to ONIE and reboots into the ONIE mode asked for, one of the five ONIE-NOS-INTERFACE-x-7 lists: ONIE's saved boot code goes back into the first sector under BIOS, and ONIE's entry goes first in the boot order under UEFI (D-8, `spec-onie-3-installer.md`). `uninstall`, `update` and `embed` are confirmed before anything is written (S-13). The reboot runs only once the command's answer, its warning first, has been written.
5. From ONIE's rescue or install mode, the two in which `onie-nos-install` works, a second `onie-nos-install` takes step 2 again, as an update that keeps the persistent partition (D-6). Nothing else brings Ze back: a reboot from ONIE's rescue mode stays in ONIE. In update and embed mode ONIE runs only an ONIE updater image, never Ze's file. A completed update starts rescue mode, and a completed embed reformats the whole disk, Ze with it, and starts install mode; with no updater run nothing is erased, and `onie-boot-mode -o rescue && reboot` comes before the `onie-nos-install`. Uninstall mode is the exception: ONIE takes the boot path back itself, erases and deletes Ze's two root slots and its persistent partition, and clears the installed mark and reboots into install mode. Under BIOS it leaves of Ze only its boot partition, whose type is EFI System. Under UEFI it also deletes Ze's loader directory `\EFI\ze\` and Ze's boot entry, and Ze's boot partition, whose type is there the Extended Boot Loader type (C-24 of `spec-onie-3-installer.md`, decided), so nothing of Ze's remains (its AC-10). It also deletes a diagnostics partition whose attribute flags are not exactly `0000000000000001`, which is ONIE's rule, not Ze's (`onie-installer.md`, "Facts", the `-DIAG` attribute row; `spec-onie-3-installer.md`, AC-10). The next `onie-nos-install` is then a first install, grown from that boot partition where one remains (step 2), and the configuration, keys and identity are gone (`spec-onie-3-installer.md`, Data Flow step 9; `onie-installer.md`, "Facts", the two uninstall rows).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Build host ↔ ONIE | one installer file fetched by ONIE | No |
| Ze ↔ ONIE on one disk | the partition table, the first sector's boot code, ONIE's boot environment, and under UEFI Ze's loader file on ONIE's EFI system partition | No |
| Ze ↔ the UEFI firmware | the boot entries and their order, where Ze's entry is put first at install and ONIE's to return to it (D-8) | No |
| Operator ↔ the installers | the reformat answer, one option with one spelling on every disk (D-10), carried by the ONIE installer's file and by the ISO and PXE kernel line (`internal/core/installarg`) | No |

### Changed-Wire Census

**Search evidence:** no wire changes in this spec. The umbrella owns no code: `## Subsystems changed` declares only the directory that holds this set's specs, so it writes and reads no format, and its scope searched is that declaration. Every wire the set still changes is changed by an open child, which carries the census of every writer and reader of it: the model file (`spec-onie-1-hardware-model.md`; `spec-onie-3-installer.md` adds its `memory` key); the runtime kernel's fragment `runtime.config` and manifest `runtime.require` (`spec-onie-1-shipped-models.md`), and the two PL011 lines of its fragment `kernel.config` (`spec-onie-1-model-console-and-iso.md`); the appliance configuration's `image.model` (`spec-onie-1-model-in-appliance-config.md`); the console argument of the image and the ISO (`spec-onie-1-model-console-and-iso.md`); the table and the in-progress mark as recovery reads and writes them (`spec-onie-5-stopped-install-recovery.md`); and the installer file, ONIE's `/etc/machine.conf` as the installer reads it, ONIE's installer environment (`onie_exec_url`) and kernel command line (`boot_reason`), the GPT and the first-sector boot code as the installer writes them, the two copies of the GPT as the comparison reads them, the partitions of the disk the kernel publishes, the persistent partition and its ext4 superblock, the reformat answer, the EFI boot variables, Ze's loader under `\EFI\ze\` on ONIE's EFI system partition, ONIE's boot environment block and the saved boot code record (`spec-onie-3-installer.md`, Changed-Wire Census). The wires of the closed work, the reformat answer's kernel-line and builder spellings included, are on `main`. A row here would be a second copy of a child's row, with nothing to arbitrate between them.

### Integration Points
- The model registry of `spec-onie-1-hardware-model.md` is read by the installer builder of `spec-onie-3-installer.md`.
- Placement's placing operation, `Place` of `internal/core/gptdisk`, is called by the installer of `spec-onie-3-installer.md`, with the reformat answer parsed through `internal/core/installarg`. Under the refusing answer placement refuses a persistent partition it cannot use with a typed error that carries what it found, the disk and the entry; the installer wraps it into the operator error, whose last line is the install command with the accepting answer, under that spec's C-19 (a) `ze-host appliance onie --reformat accept <appliance>`, never an ONIE uninstall (its AC-27). A disk holding a foreign system's partitions is refused with the command that removes them in the mode ONIE was booted in, read from `boot_reason`: `onie-uninstaller` in rescue mode, and `onie-boot-mode -o uninstall && reboot` in install mode, where `onie-uninstaller` refuses (its AC-12). The installer owes the tests that prove both.
- The ISO and PXE installers already call placement's judgment of the disk, its update plan and its copy (`spec-appliance-perm-kept-on-reinstall`), so the ONIE installer adds no second judgment or copy. The comparison of a damaged primary with its backup is one function of `gptdisk` that the three installers call, each with its own rule (`spec-onie-3-installer.md`, Existing Mechanisms).

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `onie-nos-install` of a file built for a switch model | → | the children together | `./le test qemu installer-onie`, owned by `spec-onie-3-installer.md` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Every child of the set, the eight open ones and the closed ones ("Children") | Each is closed, with its own acceptance criteria demonstrated | No survivor question: the umbrella removes nothing |
| AC-2 | A file built for `dell-s4048-on` and one for `dell-s5232f-on`, each installed from ONIE on the real unit by Thomas | The switch reboots into Ze, ONIE and the diagnostics partition are intact, and the pass is recorded on the feature page (risk R-5) | A model whose unit has no recorded pass stays marked unproven on hardware |

| AC | Owned by |
|----|----------|
| AC-1 | each child for its own criteria, as the two tables under "Children" list them; six specs are closed and eight are open |
| AC-2 | `spec-onie-3-installer.md`, AC-20, which records the pass on each unit. The files it installs are built from the models of `spec-onie-1-shipped-models.md` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| none of its own | - | The umbrella adds no code; every unit test is listed in the child that owns the code | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `installer-onie` | `spec-onie-3-installer.md` | ONIE's virtual machine runs the installer file and Ze boots | |

## Subsystems changed

- `plan/post-release/features` - this umbrella, kept in line with its children. It changes and creates no code and no page of its own: each child names what it changes and what it creates in its own spec.

## Design presentation

The umbrella owns no code. Each child presents its own design; this section
presents what they do together.

### What changes

An operator names a switch model when creating an appliance, builds it, and
turns it into one installer file with `ze-host appliance onie`. At the ONIE
prompt of the switch, `onie-nos-install` with the URL of that file installs Ze
beside ONIE and the vendor's diagnostics partition, and the switch reboots
into Ze's own system and kernel. A Ze command boots the switch back into ONIE,
on every supported switch: it hands the boot path back to ONIE and reboots.
The visit is one-way. Leaving ONIE's rescue mode does not come back to Ze; the
operator runs `onie-nos-install` again, which updates Ze and keeps its
configuration. The model input also covers the one N100 board Thomas uses,
named `n100` for now, with no ONIE involved.

All of what is still to build is post-release (D-16). The ISO and PXE
installers already update a finished install in place, as the ONIE installer
will.

Every installer keeps a persistent partition it can use, and says so. One it
cannot use is reformatted only when the install's answer accepts it, and the
installer says why before writing anything. The ONIE installer's answer is
given when its file is built (S-2, decided). Example: a file built with `ze-host appliance onie --reformat refuse
lab`, run on a switch whose earlier Ze persistent partition was damaged,
stops before any write, names the disk, the partition and what it found, and
ends with `ze-host appliance onie --reformat accept lab`; the same file on a
switch whose partition is whole updates Ze in place and says it kept the
configuration.

### Before and after

1. Installing Ze on a Dell S4048-ON or S5232F-ON. Before: no route exists;
   the ISO and PXE installers refuse a disk that holds ONIE's partitions.
   After: `onie-nos-install http://<server>/<file>` at the ONIE prompt, and
   the switch reboots into Ze with ONIE and the diagnostics partition intact.
   The ISO and PXE installers still refuse that disk, and name the command
   that builds the file.
2. Building for a named box. Before: the operator states the architecture
   and the installer kernel profile, and the serial console is one fixed
   value for every image. After:
   `ze-host appliance init --model <model> <name>`. The architecture is
   written into the config, and each build reads the installer kernel profile
   and the serial console from the model.
3. A device already in the field, installed on a whole disk. Before and after:
   it boots, takes a push and grows its persistent partition as today. An
   image built after this work gains the changes listed under "Behavior to
   preserve". On a whole-disk device the operator can see four of them: the
   kernel is Linux 7.4, the `ixgbe` module is there, `show onie` says that no
   ONIE is present, and one form of the web refuses text it took before. That
   form is the command form of the web's admin pages. Its field for an
   argument of type `empty`, such as `confirm`, accepts true, false or the
   argument's own name and refuses other text. Before, any text set the
   argument, `no` included.
4. Going back to ONIE from a switch that runs Ze. Before: not applicable.
   After: `request onie start mode rescue` (the words are decided, C-1 of
   `spec-onie-3-installer.md`) answers with its warning, then reboots the
   switch into that mode, on the S4048-ON as on the S5232F-ON; the five modes
   are install, rescue, uninstall, update and embed. `uninstall`, `update` and
   `embed` are confirmed first, before anything is written. An interactive
   session says what will be lost and asks `Continue? [y/N]`; the web CLI says
   the same and shows Confirm and Cancel. The word `confirm` at the end of the
   command skips the question. A caller nobody can ask, such as `ze cli -c` or
   an API, is refused without that word, and the refusal says what will be
   lost (that spec's AC-37, AC-43 to AC-45). From rescue or install
   mode, the operator types `onie-nos-install http://<server>/<file>` at the
   ONIE prompt, and Ze comes back with its configuration. Uninstall mode
   erases Ze's two root slots and its persistent partition; under BIOS it
   keeps, of Ze, only its boot partition, and under UEFI it deletes Ze's
   loader and boot entry too, and Ze's boot partition (C-24 of
   `spec-onie-3-installer.md`, decided), so nothing of
   Ze's remains. Update and embed mode run only an ONIE updater image and
   refuse Ze's file. A completed update starts rescue mode, where the same
   `onie-nos-install` brings Ze back with its configuration. A completed
   embed reformats the whole disk, Ze, its configuration and the diagnostics
   partition with it. With no updater run nothing is erased, and
   `onie-boot-mode -o rescue && reboot` comes before the `onie-nos-install`.
   The command's warning says so. The operator reads it at the head of the
   answer, after the command's writes and before the reboot
   (`spec-onie-3-installer.md`, AC-28, AC-29); only the question or the
   refusal above comes before the writes. These are ONIE's own modes, which
   ONIE's NOS interface requires a NOS to be able to start (x-7). The
   uninstall is ONIE's own, so it also deletes a vendor
   diagnostics partition whose attribute flags are not exactly
   `0000000000000001`, as it would under any NOS; `sgdisk -i` on the switch
   shows the flags before the operator asks for it (Commands for the
   switches). A later `onie-nos-install` of the file installs Ze again, with
   no configuration, keys or identity.
5. Installing again on a disk that holds Ze. Before: the ISO and PXE
   installers already rewrite the boot partition and both root slots, keep a
   usable persistent partition and say so (D-6, D-12). After: the ONIE
   installer does the same on a switch.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| NOSaic's installer as it is: a shell script with an appended tar that overwrites the whole disk | D-3 asks for pure Go, and D-4 asks that ONIE survive. Its U-Boot environment handling is for machines that boot through U-Boot, which D-1 leaves out. Only its envelope carries over: one file, a program followed by an appended payload |
| Starting ONIE from Ze by loading ONIE's own kernel from ONIE-BOOT and jumping to it, with nothing written to disk, so that a reboot from rescue mode returns to Ze | Set aside by D-8. Ze's kernel loads only a kernel image of boot protocol 2.12 or later, which is Linux 3.8 or later, and upstream builds the ONIE taken for the S4048-ON on 3.2.69 (both rows of `onie-installer.md`, "Facts"). The route therefore needed a check of ONIE's kernel version, which D-7 forbids, and left that switch with no Ze command back into ONIE, which D-4 forbids. Its one advantage, the return to Ze by a plain reboot, is the cost Thomas accepted in D-8 |
| The kernel jump, with the boot path handed back only on a switch whose ONIE kernel is too old (option (b) of D-8), or with such a switch required to update ONIE first (option (c)) | Both keep code that reads ONIE's kernel version, and (b) keeps two routes to one end. Thomas chose (a) |
| A second installer program for ONIE | `iso-installer.md` already decided to extend the one installer with a source mode, since disk safety, checksum validation and success marking are shared. The ONIE installer is a third source mode |
| Having the installer jump to Ze's installer kernel before writing (C-4) | Thomas decided against it on 2026-12-22 (choice C-3 of `spec-onie-3-installer.md`): the install runs under ONIE's own kernel. The program must start under that kernel either way, and the jump from ONIE's 3.2 kernel needs a hand-built hand-off |

### Documents departed from

None. The departure this umbrella presented, the Go toolchain on the build
host, ended on 2026-11-29: Thomas allowed it, and the row of
`onie-installer.md` on pure Go now says so. A child's own departures are
presented in its spec.

### Choices for Thomas

The umbrella has no open choice of its own: C-1 to C-4 are decided, C-4 as
choice C-3 of `spec-onie-3-installer.md`.
Every choice of the set is gathered in the table below. A row that opens with
DECIDED or SETTLED asks nothing, but for a part it names as open, and a DECIDED
row names who decided. Every
other row is open, with the recommendation of
the spec that holds it, where it makes one, and a pointer to the full text there.
Still open: S-13 in one part, S-14, S-18 and S-21. Thomas gave the answers of
2026-12-22 to eight choices of `spec-onie-3-installer.md` as "A" to each; the
wording of the rows S-2 and S-8 to S-13 is the agent's reading of the option he
chose.

| # | Choice | Options and recommendation | Held in |
|---|--------|----------------------------|---------|
| S-1 | Where the persistent filesystem is made | DECIDED by Thomas on 2026-12-20: at image build, on the build host (`on-device-installer.md`, "Design decisions"). It is grown at install, or under ONIE at Ze's first start | `spec-onie-3-installer.md` C-22, which records the same decision |
| S-2 | How the reformat answer reaches the file ONIE runs, when ONIE's discovery passes it no argument, and what `ask` does there | DECIDED by Thomas on 2026-12-22: (a) the answer is given at build, `ze-host appliance onie --reformat accept\|refuse\|ask <name>`, always required, carried in the file, and an argument after the URL is refused; it rests on nothing after the URL, as ONIE-NOS-INTERFACE-x-12 gives. `ask` follows S-3: it asks only at an interactive console and otherwise refuses. Set aside: (b) an argument after the URL, read as `refuse` when absent; no contract gives that argument; (c) both. Not read yet: whether an install ONIE's discovery starts has an interactive console, where `ask` would wait for an answer. This row is the channel; the spelling is S-3. (a) also confirms that "the install command" of D-10 means the Ze command that builds the file, since the command typed on the switch is ONIE's | `spec-onie-3-installer.md` C-19 |
| S-3 | The word of the reformat answer, the same in every installer | DECIDED by Thomas on 2026-12-21: `accept`, `refuse` or `ask`, for ONIE too, declared once in `internal/core/installarg`. `ask` asks only when the partition cannot be used and a console is attached; with none it refuses | `spec-appliance-perm-kept-on-reinstall` C-7 |
| S-4 | An install with no answer given | DECIDED by Thomas on 2026-12-21: the ISO defaults to `ask`; PXE and a kernel line without `ze.reformat` default to `refuse` | `spec-appliance-perm-kept-on-reinstall` C-8 |
| S-5 | The ISO boot menu | DECIDED by Thomas on 2026-12-21: one entry, carrying the answer the ISO was built with | `spec-appliance-perm-kept-on-reinstall` C-9 |
| S-6 | A disk of 4096-byte logical sectors at an ISO or PXE install | SETTLED by the code in `internal/install/disk`. At `HEAD` (`judgeNon512Disk`), a disk that announces a GPT is refused under every answer. One without a GPT is refused too when its MSDOS records do not rule ONIE out (`checkMSDOSRecordsForONIE`): a record names ONIE-BOOT, a diagnostics partition, or a partition whose filesystem cannot be read. Only another disk without a GPT takes a first install. Another session's uncommitted change in the working tree replaces that function with `sectorSizeRefusal`, which refuses every disk whose sectors are not 512 bytes, a blank one too, under every answer, because the image's table counts in 512-byte sectors | `spec-appliance-perm-kept-on-reinstall` |
| S-7 | How the ONIE runtime code runs with no config naming it | DECIDED by the author of `spec-onie-3-installer.md`, not by Thomas: (a) builtin RPCs, a boot effect and doctor checks registered from the gated package, the reboot captured into the command's own answer; no engine ever starts. The author's reason: the two commands and the work at daemon start need no engine, and a dispatched reboot can stop the daemon before the operator has read the answer. Set aside: (b) a config root that starts an engine, with `request reboot` dispatched; (c) a new auto-load reason | `spec-onie-3-installer.md` C-14 |
| S-8 | When the persistent filesystem fills its partition after an ONIE install | DECIDED by Thomas on 2026-12-22: (a) Ze grows the storage by itself at its first start, by a worker the boot effect starts, with the online resize; the start does not wait for it. Set aside: (b) only on `request system storage grow` | `spec-onie-3-installer.md` C-15 |
| S-9 | How Ze's UEFI loader on ONIE's EFI system partition reaches Ze's entry and kernel on Ze's boot partition | DECIDED by Thomas on 2026-12-22: (a) Ze's kernel stays on Ze's boot partition, which carries the Extended Boot Loader type, so the systemd-boot in `\EFI\ze\` boots from it; `Place` already takes that type (`BootTypeExtendedBootLoader`), and ONIE's uninstall then removes every partition of Ze's. It rests on an unverified fact: that the systemd-boot Ze carries (250.5) boots from an Extended Boot Loader partition of the same disk. The choice comes back to him if the proof shows that it does not. Set aside: (b) copy the entry and kernel onto ONIE's partition, which every push would then rewrite. Keeping the loader on Ze's own partition is not an option: ONIE-NOS-INTERFACE-x-5 is a MUST | `spec-onie-3-installer.md` C-24 |
| S-10 | After a primary header sector torn part way during a first install's table write | DECIDED by Thomas on 2026-12-22: (a) rewrite the primary from the backup, perform nothing more, say so and reboot, so ONIE mounts ONIE-BOOT itself; the next run finishes the install, at the cost of one extra restart. Set aside: (b) repair, mount ONIE-BOOT and carry on in the same run | `spec-onie-3-installer.md` C-20 |
| S-11 | What the installer does when the disk's table cannot be used: a refused primary beside a backup with no mark of a stopped install, or an entry array that does not start at sector 2. The choice had two parts: whether it writes the primary again from the backup when its check passes, and what its message names when it refuses | DECIDED by Thomas on 2026-12-22: (a) repair when the comparison passes, otherwise refuse, name no command and write nothing. Not a choice, under any option: the primary is written again only when both copies of the table hold the same partitions, but for what a stopped write of Ze's own leaves. Otherwise the installer refuses and writes nothing, also when the primary was wiped and nothing is left to compare, because a backup older than the primary could drop a diagnostics partition (ONIE-NOS-INTERFACE-x-2, a MUST NOT). (a) makes that repair from a whole backup that lists ONIE-BOOT and reboots, with no partition written; a refusal names no command. Set aside: (b) the same repair; for a refused primary while ONIE-BOOT is mounted, a refusal ends with the command that starts ONIE's embed mode, whose updater erases the whole disk, Ze and its configuration included. (c) no repair; every refusal ends with the ONIE command that erases the whole disk. (d) no repair and no command. C-21 holds the full text of each option | `spec-onie-3-installer.md` C-21 |
| S-12 | Whether Ze's AGPL code may quote, in its requirement comments, the short GPL-2.0 sentences (ONIE's design pages, the kernel's efivarfs document) and GPL-3.0-or-later lines (GRUB 2.04's environment block code) the summaries hold | DECIDED by Thomas on 2026-12-22: (a) the code quotes the requirement sentences, these GPL texts included. The comment format is settled by `ai/META-DECISIONS.md`, "How agents work": "the code quotes the requirement it enforces", and code on `main` already quotes ONIE's sentences (`internal/install/disk/judge.go`). That rule does not speak of licences, which is why the question was put to him. Set aside: (b) name the requirement and paraphrase it, with no quoted text | `spec-onie-3-installer.md` C-25 |
| S-13 | The command words of the return to ONIE; whether `uninstall`, `embed` and `update` are confirmed before they run, and how; whether the installer jumps to Ze's kernel (umbrella C-4); a kernel below 3.2 on the S4048-ON. That uninstall mode is offered is SETTLED: ONIE-NOS-INTERFACE-x-7 requires it | DECIDED by Thomas on 2026-12-22, but for the last part. The words are `show onie` and `request onie start mode <install\|rescue\|uninstall\|update\|embed>`. `uninstall`, `update` and `embed` are confirmed first: an interactive session asks `Continue? [y/N]`, the word `confirm` skips the question, and a caller nobody can ask is refused without the word; `rescue` and `install` ask nothing. That the web CLI asks too, with Confirm and Cancel, is the design of that spec's author, not Thomas's words (its AC-45). There is no kernel jump: the install runs under ONIE's own kernel. Set aside: other words, no confirmation, and the jump. Open, the kernel below 3.2 (C-4 of the child): recommended, mark such a model as needing an ONIE update first, asked only if `uname -r` on the unit shows such a kernel | `spec-onie-3-installer.md` C-1, C-2, C-3, C-4 |
| S-14 | The unverified facts `spec-onie-3-installer.md` rests on beyond the table below (BusyBox's `reboot` outside an SSH session's `PATH`, the UEFI boot variable and device path layouts, efivarfs from Linux 3.8, the BIOS first-sector rule, the kernel's reread refusal, ONIE after a torn primary, ONIE's entry array at sector 2, and that ONIE's boot code cannot be taken for a Ze loader's) | (a) recommended in each: rest on them until the proof's legs or the unit reads settle them. If the last one is wrong, the installer can refuse an install it could have made, and when the saved record of ONIE's boot code holds zeros too, that refusal names `onie-uninstaller`, which erases the installed Ze (C-28) | `spec-onie-3-installer.md` C-7, C-8, C-10 to C-13, C-16 to C-18, C-23, C-28 |
| S-15 | Whether the `n100` model names the driver of the board's SD and eMMC host (`MMC_SDHCI_PCI`, with `MMC`, `MMC_SDHCI`, `MMC_BLOCK`) | SETTLED on 2026-12-22 as (b): the model does not name it. The output of two commands Thomas ran on the unit settles it, not a statement of his: `/sys/bus/mmc/devices` lists nothing, and the root is on `/dev/nvme0n1p2`. The cost: a running Ze image on that board cannot use an SD card or an eMMC device. Set aside: (a) name it, which adds built-in drivers to every image's kernel and departs from `kernel-profiles.md`, "Built in or loadable" | `spec-onie-1-shipped-models.md` choice 3 |
| S-16 | How a test finds the captured board's model without spelling its name (D-13) | DECIDED by the author of `spec-onie-1-shipped-models.md`, not by Thomas: (a) an optional `bios-version` key in a model file, matched against the fixture's BIOS version. The author's reason: (c), a test keyed to the file name, is what D-13 forbids, and (b), no test of that model's drivers, leaves D-14 unguarded. Its cost: a firmware update changes that string on a unit | `spec-onie-1-shipped-models.md` choice 4 |
| S-17 | The arm64 runtime kernel rebuild the fragment change owes | SETTLED by `ai/owner/machines.md` as it now reads: agents build and test on the Mac, which is arm64, so that rebuild runs in the main checkout. The amd64 rebuild runs on the server at a commit of `main`. The two `kernel.config` lines of `spec-onie-1-model-console-and-iso.md` owe the same two rebuilds, and one rebuild per architecture serves both changes when they land together. The move to Linux 7.4 lands before these rebuilds ("Implementation Steps") | `spec-onie-1-shipped-models.md`, Implementation Steps, phase 2, which states the same rule |
| S-18 | The UEFI texts. uefi.org refuses automated fetches, so `standards/uefi/short/uefi-gpt.md` and `standards/uefi/short/uefi-boot-variables.md` are source-restricted and hold no requirement rows, and the rows they would hold stay unverified Facts | Recommended: Thomas reads the UEFI Forum's terms in a browser and says whether the specification's text may be kept in the repository; the summaries then gain their rows | `standards/uefi/short/uefi-gpt.md`, `standards/uefi/short/uefi-boot-variables.md`; `spec-onie-3-installer.md` C-12, C-18 |
| S-19 | GRUB's manual, the one text that states the 1024-byte size of a block GRUB's tools create, is under the GFDL and is not committed | SETTLED, nothing to do: it stays out and is cited by URL, since the block's format is held by GRUB's code (S-20) and Ze creates no block | this umbrella, raised by the main thread on 2026-11-29; the manual's sentence is a Facts row of `onie-installer.md` |
| S-20 | The clean-room rule against GRUB's environment block code held as the contract's text. GRUB is the program that reads Ze's output, and its code is the only text that defines the format, so it is kept beside the RFC texts as the contract's source (D-15), and an agent that writes Ze's code works from the summary's requirement rows alone, never from that code | SETTLED by D-15 and the clean-room rule read together: the text is kept as the contract's source (`standards/grub/full/`), and an agent that writes Ze's code never reads it | this umbrella, raised by the main thread on 2026-11-29; the summary is `standards/grub/short/grub-envblk.md`, and the rule is `ai/META-DECISIONS.md`, "Code and dependencies" |
| S-21 | Whether the proof in ONIE's virtual machine runs a completed ONIE update and a completed embed | (a) recommended: the proof enters update and embed mode and leaves each with no updater run, which needs no ONIE updater image; the completed cases rest on ONIE's source, and the feature page says they are not proven. (b) pin an ONIE updater image for the virtual machine by checksum, and run both to completion before the feature is declared | `spec-onie-3-installer.md` C-26 |
| S-22 | Whether the build of the ONIE file may use the Go toolchain and the image build's e2fsprogs tools (the pure-Go exception to D-3) | DECIDED by Thomas on 2026-11-29: yes (`onie-installer.md`, "Design decisions") | `spec-onie-3-installer.md` C-27 |

The design rests on these facts, which nobody has verified. Each is a row of
`docs/architecture/appliance/onie-installer.md`, "Facts", with the Status
`unverified`. The question for each is whether the design may rest on it until
the output of the command is in. The commands are the ones of "Commands for
the switches", run by Thomas at the ONIE prompt of each unit.

| Unverified fact | What settles it | If it is wrong |
|-----------------|-----------------|----------------|
| The installer file ONIE downloads can be no larger than half the RAM of the switch, the default limit of a tmpfs mounted with no size option. | `mount` and `free -m` on each switch | The build-time limit of a model, against which the file's size plus the boot partition's is checked, is set from the real limit (A-4; `spec-onie-3-installer.md`, AC-4, its C-7) |
| ONIE keeps working when a NOS leaves GRUB-BOOT, ONIE-BOOT and the EFI system partition in place and adds its own partitions after them. | The ONIE virtual machine proof of `spec-onie-3-installer.md`: install Ze, boot back into ONIE, run its uninstall | ONIE may fail to update or uninstall, and the placement design is revisited (A-3) |
| The Dell S4048-ON runs the ONIE machine `dell_s4000_c2338`. | `cat /etc/machine.conf` on the S4048-ON | The `dell-s4048-on` model accepts the wrong platform string; its file is corrected from the output (A-1) |
| The factory ONIE of the Dell S4048-ON boots in legacy BIOS mode on a 3.2.69 kernel. | `uname -r` and `sgdisk -p /dev/sda` on the S4048-ON (a GRUB-BOOT partition is ONIE's BIOS layout, an EFI system partition its UEFI layout) | A kernel older than 3.2 cannot start a Go program at all (A-2); a UEFI boot moves that switch to the UEFI path |
| The disk of the Dell S4048-ON is a SATA CFast module that appears as a SCSI disk. | `lspci -nn` and `sgdisk -p /dev/sda` on the S4048-ON | The model names another disk driver, and the free space is checked against the real table (A-6) |
| The ONIE of the Dell S5232F-ON reports the platform `x86_64-dellemc_s5232f_c3538-r0` and boots under UEFI. | `cat /etc/machine.conf` and `ls /sys/firmware/efi/efivars` on the S5232F-ON | The model accepts the wrong platform string, or the switch takes the BIOS path |
| The Dell S5232F-ON has an Intel Atom C3538 CPU, 16 GB of RAM, an SSD and two 10G management ports. | `lspci -nn`, `free -m` and `sgdisk -p /dev/sda` on the S5232F-ON | The model names the wrong NIC or disk driver, and the installed switch has no management port or no disk (A-7) |
| The Dell S5232F-ON starts unsigned boot code: Secure Boot does not enforce signatures on it. | `mokutil --sb-state` on the S5232F-ON | Unsigned boot code does not start, and the UEFI path needs signing or Secure Boot turned off (A-5) |
| The two 10G ports of the Dell S5232F-ON use the `ixgbe` driver. | `lspci -nn` on the S5232F-ON | The model names the wrong NIC driver, and the ports may be front-panel ports rather than management ports (A-7) |
| On the Dell S4048-ON and on the Dell S5232F-ON, ONIE lives on the same disk as the network operating system it installs. | `blkid` and `sgdisk -p /dev/sda` on each switch | A switch whose NOS disk is not ONIE's could take a whole-disk install, and placement after ONIE's partitions would target the wrong disk; the installer's choice of the disk that holds ONIE-BOOT is revisited |
| The SATA controller behind the disk of the Dell S4048-ON is an AHCI controller. | `lspci -nn` on the S4048-ON, by the controller's class code and PCI ID | The installed switch finds no disk until the `dell-s4048-on` model names the controller's driver (A-6, A-7; `spec-onie-1-shipped-models.md`, A-5) |
| The ONIE commit the published recovery ISO named by the SONiC build was made from, and the version of its kernel, are recorded in no file read. | `onie-sysinfo -v` and `uname -r` at the ONIE prompt of the virtual machine booted from that ISO, which the proof of `spec-onie-3-installer.md` logs; no unit is needed | The proof exercises ONIE functions at a commit other than `ac03c31f5ffd`, where they were read, so each function a leg relies on is read again at the image's commit before the proof is taken as evidence (R-5) |

One assumption of this spec rests on no Facts row and is put to Thomas the same
way: A-8, that ONIE's own kernel still mounts ONIE-BOOT after Ze's running
kernel wrote its environment block on a return, on which every switch's way
back into ONIE rests. The
return leg of the ONIE virtual machine proof, and `tune2fs -l` of ONIE-BOOT on
each unit before and after a return, settle it.

## Implementation Steps

Two lines of work share no code and may run side by side: steps 1 to 3 (the
model) and steps 4 and 5 (placement). Step 6 needs both.

Three changes to the installer and to `internal/core/gptdisk` land in this
order: first another session's change to `internal/install/disk` and
`internal/core/gptdisk`, which has no spec and was not committed on
2026-12-22, then `spec-onie-5-stopped-install-recovery.md` (step 4), then
`spec-onie-3-installer.md` (step 6).

Ze's kernel moves from Linux 7.3 to 7.4 for this work, and no spec owns that
change. Thomas ordered it on 2026-12-22: "you can update the kernel to linux
7.4 for that work as it was released two days ago". It lands as one commit of
its own, before the kernel rebuild of `spec-onie-1-shipped-models.md` (step 3,
that spec's phase 2). Until it lands, `internal/appliance/kernel.version` says
7.3.

1. `spec-onie-1-hardware-model.md`. It depends on nothing, and every other spec-onie-1 child reads its file format or its registry.
2. `spec-onie-1-model-in-appliance-config.md` and `spec-onie-1-runtime-fragment-reader.md`, in either order. The first needs the registry to check the name an appliance gives. The second needs the model file's `drivers` key and the two surfaces it reports on, `model show` and the doctor check.
3. `spec-onie-1-model-console-and-iso.md` and `spec-onie-1-shipped-models.md`, in either order. The first needs both specs of step 2: `image.model` to know an appliance's model, and the fragment reader for its serial console test. Of the specs, the second needs only the fragment reader, whose comparison its driver test runs; its kernel rebuild waits for the move to Linux 7.4 above.
4. `spec-onie-5-stopped-install-recovery.md`. Every spec it builds on is closed. It lands after the other session's change because its design check needs the decision row of 2026-12-21 that change adds to `on-device-installer.md` (its "Integration Points"). `Place` on `main` already resumes a stopped first install beside a whole primary table. For a run read from the backup beside a torn primary, or an intermediate primary beside a mark, it does not refuse: it answers a plan that records no table write, so the primary stays torn or the rewrite is never finished. This spec makes placement do each repair where the disk's own mark allows it, and refuse a torn primary everywhere else. It also corrects the order of a first install's table write: placement puts Ze's four entries into its copy of the array before it writes the first header, so the primary is invalid from that write until the second step reaches the disk, on every disk. This spec writes the header first and changes the entries after it.
5. `spec-onie-7-relocated-proof.md`. It is a direct action that a developer runs on purpose, amd64 only, with no `.ci` carrier, so no suite or scheduled job runs it; on another architecture it prints a SKIP line, and a skip closes nothing. Two of the four stops of its stopped-install leg, the torn and the intermediate primary, need the code of spec-onie-5. The other two resume on `main`, and its other legs exercise closed work. spec-onie-5 closes only after that leg passed, so the order is: implement spec-onie-5, run spec-onie-7, then close both.
6. `spec-onie-3-installer.md`. It needs the model registry and the switch model files, which name the platforms an installer accepts, `image.model` in the appliance config, the serial console of an installed switch, the stop states of spec-onie-5, which its own resume rests on, and the other session's comparison of the two copies of a table, which it moves into `gptdisk` for the three installers. It does not need spec-onie-7 to pass, but a placement defect is cheaper to find there than in ONIE's virtual machine.
7. The real-unit installs of AC-2, by Thomas.

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1 and AC-2 demonstrated
- [ ] Every child closed, or named here with its bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it

## Design judgment, round 2 (2026-11-28): history, nothing owed from it

Three independent judges refused the three children as they stood in commit
9c4b846e8f. Two of those specs have since been split and spec-onie-2 is
closed, and spec-onie-3 was reworked and approved by a later judge on
2026-11-29. The rows below say what was found then. The state of each open
child now is under "Open children".

### spec-onie-1-hardware-model (digest b726b9ec8e97)

| # | Finding | Fix owed |
|---|---------|----------|
| 1 | The `build-artifacts.md` row says the model check reads "the cached kernel's emitted config"; the rest of the spec says fragment files only | Reword the row: fragment files only |
| 2 | The `vpp-host-tuning.md` decision row speaks of a build-time refusal for a missing driver, which the design no longer has | Reword: the refusals are AC-3, AC-4 and AC-12 |
| 3 | The `builder.md` row is marked agrees, but the page says three config fields reach the kernel command line and the console becomes a fourth | Make it a `departs` row with before and after |
| 4 | AC-4 says `Validate` refuses "at every command"; it is called from init, build, iso and kernel only | Scope the AC to those, or name the commands that gain the call |
| 5 | Census lacks two writers of the `image` object: `cmd_clone.go` and `editImageConfig` in `internal/le/test/qemu/hugepages.go` | Add both rows |
| 6 | Existing Mechanisms lacks `RuntimeKernelLayers`, `applianceDoctorChecks` and `applianceCommands` | Add three rows |
| 7 | The Task says a model's driver "is carried by" the runtime kernel; AC-6 proves only that a fragment requests it | Reword the Task, or prove carriage inside the one existing kernel check |
| 8 | Minor: five `.ci` tests are listed where rows say four; AC-12 says `generic` lists both firmware modes while AC-2 says it states nothing; A-4 still says "driver refusal"; "as a module" is wrong for a boot-critical device | Correct each |

### spec-onie-2-relative-partitions (digest 9007085d5579)

| # | Finding | Fix owed |
|---|---------|----------|
| 1 | Existing Mechanisms has no row for the installer proof kind dispatch that AC-12 replaces (`InstallKind` and its three switches in `install.go`, `runInstallerHere` in `actions.go`) | Add the row, marked replaces |
| 2 | AC-8 removes an earlier Ze run and its data, and R-7 says another gokrazy system would be replaced too; neither the Task nor the Design presentation says so | State it in both, or put replace versus refuse to Thomas as a choice |
| 3 | Census lacks the install-time writer of re-targeted boot code (`internal/core/bootcode`), the installer's whole-image write as a GPT and MBR writer, and `internal/le/setup/docker/host/perm.go`, which reads `gptdisk.PersistentPartition` | Add the rows and the file |
| 4 | Not a ground: one patch file spans two modules, while the guard takes one patch per module; R-5's test is in `grow_integration_linux_test.go` | Split the patch, name the test |

Every Design documents row of this child held, including both `departs` rows.

### spec-onie-3-installer (digest ea23848c4b46)

D-8, decided after this round, settles three of these rows. Finding 2: the
gate is `ze_onie`, declared in `feature-gates.txt`, and findings 1 and 3 follow
it. Findings 6 and 7: choice C-5 and the 3.8 kernel limit are gone, and a
visit to ONIE's rescue mode ends with a second `onie-nos-install`, not with a
reboot back to Ze. Findings 4 and 5 are not settled by it: Ze no longer jumps
to ONIE's kernel, so `spec-onie-3-installer.md` restates the seam and the
census rows for the route D-8 chose.

| # | Finding | Fix owed |
|---|---------|----------|
| 1 | The `system-plugins.md` row still says the plugin compiles out under `ze_onie`, which the spec now rejects | Settle the gate (finding 2), then make the row match |
| 2 | Linking the plugin by a hand import behind `ze_appliance` departs from the system door: generated files own the blank imports, and a gated feature is declared in `feature-gates.txt`. `./le repo update` would link the plugin into every flavor. `coldplug` is no precedent: it is a start step, not a registry plugin | Redesign: a real gate in `feature-gates.txt` is the likely answer, which was the first design |
| 3 | `test/plugin/onie-show-absent.ci` runs a `ze` built without `ze_appliance`, where the commands would be absent | Follows from finding 2 |
| 4 | The reboot after graceful shutdown is done by the hub (`cmd/ze/hub/main.go`, `internal/core/reboot`), after every plugin has stopped; a plugin cannot jump to ONIE's kernel after that | Design the seam: the hub or `core/reboot` takes a registered end-of-shutdown action |
| 5 | Census lacks the wires the start-ONIE design added: ONIE's kernel, ramdisk and boot files (reader: the plugin), and the kernel command line with the boot reason (writer: the plugin, reader: ONIE) | Add the rows |
| 6 | AC-20 requires a rescue round trip on a real S4048-ON, which AC-22 and C-5 say the loader refuses | Decide C-5 first, then make AC-20 follow it |
| 7 | The Task carries neither the reinstall's first write nor the 3.8 kernel limit | Add both to the Task |
