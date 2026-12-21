# Spec: onie-1 -- the hardware model file and its registry

| Field | Value |
|-------|-------|
| Status | design |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | Naming a hardware model is added platform support for the builder; today's images build and boot without it. |
| RFC gaps | LINUX-SERIAL-CONSOLE-x-1, LINUX-SERIAL-CONSOLE-x-2, LINUX-SERIAL-CONSOLE-x-3, LINUX-SERIAL-CONSOLE-x-4, LINUX-SERIAL-CONSOLE-x-5 |
| Depends | - |
| Phase | DESIGN |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-11-29 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent: `spec-onie-0-umbrella.md` (owner decisions D-1 to D-16 and the research; D-2 and D-13 bind this spec).

The hardware model work is cut into five specs, one subject each:

| Spec | Subject | Depends |
|------|---------|---------|
| `spec-onie-1-hardware-model.md` (this spec) | The model file, its strict decoder, the registry that scans `tools/appliance-models/`, `model list` and `model show`, the doctor check of malformed files, and the console value rule | - |
| `spec-onie-1-model-in-appliance-config.md` | `image.model` in the appliance config: `init --model`, the `--batch` refusal, the `appliance init` flag declarations, the `Validate` refusals, the model-aware installer kernel profile, the `appliance show` line | this spec |
| `spec-onie-1-runtime-fragment-reader.md` | One reader of the runtime kernel fragments, `RuntimeKernelOptions`, shared with `./le rfc check`, and the report of a model driver no fragment requests in its kind's form | this spec |
| `spec-onie-1-model-console-and-iso.md` | The model's console in the image and in the ISO installer, the UEFI refusal of `iso`, and `iso --check <name>` validating as the build does | this spec, the config spec, the reader spec |
| `spec-onie-1-shipped-models.md` | The shipped model files (`n100`, `dell-s4048-on`, `dell-s5232f-on`), the source of every value they state, and the runtime kernel fragment and manifest rows their drivers need | this spec, the reader spec |

## Task

The appliance builder takes the hardware model as an input. Thomas's words,
voice-transcribed: "we should be able to pass the model to the builder (same
for N100)" (D-2). This spec builds the part every other spec of the set
reads: the declared model file and the registry that discovers it.

A model is one file, `tools/appliance-models/<name>.model`, found from the
working directory as the kernel profiles are. It holds one JSON object with
kebab-case keys, decoded strictly, whose keys and accepted forms are "The
model file" (Design presentation): a description, the architecture, the
installer kernel profile, the firmware modes, the drivers the box needs with
their kind, the ONIE platform strings, the serial console, the optional VPP
bundle platform variant (`vpp-platform`), and the BIOS
version of the captured unit. `generic` is not a file: it is the name of "no
model", states no fact, and reads no directory. The registry scans the
directory, reports every malformed file with its file, key and accepted form,
and keeps every well-formed model usable. `ze-host appliance model list` and
`model show <name>` print what it found, and the doctor check
`doctor-appliance-model` reports a malformed file. A console a model states
passes the rule of "The console value a model states", which rests on the
kernel's serial console contract (`standards/linux/short/linux-serial-console.md`, rows
x-1 to x-5).

No artifact this spec plans spells a shipped model's name: code names no
model, and every test writes its own models into a scratch model directory
(D-13; the set's check is "How the plan stays free of the name `n100`" in
`spec-onie-1-shipped-models.md`). The model files themselves are that spec's.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`
  → Constraint: a feature registers itself and is discovered; adding a model must not need an edit to a switch, a list or a help string.
- [ ] `ai/doors/appliance.md`
  → Constraint: `internal/appliance` is build-host tooling behind `ze_setup`; every printed instruction names the host driver from `kernelbuilder.HostDriver`, as `./ze-host appliance ...`.
- [ ] `docs/architecture/appliance/kernel-profiles.md`
  → Decision: a kernel profile is a pair of files in `tools/installer-kernel/`, found by directory scan (`registeredKernelProfiles`); a model is declared and found the same way.
- [ ] `docs/architecture/appliance/iso-installer.md`, "Traps"
  → Constraint: names embedded in a kernel command line pass a pattern of letters, digits, dot, underscore and hyphen. A model name passes it. A console value holds a comma, so it has its own rule (AC-24).
- [ ] `standards/linux/short/linux-serial-console.md` (text `standards/linux/full/linux-serial-console.txt`, Linux v7.3 `Documentation/admin-guide/serial-console.rst`)
  → Constraint: `console=` is `device,options`, `ttySx` is a serial port, the options are `BBBBPNF`, the default is `9600n8`, the maximum speed is 115200 (x-1 to x-5). The code quotes a row as `// LINUX-SERIAL-CONSOLE: "<row text>"`, and its test carries `RFC requirement: LINUX-SERIAL-CONSOLE-x-<n>` (`ai/rules/rfc-conformance.md`).
- [ ] `docs/architecture/appliance/gokrazy-build-pins.md`, "Facts", the serial console rows
  → Constraint: the kernel reads a console's options as a decimal speed, then one character each of parity, bits and flow control; it sets 8 bits for any number but 7 and no parity for any character but `o`, `O`, `e` and `E`; and the 8250 driver starts a console at another speed, with no error, when the stated speed is outside its port's clock range. The rule accepts only forms whose meaning those rows fix.
