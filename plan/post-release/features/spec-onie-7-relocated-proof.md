# Spec: onie-7 -- A QEMU proof that a relocated appliance boots, updates, recovers and grows

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | Sharing a disk with other partitions is added platform support; every device installed today owns its whole disk and is unaffected. |
| RFC gaps | - |
| Depends | The code of `spec-onie-5-stopped-install-recovery.md`, which only two of the four stops of the stopped-install leg need: the torn primary and the intermediate primary. Everything the other two stops and the other legs exercise is closed and on `main`: placement, the update and the reformat, the patched runtime with the re-targeted boot code, and `request system storage grow`. The order is to implement spec-onie-5, run this proof, then close both, because that spec closes only after its leg passed here |
| Phase | DESIGN |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent: `spec-onie-0-umbrella.md` (owner decision D-4). One of five children cut from the former onie-2 on 2026-11-29. Three are closed: `spec-onie-2-relative-partitions` (closed in `bdd0bceb30`), `spec-onie-4-update-in-place` (`4ede7a0cfd`) and `spec-onie-6-relative-runtime` (`eefaf626b7`). `spec-onie-5-stopped-install-recovery.md` is the other open one. AC, test, assumption and user story ids are the former spec's.

## Task

The four other children of the former onie-2 change how a Ze appliance lives on its disk: the running system finds its partitions relative to its boot partition (spec-onie-6), and placement lays, updates and recovers a run after another system's partitions (spec-onie-2, spec-onie-4, spec-onie-5). Their unit tests prove each piece. This spec proves the chain on a real boot: one new QEMU appliance proof, `./le test qemu installer-relocated`, places an image after two foreign partitions of the types ONIE gives a BIOS machine, boots it under BIOS and under UEFI, grows it, pushes a newer image to it, test-boots, and leaves the foreign partitions byte for byte. Its further legs update the installed run in place, resume a first install stopped in four ways, install over the boot partition ONIE's uninstall leaves, and refuse then accept the reformat of a persistent partition that cannot be used.

The proof is amd64 only. The switches this set targets are amd64 (umbrella decision D-1), and a legacy BIOS boot exists only on x86: on an arm64 host the harness gives every guest UEFI firmware, so a "BIOS" leg there would pass without running the boot code it is about. On a host or for an image of any other architecture the proof builds nothing and prints one SKIP line that names the architecture it needs and the one it found.

The proof is a direct action that a developer runs on purpose, shaped as `appliance-ota` and `appliance-storage` are. It has no `.ci` carrier, and no suite or scheduled job runs it ("How the proof is run" gives the reason). It boots the image's own kernel, so it needs no installer kernel. It stops before its first leg, with one SKIP line naming the cause, for any of five causes: the architecture of the host or of the image is not amd64, or QEMU, the x86 UEFI firmware, an image-build tool, or the cached runtime kernel the image embeds is absent. A pass line therefore always means that every leg ran, the UEFI one included. The existing installer and push proofs are rerun as the regression evidence for whole-disk devices.

The three closed specs left the QEMU evidence of these criteria to this proof, and spec-onie-5 leaves its own the same way. The AC ids are those specs' own unless the row says otherwise.

| Leg | Criteria it proves | From |
|-----|--------------------|------|
| BIOS and UEFI boot | AC-2 and AC-3 of this spec | spec-onie-6, whose runtime they boot |
| push and test-boot | AC-4 and AC-5 of this spec, and the outcome of AC-16 of spec-onie-6 (boot code re-targeted, disk signature and partition table kept, the device boots) for the 440 bytes `appliance push` sends. AC-16's own input, 446 bytes, is held by a unit test: see "The 446-byte input" | spec-onie-6 |
| growth | AC-6 of spec-onie-6 | spec-onie-6 |
| update | AC-8 and AC-23 of spec-onie-4 | spec-onie-4 |
| reformat | AC-28 of spec-onie-4 | spec-onie-4 |
| uninstalled | the boot clause of AC-25 of spec-onie-2 | spec-onie-2 |
| stopped install | AC-14 of spec-onie-5, the boot clauses of its AC-21 and AC-26, and the first case of its AC-27, each by a stop of its own: see "The four stops" | spec-onie-5, open |

### The four stops

Each stop starts from a fresh disk and ends with the resumed install booted under BIOS. The harness stops or tears a write through a disk of its own that implements `gptdisk.Disk`, so no product code learns of the proof. Both placements of a stop, the one that is stopped and the one that resumes it, pass the refusing reformat answer (`ReformatRefuse`): resuming a first install needs no acceptance, so a stop that resumed only under the accepting answer would hide a defect.

| Stop | How the first install is stopped | What resumes it | Needs the code of spec-onie-5? | Criterion |
|------|----------------------------------|-----------------|--------------------------------|-----------|
| before the last copy | The write of the persistent superblock sector fails; the primary table is whole | The same image | No: `Place` on `main` resumes it | AC-14 |
| other partition IDs | As the row above | The fourth image, whose partition IDs differ: see "The image with other partition IDs" | No: `Place` on `main` resumes it, and `Perform` writes the run's boot ID into the boot partition | the boot clause of AC-21, for one stopped attempt; its stop at every write is held by `TestPlaceResumesWithAnImageOfAnotherIdentity` of spec-onie-5 |
| torn primary | The primary header of the table writer's second step reaches the disk part way, at a length `Parse` refuses | The same image | Yes: `main` resumes from the backup and leaves the primary torn, so the kernel finds no partition | the boot clause of AC-26 |
| intermediate primary | The write after the table writer's second step fails, so the primary names the backup's entry array | The same image | Yes: `main` resumes and leaves the primary as it is. That device may boot, so the stop asserts the plan's record of the finished table and the primary's entry array at sector 2, not only the boot | the first case of AC-27 |

### The image with other partition IDs

The update leg and the second stop need an image whose four partition IDs differ from those on the disk. No setting of `ze-host appliance build` gives one. The packer makes the IDs from the `Hostname` of the gokrazy instance (`NewPackForHost`, `GPTPARTUUID`), and every appliance build takes that field from `deploy/appliance/ze/config.json`, where it is `ze` (`resolveBuildParentDir`, `instance.Prepare`). The appliance's name and its `identity.hostname`, which can be set apart from the name, reach neither. So every image Ze builds today carries the same four IDs.

The harness therefore gives the fourth image other IDs after it is built, everywhere the packer wrote them: the four entries in both copies of the partition table, with their checksums, and the root argument in the two command-line files of the boot filesystem, which `bootcode.FindRootArgs` finds. An ID keeps its length, its fixed prefix and its partition number, so only the eight digits of the hostname's hash change (`gptfixture.GokrazyGUID`), and to placement the image is one built under another hostname, which is what spec-onie-5 calls it. Placement accepts it through the checks it makes of every image (`parseImageEntries`, `validateImageBootRootArgs`). The image's signed statement no longer matches it, and nothing here reads that statement: this image is placed and never pushed.

### The 446-byte input

AC-16 of spec-onie-6 names `./le build gokrazy update`, which sends the first 446 bytes of the image. A device that runs an image Ze builds refuses that command, and the refusal is intended: `ota-push.md`, "Decisions", says that verifying devices judge every payload against the signed statement; `gokrazy-build-pins.md`, "Why a module cache is checked in", lists the check among the reviewed patches; and `appliance-ota` fails when a device accepts an unsigned `/update/root`. It is not a choice this spec leaves open. The code gives two reasons. The command sends no signed statement, and the device refuses the first payload it receives without one (`handleRoot`). A statement that Ze writes also records the size and digest of 440 bytes of boot code (`computeImagePartDigests`, which reads them through `readPushImage`), and `handleMBR` refuses a payload of another size. The handler takes 446 bytes only under a statement signed over 446 bytes, which no Ze command writes.

So this proof does not run that input. `TestPushHandlerWritesAtMost440BytesWhenRelocated`, carried in `relative-partitions-update.patch`, holds it: its 446-byte case signs such a statement and checks that the handler writes the re-targeted 440 bytes and keeps bytes 440 to 511. The push leg proves the same outcome on a booted device for the 440 bytes `ze-host appliance push` sends. AC-16's clause that the device boots after a 446-byte update has no proof, because no device that runs a Ze image reaches that state.

### How the proof is run

