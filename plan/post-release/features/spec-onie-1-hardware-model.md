# Spec: onie-1 -- the hardware model file and its registry

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | Naming a hardware model is added platform support for the builder; today's images build and boot without it. |
| RFC gaps | - |
| Depends | - |
| Phase | 2/2 |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-12-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent: `spec-onie-0-umbrella.md` (owner decisions D-1 to D-16 and the research; D-1, D-2 and D-13 bind this spec).

The hardware model work is cut into five specs, one subject each:

| Spec | Subject | Depends |
|------|---------|---------|
| `spec-onie-1-hardware-model.md` (this spec) | The model file, its strict decoder, the registry that scans `deploy/appliance/models/`, `model list` and `model show`, the doctor check of malformed files, and the console value rule | - |
| `spec-onie-1-model-in-appliance-config.md` | `image.model` in the appliance config: `init --model`, the `--batch` refusal, the `appliance init` flag declarations, the `Validate` refusals, the model-aware installer kernel profile, the `appliance show` line | this spec |
| `spec-onie-1-runtime-fragment-reader.md` | One reader of the runtime kernel fragments, `RuntimeKernelOptions`, shared with `./le rfc check`, and the report of a model driver no fragment requests in its kind's form | this spec |
| `spec-onie-1-model-console-and-iso.md` | The model's console in the image and in the ISO installer, the UEFI refusal of `iso`, and `iso --check <name>` validating as the build does | this spec, the config spec, the reader spec |
| `spec-onie-1-shipped-models.md` | The shipped model files (`n100`, `dell-s4048-on`, `dell-s5232f-on`), the source of every value they state, and the runtime kernel fragment and manifest rows their drivers need | this spec, the reader spec |

## Task

The appliance builder takes the hardware model as an input. Thomas's words,
voice-transcribed: "we should be able to pass the model to the builder (same
for N100)" (D-2). This spec builds the part every other spec of the set
reads: the declared model file and the registry that discovers it.

A model is one file, `deploy/appliance/models/<name>.model`, found from the
working directory as the kernel profiles are. It holds one JSON object with
kebab-case keys, decoded strictly, whose keys and accepted forms are "The
model file" (Design presentation): a description, the architecture, the
installer kernel profile, the firmware modes, the drivers the box needs with
their kind, the ONIE platform strings, the serial console, the Device Tree
file of a U-Boot board (`dtb`), the VPP bundle variant (`vpp-platform`), and
the BIOS version of the captured unit. `generic` is not a file: it is the name of "no
model", states no fact, and reads no directory. The registry scans the
directory, reports every malformed file with its file, key and accepted form,
and keeps every well-formed model usable. `ze-host appliance model list` and
`model show <name>` print what it found, and the doctor check
`doctor-appliance-model` reports a malformed file. A console a model states
passes the rule of "The console value a model states", which rests on the
kernel's serial console contract (`standards/linux/short/linux-serial-console.md`, rows
x-1 to x-5) and on what the kernel's two serial console drivers do
(`gokrazy-build-pins.md`, "Facts").

`u-boot`, `dtb`, a `ttyAMA` console and `vpp-platform` serve appliance boxes
that have no ONIE. They add no ONIE machine: D-1 keeps the ONIE targets to two
amd64 switches.

No artifact this spec plans spells a shipped model's name: code names no
model, and every test writes its own models into a scratch model directory
(D-13; the set's check is "How the plan stays free of the name `n100`" in
`spec-onie-1-shipped-models.md`). The model files themselves are that spec's.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`
  → Constraint: a feature registers itself and is discovered; adding a model must not need an edit to a switch, a list or a help string.
- [ ] `internal/appliance/README.md` and `docs/architecture/appliance/README.md`, "Build-Tag Split and Field Compatibility"
  → Constraint: `internal/appliance` is build-host tooling behind `ze_setup`; every printed instruction names the host driver from `kernelbuilder.HostDriver`, as `./bin/ze-host appliance ...`.
- [ ] `docs/architecture/appliance/kernel-profiles.md`
  → Decision: a kernel profile is a pair of files in `deploy/kernel/installer/`, found by directory scan (`registeredKernelProfiles`); a model is declared and found the same way.
- [ ] `docs/architecture/appliance/iso-installer.md`, "Traps"
  → Constraint: names embedded in a kernel command line pass a pattern of letters, digits, dot, underscore and hyphen. A model name passes it. A console value holds a comma, so it has its own rule (AC-24).
- [ ] `standards/linux/short/linux-serial-console.md` (text `standards/linux/full/linux-serial-console.txt`, Linux v7.3 `Documentation/admin-guide/serial-console.rst`)
  → Constraint: `console=` is `device,options`, `ttySx` is a serial port, the options are `BBBBPNF`, the default is `9600n8`, the maximum speed is 115200 (x-1 to x-5). The code quotes a row as `// LINUX-SERIAL-CONSOLE: "<row text>"`, and its test carries `RFC requirement: LINUX-SERIAL-CONSOLE-x-<n>` (`ai/rules/rfc-conformance.md`).
- [ ] `docs/architecture/appliance/gokrazy-build-pins.md`, "Facts", the serial console rows
  → Constraint: the kernel reads a console's options as a decimal speed, then one character each of parity, bits and flow control; it sets 8 bits for any number but 7 and no parity for any character but `o`, `O`, `e` and `E`; the 8250 driver starts a console at another speed, with no error, when the stated speed is outside its port's clock range; both drivers turn a port number at or above their port count into port 0, with no error; below its count, the PL011 driver answers `-ENODEV` for a number the box has no port for, and sets up no console; and a PL011 port with `fixed_options` runs at its firmware's speed whatever the console states. The rule accepts only forms whose meaning those rows fix. It cannot tell that an accepted number names a port the box has (R-9), and "The console value a model states" says what a stated speed means on a fixed-options port.
- [ ] `docs/architecture/appliance/onie-installer.md`, "Design decisions" and "Facts"
  → Constraint: the ONIE targets are amd64 switches. `onie_platform` joins the architecture, the machine name and the revision; no row limits the characters of a machine name, so the character set of `onie-platforms` is Ze's own choice ("The model file").
- [ ] `plan/post-release/features/spec-hardware-capacity-profile.md`
  → Constraint: that skeleton plans a runtime database matched on DMI facts; its model names are this registry's (R-5).

**Key insights:**
- No build-time model exists. The serial console is one fixed value in `deploy/appliance/ze/config.json`.
- The kernel's serial console document is a contract Ze obeys as the writer of the `console=` value, so it is summarized in `standards/linux/short/linux-serial-console.md`, its text kept verbatim in `standards/linux/full/linux-serial-console.txt` with `standards/linux/full/linux-serial-console.GPL-2.0` beside it (the file carries no SPDX line; the kernel's `COPYING` at v7.3 puts all contributions under GPL-2.0). The extraction walk (`standards/linux/extraction/linux-serial-console.json`) maps the document's one modal sentence (x-6, owned by `spec-onie-1-model-console-and-iso.md`) and declares the five rows on the option's form unsourced. The rest of the console rule rests on what the kernel's console, 8250 and PL011 functions do, which are Facts rows of `gokrazy-build-pins.md`; the kernel does not enforce the document's maximum.
- `deploy/appliance/models/` sits beside the gokrazy instances `ze` and `docker-host`, and no reader of `deploy/appliance` takes it for one: each reads a named instance, or a `builddir` the model directory does not have (Current Behavior).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/appliance/config.go` - `LoadConfig` reads the file whole through `cliio.ReadFile`, then decodes one value with a `json.Decoder` that has `DisallowUnknownFields` set, and returns the first error wrapped with the path. It does not refuse bytes after that value, a key stated twice (Go's decoder keeps the last), or a key in another letter case (Go's decoder matches a field name without regard to case).
- [ ] `internal/appliance/runtimekernel_existing.go` `existingRuntimeProvenance` - reads a small record with a size bound: refuses a path that is not a regular file, reads at most the bound plus one byte through `io.LimitReader`, and refuses a record longer than 4096 bytes.
- [ ] `internal/appliance/kernelreq.go` `readKernelRequireManifest`, `internal/le/rfc/check_evidence.go` `readKernelRequire` - the `.require` grammar: one `CONFIG_<name>` or `CONFIG_<name>=y` per line, `#` comments, the first malformed line refused with its file and line. `kernelOptionRE` in `check_evidence.go` takes upper-case letters, digits and underscores after `CONFIG_`. `kernelreg.go` `readKernelProfileBase` and `readKernelProfileIncludes` read the `.config` fragments' `# ze-base:` and `# ze-include:` directives and skip every other line.
- [ ] `internal/appliance/kernelreg.go` - `registeredKernelProfiles` scans a directory for `<name>.config`, skipping with no word a file whose name breaks `validKernelProfileRe` or that has no paired manifest, and returns an error for a directory it cannot read; `resolveKernelProfileFrom` validates the name and requires the manifest.
- [ ] `internal/appliance/main.go` - `applianceCommands` is the package's own command table; dispatch, help and the root registration derive from it.
- [ ] `internal/appliance/doctor_checks.go` - `applianceDoctorChecks` holds eight build-host checks (installer kernel, initrd, GRUB, xorriso, e2fsprogs, runtime kernel, Go toolchain, image signing keys), each with its doctor code, registered from `register.go` `init`. `checkApplianceSigningKeys` reports nothing for an absent appliance directory, and a finding of severity warning, with a fix command, for one it cannot read and for each appliance with no key.
- [ ] `internal/appliance/register_doctor_codes.go` - registers the `diagnostic.CodeMeta` (code, title, description, examples) of the signing key code.
- [ ] `internal/appliance/cmd_key.go` `runKey`, `runKeyGenerate` - the package's precedent for a command with actions: no action prints the usage and exits 1; `help`, `-h` and `--help` print it and exit 0; an unknown action, a missing or extra name, and a dash-leading token where a name goes are each an operator error on stderr with exit 1.
- [ ] `internal/core/opererr/opererr.go` `New`, `Error` - an operator error is the problem, the reason, and a last line `fix: <command>`; the caller passes the command alone and `Error` adds the label.
- [ ] `internal/appliance/kernelargs.go` `resolveBuildParentDir`, `internal/appliance/instance/prepare.go` `Prepare`, `internal/le/setup/docker/host/build.go` `digestRoots`, `internal/le/setup/install.go` `downloadApplianceDeps`, `internal/le/build/gosum/gokrazygosum.go` `inInstanceBuilddir` - readers of `deploy/appliance`. `Prepare` reads the one named instance directory and none beside it. The docker-host digest covers `deploy/appliance/docker-host`. The module download globs `deploy/appliance/*/builddir`, and the checksum gate matches a path under an instance's `builddir`. So a `models` directory with no `builddir` is copied into no image, hashed into no digest and given no modules.

**Behavior to preserve:**
- `LoadConfig` and what an `appliance.json` accepts are unchanged.
- The kernel-profile registry, its name rule and its skip behavior are unchanged.