- [ ] `plan/post-release/features/spec-hardware-capacity-profile.md`
  → Constraint: that skeleton plans a runtime database matched on DMI facts; its model names are this registry's (R-5).

**Key insights:**
- No build-time model exists. The serial console is one fixed value in `gokrazy/ze/config.json`.
- The kernel's serial console document is a contract Ze obeys as the writer of the `console=` value, so it is summarized in `standards/linux/short/linux-serial-console.md`, its text kept verbatim in `standards/linux/full/linux-serial-console.txt` with `standards/linux/full/linux-serial-console.GPL-2.0` beside it (the file carries no SPDX line; the kernel's `COPYING` at v7.3 puts all contributions under GPL-2.0). The extraction walk (`standards/linux/extraction/linux-serial-console.json`) maps the document's one modal sentence (x-6, owned by `spec-onie-1-model-console-and-iso.md`) and declares the five rows on the option's form unsourced. The rest of the console rule rests on what four kernel functions do, which are Facts rows of `gokrazy-build-pins.md`; the kernel does not enforce the document's maximum.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/appliance/config.go` - `LoadConfig` reads the file whole through `cliio.ReadFile`, then decodes one value with a `json.Decoder` that has `DisallowUnknownFields` set, and returns the first error wrapped with the path. It does not refuse bytes after that value, a key stated twice (Go's decoder keeps the last), or a key in another letter case (Go's decoder matches a field name without regard to case).
- [ ] `internal/appliance/runtimekernel_existing.go` `existingRuntimeProvenance` - reads a small record with a size bound: refuses a path that is not a regular file, reads at most the bound plus one byte through `io.LimitReader`, and refuses a record longer than 4096 bytes.
- [ ] `internal/appliance/kernelreq.go` `readKernelRequireManifest`, `internal/le/rfc/check_evidence.go` `readKernelRequire` - the `.require` grammar: one `CONFIG_<name>` or `CONFIG_<name>=y` per line, `#` comments, the first malformed line refused with its file and line. `kernelreg.go` `readKernelProfileBase` and `readKernelProfileIncludes` read the `.config` fragments' `# ze-base:` and `# ze-include:` directives and skip every other line.
- [ ] `internal/appliance/kernelreg.go` - `registeredKernelProfiles` scans a directory for `<name>.config`, skipping with no word a file whose name breaks `validKernelProfileRe` or that has no paired manifest; `resolveKernelProfileFrom` validates the name and requires the manifest.
- [ ] `internal/appliance/main.go` - `applianceCommands` is the package's own command table; dispatch, help and the root registration derive from it.
- [ ] `internal/appliance/doctor_checks.go` - `applianceDoctorChecks` holds the build-host checks (kernel, initrd, GRUB, xorriso), each with its doctor code, registered from `register.go` `init`.

**Behavior to preserve:**
- `LoadConfig` and what an `appliance.json` accepts are unchanged.
- The kernel-profile registry, its name rule and its skip behavior are unchanged.

**Behavior to change:**
- `ze-host appliance model list` and `model show <name>` exist (AC-10).
- A model file is decoded and validated by "The model file"; a malformed one is reported, one error per file, and never hides another (AC-9). A console value passes the rule of "The console value a model states" (AC-24).
- The doctor check `doctor-appliance-model` reports a malformed model file, and nothing when the directory is absent (AC-18).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Kernel-profile registry | `internal/appliance/kernelreg.go` `registeredKernelProfiles`, `resolveKernelProfileFrom` | Discovers profile file pairs by directory scan and validates the name; a misnamed or unpaired file is skipped with no word | extends: the model registry is a second directory scanned the same way, from the working directory, with the same name rule (`validKernelProfileRe`), and a model's `kernel-profile` must be one `registeredKernelProfiles` finds. It does not copy the skip: a `.model` file whose name breaks the rule, a file named `generic.model`, and an entry that is not a regular file are each reported (AC-9), because a model that silently disappears from `model list` is the silent failure `ai/rules/principles.md` forbids. A file whose name does not end in `.model` (the README) is ignored |
| Strict JSON decode of the appliance config | `internal/appliance/config.go` `LoadConfig` | Decodes into `applianceConfig` with `DisallowUnknownFields` and returns the first error, wrapped with the path | extends: the model file is decoded the same way into the model's own type, and the decoder adds what `LoadConfig` leaves open, set out in "The model file": a size bound read as `existingRuntimeProvenance` reads its record, the refusal of a non-regular file, of a duplicate key, of a key that differs in letter case only, of `null`, and of bytes after the object. `LoadConfig` is not reused (it decodes `applianceConfig` and reads stdin for `-`) and not changed |
| Kernel fragment and manifest line grammar | `kernelreq.go` `readKernelRequireManifest`, `check_evidence.go` `readKernelRequire`, `kernelreg.go` `readKernelProfileBase`, `readKernelProfileIncludes` | One symbol per line; the `.config` readers skip a line they do not recognize | does not apply: the grammar has no named keys, so it cannot refuse an unknown one, and its `.config` readers skip what they do not know, the opposite of AC-9. A model holds strings, lists and objects, which JSON has and the appliance config an operator writes for `init --config` already uses |
| The appliance command table | `internal/appliance/main.go` `applianceCommands` | The package's own list of subcommands | extends: one `model` entry. No list outside the package learns the command |
| The appliance doctor checks | `internal/appliance/doctor_checks.go` `applianceDoctorChecks` | The build-host checks, each with its doctor code | extends: one entry, the model registry check, under `doctor-appliance-model` |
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
| `standards/linux/short/linux-serial-console.md` | Compliance Checklist | a contract obligation the design rests on (AC-24, the device) | "[LINUX-SERIAL-CONSOLE-x-2] [MUST] ttyX for any other virtual console ttySx for a serial port (§x)" | agrees | A model states the serial console only: `ttyS<n>` is accepted on all architectures, and on `arch: arm64` models `ttyAMA<n>` (ARM PL011 serial port) is additionally accepted while virtual consoles and USB serial devices remain refused. `TestModelConsolePattern` tags it positive for `ttyS0,115200`, `ttyS99,57600`, and `ttyAMA0,115200` (on `arm64`), and negative for `tty0`, `ttyAMA0,115200` (on `amd64`), and `ttyUSB0,115200` |
| `standards/linux/short/linux-serial-console.md` | Compliance Checklist | a contract obligation the design rests on (AC-24, parity and bits) | "[LINUX-SERIAL-CONSOLE-x-3] [MUST] For the serial port this defines the baudrate/parity/bits/flow control of the port, in the format BBBBPNF, where BBBB is the speed, P is parity (n/o/e), N is number of bits, and F is flow control ('r' for RTS). (§x)" | agrees | Options are read as speed, parity, bits. The rule accepts the lower-case parity the row writes, refuses the upper-case the kernel also takes, and refuses flow control, which no box read needs. Tagged positive for `ttyS0,38400e7` and `ttyS0,19200o8`, negative for `ttyS0,115200N8` and `ttyS0,115200E7` |
| `standards/linux/short/linux-serial-console.md` | Compliance Checklist | a contract obligation the design rests on (AC-24, a speed alone) | "[LINUX-SERIAL-CONSOLE-x-4] [MUST] and F is flow control ('r' for RTS). Default is 9600n8. (§x)" | agrees | The speed list starts at 9600, and a speed alone means `n8`. Tagged positive for `ttyS0,115200` read as 115200, no parity, 8 bits. The row becomes `{single-polarity: positive}`: a default says what an omitted part means, and no stated value can contradict it |
| `standards/linux/short/linux-serial-console.md` | Compliance Checklist | a contract obligation the design rests on (AC-24, the speed list) | "[LINUX-SERIAL-CONSOLE-x-5] [MUST] The maximum baudrate is 115200. (§x)" | agrees | The list ends at 115200 and every higher speed is refused; the kernel does not enforce it (the 8250 Facts row below), so the builder does. Tagged positive for `ttyS0,115200`, negative for `ttyS0,230400` |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, the device and the one comma) | "The kernel's `console_setup` splits a `console=` value at its first comma into the device name and the options, and reads the console's index from the first digit of the device name." | agrees | One comma, so the value splits where the kernel splits it. `ttyS01` reads as port 1, a second spelling of `ttyS1`, so the rule refuses a leading zero |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, parity and bits) | "The kernel's `uart_parse_options` reads a serial console's options as a decimal speed, then one character of parity, one character of bits and one character of flow control, each only while the string goes on, and reads nothing after them; `uart_set_options` sets 7 data bits for `7` and 8 for any other value, odd parity for `o` or `O`, even parity for `e` or `E` and no parity for any other character, and RTS/CTS flow control for `r` only." | agrees | The kernel makes most characters none and 8 without a word, so the rule accepts only `n`, `e` and `o` with `7` or `8`, and nothing after the bits |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, a speed alone) | "The 8250 driver's `serial8250_console_setup` starts from 9600 baud, no parity, 8 bits and no flow control, and replaces them with what `uart_parse_options` reads when the console has options." | agrees | A speed alone, the form of the checked-in `ttyS0,115200`, means `n8`, so the rule accepts it. A parity with no bits keeps 8 bits, a second spelling of `n8`, and is refused |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, why a speed above 115200 is refused) | "For a port without the magic multiplier, the 8250 driver allows speeds from `uartclk / 16 / UART_DIV_MAX` up to `(uartclk + uartclk / 100) / 16`; for a requested speed outside that range `uart_get_baud_rate` answers another speed, and `uart_set_options` still returns 0, so a serial console asked for a speed its port's clock cannot run starts at another speed with no error." | agrees | The top of the range depends on the port's clock, which no model states and which was read for no box, so the rule stops at the document's maximum, the speed of every console the pages record (R-8) |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (AC-24, arm64 PL011 console) | "The ARM PL011 driver's `pl011_console_setup` in Linux v7.3 parses `console=ttyAMA<n>,<options>` through `uart_parse_options` and `uart_set_options` (the `serial_core.c` functions verified above), using the same `<speed>[<parity><bits>]` syntax and default `9600n8`." | agrees | Unverified fact settled by reading Linux v7.3 `drivers/tty/serial/amba-pl011.c` (`pl011_console_setup`) and Gate G-4 boot before implementing `ttyAMA` console support |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `vpp-platform` model key (amended 2026-12-18) | "Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out." | agrees | Optional `vpp-platform` chooses which Ze VPP bundle variant to pack (`<os>-<arch>-<vpp-platform>` vs generic `<os>-<arch>`), never whether VPP is included |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-28 (D-2 of the umbrella) | "The appliance builder takes the hardware model as an input, and the same input covers the Intel N100 mini PC. In Thomas's words (voice-transcribed): "We should be able to pass the model to the builder (same for N100)"." | agrees | The registry is the source of that input; `spec-onie-1-model-in-appliance-config.md` passes it to the builder, and `spec-onie-1-shipped-models.md` ships the N100 board's model beside the two switch models |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-12-21 (`spec-appliance-uboot-boot-and-install.md`) | "Ze appliance images and installer media support whatever firmware a vendor ships on the box, UEFI or U-Boot, rather than requiring a specific bootloader from the supplier." | agrees | Amended 2026-12-21: `firmware` accepts `u-boot` alongside `bios` and `uefi`, and optional `dtb` selects a board Device Tree file for U-Boot boards that do not supply one via `${fdtcontroladdr}` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze-host appliance model list`, `ze-host appliance model show <name>`, the doctor check, and every command of the other specs of the set that resolves a model.
- Format at entry: the files of `tools/appliance-models/` under the working directory; a model name validated against the names found there.

