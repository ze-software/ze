# Spec: onie-1 -- the model's console, and the model at the ISO

| Field | Value |
|-------|-------|
| Status | design |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | A per-model console and ISO check serve the hardware model input, added platform support for the builder; today's images build and boot without it. |
| RFC gaps | LINUX-SERIAL-CONSOLE-x-6 |
| Depends | spec-onie-1-hardware-model (the model file's `console` and `firmware` keys), spec-onie-1-model-in-appliance-config (`image.model`, `Validate` and the installer profile accessor), spec-onie-1-runtime-fragment-reader (the ordered fragment reader the serial console test applies) |
| Phase | DESIGN |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-11-29 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent: `spec-onie-0-umbrella.md` (owner decisions D-1 to D-16). One of the five hardware model specs, listed in `spec-onie-1-hardware-model.md`.

## Task

A model may state the serial console of its box. After this work the image
and its ISO installer take that console, and a model that states none keeps
the consoles every image has today: the checked-in gokrazy config's
`ttyS0,115200` for the image, the per-architecture console for the ISO
installer. The console travels through the derived instance config the build
already writes, as `SerialConsole`, which the packer writes into the image's
command line, so the checked-in `gokrazy/ze/config.json` is never edited.

The ISO follows the model in two more ways. `iso` refuses a model whose
firmware modes do not list UEFI, because the ISO boots under UEFI only
(`u-boot` and dual `uefi`/`u-boot` models are served by `ze appliance usb`,
see `plan/post-release/features/spec-appliance-uboot-boot-and-install.md`). And
`iso --check <name>` validates the named config and resolves its model and
installer profile through the same function as the build, where today it
reads the architecture alone and looks the kernel up on another path. The
repair lines of the `iso` path then name the command that fixes the named
appliance: the profile it resolves, its base directory and its name.

The serial console is useful only on a kernel that builds it in; the
kernel's serial console document says so (`standards/linux/short/linux-serial-console.md`,
row x-6), and this spec asserts it of every kernel Ze ships.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/appliance.md`
  → Constraint: every instruction an `internal/appliance` message prints names the host driver through `kernelbuilder.HostDriver` (`internal/appliance/kernelbuilder/driver.go`), as `./ze-host appliance ...`.
- [ ] `docs/architecture/appliance/builder.md`, "Kernel command line"
  → Constraint: three appliance-config fields reach the image's command line today, as pure functions of the config in `kernelargs.go`.
- [ ] `docs/architecture/appliance/gokrazy-build-pins.md`, "Derived parent instances keep the builddir pins" and "Facts"
  → Constraint: a per-build value goes through the derived parent, which keeps the builddir pins; the packer's `writeCmdline` writes `console=tty1`, then `console=<SerialConsole>`.
- [ ] `docs/architecture/appliance/iso-installer.md`
  → Constraint: today's installer command line carries the screen console as well as the serial one; a model that states a console states the serial one only.
  → Constraint: the ISO boots under UEFI only: the builder gives xorriso one EFI El Torito image and no BIOS boot image (`runISOBuilder`). AC-12 rests on it.
- [ ] `docs/architecture/appliance/build-artifacts.md`, "Decisions"
  → Constraint: `iso --check` "calls the same resolution functions as the ISO build itself".
- [ ] `standards/linux/short/linux-serial-console.md`, row x-6
  → Constraint: the serial console is built into the kernel, not a module.

**Key insights:**
- The builder already renders a derived gokrazy parent directory per build to carry kernel arguments (`resolveBuildParentDir`); the console is one more field of that derived config.
- `docs/architecture/vpp-host-tuning.md` still names `materializeDerivedParent`, which no longer exists (the producer is `instance.deriveConfigJSON`); this work corrects the page.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/appliance/kernelargs.go` - `resolveBuildParentDir` asks for a derived parent directory carrying hugepage, CPU isolation and crash-dump kernel arguments, each a pure function of the config.
- [ ] `internal/appliance/instance/prepare.go` - `deriveConfigJSON` decodes the instance `config.json` into a map of raw values and patches `KernelExtraArgs` only; `instance.Options` has no console field.
- [ ] `internal/appliance/build_update.go` `writeGokUpdate` and `internal/appliance/instance/kernelpkg.go` `addLinuxNotice` - two other writers of the derived instance `config.json`. Each decodes it into a map of raw values, sets one key (`Update`, `PackageConfig`) and writes the whole map back, so a key neither names is kept.
- [ ] `internal/le/test/deployment/gokrazyimage.go` `prepareInstance`, `instanceConfig` - the deployment proof writes `<work>/gokrazy-parent/ze/config.json` from the checked-in file, decoded into a generic map with the proof's environment added, then hands that parent to `le build gokrazy`, whose `prepareArgs` (`internal/le/build/gokrazy/gokrazy.go`) passes it to `instance.Prepare` with `Options` that hold no kernel arguments.
- [ ] `gokrazy/ze/config.json` - `SerialConsole` is `ttyS0,115200` for every image.
- [ ] `internal/appliance/kernelbuilder/driver.go` - `HostDriver` is the one constant, `./ze-host`, that every instruction the appliance packages print names.
- [ ] `internal/appliance/cmd_iso.go` - `isoKernelConsoleArgs` chooses the installer console by architecture only. `resolveISOInput`, on the build path, calls `LoadConfig` then `Validate`. `runIso`, on the `--check <name>` path, calls `LoadConfig` only, takes `image.arch` from it, and exits non-zero before `checkISOPrerequisites` when the file cannot be read; `--check` with no name loads no config. Every line of the `iso` path that names a Ze command prints the host driver from `kernelbuilder.HostDriver`, as every message of `internal/appliance` does, and the name, list and build-failure repairs of `runIso` name `./ze-host appliance --dir <base> ...`. What the other lines do not carry is the appliance: the missing-kernel line of `checkISOPrerequisites` (`kernel:   missing (run ./ze-host appliance kernel)`) and the per-profile refusal of `resolveISOInput` (`run ./ze-host appliance kernel --profile <profile> or pass --kernel`) name no `--dir` and no name, so on a named check the line builds the default profile rather than the one the appliance resolves; the two architecture refusals of `verifyKernelArch` end `rebuild with: ./ze-host appliance kernel --target installer --arch amd64` (and `arm64`), which builds the `qemu` default whatever the appliance resolves and says nothing of a `--kernel` the operator gave; `readRequiredImageChecksum` refuses a missing `.sha256` sidecar with ``run `./ze-host appliance build <name>` to create it``, a placeholder, and says nothing of an `--image` given; `isoToolFailed` says `Run ./ze-host appliance iso again with --keep-staging` with none of the run's arguments, even when the run had `--keep-staging`; and the missing kernel file refusal of `resolveISOInput` says `build the installer kernel or pass --kernel`, naming no command. `verifyKernelArch(path, arch)`, `readRequiredImageChecksum(imgPath)` and `isoToolFailed` (through `isoBuilderCall`) are given neither the appliance's name nor the base directory.
- [ ] `internal/appliance/iso_diagnostics_test.go` - `TestISOCheckNameRefusalsGiveHostDriverRepair`, `TestISOCheckMissingConfigPreservesCauseAndRepair`, `TestISOInvalidNameRepairRetainsSelectedDirectory` and `TestISOBuildFailureGivesSelectedPrerequisiteCheck` already assert the `./ze-host appliance` spelling of the name, list and `iso --check` repairs. `TestIsoRejectsKernelArchMismatch`, `TestIsoMissingChecksumPolicy` (`cmd_iso_test.go`) and `TestISOToolFailureNamesTheTool` (`build_stop_test.go`) assert the refusal and the tool's command line, and none asserts the repair text of the lines above.
- [ ] `gokrazy/kernel/kernel.config`, `tools/installer-kernel/kernel.config` - each sets `CONFIG_SERIAL_8250=y` and `CONFIG_SERIAL_8250_CONSOLE=y`, and no manifest or test asserts them.