A direct action was chosen over a `.ci` carrier under `test/install/`. The proof builds four images and boots a guest fourteen times, and the `installer` suite has no budget of its own, so a carrier would be stopped at the default of 600 seconds. A larger budget would put that cost on every run of the suite. `ci-workflows.md` documents the same shape for `appliance-ota` and `appliance-storage`: manual proofs outside the scheduled populations, run for changes to the path they cover.

Nothing runs this proof regularly. That is the author's decision, not a question for Thomas: the two sibling proofs are run by hand, as `ci-workflows.md` documents, and this one follows them. A developer runs it for a change to placement (`internal/core/gptdisk`), to the boot-code re-targeting (`internal/core/bootcode`), to the gokrazy runtime patches or to the push path, and `ci-workflows.md` will say so. It is run on a native amd64 Linux host with KVM: the amd64 server of `ai/owner/machines.md`, on a commit of `main`, by a session that holds a server token (`ai/owner/tokens.md`). On the arm64 Mac it prints its SKIP line.

A nightly run, if one is wanted later, takes a job of its own in `qemu-nightly.yml`, on the amd64 runner. The job reuses the steps of `runtime-kernel-labs` that set up Go and the patched standard library, grant KVM access, restore, build and save the runtime kernel cache, and fill the gokrazy module cache. It adds the x86 UEFI firmware package and the image-build tools to the packages that job installs, and the runner needs the disk space given below.

| Cost | Figure | Basis |
|------|--------|-------|
| Images | 4: the base, one for the push, one for the test-boot, and one that is given other partition IDs | A device refuses a statement that is not newer than the last one it accepted, so each push needs an image newer than the one before. The update leg and the other-IDs stop share the fourth, because placement checks no statement |
| Disk space | about 17 GiB free in the temporary directory, or about 33 GiB with `ZE_INSTALL_KEEP=1`: an estimate, never measured | An image is 2 GiB by default (`image.size-bytes`), so the four take 8 GiB. A leg's disk is one image, the 130 MiB of foreign partitions and 512 MiB of room to grow, about 2.7 GiB. The proof removes each leg's disk when the leg ends, so at most two exist at once: the disk the BIOS, growth, push, test-boot and update legs share, and one other. The update leg copies the persistent partition out twice, about 1.5 GiB each. With `ZE_INSTALL_KEEP=1` all eight disks stay. The Go build cache is not counted |
| Guest boots, reboots included | 14: BIOS and growth 1, UEFI 1, push 2, test-boot 3 (the first is the cold start that proves the pushed boot code), update 1, the four stops 4, uninstalled 1, reformat 1 | Data Flow, steps 4 to 9 |
| Time | about 30 to 45 minutes with a warm Go cache: an estimate, never measured | `installer` and `installer-iso` took 5m49s and 4m43s when spec-onie-4 closed, each with fewer builds and boots. The first pass records its measured time on `qemu-integration.md` |

Each boot is bounded by the harness's boot timeout and each build by its build timeout, as in the sibling proofs.

The proof against ONIE itself, a disk whose entry 1 is ONIE's EFI system partition holding ONIE's loader, is `spec-onie-3-installer.md`'s.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `internal/le/README.md`, `docs/architecture/le-tooling.md`
  → Constraint: an action stays callable as Go and answers through the shared renderer; areas register.
- [ ] `docs/architecture/core-design.md`, "Command engine and composition roots"
  → Constraint: "Keep each action callable as Go."
- [ ] `docs/architecture/testing/qemu-integration.md`, `docs/architecture/testing/ci-workflows.md`, `docs/architecture/appliance/installer-initrd.md`, `docs/functional-tests.md`
  → Constraint: a skip is not a pass; `appliance-ota` is a manual appliance-delivery proof.
- [ ] `docs/architecture/appliance/gokrazy-build-pins.md`, `docs/architecture/appliance/ota-push.md`, `docs/architecture/appliance/onie-installer.md` ("Facts")
  → Constraint: a push ends in a kexec, so only a cold start proves boot code; a device takes only payloads a signed statement lists.

**Key insights:**
- The proof is one `leaction.Action` of the `test qemu` table, as `appliance-ota` is, so no switch over installer proof kinds learns it.
- The shared build steps answer a missing runtime kernel with an error, so the proof checks for it itself before it builds, or it would fail rather than skip on a machine that never built one.
- On amd64 the harness adds no UEFI firmware by itself: `qemuBase` leaves QEMU's own BIOS in place, and `launchOTAGuestMode` adds nothing to it. A UEFI leg that forgets the firmware boots BIOS and can still pass, so each boot asserts its firmware.
- On amd64 a reboot through gokrazy's update server is a kexec unless the request says `kexec=off`, so it runs neither the firmware nor the boot code (`gokrazy-build-pins.md`, "Facts", the row on the `/reboot` handler). Only a cold start of the guest proves boot code.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/test/qemu/actions.go`, `internal/le/test/qemu/register.go` - each proof is one `leaction.Action` of the `test qemu` table, with a `Verb`, the area's `Does`, a `Summary`, a `Why` and an `Answer` that is a Go function; `register.go` declares the whole area heavy (`leroot.RegisterHeavy`) and its answer shape once.
- [ ] `internal/le/test/qemu/install.go`, `internal/le/test/qemu/install_boot.go` - `InstallKind` names the four installer proofs, with three switches over it and one wrapper per kind in `actions.go`.
- [ ] `internal/le/test/qemu/install_iso.go` - `assertInstalledGrownDisk` is the check the installer proofs make of an installed disk. It compares partitions 1 to 3 with the image's by number (start, end, type and unique ID), checks that partition 4 starts where the image's does and fills the disk, and that its filesystem fills it. `assertInstallGPT`, which compares the first four entries by index, is called only by `install_test.go`. `installGPTEntries` lists a disk's entries.
- [ ] `internal/le/test/qemu/install_storage.go`, `internal/le/test/qemu/install_config_push_storage.go` - `installPerm` copies the fourth entry as the persistent partition. It has four callers in the first file and one, `configPushDisk`, in the second. `snapshotGPTAndPerm` also reads the fourth entry.
- [ ] `internal/le/test/qemu/dockerlab_command.go` - `dockerLabImageBoot` reads the first entry of the lab image.
- [ ] `internal/le/test/qemu/install_build.go`, `internal/le/test/qemu/appliance_kernel.go` - `buildImage` answers an error, not a skip, when the runtime kernel an image embeds is not in the cache (`requireCachedRuntimeKernel`).
- [ ] `internal/le/test/qemu/install_ota.go` - `executeApplianceOTA`: the manual proof that builds two images, boots the first on a larger disk and grows it, pushes the second with test-boot, and reboots into the previous slot. It also checks that the device refuses unsigned updates and replayed statements. It refuses, with an error and not a skip, a host that is not of the image's architecture. `otaGuest.await` returns only when the device reports a build timestamp other than the one given and answers over SSH. `launchOTAGuestMode` starts the guest with `qemuBase(true)`, which on amd64 adds no firmware argument; `launchOTAGuest` and `install_config_push.go` call it.
- [ ] `internal/component/host/dmi_linux.go` - the DMI view of `show host` reports the firmware's vendor as `bios-vendor`, read from the kernel's DMI files.
- [ ] `internal/appliance/push_image.go`, `internal/appliance/statement.go`, `internal/le/build/gokrazy/gokrazy.go`, `third_party/gokrazy/patches/signed-update.patch`, `third_party/gokrazy/patches/relative-partitions-update.patch` - what each sender of the `mbr` stream sends and what a signed device accepts ("The 446-byte input").
- [ ] `internal/le/test/qemu/install_storage_grow.go` - `executeApplianceStorage`: boots an image on a larger disk, reads the ungrown storage from `show doctor` and `show host | storage`, runs `request system storage grow` twice, and checks the sizes again after a reboot. It skips without QEMU.
- [ ] `test/install/qemu-iso.ci` - runs `./le test qemu installer-iso` in the foreground under `./le test functional installer`, expecting exit 0 and `INSTALL-ISO-QEMU: (PASS|SKIP)`.

**Behavior to preserve:**
- The four existing installer proofs and `appliance-ota` run as before.

