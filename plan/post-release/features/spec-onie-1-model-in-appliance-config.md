# Spec: onie-1 -- the hardware model in the appliance config

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | Naming a hardware model at init is added platform support for the builder; today's images build and boot without it. |
| RFC gaps | - |
| Depends | spec-onie-1-hardware-model (the model registry and the model file this config names) |
| Phase | CLOSURE |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-12-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent: `spec-onie-0-umbrella.md` (owner decisions D-1 to D-16; D-2 and D-13 bind this spec). One of the five hardware model specs, listed in `spec-onie-1-hardware-model.md`.

## Task

An operator names the box an appliance is for, and the builder takes the
box's facts from its model (D-2). This spec carries the model from the
registry of `spec-onie-1-hardware-model.md` into the appliance config and the
commands that read it:

- `image.model` is a field of the appliance config, set by
  `ze-host appliance init --model <name>` or by a `--config` file. An absent
  field reads as `generic`: no model, today's build inputs, no model directory
  read.
- `init --model` fills the architecture from the model and leaves
  `image.kernel-profile` empty. The installer kernel profile is never copied
  into the config: every command that needs it asks one model-aware accessor,
  which answers a stated `image.kernel-profile`, else the model's profile,
  else `qemu`. A profile corrected in the model file reaches every appliance
  of that model.
- `Validate` reloads the model at `init`, `build`, `iso` and `kernel`, and
  refuses a config whose architecture contradicts it, that names a model the
  directory does not hold, whose own file is malformed, or that names a model
  while the directory is absent or cannot be read. One function turns each of
  these into an operator error that names the config file, for all four
  commands ("Who builds a model refusal", Design presentation).
- `appliance show` prints the model beside the architecture.
- Three behaviours of `init` change beside the new flag. `init --batch` refuses
  any other flag, and a name, given beside it, where today it drops them
  without a word. `--managed` beside `--config` is written into the config,
  where today it is dropped without a word. And the six flags `init` parses (`--batch`, `--cert`,
  `--config`, `--key`, `--managed`, `--model`) are declared in the flag
  registry, so completion offers them and the `appliance init` entry of the
  grammar gate's debt ledger is deleted.

A rename of a model file (D-13 makes the name a label) leaves an operator's
config naming the old model; `Validate` refuses it with the fix (AC-3), and no
alias is planned: the model format has no such key.

## Required Reading

### Architecture Docs
- [ ] `internal/appliance/README.md` and `docs/architecture/appliance/README.md`
  → Constraint: each new image option gets a `.ci` through `ze appliance init`, as `image.isolated-cpus` has (`test/appliance/appliance-isolated-cpus-validate.ci`), so its validation is proven at the CLI and not only at the helper.
  → Constraint: every printed instruction names the host driver through `kernelbuilder.HostDriver` (`internal/appliance/kernelbuilder/driver.go`), as `./bin/ze-host appliance ...`.
- [ ] `docs/architecture/appliance/builder.md`
  → Constraint: the appliance config is the unexported `applianceConfig`; `ImageConfig` holds arch, size, kernel profile, hugepages, isolated CPUs, crash dump and memory.
- [ ] `docs/architecture/appliance/kernel-profiles.md`, "Go owns the guarantee"
  → Constraint: `image.kernel-profile` selects the installer kernel only; the runtime kernel is one shared profile, which a model does not select.
- [ ] `docs/architecture/cli/root-namespace-grammar.md`, "Decision: the debt is a ledger, never an allowlist"
  → Constraint: an F4 entry forgives only the flags it lists; a fix landing deletes the entry.
- [ ] `docs/architecture/appliance/command-provider.md`
  → Constraint: the package's own `register.go` declares its flags, so the declaration goes with the package.
- [ ] `docs/architecture/appliance/hardware-models.md`, "Design decisions"
  → Decision: the builder takes the hardware model as an input (D-2), and nothing but a model's own declaration spells a model's name (D-13).
- [ ] `ai/rules/user-facing-errors.md` and `internal/core/opererr/opererr.go`
  → Constraint: an operator error is the problem, the reason, and a last line `fix: <command or config change>`; the caller passes the fix without the label. A layer above may put context before the first line, and nothing after the last.

