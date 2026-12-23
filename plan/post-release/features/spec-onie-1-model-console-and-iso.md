# Spec: onie-1 -- the model's console, and the model at the ISO

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | A per-model console and ISO check serve the hardware model input, added platform support for the builder; today's images build and boot without it. |
| RFC gaps | LINUX-SERIAL-CONSOLE-x-6 |
| Depends | spec-onie-1-hardware-model (the model file's `console` and `firmware` keys), spec-onie-1-model-in-appliance-config (`image.model`, `Validate` and the installer profile accessor), spec-onie-1-runtime-fragment-reader (`RuntimeKernelOptions`, which the serial console test gives each kernel's fragment list) |
| Phase | DESIGN |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent: `spec-onie-0-umbrella.md` (owner decisions D-1 to D-16; D-2 and D-13 bind this spec). One of the five hardware model specs, listed in `spec-onie-1-hardware-model.md`.

## Task

A model may state the serial console of its box. After this work the image
and its ISO installer take that console, and a model that states none keeps
the consoles every image has today: the checked-in gokrazy config's
`ttyS0,115200` for the image, the per-architecture console for the ISO
installer. The console travels through the derived instance config the build
already writes, as `SerialConsole`, which the packer writes into the image's
command line, so the checked-in `deploy/appliance/ze/config.json` is never edited.

The ISO follows the model in two more ways. `iso` refuses a model whose
firmware modes do not list UEFI, because the ISO boots under UEFI only
(`u-boot` and dual `uefi`/`u-boot` models are served by `ze appliance usb`,
see `plan/post-release/features/spec-appliance-uboot-boot-and-install.md`). And
`iso --check <name>` validates the named config and resolves its model and
installer profile through the same function as the build, where today it
reads the architecture alone and looks the kernel up on another path. It also
tests the kernel's architecture as the build does, where today it tests only
that the file exists. It looks at no image. The repair lines of the `iso` path
then name the command that fixes the named appliance: the profile it resolves,
its base directory and its name.

The serial console is useful only on a kernel that builds it in; the
kernel's serial console document says so (`standards/linux/short/linux-serial-console.md`,
row x-6), and this spec asserts it of every kernel Ze ships.

## Required Reading

### Architecture Docs
- [ ] `internal/appliance/README.md` and `docs/architecture/appliance/README.md`
  → Constraint: every instruction an `internal/appliance` message prints names the host driver through `kernelbuilder.HostDriver` (`internal/appliance/kernelbuilder/driver.go`), as `./bin/ze-host appliance ...`.
- [ ] `docs/architecture/appliance/builder.md`, "Kernel command line"
  → Constraint: three appliance-config fields reach the image's command line today, as pure functions of the config in `kernelargs.go`.
- [ ] `docs/architecture/appliance/gokrazy-build-pins.md`, "Derived parent instances keep the builddir pins" and "Facts"
  → Constraint: a per-build value goes through the derived parent, which keeps the builddir pins; the packer's `writeCmdline` writes `console=tty1`, then `console=<SerialConsole>`.
- [ ] `docs/architecture/appliance/iso-installer.md`
  → Constraint, read in `isoKernelConsoleArgs` and stated on no page: today's installer command line carries the screen console `tty0` after the serial one; a model that states a console states the serial one only, so it replaces the serial argument and `console=tty0` stays.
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
- [ ] `internal/appliance/build_update.go` `writeGokUpdate` and `internal/appliance/instance/kernelpkg.go` `addLinuxNotice` - two other writers of the derived instance `config.json`. Each decodes it into a map of raw values and writes the whole map back, so a key neither names is kept: `addLinuxNotice` adds a file to `PackageConfig`, and `writeGokUpdate` sets `Update` and, when the build has image signing keys, adds a file to `PackageConfig`.
- [ ] `internal/le/test/deployment/gokrazyimage.go` `prepareInstance`, `instanceConfig` - the deployment proof writes `<work>/gokrazy-parent/ze/config.json` from the checked-in file, decoded into a generic map with the proof's environment added, then hands that parent to `le build gokrazy`, whose `prepareArgs` (`internal/le/build/gokrazy/gokrazy.go`) passes it to `instance.Prepare` with `Options` that hold no kernel arguments.
- [ ] `deploy/appliance/ze/config.json` - `SerialConsole` is `ttyS0,115200` for every image.
- [ ] `internal/appliance/kernelbuilder/driver.go` - `HostDriver` is the one constant, `./bin/ze-host`, that every instruction the appliance packages print names.
- [ ] `internal/appliance/cmd_iso.go` - `isoKernelConsoleArgs` chooses the installer console by architecture only. `resolveISOInput`, on the build path, calls `LoadConfig` then `Validate`. `runIso`, on the `--check <name>` path, calls `LoadConfig` only, takes `image.arch` from it, and exits non-zero before `checkISOPrerequisites` when the file cannot be read; `--check` with no name loads no config. Every line of the `iso` path that names a Ze command prints the host driver from `kernelbuilder.HostDriver`, as every message of `internal/appliance` does, and the name, list and build-failure repairs of `runIso` name `./bin/ze-host appliance --dir <base> ...`. What the other lines do not carry is the appliance: the missing-kernel line of `checkISOPrerequisites` (`kernel:   missing (run ./bin/ze-host appliance kernel)`) and the per-profile refusal of `resolveISOInput` (`run ./bin/ze-host appliance kernel --profile <profile> or pass --kernel`) name no `--dir` and no name, so on a named check the line builds the default profile rather than the one the appliance resolves; the two architecture refusals of `verifyKernelArch` end `rebuild with: ./bin/ze-host appliance kernel --target installer --arch amd64` (and `arm64`), which builds the `qemu` default whatever the appliance resolves and says nothing of a `--kernel` the operator gave; `readRequiredImageChecksum` refuses a missing `.sha256` sidecar with ``run `./bin/ze-host appliance build <name>` to create it``, a placeholder, and says nothing of an `--image` given; `isoToolFailed` says `Run ./bin/ze-host appliance iso again with --keep-staging` with none of the run's arguments, even when the run had `--keep-staging`; and the missing kernel file refusal of `resolveISOInput` says `build the installer kernel or pass --kernel`, naming no command. `verifyKernelArch(path, arch)`, `readRequiredImageChecksum(imgPath)` and `isoToolFailed` (through `isoBuilderCall`) are given neither the appliance's name nor the base directory. How a refusal is printed decides two things below. `resolveISOInput` puts the config file's path in front of a `Validate` error, but when that error holds an `opererr.Error`, `runIso` prints the `opererr.Error` alone and the path in front of it is lost; so an operator error of the validation, model and profile step must name the config file itself. Any other error `runIso` wraps with the repair `iso --check <name>`, which cannot help when the check refuses for the same reason; so each refusal of that step must be an operator error with a repair of its own. The same holds of four refusals after that step, each a plain error today: the missing per-profile kernel, the missing `--kernel` file, the kernel `verifyKernelArch` refuses and the image with no `.sha256`. Each holds its advice, when it has any, in its text, and `runIso` prints `fix: ... iso --check <name>` below it. A config file that is read and does not decode ends in the same `iso --check <name>` on `iso <name>`, and in `./bin/ze-host appliance --dir <base> list` on the check. The check tests only that a kernel file exists (`checkISOPrerequisites`, through `resolveISOArtifact`), so it reports a kernel of the other architecture ready; only `resolveISOInput` calls `verifyKernelArch`. The check looks at no image and no sidecar, and `resolveISOInput` looks at both before the kernel. Every refusal goes to stderr with exit code 1; the prerequisite report goes to stdout, and exits 1 when a prerequisite is missing and 0 when none is.
- [ ] `internal/appliance/cmd_kernel.go` - `resolveInstallerKernel` answers an installer kernel cache entry that exists without looking at its bytes, and builds or downloads only when there is none. `runKernel` has no flag that rebuilds an existing entry, and its `--evict-cache` keeps the entry a build can still serve. So `kernel <name>` repairs a missing entry, and does nothing for an entry that holds the wrong kernel: removing the file does. `isoKernelCachePath` (`cmd_iso.go`) and `kernel <name>` compute the same cache key.
- [ ] `internal/appliance/config.go` - `LoadConfig` answers a file it cannot read as `read <path>: <cause>` and one it cannot decode as `parse <path>: <cause>`, both plain errors. It refuses an unknown key, and it gives no offset.
- [ ] `internal/appliance/iso_diagnostics_test.go` - `TestISOCheckNameRefusalsGiveHostDriverRepair`, `TestISOCheckMissingConfigPreservesCauseAndRepair`, `TestISOInvalidNameRepairRetainsSelectedDirectory` and `TestISOBuildFailureGivesSelectedPrerequisiteCheck` already assert the `./bin/ze-host appliance` spelling of the name, list and `iso --check` repairs. `TestIsoRejectsKernelArchMismatch`, `TestIsoMissingChecksumPolicy` (`cmd_iso_test.go`) and `TestISOToolFailureNamesTheTool` (`build_stop_test.go`) assert the refusal and the tool's command line, and none asserts the repair text of the lines above.
- [ ] `deploy/kernel/runtime/kernel.config`, `deploy/kernel/installer/kernel.config` - each sets `CONFIG_SERIAL_8250=y` and `CONFIG_SERIAL_8250_CONSOLE=y`, and no manifest or test asserts them. The installer file also sets `CONFIG_SERIAL_AMBA_PL011=y` and `CONFIG_SERIAL_AMBA_PL011_CONSOLE=y`, the driver of `ttyAMA`. The runtime file sets neither, though its comment names `ttyAMA0` for arm64: the arm64 `defconfig` of Linux v7.3 supplies both, and the five arm64 runtime kernels in the Mac's cache, read on 2026-12-22, hold both `=y` (`gokrazy-build-pins.md`, "Facts"). On amd64 the two lines set nothing: `SERIAL_AMBA_PL011` depends on `ARM_AMBA`, a symbol with no prompt that nothing an x86 configuration can set selects (the same page, "Facts"; A-10).