**Behavior to change:**
- `assertInstalledGrownDisk` compares Ze's run wherever it starts, and `installPerm` takes the persistent entry's number.
- `launchOTAGuestMode` takes the firmware arguments of the guest; its callers today pass none and start the guests they start today.
- A new appliance proof, `installer-relocated`, is added beside `appliance-ota` and `appliance-storage`. It runs no installer.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The push proof | `internal/le/test/qemu/install_ota.go` `executeApplianceOTA` (`./le test qemu appliance-ota`) | Proves a real push, reboot and previous-slot recovery on a whole-disk device | extends: it is the regression evidence for AC-1, and the relocated proof reuses its push and test-boot steps |
| The growth proof | `internal/le/test/qemu/install_storage_grow.go` `executeApplianceStorage` (`./le test qemu appliance-storage`) | Proves the growth of a whole-disk device: the doctor's report before and after, the command run twice, the sizes after a reboot | does not change it: the relocated proof has no installer step, so its growth leg runs the same command on the booted device and reuses this proof's checks of the answers |
| Installed-disk assertion | `install_iso.go` `assertInstalledGrownDisk` | Compares partitions 1 to 3 with the image's, and checks that partition 4 and its filesystem fill the disk | extends: it takes the entry Ze's run starts at, and compares each start and end less the run's shift. The whole-disk proofs pass entry 1, whose shift is zero, so they check what they check today |
| The older layout assertion | `install_iso.go` `assertInstallGPT` | Compares entries 1 to 4 by index; only its own unit test calls it | does not apply: no proof uses it, and it is not changed |
| The harness's other readers of a disk's entries | `install_storage.go` `installPerm`, `snapshotGPTAndPerm`; `install_boot.go` `runHTTPReinstallAndGuardLegs`; `dockerlab_command.go` `dockerLabImageBoot` | The first three take the fourth entry as the persistent partition; `dockerLabImageBoot` takes the first entry of the docker-host lab image | `installPerm` extends: it takes the persistent entry's number, so the update leg reads the right partition through `writePermTestFile` and `assertPermTestFile`, and its five callers today pass `gptdisk.PersistentPartition`. The others do not apply: `snapshotGPTAndPerm` and the reinstall legs read whole-disk installs, where that number is right, and `dockerLabImageBoot` reads an image the packer wrote |
| Installer proof kinds | `install.go` `InstallKind`, its three switches, and one wrapper per kind in `actions.go` | Names the four installer proofs as an enumeration | does not apply: the enumeration is read by more than switches (`kernelSkipReason`, `toolSkip`, `install_boot.go`'s boot arguments, and the appliance-delivery actions seed their options with `InstallKindHTTP`), and the relocated proof needs none of those per-kind facts. It is its own action, as `appliance-ota` is: it seeds its options with `DefaultInstallOptions(InstallKindHTTP)` for the shared build steps and runs its own steps, so no switch over kinds learns it |
| The `.ci` carrier of a QEMU installer proof | `test/install/qemu-iso.ci` | Runs a proof under `./le test functional installer`, expecting its pass or skip line | does not apply: the proof is a direct action, as `appliance-ota` is, because its cost does not fit the suite ("How the proof is run") |
| The architecture guard of a test | `internal/test/runner/needs_arch.go` (`option=needs-arch`); `executeApplianceOTA` and `executeApplianceStorage`, which compare the image's architecture with the host's | The option skips a `.ci` on another host, with a line naming both architectures; the two actions return an error | does not apply as an option, because there is no `.ci` to carry it. The action makes the check itself, before any other: it prints one SKIP line naming amd64 and the architecture found, whether the host's or the image's (`ZE_INSTALL_ARCH`) is the one that differs, and exits 0 |
| UEFI firmware of a guest | `install_iso.go` `findUEFIFirmware`, `isoFirmwareArgs`; `install_ota.go` `launchOTAGuestMode` | The first two find the firmware and build its QEMU arguments with a private variable store; `bootTargetSSHWithCheck` uses them for the ISO kind only. `launchOTAGuestMode` adds none on amd64 | extends: `launchOTAGuestMode` takes the firmware arguments, and the UEFI leg passes those of the first two. Every other leg passes none and boots QEMU's own BIOS |
| Firmware evidence from a guest | `internal/component/host/dmi_linux.go`, through `show host \| dmi \| json` | Reports the firmware's vendor as `bios-vendor` | extends by use: the proof reads it over SSH after every boot and reboot |
| A disk with ONIE's BIOS partitions | `internal/test/gptfixture` `WithForeign`, `Layout.Write`, `TypeGRUBBoot`, `TypeONIEBoot`; `ONIEBIOS` | `WithForeign` lays the entries it is given, of any size, and leaves the free sectors asked for after them. `ONIEBIOS` calls it with two small entries, 64 and 128 sectors, for the unit tests and the installer's refusal leg | extends by use: the proof calls `WithForeign` with the two types at ONIE's real sizes, 2 MiB and 128 MiB, and fills both partitions with known bytes, so that a changed byte shows. `ONIEBIOS` does not apply: Ze's run would start at sector 2240, and the device's `bootPartitionShift` refuses a boot partition that starts before sector 8192, so the push would fail for the fixture's reason |
| An image's partition IDs | `packer.go` `NewPackForHost`, `GPTPARTUUID`; `internal/appliance/kernelargs.go` `resolveBuildParentDir`; `internal/core/bootcode` `FindRootArgs`; `gptfixture.GokrazyGUID` | The packer makes the IDs from the instance's `Hostname`, which is the same for every appliance build. `FindRootArgs` finds the boot ID in the two command-line files. `GokrazyGUID` makes an ID for any hash | extends by use: the harness gives a built image other IDs with the last two ("The image with other partition IDs"). The build is not changed |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Before you write code in a subsystem | the door every change reads | "3. Grep for the pattern that already exists before you design one" | agrees | The proof is one more row of the existing action table, shaped as `appliance-ota` |
| `docs/architecture/testing/qemu-integration.md` | Appliance image update and recovery | `// Design:` page of `install_ota.go`, `install_iso.go`, `install_storage.go`; a page this spec modifies | "`./le test qemu appliance-ota` is a manual deployment proof. It builds two named" | agrees | The relocated proof is a manual deployment proof of the same kind: it builds its own images, boots their own runtime kernel and needs no installer kernel. The section gains its description beside `appliance-ota` and `appliance-storage` |
| `docs/architecture/testing/qemu-integration.md` | Appliance SSH configuration publication | `// Design:` page of `install_config_push.go`, whose guest start and disk read this spec changes | "gokrazy's default reboot is a kexec, which resets nothing, so `-no-reboot` would never exit." | agrees | The proof takes no push's reboot as evidence for boot code: it stops the guest and starts it again cold. `appliance-config` keeps its own guest start and disk read, because its calls pass today's values |
| `docs/architecture/testing/qemu-integration.md` | Facts | an unverified fact the firmware check rests on (A-18, AC-41) | "In an amd64 QEMU guest that runs Ze's runtime kernel, the kernel's DMI file `bios_vendor`, which `show host` reports as `bios-vendor`, holds `SeaBIOS` when QEMU was given no firmware argument, and another name, not empty, when the guest was started by the x86 UEFI firmware; a kernel started by a kexec reboot reads the same name as the kernel before it." | agrees | The assertion of AC-41 is written from this row, after the first BIOS boot, the first UEFI boot and the first kexec reboot showed the values. Quoted under "Choices for Thomas"; A-18 stays unvalidated until then |
| `docs/architecture/appliance/installer-initrd.md` | What is proven and what is not | anchored to `install_iso.go`, `actions.go` | "The QEMU install gates self-skip without an operator-supplied installer kernel" | agrees | The install gates are the proofs that boot the installer, and `ZE_INSTALL_KERNEL` is the kernel they boot it with. The relocated proof boots no installer, whatever its name begins with: it places an image on a disk itself and boots the image's own kernel, as `appliance-ota` and `appliance-storage` do. So the sentence stays true of every gate it is about, and the page is not changed. The section's rule that a skip is not a pass is kept: the proof is listed with no recorded pass until one is run |
| `docs/architecture/appliance/iso-installer.md` | Decisions | anchored to `install_iso.go`, `actions.go` | "Disk safety, checksum validation, and success marking are shared concerns." | agrees | The proof changes nothing the ISO mode writes; its layout assertion still checks the ISO install at entry 1 |
| `docs/architecture/core-design.md` | Command engine and composition roots | `// Design:` page of `actions.go` | "Keep each action callable as Go." | agrees | The proof is one `leaction.Action` added to the `test qemu` table, and nothing outside that package is edited for it. Its `Answer` is a Go function that runs the proof and returns its report; the area's shared renderer prints it. It declares a `Summary` of at most 60 characters, "test an appliance boots beside other partitions", and a `Why` that names its legs and its skip causes. `register.go` declares the whole area heavy, so the dispatcher takes one job slot for it as for its siblings |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | the fact the cold start of the push leg rests on (AC-4); the page is anchored to `actions.go` | "On amd64 the pinned runtime's `/reboot` handler reboots by kexec unless the request's form value `kexec` is `off`, and restarts the machine when the kexec fails; on every other architecture it restarts the machine whatever the request says. The updater's `Target.Reboot` sends `kexec=off` only for a caller that passes `WithKexec(false)`, and `ze appliance push` passes no option, so the reboot that ends a push asks for a kexec." | agrees | The reboot that ends the push runs neither the firmware nor the boot code, unless the kexec fails, so the push leg adds a cold start and only that start proves the boot code |
| `docs/architecture/appliance/ota-push.md` | Decisions | the page of the push the proof runs, and of the statement a device asks for | "verifying devices judge every payload against the signed statement" | agrees | The push leg sends each image with its signed statement, as `ze-host appliance push` does. The device's refusal of `./le build gokrazy update`, which sends none, is this decision at work ("The 446-byte input") |
| `docs/architecture/testing/ci-workflows.md` | Where each suite runs | anchored to `actions.go`; a page this spec modifies | "`./le test qemu appliance-ota` is a manual appliance-delivery proof, outside" | agrees | This set changes the appliance update path, so that proof is run and is AC-1's evidence, as the page says. The relocated proof is manual in the same sense: a direct action with no `.ci` carrier, which no scheduled job calls. The page gains one paragraph beside those of `appliance-ota` and `appliance-storage`: the changes it is run for, the host it needs and its five skip causes |
| `docs/architecture/testing/interop.md` | The suites, one per protocol area | anchored to `actions.go` | | silent | The page covers the Docker interop suites; this spec adds a QEMU appliance proof and no interop scenario |
| `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` | Why the codec was written from the RFC tables alone | anchored to `actions.go` | | silent | The page covers VRRP; it is linked only through the shared QEMU action table |
| `docs/functional-tests.md` | Install Tests (`test/install/`) | the page of the tests under `test/install/` and of the QEMU installer actions | "The QEMU actions self-skip with one visible line when the operator-supplied" | agrees | The sentence is about the four actions the section lists, each of which boots the installer. The relocated proof boots no installer and is not one of them, as `appliance-ota` and `appliance-storage` are not, so the page is not changed |
| `docs/functional-tests.md` | Install Tests (`test/install/`) | the same page | "carries `option=needs-arch:value=arm64` and reports SKIP on any other host, with" | agrees | The rule governs what a suite runs: its paragraph opens with "so the suite tests a target arch only on a CPU of that arch", the option is a line of a `.ci`, and its example is a `.ci`. The relocated proof is a direct action that no suite runs, so there is no `.ci` to carry the option. The action still answers as the rule wants: on another host or image architecture it prints one SKIP line whose reason names both |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now." | agrees | This spec configures no feature, programs no data plane and touches no filter chain; it reaches this page only because it adds a proof to le's QEMU action table |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | The same: no feature is configured |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP. The `ze:backend` annotation of `flow-offload` is deleted with theirs; `flow-offload` stays refused on VPP because VPP has no flowtable and the `flowtable` list keeps its `ze:backend "kernel"` annotation." | agrees | The same: no feature is configured |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`, and each defaults to `kernel`; the `fib` blocks already name `kernel` and `vpp`. The plane a registration declares and the value a `ze:backend` annotation names are the same word. A second implementation on the same plane, such as eBPF, takes a value of its own when it exists. In Thomas's words (voice-transcribed): "should tc and netfilter be renamed to kernel? so we have vpp and kernel?", then "please do it"." | agrees | The same: no data-plane selector is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`). Ze automatically appends `next-hop auto` at the end of the export chain when no earlier export filter has already set a next-hop outcome (`self`, `unchanged`, or an explicit address), so ordinary eBGP rewrites to self while iBGP and route-server clients preserve the received next hop. In Thomas's words (voice-transcribed): "I would think that all the rewrite should be in the prefix export and not under configuration. I believe we should automatically add to the export prefix list the auto at the end of the list if not defined with something else. So if no one, for example, used a self or unchanged, we should automatically change it on eBGP. Because otherwise we have two ways to modify packets on the way out to the peer.", then "Unify into the export chain it is the way I want it."" | agrees | The same: no filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | The same: no filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs or a `pkg/plugin/rpc.FilterInsertion` tail extension. Config loading appends `next-hop:auto` at the tail of every export chain unless an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto` is already present, leaving `Policy.Configured()` false for unconfigured chains; operators override via `next-hop:unchanged`, and `inactive:next-hop:auto` is refused. Selected by Thomas on 2026-11-23 ("Option A: Built-in BGP engine step appended at config compile time (like loop-detection; zero RPC; override via next-hop:unchanged, no inactive:next-hop:auto)")." | agrees | The same: no filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset. For a whole-UPDATE raw override (`wireOverride`), Ze compares each emitted next-hop field against the received UPDATE (matching `forward_med.go` provenance): trailing `auto` is skipped only when the raw override changed the next-hop bytes or an earlier chain member already selected `unchanged`/`self`/explicit. Selected by Thomas on 2026-11-23 ("Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the raw override changed the next-hop bytes or an earlier member set unchanged/self")." | agrees | The same: no filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | The same: no filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `modify { set { next-hop ... } }`) apply uniformly to both forwarded and locally originated routes. Selected by Thomas on 2026-11-23 ("Option A: Trailing next-hop:auto applies to forwarded routes only (preserves static/ExaBGP/API explicit next-hop); explicit next-hop:self / modify next-hop applies to both forwarded and originated routes")." | agrees | The same: no filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason so `\| implied` displays every extra chain member alongside the operator's written filter list. In Thomas's words (2026-11-23): "Can you make sure that \| implied show the extra chain members when it displays the filter ?"." | agrees | The same: no filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | agrees | This set adds no service configuration. Its one new failure, a boot ID no disk carries (AC-11 of spec-onie-6), happens in the runtime before `ze start` exists as a process and already stops the boot today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch." | agrees | This spec configures no feature, programs no data plane and touches no filter chain |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | The same: no service is added or classed |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | The same: no plugin is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | The same: no plugin is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | The same: no plugin is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock `r.mu`" | agrees | The same: the BGP reactor is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's session under the reactor lock `r.mu`" | agrees | The same: the BGP reactor is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | The same: no BGP peer is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | The same: no BGP peer is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | The same: no firewall is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | The same: no route is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | The same: no authorization profile is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | The same: no prefix list is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | The same: no BGP session is touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | This spec runs no ExaBGP comparison; it reaches the page only through the shared QEMU action table |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | The same: no interop fixture or helper is touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires (`Suite.KernelCapabilities` unioned with selected `ScenarioPlan.KernelCapabilities`); suites whose selected scenarios require none run without unrelated kernel features (such as SRv6 or IPsec)" | agrees | The relocated proof is a QEMU appliance proof, not a Docker interop suite, and it declares no kernel capability |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (A-3, AC-3) | "UEFI firmware on the Dell switches boots the removable-media path from an EFI system partition that is not the first GPT entry." | agrees | On a UEFI disk that ONIE laid out, Ze's boot partition is a second system partition at entry 3 or later, and the relocated image boots only if the firmware starts the loader there. The UEFI leg proves it for QEMU's firmware only. Quoted under "Choices for Thomas"; A-3 stays unvalidated until that leg passes |
| `docs/architecture/appliance/onie-installer.md` | Facts | the layout of the test disk (AC-2) | "On a BIOS machine with a GPT disk, ONIE's own installer creates GRUB-BOOT as partition 1 (2 MiB) and ONIE-BOOT as partition 2 (128 MiB)." | agrees | The disk's two foreign entries have this order and these sizes |
| `docs/architecture/appliance/onie-installer.md` | Facts | the first sector of the test disk's entry 1 (AC-2) | "In every disk layout, ONIE's own installer starts its first partition at sector 2048: the EFI system partition under UEFI (`uefi_esp_start=2048`), GRUB-BOOT on a BIOS machine with a GPT disk (`grub_boot_start=2048`), and ONIE-BOOT on a BIOS machine with an MSDOS disk (`onie_boot_start=2048`)." | agrees | GRUB-BOOT starts at sector 2048 on the test disk. That ONIE-BOOT follows it with no gap is the fixture's own choice, since no row says it of a BIOS disk |
| `docs/architecture/appliance/onie-installer.md` | Facts | the type of entry 1 (AC-2, AC-3) | "ONIE recognizes GRUB-BOOT by the GPT type GUID 21686148-6449-6E6F-744E-656564454649 and its EFI system partition by C12A7328-F81F-11D2-BA4B-00A0C93EC93B, and formats ONIE-BOOT as ext4 (`onie_boot_fs_type="ext4"`)." | agrees | Entry 1 has the GRUB-BOOT type, so Ze's boot partition is the disk's one EFI system partition. The proof holds no filesystem in either foreign partition: it fills them with known bytes, because it checks that they survive and starts nothing from them |
| `docs/architecture/appliance/onie-installer.md` | Facts | the type of entry 2 (AC-2, AC-3) | "The ONIE-BOOT partition carries the GPT type GUID 7412F7D5-A156-4B13-81DC-867174929325 and the label `ONIE-BOOT`, and ONIE mounts it on `/mnt/onie-boot`. ONIE's own installer writes that label in two places: as the GPT partition name of the entry (`sgdisk --change-name`, in `create_gpt_partition`), and as the volume label of the ext4 filesystem it makes on the partition (`mkfs.$onie_boot_fs_type -Fq -L $onie_boot_label`, in `install_image`). An MSDOS disk has no partition name, so there the label is the filesystem's alone." | agrees | Entry 2 has this type and this partition name |
| `docs/architecture/appliance/onie-installer.md` | Facts | the disk the uninstalled leg starts from (AC-25 of spec-onie-2) | "The boot partition of an appliance image carries the EFI System type GUID, so ONIE's uninstall keeps it and deletes the image's two root slots and its persistent partition." | agrees | The leg deletes those three entries and leaves the boot partition |
| `docs/architecture/appliance/on-device-installer.md` | Facts | the two inputs of AC-16 of spec-onie-6 | "`ze appliance push` sends the first 440 bytes of the image as boot code, and `gok update` sends the first 446." | agrees | The push leg proves the 440 bytes on a booted device; a unit test holds the 446 ("The 446-byte input") |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le test qemu installer-relocated`, typed by a developer. No suite calls it.

### Transformation Path
1. The proof seeds its options with `DefaultInstallOptions(InstallKindHTTP)` and checks its prerequisites before it builds anything, in this order: the host's and the image's architecture are both amd64, QEMU, the x86 UEFI firmware, the image-build tools, and the cached runtime kernel the image embeds. The first one missing prints one SKIP line and the whole proof stops with exit 0; for the architecture, that line names amd64 and the architecture found. The UEFI firmware is a prerequisite of the whole proof, not of one leg, so no pass line can hide a UEFI leg that did not run. A pre-built image (`ZE_INSTALL_IMAGE`) is refused with an error, as `appliance-ota` refuses it.
2. It builds the four images of "How the proof is run" with the shared build steps, each newer than the one before. All four are built from one appliance, and the harness then gives the fourth other partition IDs ("The image with other partition IDs"). The build on `main` gives every persistent superblock `metadata_csum`.
3. It lays a disk with `gptfixture.WithForeign`: GRUB-BOOT, 4096 sectors from sector 2048, and ONIE-BOOT, 262144 sectors from sector 6144, the types and sizes ONIE gives a BIOS machine (rows of `onie-installer.md`, "Facts"), then free space for the image and 512 MiB of growth. It fills both partitions with known bytes. It places the base image after them with `gptdisk.Place`, the refusing reformat answer and the EFI System boot type, then `gptdisk.Perform`. Ze's run starts at sector 268288, so its shift from the packer's sector 8192 is 260096. It writes to the first sector the 440 bytes of boot code `Perform` returns, re-targeted by that shift with `bootcode.Retarget`. It hashes the foreign partitions. Every later placement passes the refusing answer too, except the second one of the reformat leg.
4. The UEFI leg boots a copy of that disk under the x86 UEFI firmware, where Ze's boot partition at entry 3 is the disk's one EFI system partition. The copy's 440 bytes of boot code are zeros, so a guest that fell back to legacy BIOS could not start. The BIOS leg boots the disk itself with no firmware argument, so under QEMU's own BIOS. Each checks that the persistent partition is mounted from the fourth of the run and that `show version` answers over SSH.
5. The growth leg, in the BIOS leg's guest, runs `request system storage grow` and checks that the persistent partition grew to the disk's last usable sector. The guest is then stopped, because the later legs compare the partition table and growth changes it.
6. The push leg records the first sector and both copies of the partition table, boots the disk, pushes the second image with `ze-host appliance push`, and waits for a build timestamp other than the base image's. It stops the guest and checks the disk: the 440 bytes of boot code equal the second image's, re-targeted by the run's shift; the disk signature, the rest of the first sector and both table copies are as recorded. The reboot that ends a push does not prove the pushed boot code: on amd64 gokrazy reboots by kexec, which loads the next kernel without the firmware or the boot code. So the next start of the stopped guest, a cold one under BIOS, must report the second image's timestamp, and that start is the boot AC-4 requires. The test-boot leg goes on in that guest: it pushes the third image with test-boot, waits for its timestamp, reboots without confirmation, and requires the second image's timestamp back.
7. The update leg writes a file to the persistent partition of the stopped disk, places the fourth image on it, performs the plan and writes the re-targeted boot code. It boots, requires the fourth image's build timestamp, checks that the four partition IDs are those the disk had and differ from the image's, and reads the file back. The persistent superblock that placement reads there is one the kernel wrote again at the device's read-write mount. The stopped-install leg then runs the four stops of "The four stops", each on a fresh disk: it stops or tears the first install, checks the state the stop is meant to leave, runs placement again, checks the plan's record of what it resumed and of the table it wrote, performs that plan whole and boots the result.
8. The uninstalled leg takes an installed disk, deletes the entries of the run's two root slots and its persistent partition, leaving its boot partition as ONIE's uninstall does, places the base image again, checks that four entries stand from the first sector the boot partition had, and boots the result.
9. The reformat leg zeroes the superblock sector of an installed run's persistent partition, places the image with the refusing answer and sees the typed refusal and the whole disk unchanged, then with the accepting answer performs the plan, boots, and finds the persistent partition holding the image's filesystem.
10. After every boot and reboot the proof reads the firmware's vendor from the guest and compares it with the one its leg must show. The two values are expected and not yet observed: SeaBIOS under QEMU's own BIOS, another name, not empty, under the UEFI firmware (A-18). The implementer reads both from the first boots before writing the comparison. After every leg the foreign partitions hash as before. The proof prints one pass line with each leg's evidence.

### Firmware of each leg

The `bios-vendor` values below are the expected ones of A-18, which no guest has shown yet.

| Leg | Firmware | Evidence |
|-----|----------|----------|
| UEFI | the x86 UEFI firmware `findUEFIFirmware` finds | The disk's boot code is zeros, so legacy BIOS cannot start it; `bios-vendor` is not empty and is not SeaBIOS |
| BIOS, growth, push, test-boot, update, the four stops, uninstalled, reformat | QEMU's own BIOS on amd64, with no firmware argument | `bios-vendor` is SeaBIOS, after every boot and reboot. After a kexec reboot it should still name the firmware of the last cold start, which the first reboot of the push leg settles |

### The break that turns each leg red

The implementer applies each break, shows the red it causes, and restores the file from a saved copy. No break is committed.

| Leg | Break | Red it must cause |
|-----|-------|-------------------|
| every leg, the firmware | Start one BIOS leg with the UEFI firmware arguments | `bios-vendor` is not SeaBIOS |
| BIOS | Write the image's boot code without `bootcode.Retarget` | The guest never answers |
| UEFI | Start the leg without the firmware arguments | The guest never answers, because the boot code is zeros |
| growth | Leave out the grow command | The persistent partition does not reach the last usable sector |
| push | Leave out the push | The build timestamp never changes |
| push, the re-targeting | Make the handler of the runtime patch write the received bytes unchanged | The boot code on disk differs from the re-targeted code; with that check left out as well, the cold start after the push never answers. The kexec reboot alone stays green, which is why the cold start is required |
| push, the kept bytes | Change one byte of the disk signature after the push | The first sector differs from the recorded one |
| test-boot | Push without test-boot | The last reboot comes back on the third image |
| update | Place the base image instead of the fourth | The build timestamp is not the fourth image's |
| update, the identity | Make `Perform` keep the image's own boot ID | The kernel finds no root and the guest never answers |
| stop before the last copy | Make `Place` read this disk's first-install mark as a foreign one | Placement refuses instead of resuming, because the stop passes the refusing answer |
| stop, other partition IDs | Make `Perform` keep the image's own boot ID | The guest never answers |
| stop, torn primary | Remove spec-onie-5's rewrite of the primary | The plan records no table write, and the kernel finds no partition |
| stop, intermediate primary | Remove spec-onie-5's finish of the table | The plan records no table write, and the primary's array is not at sector 2 |
| uninstalled | Leave the two root entries in the table | The state check before placement fails: more than the boot entry is left |
| uninstalled, the placement | Make `Place` treat the lone boot partition as another system's | Placement refuses with `ErrForeignZePartition` and lays no run: the lone boot partition carries the base image's own boot ID, and `checkNoDuplicateImageGUIDs` lets that pass only for a disk judged `LayoutLoneBoot` |
| reformat, the refusing answer | Make `Place` ignore the refusing answer | No refusal is returned |
| reformat, the accepting answer | Make the plan of an accepted reformat leave the persistent partition out (`WritePersistent` false) | The superblock sector still holds the reformat mark, so the persistent partition does not hold the image's filesystem |
| every leg, the foreign partitions | Change one byte of a foreign partition after the leg | The hash differs |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Harness ↔ QEMU guest | the disk image, the serial console and SSH | No |
| Harness ↔ device | `ze-host appliance push` over the push protocol | No |

### Changed-Wire Census

**Search evidence:** the wire this spec touches is the on-disk GPT as the harness writes and reads it. `installGPTEntries`, `installPerm`, `assertInstallGPT` and `assertInstalledGrownDisk` were searched in the Go files under `internal/le`. Outside tests, `installGPTEntries` is called by `assertInstallGPT`, `installPerm`, `snapshotGPTAndPerm`, `runHTTPReinstallAndGuardLegs` and `dockerLabImageBoot`; `installPerm` by `install_storage.go` and `install_config_push_storage.go`; `assertInstalledGrownDisk` by `install_iso.go` and `install_boot.go`; `assertInstallGPT` by nothing. The name `appliance-ota` was searched in the Go under `internal/` and `cmd/` and in `.github/workflows`: only the area's action table, `install_ota.go` and two of its tests name it. Positive control: the search finds `assertInstallGPT`'s unit test in `install_test.go`. This spec changes no wire of the product.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| GPT | writer | the relocated proof's disk, which lays two foreign entries and calls placement (new) | new | new: a test disk only |
| GPT | writer | the relocated proof's rewrite of the fourth image's partition IDs, in both table copies (new) | new | new: a test image only |
| GPT | reader | `assertInstalledGrownDisk` | `install_iso.go`: compares partitions 1 to 3 and checks partition 4 | changed: takes the entry Ze's run starts at; the whole-disk proofs pass 1 |
| GPT | reader | `installPerm` | `install_storage.go`: takes index 3 | changed: takes the persistent entry's number; its callers today pass `gptdisk.PersistentPartition` |
| GPT | reader | `snapshotGPTAndPerm`, `runHTTPReinstallAndGuardLegs` | `install_storage.go`, `install_boot.go`: take index 3 | preserved: they read whole-disk installs |
| GPT | reader | `assertInstallGPT` | `install_iso.go`: compares indexes 0 to 3 | preserved: only its unit test calls it |
| GPT | reader | `dockerLabImageBoot` | `dockerlab_command.go`: takes index 0 | preserved: it reads the packer's own lab image |

### Integration Points
- The proof calls `gptdisk.Place`, `gptdisk.Perform` and `bootcode.Retarget`, and runs the push and growth commands as a user runs them.
- A change to the ISO and PXE installers, not committed when this was written on 2026-12-22, adds a leg to `install_boot.go` (`runOtherSystemLeg`) that calls `assertInstalledGrownDisk`. Whichever lands second gives that call the new parameter.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The proof reaches placement and the runtime through the functions and commands their callers use |
| No unintended coupling (components stay isolated) | Yes | The proof is le code; shipped code never imports it |
| No duplicated functionality (extends existing, does not recreate) | Yes | It reuses `appliance-ota`'s push and test-boot steps and the shared build steps |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No wire encoding path is touched |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | The proof is one `leaction.Action` of the `test qemu` table, which the area registers with `leroot.RegisterActions` (AC-12) |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The search for `appliance-ota` found only the area's own table and files, so the new action is one row |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-3 | UEFI firmware boots the removable-media path from a system partition that is not the first GPT entry | One unverified fact, a row of `onie-installer.md`, "Facts", quoted under "Choices for Thomas". The UEFI specification's section on removable media was not read (uefi.org refused the fetch on 2026-11-28) and no Dell unit was tried | A UEFI device needs a firmware boot entry, which `spec-onie-3-installer` writes in any case | The UEFI leg, for the firmware QEMU runs, on a disk whose foreign entries are of the GRUB-BOOT and ONIE-BOOT types; a disk whose entry 1 is ONIE's EFI system partition, and a UEFI install on the S5232F-ON, are `spec-onie-3-installer.md`'s | unvalidated |
| A-18 | In the guest, `bios-vendor` of the DMI view of `show host` reads SeaBIOS under QEMU's own amd64 BIOS, and something else, not empty, under the x86 UEFI firmware; a kexec reboot does not change it | One unverified fact, the row of `qemu-integration.md`, "Facts", quoted under "Choices for Thomas". `dmi_linux.go` reads the field; the value each firmware writes was not observed, and whether Ze's runtime kernel exposes the DMI files was not checked | The assertion needs another source in the guest or on the serial log. The UEFI leg stays sound without it, because its disk has no boot code for a BIOS to run | The first boot of the BIOS leg and of the UEFI leg, and the first kexec reboot, whose values the implementer records on that row before writing the assertion | unvalidated |

### Risks
The risks of what the proof exercises are the other children's (R-1 to R-3, R-6, R-8 and R-11 in spec-onie-6; R-4, R-14 and R-15 in spec-onie-2; R-7, R-9, R-12 and R-17 in spec-onie-4; R-5, R-10 and R-16 in spec-onie-5). A skip is not a pass: `qemu-integration.md` lists the proof with no recorded pass until one is run.

| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-18 | No suite runs the proof, so a later change to placement, the runtime patches or the push path can break a relocated device unseen | None before the next manual run | Accepted by the author, as for the two sibling proofs. `ci-workflows.md` names the changes that owe a run, as it does for `appliance-ota`; "How the proof is run" says what a nightly job would take |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A proof that cannot go red, or one that is red for a harness reason; no shipped behaviour |
| How is it reverted? | A commit revert |
| Who else touches this path? | Every QEMU installer proof in `internal/le/test/qemu`, and `appliance-ota`, `appliance-storage` and `appliance-config`, whose guests start through `launchOTAGuestMode` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A relocated image boots under BIOS | → | patched `rootdev`, re-targeted boot code | `./le test qemu installer-relocated` (BIOS leg) |
| A relocated image boots under UEFI | → | patched `rootdev` | `./le test qemu installer-relocated` (UEFI leg) |
| `ze-host appliance push` to a relocated device | → | the patched `/update/mbr` and `/update/root` handlers | `./le test qemu installer-relocated` (push leg) |
| `./le test qemu installer-relocated` on a host or for an image that is not amd64 | → | the action's architecture check | `TestRelocatedProofSkipsOffAMD64` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A whole-disk device built from this work | It boots, mounts the persistent partition and answers `show version` over SSH (`./le test qemu installer`, `installer-iso`); it takes a push, reboots into the new image and recovers its previous slot (`./le test qemu appliance-ota`); and the re-targeting the push handler applies to it is the identity (`TestRetargetIsIdentityAtZeroShift`, spec-onie-6) | All of today's behaviour survives, because the base is entry 1, the shift is zero and every derived number equals today's |
| AC-2 | An image placed, with the EFI System boot type, after two foreign partitions of the GRUB-BOOT and ONIE-BOOT types (21686148-6449-6E6F-744E-656564454649 and 7412F7D5-A156-4B13-81DC-867174929325, the layout ONIE gives a BIOS machine), booted under legacy BIOS | The device boots, mounts the persistent partition from the fourth of its run, and answers `show version` over SSH | The two foreign partitions survive byte for byte, which is the purpose |
| AC-3 | The same disk booted under UEFI, where Ze's boot partition at entry 3 is the disk's one EFI system partition, since neither foreign entry is of that type | Same outcome as AC-2: QEMU's UEFI firmware starts the removable-media loader of an EFI system partition that is not the first entry, and the patched runtime finds the run from entry 3. This proves A-3 for QEMU's firmware only; a disk as ONIE lays it under UEFI, whose entry 1 is ONIE's own EFI system partition, is `spec-onie-3-installer.md`'s | Same |
| AC-4 | A push of a newer image to the relocated BIOS device, then its reboot, then a cold start under BIOS | After the reboot and again after the cold start, which alone runs the pushed boot code, the device reports the pushed image's build timestamp, which differs from the one before; the 440 bytes of boot code on disk are the pushed image's, re-targeted by the run's shift, so they name sectors inside Ze's boot partition; the four-byte disk signature, the rest of the first sector, and both copies of the partition table are byte for byte those recorded before the push | The foreign partitions, the disk signature and the partition table survive, as the push contract requires. The first sector's 440 bytes of boot code do not: a push rewrites them, as it does today |
| AC-5 | A push with test-boot to a relocated device, then a second reboot without confirmation | The device boots the new slot once and returns to the old slot, as a whole-disk device does: it reports the test-booted image's build timestamp, then the one it reported before the push | The old root slot survives until the switch is confirmed |
| AC-12 | The relocated proof is added to the QEMU harness | It is its own registered `test qemu` action, one row of the area's table with a Go function as its answer, a summary of at most 60 characters and a long text. It edits no switch or branch over installer proof kinds. Every Go file it adds or edits is in `internal/le/test/qemu`; outside that package it edits only the two documentation pages of "Files to Modify" | The four existing installer proofs survive and run as before |
| AC-40 | The action on a host that is not amd64, and on an amd64 host with `ZE_INSTALL_ARCH=arm64` | It builds nothing, starts no guest, prints one SKIP line whose reason names amd64 and the architecture found, and exits 0 | Nothing is written |
| AC-41 | Every boot and reboot of the proof | The guest reports the firmware the table "Firmware of each leg" gives its leg, and any other answer, an empty one included, fails the proof | None |
| AC-42 | The action on an amd64 host where QEMU, the x86 UEFI firmware, an image-build tool or the cached runtime kernel is absent | It prints one SKIP line naming the missing one, runs no leg, prints no pass line, and exits 0 | Nothing is written |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Boots a device whose disk holds other partitions first | firmware -> boot code or loader -> kernel -> patched runtime -> persistent mount -> SSH | `./le test qemu installer-relocated` |
| 2 | Pushes a new image to such a device | `appliance push` -> update handlers -> re-targeted boot code -> reboot | `./le test qemu installer-relocated` (push leg) |
| 3 | Keeps using a whole-disk device, including pushing to it | unchanged | `./le test qemu installer`, `./le test qemu installer-iso`, `./le test qemu appliance-ota` |
| 4 | Installs a newer image over a Ze that shares its disk, and keeps the configuration | placement, update in place -> boot and roots written -> boot -> persistent mount | `./le test qemu installer-relocated` (update leg) |
| 5 | Runs the install again after a first attempt lost power | placement finds the run and this disk's in-progress mark -> all four written, the superblock sector last -> boot | `./le test qemu installer-relocated` (stopped-install leg) |
| 6 | Installs again after ONIE's uninstall removed Ze | placement finds the lone boot partition -> drops it, lays the four entries from its first sector, writes all four, the superblock sector last -> boot | `./le test qemu installer-relocated` (uninstalled leg) |
| 7 | Installs over a Ze whose persistent partition cannot be used, once with the refusing answer and once with the accepting one | refusing: the typed refusal, nothing written -> accepting: a plan that records the reformat and what was found -> the mark, then all four written -> boot | `./le test qemu installer-relocated` (reformat leg) |

## 🧪 TDD Test Plan

### Unit Tests
Every unit test of the product code belongs to the child whose code it proves. This spec adds the two below, for the harness, because the amd64 host that runs the proof never reaches the architecture skip.

| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestRelocatedProofSkipsOffAMD64` | `internal/le/test/qemu/install_relocated_test.go` | AC-40: an arm64 host with either image architecture, and an amd64 host with an arm64 image: one SKIP line naming both architectures, and no command run | |
| `TestRelocatedProofSkipsWithoutAPrerequisite` | `internal/le/test/qemu/install_relocated_test.go` | AC-42: each prerequisite absent in turn: one SKIP line naming it, no pass line, and no build run | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| summary length of the new action, in characters | 1 to 60 | 60 | N/A | 61 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `installer-relocated` | `internal/le/test/qemu/install_relocated.go` (a new appliance proof) | An image laid, with the EFI System boot type, after two foreign partitions of the GRUB-BOOT and ONIE-BOOT types boots under BIOS and under UEFI (AC-2, AC-3), grows (AC-6 of spec-onie-6), takes a push of a newer image (AC-4), test-boots (AC-5), and leaves the foreign partitions byte for byte; every boot reports the firmware of its leg (AC-41). A second placement of a newer image with other partition IDs updates it in place: the device reports that image's build timestamp, boots from the IDs its disk had, and a file written to the persistent partition before the update is read back after it (AC-8, AC-23 of spec-onie-4). A stopped-install leg runs the four stops of "The four stops", and boots each resumed install (AC-14, AC-21, AC-26 and AC-27 of spec-onie-5). An uninstalled leg deletes the entries of the run's two root slots and its persistent partition, places the image again and boots the result (AC-25 of spec-onie-2). A reformat leg zeroes the superblock sector, sees the refusing answer refused and the disk unchanged, then performs the accepting answer's plan and boots with the image's filesystem (AC-28 of spec-onie-4). Every image's persistent superblock carries `metadata_csum`, as the build on `main` writes it, and the update leg's placement reads a superblock the kernel wrote again at the device's read-write mount as a finished install | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol with a peer. The proof against ONIE itself belongs to `spec-onie-3-installer.md`.