**Behavior to preserve:**
- A model that states no console, and `generic`, leave the image's and the ISO installer's consoles as today.
- The PXE installer keeps its per-architecture console.
- Every refusal of the `iso` path keeps its problem text and its cause, and a tool failure keeps the tool's command line last.

**Behavior to change:**
- The image's serial console is the model's when it states one (AC-7), and so is the ISO installer's (AC-8).
- `iso` refuses a model whose firmware modes do not list UEFI (AC-12).
- `iso --check <name>` validates the config and resolves the model and profile as the build does; the repair lines of the `iso` path name the appliance's base directory, its name and the profile it resolves (AC-15).
- The serial console is asserted built in for every shipped kernel (row x-6).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Derived instance config | `internal/appliance/instance/prepare.go` `deriveConfigJSON`, `instance.Options` | Copies the gokrazy instance and patches its kernel arguments, for the appliance build and for `le build gokrazy` | extends: `Options` gains the serial console and the patch sets `SerialConsole`; an empty value leaves the field as the checked-in config has it |
| Kernel arguments of a build | `internal/appliance/kernelargs.go` `resolveBuildParentDir` | Computes per-build kernel arguments and asks `instance` for a derived directory | extends: also passes the model's serial console, when the model states one |
| Installer console choice | `internal/appliance/cmd_iso.go` `isoKernelConsoleArgs` | Chooses the console by architecture | extends: the ISO installer's serial console comes from the model; a model that states none leaves the per-architecture values |
| ISO readiness check | `cmd_iso.go` `runIso` (`--check <name>`), `checkISOPrerequisites`, `defaultISOKernelPath` | Loads the named appliance without `Validate`, for its architecture only, and checks a kernel found by `defaultISOKernelPath`, never the per-profile path the build uses | extends: `--check <name>` validates the config and resolves the model, the installer profile and the firmware refusal through `resolveISOInput`'s validation, model and profile step, so the report cannot drift from the build (`build-artifacts.md`). A config `Validate` refuses ends the check before `checkISOPrerequisites`, naming the config file, the field and its edit. `--check` with no name is unchanged |
| The repair lines of the `iso` path | `cmd_iso.go`, every line printed through `kernelbuilder.HostDriver` | Name `./ze-host appliance ...`; some carry no base directory, name or profile | extends: `verifyKernelArch` and `readRequiredImageChecksum` take their repair line from `resolveISOInput`, which holds the name and the base directory, and `isoBuilderCall` gains a field for the rerun line `buildISO` writes from them and the operator's arguments, carried in `isoOptions`, so no function below `runIso` reads the base directory or the name on its own |
| PXE installer console | `internal/plugins/imageserver/handler.go` iPXE script | Chooses the installer console per firmware architecture | does not apply: a PXE server serves many appliances and knows none of their models (Known Limitations) |
| The ordered fragment reader | `internal/appliance/kernelreg.go`, the unexported reader under `RuntimeKernelOptions` (`spec-onie-1-runtime-fragment-reader.md`) | Answers the last value of each symbol over an ordered fragment list | extends: `TestShippedKernelsBuildTheSerialConsoleIn` applies it to the runtime kernel and to each installer profile's fragments |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | The console and the firmware modes are read from the model the registry resolves; no code names a model |
| `docs/architecture/appliance/builder.md` | Kernel command line | `// Design:` page of `build_update.go`; anchored to `kernelargs.go`; a page this spec modifies | "`image.hugepages`, `image.isolated-cpus` and `image.crash-dump` are the three" | departs | The page counts three appliance-config fields that reach the built image's command line. `image.model` becomes a fourth, when the model it names states a serial console: the packer writes that console into the command line (the `writeCmdline` row below). The three existing fields stay pure functions of the config in `kernelargs.go`; the console does not pass through them, it travels as its own field of the derived instance config. See "Documents departed from" |
| `docs/architecture/appliance/kernel-profiles.md` | Decisions | anchored to `kernelargs.go` | "there is no second check and no other kernel to check." | agrees | `TestShippedKernelsBuildTheSerialConsoleIn` reads fragment files, never a built kernel, so it is no second check of a built kernel |
| `docs/architecture/appliance/build-artifacts.md` | Decisions | a page this spec modifies | "Doctor checks test for the artifact, not for the build tool." | agrees | The same section says `iso --check` "calls the same resolution functions as the ISO build itself". Today `--check` resolves its kernel through another path and does not validate the config, which the build does. This work moves it onto the build's per-profile path and validation, which repairs both drifts; the page's `--check` decision is brought up to date |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Derived parent instances keep the builddir pins | anchored to `kernelargs.go`; the `// Design:` page of `instance/prepare.go` and `instance/kernelpkg.go` | "An appliance config that asks for hugepages cannot be built from the tracked" | agrees | The console travels through the same derived parent, so the pins this page protects are kept by the existing path |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (assumption A-1, AC-7) | "The packer's `writeCmdline` writes the image's `/cmdline.txt` as `console=tty1`, then `console=<SerialConsole>` from the instance config, then the kernel package's `cmdline.txt`, then the config's `KernelExtraArgs`; it writes no serial `console=` argument when the value is `disabled` or `off`, writes the value `UART0` as `console=serial0,115200`, and an empty value reads as `serial0,115200`." | agrees | The model's console is set as `SerialConsole` in the derived instance config, and this function writes it as the image's serial `console=` argument, after `console=tty1`. A model that states no console leaves the checked-in `ttyS0,115200`, so the packer's own default never applies |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the serial login, "Documents departed from" item 2) | "The pinned runtime's `runWithCtty` opens the serial shell's standard input, output and error on the last device listed in `/sys/class/tty/console/active`." | agrees | The serial shell, and the login gate in front of it, opens on the last console the kernel lists, which with the row below is the serial console the packer wrote |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the serial login) | "For `console=` arguments that name devices of different types, Linux connects `/dev/console` to the last one, and the last entry of `/sys/class/tty/console/active` is the device connected to `/dev/console`." | agrees | The packer writes `console=tty1` then the serial console, a device of another type. No later argument names a console: the kernel package's command line (`kernelCmdline`, `instance/kernelpkg.go`) holds none, `kernelargs.go` holds no `console`, and the checked-in `KernelExtraArgs` are `loglevel=8` and `printk.devkmsg=on`. A model cannot state a virtual terminal (AC-24 of `spec-onie-1-hardware-model.md`) |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (Changed-Wire Census, the built image's command line) | "The pinned runtime's `testbootCmdline` appends `gokrazy.try_boot_inactive=1` to the command line unless an argument already equals it, and leaves every other argument as it finds it." | agrees | A testboot rewrite keeps the `console=` argument the build wrote, so a model's console needs no change to the update path |
| `docs/architecture/appliance/ota-push.md` | Decisions | not derived: read because a push carries the command line a build wrote (Changed-Wire Census) | | silent | A push sends the boot files of the built image, and its `bootonly` step rewrites both command-line files with the running device's root identity; those files carry whatever `console=` the build wrote. This spec changes no push code |
| `docs/architecture/vpp-host-tuning.md` | Kernel arguments go through a derived instance config | `// Design:` page of `kernelargs.go`; a page this spec modifies | "The checked-in `gokrazy/ze/config.json` is never edited." | agrees | The model's console is patched into the derived config; the checked-in file keeps its one console value. The page names `materializeDerivedParent`, which no longer exists (the producer is `instance.deriveConfigJSON`); this work corrects the name, corrects the sentence that the patch "excludes `builddir`" (`instance.Prepare` copies it), and adds the console to the fields the derived config patches |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | decision of 2026-11-23 | "When Ze does not believe the host has enough resources for VPP to remain stable, it warns and still starts VPP. The requirement changes with the configuration and with what else runs on the host (on a general Linux install other programs take memory too), so the check runs at every start against the machine as it is then, and a warning tells the operator they are taking a risk. A measurement the operator recorded on their own hardware stops the warning on that hardware, and the operator can silence the warning with an environment value, set in the configuration or in the OS environment" | agrees | This spec adds no check of host resources and changes no VPP start behaviour. Its refusals (an ISO for a model whose firmware modes do not include UEFI, a config `iso --check` validates) are on the build host, which that decision does not cover |
| `docs/architecture/appliance/iso-installer.md` | Traps | `// Design:` page of `cmd_iso.go`; a page this spec modifies | "Names embedded in the GRUB kernel command line must survive two parsers." | agrees | The console value's characters are letters, digits and one comma (`spec-onie-1-hardware-model.md`, AC-24), so it survives both parsers. The section's sentence "`ze appliance iso --check <name>` checks the named appliance's architecture" is rewritten: the check also validates the named config and resolves its model and installer profile as the build does (AC-15). The page gains the statement that the installer's serial console comes from the model when the model states one, and the refusal of an ISO for a model whose firmware modes do not include UEFI |
| `docs/architecture/appliance/iso-installer.md` | Decisions | a statement AC-12 rests on | "The ISO boots under UEFI only." | agrees | `iso` refuses a model whose firmware modes do not list UEFI (AC-12), because the ISO has no BIOS boot image: `runISOBuilder` gives xorriso one El Torito boot image, the EFI image `EFI/BOOT/efiboot.img`, for the GRUB targets `x86_64-efi` and `arm64-efi`. Amended 2026-12-21: `ze appliance iso` stays UEFI-only while `u-boot` (and dual `uefi`/`u-boot`) models are served by `ze appliance usb` (`plan/post-release/features/spec-appliance-uboot-boot-and-install.md`) |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-12-21 (`spec-appliance-uboot-boot-and-install.md`) | "Ze appliance images and installer media support whatever firmware a vendor ships on the box, UEFI or U-Boot, rather than requiring a specific bootloader from the supplier." | agrees | `ze appliance iso` stays UEFI-only for optical/Ventoy media, while `ze appliance usb` (`spec-appliance-uboot-boot-and-install.md`) serves `u-boot` and dual `uefi`/`u-boot` models |
| `docs/architecture/appliance-serial-login.md` | Appliance Serial Console Login | a page this spec modifies | "The gokrazy serial console (115200 baud on ttyS0) is the emergency access path." | departs | The page states one console for every appliance. After this work the serial console is the one the appliance's model states, and today's one when the model states none. The login gate follows it because the runtime opens the serial shell on the last console the kernel lists (the `gokrazy-build-pins.md` rows above). See "Documents departed from" |
| `standards/linux/short/linux-serial-console.md` | Compliance Checklist | a contract obligation the console rests on (the summary's one modal site) | "[LINUX-SERIAL-CONSOLE-x-6] [MUST] You must compile serial support into the kernel and not as a module. (§x)" | agrees | `gokrazy/kernel/kernel.config` and `tools/installer-kernel/kernel.config` set `CONFIG_SERIAL_8250=y` and `CONFIG_SERIAL_8250_CONSOLE=y`, and nothing asserts them; `TestShippedKernelsBuildTheSerialConsoleIn` does, tagged positive, and the row becomes `{single-polarity: positive}`, because the obligation is a build input of Ze's own kernels with no operator input that could break it |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze-host appliance build <name>`, `ze-host appliance iso <name>` and `ze-host appliance iso --check <name>` for an appliance whose config names a model.
- Format at entry: the appliance config's `image.model`, resolved through the registry to the model's `console` and `firmware`.

### Transformation Path
1. `build` passes the model's console to `resolveBuildParentDir`, which puts it in `instance.Options`; `deriveConfigJSON` sets `SerialConsole`. A model that states no console passes none, and the checked-in value stays (AC-7).
2. `iso` writes the model's console as the installer's serial console in `grub.cfg` through `isoKernelConsoleArgs`; a model that states none leaves the per-architecture console (AC-8).
3. `iso` refuses a model that states firmware modes and does not list UEFI. A model that states no firmware mode (`generic`) is not refused. This refusal is the one place the builder branches on a model's firmware modes ("What a model's firmware modes mean") (AC-12).
4. `iso --check <name>` calls the validation, model and profile step of `resolveISOInput`; a refused config ends the check there, naming the file, the field and the edit. It then checks the model's installer kernel on the build's per-profile path (AC-15).
5. Each repair line of the `iso` path is built in `runIso` or `resolveISOInput` from the base directory, the name and the operator's arguments, and handed down; `isoToolFailed` takes the rerun line from `isoBuilderCall` (AC-15).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Builder ↔ gokrazy packer | The derived parent directory's config carries the console as `SerialConsole` | No |
| Builder ↔ ISO installer | The installer's kernel command line in `grub.cfg` carries the console | No |

### Changed-Wire Census

**Search evidence:** the formats this spec changes are the derived instance `config.json` (`SerialConsole`) and, by value only, the built image's `/cmdline.txt`, its boot loader entry and the ISO's `grub.cfg`: only the value after `console=` changes, and every reader takes it as it finds it (gokrazy `update.go` `testbootCmdline`; the `bootonly` push; `internal/test/fixture/install_fixture.go`; `cmd_iso_test.go`). The derived instance `config.json` has four writers: the deployment proof's `prepareInstance`, then `deriveConfigJSON`, then `addLinuxNotice` in the same `instance.Prepare` call, then `writeGokUpdate` from the build when the image carries updater credentials. A search of non-test `internal` and `cmd` files for `"config.json"` finds no other writer of an instance config: `internal/le/test/qemu/hostname.go` reads the checked-in file, `internal/le/repo/featuretags/featuretags.go` rewrites its feature tags, and the other hits are Docker and OCI files. Existing users of `iso --check <name>` were searched for (`--check` in `internal/appliance`, `internal/test/fixture`, `internal/le/test/qemu`, `test/appliance` and `test/installer`), because the check gains `Validate`: three unit test files run a named check and no `.ci`, fixture or QEMU harness does. `iso_grub_selection_test.go` and `iso_custom_builder_check_test.go` check the shared test appliance, whose config is `DefaultConfig` with only the architecture changed (`rewriteIsoTestConfig`), which `Validate` accepts; `iso_diagnostics_test.go` checks a name with no config, which fails at `LoadConfig` as today. None changes its result.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| derived instance `config.json`, `SerialConsole` | writer | `internal/le/test/deployment/gokrazyimage.go` `prepareInstance`, `instanceConfig`, before `le build gokrazy` passes that parent to `instance.Prepare` (`internal/le/build/gokrazy/gokrazy.go` `prepareArgs`) | decodes the checked-in config into a generic map, adds the proof's environment, encodes the whole map | preserved: it writes no console, the map keeps every key, and `prepareArgs` passes no console in `Options`, so `deriveConfigJSON` leaves the field as it found it |
| derived instance `config.json`, `SerialConsole` | writer | `internal/appliance/instance/prepare.go` `deriveConfigJSON` | patches `KernelExtraArgs` today | changed: sets `SerialConsole` when the model states a console |
| derived instance `config.json`, `SerialConsole` | writer | `internal/appliance/instance/kernelpkg.go` `addLinuxNotice`, on the output of `deriveConfigJSON` | decodes into a map of raw values, sets `PackageConfig`, encodes the whole map | preserved: the `SerialConsole` set before it survives, because the map keeps every key |
| derived instance `config.json`, `SerialConsole` | writer | `internal/appliance/build_update.go` `writeGokUpdate` | decodes into a map of raw values, sets `Update`, writes the whole map back | preserved: the `SerialConsole` already in the file survives |
| derived instance `config.json`, `SerialConsole` | reader | the vendored packer: `write.go` `writeCmdline` and `writeConfig`, `packerwrite.go`, `gok/vmrun.go` | read the instance config | preserved: they read the field as they read the checked-in value |
| appliance config JSON, `image.model` | reader | `internal/appliance/kernelargs.go` `resolveBuildParentDir` | builds the derived instance options from the config | changed: passes the model's serial console to `instance.Options` |
| appliance config JSON, `image.model` | reader | `cmd_iso.go` `writeGrubConfig` through `isoKernelConsoleArgs`, and `runIso` on the `--check` path | today both read `cfg.Image.Arch` only | changed: the console comes from the model when it states one; `--check <name>` validates the config and resolves the model and profile as the build does (AC-15) |
| appliance config JSON, `image.model` | writer | `internal/appliance/cmd_init.go` `runInit` (`spec-onie-1-model-in-appliance-config.md`) | writes the field this spec reads | preserved here: that spec's census holds the writers |

### Integration Points
- `instance.Options` and `deriveConfigJSON` - gain the console.
- `isoKernelConsoleArgs` and `writeGrubConfig` - the installer console.
- `resolveISOInput` - its validation, model and profile step is called by `iso --check <name>`; it hands the repair lines to `verifyKernelArch` and `readRequiredImageChecksum`.
- `isoBuilderCall` and `isoOptions` - carry the rerun line to `isoToolFailed`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The console through `resolveBuildParentDir` into `instance.Options` and `deriveConfigJSON`, which sets `SerialConsole` for the packer's `writeCmdline`; the installer console through `isoKernelConsoleArgs`; `iso --check <name>` through the build's own validation step |
| No unintended coupling (components stay isolated) | Yes | All new code is in `internal/appliance`; the deployment proof and `le build gokrazy` pass no console and change nothing |
| No duplicated functionality (extends existing, does not recreate) | Yes | The derived instance config, the installer console function and the build's resolution are extended; the check gains no resolution of its own |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Build-host tooling writing small JSON and text files |
| Registration over hardcoding, outbound | Yes | No shared package gains a field or a case; `instance.Options` is the appliance package's own |
| Registration over hardcoding, inbound | Yes | Lists searched for `console` and `SerialConsole` in `internal/appliance` and `internal/le`: `deriveConfigJSON` gains one field; no list names a model |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The console can be set per build through the derived parent directory, without editing the shared gokrazy config | Both producers read on 2026-11-28. `deriveConfigJSON` decodes the instance `config.json` into a map of raw values, sets `KernelExtraArgs` and writes every other key back, so it can set `SerialConsole` the same way. The packer's `writeCmdline` writes the serial `console=` argument from that file's `SerialConsole` (`gokrazy-build-pins.md`, "Facts") | The console needs another route into the packer | Reading the two producers, done. The implementation is then proven by `TestDeriveConfigSetsSerialConsole` and `TestBuildRendersModelConsole`; the packer's write is the `writeCmdline` Facts row, which no test of this spec re-proves | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-9 | The serial login gate lands on a console the box does not have | No login prompt on the box's serial port | The gate follows the console the model states (the three `gokrazy-build-pins.md` rows); a model states a console only from a value read for its box, and a model that states none keeps today's |
| R-10 | `iso --check <name>` and `iso <name>` drift apart again | The check says ready for a config the build refuses | The check calls the build's validation, model and profile step, never a copy (Critical Review, "Correctness") |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An image or installer builds with the wrong console; a box installs and is unreachable on its console. No running device is affected |
| How is it reverted? | A single commit revert |
| Who else touches this path? | `spec-appliance-perm-grows-at-install` and `spec-install-9-cloud-init` edit `internal/appliance`; the deployment proof and `le build gokrazy` call `instance.Prepare` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze-host appliance iso` for a model that lists legacy BIOS alone | → | the firmware-mode refusal | `test/appliance/appliance-model-iso-needs-uefi.ci` |
| `ze-host appliance build` for a model with a console | → | `resolveBuildParentDir` into `deriveConfigJSON` | `TestBuildRendersModelConsole` |
| `ze-host appliance iso --check <name>` | → | the build's validation, model and profile step | `TestISOCheckFollowsTheModel` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-7 | `build` of an appliance whose model states a console other than the default | The derived instance config the build hands the packer sets `SerialConsole` to the model's console. The packer's `writeCmdline` writes that value into the image's `/cmdline.txt` as `console=<value>`, after `console=tty1` (`gokrazy-build-pins.md`, "Facts", the `writeCmdline` row): that step is the packer's, recorded as that fact, and no test of this spec re-proves it | The default console survives for `generic` and for a model that states no console, because that is today's behaviour and the model gives nothing to replace it with |
| AC-8 | `iso` of an appliance with a model | The installer's kernel command line names the console the model states, and the ISO uses the model's installer kernel profile | The per-architecture console survives for `generic` and for a model that states no console, which still supplies its installer kernel profile |
| AC-12 | `iso` of an appliance whose model lists firmware modes without UEFI | The command refuses, names the model and its modes, and says the ISO boots under UEFI only | A model that lists UEFI, and `generic`, which states no firmware mode, build an ISO as today. Every shipped model lists UEFI (`spec-onie-1-shipped-models.md`), so the refusal is proven on a model the test writes, which lists legacy BIOS alone. A built ISO is not a claim that the unit starts it |
| AC-15 | `iso --check lab` for an appliance whose model does not list UEFI, for one whose model states an installer profile, and for one whose config `Validate` refuses (an unknown model, an architecture that contradicts the model, or any other invalid field such as a bad `ssh.port`); and the repair lines of `iso lab` | The check reports the firmware refusal of AC-12, and checks the model's installer kernel through the per-profile path the build uses. For the refused config it exits non-zero before it checks any prerequisite, names the config file and the field, as `iso lab` does for the same file, and gives as its fix the edit of that field in that file; for an unknown model that is the refusal of AC-3 of `spec-onie-1-model-in-appliance-config.md`, whose last line is `./ze-host appliance model list`. It does not name `iso --check <name>`, the repair `runIso` gives a failed `iso lab`, because that is the command that refused. Each repair line this spec changes names the appliance it repairs: on a named check, a missing installer kernel names `./ze-host appliance --dir <base> kernel lab`, which builds the profile `lab` resolves (AC-13 of the config spec); `iso lab` with its per-profile kernel missing names `./ze-host appliance --dir <base> kernel --profile <profile> lab` or `--kernel`; `iso --kernel <path> lab` for a path that does not exist names `./ze-host appliance --dir <base> kernel lab` or a `--kernel` path that exists; an installer kernel of the other architecture names `./ze-host appliance --dir <base> kernel lab`, with no `--arch`, and when the kernel came from `--kernel` says to leave it out; an image with no `.sha256` sidecar names `./ze-host appliance --dir <base> build lab`, and when the image came from `--image` says to leave it out; a GRUB or xorriso run that fails or runs out of its limit names `./ze-host appliance --dir <base> iso --keep-staging` followed by the run's arguments, each quoted for a shell, before the tool's command line, or, when the run had `--keep-staging`, says that the staging directory in that command line was kept and the command can be run by hand | Every line of the `iso` path keeps the host driver spelling it prints today from `kernelbuilder.HostDriver`, and the lines this spec does not change survive as they are: the usage text and its examples, the name, list and build-failure repairs of `runIso`, and the unnamed check's `./ze-host appliance kernel` and `./ze-host appliance initrd`, which have no appliance to name. Every refusal keeps its problem text and its cause, and a tool failure keeps the tool's command line last. A check for an appliance with no model and a valid config reports what it reports today, except that its kernel is looked up on the build's path. One survivor is given up on purpose: an appliance with no model whose config holds an invalid field passes the check today and is refused after this work, because the build already refuses it and the check must not say ready for a config that cannot build |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 4 | Builds an image for a box whose model states a console | `build` -> `resolveBuildParentDir` -> the derived instance config's `SerialConsole`, which the packer writes as the image's `console=` argument (`gokrazy-build-pins.md`, "Facts") | `TestBuildRendersModelConsole` |
| 5 | Asks whether an ISO can be built for an appliance | `iso --check lab` -> the build's validation, model and profile step -> the prerequisite report | `TestISOCheckFollowsTheModel` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestShippedKernelsBuildTheSerialConsoleIn` | `internal/appliance/kernelreg_test.go` | `LINUX-SERIAL-CONSOLE-x-6`, tagged positive: over the checkout, the last value of `CONFIG_SERIAL_8250` and `CONFIG_SERIAL_8250_CONSOLE` (and — amended 2026-12-18 for arm64 models in `spec-vpp-edge-4-octeon10-platform.md` — `CONFIG_SERIAL_AMBA_PL011` and `CONFIG_SERIAL_AMBA_PL011_CONSOLE` in arm64 fragments) in the fragments of the runtime kernel (`RuntimeKernelOptions`), and in the fragments `resolveKernelProfile` answers for every installer profile `registeredKernelProfiles` finds in `tools/installer-kernel/`, read by the same ordered fragment reader, is built in (`=y`). The test names no profile | |
| `TestDeriveConfigSetsSerialConsole` | `internal/appliance/instance/prepare_test.go` | The console reaches `SerialConsole`; an empty value leaves the field | |
| `TestBuildRendersModelConsole` | `internal/appliance/kernelargs_test.go` | AC-7: a model's console reaches the derived instance config, and a model that states none passes none, so the checked-in console stays | |
| `TestISOConsoleFollowsModel` | `internal/appliance/cmd_iso_test.go` | AC-8: the installer's command line names a model's console, and keeps the per-architecture console for a model that states none | |
| `TestISOCheckFollowsTheModel` | `internal/appliance/cmd_iso_test.go` | AC-15, the check: the firmware refusal, the per-profile kernel path, a no-model appliance with an invalid field refused before any prerequisite is checked, with the file, the field and the edit named and no `iso --check` repair, a no-model appliance with a valid config reported as today but for its kernel path. With the installer kernel missing, the kernel line of a named check reads `kernel:   missing` and names `./ze-host appliance --dir <base> kernel <name>` (red before: `run ./ze-host appliance kernel`, with no base directory and no name); `iso <name>` with its per-profile kernel missing names `./ze-host appliance --dir <base> kernel --profile <profile> <name>` (red before: `kernel --profile <profile>` with no base directory and no name) | |
| `TestISORepairsNameTheHostDriver` | `internal/appliance/cmd_iso_test.go` | AC-15, the other lines this spec changes, each through `runIso` with its output captured and the base directory of the test's appliance. It asserts only what the tree does not already assert: the `./ze-host appliance` spelling of the name, list and check repairs is `iso_diagnostics_test.go`'s (`TestISOCheckNameRefusalsGiveHostDriverRepair`, `TestISOCheckMissingConfigPreservesCauseAndRepair`, `TestISOInvalidNameRepairRetainsSelectedDirectory`, `TestISOBuildFailureGivesSelectedPrerequisiteCheck`), and every line already prints the constant. Cases: `--kernel` naming a path that does not exist names `./ze-host appliance --dir <base> kernel lab` (red before: `build the installer kernel or pass --kernel`, no command); an arm64 kernel for an amd64 appliance and an x86 kernel for an arm64 one, each given with `--kernel`, name `./ze-host appliance --dir <base> kernel lab` and say to leave `--kernel` out, with no `--arch` (red before: `./ze-host appliance kernel --target installer --arch amd64` and `... --arch arm64`); an image with no sidecar names `./ze-host appliance --dir <base> build lab`, and with `--image` given says to leave it out (red before: ``run `./ze-host appliance build <name>` ``); a GRUB builder that exits 3 and one that runs past a 300 ms limit, as `TestISOToolFailureNamesTheTool` stages them, each in a run with `--initrd <path> lab`, name `./ze-host appliance --dir <base> iso --keep-staging --initrd <path> lab`, each argument quoted as `shellArg` quotes it, and keep the tool's command line as the last line (red before: `Run ./ze-host appliance iso again with --keep-staging`, with no arguments); the same failure in a run that had `--keep-staging` says the staging directory was kept and names no rerun (red before: the same rerun sentence). `TestIsoRejectsKernelArchMismatch`, `TestIsoMissingChecksumPolicy` and `TestISOToolFailureNamesTheTool` stay as they are | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | The console's numeric parts are bounded by the rule of `spec-onie-1-hardware-model.md` (AC-24), which owns their boundary tests | N/A | N/A | N/A |

### Functional Tests

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `appliance-model-iso-needs-uefi` | `test/appliance/appliance-model-iso-needs-uefi.ci` | An ISO for a model that lists legacy BIOS alone is refused with the reason. The test writes that model into its scratch model directory: no shipped model lists legacy BIOS alone (AC-12). Drafted in `test/draft/appliance/` and promoted once seen red | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol and no peer.

## Files to Modify
- `internal/appliance/kernelargs.go` - the console passed to the derived instance
- `internal/appliance/instance/prepare.go` - `Options` gains the console; the patch sets `SerialConsole`
- `internal/appliance/cmd_iso.go` - the installer console from the model; the UEFI refusal; `--check <name>` validates the config and resolves the model and profile through `resolveISOInput`'s step; the repair lines of AC-15: the named check's kernel line as `./ze-host appliance --dir <base> kernel <name>`; the per-profile kernel refusal with `--dir <base>` and the name; the missing kernel file refusal naming `./ze-host appliance --dir <base> kernel <name>`; the two architecture refusals of `verifyKernelArch` as `./ze-host appliance --dir <base> kernel <name>`; the sidecar refusal of `readRequiredImageChecksum` as `./ze-host appliance --dir <base> build <name>`; the two messages of `isoToolFailed` as the rerun line, or the kept staging directory. `verifyKernelArch` and `readRequiredImageChecksum` take their repair from `resolveISOInput`, and `isoBuilderCall` gains the rerun line, which `buildISO` writes from the base directory, the name and the arguments `runIso` was given, carried in `isoOptions`. Each line is built from `kernelbuilder.HostDriver`
- `standards/linux/short/linux-serial-console.md` - when `TestShippedKernelsBuildTheSerialConsoleIn` lands with its tag, row x-6 trades its `{gap}` for `{single-polarity: positive; ...}` with the reason its "Design documents" row gives
- `docs/architecture/appliance/builder.md`, "Kernel command line" - four fields reach the command line, the fourth being `image.model` through the console its model states ("Documents departed from", item 1)
- `docs/architecture/appliance/build-artifacts.md` - the `--check` decision: the check also validates the named config and resolves its model and profile, as the build does
- `docs/architecture/appliance/iso-installer.md` - in "Traps", the sentence "`ze appliance iso --check <name>` checks the named appliance's architecture" is rewritten as AC-15 states; the installer's serial console comes from the model when it states one; the refusal of an ISO for a model whose firmware modes do not include UEFI
- `docs/architecture/appliance-serial-login.md` - the console is the model's, no longer one fixed value ("Documents departed from", item 2)
- `docs/architecture/vpp-host-tuning.md` - the stale `materializeDerivedParent` name, the "excludes `builddir`" sentence, and the console as a patched field

## Files to Create
- `test/appliance/appliance-model-iso-needs-uefi.ci`, drafted in `test/draft/appliance/` and promoted

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No daemon config |
| YANG validation constraints | N-A | Same reason |
| YANG custom validators | N-A | Same reason |
| CLI commands/flags | No | No command or flag is added; `iso` and `iso --check` change their checks and repair lines |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | N-A | Not a daemon config leaf |
| Functional test for new RPC/API | Yes | `appliance-model-iso-needs-uefi.ci` |
| Pipe completeness | N-A | Offline tooling with no pipe |
| Env var registration | No | No environment variable is added |
| Doctor check for runtime dependencies | No | No new runtime dependency: the ISO's existing prerequisite checks stay |
| Doctor code per problem class | No | The UEFI refusal and the check's validation are command errors with their fix |
| Prometheus counters/metrics | N-A | Build-host tooling exports no metrics |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | The feature page is `spec-onie-1-shipped-models.md`'s |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | `iso` keeps its syntax |
| 4 | API/RPC added/changed? | No | No RPC |
| 5 | Plugin added/changed? | No | No plugin |
| 6 | Has a user guide page? | No | `docs/guide/appliance.md` is the config spec's |
| 7 | Wire format changed? | No | Only the value after `console=` |
| 8 | Plugin SDK/protocol changed? | No | Untouched |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/linux/short/linux-serial-console.md`, row x-6 |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | Not a daemon feature |
| 12 | Internal architecture changed? | Yes | `builder.md`, `build-artifacts.md`, `iso-installer.md`, `appliance-serial-login.md`, `vpp-host-tuning.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors`; the pages of row 12 carry them |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No page shows a model's console |

## Design presentation

### What changes

Every build takes the console its model states, and keeps today's console
when the model states none. The ISO installer does the same. `iso` refuses a
model whose firmware cannot start a UEFI program, because the ISO boots under
UEFI only. `iso --check <name>` validates the config and follows the model as
the build does, and the repair lines of the `iso` path name the command that
fixes the named appliance.

### Before and after

1. An image for a box whose model states a console, as the two switch models do. Before: every image has `ttyS0,115200`. After: the image and the installer take the model's console; a model that states none keeps today's.
2. An ISO for a model that lists legacy BIOS alone. After: `ze-host appliance iso` refuses and says the ISO boots under UEFI only. No shipped model is refused.
3. `iso --check lab`. After: the check reports the same refusals the build would, looks up the installer kernel on the build's per-profile path, and validates the config, so an appliance with no model whose config holds an invalid field is refused with the file, the field and the edit, where today it can say ready for a config `iso lab` then refuses. A missing installer kernel reads `kernel:   missing` with the repair `./ze-host appliance --dir <base> kernel lab`, which builds the profile `lab` resolves, where today the line names `./ze-host appliance kernel`, which builds the default profile.
4. The rest of the `iso` path. Before: `iso lab` with an arm64 kernel for an amd64 appliance ends `rebuild with: ./ze-host appliance kernel --target installer --arch amd64`, which builds the `qemu` profile; an image with no sidecar says ``run `./ze-host appliance build <name>` ``; a failed xorriso says `Run ./ze-host appliance iso again with --keep-staging`. After: the first names `./ze-host appliance --dir <base> kernel lab`, the second `./ze-host appliance --dir <base> build lab`, the third `./ze-host appliance --dir <base> iso --keep-staging lab` with the run's other arguments.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Edit `SerialConsole` in the checked-in `gokrazy/ze/config.json` per build | The page forbids it (`vpp-host-tuning.md`), and concurrent builds share the file |
| Pass the console as a kernel argument from `kernelargs.go` | The packer already writes `console=<SerialConsole>`; a second `console=` argument would change which console `/dev/console` gets |
| `dell-s4048-on` lists legacy BIOS only, and `iso` refuses an appliance of that model | The refusal would rest on an absence nobody read ("What a model's firmware modes mean") |
| Two model fields: the mode the box's ONIE boots from disk in, and the modes its firmware can start | No code reads the first. The ONIE installer reads the booted mode on the switch itself (`spec-onie-3-installer.md`, Transformation Path step 3) |
| No firmware field and no ISO refusal (AC-12 dropped) | A box whose firmware starts no UEFI program would get an ISO that cannot start on it, and the operator would learn it at the box |

### Documents departed from

1. `docs/architecture/appliance/builder.md`, "Kernel command line". Before: "`image.hugepages`, `image.isolated-cpus` and `image.crash-dump` are the three appliance-config fields that reach the built image's `/cmdline.txt`." After: four fields reach it. The fourth is `image.model`, through the serial console its model states. The first three are rendered by `kernelargs.go` as kernel arguments, and the console is written by the packer from the derived instance config's `SerialConsole`. An appliance with no model, or with a model that states no console, keeps the command line it has today. What an operator sees: the `console=` argument of an image built for a model that states a console names that console.

2. `docs/architecture/appliance-serial-login.md`, opening paragraph. Before: "The gokrazy serial console (115200 baud on ttyS0) is the emergency access path." After: the serial console is the emergency access path, on the device and at the speed the appliance's model states, which is ttyS0 at 115200 for `generic`, for a model that states no console, and for every appliance built before this work. What an operator sees: nothing changes unless they name a model whose console differs; then the login gate appears on that model's console instead of on a port the box may not have. The gate follows the console with no change to the runtime (the three `gokrazy-build-pins.md` rows cited in "Design documents").

### What a model's firmware modes mean

A model lists firmware modes: legacy BIOS, UEFI or both. The list means the
modes the box's firmware can start a boot program in, not the mode a system
already on the box was booted in. The author of this design chose that
meaning, because one piece of code branches on the list: `iso` refuses a
model whose list lacks UEFI (AC-12), and what that refusal needs to know is
whether the firmware can start the ISO's UEFI loader. The ONIE installer does
not need the list to choose its boot path: it reads the mode the switch's
ONIE booted in on the switch itself (`spec-onie-3-installer.md`,
Transformation Path step 3). `model show` prints the list, and the ONIE
installer file carries it in its description (that spec's step 1). What the
meaning decides for the shipped models, `dell-s4048-on` listing both modes
among them, is `spec-onie-1-shipped-models.md`, "Where each model value comes
from". The alternatives are under "Alternatives set aside".

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | None in this spec | The meaning of the firmware modes is the author's, stated above for him to see; the choices of the set are in `spec-onie-1-shipped-models.md` | - |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- `iso` reads the model's firmware modes and console
   - Tests: `appliance-model-iso-needs-uefi.ci`
   - Files: `cmd_iso.go`
   - Verify: the test fails because `iso` reads no model
2. **Phase: The console** -- the derived instance config and the installer console
   - Tests: `TestDeriveConfigSetsSerialConsole`, `TestBuildRendersModelConsole`, `TestISOConsoleFollowsModel`, `TestShippedKernelsBuildTheSerialConsoleIn`
   - Files: `kernelargs.go`, `instance/prepare.go`, `cmd_iso.go`, `builder.md`, `appliance-serial-login.md`, `vpp-host-tuning.md`, `standards/linux/short/linux-serial-console.md`
   - Verify: the tests pass. `TestShippedKernelsBuildTheSerialConsoleIn` adds the tag `RFC requirement: LINUX-SERIAL-CONSOLE-x-6`, so the same change owes, from the main thread, `./le rfc discriminate stem linux-serial-console`, then `./le rfc record` for the tag (a fragment set with `CONFIG_SERIAL_8250_CONSOLE=m`), then `./le rfc check`, which must accept x-6 `{single-polarity: positive}`
3. **Phase: The ISO** -- the UEFI refusal, `--check <name>` on the build's step, the repair lines
   - Tests: `appliance-model-iso-needs-uefi.ci`, `TestISOCheckFollowsTheModel`, `TestISORepairsNameTheHostDriver`
   - Files: `cmd_iso.go`, `build-artifacts.md`, `iso-installer.md`
   - Verify: the tests pass; each red-before assertion of the two tests fails first on today's text

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | The user stories have a working path |
| Correctness | `iso --check <name>` and `iso <name>` refuse the same configs; a model with no console changes no command line |
| Naming | `SerialConsole` is the packer's own key |
| Data flow | The console reaches the image only through `instance.Options` and `deriveConfigJSON`; the check calls the build's step and holds no copy of it |
| Operator errors and doctor codes | Each repair line is built from `kernelbuilder.HostDriver` and names the appliance's base directory and name where it has one |
| Rule: no layering | `iso --check` drops its own kernel lookup (`defaultISOKernelPath` on the named path) for the build's per-profile path |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The model's console in the image | `TestBuildRendersModelConsole` passes |
| The UEFI refusal | `./le test functional appliance` runs `appliance-model-iso-needs-uefi` |
| `iso --check` on the build's step | `TestISOCheckFollowsTheModel` passes |
| Row x-6 | `./le rfc check` accepts it `{single-polarity: positive}` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | The console reaches the packer and GRUB only after the model file's console rule accepted it |
| Shell quoting | Each argument of the rerun line is quoted with `shellArg` |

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
| The console travels as `SerialConsole` in the derived instance config | A kernel argument from `kernelargs.go`; an edit of the checked-in config | The packer already writes that field after `console=tty1`, and the derived config is the existing per-build route |
| A model's firmware modes are the modes its firmware can start a boot program in | Legacy BIOS only for a switch whose ONIE is built without UEFI; two fields; no field and no ISO refusal | The one code that branches on the list is the ISO refusal, which needs that meaning |
| `iso --check <name>` calls the build's validation, model and profile step | Teaching the check the model on its own | A second resolution is the drift `build-artifacts.md` forbids |

## Known Limitations
- The PXE installer's console is chosen per architecture by the image server (`internal/plugins/imageserver/handler.go`) and does not follow the model: a PXE server serves many appliances and knows none of them. A box whose console differs from the default is installed from the ISO or from ONIE.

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
- [ ] AC-7, AC-8, AC-12 and AC-15 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/appliance/`, `./le test unit pkg path ./internal/appliance/instance/`, `./le test functional appliance` and `./le rfc check`
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (N-A: owned by `spec-onie-1-hardware-model.md`)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: no protocol)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove` the spec's path only, in the same `./le commit create` script