**Behavior to preserve:**
- A model that states no console, and `generic`, leave the image's and the ISO installer's consoles as today.
- The PXE installer keeps its per-architecture console.
- Every refusal of the `iso` path keeps its problem text and its cause, and a tool failure keeps the tool's command line as the last line of the tool's own error, directly above the `fix:` line `runIso` adds.

**Behavior to change:**
- The image's serial console is the model's when it states one (AC-7), and so is the ISO installer's (AC-8).
- `iso` refuses a model whose firmware modes do not list UEFI (AC-12).
- `iso --check <name>` validates the config and resolves the model and profile as the build does, and exits 1 on a kernel `verifyKernelArch` refuses; the repair lines of the `iso` path name the appliance's base directory, its name and the profile it resolves (AC-15).
- A config file that does not decode, and the four refusals after the validation step (the per-profile kernel missing, the `--kernel` file missing, a kernel `verifyKernelArch` refuses, an image with no `.sha256`), each end in a `fix:` line of their own, no longer in `iso --check <name>` (AC-15).
- The serial console is asserted built in for every shipped kernel (row x-6), and `deploy/kernel/runtime/kernel.config` states the two PL011 symbols the arm64 `defconfig` supplies today, so a `defconfig` change cannot drop the `ttyAMA` console of an arm64 model unseen.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Derived instance config | `internal/appliance/instance/prepare.go` `deriveConfigJSON`, `instance.Options` | Copies the gokrazy instance and patches its kernel arguments, for the appliance build and for `le build gokrazy` | extends: `Options` gains the serial console and the patch sets `SerialConsole`; an empty value leaves the field as the checked-in config has it |
| Kernel arguments of a build | `internal/appliance/kernelargs.go` `resolveBuildParentDir` | Computes per-build kernel arguments and asks `instance` for a derived directory | extends: also passes the model's serial console, when the model states one |
| Installer console choice | `internal/appliance/cmd_iso.go` `isoKernelConsoleArgs` | Chooses the console by architecture | extends: the ISO installer's serial console comes from the model; a model that states none leaves the per-architecture values |
| ISO readiness check | `cmd_iso.go` `runIso` (`--check <name>`), `checkISOPrerequisites`, `defaultISOKernelPath` | Loads the named appliance without `Validate`, for its architecture only, and checks only that a kernel file found by `defaultISOKernelPath` exists, never the per-profile path the build uses nor the kernel's architecture | extends: `--check <name>` validates the config and resolves the model, the installer profile and the firmware refusal through `resolveISOInput`'s validation, model and profile step, so that part of the report cannot drift from the build (`build-artifacts.md`). A config that does not decode, or that `Validate` refuses, ends the check before `checkISOPrerequisites`, naming the config file and the edit. The kernel it finds goes through `verifyKernelArch`, and a refused one makes the check exit 1. It still looks at no image (Known Limitations). `--check` with no name is unchanged |
| The repair lines of the `iso` path | `cmd_iso.go`, every line printed through `kernelbuilder.HostDriver` | Name `./bin/ze-host appliance ...`; some carry no base directory, name or profile, and a plain error gets `iso --check <name>` below it | extends: the four refusals of AC-15 after the validation step become operator errors with their own fix. `verifyKernelArch` and `readRequiredImageChecksum` take their repair line from `resolveISOInput`, which holds the name and the base directory, and `isoBuilderCall` gains a field for the rerun line `buildISO` writes from them and the operator's arguments, carried in `isoOptions`, so no function below `runIso` reads the base directory or the name on its own. A failed tool's command line stays directly above the `fix:` line |
| The installer kernel cache | `internal/appliance/cmd_kernel.go` `resolveInstallerKernel` | Answers an existing cache entry without looking at its bytes, and builds or downloads only when there is none | does not apply: `kernel` is not changed. Because it returns the entry it finds, the repair of a refused cache entry removes the file first (AC-15), as the refusals of a runtime kernel entry already do (`instance/kernelpkg.go` `checkKernelArch`) |
| PXE installer console | `internal/plugins/imageserver/handler.go` iPXE script | Chooses the installer console per firmware architecture | does not apply: a PXE server serves many appliances and knows none of their models (Known Limitations) |
| The ordered fragment reader | `internal/appliance/kernelreg.go` `RuntimeKernelOptions` (`spec-onie-1-runtime-fragment-reader.md`) | Answers the last value of each symbol over the ordered fragment list it is given | extends: `TestShippedKernelsBuildTheSerialConsoleIn` gives it the list `RuntimeKernelLayers` answers for the runtime kernel, and the `Fragments` of `resolveKernelProfile` for each installer profile. The function is not changed |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | The console and the firmware modes are read from the model the registry resolves; no code names a model |
| `docs/architecture/appliance/builder.md` | Kernel command line | `// Design:` page of `build_update.go`; anchored to `kernelargs.go`; a page this spec modifies | "`image.hugepages`, `image.isolated-cpus` and `image.crash-dump` are the three" | departs | The page counts three appliance-config fields that reach the built image's command line. `image.model` becomes a fourth, when the model it names states a serial console: the packer writes that console into the command line (the `writeCmdline` row below). The three existing fields stay pure functions of the config in `kernelargs.go`; the console does not pass through them, it travels as its own field of the derived instance config. See "Documents departed from" |
| `docs/architecture/appliance/kernel-profiles.md` | Decisions | anchored to `kernelargs.go` | "there is no second check and no other kernel to check." | agrees | `TestShippedKernelsBuildTheSerialConsoleIn` reads fragment files, never a built kernel, so it is no second check of a built kernel |
| `docs/architecture/appliance/build-artifacts.md` | Decisions | a page this spec modifies | "Doctor checks test for the artifact, not for the build tool." | agrees | The installer kernel the check looks for is still an artifact on disk; the check gains no test for a build tool |
| `docs/architecture/appliance/build-artifacts.md` | Decisions | a decision AC-15 rests on | "`ze appliance iso --check` calls the same resolution functions as the ISO build itself, so the readiness report cannot drift from the build." | agrees | Today `--check` resolves its kernel through another path and does not validate the config, which the build does. It also reports ready a kernel of the other architecture, which the build refuses. This work moves it onto the build's per-profile path, validation and `verifyKernelArch`, which repairs the three drifts. One difference stays: the check looks at no image, so the page's sentence is brought up to date with that limit (Known Limitations) |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Derived parent instances keep the builddir pins | anchored to `kernelargs.go`; the `// Design:` page of `instance/prepare.go` and `instance/kernelpkg.go` | "An appliance config that asks for hugepages cannot be built from the tracked" | agrees | The console travels through the same derived parent, so the pins this page protects are kept by the existing path |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (assumption A-1, AC-7) | "The packer's `writeCmdline` writes the image's `/cmdline.txt` as `console=tty1`, then `console=<SerialConsole>` from the instance config, then the kernel package's `cmdline.txt`, then the config's `KernelExtraArgs`; it writes no serial `console=` argument when the value is `disabled` or `off`, writes the value `UART0` as `console=serial0,115200`, and an empty value reads as `serial0,115200`." | agrees | The model's console is set as `SerialConsole` in the derived instance config, and this function writes it as the image's serial `console=` argument, after `console=tty1`. A model that states no console leaves the checked-in `ttyS0,115200`, so the packer's own default never applies |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the serial login, "Documents departed from" item 2) | "The pinned runtime's `runWithCtty` opens the serial shell's standard input, output and error on the last device listed in `/sys/class/tty/console/active`." | agrees | The serial shell, and the login gate in front of it, opens on the last console the kernel lists, which with the row below is the serial console the packer wrote |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the serial login) | "For `console=` arguments that name devices of different types, Linux connects `/dev/console` to the last one, and the last entry of `/sys/class/tty/console/active` is the device connected to `/dev/console`." | agrees | The packer writes `console=tty1` then the serial console, a device of another type. No later argument names a console: the kernel package's command line (`kernelCmdline`, `instance/kernelpkg.go`) holds none, `kernelargs.go` holds no `console`, and the checked-in `KernelExtraArgs` are `loglevel=8` and `printk.devkmsg=on`. A model cannot state a virtual terminal (AC-24 of `spec-onie-1-hardware-model.md`) |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (Changed-Wire Census, the built image's command line) | "The pinned runtime's `testbootCmdline` appends `gokrazy.try_boot_inactive=1` to the command line unless an argument already equals it, and leaves every other argument as it finds it." | agrees | A testboot rewrite keeps the `console=` argument the build wrote, so a model's console needs no change to the update path |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the PL011 lines of `kernel.config`, `TestShippedKernelsBuildTheSerialConsoleIn`) | "Ze's kernels keep the `CONFIG_SERIAL_8250_NR_UARTS` of the `defconfig` they start from: `RunWorker` runs `make ARCH=<arch> defconfig` for the runtime and the installer kernel alike, with `arm64` or `x86_64` as the architecture, and no file under `deploy/kernel` names the symbol. The emitted configuration of the arm64 runtime kernel holds `CONFIG_SERIAL_8250_NR_UARTS=8`, `CONFIG_SERIAL_AMBA_PL011=y` and `CONFIG_SERIAL_AMBA_PL011_CONSOLE=y`." | agrees | The arm64 runtime kernel already builds the `ttyAMA` console in, from `defconfig`. Stating the two symbols in `kernel.config` changes no arm64 kernel and lets the test see them. The fact says nothing of amd64; the next row does |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (A-10, the PL011 lines of `kernel.config` on amd64) | "In Linux v7.3 `config SERIAL_AMBA_PL011` is a tristate that depends on `ARM_AMBA`, and `config SERIAL_AMBA_PL011_CONSOLE` is a bool that depends on `SERIAL_AMBA_PL011=y`; neither entry names an architecture, and only `arch/arm/mach-versatile/Kconfig` selects either. `config ARM_AMBA` is a bool with no prompt and no default, so it is set only when another symbol selects it, and nothing an x86 configuration can set selects it: no Kconfig file under `arch/x86` names `ARM_AMBA`, and two files outside `arch/` select it, `drivers/hwtracing/coresight/Kconfig` in `CORESIGHT`, which depends on `ARM` or `ARM64`, and `drivers/soc/renesas/Kconfig` in `ARCH_RZN1`, a bool with no prompt that only `ARCH_R9A06G032` selects, inside `if ARM && ARCH_RENESAS`. So on x86 a fragment that asks for the two PL011 symbols sets neither." | agrees | The two lines `kernel.config` gains change no amd64 kernel. A `.require` row for either symbol would refuse every amd64 build, because each manifest applies to both architectures, so none is added |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (Known Limitations, the speed of a `ttyAMA` console) | "In Linux v7.3 the ARM PL011 driver's `pl011_console_setup` starts a `ttyAMA` console from 38400 baud, no parity, 8 bits and no flow control. When the port's vendor data does not set `fixed_options`, it replaces them with what `uart_parse_options` reads from the console's options, or, for a console with no options, with the speed, parity and bits `pl011_console_get_options` reads from a port that is already enabled. When the vendor data sets `fixed_options`, it takes the port's `fixed_baud` as the speed and does not read the console's options. In each case it hands the result to `uart_set_options`." | agrees | A model's console always states a speed (AC-24 of `spec-onie-1-hardware-model.md`), so a port without `fixed_options` runs at the stated speed. The other kind is a Known Limitation |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (Known Limitations, the ports whose speed is fixed) | "In Linux v7.3 two vendor data entries of the PL011 driver set `fixed_options`: `vendor_sbsa`, the UART of Arm's Server Base System Architecture, and `vendor_qdt_qdf2400_e44`. For such a port `sbsa_uart_probe` sets `fixed_baud` to the device tree's `current-speed`, or to 115200 when the port has no device tree node, and `sbsa_uart_set_termios` reports that speed with 8 bits, no parity and no hardware flow control, whatever it is asked for. The driver writes no baud-rate register (`REG_IBRD`, `REG_FBRD`) and no line control register for such a port, at console setup, at startup or when the console writes, so the hardware keeps the speed its firmware set, and `fixed_baud` is only the speed the driver reports. A comment in `sbsa_uart_set_termios` says that the SBSA UART supports only 8 bits, no parity and 1 stop bit, without hardware flow control." | agrees | On such a port the box prints at the speed its firmware set, whatever the model states. The builder writes the stated value either way |
| `docs/architecture/appliance/ota-push.md` | Decisions | not derived: read because a push carries the command line a build wrote (Changed-Wire Census) | | silent | A push sends the boot files of the built image, and its `bootonly` step rewrites both command-line files with the running device's root identity; those files carry whatever `console=` the build wrote. This spec changes no push code |
| `docs/architecture/vpp-host-tuning.md` | Kernel arguments go through a derived instance config | `// Design:` page of `kernelargs.go`; a page this spec modifies | "The checked-in `deploy/appliance/ze/config.json` is never edited." | agrees | The model's console is patched into the derived config; the checked-in file keeps its one console value. The page names `materializeDerivedParent`, which no longer exists (the producer is `instance.deriveConfigJSON`); this work corrects the name, corrects the sentence that the patch "excludes `builddir`" (`instance.Prepare` copies it), and adds the console to the fields the derived config patches |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | decision of 2026-11-23 | "When Ze does not believe the host has enough resources for VPP to remain stable, it warns and still starts VPP. The requirement changes with the configuration and with what else runs on the host (on a general Linux install other programs take memory too), so the check runs at every start against the machine as it is then, and a warning tells the operator they are taking a risk. A measurement the operator recorded on their own hardware stops the warning on that hardware, and the operator can silence the warning with an environment value, set in the configuration or in the OS environment" | agrees | This spec adds no check of host resources and changes no VPP start behaviour. Its refusals (an ISO for a model whose firmware modes do not include UEFI, a config `iso --check` validates) are on the build host, which that decision does not cover |
| `docs/architecture/appliance/iso-installer.md` | Traps | `// Design:` page of `cmd_iso.go`; a page this spec modifies | "Names embedded in the GRUB kernel command line must survive two parsers." | agrees | The console value's characters are letters, digits and one comma (`spec-onie-1-hardware-model.md`, AC-24), so it survives both parsers. The section's sentence "`ze appliance iso --check <name>` checks the named appliance's architecture" is rewritten: the check also validates the named config, resolves its model and installer profile as the build does, and tests the architecture of the kernel it finds (AC-15). The page gains the statement that the installer's serial console comes from the model when the model states one, and the refusal of an ISO for a model whose firmware modes do not include UEFI |
| `docs/architecture/appliance/iso-installer.md` | Decisions | a statement AC-12 rests on | "The ISO boots under UEFI only." | agrees | `iso` refuses a model whose firmware modes do not list UEFI (AC-12), because the ISO has no BIOS boot image: `runISOBuilder` gives xorriso one El Torito boot image, the EFI image `EFI/BOOT/efiboot.img`, for the GRUB targets `x86_64-efi` and `arm64-efi`. Amended 2026-12-21: `ze appliance iso` stays UEFI-only while `u-boot` (and dual `uefi`/`u-boot`) models are served by `ze appliance usb` (`plan/post-release/features/spec-appliance-uboot-boot-and-install.md`) |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-28 (D-2 of the umbrella) | "The appliance builder takes the hardware model as an input, and the same input covers the Intel N100 mini PC. In Thomas's words (voice-transcribed): "We should be able to pass the model to the builder (same for N100)"." | agrees | `build` and `iso` take the console from the model, and `iso` its firmware modes, for every model alike: a switch and the N100 board go through the same code |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-29 (D-13 of the umbrella) | "no code, option, test or page depends on the spelling n100, and renaming the model changes only its own declaration." | agrees | The code and the messages take a model's name from the config. Every test of this spec writes models with names of its own (`box-a`), and no page this spec edits spells a shipped model's name |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-12-21 (`spec-appliance-uboot-boot-and-install.md`) | "Ze appliance images and installer media support whatever firmware a vendor ships on the box, UEFI or U-Boot, rather than requiring a specific bootloader from the supplier." | agrees | `ze appliance iso` stays UEFI-only for optical/Ventoy media, while `ze appliance usb` (`spec-appliance-uboot-boot-and-install.md`) serves `u-boot` and dual `uefi`/`u-boot` models |
| `docs/architecture/appliance-serial-login.md` | Appliance Serial Console Login | a page this spec modifies | "The gokrazy serial console (115200 baud on ttyS0) is the emergency access path." | departs | The page states one console for every appliance. After this work the serial console is the one the appliance's model states, and today's one when the model states none. The login gate follows it because the runtime opens the serial shell on the last console the kernel lists (the `gokrazy-build-pins.md` rows above). See "Documents departed from" |
| `standards/linux/short/linux-serial-console.md` | Compliance Checklist | a contract obligation the console rests on (the summary's one modal site) | "[LINUX-SERIAL-CONSOLE-x-6] [MUST] You must compile serial support into the kernel and not as a module. (§x)" | agrees | `deploy/kernel/runtime/kernel.config` and `deploy/kernel/installer/kernel.config` set `CONFIG_SERIAL_8250=y` and `CONFIG_SERIAL_8250_CONSOLE=y`, and nothing asserts them; `TestShippedKernelsBuildTheSerialConsoleIn` does, with the two PL011 symbols of the arm64 console, tagged positive, and the row becomes `{single-polarity: positive}`, because the obligation is a build input of Ze's own kernels with no operator input that could break it. The row's `{gap}` text today credits that test to `spec-onie-1-hardware-model.md`; the test is this spec's, and the edit that replaces the gap removes the wrong credit |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze-host appliance build <name>`, `ze-host appliance iso <name>` and `ze-host appliance iso --check <name>` for an appliance whose config names a model.
- Format at entry: the appliance config's `image.model`, resolved through the registry to the model's `console` and `firmware`.

### Transformation Path
1. `build` passes the model's console to `resolveBuildParentDir`, which puts it in `instance.Options`; `deriveConfigJSON` sets `SerialConsole`. A model that states no console passes none, and the checked-in value stays (AC-7).
2. `iso` writes the model's console as the installer's serial console in `grub.cfg` through `isoKernelConsoleArgs`; a model that states none leaves the per-architecture console (AC-8).
3. `iso` refuses a model that states firmware modes and does not list UEFI. A model that states no firmware mode (`generic`) is not refused. This refusal is the one place the builder branches on a model's firmware modes ("What a model's firmware modes mean") (AC-12).
4. `iso --check <name>` calls the validation, model and profile step of `resolveISOInput`; a refused config or model ends the check there, with the error the build prints for it: the step answers an operator error that names the config file or the model file itself, and `runIso` prints it unchanged on both paths. `Validate` returns a refusal that is not about a model as a field error, which holds the field's JSON path, and the step builds the operator error and its edit from that path. `LoadConfig` returns a file it cannot decode as a decode error, and the step builds the operator error that ends `fix: correct the JSON in <config file>`. The check then looks for the model's installer kernel on the build's per-profile path, runs `verifyKernelArch` on the one it finds, and exits 1 when that refuses it. It looks at no image (AC-15).
5. Each repair line of the `iso` path is built in `runIso` or `resolveISOInput` from the base directory, the name, the kernel's cache file and the operator's arguments, and handed down. The four refusals after the step of item 4 are operator errors, so `runIso` prints them unchanged. `isoToolFailed` takes the rerun line from `isoBuilderCall` and keeps the tool's command line last, directly above the `fix:` line `runIso` adds (AC-15).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Builder ↔ gokrazy packer | The derived parent directory's config carries the console as `SerialConsole` | No |
| Builder ↔ ISO installer | The installer's kernel command line in `grub.cfg` carries the console | No |

### Changed-Wire Census

**Search evidence:** the formats this spec changes are the derived instance `config.json` (`SerialConsole`), the runtime kernel fragment `deploy/kernel/runtime/kernel.config` (two lines, in the grammar it has) and, by value only, the built image's `/cmdline.txt`, its boot loader entry and the ISO's `grub.cfg`: only the value after `console=` changes, and every reader takes it as it finds it (gokrazy `update.go` `testbootCmdline`; the `bootonly` push; `internal/test/fixture/install_fixture.go`; `cmd_iso_test.go`). The derived instance `config.json` has four writers: the deployment proof's `prepareInstance`, then `deriveConfigJSON`, then `addLinuxNotice` in the same `instance.Prepare` call, then `writeGokUpdate` from the build when the image carries updater credentials. A search of non-test `internal` and `cmd` files for `"config.json"` finds no other writer of an instance config: `internal/le/test/qemu/hostname.go` reads the checked-in file, `internal/le/repo/featuretags/featuretags.go` rewrites its feature tags, and the other hits are Docker and OCI files. Existing users of `iso --check <name>` were searched for (`--check` in `internal/appliance`, `internal/test/fixture`, `internal/le/test/qemu`, `test/appliance` and `test/installer`), because the check gains `Validate`: three unit test files run a named check and no `.ci`, fixture or QEMU harness does. `iso_grub_selection_test.go` and `iso_custom_builder_check_test.go` check the shared test appliance, whose config is `DefaultConfig` with only the architecture changed (`rewriteIsoTestConfig`), which `Validate` accepts; `iso_diagnostics_test.go` checks a name with no config, which fails at `LoadConfig` as today. None changes its result. The readers of `deploy/kernel/runtime/kernel.config` were searched for on 2026-12-22 by the file's name, its directory, `runtimeKernelConfigDir`, `RuntimeKernelLayers` and `pathGokrazyKernelConfig`, over the Go, workflow, shell and `.ci` files outside `vendor` and `third_party`. No reader names `SERIAL_AMBA_PL011`. This spec's census carries that one file; `spec-onie-1-shipped-models.md` carries `runtime.config` and `runtime.require`, which this spec does not edit.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| derived instance `config.json`, `SerialConsole` | writer | `internal/le/test/deployment/gokrazyimage.go` `prepareInstance`, `instanceConfig`, before `le build gokrazy` passes that parent to `instance.Prepare` (`internal/le/build/gokrazy/gokrazy.go` `prepareArgs`) | decodes the checked-in config into a generic map, adds the proof's environment, encodes the whole map | preserved: it writes no console, the map keeps every key, and `prepareArgs` passes no console in `Options`, so `deriveConfigJSON` leaves the field as it found it |
| derived instance `config.json`, `SerialConsole` | writer | `internal/appliance/instance/prepare.go` `deriveConfigJSON` | patches `KernelExtraArgs` today | changed: sets `SerialConsole` when the model states a console |
| derived instance `config.json`, `SerialConsole` | writer | `internal/appliance/instance/kernelpkg.go` `addLinuxNotice`, on the output of `deriveConfigJSON` | decodes into a map of raw values, sets `PackageConfig`, encodes the whole map | preserved: the `SerialConsole` set before it survives, because the map keeps every key |
| derived instance `config.json`, `SerialConsole` | writer | `internal/appliance/build_update.go` `writeGokUpdate` | decodes into a map of raw values, sets `Update` and, with image signing keys, a file of `PackageConfig`, writes the whole map back | preserved: the `SerialConsole` already in the file survives |
| derived instance `config.json`, `SerialConsole` | reader | the vendored packer: `write.go` `writeCmdline` and `writeConfig`, `packerwrite.go`, `gok/vmrun.go` | read the instance config | preserved: they read the field as they read the checked-in value |
| appliance config JSON, `image.model` | reader | `internal/appliance/kernelargs.go` `resolveBuildParentDir` | builds the derived instance options from the config | changed: passes the model's serial console to `instance.Options` |
| appliance config JSON, `image.model` | reader | `cmd_iso.go` `writeGrubConfig` through `isoKernelConsoleArgs`, and `runIso` on the `--check` path | today both read `cfg.Image.Arch` only | changed: the console comes from the model when it states one; `--check <name>` validates the config and resolves the model and profile as the build does (AC-15) |
| appliance config JSON, `image.model` | writer | `internal/appliance/cmd_init.go` `runInit` (`spec-onie-1-model-in-appliance-config.md`) | writes the field this spec reads | preserved here: that spec's census holds the writers |
| runtime kernel fragment `kernel.config` | writer | `deploy/kernel/runtime/kernel.config`, written by hand | sets the two 8250 symbols and neither PL011 symbol | changed: gains `CONFIG_SERIAL_AMBA_PL011=y` and `CONFIG_SERIAL_AMBA_PL011_CONSOLE=y`; the grammar is unchanged |
| runtime kernel fragment `kernel.config` | reader | the kernel build: `internal/appliance/kernelbuilder` `RunWorker`, over the fragments `resolveKernelProfile` answers | merges the fragments onto the `defconfig` of the architecture | preserved: the emitted configuration does not change. On arm64 `defconfig` already sets both symbols; on amd64 neither can be set (A-10), so an amd64 kernel does not change |
| runtime kernel fragment `kernel.config` | reader | `internal/appliance/cache.go` `kernelCacheVariantFor`; the `hashFiles` keys of `.github/workflows/qemu-nightly.yml` and `.github/workflows/evidence-nightly.yml` | hash the file's bytes into a cache key, and read no symbol | preserved, and the key moves on both architectures: one rebuild each, amd64 included, though its kernel is configured as before (Implementation Steps, phase 2) |
| runtime kernel fragment `kernel.config` | reader | `internal/appliance/kernelreg.go` `readKernelProfileBase`, `readKernelProfileIncludes` | read the `# ze-base:` and `# ze-include:` lines, and no symbol | preserved: the two lines are symbols |
| runtime kernel fragment `kernel.config` | reader | `internal/appliance/kernelreg.go` `RuntimeKernelOptions` (`spec-onie-1-runtime-fragment-reader.md`), for `internal/le/rfc/check_evidence.go` and for `TestShippedKernelsBuildTheSerialConsoleIn` | answers the last value of each symbol | preserved: the function is unchanged and answers two more symbols, which the new test asserts and no RFC evidence row names |
| runtime kernel fragment `kernel.config` | reader | `internal/le/doc/check/retired_selector.go` `sweepRetiredSelectors` | reads tracked files for retired selector words, and excuses named comment lines of this file | preserved: the two lines hold none of those words |
| runtime kernel fragment `kernel.config` | reader | tests with symbol tables of their own: `internal/test/kernelfeature/kernelfeature_test.go`, `internal/component/ike/dataplane/xfrm_kernelsym_linux_test.go`, `internal/appliance/kernelreq_test.go`, `internal/test/fixture/install_fixture.go` | look for the symbols of their table | preserved: no table names a PL011 symbol |

### Integration Points
- `instance.Options` and `deriveConfigJSON` - gain the console.
- `isoKernelConsoleArgs` and `writeGrubConfig` - the installer console.
- `resolveISOInput` - its validation, model and profile step is called by `iso --check <name>`; it hands the repair lines to `verifyKernelArch` and `readRequiredImageChecksum`.
- `verifyKernelArch` - called by `iso --check <name>` too, on the kernel the check found.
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
| A-10 | `CONFIG_SERIAL_AMBA_PL011` and `CONFIG_SERIAL_AMBA_PL011_CONSOLE` cannot be set on amd64: they depend on `ARM_AMBA`, which nothing an x86 configuration can set selects. So the two lines `kernel.config` gains change no amd64 kernel, and a `.require` row for either would refuse every amd64 build | The Kconfig files of Linux v7.3, read on 2026-12-22 (`gokrazy-build-pins.md`, "Facts", the `ARM_AMBA` row). The installer's `kernel.config` already states both for both architectures and names neither in a manifest | The amd64 runtime kernel gains the PL011 driver, which no amd64 console uses, and each manifest could assert the two symbols | Reading the Kconfig files, done. The `config` the amd64 rebuild of phase 2 leaves in the kernel cache is still read for the two symbols, as the check of the built kernel | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-9 | The serial login gate lands on a console the box does not have | No login prompt on the box's serial port | The gate follows the console the model states (the three `gokrazy-build-pins.md` rows); a model states a console only from a value read for its box, and a model that states none keeps today's |
| R-10 | `iso --check <name>` and `iso <name>` drift apart again | The check says ready for a config or a kernel the build refuses | The check calls the build's validation, model and profile step and its `verifyKernelArch`, never a copy (Critical Review, "Correctness"). Only the build looks at the image (Known Limitations) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An image or installer builds with the wrong console; a box installs and is unreachable on its console. No running device is affected |
| How is it reverted? | A single commit revert |
| Who else touches this path? | `spec-appliance-uboot-boot-and-install` plans edits of `internal/appliance/instance` and a `ze appliance usb` beside `iso`; `spec-install-9-cloud-init`, `spec-doctor-coverage-5-appliance` and `spec-appliance-perm-filesystem-check` plan edits of `internal/appliance`; the deployment proof and `le build gokrazy` call `instance.Prepare` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze-host appliance iso` for a model that lists legacy BIOS alone | → | the firmware-mode refusal | `test/appliance/appliance-model-iso-needs-uefi.ci` |
| `ze-host appliance build` for a model with a console | → | `resolveBuildParentDir` into `deriveConfigJSON` | `TestBuildRendersModelConsole` |
| `ze-host appliance iso --check <name>` | → | the build's validation, model and profile step | `TestISOCheckFollowsTheModel`, `TestISOCheckAnswersAsTheBuild` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-7 | `build` of an appliance whose model states a console other than the default | The derived instance config the build hands the packer sets `SerialConsole` to the model's console. The packer's `writeCmdline` writes that value into the image's `/cmdline.txt` as `console=<value>`, after `console=tty1` (`gokrazy-build-pins.md`, "Facts", the `writeCmdline` row): that step is the packer's, recorded as that fact, and no test of this spec re-proves it | The default console survives for `generic` and for a model that states no console, because that is today's behaviour and the model gives nothing to replace it with |
| AC-8 | `iso` of an appliance with a model | The installer's kernel command line holds `console=<the model's console>` and then `console=tty0`, and no other `console=` argument. The ISO holds the installer kernel of the profile the model states, when neither `--kernel` nor `image.kernel-profile` names another | The screen console `tty0` survives beside the model's, because a model states the serial console only. The per-architecture console survives for `generic` and for a model that states no console, which still supplies its installer kernel profile |
| AC-12 | `iso` of an appliance whose model lists firmware modes without UEFI: legacy BIOS alone, `u-boot` alone (an `arm64` model), or both | The command refuses on stderr with exit code 1, before it looks for an image, and writes no ISO. The refusal is an operator error that names the model and the modes it lists, says the ISO boots under UEFI only, and says that, when the box's firmware does start a UEFI program, the edit is to add `uefi` to the `firmware` key of the model's file, named by its path (`deploy/appliance/models/<model>.model`). Its last line is `fix: ./bin/ze-host appliance model show <model>`, which prints the modes the model states. It names no `ze appliance usb` while that command does not exist (`spec-appliance-uboot-boot-and-install.md` plans it and owns the change of this text) | A model that lists UEFI, alone or beside another mode, a model that states no firmware mode, and `generic` build an ISO as today. Every shipped model lists UEFI (`spec-onie-1-shipped-models.md`), so the refusal is proven on models the tests write. A built ISO is not a claim that the unit starts it |
| AC-15 | `iso --check lab` for an appliance whose model does not list UEFI, for one whose model states an installer profile, and for one whose config `Validate` refuses (an unknown model, an architecture that contradicts the model, or any other invalid field such as a bad `ssh.port`); both commands for a config file that is read and does not decode, and for a model file or model directory that is malformed, unreadable or absent; `iso --check lab` with no installer kernel, and with one of the other architecture; `iso lab` with its per-profile kernel missing, with a `--kernel` path that does not exist, with a kernel of the other architecture, with an image that has no `.sha256` beside it, and with a GRUB or xorriso run that fails or runs out of its limit | The check reports the firmware refusal of AC-12, and checks the model's installer kernel through the per-profile path the build uses. For the refused config it exits non-zero before it checks any prerequisite, names the config file and the field, as `iso lab` does for the same file, and gives as its fix the edit of that field in that file. For a field that is not about a model, the refusal holds the text of `Validate` whole and its last line is `fix: edit <field> in <config file>` (`fix: edit ssh.port in <config file>`), on both commands. For a contradicted architecture it is the refusal of AC-4 of `spec-onie-1-model-in-appliance-config.md`. For an unknown model it is the refusal of AC-3 of `spec-onie-1-model-in-appliance-config.md`, whose last line is `./bin/ze-host appliance model list`. None of these names `iso --check <name>`, the repair `runIso` gives a failed `iso lab`, because that is the command that refused. Three more cases are refused by the same step: the model file `image.model` names is malformed, the model directory exists and cannot be read, and the model directory is absent. `spec-onie-1-model-in-appliance-config.md` defines them (its AC-31, AC-32 and AC-16), with the text, the fix and the one function that builds the error ("Who builds a model refusal"); this spec adds no text to any. The last line for the absent directory is the operator's own command, to run again from the Ze source tree, so it is `fix: ./bin/ze-host appliance --dir <base> iso --check lab` for the check and `fix: ./bin/ze-host appliance --dir <base> iso lab` for the build. A malformed file of another model is reported and stops neither command (its AC-33). A config file that is read and does not decode (text that is not valid JSON, a value of the wrong type, an unknown key) is refused by the same step on both commands. The refusal names the config file, holds the decoder's error whole, gives the byte offset when that error is a syntax error that holds one, says that nothing is checked or built from the file until it is corrected, and ends `fix: correct the JSON in <config file>`. It names neither `iso --check` nor `list`. A config file that is missing or cannot be read keeps the repairs of today. For every refusal of the validation, model and profile step (these three, a config file that does not decode, an unknown model, a contradicted architecture, an invalid field, and AC-12), `iso --check lab` and `iso lab` give the same answer: the same bytes on stderr, except where a refusal repeats the operator's own command, which is the last line for the absent directory and no other line; nothing on stdout, exit code 1, no prerequisite report and no ISO. Each repair line this spec changes names the appliance it repairs. On a named check, a missing installer kernel names `./bin/ze-host appliance --dir <base> kernel lab`, which builds the profile `lab` resolves (AC-13 of the config spec). Four refusals of `iso lab` after that step are operator errors, each with its own last line. The per-profile kernel is missing: `fix: ./bin/ze-host appliance --dir <base> kernel --profile <profile> lab`, and the text above it names `--kernel` as the other way. The `--kernel` path does not exist: `fix: ./bin/ze-host appliance --dir <base> kernel lab`, and the text above it says to leave `--kernel` out or to give a path that exists. `verifyKernelArch` refuses the kernel, as one of the other architecture or one it cannot identify: the fix names no `--arch` and depends on where the kernel came from. From `--kernel`, it is `fix: ./bin/ze-host appliance --dir <base> kernel lab`, and the text above it says to leave `--kernel` out. From the installer kernel cache, it is `fix: rm <cache file> && ./bin/ze-host appliance --dir <base> kernel lab`, and the text above it says that `kernel` returns a cached kernel without looking at it, so the file goes first. From `build/kernel/Image`, which is used only when the cache holds none, it is `fix: ./bin/ze-host appliance --dir <base> kernel lab`. The image has no `.sha256` sidecar beside it: `fix: ./bin/ze-host appliance --dir <base> build lab`, and when the image came from `--image` the text above it says to leave it out. `iso --check lab` gives the kernel it finds the same architecture test: for a kernel the build refuses, the kernel line of its report reads `kernel:   not usable`, with the cause and the command the build gives as its fix for that kernel, and the check exits 1. The check looks at no image, so `iso lab` can still refuse for a missing image or sidecar after a ready answer (Known Limitations). A GRUB or xorriso run that fails or runs out of its limit names `./bin/ze-host appliance --dir <base> iso --keep-staging` followed by the run's arguments, each quoted for a shell, before the tool's command line, or, when the run had `--keep-staging`, says that the staging directory in that command line was kept and the command can be run by hand. That command line is the last line of the tool's own error, and the line directly below it is `fix: ./bin/ze-host appliance --dir <base> iso --check lab`, which `runIso` adds | Every line of the `iso` path keeps the host driver spelling it prints today from `kernelbuilder.HostDriver`, and the lines this spec does not change survive as they are: the usage text and its examples, the name and list repairs of `runIso`, its build-failure repair `iso --check <name>` for a failure after the validation, model and profile step that is not one of the four above, a tool failure included (an invalid field and a config file that does not decode no longer get it, on either command), and the unnamed check's `./bin/ze-host appliance kernel` and `./bin/ze-host appliance initrd`, which have no appliance to name. Every refusal keeps its problem text and its cause, and a tool failure keeps the tool's command line as the last line of the tool's own error, because the operator runs that command by hand. A check for an appliance with no model and a valid config reports what it reports today, except that its kernel is looked up on the build's path and a kernel the build refuses is reported as not usable. One more survivor is given up on purpose: an appliance with no model whose config holds an invalid field passes the check today and is refused after this work, because the build already refuses it and the check must not say ready for a config that cannot build |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 4 | Builds an image for a box whose model states a console | `build` -> `resolveBuildParentDir` -> the derived instance config's `SerialConsole`, which the packer writes as the image's `console=` argument (`gokrazy-build-pins.md`, "Facts") | `TestBuildRendersModelConsole` |
| 5 | Asks whether an ISO can be built for an appliance | `iso --check lab` -> the build's validation, model and profile step -> the prerequisite report | `TestISOCheckFollowsTheModel` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestShippedKernelsBuildTheSerialConsoleIn` | `internal/appliance/kernelreg_test.go` | `LINUX-SERIAL-CONSOLE-x-6`, tagged positive: over the checkout, the last value of `CONFIG_SERIAL_8250`, `CONFIG_SERIAL_8250_CONSOLE` and, for the `ttyAMA` console of arm64 models, `CONFIG_SERIAL_AMBA_PL011` and `CONFIG_SERIAL_AMBA_PL011_CONSOLE`, is built in (`=y`) in every kernel Ze ships. `RuntimeKernelOptions` answers the values, given the fragment list of `RuntimeKernelLayers` for the runtime kernel, and the `Fragments` of `resolveKernelProfile` for every installer profile `registeredKernelProfiles` finds in `deploy/kernel/installer/`. One fragment set serves both architectures, so the test asks for all four in each. Red before `deploy/kernel/runtime/kernel.config` states the two PL011 symbols, naming both and the runtime kernel. The test names no profile | |
| `TestDeriveConfigSetsSerialConsole` | `internal/appliance/instance/prepare_test.go` | The console reaches `SerialConsole` and every other key keeps its value; as the control, an empty console leaves `SerialConsole` as the source has it, and adds no key to a source that has none | |
| `TestBuildRendersModelConsole` | `internal/appliance/kernelargs_test.go` | AC-7: for a model that states `ttyS1,9600`, `SerialConsole` in the `config.json` of the prepared parent is `ttyS1,9600` and `KernelExtraArgs` is what the same config gives with no model. As the controls, a model that states no console, and `generic`, leave `SerialConsole` as the checked-in config has it. The value differs from the checked-in `ttyS0,115200`, so the test is red while the model is not read | |
| `TestISOConsoleFollowsModel` | `internal/appliance/cmd_iso_test.go` | AC-8, both halves, read from the staged ISO of a build with stand-in GRUB and xorriso builders. The console: for a model that states `ttyS1,9600`, the `linux` line of `grub.cfg` holds `console=ttyS1,9600 console=tty0` and no other `console=`; for a model that states none, and for `generic`, it holds the per-architecture pair of today, on amd64 and on arm64. The kernel: the test's cache holds one installer kernel per profile, each with bytes of its own, and the staged `boot/kernel` is the one of the profile the model states, also for the model that states no console; the control, an appliance with no model, stages the kernel of the default profile. The kernel half is already green once the accessor of `spec-onie-1-model-in-appliance-config.md` is in `resolveISOInput`; it is asserted here because AC-8 claims it of the ISO | |
| `TestISORefusesAModelWithoutUEFI` | `internal/appliance/cmd_iso_test.go` | AC-12, through `runIso`: a model that lists `bios` alone, an `arm64` model that lists `u-boot` alone, and an `arm64` model that lists `bios` and `u-boot` are each refused with exit code 1 and nothing on stdout; stderr names the model, each mode it lists, UEFI, the path of the model's file and its `firmware` key, its last line is `fix: ./bin/ze-host appliance model show <model>`, and it holds no `appliance usb`; the ISO builder is never called and no ISO is left. As the clean controls, the same run for a model that lists `uefi`, an `arm64` one that lists `uefi` and `u-boot`, one that states no firmware mode, and an appliance with no model each builds its ISO and exits 0 | |
| `TestISOCheckAnswersAsTheBuild` | `internal/appliance/cmd_iso_test.go` | AC-15: for each case, `iso --check lab` and `iso lab` run through `runIso` give the same bytes on stderr, nothing on stdout and exit code 1. In one more case, the model directory absent, every line but the last is the same, and the two last lines are `fix: ./bin/ze-host appliance --dir <base> iso --check lab` and `fix: ./bin/ze-host appliance --dir <base> iso lab`, each pinned as a literal around the test's base directory. The cases of equal bytes: the appliance's own model file malformed (an unknown key); the model directory's path held by a regular file, so that it exists and cannot be read as a directory, also for a test run as root; an unknown model; an `image.arch` that contradicts the model; an invalid `ssh.port`, whose last line is `fix: edit ssh.port in <config file>`; a model that lists `bios` alone; a config file with a syntax error, whose stderr names the file and the decoder's byte offset, and one with an unknown key, whose stderr names the file and the key and gives no offset, each with the last line `fix: correct the JSON in <config file>` and with neither `iso --check` nor `list` anywhere (red before: `iso lab` ends with `iso --check lab`, and `iso --check lab` ends with `list`). A missing config file keeps its `list` repair on the check, which `TestISOCheckMissingConfigPreservesCauseAndRepair` holds. For the malformed model file and the unreadable directory, stderr also names that file or directory and is the text `spec-onie-1-model-in-appliance-config.md` defines, so two equal wrong answers do not pass. As the clean control, the same appliance with the fault repaired and every prerequisite present: `iso --check lab` prints the prerequisite report and `iso lab` builds, both exit 0 with none of the refusals; with a malformed file of another model beside it, both still do, and both name that file on stderr (AC-33 of the config spec). Red before, for every case but the two config files that do not decode: the check validates nothing and prints its report | |
| `TestValidateRefusalsCarryTheirField` | `internal/appliance/config_test.go` | AC-15: for one invalid value of each field `Validate` checks today, the error holds the field's JSON path (`ssh.port`, `image.arch` with no model), and its text is the text of today, pinned as a literal | |
| `TestModelRefusalsOfEachCommand` (from `spec-onie-1-model-in-appliance-config.md`) | `internal/appliance/config_test.go` | AC-15: its `iso` literal for an `ssh.port` out of range changes to the refusal that ends `fix: edit ssh.port in <config file>`. Its literals for `init`, `build` and `kernel`, and every model case, stay as they are | |
| `TestUnsupportedArchRefusedBeforeAnyHost` (existing) | `internal/appliance/unsupported_arch_test.go` | AC-15: its `buildISO` case, an unsupported `image.arch` with no model, now ends `fix: edit image.arch in <config file>`, with the `"image": {"arch": "<host>"}` line still in the text above. Its other cases stay as they are | |
| `TestISOCheckFollowsTheModel` | `internal/appliance/cmd_iso_test.go` | AC-15, the check: the firmware refusal, the per-profile kernel path, a no-model appliance with an invalid field refused before any prerequisite is checked, with the file, the field and the edit named and no `iso --check` repair, a no-model appliance with a valid config reported as today but for its kernel path. With the installer kernel missing, the kernel line of a named check reads `kernel:   missing` and names `./bin/ze-host appliance --dir <base> kernel <name>` (red before: `run ./bin/ze-host appliance kernel`, with no base directory and no name). With a kernel of the other architecture, the kernel line of a named check reads `kernel:   not usable` and the check exits 1 (red before: the kernel is reported ready): given with `--kernel`, the line names the same command; found in the cache entry of the profile `<name>` resolves, it names `rm <cache file> && ./bin/ze-host appliance --dir <base> kernel <name>`; as the control, a kernel of the appliance's architecture is reported ready and the check exits 0. `iso <name>` with its per-profile kernel missing has the last line `fix: ./bin/ze-host appliance --dir <base> kernel --profile <profile> <name>` (red before: `fix: ./bin/ze-host appliance --dir <base> iso --check <name>`) | |
| `TestISORepairsNameTheHostDriver` | `internal/appliance/cmd_iso_test.go` | AC-15, the other lines this spec changes, each through `runIso` with its output captured and the base directory of the test's appliance. It asserts only what the tree does not already assert: the `./bin/ze-host appliance` spelling of the name, list and check repairs is `iso_diagnostics_test.go`'s (`TestISOCheckNameRefusalsGiveHostDriverRepair`, `TestISOCheckMissingConfigPreservesCauseAndRepair`, `TestISOInvalidNameRepairRetainsSelectedDirectory`, `TestISOBuildFailureGivesSelectedPrerequisiteCheck`), and every line already prints the constant. The first three cases pin the last line of stderr as a literal around the test's base directory, and each is red before because that line is `fix: ./bin/ze-host appliance --dir <base> iso --check lab`. Cases: `--kernel` naming a path that does not exist ends `fix: ./bin/ze-host appliance --dir <base> kernel lab` and says to leave `--kernel` out or to give a path that exists; an arm64 kernel for an amd64 appliance and an x86 kernel for an arm64 one, each given with `--kernel`, end `fix: ./bin/ze-host appliance --dir <base> kernel lab` and say to leave `--kernel` out, with no `--arch` anywhere; an image with no sidecar ends `fix: ./bin/ze-host appliance --dir <base> build lab`, and with `--image` given says to leave it out; a GRUB builder that exits 3 and one that runs past a 300 ms limit, as `TestISOToolFailureNamesTheTool` stages them, each in a run with `--initrd <path> lab`, name `./bin/ze-host appliance --dir <base> iso --keep-staging --initrd <path> lab`, each argument quoted as `shellArg` quotes it, and keep the tool's command line as the last line of the tool's own error, so that stderr ends with that command line and then `fix: ./bin/ze-host appliance --dir <base> iso --check lab` (red before: `Run ./bin/ze-host appliance iso again with --keep-staging`, with no arguments); the same failure in a run that had `--keep-staging` says the staging directory was kept and names no rerun (red before: the same rerun sentence). A kernel of the other architecture in the cache entry of the profile `lab` resolves, with no `--kernel`, ends `fix: rm <cache file> && ./bin/ze-host appliance --dir <base> kernel lab`, the file quoted as `shellArg` quotes it (red before, as the first three). The test then proves that repair on an appliance of the host's own architecture, the one a kernel build here accepts, with a stand-in for the kernel build that writes a kernel of that architecture: with the entry left in place, `kernel lab` starts no build and the check still says `not usable`; with the file removed, `kernel lab` builds and the check says `ready`. As the clean controls, "leave it out" is absent when the flag was not given: in that cache entry case, and for an image with no sidecar and no `--image`, which ends in the same `build lab`. `TestIsoRejectsKernelArchMismatch`, `TestIsoMissingChecksumPolicy` and `TestISOToolFailureNamesTheTool` stay as they are | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | The console's numeric parts are bounded by the rule of `spec-onie-1-hardware-model.md` (AC-24), the highest port number of `ttyS` and of `ttyAMA` included, and that spec owns their boundary tests | N/A | N/A | N/A |

### Functional Tests

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `appliance-model-iso-needs-uefi` | `test/appliance/appliance-model-iso-needs-uefi.ci` | An ISO for a model that lists legacy BIOS alone, and one for an `arm64` model that lists `u-boot` alone, are each refused with exit code 1, stderr naming the model, its modes and UEFI. The test writes the models into its scratch model directory: no shipped model lacks UEFI (AC-12). As the control, `iso` of an appliance whose model lists `uefi`, in the same directory and with no image built, is refused for the missing image and says nothing of firmware, so the refusal comes from the modes. Drafted in `test/draft/appliance/` and promoted once seen red | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol and no peer.

## Files to Modify
- `internal/appliance/kernelargs.go` - the console passed to the derived instance
- `internal/appliance/instance/prepare.go` - `Options` gains the console; the patch sets `SerialConsole`
- `internal/appliance/config.go` - each refusal of `Validate` that is not a model failure is returned as an unexported field error, which holds the JSON path of the field and the error of today. Its text is the text of today, so `init`, `build` and `kernel` print what they print now. `LoadConfig` returns a file it reads and cannot decode as an unexported decode error, which holds the path and the decoder's error, with the text of today
- `internal/appliance/cmd_iso.go` - the validation, model and profile step turns a decode error into the operator error of AC-15, whose fix is `correct the JSON in <config file>`. It prints an offset for a syntax error only: an unknown key and a file that ends too early give none, and the offset of a value of the wrong type counts from the start of the JSON value and not of the file. The four refusals of AC-15 after that step are returned as operator errors with their own fix, because `runIso` puts `iso --check <name>` after any plain error, as it does today after the repair each of the four holds in its text. The named check calls `verifyKernelArch` on the kernel it found, where today it looks only for the file. The step turns a field error into an operator error: the problem names the config file and the field, the reason says that nothing is checked or built from the config until the field is valid, the cause is the error of `Validate` whole, and the fix is `edit <field> in <config file>`. The field is read from the error's own value and never parsed out of its text; the installer console from the model; the UEFI refusal; `--check <name>` validates the config and resolves the model and profile through `resolveISOInput`'s step; the repair lines of AC-15: the named check's kernel line as `./bin/ze-host appliance --dir <base> kernel <name>`; the per-profile kernel refusal with `--dir <base>` and the name; the missing kernel file refusal naming `./bin/ze-host appliance --dir <base> kernel <name>`; every refusal of `verifyKernelArch` as `./bin/ze-host appliance --dir <base> kernel <name>`, with `rm <cache file> &&` in front when `resolveISOInput` or the named check took the kernel from the cache; the sidecar refusal of `readRequiredImageChecksum` as `./bin/ze-host appliance --dir <base> build <name>`; the two messages of `isoToolFailed` as the rerun line, or the kept staging directory. `verifyKernelArch` and `readRequiredImageChecksum` take their repair from `resolveISOInput`, and `isoBuilderCall` gains the rerun line, which `buildISO` writes from the base directory, the name and the arguments `runIso` was given (`--reformat` among them), carried in `isoOptions`. Each `ze-host` command is built from `kernelbuilder.HostDriver`
- `deploy/kernel/runtime/kernel.config` - `CONFIG_SERIAL_AMBA_PL011=y` and `CONFIG_SERIAL_AMBA_PL011_CONSOLE=y` beside the two 8250 lines. No arm64 kernel changes, because `defconfig` sets both there, and no amd64 kernel changes, because neither symbol can be set there (A-10). `kernel.require` and `runtime.require` name neither, because each manifest applies to both architectures and an amd64 build would be refused
- `standards/linux/short/linux-serial-console.md` - when `TestShippedKernelsBuildTheSerialConsoleIn` lands with its tag, row x-6 trades its `{gap}`, which credits the test to `spec-onie-1-hardware-model.md`, for `{single-polarity: positive; ...}` with the reason its "Design documents" row gives; the summary's "Enrolment reason", which calls each row a gap, is brought up to date with it
- `docs/architecture/appliance/builder.md`, "Kernel command line" - four fields reach the command line, the fourth being `image.model` through the console its model states ("Documents departed from", item 1)
- `docs/architecture/appliance/build-artifacts.md` - the `--check` decision: the check also decodes and validates the named config, resolves its model and profile, and tests the architecture of the kernel it finds, as the build does; it looks at no image and no `.sha256` sidecar, so the build can still refuse for either after a ready answer; in "The runtime kernel the appliance image boots", the refusal of `image.arch` by `ze appliance iso` for a config with no model ends with the edit of the field in the config file, where the other three commands end with the `"image": {"arch": "<host>"}` line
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
UEFI only. `iso --check <name>` validates the config, follows the model and
tests the kernel's architecture as the build does, and looks at no image. The
repair lines of the `iso` path name the command or the edit that fixes the
named appliance.

### Before and after

1. An image for a box whose model states a console, as the two switch models do. Before: every image has `ttyS0,115200`. After: the image and the installer take the model's console; a model that states none keeps today's.
2. An ISO for a model that lists legacy BIOS alone. After: `ze-host appliance iso` refuses with exit code 1, says the ISO boots under UEFI only, names the model's file and its `firmware` key as the edit for a box that does start a UEFI program, and ends with `fix: ./bin/ze-host appliance model show <model>`. The same holds for a model that lists `u-boot` alone. No shipped model is refused.
3. `iso --check lab`. After: the check refuses the config, the model and the kernel that the build would refuse. It does not look at the image, so a missing image, or one with no `.sha256` beside it, is still refused by `iso lab` alone. An appliance with no model whose config holds an invalid field is refused with the file, the field and the edit, where today the check can say ready for a config `iso lab` then refuses. A config file that does not decode is refused with the file and the decoder's error, and ends `fix: correct the JSON in <config file>`, where today the check ends with the `list` command. The installer kernel is looked up on the build's per-profile path, and one of the other architecture reads `kernel:   not usable` with exit code 1, where today it reads ready. A missing installer kernel reads `kernel:   missing` with the repair `./bin/ze-host appliance --dir <base> kernel lab`, which builds the profile `lab` resolves, where today the line names `./bin/ze-host appliance kernel`, which builds the default profile.
4. The rest of the `iso` path. Before: `iso lab` with an arm64 kernel for an amd64 appliance ends `rebuild with: ./bin/ze-host appliance kernel --target installer --arch amd64`, which builds the `qemu` profile; an image with no sidecar says ``run `./bin/ze-host appliance build <name>` ``; a failed xorriso says `Run ./bin/ze-host appliance iso again with --keep-staging`. Under each, the last line is `fix: ./bin/ze-host appliance --dir <base> iso --check lab`, and that check looks at neither the kernel's architecture nor the image. After, four refusals end with their own fix:
   - No kernel for the profile: `fix: ./bin/ze-host appliance --dir <base> kernel --profile <profile> lab`.
   - A `--kernel` path that does not exist: `fix: ./bin/ze-host appliance --dir <base> kernel lab`.
   - A kernel of the other architecture: the same `kernel lab` when the operator gave it with `--kernel`, and `fix: rm <cache file> && ./bin/ze-host appliance --dir <base> kernel lab` when it came from the cache, because `kernel` returns a cached kernel without looking at it.
   - An image with no sidecar: `fix: ./bin/ze-host appliance --dir <base> build lab`.

   A failed xorriso names `./bin/ze-host appliance --dir <base> iso --keep-staging lab` with the run's other arguments, then xorriso's own command line, and directly below it `fix: ./bin/ze-host appliance --dir <base> iso --check lab`, as today.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Edit `SerialConsole` in the checked-in `deploy/appliance/ze/config.json` per build | The page forbids it (`vpp-host-tuning.md`), and concurrent builds share the file |
| Pass the console as a kernel argument from `kernelargs.go` | The packer already writes `console=<SerialConsole>`; a second `console=` argument would change which console `/dev/console` gets |
| `dell-s4048-on` lists legacy BIOS only, and `iso` refuses an appliance of that model | The refusal would rest on an absence nobody read ("What a model's firmware modes mean") |
| Two model fields: the mode the box's ONIE boots from disk in, and the modes its firmware can start | No code reads the first. The ONIE installer reads the booted mode on the switch itself (`spec-onie-3-installer.md`, Transformation Path step 3) |
| No firmware field and no ISO refusal (AC-12 dropped) | A box whose firmware starts no UEFI program would get an ISO that cannot start on it, and the operator would learn it at the box |

### Documents departed from

1. `docs/architecture/appliance/builder.md`, "Kernel command line". Before: "`image.hugepages`, `image.isolated-cpus` and `image.crash-dump` are the three appliance-config fields that reach the built image's `/cmdline.txt`." After: four fields reach it. The fourth is `image.model`, through the serial console its model states. The first three are rendered by `kernelargs.go` as kernel arguments, and the console is written by the packer from the derived instance config's `SerialConsole`. An appliance with no model, or with a model that states no console, keeps the command line it has today. What an operator sees: the `console=` argument of an image built for a model that states a console names that console.

2. `docs/architecture/appliance-serial-login.md`, opening paragraph. Before: "The gokrazy serial console (115200 baud on ttyS0) is the emergency access path." After: the serial console is the emergency access path, on the device and at the speed the appliance's model states, which is ttyS0 at 115200 for `generic`, for a model that states no console, and for every appliance built before this work. What an operator sees: nothing changes unless they name a model whose console differs; then the login gate appears on that model's console instead of on a port the box may not have. The gate follows the console with no change to the runtime (the three `gokrazy-build-pins.md` rows cited in "Design documents").

### What a model's firmware modes mean

A model lists firmware modes: legacy BIOS, UEFI, U-Boot or any combination. The list means the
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
   - Files: `kernelargs.go`, `instance/prepare.go`, `cmd_iso.go`, `builder.md`, `appliance-serial-login.md`, `vpp-host-tuning.md`, `deploy/kernel/runtime/kernel.config`, `standards/linux/short/linux-serial-console.md`
   - Verify: the tests pass. The two lines in `kernel.config` change the runtime kernel's cache key, so they owe the same rebuild per architecture as the fragment change of `spec-onie-1-shipped-models.md` (its phase 2); one rebuild serves both when they land together. The `config` the amd64 rebuild emits is read for the two PL011 symbols and must set neither, the check of A-10 on the built kernel. `TestShippedKernelsBuildTheSerialConsoleIn` adds the tag `RFC requirement: LINUX-SERIAL-CONSOLE-x-6`, so the same change owes, from the main thread, `./le rfc discriminate stem linux-serial-console`, then `./le rfc record` for the tag (a fragment set with `CONFIG_SERIAL_8250_CONSOLE=m`), then `./le rfc check`, which must accept x-6 `{single-polarity: positive}`
3. **Phase: The ISO** -- the UEFI refusal, `--check <name>` on the build's step, the repair lines
   - Tests: `appliance-model-iso-needs-uefi.ci`, `TestISORefusesAModelWithoutUEFI`, `TestISOCheckFollowsTheModel`, `TestISOCheckAnswersAsTheBuild`, `TestISORepairsNameTheHostDriver`, `TestValidateRefusalsCarryTheirField`, and the `iso` literals of `TestModelRefusalsOfEachCommand` and `TestUnsupportedArchRefusedBeforeAnyHost`
   - Files: `config.go`, `cmd_iso.go`, `build-artifacts.md`, `iso-installer.md`
   - Verify: the tests pass; each red-before assertion of the two tests fails first on today's text

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | The user stories have a working path |
| Correctness | `iso --check <name>` and `iso <name>` refuse the same configs and the same kernels; a model with no console changes no command line |
| Naming | `SerialConsole` is the packer's own key |
| Data flow | The console reaches the image only through `instance.Options` and `deriveConfigJSON`; the check calls the build's step and holds no copy of it |
| Operator errors and doctor codes | Each repair that runs `ze-host` is built from `kernelbuilder.HostDriver` and names the appliance's base directory and name where it has one; a repair that edits a file names the file |
| Rule: no layering | `iso --check` drops its own kernel lookup (`defaultISOKernelPath` on the named path) for the build's per-profile path |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The model's console in the image | `TestBuildRendersModelConsole` passes |
| The model's console and kernel in the ISO | `TestISOConsoleFollowsModel` passes |
| The UEFI refusal | `TestISORefusesAModelWithoutUEFI` passes, and `./le test functional appliance` runs `appliance-model-iso-needs-uefi` |
| `iso --check` on the build's step | `TestISOCheckFollowsTheModel` and `TestISOCheckAnswersAsTheBuild` pass |
| Row x-6 | `./le rfc check` accepts it `{single-polarity: positive}` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | The console reaches the packer and GRUB only after the model file's console rule accepted it |
| Shell quoting | Each argument of the rerun line, each base directory, and the cache file of the `rm` repair are quoted with `shellArg` |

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
- A `ttyAMA` console may not run at the speed the model states. On a PL011 port whose vendor data sets `fixed_options`, the driver ignores the stated speed and the hardware keeps the one its firmware set (`gokrazy-build-pins.md`, "Facts", the two PL011 rows cited in "Design documents"). The builder cannot see which kind of port a box has, so it writes the stated value either way.
- `iso --check <name>` looks at no image. Its ready answer covers the config, the model, the installer kernel and its architecture, the initrd and the tools. A missing image, or an image with no `.sha256` sidecar beside it, is refused by `iso <name>` alone, and the sidecar refusal ends with its own `build <name>` repair (AC-15). A check of the image would add a prerequisite and files the check does not read today. The `--check` sentence this spec updates in `build-artifacts.md` states the same limit.
- `kernel <name>` still returns an installer kernel cache entry without looking at it, and prints no warning for one of the other architecture. `iso` and `iso --check` refuse such an entry, and their repair removes the file first (AC-15). On a host of another architecture than the appliance's, `kernel <name>` then refuses, because Ze builds every kernel on a host of its own architecture, and its refusal names the host to build on.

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