## Files to Modify
- `internal/le/test/qemu/install_iso.go`, `internal/le/test/qemu/install_storage.go` - `assertInstalledGrownDisk` compares Ze's run wherever it starts, and `installPerm` takes the persistent entry's number
- `internal/le/test/qemu/install_boot.go`, `internal/le/test/qemu/install_config_push_storage.go`, `internal/le/test/qemu/install_test.go` - their calls of those two functions pass the whole-disk values, and nothing else in them changes
- `internal/le/test/qemu/install_ota.go`, `internal/le/test/qemu/install_config_push.go` - `launchOTAGuestMode` takes the guest's firmware arguments, and its two callers pass none
- `internal/le/test/qemu/actions.go` - the relocated proof's action, beside `appliance-ota`. `install.go` and `dockerlab_command.go` are not changed
- `docs/architecture/testing/ci-workflows.md` - the relocated proof beside `appliance-ota` and `appliance-storage`, as a manual proof: the changes it is run for, its host and its five skip causes
- `docs/architecture/testing/qemu-integration.md` - the new proof, with no recorded pass until one is run, then its measured time and disk space; the "Facts" row of A-18, once the first boots settle it

## Files to Create
- `internal/le/test/qemu/install_relocated.go` - the relocated proof
- `internal/le/test/qemu/install_relocated_test.go` - the unit tests of its skip lines

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No config and no RPC |
| YANG validation constraints | N-A | Same |
| YANG custom validators | N-A | Same |
| CLI commands/flags | No | `./le test qemu installer-relocated` is a test action of le, not a `ze` command |
| CLI grammar (keyword before value) | N-A | No `ze` command |
| Editor autocomplete | N-A | No config |
| Functional test for new RPC/API | N-A | No RPC; the QEMU proof is the functional evidence |
| Pipe completeness | N-A | No command output |
| Env var registration | No | None added |
| Doctor check for runtime dependencies | No | A test harness, no shipped dependency |
| Doctor code per problem class | N-A | The proof's failures are its report, not a shipped problem class |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | |
| 2 | Config syntax changed? | No | |
| 3 | CLI command added/changed? | No | |
| 4 | API/RPC added/changed? | No | |
| 5 | Plugin added/changed? | No | |
| 6 | Has a user guide page? | No | |
| 7 | Wire format changed? | No | |
| 8 | Plugin SDK/protocol changed? | No | |
| 9 | RFC behavior implemented, changed, or newly proven? | No | |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/qemu-integration.md`, `docs/architecture/testing/ci-workflows.md` |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | No | |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | A le action, not a `ze` command |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors`; the pages of row 10 |
| 17 | Existing docs show config/CLI/API examples for this area? | No | |