**Behavior to change:**
- `ze-host appliance model list` and `model show <name>` exist (AC-10), and every other use of `model` is answered as AC-25 states. With no model directory, `list` names on stderr the directory it looked for and exits 0, and `show` of any name but `generic` refuses.
- A model file is decoded and validated by "The model file"; a malformed one is reported, one error per file, and never hides another (AC-9). A console value passes the rule of "The console value a model states" (AC-24).
- The doctor check `doctor-appliance-model` reports a malformed model file, and nothing when the directory is absent (AC-18). A model directory or a kernel-profile directory that cannot be read is an error, never "no models" (AC-26).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Kernel-profile registry | `internal/appliance/kernelreg.go` `registeredKernelProfiles`, `resolveKernelProfileFrom` | Discovers profile file pairs by directory scan and validates the name; a misnamed or unpaired file is skipped with no word | extends: the model registry is a second directory scanned the same way, from the working directory, with the same name rule (`validKernelProfileRe`), and a model's `kernel-profile` must be one `registeredKernelProfiles` finds. It does not copy the skip: a `.model` file whose name breaks the rule, a file named `generic.model`, and an entry that is not a regular file are each reported (AC-9), because a model that silently disappears from `model list` is the silent failure `ai/rules/principles.md` forbids. A file whose name does not end in `.model` (the README) is ignored |
| Strict JSON decode of the appliance config | `internal/appliance/config.go` `LoadConfig` | Decodes into `applianceConfig` with `DisallowUnknownFields` and returns the first error, wrapped with the path | extends: the model file is decoded the same way into the model's own type, and the decoder adds what `LoadConfig` leaves open, set out in "The model file": a size bound read as `existingRuntimeProvenance` reads its record, the refusal of a non-regular file, of a duplicate key, of a key that differs in letter case only, of `null`, and of bytes after the object. `LoadConfig` is not reused (it decodes `applianceConfig` and reads stdin for `-`) and not changed |
| Kernel fragment and manifest line grammar | `kernelreq.go` `readKernelRequireManifest`, `check_evidence.go` `readKernelRequire`, `kernelreg.go` `readKernelProfileBase`, `readKernelProfileIncludes` | One symbol per line; the `.config` readers skip a line they do not recognize | does not apply: the grammar has no named keys, so it cannot refuse an unknown one, and its `.config` readers skip what they do not know, the opposite of AC-9. A model holds strings, lists and objects, which JSON has and the appliance config an operator writes for `init --config` already uses |
| The appliance command table | `internal/appliance/main.go` `applianceCommands` | The package's own list of subcommands | extends: one `model` entry. No list outside the package learns the command |
| The appliance doctor checks | `internal/appliance/doctor_checks.go` `applianceDoctorChecks` | The eight build-host checks, each with its doctor code; `register_doctor_codes.go` registers the text `ze show diagnostic` prints for the signing key code | extends: one entry, the model registry check, under `doctor-appliance-model`, and that code's own `CodeMeta` in `register_doctor_codes.go`. An absent directory reports nothing; an unreadable one and a malformed file are each a warning, as `checkApplianceSigningKeys` reports |
| A command with actions, and its operator errors | `internal/appliance/cmd_key.go` `runKey`; `internal/core/opererr` `New` | Usage with exit 1 for no action, usage with exit 0 for help, an operator error with exit 1 for an unknown action | extends: `model` answers the same way (AC-25) |
| Runtime hardware facts | `internal/component/host/dmi_linux.go`; `spec-hardware-capacity-profile.md` part P5 | Reads DMI on the device; plans a matched capacity database | does not apply at build time; the names are shared so the two never diverge (R-5) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | A model is a file found by scan; no list, switch or help string names one. The one name in code is `generic`, which is not a model but the name of having none |
| `docs/architecture/appliance/builder.md` | Appliance builder | `// Design:` page of `main.go` | | silent | This spec adds one row to the command table and changes no build input; the page's account of what an appliance config selects is the subject of `spec-onie-1-model-in-appliance-config.md` |
| `docs/architecture/appliance/build-artifacts.md` | Decisions | `// Design:` page of `doctor_checks.go` | "Doctor checks test for the artifact, not for the build tool." | agrees | The model check tests the model files, never a build tool |
| `docs/architecture/appliance/kernel-profiles.md` | Decisions | a page this spec modifies | "there is no second check and no other kernel to check." | agrees | The registry reads model files only and checks no kernel. The page gains the model registry beside the profile registry: same scan, same name rule, and a misnamed model file reported where a misnamed profile is skipped |
| `docs/architecture/appliance/iso-installer.md` | Traps | a page this spec modifies | "Names embedded in the GRUB kernel command line must survive two parsers." | agrees | A model name passes the page's pattern. A console value holds a comma, so it has its own rule (AC-24), whose characters are letters, digits and one comma, admitting no space, quote or shell character. The page gains that rule beside the name pattern |
| `standards/linux/short/linux-serial-console.md` | Compliance Checklist | a contract obligation the design rests on (AC-24, the device and the one comma) | "[LINUX-SERIAL-CONSOLE-x-1] [MUST] The format of this option is:: console=device,options (§x)" | agrees | A console is a device, one comma, then the options; no comma or a second one is refused. The check in `modelreg.go` quotes the row; `TestModelConsolePattern` tags it positive for `ttyS0,115200` and negative for `ttyS0` and `ttyS0,115200,n8` |
| `standards/linux/short/linux-serial-console.md` | Compliance Checklist | a contract obligation the design rests on (AC-24, the device) | "[LINUX-SERIAL-CONSOLE-x-2] [MUST] ttyX for any other virtual console ttySx for a serial port (§x)" | agrees | A model states a serial console only, so a virtual console and a USB serial device are refused. The row names `ttySx`, and `TestModelConsolePattern` tags it positive for `ttyS0,115200` and `ttyS7,57600`, and negative for `tty0` and `ttyUSB0,115200`. `ttyAMA<n>`, the name Linux gives an ARM PL011 serial port, is not in the row: it rests on the PL011 Facts rows below and carries no tag of this row |
| `standards/linux/short/linux-serial-console.md` | Compliance Checklist | a contract obligation the design rests on (AC-24, parity and bits) | "[LINUX-SERIAL-CONSOLE-x-3] [MUST] For the serial port this defines the baudrate/parity/bits/flow control of the port, in the format BBBBPNF, where BBBB is the speed, P is parity (n/o/e), N is number of bits, and F is flow control ('r' for RTS). (§x)" | agrees | Options are read as speed, parity, bits. The rule accepts the lower-case parity the row writes, refuses the upper-case the kernel also takes, and refuses flow control, which no box read needs. Tagged positive for `ttyS0,38400e7` and `ttyS0,19200o8`, negative for `ttyS0,115200N8` and `ttyS0,115200E7` |
| `standards/linux/short/linux-serial-console.md` | Compliance Checklist | a contract obligation the design rests on (AC-24, a speed alone) | "[LINUX-SERIAL-CONSOLE-x-4] [MUST] and F is flow control ('r' for RTS). Default is 9600n8. (§x)" | agrees | The speed list starts at 9600, and a speed alone means `n8`. Tagged positive for `ttyS0,115200` read as 115200, no parity, 8 bits. The row becomes `{single-polarity: positive}`: a default says what an omitted part means, and no stated value can contradict it |
| `standards/linux/short/linux-serial-console.md` | Compliance Checklist | a contract obligation the design rests on (AC-24, the speed list) | "[LINUX-SERIAL-CONSOLE-x-5] [MUST] The maximum baudrate is 115200. (§x)" | agrees | The list ends at 115200 and every higher speed is refused; the kernel does not enforce it (the 8250 Facts row below), so the builder does. Tagged positive for `ttyS0,115200`, negative for `ttyS0,230400` |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, the packer's own words) | "The packer's `writeCmdline` writes the image's `/cmdline.txt` as `console=tty1`, then `console=<SerialConsole>` from the instance config, then the kernel package's `cmdline.txt`, then the config's `KernelExtraArgs`; it writes no serial `console=` argument when the value is `disabled` or `off`, writes the value `UART0` as `console=serial0,115200`, and an empty value reads as `serial0,115200`." | agrees | The rule refuses `disabled`, `off`, `UART0` and an empty value, because the packer would read each as an instruction and not as the console it states |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, the device and the one comma) | "The kernel's `console_setup` splits a `console=` value at its first comma into the device name and the options, and reads the console's index from the first digit of the device name." | agrees | One comma, so the value splits where the kernel splits it. `ttyS01` reads as port 1, a second spelling of `ttyS1`, so the rule refuses a leading zero |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, parity and bits) | "The kernel's `uart_parse_options` reads a serial console's options as a decimal speed, then one character of parity, one character of bits and one character of flow control, each only while the string goes on, and reads nothing after them; `uart_set_options` sets 7 data bits for `7` and 8 for any other value, odd parity for `o` or `O`, even parity for `e` or `E` and no parity for any other character, and RTS/CTS flow control for `r` only." | agrees | The kernel makes most characters none and 8 without a word, so the rule accepts only `n`, `e` and `o` with `7` or `8`, and nothing after the bits |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, a speed alone) | "The 8250 driver's `serial8250_console_setup` starts from 9600 baud, no parity, 8 bits and no flow control, and replaces them with what `uart_parse_options` reads when the console has options." | agrees | A speed alone, the form of the checked-in `ttyS0,115200`, means `n8`, so the rule accepts it. A parity with no bits keeps 8 bits, a second spelling of `n8`, and is refused |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, why a speed above 115200 is refused) | "For a port without the magic multiplier, the 8250 driver allows speeds from `uartclk / 16 / UART_DIV_MAX` up to `(uartclk + uartclk / 100) / 16`; for a requested speed outside that range `uart_get_baud_rate` answers another speed, and `uart_set_options` still returns 0, so a serial console asked for a speed its port's clock cannot run starts at another speed with no error." | agrees | The top of the range depends on the port's clock, which no model states and which was read for no box, so the rule stops at the document's maximum, the speed of every console the pages record (R-8) |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, the options of an arm64 PL011 console) | "In Linux v7.3 the ARM PL011 driver's `pl011_console_setup` starts a `ttyAMA` console from 38400 baud, no parity, 8 bits and no flow control. When the port's vendor data does not set `fixed_options`, it replaces them with what `uart_parse_options` reads from the console's options, or, for a console with no options, with the speed, parity and bits `pl011_console_get_options` reads from a port that is already enabled. When the vendor data sets `fixed_options`, it takes the port's `fixed_baud` as the speed and does not read the console's options. In each case it hands the result to `uart_set_options`." | agrees | On a port without `fixed_options` the options are read as an 8250 port's are, so one rule serves both devices, and a speed alone keeps no parity and 8 bits. A `ttyAMA` console with no options would start at a speed the model file does not state, and the rule refuses a console with no speed |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, R-8, a PL011 port that ignores the options) | "In Linux v7.3 two vendor data entries of the PL011 driver set `fixed_options`: `vendor_sbsa`, the UART of Arm's Server Base System Architecture, and `vendor_qdt_qdf2400_e44`. For such a port `sbsa_uart_probe` sets `fixed_baud` to the device tree's `current-speed`, or to 115200 when the port has no device tree node, and `sbsa_uart_set_termios` reports that speed with 8 bits, no parity and no hardware flow control, whatever it is asked for. The driver writes no baud-rate register (`REG_IBRD`, `REG_FBRD`) and no line control register for such a port, at console setup, at startup or when the console writes, so the hardware keeps the speed its firmware set, and `fixed_baud` is only the speed the driver reports. A comment in `sbsa_uart_set_termios` says that the SBSA UART supports only 8 bits, no parity and 1 stop bit, without hardware flow control." | agrees | On such a port no accepted option changes the console. The builder cannot tell which kind of port a box has, so the rule accepts the same forms, and the design says what the stated speed then means ("The console value a model states"). The instruction to the author there, to state `115200` for a firmware speed outside the list and to put the real speed in `description`, rests on this row: the stated speed reaches no register, so the port still runs at its firmware's speed |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, the `ttyAMA` port bound) | "In Linux v7.3 `pl011_console_setup` changes a console index at or above `UART_NR` to 0, and `amba-pl011.c` defines `UART_NR` as 14, so `ttyAMA0` to `ttyAMA13` keep their own index, and `ttyAMA14` and above name port 0 with no error." | agrees | `ttyAMA` takes 0 to 13. A higher number would put the console on a port the model does not name |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (R-9, a `ttyAMA` number the box has no port for) | "In Linux v7.3 `pl011_console_setup` answers `-ENODEV` when no PL011 port is registered at the console's index, so a `ttyAMA` number below `UART_NR` that the box has no port for sets up no console, and is not changed to another port." | agrees | The bound keeps a number from being read as port 0. It does not show that the box has the port, which the builder cannot see, and the design says so (R-9) |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, the `ttyS` port bound) | "In Linux v7.3 the 8250 driver's `univ8250_console_setup` changes a console index below 0, or at or above `UART_NR`, to 0, and `8250.h` defines `UART_NR` as `CONFIG_SERIAL_8250_NR_UARTS`, which `x86_64_defconfig` sets to 32 and the arm64 `defconfig` sets to 8. With 8 ports, `ttyS8` and above name port 0 with no error." | agrees | `ttyS` takes 0 to 7 on both architectures: the smaller of the two counts, so one bound is true of every kernel Ze builds |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, both port bounds in Ze's own kernels) | "Ze's kernels keep the `CONFIG_SERIAL_8250_NR_UARTS` of the `defconfig` they start from: `RunWorker` runs `make ARCH=<arch> defconfig` for the runtime and the installer kernel alike, with `arm64` or `x86_64` as the architecture, and no file under `deploy/kernel` names the symbol. The emitted configuration of the arm64 runtime kernel holds `CONFIG_SERIAL_8250_NR_UARTS=8`, `CONFIG_SERIAL_AMBA_PL011=y` and `CONFIG_SERIAL_AMBA_PL011_CONSOLE=y`." | agrees | The two bounds hold for the kernels an image and an installer boot. A fragment that sets the symbol below 8 would break the `ttyS` bound (R-4) |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (AC-9, the form of a platform string) | "ONIE writes the machine's facts to `/etc/machine.conf`, where `onie_platform` is the architecture, the machine name and its revision joined as `<arch>-<machine>-r<rev>`." | agrees | A platform string is read as those three parts. The row gives the join and no character set, so the set is Ze's own choice, and it takes a hyphen in the machine name, because nothing in the join rules one out |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (AC-27, the architecture token) | "ONIE's build writes the machine name (`onie_build_machine`, which defaults to `MACHINE`), `MACHINE_REV` (`onie_machine_rev`) and `ARCH` (`onie_arch`) into `machine-build.conf`; the build includes the architecture file the machine's `ONIE_ARCH` names, and `x86_64.make` sets `ARCH ?= x86_64`; at boot `gen_machine_config` reads `/etc/machine-build.conf` and `/etc/machine-live.conf` and, when neither sets `onie_platform`, writes it to `/etc/machine.conf` as `${onie_arch}-${onie_machine}-r${onie_machine_rev}`, with `onie_machine` taken from `onie_build_machine` when unset." | agrees | An amd64 machine's string starts with `x86_64`, so a string of an `amd64` model that starts with another token names another box |
| `docs/architecture/appliance/onie-installer.md` | Design decisions | decision of 2026-11-28 (D-1 of the umbrella) | "The hardware the ONIE installer targets is the Dell S4048-ON and the Dell S5232F-ON. Both are amd64 switches whose ONIE lives on the same disk as the network operating system." | agrees | `onie-platforms` is accepted on an `amd64` model only (AC-27). `u-boot`, `dtb`, `ttyAMA` and `vpp-platform` serve boxes without ONIE and add no ONIE machine |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `vpp-platform` model key (amended 2026-12-18) | "Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out." | agrees | Optional `vpp-platform` chooses which Ze VPP bundle variant to pack (`<os>-<arch>-<vpp-platform>` vs generic `<os>-<arch>`), never whether VPP is included |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-29 (D-13 of the umbrella) | "no code, option, test or page depends on the spelling n100, and renaming the model changes only its own declaration." | agrees | No code names a model, every test writes models with names of its own, and the README and `command-reference.md` use `<name>` or an invented name, never a shipped model's |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-28 (D-2 of the umbrella) | "The appliance builder takes the hardware model as an input, and the same input covers the Intel N100 mini PC. In Thomas's words (voice-transcribed): "We should be able to pass the model to the builder (same for N100)"." | agrees | The registry is the source of that input; `spec-onie-1-model-in-appliance-config.md` passes it to the builder, and `spec-onie-1-shipped-models.md` ships the N100 board's model beside the two switch models |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-12-21 (`spec-appliance-uboot-boot-and-install.md`) | "Ze appliance images and installer media support whatever firmware a vendor ships on the box, UEFI or U-Boot, rather than requiring a specific bootloader from the supplier." | agrees | Amended 2026-12-21: `firmware` accepts `u-boot` alongside `bios` and `uefi`, and the optional `dtb` names a board's Device Tree file. A model that leaves `dtb` out states that its board needs no file from Ze; the registry does not check what the firmware supplies. Both are for `arch: arm64`, the one architecture `spec-appliance-uboot-boot-and-install.md` builds U-Boot media for (AC-27) |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze-host appliance model list`, `ze-host appliance model show <name>`, the doctor check, and every command of the other specs of the set that resolves a model.
- Format at entry: the files of `deploy/appliance/models/` under the working directory; a model name validated against the names found there.