### Transformation Path
1. The model directory is scanned from the working directory. An absent directory yields no models and no error; a command that needs a named model refuses it (`spec-onie-1-model-in-appliance-config.md`, AC-16).
2. Each `.model` entry is read with its size bound, decoded and validated by the steps of "The model file" into a model value, or into one error naming the file, the key and the accepted form. A malformed file never stops the scan (AC-9).
3. `model list` prints `generic` and each model's name, architecture and description; `model show <name>` prints every fact of one model (AC-10). The doctor check reports each malformed file under `doctor-appliance-model` (AC-9) and nothing for an absent directory (AC-18).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Model file ↔ builder | A declared JSON file, read with its size bound and decoded strictly at each command that needs a model | No |

### Changed-Wire Census

**Search evidence:** the one format this spec adds is the model file. Scope searched: `internal`, `cmd`, `test`, `tools` and `docs` for `.model`, `appliance-models` and `modelreg`; nothing reads or writes a model file today. Positive control: `registeredKernelProfiles` is found as the one directory-scan registry in `kernelreg.go`, the shape this one copies. The appliance config, the derived instance config and the runtime fragments are changed by the other specs of the set, each in its own census.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| model file | writer | a file under `tools/appliance-models/`, written by hand (the shipped ones by `spec-onie-1-shipped-models.md`, a test's own under its scratch root) | new | none to migrate |
| model file | reader | `internal/appliance/modelreg.go`, the registry scan and decoder | new | none to migrate |

### Integration Points
- `registeredKernelProfiles` and `validKernelProfileRe` - the scan shape and the name rule; a model's `kernel-profile` is checked against the profiles it finds.
- `applianceCommands` - gains the `model` row.
- `applianceDoctorChecks` - gains the model check.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | No command reads a model file but through the registry (Critical Review, "Data flow") |
| No unintended coupling (components stay isolated) | Yes | All new code is in `internal/appliance`, build-host tooling behind `ze_setup` (`ai/doors/appliance.md`); no daemon package, YANG schema or plugin learns of a model |
| No duplicated functionality (extends existing, does not recreate) | Yes | The scan and name rule of `registeredKernelProfiles`, the strict decode of `LoadConfig` with the bounded read of `existingRuntimeProvenance`, the doctor check table, the command table |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Build-host tooling reading files of a few hundred bytes |
| Registration over hardcoding, outbound | Yes | `model list` and `model show` are one row of `applianceCommands`; the doctor check is one entry of `applianceDoctorChecks`; no shared package gains a field or a case |
| Registration over hardcoding, inbound | Yes | Lists searched for the new names (`model`, `doctor-appliance-model`): `applianceCommands` (`main.go`) gains a row and derives `subcommands()`; `applianceDoctorChecks` (`doctor_checks.go`) gains an entry. A model is discovered from `tools/appliance-models/` and no code names one |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-7 | Every console value the pages record (`ttyS0,115200` in `gokrazy/ze/config.json`, `ttyS0,115200n8` in the amd64 ISO installer) passes the rule of AC-24 | `gokrazy/ze/config.json` `SerialConsole`; `internal/appliance/cmd_iso.go` `isoKernelConsoleArgs` | A shipped or default console is refused by the rule | `TestModelConsolePattern` accepts both values | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-4 | A model name or a console value reaches a kernel command line unvalidated, or a console value the kernel reads as another setting than it states | A name with a space or quote; a console that prints nothing readable | The model name uses the kernel-profile name rule. The console passes AC-24: letters, digits and one comma only, a `ttyS<n>` device (or `ttyAMA<n>` on `arch: arm64`), a speed from the list, and parity and bits only in the forms rows x-1 to x-4 give and the kernel rows of `gokrazy-build-pins.md`, "Facts", fix |
| R-8 | A model states a console speed its box's port cannot run | The console prints nothing readable, and nothing reports an error | The 8250 driver starts the console at another speed with no error. The rule refuses every speed above the 115200 of row x-5; within the list, a speed is read from the unit (`cat /proc/cmdline`) |
| R-5 | The model vocabulary drifts from the runtime capacity database | Two names for one box | `spec-hardware-capacity-profile.md` is amended in this work to take its model names from this registry |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | `model list`, `model show` and the doctor check report wrongly; until the config spec lands, no build reads a model |
| How is it reverted? | A single commit revert |
| Who else touches this path? | The four other specs of the set read the registry; `spec-onie-3-installer` extends the format with the switch's memory |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze-host appliance model list` | → | model registry scan | `test/appliance/appliance-model-list.ci` |
| `ze-host appliance model show <name>` | → | model registry lookup, every fact of one model printed | `test/appliance/appliance-model-show.ci` |
| `ze-host doctor` on a build host with a malformed model file | → | the model registry doctor check | `TestDoctorModelCheckReportsAMalformedFile` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-5 | A new model file is dropped into the model directory | `model list` shows it, and every command of the set that resolves a model accepts its name, with no other file edited | No survivor question: nothing is removed |
| AC-9 | A malformed model file, by the rules of "The model file": an unknown key, at the top level or in a driver entry; a key stated twice in one object; a key that differs from the format's spelling in letter case only (`Console`); a `null` value; a missing `description` or `arch`; a value of the wrong JSON type; an empty list; a value twice in one list; a driver `symbol` or `kind` outside its form; a firmware mode, platform string, `vpp-platform` token, `dtb` filename, or BIOS version outside its form; a console outside the forms of AC-24; an unknown kernel profile; bytes after the object; a file over 16384 bytes; an entry that is not a regular file; a file name that breaks the name rule, and `generic.model` | Every command that scans the registry names the file, the key (the driver entry's position too, for a key inside one) and the accepted form, one error per malformed file, the first the decode or the validation meets, and the doctor check reports it under `doctor-appliance-model`. A file that is not JSON, oversized, not a regular file or misnamed is reported with the file and the rule it breaks, since it has no key to name | Well-formed models survive and stay usable, because one bad file must not hide the others |
| AC-10 | `model list` and `model show <name>` | The list prints each model's name, architecture and description. The `generic` row prints `any` in the architecture column, because `generic` states no architecture and serves both; every model file states one, so no other row prints `any`. `show` prints every fact of one model, one line each, as plain text in the form `appliance show` uses: name, description, architecture, installer kernel profile, console, firmware modes, each driver with its kind, platform strings, `dtb` when stated, `vpp-platform` when stated, and the BIOS version when the model states one. For a model that states no console, the console line prints `default`, the word for the consoles an appliance with no model has | No survivor question: read-only |
| AC-18 | The doctor check on a host with no model directory | Reports nothing about models, so a host that only downloads artifacts stays clean | A malformed file in a present directory is still reported (AC-9) |
| AC-24 | The `console` value of a model file | Accepted: `ttyS0,115200` (the checked-in console, and both switch models'), `ttyS0,115200n8` (the amd64 ISO installer's), `ttyS1,9600`, `ttyS99,57600`, `ttyS0,38400e7`, `ttyS0,19200o8`, and — amended 2026-12-18 for arm64 models (`spec-vpp-edge-4-octeon10-platform.md`) — `ttyAMA<n>,<options>` (PL011 UART, port 0..99 without leading zero, same speed/parity/bits rules, e.g., `ttyAMA0,115200`) ONLY when the model declares `arch: arm64`. Refused, each by the file, the `console` key and the accepted form, as AC-9 words a refusal: `ttyS0` (no speed), `ttyS0,` (an empty speed), `ttyS01,115200` (a leading zero), `ttyS100,115200` (a port number above 99), `ttyS,115200` (no port number), `ttyS0,4800` (below the list), `ttyS0,76800` (between two speeds of the list), `ttyS0,230400` (above 115200), `ttyS0,0115200` (a leading zero), `ttyS0,115200N8` and `ttyS0,115200E7` (upper-case parity), `ttyS0,115200n` (parity with no bits), `ttyS0,115200n6` (bits other than 7 or 8), `ttyS0,115200n8r` (flow control), `ttyS0,115200n8x` (anything after the bits), `ttyS0,115200,n8` (a second comma), `ttyS0, 115200` (a space), `ttyAMA0,115200` on an `amd64` model, `ttyUSB0,115200` and `tty0` (another device), `disabled`, `off` and `UART0` (the packer's own words), and an empty value. Each check in the parser carries the row it enforces as `// LINUX-SERIAL-CONSOLE: "<row text>"`, and `TestModelConsolePattern` carries the tags the "Design documents" rows name: x-1, x-2, x-3 and x-5 positive and negative, x-4 positive | Every value the rule accepts survives, because the kernel reads each as exactly the setting it states (`gokrazy-build-pins.md`, "Facts"); a model file that leaves the key out survives too. Nothing else survives, because each refused form is one the kernel would read as another setting, run at a speed nobody read, or that the packer reads as an instruction |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 2 | Adds a new box by writing one file | model directory -> registry scan -> `model list` | `test/appliance/appliance-model-list.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestModelFileRejectsUnknownKey` | `internal/appliance/modelreg_test.go` | AC-9, one case per rule of "The model file": an unknown top-level key and an unknown key in a driver entry, a key stated twice, `Console` for `console`, a `null` value, a missing `description` and a missing `arch`, a number where a string goes, an empty `drivers` list, a symbol twice in `drivers`, a `symbol` of `CONFIG_IGC` and of `igc`, a `kind` of `module`, a firmware mode of `UEFI` (while `u-boot` is accepted), a platform string with no `-r<n>`, a `vpp-platform` with uppercase or spaces (`Octeon_10`), a `dtb` with path separators or wrong suffix (`../foo.dtb`, `foo.bin`, while `board.dtb` is accepted), a `bios-version` with a space, bytes after the object, a file of 16385 bytes, a directory named `x.model`, a file named `Bad_Name.model` and `generic.model`. Each is refused with the file, the key (with the entry's position for a driver key) and the accepted form, or the file and its rule where it has no key; a well-formed file of exactly 16384 bytes (including optional `vpp-platform`, `dtb`, and `u-boot`) is accepted | |
| `TestModelNameRule` | `internal/appliance/modelreg_test.go` | A model name follows the kernel-profile name rule | |
| `TestModelConsolePattern` | `internal/appliance/modelreg_test.go` | AC-24: each accepted value parses as the model's console, and each refused value is refused through the model file parser, naming the file, the `console` key and the accepted form. Its cases carry `RFC requirement:` tags for `LINUX-SERIAL-CONSOLE-x-1`, `x-2`, `x-3` and `x-5`, positive and negative, and `x-4` positive, on the values the "Design documents" rows name | |
| `TestMalformedModelDoesNotHideTheOthers` | `internal/appliance/modelreg_test.go` | AC-9: with one malformed file beside a well-formed one, one run per case (an unknown key, a key stated twice, bytes after the object, a bad console, an unknown kernel profile, a file over the size bound), the scan reports exactly one error naming the malformed file, the key and the accepted form (the file and its rule where it has no key), and the well-formed model still resolves and is listed | |
| `TestDoctorModelCheckReportsAMalformedFile` | `internal/appliance/doctor_checks_test.go` | AC-9: the doctor check reports the malformed file under `doctor-appliance-model`, with the file, the key and the accepted form | |
| `TestDoctorModelCheckWithoutDirectory` | `internal/appliance/doctor_checks_test.go` | AC-18 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| console speed | 9600, 19200, 38400, 57600, 115200 (AC-24; the default's 9600 of x-4 to the maximum of x-5) | 9600 at the bottom, 115200 at the top | 4800 | 230400 |
| model file size | 0 to 16384 bytes ("The model file") | 16384 | none: a size has no sign | 16385 |
| console port number (`ttyS<n>`, or `ttyAMA<n>` on `arm64`) | 0 to 99, no leading zero (AC-24) | 0 at the bottom, 99 at the top | none: a port number has no sign, and `ttyS` or `ttyAMA` with no number is refused | 100 |

### Functional Tests

Each `.ci` below is written and iterated in `test/draft/appliance/` and promoted to `test/appliance/` once it is green and has been seen red (`ai/rules/testing.md`; `docs/functional-tests.md`, "Writing a Test: Draft First"). Each runs from a scratch directory and writes its own model directory under that root (`kernel-profiles.md`, Traps); no test file is written into the tracked directory.

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `appliance-model-list` | `test/appliance/appliance-model-list.ci` | The models of its scratch model directory are listed with `generic`, whose row shows `any` in the architecture column while each file's row shows the architecture the file states, and one file added there appears | |
| `appliance-model-show` | `test/appliance/appliance-model-show.ci` | AC-10: `model show <name>` of a model the test writes exits 0 and prints every fact of that model, one line each. A second model the test writes states no console, and its console line prints `default` | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol and no peer.

## Files to Modify
- `internal/appliance/main.go` - the `model` command row
- `internal/appliance/doctor_checks.go` - the model registry check under `doctor-appliance-model`
- `standards/linux/short/linux-serial-console.md` - written in the design phase with its text, licence copy and extraction sign-off. When `TestModelConsolePattern` lands with its tags, rows x-1, x-2, x-3 and x-5 lose their `{gap}`, and row x-4 trades it for `{single-polarity: positive; ...}` with the reason its "Design documents" row gives
- `docs/architecture/appliance/kernel-profiles.md` - the model registry beside the profile registry: the same scan and name rule, a malformed model file reported where a malformed profile is skipped
- `docs/architecture/appliance/iso-installer.md`, "Traps" - the console rule of "The console value a model states" beside the name pattern
- `docs/guide/command-reference.md` - the `model list` and `model show <name>` commands, with `<name>` or a switch model as the example
- `plan/post-release/features/spec-hardware-capacity-profile.md` - one line: its model names come from this registry

## Files to Create
- `internal/appliance/modelreg.go` - the model registry: scan, the decoder and the validation of "The model file", the console rule with its `// LINUX-SERIAL-CONSOLE:` quotes
- `internal/appliance/cmd_model.go` - `model list` and `model show`
- `tools/appliance-models/README.md` - the file format, its optional BIOS version key, and how to add a model; its examples use a model name of their own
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
| Doctor code per problem class | Yes | `doctor-appliance-model`, build-host phase: a model file that does not parse or validate. No model directory reports nothing (AC-18). The driver report is added under the same code by `spec-onie-1-runtime-fragment-reader.md` |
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
| 12 | Internal architecture changed? | Yes | `kernel-profiles.md`, `iso-installer.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | `ze appliance` is outside the daemon command registry |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors`; the pages of row 12 carry them |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No page shows a model today |

## Design presentation

### What changes

A model is one file in `tools/appliance-models/`; adding a box is adding a
file. `ze-host appliance model list` prints `generic` and every model the
directory holds, and `model show <name>` prints every fact of one. A model
file that breaks the format is reported by every command that scans, and by
the doctor check, with the file, the key and the accepted form, and hides no
other model. A console a model states must be a form the kernel reads as
exactly what it says.

### Before and after

1. Listing what the builder knows. Before: nothing to list. After: `ze-host appliance model list` prints `generic` and each model with a one-line description and an architecture column; `generic` states none, so its row shows `any`.
2. A malformed model file. After: `model list`, `model show` and the doctor check name the file, the key and the accepted form, and list every other model as before.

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

A model is one file, `tools/appliance-models/<name>.model`, found from the
working directory as the kernel profiles are. The model's name is the file
name without `.model`, and follows the kernel-profile name rule
(`validKernelProfileRe`, lower-case letters, digits and hyphens, starting with
a letter or digit); `generic` is not a file name a model may take. The file
holds one JSON object with kebab-case keys:

| Key | Required | JSON type | Accepted form | Meaning |
|-----|----------|-----------|---------------|---------|
| `description` | yes | string | 1 to 120 characters, none of them a control character | the line `model list` prints |
| `arch` | yes | string | `amd64` or `arm64`, the values `Validate` accepts for `image.arch` | the box's architecture |
| `kernel-profile` | no | string | the name of a profile `registeredKernelProfiles` finds in `tools/installer-kernel/` | the installer kernel profile; left out, an appliance of the model takes `qemu` |
| `firmware` | no | list of strings | at least one entry, each `bios` (legacy BIOS), `uefi`, or `u-boot`, no entry twice (amended 2026-12-21 for `spec-appliance-uboot-boot-and-install.md`) | the modes the box's firmware can start a boot program in (`spec-onie-1-model-console-and-iso.md`, "What a model's firmware modes mean"; `u-boot` models are served by `ze appliance usb` in `spec-appliance-uboot-boot-and-install.md`) |
| `dtb` | no | string | safe `<name>.dtb` filename, 1 to 128 characters matching `^[a-zA-Z0-9._-]+\.dtb$`, no path separators (added 2026-12-21 for `spec-appliance-uboot-boot-and-install.md`) | optional Device Tree blob filename for U-Boot boards whose firmware does not supply a working Device Tree via `${fdtcontroladdr}` |
| `drivers` | no | list of objects | at least one entry; each object holds exactly `symbol` and `kind`; `symbol` is a Kconfig symbol without its `CONFIG_` prefix, an upper-case letter followed by upper-case letters, digits and underscores (`IGC`, `BLK_DEV_NVME`); `kind` is `boot-critical` or `nic`; no symbol twice | the drivers the box needs: a `boot-critical` one built in (`=y`), a `nic` one loadable (`=m`) |
| `onie-platforms` | no | list of strings | at least one entry, each `<arch>-<machine>-r<rev>` as `onie_platform` joins it: letters, digits and underscores in the architecture token and the machine name, one hyphen between them, then `-r` and a decimal revision (`x86_64-dell_s4000_c2338-r0`); no entry twice | the platform strings the ONIE installer accepts |
| `console` | no | string | the rule of "The console value a model states" (AC-24) | the serial console of the image and of the ISO installer; left out, both keep today's |
| `bios-version` | no | string | 1 to 64 characters of letters, digits, dot, underscore and hyphen | the BIOS version of the captured unit's firmware (choice 4 of `spec-onie-1-shipped-models.md`); `model show` prints it and no code matches a device on it |
| `vpp-platform` | no | string | safe token matching `validKernelProfileRe` (e.g. `octeon10`; added 2026-12-18 for `spec-vpp-edge-4-octeon10-platform.md`) | optional VPP bundle variant selector (omitted = generic `<os>-<arch>` Ze VPP bundle; set = `<os>-<arch>-<vpp-platform>` variant built under `spec-vpp-embedded-runtime.md` AC-27); never disables VPP inclusion |

The decoder takes the discipline of `LoadConfig` and closes what that
function leaves open, because a model file is a declaration and each gap
would let one file say two things:

1. The entry must be a regular file, and it is read with a size bound of
   16384 bytes, through a reader that stops one byte past the bound; a
   longer file is refused before it is decoded.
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
reads, so that every accepted value means on the box exactly what it says.

| Part | Ze accepts | Ze refuses | Why |
|------|------------|------------|-----|
| Device | `ttyS` followed by a port number from 0 to 99 (all architectures), or `ttyAMA` followed by a port number from 0 to 99 (ONLY when `arch` is `arm64`), written without a leading zero | Every other device: `tty0`, `ttyUSB0`, `ttyAMA<n>` on `amd64`, a leading zero (`ttyS01`, `ttyAMA01`) or a number above 99, `ttyS`/`ttyAMA` with no number, and the packer's words `disabled`, `off` and `UART0` | Row x-2 names `ttySx` for a serial port; arm64 PL011 UARTs expose `ttyAMA<n>` (settled by reading Linux v7.3 `amba-pl011.c` and Gate G-4 per `gokrazy-build-pins.md`, "Facts"). A model states the serial console only. The packer reads `disabled`, `off` and `UART0` as instructions (the `writeCmdline` row of `gokrazy-build-pins.md`). `console_setup` reads `ttyS01` as port 1. The bound of 99 is the design's choice |
| Separator | Exactly one comma, between the device and the speed | No comma, a second comma, a space, a quote or any other character | `console_setup` splits at the first comma. Letters, digits and one comma keep the value one word on the packer's and on GRUB's command line |
| Speed | 9600, 19200, 38400, 57600 or 115200, in decimal with no leading zero | Every other number | The list is the design's choice within rows x-4 and x-5. The 8250 driver's top speed is set by the port's clock, which no model states, and the driver starts a console at another speed with no error (R-8) |
| Parity and bits | Nothing after the speed, or one of `n8`, `n7`, `e8`, `e7`, `o8`, `o7` | Upper-case `N`, `E` or `O`, a parity with no bits, bits other than 7 or 8, and anything after the bits, flow control `r` included | Row x-3 writes the parity as `n`, `o` or `e`, and Ze keeps one spelling. With no bits the 8250 driver keeps 8, a second spelling of `n8`. `uart_set_options` sets 8 bits for any number but 7. No box read needs RTS flow control; a model that needs it changes this rule. A speed alone means `n8` |

### Choices for Thomas

Unverified Facts cited by this spec (settled before implementing the arm64 `ttyAMA` console case):
- From `docs/architecture/appliance/gokrazy-build-pins.md`, Facts: "The ARM PL011 driver's `pl011_console_setup` in Linux v7.3 parses `console=ttyAMA<n>,<options>` through `uart_parse_options` and `uart_set_options` (the `serial_core.c` functions verified above), using the same `<speed>[<parity><bits>]` syntax and default `9600n8`."

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | None in this spec | The choices of the set are in `spec-onie-1-shipped-models.md` | - |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the `model` command row reaches a registry stub
   - Tests: `appliance-model-list.ci`, `appliance-model-show.ci`
   - Files: `main.go`, `cmd_model.go`, `modelreg.go`
   - Verify: both tests fail because the registry returns nothing
2. **Phase: The registry** -- scan, decode, validate, the console rule, `generic`, and the doctor check
   - Tests: `TestModelFileRejectsUnknownKey`, `TestModelNameRule`, `TestModelConsolePattern`, `TestMalformedModelDoesNotHideTheOthers`, `TestDoctorModelCheckReportsAMalformedFile`, `TestDoctorModelCheckWithoutDirectory`, `appliance-model-list.ci`, `appliance-model-show.ci`
   - Files: `modelreg.go`, `doctor_checks.go`, `tools/appliance-models/README.md`, `kernel-profiles.md`, `iso-installer.md`, `command-reference.md`, `standards/linux/short/linux-serial-console.md`, `spec-hardware-capacity-profile.md`
   - Verify: the tests pass; a file added in the test appears. `TestModelConsolePattern` adds `RFC requirement: LINUX-SERIAL-CONSOLE-x-<n>` tags, so the same change owes, from the main thread, `./le rfc discriminate stem linux-serial-console`, then `./le rfc record` for each new tag (the break of the console check in `modelreg.go` each case rests on), then `./le rfc check`, which must accept x-1, x-2, x-3 and x-5 tagged both ways and x-4 `{single-polarity: positive}`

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
| The console rule | `TestModelConsolePattern` passes, and `./le rfc check` accepts rows x-1 to x-5 |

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
- A model states a console on an 8250 serial port (`ttyS<n>`) or, on `arch: arm64`, an ARM PL011 serial port (`ttyAMA<n>`, once `pl011_console_setup` in Linux v7.3 `amba-pl011.c` and Gate G-4 confirm its option parsing). Other serial drivers (such as USB serial `ttyUSB<n>`) are refused.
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
- [ ] AC-5, AC-9, AC-10, AC-18 and AC-24 all demonstrated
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