## Design presentation

### What changes

One new QEMU proof, `./le test qemu installer-relocated`, shows a Ze appliance working beside another system's partitions: placed after two partitions of the types ONIE uses, it boots under BIOS and UEFI, grows, takes a push, test-boots, updates in place keeping its configuration, resumes an install stopped in four ways, installs again after ONIE's uninstall, and reformats a broken persistent partition only when told it may. Each boot proves which firmware started it. A developer runs the proof by hand, on an amd64 host, for a change to the code it covers; no suite and no scheduled job runs it. It needs no installer kernel, so it runs on an amd64 machine where the four installer proofs skip. It needs about 17 GiB of free disk space, an estimate.

### Before and after

1. `./le test qemu installer-relocated` on an amd64 host with every prerequisite. Before: unknown action. After: the proof runs its legs and prints one pass line with each leg's evidence.
2. The same command on the arm64 Mac, or with `ZE_INSTALL_ARCH=arm64`. Before: unknown action. After: one SKIP line that names amd64 and the architecture found, and exit 0.
3. The same command on an amd64 host that lacks QEMU, the x86 UEFI firmware, an image-build tool or the cached runtime kernel. Before: unknown action. After: one SKIP line naming the missing one, and no leg runs.
4. `./le test functional installer`. Before and after: the same, because this spec adds no `.ci` file.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Add the relocated proof as a fifth `InstallKind` | The enumeration is read by more than switches, and the proof needs none of the per-kind facts; one action, as `appliance-ota` is, makes no switch learn it |
| Prove the relocated layout with unit tests only | A unit test cannot show that the firmware, the boot code, the kernel and the patched runtime find a relocated run together |
| Run the proof from a `.ci` file under `test/install/`, with `option=needs-arch:value=amd64`, a timeout and a budget of its own for the `installer` suite | Every run of the suite on an amd64 host would pay for four image builds and fourteen boots, and the suite's budget would have to hold them ("How the proof is run") |
| Skip only the UEFI leg when the UEFI firmware is absent | The proof would print a pass line with AC-3 unproven |
| Run `./le build gokrazy update` in the push leg | A device that runs a Ze image refuses it, by design ("The 446-byte input") |
| Build the fourth image from a copy of the gokrazy instance with another `Hostname`, through `./le build gokrazy` | That build makes no named appliance image: the proof would have to add the seed database and the login itself, in a second build path, only to change the eight digits of the hostname's hash |
| Rename the proof to sit beside `appliance-ota` and `appliance-storage`, because it runs no installer | The name changes nothing the proof does, and no page's rule depends on it. `spec-onie-5-stopped-install-recovery.md`, already judged, and `spec-onie-3-installer.md` call it `installer-relocated` |