### Transformation Path
1. The model directory is scanned from the working directory. A directory that exists and cannot be read is an error (AC-26). An absent directory yields no models and no error, and the scan says that it was absent, so a caller can tell it from an empty one. `model list` then names the directory on stderr (AC-10), and a command that needs a named model, `model show <name>` included, refuses it (AC-25; `spec-onie-1-model-in-appliance-config.md`, AC-16).
2. Each `.model` entry is read with its size bound, decoded and validated by the steps of "The model file" into a model value, or into one error naming the file, the key and the accepted form. A malformed file never stops the scan (AC-9).
3. `model list` prints `generic` and each model's name, architecture and description; `model show <name>` prints every fact of one model (AC-10). The doctor check reports each malformed file under `doctor-appliance-model` (AC-9) and nothing for an absent directory (AC-18).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Model file ↔ builder | A declared JSON file, read with its size bound and decoded strictly at each command that needs a model | Yes |

### Changed-Wire Census

**Search evidence:** the one format this spec adds is the model file. Scope searched on 2026-12-22: `internal`, `cmd`, `test`, `deploy` and `docs` for `appliance-models`, `appliance/models`, `modelreg` and a quoted or globbed `.model` suffix, and for a file named `*.model` in `internal`, `test` and `deploy`; nothing reads or writes a model file today. Positive control: `registeredKernelProfiles` is found as the one directory-scan registry in `kernelreg.go`, the shape this one copies. The appliance config, the derived instance config and the runtime fragments are changed by the other specs of the set, each in its own census.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| model file | writer | a file under `deploy/appliance/models/`, written by hand (the shipped ones by `spec-onie-1-shipped-models.md`, a test's own under its scratch root) | new | none to migrate |
| model file | reader | `internal/appliance/modelreg.go`, the registry scan and decoder | new | none to migrate |

### Integration Points
- `registeredKernelProfiles` and `validKernelProfileRe` - the scan shape and the name rule; a model's `kernel-profile` is checked against the profiles it finds.
- `applianceCommands` - gains the `model` row.
- `applianceDoctorChecks` - gains the model check.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | No command reads a model file but through the registry (Critical Review, "Data flow") |
| No unintended coupling (components stay isolated) | Yes | All new code is in `internal/appliance`, build-host tooling behind `ze_setup` (`docs/architecture/appliance/README.md`, "Build-Tag Split and Field Compatibility"); no daemon package, YANG schema or plugin learns of a model |
| No duplicated functionality (extends existing, does not recreate) | Yes | The scan and name rule of `registeredKernelProfiles`, the strict decode of `LoadConfig` with the bounded read of `existingRuntimeProvenance`, the doctor check table, the command table |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Build-host tooling reading files of a few hundred bytes |
| Registration over hardcoding, outbound | Yes | `model list` and `model show` are one row of `applianceCommands`; the doctor check is one entry of `applianceDoctorChecks`; no shared package gains a field or a case |
| Registration over hardcoding, inbound | Yes | Lists searched for the new names (`model`, `doctor-appliance-model`): `applianceCommands` (`main.go`) gains a row and derives `subcommands()`; `applianceDoctorChecks` (`doctor_checks.go`) gains an entry. A model is discovered from `deploy/appliance/models/` and no code names one |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-7 | Every serial console Ze writes today (`ttyS0,115200` in `deploy/appliance/ze/config.json`, `ttyS0,115200n8` in the amd64 ISO installer, `ttyAMA0,115200n8` in the arm64 one) passes the rule of AC-24 for its architecture | `deploy/appliance/ze/config.json` `SerialConsole`; `internal/appliance/cmd_iso.go` `isoKernelConsoleArgs` | A shipped or default console is refused by the rule | `TestModelConsolePattern` accepts the three values | confirmed: `TestModelConsolePattern` accepts `ttyS0,115200`, `ttyS0,115200n8` and, on `arm64`, `ttyAMA0,115200n8` |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-4 | A model name or a console value reaches a kernel command line unvalidated, or a console value the kernel reads as another setting than it states | A name with a space or quote; a console that prints nothing readable | The model name uses the kernel-profile name rule. The console passes AC-24: letters, digits and one comma only, a `ttyS<n>` device from 0 to 7 (or `ttyAMA<n>` from 0 to 13 on `arch: arm64`), a speed from the list, and parity and bits only in the forms rows x-1 to x-4 give and the kernel rows of `gokrazy-build-pins.md`, "Facts", fix. A kernel fragment that sets `CONFIG_SERIAL_8250_NR_UARTS` below 8 would break the `ttyS` bound; none sets it today |
| R-8 | A model states a console speed its box's port does not run | The console prints nothing readable, and nothing reports an error | On an 8250 port the driver starts the console at another speed with no error. The rule refuses every speed above the 115200 of row x-5; within the list, a speed is read from the unit (`cat /proc/cmdline`). A PL011 port with `fixed_options` runs at the speed its firmware set, 8 bits and no parity, whatever the model states, so the value changes nothing on the port. The builder cannot see which kind of port a box has; the README tells the author what to state for such a port ("The console value a model states") |
| R-9 | A model states a port number the rule accepts and the box does not have | The box has no serial console, and the build reports nothing | The builder cannot see the box's ports. For `ttyAMA` the kernel sets up no console on a port that is not there, and moves to no other. The number is read from the unit (`cat /proc/cmdline`), and the unit's first boot shows it |
| R-5 | The model vocabulary drifts from the runtime capacity database | Two names for one box | `spec-hardware-capacity-profile.md` is amended in this work to take its model names from this registry |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | `model list`, `model show` and the doctor check report wrongly; until the config spec lands, no build reads a model |
| How is it reverted? | A single commit revert |
| Who else touches this path? | The four other specs of the set read the registry; `spec-onie-3-installer` extends the format with the switch's memory; `spec-appliance-uboot-boot-and-install.md` reads `firmware` and `dtb`; `spec-vpp-embedded-runtime.md` (AC-27) reads `vpp-platform`; `spec-hardware-capacity-profile.md` takes its model names from the registry (R-5) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze-host appliance model list` | → | model registry scan | `test/appliance/appliance-model-list.ci` |
| `ze-host appliance model show <name>` | → | model registry lookup, every fact of one model printed | `test/appliance/appliance-model-show.ci` |
| `ze-host doctor` on a build host with a malformed model file | → | the model registry doctor check | `TestDoctorModelCheckReportsAMalformedFile` |
| `ze-host appliance model show <name>` for a name no model has | → | the command's refusals | `test/appliance/appliance-model-show.ci`, `TestModelCommandAnswers` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-5 | A new model file is dropped into the model directory | `model list` shows it, and every command of the set that resolves a model accepts its name, with no other file edited | No survivor question: nothing is removed |
| AC-9 | A malformed model file, by the rules of "The model file": an unknown key, at the top level or in a driver entry; a key stated twice in one object; a key that differs from the format's spelling in letter case only (`Console`); a `null` value; a missing `description` or `arch`, or a driver entry without `symbol` or `kind`; a value of the wrong JSON type; an empty list; a value twice in one list; an `arch` other than `amd64` and `arm64`; a `description` that is empty, over its bound or holds a control character; a driver `symbol` or `kind` outside its form; a firmware mode, platform string, `vpp-platform` token, `dtb` filename, or BIOS version outside its form; a console outside the forms of AC-24; an unknown kernel profile; a value that contradicts another key (AC-27); a file that is not JSON or does not hold one object; bytes after the object; a file over 16384 bytes; a file that cannot be read; an entry that is not a regular file, a symbolic link included; a file name that breaks the name rule, and `generic.model` | Every command that scans the registry names the file, the key (the driver entry's position too, for a key inside one) and the accepted form, one error per malformed file, the first the decode or the validation meets. A file that is not one JSON object, oversized, unreadable, not a regular file or misnamed is reported with the file and the rule it breaks (or the system's error), since it has no key to name. Each error is an operator error on stderr whose last line is `fix: ./bin/ze-host appliance model list`, the command that reads the file again once it is corrected. The doctor check reports each malformed file under `doctor-appliance-model` as a warning with the same text and fix, because the other models still build. `model list` prints every well-formed row on stdout and then exits 1, because its list is not complete | Well-formed models survive and stay usable, because one bad file must not hide the others |
| AC-10 | `model list` and `model show <name>` | The list prints each model's name, architecture and description. The `generic` row prints `any` in the architecture column, because `generic` states no architecture and serves both; every model file states one, so no other row prints `any`. `show` prints every fact of one model, one line each, as plain text in the form `appliance show` uses: name, description, architecture, installer kernel profile, console, firmware modes, each driver with its kind, platform strings, `dtb` when stated, `vpp-platform` when stated, and the BIOS version when the model states one. For a model that states no console, the console line prints `default`, the word for the consoles an appliance with no model has. Any other key the model leaves out prints no line. `model list` exits 0 when no file is malformed, and `model show` exits 0 for a model it prints. With no model directory, `model list` prints the `generic` row alone on stdout and exits 0, and one line on stderr names the model directory it looked for, says that it was not found, and says to run the command from the Ze source tree. AC-25 states what `model show` answers there. `spec-onie-1-runtime-fragment-reader.md` adds a report to `show`: a driver the kernel fragments do not request in its kind's form, or fragments that cannot be read, is a warning on stderr. It changes no line of stdout and no exit code of this AC | No survivor question: read-only |
| AC-18 | The doctor check on a host with no model directory | Reports nothing about models, so a host that only downloads artifacts stays clean | A malformed file in a present directory is still reported (AC-9) |
| AC-24 | The `console` value of a model file | Accepted: `ttyS0,115200` (the checked-in console, and both switch models'), `ttyS0,115200n8` (the amd64 ISO installer's), `ttyS1,9600`, `ttyS7,57600` (the last `ttyS` port), `ttyS0,38400e7`, `ttyS0,19200o8`, `ttyS0,115200n7`, `ttyS0,115200e8` and `ttyS0,115200o7`, each on either architecture, and, amended 2026-12-18 and only when the model states `arch: arm64`, `ttyAMA<n>,<options>` for a PL011 port from 0 to 13 with the same speed, parity and bits: `ttyAMA0,115200`, `ttyAMA0,115200n8` (the arm64 ISO installer's), `ttyAMA0,38400e7` and `ttyAMA13,115200`. Refused, each by the file, the `console` key and the accepted form, as AC-9 words a refusal: `ttyS0` (no speed), `ttyS0,` (an empty speed), `ttyS01,115200` (a leading zero), `ttyS8,115200` and `ttyS100,115200` (a port number above 7), `ttyS,115200` (no port number), and on an `arm64` model `ttyAMA14,115200` (a port number above 13), `ttyAMA01,115200` (a leading zero), `ttyAMA,115200` (no port number) and `ttyAMA0` (no speed), `ttyS0,4800` (below the list), `ttyS0,76800` (between two speeds of the list), `ttyS0,230400` (above 115200), `ttyS0,0115200` (a leading zero), `ttyS0,115200N8` and `ttyS0,115200E7` (upper-case parity), `ttyS0,115200n` (parity with no bits), `ttyS0,115200n6` (bits other than 7 or 8), `ttyS0,115200n8r` (flow control), `ttyS0,115200n8x` (anything after the bits), `ttyS0,115200,n8` (a second comma), `ttyS0, 115200` (a space), `ttyAMA0,115200` on an `amd64` model, `ttyUSB0,115200` and `tty0` (another device), `disabled`, `off` and `UART0` (the packer's own words), and an empty value. Each check in the parser carries the row it enforces as `// LINUX-SERIAL-CONSOLE: "<row text>"`, and `TestModelConsolePattern` carries the tags the "Design documents" rows name: x-1, x-2, x-3 and x-5 positive and negative, x-4 positive | Every value the rule accepts survives, because the kernel reads each as exactly the setting it states, on every port that reads its options (`gokrazy-build-pins.md`, "Facts"). Two things the builder cannot see do not make a value refused: whether the port runs the setting (an 8250 clock that cannot run the speed, or a PL011 port with `fixed_options`; R-8), and whether the box has the port (R-9). A model file that leaves the key out survives. Nothing else survives, because each refused form is a second spelling, or one the kernel would read as another setting or another port, a speed or flow control outside what Ze supports, a device that is not a serial port of the box's architecture, or a word the packer reads as an instruction |
| AC-25 | The other uses of `ze-host appliance model`: `show generic`; `show` of a well-formed model beside a malformed file; `show` of a model whose own file is malformed; `show` of a name no file has, in a directory that exists; `show` of a well-formed name other than `generic` with no model directory; `show` of a name that breaks the name rule (`../x`, `Bad_Name`) or starts with a dash; `show` with no name or two names; `list` with an operand; no action; `help`, `-h` or `--help`; an unknown action | `show generic` reads no directory, prints the name, a description, `any` for the architecture and `default` for the console, and exits 0. A well-formed model is printed and the command exits 0, with the other file's error on stderr. A malformed own file gives that file's error and exit 1, and prints no fact. When the directory exists, even empty, a name no file has is an operator error with exit 1 that names it and lists the known names, `generic` first. With no model directory, any well-formed name but `generic` gets the refusal that AC-16 of `spec-onie-1-model-in-appliance-config.md` defines, as an operator error with exit 1: it names the model directory it looked for and says to run the command from the Ze source tree. It does not call the name unknown, because no file was read. A name that breaks the rule, or starts with a dash, is refused by name before any path is built from it, exit 1. A missing or extra operand is an operator error, exit 1. No action prints the usage and exits 1; help prints it and exits 0; an unknown action is an operator error naming `list` and `show`, exit 1. Errors and usage go to stderr. The last line of an operator error is its `fix:` line: `fix: ./bin/ze-host appliance model list`, or `fix: ./bin/ze-host appliance model show <name>` for a missing or extra name and, with the name given, for an absent model directory. The exit codes here answer for the model files; the driver warning of `spec-onie-1-runtime-fragment-reader.md` (AC-10) leaves an exit 0 at 0 | No survivor question: read-only |
| AC-26 | The model directory exists and cannot be read as a directory; or a model states `kernel-profile` and `deploy/kernel/installer/` cannot be read | For the model directory, `model list` prints the `generic` row, which rests on no directory, then the error, and exits 1; `model show` of any name but `generic` prints the error and no fact, and exits 1. The error is an operator error that names the directory and the system's error, with the `fix:` line of AC-9. The doctor check reports it as a warning under `doctor-appliance-model`. For the profile directory, each model that states `kernel-profile` is reported as AC-9 reports a file, with the file, the key and the error `registeredKernelProfiles` gives | `model show generic` survives, because it reads no directory. A model that states no `kernel-profile` survives an unreadable profile directory, because it asks nothing of it. An absent model directory is not this error: `model list` still exits 0 (AC-10), `model show <name>` gives the refusal of AC-25, and the doctor check reports nothing (AC-18) |
| AC-27 | A model whose keys contradict each other: `firmware` lists `u-boot` and `arch` is `amd64`; `dtb` is stated and `firmware` does not list `u-boot`, or is left out; `onie-platforms` is stated and `arch` is `arm64`, or `arch` is `amd64` and a string's architecture is not `x86_64` | The file is malformed, with the errors and the exit codes of AC-9: the error names the file, the key (`firmware`, `dtb` or `onie-platforms`) and what it needs (`arch` `arm64`; `u-boot` in `firmware`; `arch` `amd64` with strings that start with `x86_64-`). These checks, and the `arch` condition of a `ttyAMA` console (AC-24), run after every key has passed its own form, in the order `firmware`, `dtb`, `onie-platforms`, `console` | An `arm64` model that lists `u-boot` with no `dtb` is accepted: leaving the key out is its author's statement that the board needs no file, and the registry does not check what the firmware supplies. `bios` and `uefi` are accepted with either architecture, because no page read rules one out. `vpp-platform` is accepted with either architecture, because a bundle variant is named per architecture |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 2 | Adds a new box by writing one file | model directory -> registry scan -> `model list` | `test/appliance/appliance-model-list.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestModelFileRejectsUnknownKey` | `internal/appliance/modelreg_test.go` | AC-9, one case per rule of "The model file": an unknown top-level key and an unknown key in a driver entry; a key stated twice, `Console` for `console` and a `null` value at the top level; `symbol` stated twice, `Symbol` for `symbol` and a `null` `kind` inside a driver entry; a missing `description` and a missing `arch`; a driver entry with no `kind`, and one with no `symbol`; an `arch` of `x86_64` and of an empty string; a `description` that holds a control character; a number where a string goes; an empty `drivers`, `firmware` and `onie-platforms` list; a symbol twice in `drivers`, a mode twice in `firmware` and a string twice in `onie-platforms`; a `symbol` of `CONFIG_IGC` and of `igc`; a `kind` of `module`; a firmware mode of `UEFI` (while `u-boot` is accepted); a platform string with no `-r<n>`, with a revision that is not a number, with no machine name, and with a space; a `kernel-profile` no profile has; a `vpp-platform` with uppercase or spaces (`Octeon_10`); a `dtb` with path separators or wrong suffix (`../foo.dtb`, `foo.bin`, while `board.dtb` is accepted); a `bios-version` with a space; bytes after the object; an empty file, a file that is not JSON and a file that holds a list; a file of 16385 bytes; a regular file with no read permission (skipped by name when the test runs as root, who reads it anyway); a directory named `x.model`; a symbolic link named `y.model` to a well-formed file; a file named `Bad_Name.model` and `generic.model`. Each is refused with the file, the key (with the entry's position for a driver key) and the accepted form, or the file and its rule where it has no key; a well-formed file of exactly 16384 bytes (including optional `vpp-platform`, `dtb`, and `u-boot`) is accepted | |
| `TestModelFileAcceptsEachForm` | `internal/appliance/modelreg_test.go` | The accepted side of "The model file": a file with `description` and `arch` alone; `bios`, `uefi` and both; each driver kind; a symbol that starts with a digit; a platform string whose machine name holds underscores, and one whose machine name holds a hyphen; a registered `kernel-profile`; white space after the object. A file whose name does not end in `.model` is ignored with no error | |
| `TestModelNameRule` | `internal/appliance/modelreg_test.go` | A model name follows the kernel-profile name rule | |
| `TestModelConsolePattern` | `internal/appliance/modelreg_test.go` | AC-24: each accepted value parses as the model's console, the `ttyS` values on an `amd64` and on an `arm64` model, and each refused value is refused through the model file parser, naming the file, the `console` key and the accepted form. Its cases carry `RFC requirement:` tags for `LINUX-SERIAL-CONSOLE-x-1`, `x-2`, `x-3` and `x-5`, positive and negative, and `x-4` positive, on the values the "Design documents" rows name | |
| `TestMalformedModelDoesNotHideTheOthers` | `internal/appliance/modelreg_test.go` | AC-9: with one malformed file beside a well-formed one, one run per case (an unknown key, a key stated twice, bytes after the object, a bad console, an unknown kernel profile, a file over the size bound), the scan reports exactly one error naming the malformed file, the key and the accepted form (the file and its rule where it has no key), and the well-formed model still resolves and is listed | |
| `TestDoctorModelCheckReportsAMalformedFile` | `internal/appliance/doctor_checks_test.go` | AC-9: the doctor check reports the malformed file under `doctor-appliance-model`, as a warning, with the file, the key, the accepted form and the fix command | |
| `TestDoctorModelCheckWithoutDirectory` | `internal/appliance/doctor_checks_test.go` | AC-18 | |
| `TestModelFieldLengths` | `internal/appliance/modelreg_test.go` | AC-9: each length of the boundary table (`description`, `dtb`, `bios-version`, `vpp-platform`) at its first and last valid value, and one past each | |
| `TestModelKeysAgree` | `internal/appliance/modelreg_test.go` | AC-27: `u-boot` on `amd64` is refused under `firmware`; `dtb` with `uefi` alone, and with no `firmware`, is refused under `dtb`; a platform string on an `arm64` model, and one that starts with `arm64-` on an `amd64` model, are refused under `onie-platforms`; `arm64` with `u-boot` and no `dtb`, `arm64` with `uefi`, `u-boot` and a `dtb`, `amd64` with an `x86_64-` string, `bios` on each architecture and `vpp-platform` on each architecture are accepted; a file that breaks its own form and a cross-key rule reports the form, and a file that breaks two cross-key rules reports the first of the stated order | |
| `TestModelCommandAnswers` | `internal/appliance/cmd_model_test.go` | AC-25, one case per use: the exit code, which stream holds the output, and the `fix:` line of each operator error; AC-9's `model list` with one malformed file, which prints the well-formed rows and exits 1; and, with no model directory, AC-10's `model list`, which prints the `generic` row alone on stdout, names the directory it looked for and the source tree on stderr, and exits 0, and AC-25's `model show <name>`, which prints no fact, names the directory and the source tree on stderr, does not call the name unknown, and exits 1, while `model show generic` exits 0 | |
| `TestModelDirectoryUnreadable` | `internal/appliance/modelreg_test.go` | AC-26: with a regular file in the place of the model directory, `model list` prints the `generic` row, names the path and exits 1, `model show <name>` names the path and exits 1, and `model show generic` exits 0; with a regular file in the place of the profile directory, a model that states `kernel-profile` is refused under that key and one that does not still resolves. A regular file fails the read for every user, root included, where a permission bit does not | |
| `TestDoctorModelCheckUnreadableDirectory` | `internal/appliance/doctor_checks_test.go` | AC-26: the doctor check reports a warning under `doctor-appliance-model`, and the code is registered with its `CodeMeta` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| console speed | 9600, 19200, 38400, 57600, 115200 (AC-24; the default's 9600 of x-4 to the maximum of x-5) | 9600 at the bottom, 115200 at the top | 4800 | 230400 |
| model file size | up to 16384 bytes ("The model file") | 16384 | 0: an empty file holds no JSON object | 16385 |
| `ttyS<n>` port number | 0 to 7, no leading zero (AC-24) | 0 at the bottom, 7 at the top | none: a port number has no sign, and `ttyS` with no number is refused | 8 |
| `ttyAMA<n>` port number, on `arm64` | 0 to 13, no leading zero (AC-24) | 0 at the bottom, 13 at the top | none: a port number has no sign, and `ttyAMA` with no number is refused | 14 |
| `description` length | 1 to 120 characters | 1 at the bottom, 120 at the top | 0 | 121 |
| `dtb` length | 5 to 128 characters, `.dtb` included | 5 (`a.dtb`) at the bottom, 128 at the top | 4 (`.dtb`) | 129 |
| `bios-version` length | 1 to 64 characters | 1 at the bottom, 64 at the top | 0 | 65 |
| `vpp-platform` length | 1 to 32 characters | 1 at the bottom, 32 at the top | 0 | 33 |

### Functional Tests

Each `.ci` below is written and iterated in the `test/draft/` directory of its suite and promoted to its location once it is green and has been seen red (`ai/rules/testing.md`; `docs/functional-tests.md`, "Writing a Test: Draft First"). Each runs from a scratch directory and writes its own model directory under that root (`kernel-profiles.md`, Traps); no test file is written into the tracked directory.

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `appliance-model-list` | `test/appliance/appliance-model-list.ci` | The models of its scratch model directory are listed with `generic`, whose row shows `any` in the architecture column while each file's row shows the architecture the file states, and one file added there appears | |
| `appliance-model-show` | `test/appliance/appliance-model-show.ci` | AC-10: `model show <name>` of a model the test writes exits 0 and prints every fact of that model, one line each. A second model the test writes states no console, and its console line prints `default`. AC-25: `model show` of a name no file has exits 1, and stderr names it and ends with `fix: ./bin/ze-host appliance model list` | |
| `doctor-appliance-model` | `test/ui/doctor-appliance-model.ci`, drafted at `test/draft/ui/doctor-appliance-model.ci` | AC-9: `ze doctor` reports a malformed model file by its name, its key and the command that lists the models again, and does not report the well-formed model beside it | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol and no peer.

## Files to Modify
- `internal/appliance/main.go` - the `model` command row
- `internal/appliance/doctor_checks.go` - the model registry check under `doctor-appliance-model`
- `internal/appliance/register_doctor_codes.go` - the `CodeMeta` of `doctor-appliance-model`
- `standards/linux/short/linux-serial-console.md` - written in the design phase with its text, licence copy and extraction sign-off. When `TestModelConsolePattern` lands with its tags, rows x-1, x-2, x-3 and x-5 lose their `{gap}`, and row x-4 trades it for `{single-polarity: positive; ...}` with the reason its "Design documents" row gives
- `docs/architecture/appliance/kernel-profiles.md` - the model registry beside the profile registry: the same scan and name rule, a malformed model file reported where a malformed profile is skipped
- `docs/architecture/appliance/iso-installer.md`, "Traps" - the console rule of "The console value a model states" beside the name pattern
- `docs/guide/command-reference.md` - the `model list` and `model show <name>` commands, with `<name>` or an invented name as the example, never a shipped model's (D-13)
- `deploy/README.md` - the `appliance` row of its table names the hardware model files of `models/` beside the two gokrazy instances
- `plan/post-release/features/spec-hardware-capacity-profile.md` - one line: its model names come from this registry

`docs/architecture/appliance/hardware-models.md` is not on the list, because
two other specs of the set own its changes.
`spec-onie-1-model-in-appliance-config.md` corrects its opening, which says
the builder has no hardware-model input, and the "(planned)" note of its row
in `docs/architecture/appliance/README.md`, because `init --model` makes both
false. `spec-onie-1-shipped-models.md` adds the description of the file
format, the registry and the shipped models.

## Files to Create
- `internal/appliance/modelreg.go` - the model registry: scan, the decoder and the validation of "The model file"
- `internal/appliance/modelconsole.go` - the console rule with its `// LINUX-SERIAL-CONSOLE:` quotes
- `internal/appliance/cmd_model.go` - `model list` and `model show`
- `deploy/appliance/models/README.md` - the file format, its optional BIOS version key, how to add a model, and which speed to state for a PL011 port with `fixed_options`; its examples use a model name of their own
- `test/appliance/appliance-model-list.ci`, `appliance-model-show.ci`, each drafted in `test/draft/appliance/` and promoted

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | The model is the builder's own file, not daemon config |
| YANG validation constraints | N-A | Same reason; validation is in `modelreg.go` |
| YANG custom validators | N-A | Same reason |
| CLI commands/flags | Yes | `internal/appliance/cmd_model.go`, one row of `applianceCommands` |
| CLI grammar (keyword before value) | Yes | `model list` and `model show <name>` put the keyword first and take no flag (`ai/rules/cli.md`) |
| Editor autocomplete | N-A | Not a daemon config leaf |
| Functional test for new RPC/API | Yes | `appliance-model-list.ci`, `appliance-model-show.ci` |
| Pipe completeness | N-A | The `ze appliance` surface is offline tooling with no pipe; `model list` and `model show` print as `appliance list` and `show` do |
| Env var registration | No | No environment variable is added |
| Doctor check for runtime dependencies | Yes | `internal/appliance/doctor_checks.go`: the model directory is a new file path the builder depends on |
| Doctor code per problem class | Yes | `doctor-appliance-model`, severity warning, in the `pre-config` phase of the other appliance checks, with its `CodeMeta` in `internal/appliance/register_doctor_codes.go`: a model file that does not parse or validate, or a model directory that cannot be read (AC-26). No model directory reports nothing (AC-18). The driver report is added under the same code, as a warning too, by `spec-onie-1-runtime-fragment-reader.md` |
| Prometheus counters/metrics | N-A | Build-host tooling exports no metrics |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | `features/installation.md` gains the hardware model input when the shipped models land (`spec-onie-1-shipped-models.md`) |
| 2 | Config syntax changed? | No | The daemon config is untouched |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | No | No RPC |
| 5 | Plugin added/changed? | No | No plugin |
| 6 | Has a user guide page? | No | `docs/guide/appliance.md` gains the model at init (`spec-onie-1-model-in-appliance-config.md`) |
| 7 | Wire format changed? | No | No wire |
| 8 | Plugin SDK/protocol changed? | No | Untouched |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/linux/short/linux-serial-console.md`, rows x-1 to x-5, as Files to Modify describes |
| 10 | Test infrastructure changed? | No | The `.ci` files use the existing appliance suite |
| 11 | Affects daemon comparison? | No | Not a daemon feature |
| 12 | Internal architecture changed? | Yes | `kernel-profiles.md`, `iso-installer.md`, `deploy/README.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | `ze appliance` is outside the daemon command registry |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors`; the pages of row 12 carry them |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No page shows a model today |

### Public Pages
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | none: `features/installation.md` read | Its scope gains the hardware model when a model ships (`spec-onie-1-shipped-models`) | - |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/command-reference.md`, "ze appliance model" | The two commands were missing; the section landed in `738d338f96` | 2 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/appliance.md`, "Commands reference" | The table of subcommands has no row for `model list` or `model show <name>` (read 2026-12-24) | closure, commit A |
| Website-only (use cases, FAQ, labs, guides) | none: the four directories searched for `hardware model`, `appliance model` and `ze appliance` on 2026-12-24 | The pages found show the build, install and update commands, and none lists the subcommands | - |
| Comparison (`docs/comparison.md`, `website/compare/nos.md`) | none: searched for `hardware model` and `appliance model` on 2026-12-24 | The NOS page links `internal/appliance/doctor_checks.go` in two cells, and both are still right | - |
| Wiki | The command reference page ("ze appliance") and the appliance page ("Appliance management CLI") | Their subcommand lists have no `model` | wiki sync |

## Design presentation

### What changes

A model is one file in `deploy/appliance/models/`; adding a box is adding a
file. `ze-host appliance model list` prints `generic` and every model the
directory holds, and `model show <name>` prints every fact of one. A model
file that breaks the format is reported by every command that scans, and by
the doctor check, with the file, the key and the accepted form, and hides no
other model. A console a model states must be a form the kernel reads as
exactly what it says, on every port that reads its console's options.

### Before and after

1. Listing what the builder knows. Before: nothing to list. After: `ze-host appliance model list` prints `generic` and each model with a one-line description and an architecture column; `generic` states none, so its row shows `any`.
2. A malformed model file. After: `model list`, `model show` and the doctor check name the file, the key and the accepted form, and every other model stays usable. `model list` exits 1, so a script sees that its list is not complete.
3. Running outside the Ze source tree, where there is no model directory. After: `model list` prints `generic`, names on stderr the directory it looked for, and exits 0; `model show <name>` refuses with exit 1, names that directory, and says to run from the source tree. `model show generic` still works.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| One builder flag per fact (`--console`, `--firmware`, `--onie-platform`) | The operator would still have to know every fact of the box, which is what Thomas asked to stop |
| Models as Go values registered from `init()` | A model is data with no behaviour; the kernel-profile registry already discovers data files by scan, and a second way to register the same kind of thing would sit beside it |
| Fold the model into the kernel profile | A profile is a kernel build; one profile serves several models, and a model carries facts no kernel build has (firmware mode, ONIE strings) |
| The `.config` and `.require` line grammar for the model file | It has no named keys, so it cannot refuse an unknown one, and its readers skip what they do not know |

### Documents departed from

none

### The model file

A model is one file, `deploy/appliance/models/<name>.model`, found from the
working directory as the kernel profiles are. The model's name is the file
name without `.model`, and follows the kernel-profile name rule
(`validKernelProfileRe`, lower-case letters, digits and hyphens, starting with
a letter or digit); `generic` is not a file name a model may take. The file
holds one JSON object with kebab-case keys:

| Key | Required | JSON type | Accepted form | Meaning |
|-----|----------|-----------|---------------|---------|
| `description` | yes | string | 1 to 120 characters, none of them a control character | the line `model list` prints |
| `arch` | yes | string | `amd64` or `arm64`, the values `Validate` accepts for `image.arch` | the box's architecture |
| `kernel-profile` | no | string | the name of a profile `registeredKernelProfiles` finds in `deploy/kernel/installer/` | the installer kernel profile; left out, an appliance of the model takes `qemu` |
| `firmware` | no | list of strings | at least one entry, each `bios` (legacy BIOS), `uefi`, or `u-boot`, no entry twice; `u-boot` only when `arch` is `arm64` (AC-27) (amended 2026-12-21 for `spec-appliance-uboot-boot-and-install.md`) | the modes the box's firmware can start a boot program in (`spec-onie-1-model-console-and-iso.md`, "What a model's firmware modes mean"; `u-boot` models are served by `ze appliance usb` in `spec-appliance-uboot-boot-and-install.md`) |
| `dtb` | no | string | safe `<name>.dtb` filename, at most 128 characters matching `^[a-zA-Z0-9._-]+\.dtb$`, so 5 at least, with no path separator; only when `firmware` lists `u-boot`, and so only when `arch` is `arm64` (AC-27) (added 2026-12-21 for `spec-appliance-uboot-boot-and-install.md`) | the Device Tree file Ze's boot media hand to a U-Boot board. Leaving it out is the model author's statement that the board needs no file from Ze; the registry does not check what the firmware supplies |
| `drivers` | no | list of objects | at least one entry; each object holds exactly `symbol` and `kind`; `symbol` is a Kconfig symbol without its `CONFIG_` prefix, written in upper-case letters, digits and underscores as `kernelOptionRE` takes it (`IGC`, `BLK_DEV_NVME`), and one that starts with `CONFIG_` is refused; `kind` is `boot-critical` or `nic`; no symbol twice | the drivers the box needs: a `boot-critical` one built in (`=y`), a `nic` one loadable (`=m`) |
| `onie-platforms` | no | list of strings | at least one entry, each `<arch>-<machine>-r<rev>` as `onie_platform` joins it: an architecture token of letters, digits and underscores, a hyphen, a machine name that starts with a letter or digit and goes on with letters, digits, underscores and hyphens, then `-r` and a decimal revision (`x86_64-dell_s4000_c2338-r0`); no entry twice; only when `arch` is `amd64`, with `x86_64` as the architecture token (AC-27) | the platform strings the ONIE installer accepts |
| `console` | no | string | the rule of "The console value a model states" (AC-24) | the serial console of the image and of the ISO installer; left out, both keep today's |
| `bios-version` | no | string | 1 to 64 characters of letters, digits, dot, underscore and hyphen | the BIOS version of the captured unit's firmware (choice 4 of `spec-onie-1-shipped-models.md`); `model show` prints it and no code matches a device on it |
| `vpp-platform` | no | string | 1 to 32 characters matching `validKernelProfileRe` (e.g. `octeon10`), with either `arch` (added 2026-12-18) | optional VPP bundle variant selector (omitted = generic `<os>-<arch>` Ze VPP bundle; set = `<os>-<arch>-<vpp-platform>` variant built under `spec-vpp-embedded-runtime.md` AC-27); never disables VPP inclusion. The registry checks the form and not that such a variant exists, because it knows no bundle; a variant with no cached bundle is for `ze appliance build` to refuse, where that spec's AC-7 refuses a missing bundle |

The limits of 120, 128, 64 and 32 characters and of 16384 bytes are the
design's own bounds, and no outside source sets them. Each is well above what
its key needs, and keeps a mistaken file from filling a terminal or memory.

The characters of a platform string are Ze's own choice too, because the Facts
rows give the join and no character set. The machine name takes a hyphen, so
that a real string is not refused for one. The first hyphen ends the
architecture token, which holds none, and the last `-r` before the digits
opens the revision, so the three parts are always read the same way.

The decoder takes the discipline of `LoadConfig` and closes what that
function leaves open, because a model file is a declaration and each gap
would let one file say two things:

1. The entry itself must be a regular file. A symbolic link is refused, so a
   model is always read from the model directory. The file is read with a
   size bound of 16384 bytes, through a reader that stops one byte past the
   bound; a longer file is refused before it is decoded.
2. The object's keys are read with the JSON decoder's token reader before the
   decode, at the top level and in each driver entry. A key stated twice in
   one object is refused, and so is a key that matches a key of the format
   only when letter case is ignored (`Console`): Go's decoder would keep the
   last of two values and match a field name in any case.
3. The object is decoded into the model's own type with
   `DisallowUnknownFields`, so an unknown key is refused by name. A `null`
   value is refused, so leaving a key out is the one way to state nothing,
   and an empty list is refused for the same reason.
4. Any byte after the object but white space is refused.
5. Each value is then checked against the form of its row above.
6. The keys are then checked against each other (AC-27, and the `arch`
   condition of a `ttyAMA` console).

The first error each step meets ends that file's reading, so a malformed file
gives one error, which names the file, the key (with the position of the
driver entry for a key inside one) and the accepted form, or the file and the
rule it breaks where it has no key. The scan goes on to the next file (AC-9).

### The console value a model states

A model's console is one value, written the way Linux reads a serial
console's `console=` argument: a device, a comma, then the options
(`standards/linux/short/linux-serial-console.md`, rows x-1 to x-5, for the form the
kernel's document gives; `gokrazy-build-pins.md`, "Facts", for what the
kernel's code does with it). Ze accepts a strict subset of what the kernel
reads, so that the kernel reads every accepted value as exactly what it says,
on a port that reads its console's options: an 8250 port, and a PL011 port
whose vendor data does not set `fixed_options`.

The builder cannot see the box, so three things stay with the model's author,
who reads them from the unit: that the box has the port (R-9), that an 8250
port's clock can run the speed (R-8), and whether a PL011 port reads its
options.

A PL011 port that sets `fixed_options` (an SBSA UART, or the QDF2400 E44)
reads no option. It runs at the speed its firmware set, with 8 bits and no
parity, whatever the model states, because the driver writes no baud-rate
register for it (`gokrazy-build-pins.md`, "Facts"). The device name is the only
part that has an effect. The speed the driver reports for the port comes from
the device tree or is 115200, so it can differ from the real one. The model of such a box states the firmware's speed and no
parity or bits but `n8`. When the firmware's speed is not one of the five the
rule accepts, the author states `115200` and writes the real speed in the
`description`: the console still runs at the firmware's speed, and whoever
connects to the box reads which speed that is. Leaving `console` out would not
do, because the image would then name today's `ttyS0`.

| Part | Ze accepts | Ze refuses | Why |
|------|------------|------------|-----|
| Device | `ttyS` followed by a port number from 0 to 7 (all architectures), or `ttyAMA` followed by a port number from 0 to 13 (ONLY when `arch` is `arm64`), written without a leading zero | Every other device: `tty0`, `ttyUSB0`, `ttyAMA<n>` on `amd64`, a leading zero (`ttyS01`, `ttyAMA01`), a `ttyS` number above 7 or a `ttyAMA` number above 13, `ttyS`/`ttyAMA` with no number, and the packer's words `disabled`, `off` and `UART0` | Row x-2 names `ttySx` for a serial port; an arm64 PL011 port is `ttyAMA<n>` (`gokrazy-build-pins.md`, "Facts"). A model states the serial console only. The packer reads `disabled`, `off` and `UART0` as instructions (the `writeCmdline` row of `gokrazy-build-pins.md`). `console_setup` reads `ttyS01` as port 1. Each bound is the driver's port count: both drivers turn a number at or above it into port 0, with no error. An amd64 kernel has 32 `ttyS` ports and an arm64 one 8; the rule takes the smaller for both |
| Separator | Exactly one comma, between the device and the speed | No comma, a second comma, a space, a quote or any other character | `console_setup` splits at the first comma. Letters, digits and one comma keep the value one word on the packer's and on GRUB's command line |
| Speed | 9600, 19200, 38400, 57600 or 115200, in decimal with no leading zero | Every other number | The list is the design's choice within rows x-4 and x-5. The 8250 driver's top speed is set by the port's clock, which no model states, and the driver starts a console at another speed with no error (R-8) |
| Parity and bits | Nothing after the speed, or one of `n8`, `n7`, `e8`, `e7`, `o8`, `o7` | Upper-case `N`, `E` or `O`, a parity with no bits, bits other than 7 or 8, and anything after the bits, flow control `r` included | Row x-3 writes the parity as `n`, `o` or `e`, and Ze keeps one spelling. With no bits both drivers keep 8, a second spelling of `n8`. `uart_set_options` sets 8 bits for any number but 7. No box read needs RTS flow control; a model that needs it changes this rule. A speed alone means `n8` |

### Choices for Thomas

This spec cites no unverified Fact.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | None in this spec | The choices of the set are in `spec-onie-1-shipped-models.md` | - |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the `model` command row reaches a registry stub
   - Tests: `appliance-model-list.ci`, `appliance-model-show.ci`
   - Files: `main.go`, `cmd_model.go`, `modelreg.go`
   - Verify: both tests fail because the registry returns nothing
2. **Phase: The registry** -- scan, decode, validate, the console rule, `generic`, and the doctor check
   - Tests: `TestModelFileRejectsUnknownKey`, `TestModelFileAcceptsEachForm`, `TestModelNameRule`, `TestModelConsolePattern`, `TestMalformedModelDoesNotHideTheOthers`, `TestDoctorModelCheckReportsAMalformedFile`, `TestDoctorModelCheckWithoutDirectory`, `TestDoctorModelCheckUnreadableDirectory`, `TestModelFieldLengths`, `TestModelKeysAgree`, `TestModelCommandAnswers`, `TestModelDirectoryUnreadable`, `appliance-model-list.ci`, `appliance-model-show.ci`
   - Files: `modelreg.go`, `modelconsole.go`, `cmd_model.go`, `doctor_checks.go`, `register_doctor_codes.go`, `deploy/appliance/models/README.md`, `deploy/README.md`, `kernel-profiles.md`, `iso-installer.md`, `command-reference.md`, `standards/linux/short/linux-serial-console.md`, `spec-hardware-capacity-profile.md`
   - Verify: the tests pass; a file added in the test appears. `TestModelConsolePattern` adds `RFC requirement: LINUX-SERIAL-CONSOLE-x-<n>` tags. `./le rfc record` takes only ids of `standards/rfc/short/`, so these tags carry no record. `./le rfc check` must report no finding for them and must name x-1 to x-5 on its `not judged` line. The proof is a red run of the test for each tag, with the rule its claim names broken, pasted into this spec

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | The user story has a working path |
| Correctness | One error per malformed file, the first one met; a well-formed model beside a bad one resolves; each AC-24 value is accepted or refused as listed |
| Naming | Model names follow the kernel-profile name rule; JSON keys are kebab-case |
| Data flow | The registry is the only reader of model files; no command reads one directly |
| Operator errors and doctor codes | Each refusal names the file, the key and the accepted form, and its repair is printed through `kernelbuilder.HostDriver`; `doctor-appliance-model` carries its fix |
| Rule: registration | No switch, list or help string names a model; `model list` output comes from the scan |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The registry and its commands | `appliance-model-list.ci` and `appliance-model-show.ci` pass |
| The console rule | `TestModelConsolePattern` passes, and fails in the pasted red run of each tag, with the rule its claim names broken. `./le rfc check` reports no finding for the tags and names x-1 to x-5 on its `not judged` line |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | The model name and console value are pattern-checked before they reach a path or a kernel command line; a model file path never leaves the model directory |
| Resource limits | A model file is read with a size bound of 16384 bytes, through a reader that stops one byte past it, and refused before it is decoded when larger; a non-regular entry is refused before it is opened |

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
| A model is a data file found by scan | Go registration; flags | Same shape as kernel profiles; adding a box edits no code |
| A model file is one JSON object, decoded strictly, with a size bound, refusing a duplicate key, a case-folded key, `null` and trailing bytes | The `.config` and `.require` line grammar; `LoadConfig`'s decode as it is | The line grammar cannot refuse an unknown key; `LoadConfig`'s decode alone would let one file state a key twice or in another case, or carry bytes after the object |
| `generic` is the name of "no model": it states no fact and is not a file | A `generic.model` file every config must find; a `generic` that restates today's values | An existing config, and every fixture run outside the source tree, must not start depending on a directory it never read; and `DefaultConfig` already holds the defaults |
| The model directory resolves from the working directory | Resolving it from the source root | The kernel-profile registry already resolves this way (`kernel-profiles.md`, Traps) |
| The console rule accepts a strict subset of what the kernel reads | Accepting whatever the kernel parses | The kernel reads many forms as another setting without a word (`gokrazy-build-pins.md`, "Facts") |

## Known Limitations
- A model states a console on an 8250 serial port (`ttyS<n>`) or, on `arch: arm64`, an ARM PL011 serial port (`ttyAMA<n>`). Other serial drivers (such as USB serial `ttyUSB<n>`) are refused.
- On an amd64 box, the serial ports from `ttyS8` to `ttyS31` cannot be a model's console, because the bound is the arm64 kernel's count.
- The builder cannot tell that a stated speed is wrong for the box's port (R-8), that the box lacks the stated port (R-9), that a U-Boot board without a `dtb` needs one, nor that a `vpp-platform` names no variant ("The model file").
- An `arm64` model cannot state ONIE platform strings, because no arm64 ONIE machine is in scope (D-1). Adding one changes AC-27.
- Matching a running device to its model from DMI is `spec-hardware-capacity-profile.md`.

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
- [ ] AC-5, AC-9, AC-10, AC-18, AC-24, AC-25, AC-26 and AC-27 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/appliance/` and `./le test functional appliance`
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
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: no protocol)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove` the spec's path only, in the same `./le commit create` script

## Implementation Summary

### What Was Implemented
- `internal/appliance/modelreg.go`: `scanModels` finds `deploy/appliance/models/<name>.model` by directory scan; `readModelFile`, `decodeModelFile`, `buildModel` and `checkModelKeysAgree` read, decode and validate one file, and answer one `modelFault` for a malformed one.
- `internal/appliance/modelconsole.go`: `parseSerialConsole`, the console rule, with the five quoted rows of `standards/linux/short/linux-serial-console.md`.
- `internal/appliance/cmd_model.go`: `runModel`, `runModelList`, `runModelShow`; one row of `applianceCommands` (`main.go`).
- `internal/appliance/doctor_checks.go` `checkHardwareModels` under `doctor-appliance-model`, with its `CodeMeta` in `register_doctor_codes.go`.
- Commits: `cdf1af79d9` (the work) and `39a84fd1bd` (`TestConsoleSpeedsMatchTheModel`).

### Bugs Found/Fixed
- The review before `cdf1af79d9` made the parser refuse a right-to-left override, a zero width space, line and paragraph separators and a broken surrogate escape in `description`, `null` inside a list, and an empty or cut file. `TestModelFileRejectsUnknownKey` covers each; `job-unit-pkg-464a1224.log` is its red run on the source before the fix.
- CI's enumeration check refused the console speed list, which restates a YANG enumeration. `TestConsoleSpeedsMatchTheModel` now holds the two equal.

### Documentation Updates
- `docs/architecture/appliance/kernel-profiles.md`, "The hardware model registry" (anchors: `modelreg.go` `scanModels`, `cmd_model.go`, `doctor_checks.go`), `docs/architecture/appliance/iso-installer.md`, "Traps" (anchors: `modelconsole.go`, `modelreg.go` `checkModelKeysAgree`), `deploy/README.md`, `deploy/appliance/models/README.md`, `ai/INDEX.md`: `cdf1af79d9`.
- `docs/guide/command-reference.md`, "ze appliance model" (anchors: `cmd_model.go`, `modelreg.go`): `738d338f96`, another session's commit, which carried the section ahead of the code. Read against the code at closure: right.
- `standards/linux/short/linux-serial-console.md`: rows x-1 to x-5 in `cdf1af79d9`. At closure the row x-6 gap names `spec-onie-1-model-console-and-iso`, which owns its test; it named this spec.
- Public pages: `features/installation.md` is unchanged, because its scope gains the hardware model when a model ships (`spec-onie-1-shipped-models`). `docs/guide/ze-install.md` and `docs/guide/quickstart.md` were searched for `appliance` and `ze-host`: no line is made wrong. `website/compare/nos.md` links `internal/appliance/doctor_checks.go` in two cells (diagnostics, doctor registry). Both say that appliance checks are registered, claim no complete list, and are still right.
- `docs/guide/appliance.md`, "Commands reference": the table of subcommands gains its `model list` and `model show <name>` rows in commit A.
- Wiki pages left behind until the next sync: `../wiki/command-reference.md` ("ze appliance") and `../wiki/appliance.md` ("Appliance management CLI") list the subcommands without `model`.

### Deviations from Plan
- "The model file" gives `description` as 1 to 120 characters, none of them a control character. `checkDescription` also refuses Unicode format characters, line and paragraph separators, and a broken surrogate escape, because each hides or breaks the line `model list` prints. `deploy/appliance/models/README.md` states the wider rule.
- The "Design documents" row for x-1 names `modelreg.go` as the file that quotes it. The check and the quote are in `modelconsole.go` `parseSerialConsole`, as "Files to Create" plans.
- The row for x-2 names the negative values `tty0` and `ttyUSB0,115200`. The tags are on `ttyUSB0,115200` and `tty0,115200`, so that a missing speed cannot be the reason for the refusal. `tty0` alone is refused by the same test.
- Files beyond the plan: `internal/appliance/register.go`, `ai/INDEX.md`, `internal/appliance/modelconsole_enum_test.go`, and `test/ui/doctor-appliance-model.ci`, which "Functional Tests" lists and "Files to Create" does not.
- `cdf1af79d9` also carries `RuntimeKernelOptions` (`kernelreg.go`, `internal/le/rfc/check_evidence.go`), the work of `spec-onie-1-runtime-fragment-reader`, and rows on arm64 kernels in `kernel-profiles.md`.
- `736ba2b0a4` (Ze's kernel moves to Linux 7.4) and `3ff45c339d` (the approved designs of the set) carry this spec's `Spec-work:` line because the session held this claim. The closure review covers their code files too.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | "Files to Modify" left the opening of `docs/architecture/appliance/hardware-models.md` to two sibling specs, expecting them to land beside this one | This spec landed first, so the page still said "Planned, not built" and "The design is in" this spec's file | Citer search at closure | The opening of `docs/architecture/appliance/hardware-models.md` no longer cites this spec; it names `kernel-profiles.md`, "The hardware model registry", in commit A. The Source cell of the page's design decision of 2026-11-29 on the n100 model still names this spec's file |
| approach | The section of `docs/guide/command-reference.md` landed in another session's commit before the code it describes | Its two source anchors named files the repository did not hold until `cdf1af79d9` | Reading the page's history for the commit message | None left: the anchors resolve |
| assumption | The Documentation Update Checklist named one user page for the new commands, `docs/guide/command-reference.md` | `docs/guide/appliance.md`, "Commands reference", lists the subcommands too | Search of the public pages at closure | Commit A adds the two rows |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| One declared file per model, decoded strictly | Done | `internal/appliance/modelreg.go` `readModel`, `decodeModelFile`, `buildModel` | |
| `generic` is the name of no model and reads no directory | Done | `internal/appliance/cmd_model.go` `runModelShow`, `modelreg.go` `checkModelName` | |
| The scan reports every malformed file and keeps the others | Done | `internal/appliance/modelreg.go` `scanModels` | |
| `model list` and `model show <name>` | Done | `internal/appliance/cmd_model.go` `runModelList`, `runModelShow` | |
| The doctor check | Done | `internal/appliance/doctor_checks.go` `checkHardwareModels` | |
| The console rule | Done | `internal/appliance/modelconsole.go` `parseSerialConsole` | |
| Code names no shipped model (D-13) | Done | `internal/appliance/modelreg.go`, the test files | Tests write models with invented names |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-5 | Done | `test/appliance/appliance-model-list.ci` | |
| AC-9 | Done | `TestModelFileRejectsUnknownKey`, `TestMalformedModelDoesNotHideTheOthers`, `TestModelFieldLengths`, `test/ui/doctor-appliance-model.ci` | |
| AC-10 | Done | `appliance-model-list.ci`, `appliance-model-show.ci`, `TestModelCommandAnswers` | |
| AC-18 | Done | `TestDoctorModelCheckWithoutDirectory` | |
| AC-24 | Done | `TestModelConsolePattern` | |
| AC-25 | Done | `TestModelCommandAnswers`, `appliance-model-show.ci` | |
| AC-26 | Done | `TestModelDirectoryUnreadable`, `TestDoctorModelCheckUnreadableDirectory` | |
| AC-27 | Done | `TestModelKeysAgree` | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestModelFileRejectsUnknownKey`, `TestModelFileAcceptsEachForm`, `TestModelNameRule`, `TestModelConsolePattern`, `TestMalformedModelDoesNotHideTheOthers`, `TestModelFieldLengths`, `TestModelKeysAgree`, `TestModelDirectoryUnreadable` | Done | `internal/appliance/modelreg_test.go` | |
| `TestDoctorModelCheckReportsAMalformedFile`, `TestDoctorModelCheckWithoutDirectory`, `TestDoctorModelCheckUnreadableDirectory` | Done | `internal/appliance/doctor_checks_test.go` | |
| `TestModelCommandAnswers` | Done | `internal/appliance/cmd_model_test.go` | |
| `TestModelFileReportsTheEarliestStep`, `TestModelRefusalCutsALongValue`, `TestModelScanSortsByName`, `TestConsoleSpeedsMatchTheModel` | Done | `modelreg_test.go`, `modelconsole_enum_test.go` | Beyond the plan |
| `appliance-model-list`, `appliance-model-show` | Done | `test/appliance/` | |
| `doctor-appliance-model` | Done | `test/ui/doctor-appliance-model.ci` | |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| The nine files of "Files to Modify" | Done | `docs/guide/command-reference.md` landed in `738d338f96` |
| The files of "Files to Create" | Done | |

### Audit Summary
- **Total items:** 7 requirements, 8 acceptance criteria, 15 planned tests, all planned files
- **Done:** all
- **Partial:** none
- **Skipped:** none
- **Changed:** recorded in "Deviations from Plan"

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| A box is added by writing one file, and the builder lists it | functional | `appliance-model-list.ci`. With `runModelList` printing only the first model it fails: "output does not match regex "(?m)^quartz-2 +arm64 +Desk board used by this test$"" (`job-close-model-red-41cc08cf.log`, 2026-12-24) |
| `model show` prints every fact of one model | functional | `appliance-model-show.ci`. With the `default` console word broken it fails: "output does not match regex "(?m)^console: +default$"" (same log) |
| A malformed file is reported by the doctor and hides no other model | functional | `doctor-appliance-model.ci`. Without the check's row it fails: "output does not contain "doctor-appliance-model"" (`job-onie-red-ui-cdd3e4db.log`) |
| A console is accepted only as the kernel reads it (rows x-1 to x-5) | unit, one red run per tag | `TestModelConsolePattern` fails with each rule broken: x-1 `1ca46e76`, `63207d85`; x-2 `7551c05e`, `10876363`; x-3 `38ea2d59`, `5d6e0d64`; x-4 `69343d21`; x-5 `b105002a`, `a5793bad` (positive, then negative; each `job-unit-pkg-<id>.log`, 2026-12-23) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Nothing in scope is left undone. The set's other subjects have had their own specs since the split | - | `plan/post-release/features/spec-onie-1-model-in-appliance-config.md`, `plan/post-release/features/spec-onie-1-runtime-fragment-reader.md`, `plan/post-release/features/spec-onie-1-model-console-and-iso.md`, `plan/post-release/features/spec-onie-1-shipped-models.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/onie-1-hardware-model-a120eaee-e55e-446a-bf8c-a5b91c70d4d1.md` |
| `./le spec review check` | clean for each file whose working-tree copy is the committed one. The files the sibling specs are editing read as stale there, because that command hashes the working tree; the artifact pins the committed blobs, which the closure commit is judged on |
| Rounds | 1 |
| Reviewer lenses used | logic, wiring, edge cases, security, style, design documents, spec completeness, over the code files of the four commits |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | 0 BLOCKER, 0 ISSUE | - | - |

NOTEs, not fixed: the accepted form printed for `description` says "none of them a control character" and does not name the invisible characters that are also refused (`modelKeys`); an accepted ONIE platform string has no length bound but that of the file; `readModelFile` checks the entry and then opens it, two steps on a build host's own source tree.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/appliance/modelreg.go`, `modelconsole.go`, `cmd_model.go`, `modelreg_test.go`, `cmd_model_test.go`, `modelconsole_enum_test.go` | Yes | `ls -l` on 2026-12-24 lists the six (31K, 4.9K, 7.9K, 34K, 7.8K, 1.5K) |
| `deploy/appliance/models/README.md` | Yes | `ls -l`: 8.0K |
| `test/appliance/appliance-model-list.ci`, `test/appliance/appliance-model-show.ci`, `test/ui/doctor-appliance-model.ci` | Yes | `ls -l`: 1.6K, 2.9K, 1.2K |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-9, AC-18, AC-24, AC-25, AC-26, AC-27 | The package's tests pass | `ok github.com/ze-software/ze/internal/appliance 3.640s` (`job-unit-pkg-0401fe39.log`, 2026-12-23) |
| AC-5, AC-10 | The two functional tests pass | `15/27 PASS 15 appliance-model-list` and `16/27 PASS 16 appliance-model-show` (`job-close-appliance-direct-bd21a3b0.log`, 2026-12-24). That suite run ended red: `fail 13/26 50.0% 368.9s failed 8 [1, 9, 10, 13, 18, 19, 20, 25] timeout 5 [4, 17, 21, 26, 27] skip 1 [3]`. The 8 failed because the default `le` does not link `le test fixture`: each printed `error: test is a namespace`, and the list that follows holds no `fixture`. Run with the `le` of `bin/builds-ze/`, those 8 and the two model tests give `pass 10/10 100.0% 19.7s` (`job-close-app-ze-c0a59a8e.log`). The 5 are the QEMU appliance tests. The main thread stopped them, and the log records `terminated signal received` for each. The next row has their later runs. Test 3 needs Linux |
| The move to Linux 7.4 (`736ba2b0a4`) | The five QEMU appliance tests pass on arm64 images, over two runs | Run one at a time on 2026-12-24 (`job-close-app-qemu-0e8152b2.log`): `appliance-mpls-qemu` PASS 146.0s, `appliance-container-qemu` PASS 106.1s, `storage-grow-qemu` PASS 126.1s, `vpp-hugepages-qemu` PASS 99.0s, and `container-store-qemu` FAIL: "boot 1: `show doctor \| json` did not report doctor-container-storage-full". The doctor reported a capped folder only when its usage was at the cap or above, and a refused write can leave the usage just below the cap. The hardware model did not cause it, and whether an earlier kernel behaved differently is not established. With writes of 4 KiB the same test passed before the fix (`job-close-fill4k-1ed36a19.log`). The fix is in a commit of its own and is not part of this spec: the doctor warns from 90% of the cap (`plan/records/ruling-container-storage-warning-at-90-percent.md`). With it, the unchanged `container-store-qemu` gives PASS 169.1s (`job-fill90-vm-6ce43263.log`). The logs do not print the kernel version: 7.4 is what `internal/appliance/kernel.version` held in both runs. They prove the arm64 kernel in a virtual machine only. They booted no x86 image and no physical unit, and this spec records no such run |
| All | The package's tests at closure, with the uncommitted edits of the sibling specs in the tree | `ok github.com/ze-software/ze/internal/appliance 289.784s` (`job-unit-pkg-0fbd9cdd.log`, 2026-12-24) |
| AC-9 | The promoted doctor test | `1/1 PASS 157 doctor-appliance-model` (`job-close-ui-dc0a94e7.log`, 2026-12-24) |
| x-1 to x-5 | The console rule's tags | `./le rfc check` names the five on its `not judged` line and reports no finding for them. It reports 399 violations, none of which names this standard (`close-rfc-check.txt`) |
| Pages | `./le doc check all` | It fails, and no finding names a page or file of this spec. Its documentation drift step could not build the command catalogue, so it did not judge the documented commands, because `./cmd/ze` did not compile (`internal/component/bgp/plugins/ls_export`, not this spec's) (`close-doc-check.txt`) |
| AC-9 | `ze doctor` names the malformed file | `pass 1/1 100.0% 4.7s` (`job-onie-draft-ui-cdd3e4db.log`, before promotion) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze-host appliance model list` | `test/appliance/appliance-model-list.ci` | Read: it writes two models, runs the command, and matches the rows. Seen red on 2026-12-24 |
| `ze-host appliance model show <name>` | `test/appliance/appliance-model-show.ci` | Read: it matches one line per fact, the `default` console and the refusal of an unknown name. Seen red on 2026-12-24 |
| `ze-host doctor` with a malformed model | `test/ui/doctor-appliance-model.ci` | Read: it matches the code, the file, the key and the fix, and rejects the well-formed model's name. Seen red |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-7 | confirmed | `TestModelConsolePattern` accepts `ttyS0,115200`, `ttyS0,115200n8` and, on `arm64`, `ttyAMA0,115200n8` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `command-reference.md`, "ze appliance model": rows, exit codes, the `default` console | `cmd_model.go` `runModelList`, `runModelShow`, `printModel` | Yes |
| `kernel-profiles.md`, "The hardware model registry" | `modelreg.go` `scanModels`; `kernelreg.go` `registeredKernelProfiles` | Yes |
| `iso-installer.md`, "Traps", the console table | `modelconsole.go` `consolePorts`, `consoleSpeeds`, `consoleFrames` | Yes |
| `docs/guide/appliance.md`, "Commands reference" | `main.go` `applianceCommands` has a `model` row, and the table gains `model list` and `model show <name>` | Yes, in commit A |
| Comparison pages: no | `git grep internal/appliance/doctor_checks.go -- website` finds two cells of `website/data/comparisons/nos.json`; neither is made wrong. `git grep -i "hardware model" -- website/compare docs/comparison.md` finds nothing | Yes |