**Key insights:**
- A refusal needs two facts that `Validate` does not hold: the path of the config file and the command the operator ran. So `Validate` answers which model fact is wrong, and the command that called it supplies the two.
- `DefaultConfig` sets amd64 and `qemu` before the operator is asked anything, so `--model` must replace both, or the default `qemu` would read as the operator's choice.
- The architecture must stay copied into the config, because `buildOne`, `uniformArch`, `runRun`, `runShow` and `runList` read `image.arch` without loading a model; `Validate` compares the copy with the model.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/appliance/config.go` - `ImageConfig` holds arch, size, kernel profile, hugepages, isolated CPUs, crash dump and memory; `Validate`, `DefaultConfig`, `LoadConfig`. `DefaultConfig` sets `image.arch` to amd64 and `image.kernel-profile` to `qemu` (`defaultKernelProfile`, `kernelreg.go`). `image.kernel-profile` carries no `omitempty`. `Validate` applies the name rule to a non-empty profile only.
- [ ] `internal/appliance/cmd_init.go` - `runInit` takes `--config`, `--cert`, `--key`, `--managed`, `--batch`. When `--batch` is given it returns into `runBatchInit` right after parsing, before it reads any other flag or the name, so a flag given beside `--batch` is dropped with no word; a `batchEntry` holds a name, a hostname, a password, a device address and SSH keys only. The interactive path (`promptConfig`) asks for the username, the listen address, the certificate name and the hostname, and for no image option; it starts from `DefaultConfig`, as the batch path (`initOneFromBatch`) does. The `--config` path takes the file as `LoadConfig` decodes it, with no default filled in, so an architecture the file leaves out is an empty string, which `Validate` refuses. `runInit` reads `--managed` on the `DefaultConfig` path only: beside `--config` the flag is dropped with no word. `Managed` is a plain boolean with no `omitempty`, so `saveConfig` writes `"managed": false` into every unmanaged config, and a stated `false` cannot be told from an absent key. A `Validate` refusal is prefixed with the `--config` path when one was given.
- [ ] `internal/appliance/cmd_build.go` - `buildOne` loads the config and calls `Validate` before it checks the host or the source tree, and prefixes a refusal with the config's path; `uniformArch` and `buildAll` load it with `LoadConfig` only, and `uniformArch` reads `image.arch`.
- [ ] `internal/appliance/cmd_kernel.go` - `runKernel` reads `image.kernel-profile` for the installer target, taking `qemu` through its installer target's default when the field is empty; `--profile` selects a profile directly. It calls `Validate` first, and prefixes a refusal with the appliance's name and the config's path.
- [ ] `internal/appliance/gokpreflight.go` - `checkGokHost` and `goDirective` are the package's refusals that send the operator to the source tree: "change to the root of the ze checkout, then run the build again". The kernel-profile refusals of `kernelreg.go` name the missing file and say nothing of the source tree.
- [ ] `internal/appliance/cmd_iso.go` - `runIso` prints what `buildISO` returns. When the error chain holds an operator error (`opererr.Error`), it prints that inner error alone, so text a wrapper put before it is lost. When the chain holds none, it wraps the whole in an operator error whose fix is `iso --check`. `resolveISOInput` wraps a `Validate` refusal with the config's path, so an operator error from `Validate` would lose the path here, and a plain error would get `iso --check` as its fix. `resolveISOInput` loads the config, calls `Validate`, reads `image.kernel-profile` and takes `qemu` (`defaultKernelProfile`) when it is empty. No other non-test file under `internal` or `cmd` reads the field.
- [ ] `internal/appliance/register.go` - `init` declares the flags of `appliance kernel` with one `registry.RegisterCommandFlags` call, and declares no flag of `appliance init`.
- [ ] `internal/le/cli/grammar/flagdebt.go` - the `appliance init` entry of `flagDeclarationDebt` forgives F4 for `--batch`, `--cert`, `--config`, `--key` and `--managed` only, so a parsed `--model` with no declaration fails `./le cli grammar`.
- [ ] `internal/appliance/cmd_show.go` - `runShow` prints one `field: value` line per field (`arch:       amd64`) and no model.
- [ ] `cmd/ze/setup_features_setup.go`, `cmd/ze/setup_features_appliance.go` - the first, behind `ze_setup`, holds the blank import of `internal/appliance`; the second, behind `ze_appliance`, imports only `internal/plugins/coldplug`. `command-provider.md` names the first file and tag for the appliance import, which is right.

**Behavior to preserve:**
- A config with no model produces the same build inputs as before this work, and `init` with no `--model` writes the bytes it writes today.
- Every existing `image.*` option keeps its meaning and its validation.
- `ze appliance kernel --profile` keeps selecting a profile directly.
- Every refusal of `Validate` that is not about a model keeps its text at each of the four commands. `spec-onie-1-model-console-and-iso.md` later changes what `iso` prints around that text (its AC-15).

**Behavior to change:**
- `image.model` exists, with a matching `--model` on `init` (AC-1, AC-2), and a config file that leaves the architecture out takes it from the model (AC-34).
- `init --batch` refuses any other flag and any name beside it (AC-1).
- `init --managed` beside `--config` is written into the config (AC-35).
- The six flags of `appliance init` are declared, and the ledger no longer carries the path (AC-20).
- `Validate` refuses an unknown model and an architecture that contradicts the model (AC-3, AC-4), a named model with no directory (AC-16), one whose own file is malformed (AC-31), and one whose directory cannot be read (AC-32). Another model's malformed file is reported and stops nothing (AC-33).
- The installer kernel profile follows the model when `image.kernel-profile` is empty (AC-13).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Image options | `internal/appliance/config.go` `ImageConfig`, `Validate` | Hold and validate per-image facts | extends: gains `model`; `Validate` reloads the model from the registry and refuses a contradiction or an unknown name |
| Defaults of a new appliance | `config.go` `DefaultConfig`, used by `runInit` on the interactive path and by `initOneFromBatch` | Sets amd64 and `qemu` before the operator is asked anything | extends: on the interactive path, `--model` replaces the amd64 with the model's architecture and empties `image.kernel-profile`, because the operator stated neither. `DefaultConfig` itself is unchanged |
| Installer kernel selection | `cmd_kernel.go` `runKernel`; `cmd_iso.go` `resolveISOInput` | Read `image.kernel-profile`, and each takes `qemu` when it is empty | extends: both read the profile through one accessor in `config.go`: a stated `image.kernel-profile`, else the model's profile, else `qemu`. A config naming a model the accessor cannot load gets the refusal of AC-3 or AC-16, never `qemu`. `runKernel` asks the accessor for the installer target only, and only when `--profile` is not given; a runtime build keeps its one `runtime` profile |
| Appliance summary | `cmd_show.go` `runShow` | Prints one `field: value` line per field | extends: one `model:` line beside `arch:`, `generic` when the field is absent. No other line changes |
| Offline flag declarations and the F4 gate | `internal/component/command/registry/flags.go` `RegisterCommandFlags`, called from `register.go` `init` for `appliance kernel`; `internal/component/command/grammar/flags.go` `CheckFlagDeclarations`; `flagdebt.go` `flagDeclarationDebt` | Completion offers declared flags. F4 fails a parsed flag no call declares, and a declared flag no parser reads | extends: `register.go` gains one `RegisterCommandFlags` call for `appliance init`, declaring the six flags `runInit` parses, and the `appliance init` entry is deleted from the ledger. The debt is paid where the path is touched, and the `--batch` refusal already changes how those flags are read |
| The model registry | `internal/appliance/modelreg.go` (`spec-onie-1-hardware-model.md`) | Scans `deploy/appliance/models/` and resolves a model by name | extends: `Validate`, `init` and the accessor resolve the config's model through it; no command reads a model file on its own |
| Config refusals of the four commands | `cmd_init.go` `runInit`, `cmd_build.go` `buildOne`, `cmd_kernel.go` `runKernel`, `cmd_iso.go` `resolveISOInput` and `runIso` | Each puts the config's path before the text of `Validate`; `runIso` prints only the inner operator error of a chain | extends: each passes the error of `Validate`, its config path and its command to one function in `config.go`. For a model failure, that function builds the operator error with the path in its problem line, so `runIso` prints it whole, and how it prints an error is not changed. Any other error comes back as it is, and each command prints it as today. The command text of AC-16 and AC-1 comes from one helper beside it, which each command gives the options it was given (`runIso` through `isoOptions`) |
| Operator errors | `internal/core/opererr` `New`, `Wrap` | The problem, the reason and `fix: <fix>` as the last line | extends: every model refusal is one |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | `image.model` names a model the registry discovers; no code names one, and the one name in code is `generic` |
| `docs/architecture/appliance/builder.md` | Appliance builder | `// Design:` page of `config.go`, `cmd_init.go`, `cmd_show.go`, `cmd_build.go`; a page this spec modifies | "The named appliance's `image.kernel-profile` selects its installer kernel." | agrees | Extended, not departed from: a stated `image.kernel-profile` still selects the installer kernel, and when the field is empty the model's profile selects it, and `qemu` when the model states none (AC-13). The next sentence, that the disk-image build resolves the shared `runtime` profile for `image.arch`, still holds: a model selects no runtime profile. The sentence gains the case of an empty field, and the page gains the model as an input of the appliance config |
| `docs/architecture/appliance/kernel-profiles.md` | Go owns the guarantee | `// Design:` page of `cmd_kernel.go`; a page this spec modifies | "For a named appliance, `image.kernel-profile` selects the installer profile." | agrees | Extended, not departed from: a stated field still selects; when it is empty and the model states a profile, the model's profile is selected (AC-13), and `qemu` when neither states one. Disk images resolve the shared `runtime` profile separately, as before. The sentence gains the case of an empty field |
| `docs/architecture/appliance/build-artifacts.md` | The runtime kernel the appliance image boots | `// Design:` page of `cmd_kernel.go`; a page this spec modifies | "the appliance config's `image.arch` is refused when the config is validated, which" | agrees | Extended, not departed from: `Validate` still refuses the value at the same four commands, before they read it. The sentence goes on to say that each refusal ends with the `"image": {"arch": "<host>"}` line; that stays for a config with no model or `generic`, and a config whose model states an architecture gets the model's instead (AC-4). The sentence gains that case. The page's "Decisions" are about artifacts and doctor checks, and this spec changes neither |
| `docs/architecture/appliance/iso-installer.md` | Traps | `// Design:` page of `cmd_iso.go` | | silent | This spec changes only how `resolveISOInput` reads the installer profile (the accessor); the ISO's console, its UEFI refusal and `--check` are `spec-onie-1-model-console-and-iso.md` |
| `docs/architecture/appliance/command-provider.md` | Appliance as a removable command provider | `// Design:` page of `register.go`; a page this spec modifies | "its blank import removes the surface, and nothing else needs editing." | agrees | The `appliance init` flags are declared in the package's own `register.go`, as the `appliance kernel` flags are, so the declaration goes with the package, and the ledger entry deleted from `internal/le` removes one spelling of an appliance path. The sentence holds for the command surface and not for the package as a whole: development tooling and tests outside the package import it too, to build, run, clean or check what the appliance builder makes (under `internal/le` and `internal/test`, `internal/le/rfc/check_evidence.go` among them), so deleting the directory also needs an edit of each importer; the opening sentence is corrected to name that class, and not a list that goes stale. The page already names the file and tag of the blank import correctly (`cmd/ze/setup_features_setup.go` behind `ze_setup`) |
| `docs/architecture/cli/root-namespace-grammar.md` | Decision: the debt is a ledger, never an allowlist | `// Design:` page of `internal/le/cli/grammar/flagdebt.go` | "The F4 entries name the exact flags they forgive, so a listed path" | agrees | `--model` is a new flag on a listed path, so the entry does not forgive it. The design declares all six flags and deletes the entry, the ledger's own account of a fix landing, rather than adding `--model` to it. Each declared flag is one `runInit` parses, so F4's other half stays clean |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-28 (D-2 of the umbrella); a page this spec modifies | "The appliance builder takes the hardware model as an input, and the same input covers the Intel N100 mini PC. In Thomas's words (voice-transcribed): "We should be able to pass the model to the builder (same for N100)"." | agrees | `init --model` and `image.model` are that input, for any model the registry holds, so the N100 board and the switches take one path. The page's opening says the builder has no such input, which this spec makes false, so this spec corrects it |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-29 (D-13 of the umbrella); a page this spec modifies | "no code, option, test or page depends on the spelling n100, and renaming the model changes only its own declaration." | agrees | No code, help text or page this spec writes spells a shipped model's name: tests write their own models, and help and guides write `<model>`. A renamed model leaves a config with the old name, which is refused with its fix (AC-3) |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-29 (D-14 of the umbrella); a page this spec modifies | "The n100 model names `IGC` for its four network ports, `BLK_DEV_NVME` for its NVMe controller, and `SATA_AHCI` with `BLK_DEV_SD` for the board's own SATA controller, so a SATA disk added to any unit works." | agrees | This spec copies no driver into the config and reads none: the drivers stay in the model file, which `spec-onie-1-shipped-models.md` writes |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-12-21 (`spec-appliance-uboot-boot-and-install.md`); a page this spec modifies | "Ze appliance images and installer media support whatever firmware a vendor ships on the box, UEFI or U-Boot, rather than requiring a specific bootloader from the supplier." | agrees | `image.model` accepts a model with any firmware mode, and no refusal of this spec reads the mode |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze-host appliance init --model <name> <appliance>`, or `image.model` in the JSON given to `--config`.
- Format at entry: a model name, validated against the names the registry finds.

### Transformation Path
1. `init` resolves the named model through the registry and writes the config with `image.model` set. On the interactive path the config starts from `DefaultConfig`; with `--model`, the model's architecture replaces the amd64 (`generic` states none and leaves it) and `image.kernel-profile` is emptied whatever the model. On the `--config` path a value the file states is the operator's: an architecture that contradicts the model is refused in step 2, a stated profile is kept. What the file leaves out is filled as AC-34 says: `image.model` from `--model`, and the architecture from the model the flag or the file names. No other field is filled, and `Validate` refuses a missing one as today. `--managed`, when given, sets `managed` on both paths (AC-35). When the file also states `image.model`, the same name as `--model` is accepted and another name is refused, a stated `generic` included, naming both values and the two repairs (drop `--model`, which is the `fix:` line, or edit `image.model` in the file) (AC-1). Without `--model`, `init` writes no `image.model` on the interactive path and writes the file's value as stated on the `--config` path. `--batch` with any other flag or a name is refused before the manifest is read and before any model name is resolved (AC-1).
2. `Validate` reloads the model from the model directory under the working directory and refuses a contradiction (AC-4), an unknown model (AC-3), a named model with no directory (AC-16), one whose own file is malformed (AC-31), and one whose directory cannot be read (AC-32). This step stands where `Validate` checks `image.arch` today: after the identity, the ports, the image size and the TLS years, and before the kernel profile. It resolves the model, then compares `image.arch` with the architecture the model states, and a missing or unsupported value differs like any other. Today's check of `image.arch`, whose text advises this host's architecture, comes after the comparison, so it answers only when no model states an architecture (AC-4). The step answers a typed model failure, and the command turns that into the operator error with its own config path and command. Errors of other model files are not failures: `Validate` keeps them beside the model it resolved, in unexported fields of the config that no JSON carries, and the command prints them once on stderr and goes on (AC-33). A config with no model, or `generic`, reads no directory. `Validate` is called by `init`, `build`, `iso` and `kernel`; `iso --check <name>` gains the call in `spec-onie-1-model-console-and-iso.md`.
3. `kernel` and `iso` take the installer kernel profile from the accessor, which reads the model `Validate` resolved, so one command scans the directory once (AC-13).
4. `appliance show` prints the model line (AC-1).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Appliance config ↔ model registry | `image.model` names a model; `Validate` and the accessor resolve it at each command | Yes: `TestModelRefusalsOfEachCommand`, `TestKernelCommandUsesTheModelProfile`, `TestISOUsesTheModelKernelProfile` |

### Changed-Wire Census

**Search evidence:** the format this spec changes is the appliance config JSON (the `image` object gains `model`). Scope searched: `internal`, `cmd`, `test`, `docs/guide` and `website` for `kernel-profile`, `ImageConfig`, `appliance.json`, the JSON key `"image"`, `saveConfig(`, `LoadConfig(` and `.Image.`. Positive control: `kernel-profile` is found in `config.go` (writer and reader), `cmd_iso.go` (reader) and `docs/guide/appliance.md`, and `saveConfig(` in `cmd_init.go` and `cmd_clone.go`. Three functions write the `image` object without `saveConfig`, all in the QEMU harness (`setApplianceArch`, `editImageConfig` and its caller `writeApplianceConfig`). `configureOTATarget` (`install_ota.go`) writes the `device` object, not `image`. Existing users of `init --batch` were searched for (`--batch` in `internal`, `cmd`, `test`, `docs/guide` and `website`): the three runs in `cmd_init_test.go` and the two examples in `docs/guide/appliance.md` pass `--batch` alone, and no `.ci`, fixture or page passes it with another flag, so none changes its result. The batch manifest gains no model key.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| appliance config JSON, `image.model` | writer | `cmd_init.go` `runInit`, `config.go` `saveConfig` | `ImageConfig` is marshalled by `saveConfig` | new optional field, omitted when empty, so an `init` with no `--model` and no file value writes today's bytes. With `--model` on the interactive path, `image.kernel-profile` (no `omitempty`) is written empty in place of `qemu`; every reader already takes an empty value as no profile stated |
| appliance config JSON, `image.model` | reader | `config.go` `LoadConfig`, `Validate` | every command loads through `LoadConfig`, which refuses unknown fields | an existing config without the field loads and builds unchanged and reads as `generic`; a config with the field is refused by an older builder, the intended outcome |
| appliance config JSON, `image.model` | reader | `cmd_kernel.go` `runKernel`, `cmd_iso.go` `resolveISOInput` | both read `cfg.Image.KernelProfile` and take `qemu` when it is empty | changed: both take the profile through the accessor. A config with no model, or a stated profile, gets today's profile |
| appliance config JSON, `image.model` | writer | `internal/le/test/qemu/install_build.go` `setApplianceArch`, also called from `install_iso.go` | decodes into a generic map and sets `image.arch` | preserved: it writes no model, so its appliances are `generic` |
| appliance config JSON, `image.model` | writer | `cmd_clone.go` `runClone` | copies the loaded config whole, then `saveConfig` | preserved: the clone carries its source's model, as it carries its architecture |
| appliance config JSON, `image.model` | writer | `internal/le/test/qemu/hugepages.go` `editImageConfig`, called by `writeApplianceConfig`, `mplsboot.go` and `crashcapture.go` | decodes into a generic map, sets fields of `image`, writes it back | preserved: no caller sets a model; a model already in the file survives, because the map keeps every key |
| appliance config JSON, `image.model` | writer | the `--config` bodies of the `.ci` files under `test/appliance/` | each writes an `image` object by hand (`appliance-iso-arm64.ci`) | preserved: none names a model |
| appliance config JSON, `image.model` | reader | `cmd_show.go` `runShow`, `cmd_list.go` `runList` | both print `cfg.Image.Arch` | changed: `show` prints the model beside the architecture; `list` is unchanged |
| appliance config JSON, `image.model` | writer | `cmd_init.go` `initOneFromBatch` | `--batch` entries (`batchEntry`) | preserved: a batch entry names no model. Changed at the flag: `--batch` with another flag or a name is refused before the manifest is read (AC-1) |
| appliance config JSON, `image.model` | writer | `internal/test/fixture/ui_fixture_le_evidence_vpp_answers.go`, a stub writing a fake `appliance.json` | writes an `image` object | preserved: it names no model |
| appliance config JSON, `image.model` | reader | `cmd_build.go` `buildOne` (`LoadConfig` then `Validate`), `uniformArch` and `buildAll` (`LoadConfig` only) | they read `cfg.Image.Arch` | preserved: none reads the model; `buildOne` gains the refusals through `Validate` (AC-3, AC-4). The architecture `uniformArch` compares is still in the config |
| appliance config JSON, `image.model` | reader | `cmd_run.go` `runRun` | reads `cfg.Image.Arch` for the QEMU machine | preserved: the architecture is still in the config |
| appliance config JSON, `image.model` | reader and writer | the export and import archive (`cmd_export.go`, `cmd_import.go`) | carries the config file whole | preserved: the field travels with the file |
| appliance config JSON, `image.model` | reader | `docs/guide/appliance.md`, `docs/guide/ze-install.md`, `website/use-cases/appliance-lifecycle/index.md` | prose carriers | checked in the documentation phase; none becomes wrong, since the field is optional |
| appliance config JSON, `image.model` | writer | an operator's own `--config` and `--batch` files | `cmd_init.go` reads both | unchanged files stay valid |

### Integration Points
- The model registry (`spec-onie-1-hardware-model.md`) - `init`, `Validate` and the accessor resolve the model through it.
- `registry.RegisterCommandFlags` - gains the `appliance init` path with its six flags; `flagDeclarationDebt` loses that path's entry.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The profile through one accessor in `config.go` that `runKernel` and `resolveISOInput` both call; the refusals through `Validate` |
| No unintended coupling (components stay isolated) | Yes | All new code is in `internal/appliance`; the one `internal/le` edit deletes a ledger entry |
| No duplicated functionality (extends existing, does not recreate) | Yes | `ImageConfig`, `Validate`, `DefaultConfig`, the flag registry and `runShow` are extended |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Build-host tooling writing JSON configs |
| Registration over hardcoding, outbound | Yes | The flags are declared by `registry.RegisterCommandFlags` from the package's `register.go`; `image.model` is a field of the package's own `ImageConfig` |
| Registration over hardcoding, inbound | Yes | Lists searched for `--model` and `model`: `flagDeclarationDebt` (`flagdebt.go`) loses its `appliance init` entry because the flags are declared; no list names a model |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-8 | No non-test file under `internal` or `cmd` reads `image.kernel-profile` but `runKernel`, `resolveISOInput` and `Validate` | The census search above | A reader keeps taking `qemu` for a model appliance | The same search, repeated in the implementation phase | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A model silently changes an existing appliance's image | A rebuilt image differs with no config change | An absent field is `generic`, which states nothing; `TestGenericModelLeavesBuildInputsUnchanged` pins today's config bytes and build inputs as literal values |
| R-2 | A model and an explicit option disagree and the builder picks one silently | An image built for the wrong architecture | `Validate` refuses the disagreement and names both values (AC-4) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An appliance is created with the wrong architecture or profile, or a valid config is refused. No running device is affected |
| How is it reverted? | A single commit revert; configs carrying `image.model` then fail to load until the field is removed |
| Who else touches this path? | `spec-install-9-cloud-init`, `spec-doctor-coverage-5-appliance`, `spec-appliance-perm-filesystem-check` and `spec-appliance-uboot-boot-and-install` plan edits of `internal/appliance`; `spec-onie-1-model-console-and-iso.md` reads `image.model` for the console and the ISO |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze-host appliance init --model box-a lab`, where `box-a` is a model the test writes into its scratch model directory | → | model lookup, config written with the model's name and architecture | `test/appliance/appliance-model-init.ci` |
| `ze-host appliance init --model no-such-box lab` | → | the unknown-model refusal | `test/appliance/appliance-model-unknown.ci` |
| `ze-host appliance show lab` | → | the model line of the appliance summary | `test/appliance/appliance-model-in-show.ci` |
| `ze-host appliance init --batch <file> --model box-a` | → | the refusal of a flag beside `--batch` | `test/appliance/appliance-model-batch-refused.ci` |
| `ze-host appliance init --model box-a lab` where no model directory exists | → | the refusal that names the directory | `test/appliance/appliance-model-no-directory.ci` |
| `ze-host appliance iso lab` for a config whose model is refused | → | `runIso` printing the operator error whole | `TestModelRefusalsOfEachCommand` |
| `ze-host appliance iso lab` for a model with its own installer profile | → | `resolveISOInput` through the accessor | `TestISOUsesTheModelKernelProfile` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `init --model box-a lab` with no other image option, where `box-a` is a model that states an architecture and an installer profile; `init --config file.json --model box-a lab` where the file states `image.model`; `init --batch manifest.json --model box-a`; `appliance show` of the appliances so created | The written config holds `image.model` `box-a`, with the architecture that model states in place of the amd64 that `DefaultConfig` sets on this path, and an empty `image.kernel-profile` in place of its `qemu`. Every later command uses that architecture and takes the installer kernel profile from the model file through the accessor (AC-13). With `--config`, a file whose `image.model` is `box-a` is accepted, and a file that names another model, `generic` included, is refused, exit non-zero, naming both models. The refusal says that editing `image.model` in that file is the other repair, and its last line is the operator's command without `--model`, written as AC-16 writes a command: `fix: ./bin/ze-host appliance --dir <base> init --config <file> lab`. `--batch` with `--model`, or with any other flag or a name, exits non-zero before the manifest is read and before the model name is resolved, names each flag or name given beside it, and says that a batch entry carries no such field, so that an appliance that needs one is created with its own `init`. Its last line is the batch run alone, written the same way: `fix: ./bin/ze-host appliance --dir <base> init --batch <manifest>`. `appliance show lab` prints a `model:` line naming the model beside the `arch:` line, and `generic` for an appliance whose config holds no `image.model`, because an absent field reads as `generic` | An operator's explicit kernel profile, stated in a `--config` file or with `kernel --profile`, survives, because a profile is a choice within a model, not a fact of it. The `qemu` of `DefaultConfig` does not survive a `--model`, because the operator did not choose it. Neither refusal leaves an appliance directory. `init --batch` with no other flag works as today; a `--batch` run that also passed a flag no longer succeeds, because it succeeded only by ignoring that flag |
| AC-2 | `init` with no `--model` and a config with no `image.model` | The written config holds no `image.model` key: `init` writes the field only when `--model` is given or a `--config` file states it (`--model generic` writes `generic`, as for a file that states it), and an absent field reads as `generic`, which states no architecture, no profile and no console. The file `init` writes is byte-for-byte the one it writes today for the same input, no model directory is read, and the build inputs equal those of the same config before this work, on amd64 and on arm64 | Every existing option survives unchanged, because `generic` adds nothing |
| AC-3 | `init --model no-such-box lab`; and `build`, `iso` or `kernel` of a config whose `image.model` names no model the directory holds, whether hand-edited or written by `init --model` for a model whose file was since renamed or removed | The command exits non-zero. At `init` it prints the unknown name, says why it matters (the builder takes the box's architecture, installer kernel profile, console and drivers from the model, so no appliance is created), lists the known models, `generic` first, and its last line is `fix: ./bin/ze-host appliance model list`. When the name came from a `--config` file, it names that file and its field `image.model` too. At `build`, `iso` or `kernel` it names the appliance's config file and its field `image.model` with the unknown name, says the model directory holds no model of that name and why it matters (so it builds nothing for this appliance), lists the known models, `generic` first, says to set `image.model` in that file to one of the names the next command prints, or to remove the field for `generic`, and its last line is `fix: ./bin/ze-host appliance model list`. A name that breaks the registry's name rule (`../x`) is refused by name the same way, before a path is built from it | At `init`, no appliance directory survives, because a config with an unknown model could never build; at `build`, `iso` or `kernel`, the existing appliance survives unchanged and nothing is built |
| AC-4 | A config whose `image.arch` differs from the architecture its model states. A missing or empty `image.arch`, and one Ze builds no kernel for (`riscv64`), differ too. At `init --config` a missing or empty one is filled before `Validate` (AC-34), so it reaches this refusal at `build`, `iso` and `kernel` only | `init`, `build`, `iso` and `kernel`, the four commands that call `Validate` today, exit non-zero with an operator error that names the config file, both values and the model; a missing or empty value is named as not set. It says that an image of the wrong architecture would not start on the box, and that naming another model is the other repair. Its last line is the edit: `fix: set image.arch to "<the model's architecture>" in <config file>`. `Validate` compares with the model before today's check of `image.arch`, so the text of that check, which advises this host's architecture, is never printed for such a config | A config whose architecture agrees survives; so does any supported architecture under a model that states none (`generic`). With `generic` or no model, a missing or unsupported `image.arch` keeps today's text, because no model gives a better answer |
| AC-13 | `ze-host appliance kernel` and `ze-host appliance iso` for an appliance whose config holds a model and no profile | `kernel` builds the installer kernel profile the model states, and `iso` with no `--kernel` puts the kernel of that profile into the ISO, also when a `qemu` kernel is in the cache | An explicit `--profile` or `image.kernel-profile` survives and wins. A config written by `init --model` on the interactive path holds no profile and never the `qemu` default (AC-1), so the default cannot win over the model there, and the profile is read from the model file at each command: after the model file's profile is changed, the next `kernel` of that appliance builds the new one, and the next `iso` takes it, with no edit of its config |
| AC-14 | `init` with no `--model`, run from a directory that holds no model directory, as the appliance fixtures do | The appliance is created as today | No survivor question: a config with no model never reads the directory |
| AC-16 | A command that needs a named model, run from a directory that holds no model directory: `init --model box-a lab`, `init --config` with a file that names a model, `build`, `iso` or `kernel` of an appliance whose config names one, and `model show box-a` (`spec-onie-1-hardware-model.md`, AC-25) | Every one gives the same refusal: an operator error, exit non-zero, that names the model directory it looked for, says that it was not found and that the command needs it for the facts of `box-a`, and says to run the command from the Ze source tree, as the image build's own refusals do (`checkGokHost` and `goDirective`). It does not call the name unknown, because no file was read. At `build`, `iso` and `kernel` it names the appliance's config file and `image.model` too. Its last line is the operator's own command, with the options and names given, in a form that names the same files when it is run from the source tree: `fix: ./bin/ze-host appliance --dir <base> init --model box-a lab`, `fix: ./bin/ze-host appliance --dir <base> build lab`. `<base>` is the absolute base directory of the run, printed whether `--dir` was given or not, as the repairs of `iso` print it today. An option whose value is a file path is printed with the absolute path (`--config`, `--cert` and `--key` of `init`; `--kernel`, `--initrd`, `--output` and a `--builder` that holds a slash, of `iso`). `-` for standard input, a `--builder` found on `PATH`, and `--image`, a file name inside the appliance directory, are printed as given. Every word is quoted for a shell (`shellArg`). `model show` reads no base directory and no file operand, so its line has none: `fix: ./bin/ze-host appliance model show box-a` | At `init`, no appliance directory survives. At `build`, `iso` or `kernel`, the existing appliance survives unchanged and nothing is built. A config with no model, or `generic`, is not refused (AC-14) |
| AC-20 | `./le cli grammar` over the checkout after this work | No F4 finding for `appliance init`, and the ledger it prints holds no `appliance init` entry: the six flags `runInit` parses are each declared once in `register.go`, and each declared flag is one `runInit` parses. Before the declaration, with `--model` parsed, the same run reports F4 for `appliance init` `--model` | The other appliance paths' ledger entries survive unchanged, because this work touches no other path's flags |
| AC-31 | The file of the model an appliance names is malformed, at `init`, `build`, `iso` and `kernel` | The command exits non-zero with that file's error, as `spec-onie-1-hardware-model.md` AC-9 words it: the model file, the key and the accepted form, with the last line `fix: ./bin/ze-host appliance model list`. At `build`, `iso` and `kernel`, and at `init` when a `--config` file names the model, the first line names the config file and `image.model` too. It never calls the model unknown | As for AC-3: no appliance directory at `init`; the existing appliance unchanged, and nothing built, at the other three |
| AC-32 | An appliance names a model, and the model directory exists and cannot be read, at the same four commands | The command exits non-zero with the registry's error for the directory (`spec-onie-1-hardware-model.md`, AC-26): the directory and the system's error, with its `fix:` line, and the config file named as in AC-31. It does not call the model unknown, the directory absent, or the appliance `generic` | As for AC-31. A config with no model, or `generic`, survives, because it reads no directory |
| AC-33 | The named model's file is well-formed and another model's file is malformed, at the same four commands | The command prints the other file's error once on stderr and goes on: `init` creates the appliance, `build` and `kernel` build, and `iso` writes the ISO, with the exit code they have without the bad file. `build --all` prints it once for each appliance that names a model | Every command that does not need the bad file survives it, because one bad file must not stop the other boxes |
| AC-34 | `init --config file.json` with `--model box-a`, for a file that leaves fields out or states them; and the same file with `image.model` in it and no `--model` | A field the file states is the operator's and is written as stated, and an `image.arch` that differs from the model's is refused (AC-4). An `image.model` the file leaves out is set to the model `--model` names. An `image.arch` the file leaves out is filled from the named model, whether the flag or the file names it. An empty string counts as left out for both, because the decoder cannot tell the two apart. An `image.kernel-profile` the file leaves out stays empty (AC-13). With `--model generic`, or a file that states `generic`, a missing architecture is refused as today, because `generic` states none. `--model box-a` with a file that states `generic`, and `--model generic` with a file that states `box-a`, are refused as two different names (AC-1) | Every other field of the file survives as stated, and a missing one `Validate` needs is refused as today, because a model states no such field. With no model named, the `--config` path is today's |
| AC-35 | `init --managed --config file.json lab` | The written config holds `"managed": true`, whatever the file states, and `appliance show lab` prints fleet mode. A `--managed` that is given wins over the file, `--managed=false` too: a `false` in a file is what `init` writes into every unmanaged config, so it cannot be read as a choice against the flag. Before this work the flag was dropped with no word | With no `--managed`, the file's value survives. `init --managed` with no `--config` works as today |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Creates an appliance for a box by naming its model | `init --model` -> registry -> config -> `show` | `test/appliance/appliance-model-init.ci`, `test/appliance/appliance-model-in-show.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestValidateRefusesArchAgainstModel` | `internal/appliance/config_test.go` | AC-4: `Validate` answers the model failure with both values, for the other supported architecture, for a missing and for an empty `image.arch`, and for `riscv64`, and never today's text; the same config with the model's architecture passes, and either supported architecture passes with `generic`. As the control for the order, a missing `image.arch` and `riscv64` with `generic`, and with no model, give today's text, pinned as a literal | |
| `TestValidateRefusesAnUnknownModel` | `internal/appliance/config_test.go` | AC-3: an appliance is created with `init --model` for a model the test writes, and the test then renames the model file. `Validate` answers a model failure that holds the old name and the known names, `generic` first and the renamed one among them. `build`, `iso` and `kernel` of that appliance each exit non-zero, and stderr of each holds the config file's path, the field `image.model`, the old name, why nothing is built, the known models, the edit of the field, and the last line `fix: ./bin/ze-host appliance model list`. None holds `iso --check`. Nothing is built and the appliance directory is unchanged. A model named `../x` is refused with no path built from it | |
| `TestModelRefusalsOfEachCommand` | `internal/appliance/config_test.go` | AC-4, AC-16, AC-31 and AC-32, one case for each of the four failures at each of `init`, `build`, `iso` and `kernel`, through the command's own function: exit non-zero, the config file's path where the config names the model, the text of the AC, and its exact last line. A malformed own file never gives "unknown", and an unreadable directory (a regular file in its place) never gives "not found". The case of AC-4 runs a second time at `build`, `iso` and `kernel` with `image.arch` missing. Control: with the failure repaired, the refusal is gone. A refusal of `Validate` that is not about a model (an `ssh.port` out of range) keeps today's text at each command, pinned as a literal; `spec-onie-1-model-console-and-iso.md` (its AC-15) later changes the `iso` literal and no other | |
| `TestAnotherMalformedModelStopsNothing` | `internal/appliance/config_test.go` | AC-33: beside the bad file, `init` creates the appliance, `kernel` serves the cached kernel, `resolveISOInput` answers its input, and `Validate` passes at `build`; stderr holds the bad file's error exactly once for each command | |
| `TestGenericModelLeavesBuildInputsUnchanged` | `internal/appliance/config_test.go` | AC-2, on amd64 and on arm64: the bytes `init` writes for a fixed input with no model are equal to a literal taken from the code before this work. For that config the installer kernel profile is the literal `qemu`, a stated `hardware` stays `hardware`, `iso` selects the kernel path of the literal profile, and the architecture is the literal one. The same values hold with `image.model` set to `generic`. Expected values are literals in the test, never computed by the code under test | |
| `TestInitModelReplacesTheDefaultArchAndProfile` | `internal/appliance/cmd_init_test.go` | AC-1: on the `DefaultConfig` path `--model` writes the model's architecture and an empty `image.kernel-profile`, never the model's profile or `qemu`, and with no `--model` the defaults are written as today and the file holds no `image.model` key (AC-2) | |
| `TestInitModelAgainstTheConfigFileModel` | `internal/appliance/cmd_init_test.go` | AC-1: `--model` with a `--config` file whose `image.model` names the same model is accepted; another model is refused naming both and the edit of `image.model`, its last line is the command without `--model` with the absolute base directory and `--config` path, given relative in the test, and no appliance directory is left; a file that states `generic` is refused with `--model box-a`, and one that states `box-a` with `--model generic` | |
| `TestInitModelFillsWhatTheConfigFileLeavesOut` | `internal/appliance/cmd_init_test.go` | AC-34: with `--model` for an arm64 model, a file with no `image.arch` and no `image.model` gets both, its profile stays empty, and every other field is as stated; a stated `image.arch` that agrees is kept, and one that differs is refused; a stated profile is kept; a file that names the model itself, with no `--model`, gets the architecture; a file with no `image.arch` is refused as today with `--model generic` and with no model. Each case with no `image.arch` runs a second time with `image.arch` set to an empty string, and gives the same result | |
| `TestInitManagedWithAConfigFile` | `internal/appliance/cmd_init_test.go` | AC-35: `--managed` with a file that states `false`, and with one that leaves the key out, writes `true`; `--managed=false` with a file that states `true` writes `false`; with no flag each file's value is kept | |
| `TestInitBatchRefusesAnotherFlag` | `internal/appliance/cmd_init_test.go` | AC-1: `--batch` with `--model`, with each other `init` flag and with a name, exits non-zero before the manifest is read and names the flag or the name, and its last line is `--batch` alone, with the absolute base directory and the absolute path of a manifest given relative; `--batch` alone initializes the manifest as today | |
| `TestConfigWithoutModelReadsNoModelDirectory` | `internal/appliance/config_test.go` | AC-14, AC-2 | |
| `TestNamedModelWithoutDirectoryIsRefused` | `internal/appliance/config_test.go` | AC-16: the failure names the directory and does not call the model unknown; the last line repeats the operator's command with its options, for `init`, `build`, `iso`, `kernel` and `model show`. Each runs through `Run` with a relative `--dir`, `init` with a relative `--config` path that holds a space too, and `iso` with a relative `--kernel`: the line holds the absolute, quoted paths. A run with no `--dir` prints the base directory it resolved. `--config -` and `--image` stay as given, and the line of `model show` holds no `--dir` | |
| `TestISOUsesTheModelKernelProfile` | `internal/appliance/cmd_iso_test.go` | AC-13 at `iso`: the test caches one installer kernel for `qemu` and one for each of two other profiles, and writes a model that states the first of the two. For an appliance of that model with an empty `image.kernel-profile`, the kernel path `resolveISOInput` answers is the cached kernel of the model's profile; after the test changes the profile in the model file, it is the other one, with the config unchanged. A stated `image.kernel-profile` wins. Without the accessor every case answers the `qemu` kernel | |
| `TestKernelCommandUsesTheModelProfile` | `internal/appliance/cmd_kernel_test.go` | AC-13: for an appliance `init --model` created, `kernel` selects the profile the model file states; after the test changes that profile in the model file, the next `kernel` selects the new one with the appliance config unchanged; a stated `image.kernel-profile` and `--profile` each win over the model's. `kernel --help` names the model among the defaults of `--profile` | |
| `TestTheRealCheckoutPassesAndWasRead` (existing) | `internal/le/cli/grammar/cligrammar_test.go` | AC-20: runs the `./le cli grammar` checker over the real checkout under the unit stage, so CI refuses an undeclared `appliance init` flag | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | This spec adds no numeric input: `image.model` is a name, validated by the registry's name rule (`spec-onie-1-hardware-model.md`) | N/A | N/A | N/A |

### Functional Tests

Each `.ci` below is written and iterated in `test/draft/appliance/` and promoted to `test/appliance/` once it is green and has been seen red (`ai/rules/testing.md`). Each runs from a scratch directory and writes its own model directory under that root (`kernel-profiles.md`, Traps).

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `appliance-model-init` | `test/appliance/appliance-model-init.ci` | Naming a model at init writes the model's name and architecture into the config, and no installer kernel profile, which stays in the model file | |
| `appliance-model-unknown` | `test/appliance/appliance-model-unknown.ci` | An unknown model is refused with the list, `generic` first, and the last line `fix: ./bin/ze-host appliance model list` | |
| `appliance-model-no-directory` | `test/appliance/appliance-model-no-directory.ci` | AC-16: from a scratch root with no model directory, `init --model box-a lab` exits non-zero, names the directory and the Ze source tree, ends with the same command after `fix:`, with `--dir` and the absolute base directory, does not say that the model is unknown, and leaves no appliance directory; `init lab` there succeeds (AC-14) | |
| `appliance-model-arch-mismatch` | `test/appliance/appliance-model-arch-mismatch.ci` | A config contradicting its model is refused through the CLI | |
| `appliance-model-in-show` | `test/appliance/appliance-model-in-show.ci` | AC-1: the test creates `lab` with `--model` and `plain` with no `--model`; `appliance show lab` prints a model line naming the model beside the `arch:` line, and `appliance show plain` prints it as `generic`, which pins what an absent `image.model` prints | |
| `appliance-model-batch-refused` | `test/appliance/appliance-model-batch-refused.ci` | AC-1 at the entry point: `ze-host appliance init --batch <file> --model box-a`, where `<file>` is a valid manifest the test writes, so that a regression that dropped the flag would initialize the manifest and exit 0. It expects exit non-zero, stderr naming `--model` and saying that a batch entry carries no such field, the `--batch` run alone as the last line, and no appliance directory left. It runs with no model directory and asserts that AC-16's refusal text is absent, so it cannot pass for the wrong reason | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol and no peer.

## Files to Modify
- `internal/appliance/config.go` - `image.model`, the typed model failures of `Validate`, the one function that turns a model failure into an operator error from the config path and the command (`model show` of `spec-onie-1-hardware-model.md` gives the refusal of AC-16 through it too), the helper that writes the operator's command with the absolute base directory and absolute, quoted file paths (AC-16, and the two refusals of AC-1), the comparison with the model before the check of `image.arch` (AC-4), and the model-aware accessor of the installer kernel profile (a stated `image.kernel-profile`, else the model's, else `qemu`)
- `internal/appliance/cmd_init.go` - the `--model` flag of `runInit`, with its row in the options of `init --help` ("Hardware model of the box; `appliance model list` prints the names") and the example `--model <model>` before the example appliance name, which spells no shipped model (D-13); on its `DefaultConfig` path the model's architecture in place of amd64 and an empty `image.kernel-profile` in place of `qemu`; on the `--config` path the refusal of a `--model` that names another model than the file's, the fields filled as AC-34 says, and `--managed` applied (AC-35); model refusals through the function of `config.go`; the refusal of `--batch` beside any other flag or a name, before `runInit` returns into `runBatchInit`. `promptConfig` asks nothing about a model, and a batch entry gains no model key
- `internal/appliance/cmd_build.go` - `buildOne` sends a `Validate` error through the function of `config.go`, and prints the errors of other model files
- `internal/appliance/register.go` - one `registry.RegisterCommandFlags` call for `appliance init`, declaring the six flags `runInit` parses, beside the existing `appliance kernel` call
- `internal/le/cli/grammar/flagdebt.go` - the `appliance init` entry of `flagDeclarationDebt` is deleted
- `internal/appliance/cmd_kernel.go` - the installer profile through the accessor; model refusals and other files' errors as in `buildOne`; the help text of `--profile`, in the flag declaration and in the options of `kernel --help`, which today says the default comes "from appliance config or target default": it comes from the appliance config, else from its hardware model, else from the target default
- `internal/appliance/cmd_iso.go` - `resolveISOInput` takes the installer profile through the accessor; model refusals and other files' errors as in `buildOne`. `runIso` hands on the options it was given, in `isoOptions`, for the last line of AC-16; how it prints an error is not changed, because the operator error already holds the config path and its own fix
- `internal/appliance/cmd_show.go` - the model line of the summary
- `docs/architecture/appliance/hardware-models.md` - the opening, which says that the builder has no hardware-model input yet, says instead that `init --model` and `image.model` are that input, and what each command takes from it. The description of the file format, the registry and the shipped models is `spec-onie-1-shipped-models.md`'s
- `docs/architecture/appliance/README.md` - the row of `hardware-models.md` loses its "(planned)" note
- `docs/architecture/appliance/builder.md` - in "Appliance builder", the sentence "The named appliance's `image.kernel-profile` selects its installer kernel." gains the case of an empty field (AC-13), and the page gains the model as an input of the appliance config, with a sentence that `Validate` reads the model directory when the config names a model, so `init`, `build`, `iso` and `kernel` of such an appliance run from the Ze source tree, and reads no directory otherwise
- `docs/architecture/appliance/kernel-profiles.md`, "Go owns the guarantee" - the sentence "For a named appliance, `image.kernel-profile` selects the installer profile." gains the model's profile as the case of an empty field
- `docs/architecture/appliance/build-artifacts.md`, "The runtime kernel the appliance image boots" - the sentence on the refusal of the appliance config's `image.arch` gains the case of a config whose model states an architecture: it ends with the model's architecture to set, and not this host's (AC-4)
- `docs/architecture/appliance/command-provider.md` - the opening sentence gains that the development tooling and tests that import the package are edited with it, named as a class and not as a list
- `docs/guide/appliance.md` - naming a model at init; its examples write `<model>` and point at `ze-host appliance model list`, and spell no shipped model's name, so a rename makes no example wrong (D-13)
- `docs/guide/command-reference.md` - `init --model`, `init --managed` beside `--config`, and the `--batch` refusal beside another flag, with `<model>` as the example

## Files to Create
- `internal/appliance/cmd_model.go` - created by `spec-onie-1-hardware-model.md`, which lands first; this spec makes `model show` give the refusal of AC-16 through the function of `config.go`
- `test/appliance/appliance-model-init.ci`, `appliance-model-unknown.ci`, `appliance-model-no-directory.ci`, `appliance-model-arch-mismatch.ci`, `appliance-model-in-show.ci`, `appliance-model-batch-refused.ci`, each drafted in `test/draft/appliance/` and promoted

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | The appliance config is the builder's own JSON, not daemon config |
| YANG validation constraints | N-A | Same reason; validation is in `config.go` `Validate` |
| YANG custom validators | N-A | Same reason |
| CLI commands/flags | Yes | `cmd_init.go` (`--model`), `register.go` (the `appliance init` flag declaration) |
| CLI grammar (keyword before value) | Yes | `ai/rules/cli.md` and `root-namespace-grammar.md`, feeder 7: the `ze appliance` surface is offline tooling, where a flag is legal, and every offline flag is declared through the flag registry. `./le cli grammar` proves it in the wiring phase (AC-20) |
| Editor autocomplete | N-A | Not a daemon config leaf; shell completion offers the declared flags |
| Functional test for new RPC/API | Yes | the six `.ci` files of Files to Create |
| Pipe completeness | N-A | Offline tooling with no pipe |
| Env var registration | No | No environment variable is added |
| Doctor check for runtime dependencies | No | The model directory's check is `spec-onie-1-hardware-model.md`'s |
| Doctor code per problem class | No | The refusals of this spec are command errors with their fix; the registry's problem class is that spec's `doctor-appliance-model` |
| Prometheus counters/metrics | N-A | Build-host tooling exports no metrics |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | `features/installation.md` gains the hardware model input in `spec-onie-1-shipped-models.md` |
| 2 | Config syntax changed? | No | The daemon config is untouched |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | No | No RPC |
| 5 | Plugin added/changed? | No | No plugin |
| 6 | Has a user guide page? | Yes | `docs/guide/appliance.md` |
| 7 | Wire format changed? | No | No wire |
| 8 | Plugin SDK/protocol changed? | No | Untouched |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC |
| 10 | Test infrastructure changed? | No | The `.ci` files use the existing appliance suite |
| 11 | Affects daemon comparison? | No | Not a daemon feature |
| 12 | Internal architecture changed? | Yes | `builder.md`, `build-artifacts.md`, `kernel-profiles.md`, `command-provider.md`, `hardware-models.md`, the appliance `README.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | `ze appliance` is outside the daemon command registry |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors`; the pages of row 12 carry them |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/appliance.md` examples of `appliance init` |

## Design presentation

### What changes

`ze-host appliance init --model <model> lab` writes a config whose
architecture comes from the model, and every command that needs the installer
kernel profile reads it from the model file, so the profile is stated once and
a correction there reaches every appliance of that model. Later commands
refuse a config whose architecture contradicts its model or whose model is
unknown; an explicit installer profile overrides the model's. An appliance
with no model is `generic`: its config and build inputs are today's.
`appliance show` prints the model. The flags of `appliance init` are declared,
so shell completion offers them, and `init --batch` refuses a flag or a name
beside it instead of dropping it.

### Before and after

1. Creating an appliance for a box that has a model. Before: the operator writes a JSON file setting the architecture and kernel profile and passes it with `--config`. After: `ze-host appliance init --model <model> lab`, with a name `ze-host appliance model list` prints.
2. An unknown model. After: `init --model s4048` exits non-zero, says the model is unknown, lists the known names, and ends with `./bin/ze-host appliance model list`. An appliance created with a model whose file is later renamed: `ze-host appliance build lab` exits non-zero, names `lab`'s config file, its field `image.model` and the old name, says the builder takes the box's facts from the model and so builds nothing, lists the known models, says to set the field to one of them or to remove it for `generic`, and ends with `./bin/ze-host appliance model list`. Nothing is built and the appliance is left as it was (AC-3).
3. `init --batch` beside another flag or a name. Before: `ze-host appliance init --batch manifest.json --managed`, or the same with `--config`, `--cert`, `--key` or a name, initializes every appliance of the manifest and exits 0, and the other flag or the name is dropped without a word. After: the command exits non-zero before it reads the manifest, names the flag (or the name), says that a batch entry carries no such field, so an appliance that needs one is created with its own `init`, and ends with `fix: ./bin/ze-host appliance --dir <base> init --batch <manifest>`. No appliance directory is left. `init --batch manifest.json` alone works as today.
4. `appliance show lab`. After: a `model:` line beside `arch:`, `generic` for an appliance with no model.
5. `init --managed --config file.json lab`. Before: the appliance is created unmanaged when the file does not say otherwise, and the flag is dropped without a word. After: it is created managed (AC-35).
6. `init --model <model> --config file.json lab`, for a file with no architecture. After: the config takes the architecture from the model; without a model, the file is refused as today (AC-34).
7. Any command that needs a named model, run outside the Ze source tree. After: it names the model directory it did not find and gives the same command to run from the source tree, with `--dir` and every file path absolute, so the command finds the same files there (AC-16).
8. A config that names a model and holds a missing or wrong architecture. After: `ze-host appliance build lab` names the config file, the value and the model, and ends with `fix: set image.arch to "<the model's architecture>" in <config file>`. It never advises this host's architecture, as it still does for an appliance with no model (AC-4).

### Who builds a model refusal

`Validate` knows which model fact is wrong and does not know the config file's
path or the command. So the work is split:

| Layer | What it does |
|-------|--------------|
| The registry | Answers the model, or one typed failure: unknown name, no directory, unreadable directory, malformed own file. Beside a model it answers the errors of the other files |
| `Validate` | Adds one failure of its own, an architecture that contradicts the model, a missing or unsupported one included, and returns the failure as it is. It compares before today's check of `image.arch` |
| One function in `config.go` | Takes the error, the config path (none for `init --model` with no file, and for `model show`) and the operator's command, written as AC-16 states. It answers an operator error whose problem line holds the path and the field, and whose fix is the one the AC states. An error that is not a model failure comes back unchanged |
| `runInit`, `buildOne`, `runKernel`, `resolveISOInput` | Print, or return, that operator error with no wrapper; for any other error they keep today's prefix |
| `runIso` | Finds the operator error in the chain and prints it whole. It would print only the inner error of a wrapped one, which is why the path is inside the error and not before it |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Copy the model's profile into `image.kernel-profile` at `init` | A copy would read as the operator's explicit choice to every later command, and no check compares it with the model, so a corrected model would never reach an existing appliance (`ai/rules/principles.md`, "declared once") |
| Add `--model` to the `appliance init` ledger entry | It grows the debt the ledger exists to pay down; declaring the six flags deletes the entry |
| Let `--batch` keep dropping flags and add a model key to the batch manifest | The manifest's entries carry per-appliance identity only; a model is set with `--model` or `--config` on a single `init` |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | None in this spec | The choices of the set are in `spec-onie-1-shipped-models.md` | - |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- `--model` exists on `runInit` and reaches the registry
   - Tests: `appliance-model-init.ci`, `appliance-model-unknown.ci`
   - Files: `cmd_init.go`, `config.go`, `register.go` (the `appliance init` flag declaration), `internal/le/cli/grammar/flagdebt.go` (the entry deleted), `command-provider.md` (the opening sentence corrected, in the phase that edits `register.go`, whose `// Design:` page it is)
   - Verify: both tests fail because the config does not carry the model. `./le cli grammar`, owed to the main thread, is the proof of the flag declaration, and its exit code alone is not, because a ledger entry left behind only prints `FIXED, delete this entry`. Red before: with `--model` parsed and not yet declared, it reports F4 for `appliance init` `--model`. Green after: no F4 finding and no `appliance init` entry in the ledger it prints
2. **Phase: The model in the config** -- defaults, the refusals, `generic`, the accessor, the show line
   - Tests: `TestValidateRefusesArchAgainstModel`, `TestValidateRefusesAnUnknownModel`, `TestGenericModelLeavesBuildInputsUnchanged`, `TestInitModelReplacesTheDefaultArchAndProfile`, `TestInitModelAgainstTheConfigFileModel`, `TestInitBatchRefusesAnotherFlag`, `TestConfigWithoutModelReadsNoModelDirectory`, `TestNamedModelWithoutDirectoryIsRefused`, `TestKernelCommandUsesTheModelProfile`, `TestISOUsesTheModelKernelProfile`, `TestModelRefusalsOfEachCommand`, `TestAnotherMalformedModelStopsNothing`, `TestInitModelFillsWhatTheConfigFileLeavesOut`, `TestInitManagedWithAConfigFile`, `appliance-model-init.ci`, `appliance-model-no-directory.ci`, `appliance-model-arch-mismatch.ci`, `appliance-model-in-show.ci`, `appliance-model-batch-refused.ci`. The literals of `TestGenericModelLeavesBuildInputsUnchanged` are taken, and the test seen green, before `config.go` changes
   - Files: `config.go`, `cmd_init.go`, `cmd_build.go`, `cmd_kernel.go`, `cmd_iso.go`, `cmd_model.go`, `cmd_show.go`, `builder.md`, `build-artifacts.md`, `kernel-profiles.md`, `hardware-models.md`, the appliance `README.md`, `docs/guide/appliance.md`, `docs/guide/command-reference.md`
   - Verify: the phase's tests pass

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | The user story has a working path |
| Correctness | `generic` reproduces today's config bytes and build inputs exactly; a contradiction names both values; the accessor never answers `qemu` for a model it cannot load |
| Naming | JSON key is `model` |
| Data flow | `Validate`, `init` and the accessor resolve the model through the registry only |
| Operator errors and doctor codes | Each refusal is an operator error ending in its fix, printed through `kernelbuilder.HostDriver` |
| Rule: registration | No switch, list or help string names a model |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `--model` at init | `./le test functional appliance` runs `appliance-model-init` |
| The `appliance init` flag declaration | `./le cli grammar` reports no F4 finding for `appliance init`, and its printed ledger holds no `appliance init` entry |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | `image.model` is resolved through the registry, whose name rule keeps a path inside the model directory |
| Error leakage | A refusal names the config file and the field, nothing else of the config |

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
| A model's installer kernel profile is declared once, in the model file: `init --model` leaves `image.kernel-profile` empty, and the accessor answers a stated profile, else the model's, else `qemu` | Copying the model's profile into the config at `init` | A copy would read as the operator's choice and never follow a corrected model. The architecture stays copied because commands that load no model read it, and `Validate` compares the copy with the model |
| `--batch` refuses any other flag and a name | Dropping them, as today | A dropped flag is a silent wrong answer (`ai/rules/principles.md`) |
| The six `appliance init` flags are declared and the ledger entry deleted | Adding `--model` to the entry | The ledger records debt to pay, never an allowlist |

## Known Limitations
- `appliance show` and `appliance list` do not validate: after a model file is renamed, `show` still prints the old name on its `model:` line until the field is edited, and `list` prints no model.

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
- [ ] AC-1, AC-2, AC-3, AC-4, AC-13, AC-14, AC-16, AC-20 and AC-31 to AC-35 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/appliance/`, `./le test unit pkg path ./internal/le/cli/grammar/`, `./le test functional appliance` and `./le cli grammar`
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
- [ ] Boundary tests for all numeric inputs (N-A: none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: no protocol)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove` the spec's path only, in the same `./le commit create` script

## Implementation Summary

Logs are in `tmp/session/2026-12-24-111219/scratch/`. "Red log" is
`job-onie-settings-b01e6d49.log`, where each test failed with one part of the
code broken. "Fixes log" is `job-onie-fixes-f45ce346.log`: the whole
`internal/appliance` package green on 2026-12-24 with the fixes of Run 2 ("exit
0, 1 package ok", 311.284s), and each test of the review's fixes red with its fix
broken. An earlier run of the package failed nine tests outside this spec because
its temp directory path was too long. Lint findings were fixed after the fixes
log, in `config.go`, `cmd_iso.go` and `cmd_kernel_test.go`. "Draft log" is
`job-onie-drafts-288e00ce.log` with one `draft-<name>.log` for each build: the
six `.ci` files pass on `ze` built from the tree, and each fails on a build with
its part of the code broken. They were promoted after that run.

### What Was Implemented
- `internal/appliance/config.go`: `image.model`; `resolveModel` and `checkArchAgainstModel`, called by `Validate` before its own check of `image.arch`; `installerKernelProfile`, the accessor; `modelRefusal`, which words every model refusal; `operatorCommand` and `givenOptions`, which write the operator's command; `reportOtherModels`.
- `internal/appliance/cmd_init.go`: `--model` (`initModel`), `--managed` beside `--config`, `checkBatchAlone`, `checkInitWords`.
- `cmd_build.go` `buildAppliance`, `cmd_kernel.go` `runKernel`, `cmd_iso.go` `resolveISOInput`: refusals through `modelRefusal`; the last two take the profile from the accessor. `cmd_show.go`: the `model:` line. `cmd_model.go`: `model show` gives the refusal of AC-16 through `modelRefusal`.
- `register.go` declares the six flags of `appliance init`, and `internal/le/cli/grammar/flagdebt.go` loses that entry.

### Bugs Found/Fixed
- The closing review found that `build` told the operator to set this host's architecture for an appliance whose model has another one (code-2), and that `iso` printed a kernel command without `--dir` (code-1). `TestBuildOfAModelNeverAdvisesTheHostArch` and `TestISONamesTheKernelCommandOfItsAppliance` cover them.
- The second review found that `kernel <name>` advised a kernel of this host's architecture (run2-1), and that `build` printed a command the other host could not run (run2-2). `TestKernelOfAnApplianceNeverAdvisesTheHostArch` and `TestBuildOfAModelNeverAdvisesTheHostArch` cover them.

### Documentation Updates
- `docs/architecture/appliance/`: `README.md`, `builder.md`, `build-artifacts.md`, `command-provider.md`, `hardware-models.md`, `iso-installer.md`, `kernel-profiles.md`; `deploy/appliance/models/README.md`. Anchors added: `config.go` (`checkArchAgainstModel`, `modelRefusal`, `installerKernelProfile`), `cmd_init.go` (`runInit`, `initModel`), `cmd_iso.go` (`resolveISOInput`), `cmd_kernel.go` (`forModel`, `forConfig`).
- `./le doc consistency check` and `./le doc index check` name no page of this spec. The first refuses `cmd_iso.go` and `cmd_kernel.go`, with 1052 and 1021 lines, for more than 1000. `cmd_iso.go` had 1027 before this spec.
- Wiki pages left behind until the next wiki sync: `command-reference.md` (its `ze appliance init` section) and `appliance.md` (its command table and its `image.kernel-profile` sentence) do not name `--model`. Found with a search for `appliance init`, `appliance model` and `kernel-profile`.

### Public Pages
| Page | What the change does to it | Updated by |
|------|----------------------------|------------|
| `docs/guide/appliance.md` | names a model at `init`, the profile of an empty field, the command table, the `--batch` refusal, and what the refusals on a host of another architecture end with | commit A |
| `docs/guide/command-reference.md` | gains `ze appliance init`; its model section no longer says that no build reads a model | commit A |
| `docs/guide/ze-install.md` | still right: it tells the operator to set `image.kernel-profile`, which wins over a model | not edited |
| `website/use-cases/appliance-lifecycle/index.md` | still right: its `init --config <file> <name>` has the options first | not edited |
| Comparison pages | `docs/comparison.md` and `website/compare/bgp.md` do not mention the subject. The cells of `website/data/comparisons/nos.json` that name installer kernel profiles are still right | not edited |

### Deviations from Plan
- `init` refuses anything after the appliance name (`checkInitWords`), an empty `--batch` and an empty `--model`. The spec names none of the three. Each was ignored or read as absent, which is the silent drop that AC-1 ends for `--batch`.
- The hint of `iso` for a missing installer kernel names `appliance --dir <base> kernel <name>`, not `kernel --profile <profile>`. That command builds the profile and the architecture of the appliance.
- `build` of an appliance with a model gets a refusal of its own when this host cannot build its runtime kernel (`forModel`, `cmd_kernel.go`). AC-4 names the text of `Validate` only. It ends with the `export`, `import` and `build` commands, and names a config-base file outside the appliance directory, which an archive does not hold.
- `kernel <name>` for the installer target gets a refusal of its own when this host cannot build the kernel of the config's architecture (`foreignInstallerKernelError.forConfig`), with a model or without one. Its command states the architecture and the profile and no appliance name, so the other host needs no copy of the appliance. `kernel --arch` keeps its text, with a name or without one.
- The ISO tests of AC-13 and AC-16 are in a new file, `cmd_iso_model_test.go`.
- `iso-installer.md` and `deploy/appliance/models/README.md` were edited beyond the plan, because each said that no build reads a model.
- Commit A also carries `internal/component/command/grammar/flags.go`: four comments name the rule point that survives. `TestEveryPointBindingOnTheFlagCheckerResolves` was red at `HEAD` without it, by the main thread's account.
- The umbrella still lists this spec as `ready`: that list is in its `## Task`, which Thomas's approval covers, so it is left as the closure of `spec-onie-1-hardware-model` left it.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `build` kept the advice to set `image.arch` to this host's architecture for an appliance with a model | `Validate` refuses that value for a model of another architecture, so the two refusals sent the operator in a circle | closing review, reading every refusal after `Validate` | code-2, fixed with a test |
| approach | The new hint of `iso` left out `--dir` | The appliance is found under the base directory of the run, so the printed command failed for a run with `--dir` | closing review | code-1, fixed with a test |
| approach | `build-artifacts.md` kept `init <name> --config <file>` | `init` now refuses options after the name | closing review, search for the old order | doc-1, fixed |
| approach | The fix of code-2 stopped at `build` | `kernel <name>`, where the hint of code-1 sends the operator, gave the same wrong advice through `kernelbuilder.CheckArch` | second review | run2-1, fixed with a test |
| approach | The new refusal of `build` printed a command for the other host with this host's base directory | That host holds neither the directory nor the appliance | second review | run2-2, fixed; the test pins the whole text |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| `image.model`, set by `--model` or `--config`; absent reads as `generic` | Done | `config.go` `ImageConfig`, `namesNoModel`; `cmd_init.go` `initModel` | |
| The architecture is filled, the profile stays in the model file | Done | `initModel.replaceDefaults`, `initModel.fillConfig`, `installerKernelProfile` | |
| `Validate` refuses at four commands, worded by one function | Done | `checkArchAgainstModel`, `modelRefusal` | |
| `appliance show` prints the model | Done | `cmd_show.go` `runShow` | |
| `--batch` alone, `--managed` beside `--config`, six flags declared | Done | `checkBatchAlone`, `runInit`, `register.go` `init` | |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestInitModelReplacesTheDefaultArchAndProfile`, `TestInitModelAgainstTheConfigFileModel`, `TestInitBatchRefusesAnotherFlag`, `TestInitRefusesAnEmptyBatch`, `appliance-model-init.ci`, `appliance-model-in-show.ci`, `appliance-model-batch-refused.ci` | |
| AC-2 | Done | `TestGenericModelLeavesBuildInputsUnchanged`, `TestConfigWithoutModelReadsNoModelDirectory` | |
| AC-3 | Done | `TestValidateRefusesAnUnknownModel`, `appliance-model-unknown.ci` | |
| AC-4 | Done | `TestValidateRefusesArchAgainstModel`, `TestModelRefusalsOfEachCommand`, `TestBuildOfAModelNeverAdvisesTheHostArch`, `appliance-model-arch-mismatch.ci` | |
| AC-13 | Done | `TestKernelCommandUsesTheModelProfile`, `TestISOUsesTheModelKernelProfile`, `TestISONamesTheKernelCommandOfItsAppliance`, `TestKernelOfAnApplianceNeverAdvisesTheHostArch` | |
| AC-14 | Done | `TestConfigWithoutModelReadsNoModelDirectory`, `appliance-model-no-directory.ci` | |
| AC-16 | Done | `TestNamedModelWithoutDirectoryIsRefused`, `TestNamedModelWithoutDirectoryIsRefusedAtISO`, `appliance-model-no-directory.ci` | |
| AC-20 | Done | `register.go` `init`; no `appliance init` key in `flagDeclarationDebt` | `./le cli grammar check`: "cli-grammar: OK" |
| AC-31 | Done | `TestModelRefusalsOfEachCommand` | |
| AC-32 | Done | `TestModelRefusalsOfEachCommand` | |
| AC-33 | Done | `TestAnotherMalformedModelStopsNothing` | |
| AC-34 | Done | `TestInitModelFillsWhatTheConfigFileLeavesOut` | |
| AC-35 | Done | `TestInitManagedWithAConfigFile` | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestValidateRefusesArchAgainstModel`, `TestValidateRefusesAnUnknownModel`, `TestModelRefusalsOfEachCommand`, `TestAnotherMalformedModelStopsNothing`, `TestGenericModelLeavesBuildInputsUnchanged`, `TestConfigWithoutModelReadsNoModelDirectory`, `TestNamedModelWithoutDirectoryIsRefused` | Done | `internal/appliance/config_test.go` | red log and fixes log |
| `TestInitModelReplacesTheDefaultArchAndProfile`, `TestInitModelAgainstTheConfigFileModel`, `TestInitModelFillsWhatTheConfigFileLeavesOut`, `TestInitManagedWithAConfigFile`, `TestInitBatchRefusesAnotherFlag` | Done | `internal/appliance/cmd_init_test.go` | red log and fixes log |
| `TestKernelCommandUsesTheModelProfile` | Done | `internal/appliance/cmd_kernel_test.go` | red log and fixes log |
| `TestISOUsesTheModelKernelProfile` | Changed | `internal/appliance/cmd_iso_model_test.go` | planned in `cmd_iso_test.go`; red log and fixes log |
| `TestTheRealCheckoutPassesAndWasRead` (existing) | Done | `internal/le/cli/grammar/cligrammar_test.go` | the package failed only `TestEveryPointBindingOnTheFlagCheckerResolves` (`job-unit-pkg-dde7672a.log`), which is green in `job-unit-pkg-dbcc142c.log` after the comment fix |
| The six `.ci` files | Done | `test/appliance/appliance-model-*.ci` | red and green in the draft log; green at the promoted paths in `job-onie-live-5c9be14d.log` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `config.go`, `cmd_init.go`, `cmd_build.go`, `cmd_kernel.go`, `cmd_iso.go`, `cmd_show.go`, `cmd_model.go`, `register.go` | Done | `cmd_model.go` also holds `reportModelDrivers` of `spec-onie-1-runtime-fragment-reader`, which commit A leaves out |
| `internal/le/cli/grammar/flagdebt.go` | Done | |
| The six pages of `docs/architecture/appliance/` | Done | a seventh, `iso-installer.md`, is in Deviations |
| `docs/guide/appliance.md`, `docs/guide/command-reference.md` | Done | other sessions' lines are left out of commit A |
| The six `.ci` files | Done | promoted to `test/appliance/` |

### Audit Summary
- **Total items:** 5 requirements, 13 criteria, 15 planned unit tests, 6 `.ci` tests, 18 planned files other than tests
- **Done:** all but one
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1, the file of the ISO tests

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| An operator names the box, and `init` takes its architecture from the model | functional | `appliance-model-init.ci` reads the written config. Red in the draft log (`break-init-defaults`): the output does not match `"kernel-profile": ""`. `TestInitModelReplacesTheDefaultArchAndProfile` is red in the red log (`break-init-defaults`) |
| A profile corrected in the model file reaches every appliance of the model | unit, through the commands | `TestKernelCommandUsesTheModelProfile` and `TestISOUsesTheModelKernelProfile` change the model file between two runs; red in the red log (`break-kernel-profile`, `iso-today`) |
| A config that contradicts its model is refused, with a fix that works | functional and unit | `appliance-model-arch-mismatch.ci`, red in the draft log (`break-arch`): "expected exit code 1, got 0"; `TestModelRefusalsOfEachCommand`, red in the red log (`break-refusals`) |
| An appliance with no model is built as before | unit against literals taken before the work | `TestGenericConfigBytesBefore` passes on the committed code (`job-onie-drafts-288e00ce.log`, "ok before"), and `TestGenericModelLeavesBuildInputsUnchanged` holds the same literals on the new code |
| `init` drops no option in silence | functional and unit | `appliance-model-batch-refused.ci`, red in the draft log (`break-init-batch`): "expected exit code 1, got 0"; `TestInitManagedWithAConfigFile` and `TestInitBatchRefusesAnotherFlag`, red in the red log (`break-init-managed`, `break-init-batch`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Nothing in scope is left undone. The console and the ISO of a model, and the shipped model files, were always other specs of the set | - | `plan/post-release/features/spec-onie-1-model-console-and-iso.md`, `plan/post-release/features/spec-onie-1-shipped-models.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `./le spec review record spec onie-1-model-in-appliance-config verdict CLEAN rounds 3`, over the files of commit A |
| `./le spec review check` | run with the same files before commit A |
| Rounds | 3. Run 1 by the closing agent, which did not write the code. Runs 2 and 3 by a fresh reviewer, each because the run before it changed code |
| Reviewer lenses used | logic and wiring, every operator error and its fix, security of names and paths, tests, pages |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | ISSUE | The hint for a missing installer kernel left out the base directory | `cmd_iso.go` `resolveISOInput` | `operatorCommand`; `TestISONamesTheKernelCommandOfItsAppliance` |
| code-2 | ISSUE | `build` advised this host's architecture for an appliance whose model has another one | `cmd_build.go` `buildAppliance` | `forModel` in `cmd_kernel.go`; `TestBuildOfAModelNeverAdvisesTheHostArch` |
| doc-1 | ISSUE | A page showed an `init` command that `init` now refuses | `build-artifacts.md`, "The runtime kernel the appliance image boots" | the options go before the name |

### Run 2+ (re-runs until clean)
Run 2, over the three fixes and their tests: two ISSUEs, fixed.

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| run2-1 | ISSUE | `kernel <name>` advised a kernel of this host's architecture, which the appliance cannot use | `cmd_kernel.go` `runKernel` | `foreignInstallerKernelError.forConfig`; `TestKernelOfAnApplianceNeverAdvisesTheHostArch` |
| run2-2 | ISSUE | The command `forModel` printed for the other host named this host's directory and an appliance that host does not hold | `cmd_kernel.go` `forModel` | the `export`, `import` and `build` commands; `TestBuildOfAModelNeverAdvisesTheHostArch` |

Run 2 also noted three weak hints of `iso`. AC-15 of
`spec-onie-1-model-console-and-iso` owns them.

Run 3, over the two fixes: both resolved. It raised two points in the passphrase
code, which this diff does not touch. One separate commit fixes both:

| # | Finding | Where it is fixed |
|---|---------|-------------------|
| run3-1 | `build` of an encrypted appliance stops on any host with no passphrase source, and the refusal names no fix. The commands of run2-2 end there for such an appliance | the refusal of `ResolvePassphrase` |
| run3-2 | The agent of `appliance unlock` hands over a derived key that decrypts nothing | `unlock` and its agent |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/appliance/cmd_iso_model_test.go` | Yes | `ls -la`: 3.2K, Dec 24 11:22 |
| `test/appliance/appliance-model-init.ci`, `appliance-model-unknown.ci`, `appliance-model-no-directory.ci`, `appliance-model-arch-mismatch.ci`, `appliance-model-in-show.ci`, `appliance-model-batch-refused.ci` | Yes | `ls -la test/appliance/`: the six files, 955 bytes to 2.6K. `test/draft/appliance/` is empty |
| `website/changes/fragments/onie-1-model-in-appliance-config.md` | Yes | written by this closure |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `--model` replaces the defaults, a file's other model and `--batch` company are refused, `show` names the model | red log: `break-init-defaults`, `break-init-two-models`, `break-init-batch`; fixes log: none of these tests fails |
| AC-2 | the bytes and the build inputs of a config with no model are unchanged | "ok before" in `job-onie-drafts-288e00ce.log`; red log: `break-generic` |
| AC-3 | an unknown model is refused with the known names | red log: `break-unknown` |
| AC-4 | the model is compared before the check of `image.arch` | read: `Validate` calls `checkArchAgainstModel` first; red log: `break-arch`. `TestBuildOfAModelNeverAdvisesTheHostArch`: green in the fixes log, and red there with `break-foreign-model`, `break-model-transfer` and `break-config-base` |
| AC-13 | `kernel` and `iso` use the profile the model file states now | red log: `break-kernel-profile`, `iso-today`. `TestISONamesTheKernelCommandOfItsAppliance` and `TestKernelOfAnApplianceNeverAdvisesTheHostArch`: green in the fixes log, and red there with `break-iso-kernel-command` and `break-kernel-host-arch` |
| AC-14 | a config with no model reads no model directory | red log: `break-no-directory-read` |
| AC-16 | the refusal repeats the command with absolute paths | red log: `break-absolute-paths` |
| AC-20 | six flags declared, no ledger entry | read: `register.go` lines 59 to 66; `flagDeclarationDebt` has no `appliance init` key. `job-onie-rerun-c633bfaf.log`: "cli-grammar: OK" |
| AC-31, AC-32 | a malformed own file and an unreadable directory are each named | red log: `break-refusals` |
| AC-33 | another model's bad file is printed once and stops nothing | red log: `break-other-malformed` |
| AC-34 | only what the file leaves out is filled | red log: `break-init-fill` |
| AC-35 | `--managed` wins over the file | red log: `break-init-managed` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `appliance init --model` | `test/appliance/appliance-model-init.ci` | Read: it runs `init` and matches the written `appliance.json`. Red and green in the draft log |
| `appliance init --model` with an unknown name | `test/appliance/appliance-model-unknown.ci` | Read: it matches the list and the last line. Red and green in the draft log |
| `appliance show` | `test/appliance/appliance-model-in-show.ci` | Read: one appliance with a model and one without. Red and green in the draft log |
| `appliance init --batch` with `--model` | `test/appliance/appliance-model-batch-refused.ci` | Read: the manifest is valid, so a dropped option would exit 0. Red and green in the draft log |
| `appliance init --model` with no model directory | `test/appliance/appliance-model-no-directory.ci` | Read: it matches the directory and the repeated command. Red and green in the draft log |
| `appliance build` of a contradicting config | `test/appliance/appliance-model-arch-mismatch.ci` | Read: it runs `init` and `build`, and the control that agrees. Red and green in the draft log |
| `appliance iso` | none, by the Wiring Test table | `TestModelRefusalsOfEachCommand` and `TestNamedModelWithoutDirectoryIsRefusedAtISO` run the command; `TestISOUsesTheModelKernelProfile` calls `resolveISOInput` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-8 | confirmed | A search of the non-test files of `internal` and `cmd` for `Image.KernelProfile` finds readers in `config.go` only (`Validate`, `installerKernelProfile`), and writers in `DefaultConfig` and `cmd_init.go` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `command-reference.md`, "ze appliance init": options, precedence, refusals | `cmd_init.go` `runInit`, `initModel`, `checkBatchAlone`, `checkInitWords` | Yes |
| `docs/guide/appliance.md`: naming a model, the empty profile, `--batch` | `config.go` `installerKernelProfile`, `checkArchAgainstModel`; `cmd_init.go` | Yes |
| `builder.md`, `kernel-profiles.md`, `hardware-models.md`, `iso-installer.md`: who reads the model, and when | `config.go` `resolveModel`; `cmd_iso.go` `resolveISOInput`; `cmd_show.go` `runShow` | Yes |
| `build-artifacts.md`: which architecture each refusal advises | `config.go` `modelRefusal`; `cmd_kernel.go` `forInstance`, `forModel`, `forConfig` | Yes |
| `command-provider.md`: what else imports the package | the importers under `internal/le` and `internal/test` | Yes |
| `features/installation.md`: no | it does not name hardware models; `spec-onie-1-shipped-models` adds them once a model ships | Yes |