### Documents departed from

none

### Choices for Thomas

No choice of this spec is open. Two cited facts are unverified: a row of `onie-installer.md`, "Facts", on which A-3 rests, and a row of `qemu-integration.md`, "Facts", on which A-18 rests.

| Unverified fact | Page | What settles it | If it is wrong |
|-----------------|------|-----------------|----------------|
| UEFI firmware on the Dell switches boots the removable-media path from an EFI system partition that is not the first GPT entry. | `docs/architecture/appliance/onie-installer.md` | The UEFI leg of the relocated proof for QEMU's firmware; a UEFI install on the S5232F-ON for the Dell firmware (`spec-onie-3-installer.md`) | A UEFI switch needs a firmware boot entry that names Ze's loader, which `spec-onie-3-installer.md` writes in any case (A-3) |
| In an amd64 QEMU guest that runs Ze's runtime kernel, the kernel's DMI file `bios_vendor`, which `show host` reports as `bios-vendor`, holds `SeaBIOS` when QEMU was given no firmware argument, and another name, not empty, when the guest was started by the x86 UEFI firmware; a kernel started by a kexec reboot reads the same name as the kernel before it. | `docs/architecture/testing/qemu-integration.md` | The first BIOS boot, the first UEFI boot and the first kexec reboot of this proof, read before the check is written | The check of each boot's firmware is written from the values seen, or takes another source, in the guest or on the serial log. No leg is lost: the disk of the UEFI leg has no boot code, so a BIOS cannot start it. No device behaves differently (A-18) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the action is registered with its prerequisite checks, red at its first leg
   - Tests: `./le test qemu installer-relocated`, `TestRelocatedProofSkipsOffAMD64`, `TestRelocatedProofSkipsWithoutAPrerequisite`
   - Files: `install_relocated.go`, `install_relocated_test.go`, `actions.go`
   - Verify: the action lists in `./le test qemu`, it prints its SKIP line on an arm64 host, and no switch over installer kinds changed
2. **Phase: The legs and the harness** -- each leg, the installed-disk assertion and `installPerm`, the pages
   - Tests: every leg of the proof, and the red each break of "The break that turns each leg red" causes; `./le test qemu installer`, `installer-iso` and `appliance-ota` as regression, and `appliance-config`, which reads its disk through `installPerm` and starts its guest through `launchOTAGuestMode`
   - Files: `install_relocated.go`, `install_iso.go`, `install_storage.go`, `install_boot.go`, `install_config_push_storage.go`, `install_ota.go`, `install_config_push.go`, `install_test.go`, `qemu-integration.md`, `ci-workflows.md`
   - Verify: the first boot of each firmware settles A-18 before its assertion is written; the torn-primary and intermediate-primary stops run after the code of spec-onie-5 (Depends), and everything else needs only `main`; `assertInstalledGrownDisk` and `installPerm` take the run's entry and the persistent entry's number from their callers and hold neither number themselves

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N and every leg has an implementation at file:line |
| Feature completeness | The seven user stories each have a passing proof |
| Correctness | Every leg hashes the foreign partitions before and after; the push, test-boot and update legs require the build timestamp of the image they expect; the update leg reads back a file written before the update; every boot asserts its firmware |
| Proof can go red | Each break of "The break that turns each leg red" was applied, its red is recorded, and the file was restored |
| Data flow | The proof reaches placement and the runtime only through the functions and commands their callers use |
| Rule: a skip is not a pass | The proof prints one SKIP line naming the missing prerequisite, and `qemu-integration.md` lists it with no recorded pass until one is run |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The relocated proof | `ZE_INSTALL_QEMU_ACCEL=kvm ./le test qemu installer-relocated` prints its pass line on the amd64 server, on a commit of `main` |
| The architecture skip | `./le test qemu installer-relocated` on the arm64 Mac prints its SKIP line and exits 0 |
| No regression | `./le test qemu installer`, `./le test qemu installer-iso`, `./le test qemu appliance-ota` and `./le test qemu appliance-config` pass |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Test isolation | The proof writes only disk images it created, in its own scratch, and removes only what it made |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The relocated proof is its own `test qemu` action | A fifth `InstallKind` | No switch over kinds learns it, and it needs none of their per-kind facts |
| The proof is a direct action with no `.ci` carrier | A carrier in `test/install/` with a timeout and a suite budget | Its four builds and fourteen boots do not fit a suite that others run, and `ci-workflows.md` documents the shape for its two nearest siblings |
| A missing UEFI firmware skips the whole proof | Skipping the UEFI leg alone | A pass line must mean that every leg ran |
| The UEFI leg boots a disk whose boot code is zeros | Trusting the QEMU arguments, or the vendor name alone | A guest that fell back to BIOS cannot start, whatever A-18 turns out to be |

## Known Limitations
- Nothing runs the proof on a schedule (R-18).
- AC-16 of spec-onie-6 is proven on a booted device for 440 bytes only; its 446-byte input is held by a unit test ("The 446-byte input").
- The UEFI leg proves QEMU's firmware only; the Dell firmware and a disk whose entry 1 is ONIE's EFI system partition are `spec-onie-3-installer.md`'s.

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
- [ ] AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior (N-A: a direct action, "How the proof is run"; it changes no daemon code)
- [ ] Interop tests for protocol features (N-A: no protocol)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove` the spec's path only, in the same `./le commit create` script
