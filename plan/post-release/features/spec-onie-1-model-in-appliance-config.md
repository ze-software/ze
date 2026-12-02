# Spec: onie-1 -- the hardware model in the appliance config

| Field | Value |
|-------|-------|
| Status | design |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | Naming a hardware model at init is added platform support for the builder; today's images build and boot without it. |
| RFC gaps | - |
| Depends | spec-onie-1-hardware-model (the model registry and the model file this config names) |
| Phase | DESIGN |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-11-29 |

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
  directory does not hold, or that names a model while the directory is
  absent.
- `appliance show` prints the model beside the architecture.
- Two behaviours of `init` change beside the new flag. `init --batch` refuses
  any other flag, and a name, given beside it, where today it drops them
  without a word. And the six flags `init` parses (`--batch`, `--cert`,
  `--config`, `--key`, `--managed`, `--model`) are declared in the flag
  registry, so completion offers them and the `appliance init` entry of the
  grammar gate's debt ledger is deleted.

A rename of a model file (D-13 makes the name a label) leaves an operator's
config naming the old model; `Validate` refuses it with the fix (AC-3), and no
alias is planned: the model format has no such key.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/appliance.md`
  → Constraint: an image option validated at the helper and not at the CLI is a recorded trap (`image.isolated-cpus`): each new option gets a `.ci` through `ze appliance init`.
  → Constraint: every printed instruction names the host driver through `kernelbuilder.HostDriver`, as `./ze-host appliance ...`.
- [ ] `docs/architecture/appliance/builder.md`
  → Constraint: the appliance config is the unexported `applianceConfig`; `ImageConfig` holds arch, size, kernel profile, hugepages, isolated CPUs, crash dump and memory.
- [ ] `docs/architecture/appliance/kernel-profiles.md`, "Go owns the guarantee"
  → Constraint: `image.kernel-profile` selects the installer kernel only; the runtime kernel is one shared profile, which a model does not select.
- [ ] `docs/architecture/cli/root-namespace-grammar.md`, "Decision: the debt is a ledger, never an allowlist"
  → Constraint: an F4 entry forgives only the flags it lists; a fix landing deletes the entry.
- [ ] `docs/architecture/appliance/command-provider.md`
  → Constraint: the package's own `register.go` declares its flags, so the declaration goes with the package.

**Key insights:**
- `DefaultConfig` sets amd64 and `qemu` before the operator is asked anything, so `--model` must replace both, or the default `qemu` would read as the operator's choice.
- The architecture must stay copied into the config, because `buildOne`, `uniformArch`, `runRun`, `runShow` and `runList` read `image.arch` without loading a model; `Validate` compares the copy with the model.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/appliance/config.go` - `ImageConfig` holds arch, size, kernel profile, hugepages, isolated CPUs, crash dump and memory; `Validate`, `DefaultConfig`, `LoadConfig`. `DefaultConfig` sets `image.arch` to amd64 and `image.kernel-profile` to `qemu` (`defaultKernelProfile`, `kernelreg.go`). `image.kernel-profile` carries no `omitempty`. `Validate` applies the name rule to a non-empty profile only.
- [ ] `internal/appliance/cmd_init.go` - `runInit` takes `--config`, `--cert`, `--key`, `--managed`, `--batch`. When `--batch` is given it returns into `runBatchInit` right after parsing, before it reads any other flag or the name, so a flag given beside `--batch` is dropped with no word; a `batchEntry` holds a name, a hostname, a password, a device address and SSH keys only. The interactive path (`promptConfig`) asks for the username, the listen address, the certificate name and the hostname, and for no image option; it starts from `DefaultConfig`, as the batch path (`initOneFromBatch`) does. The `--config` path takes the file as `LoadConfig` decodes it, with no default filled in.
- [ ] `internal/appliance/cmd_build.go` - `buildOne` loads the config and calls `Validate`; `uniformArch` and `buildAll` load it with `LoadConfig` only, and `uniformArch` reads `image.arch`.
- [ ] `internal/appliance/cmd_kernel.go` - `runKernel` reads `image.kernel-profile` for the installer target, taking `qemu` through its installer target's default when the field is empty; `--profile` selects a profile directly.
- [ ] `internal/appliance/cmd_iso.go` - `resolveISOInput` loads the config, calls `Validate`, reads `image.kernel-profile` and takes `qemu` (`defaultKernelProfile`) when it is empty. No other non-test file under `internal` or `cmd` reads the field.
- [ ] `internal/appliance/register.go` - `init` declares the flags of `appliance kernel` with one `registry.RegisterCommandFlags` call, and declares no flag of `appliance init`.
- [ ] `internal/le/cli/grammar/flagdebt.go` - the `appliance init` entry of `flagDeclarationDebt` forgives F4 for `--batch`, `--cert`, `--config`, `--key` and `--managed` only, so a parsed `--model` with no declaration fails `./le cli grammar`.
- [ ] `internal/appliance/cmd_show.go` - `runShow` prints one `field: value` line per field (`arch:       amd64`) and no model.
- [ ] `cmd/ze/setup_features_setup.go`, `cmd/ze/setup_features_appliance.go` - the first, behind `ze_setup`, holds the blank import of `internal/appliance`; the second, behind `ze_appliance`, imports only `internal/plugins/coldplug`. `command-provider.md`, "Consequences", names the second file and tag for the appliance import, which is wrong.

**Behavior to preserve:**
- A config with no model produces the same build inputs as before this work, and `init` with no `--model` writes the bytes it writes today.
- Every existing `image.*` option keeps its meaning and its validation.
- `ze appliance kernel --profile` keeps selecting a profile directly.

**Behavior to change:**
- `image.model` exists, with a matching `--model` on `init` (AC-1, AC-2).
- `init --batch` refuses any other flag and any name beside it (AC-1).
- The six flags of `appliance init` are declared, and the ledger no longer carries the path (AC-20).
- `Validate` refuses an unknown model and an architecture that contradicts the model (AC-3, AC-4, AC-16).
- The installer kernel profile follows the model when `image.kernel-profile` is empty (AC-13).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Image options | `internal/appliance/config.go` `ImageConfig`, `Validate` | Hold and validate per-image facts | extends: gains `model`; `Validate` reloads the model from the registry and refuses a contradiction or an unknown name |
| Defaults of a new appliance | `config.go` `DefaultConfig`, used by `runInit` on the interactive path and by `initOneFromBatch` | Sets amd64 and `qemu` before the operator is asked anything | extends: on the interactive path, `--model` replaces the amd64 with the model's architecture and empties `image.kernel-profile`, because the operator stated neither. `DefaultConfig` itself is unchanged |
| Installer kernel selection | `cmd_kernel.go` `runKernel`; `cmd_iso.go` `resolveISOInput` | Read `image.kernel-profile`, and each takes `qemu` when it is empty | extends: both read the profile through one accessor in `config.go`: a stated `image.kernel-profile`, else the model's profile, else `qemu`. A config naming a model the accessor cannot load gets the refusal of AC-3 or AC-16, never `qemu`. `runKernel` asks the accessor for the installer target only, and only when `--profile` is not given; a runtime build keeps its one `runtime` profile |
| Appliance summary | `cmd_show.go` `runShow` | Prints one `field: value` line per field | extends: one `model:` line beside `arch:`, `generic` when the field is absent. No other line changes |
| Offline flag declarations and the F4 gate | `internal/component/command/registry/flags.go` `RegisterCommandFlags`, called from `register.go` `init` for `appliance kernel`; `internal/component/command/grammar/flags.go` `CheckFlagDeclarations`; `flagdebt.go` `flagDeclarationDebt` | Completion offers declared flags. F4 fails a parsed flag no call declares, and a declared flag no parser reads | extends: `register.go` gains one `RegisterCommandFlags` call for `appliance init`, declaring the six flags `runInit` parses, and the `appliance init` entry is deleted from the ledger. The debt is paid where the path is touched, and the `--batch` refusal already changes how those flags are read |
| The model registry | `internal/appliance/modelreg.go` (`spec-onie-1-hardware-model.md`) | Scans `tools/appliance-models/` and resolves a model by name | extends: `Validate`, `init` and the accessor resolve the config's model through it; no command reads a model file on its own |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | `image.model` names a model the registry discovers; no code names one, and the one name in code is `generic` |
| `ai/doors/appliance.md` | Boundaries | the door covering every `internal/appliance` file | "The `./ze` launcher binary has no `ze_setup`" | agrees | Every refusal this spec adds prints its repair through `kernelbuilder.HostDriver`, as `./ze-host appliance model list` |
| `ai/doors/le-tooling.md` | Where it sits | the door covering the `.ci` files and `internal/le/cli/grammar/flagdebt.go` | "Functional `.ci` files live under `test/<suite>/` and run through" | agrees | The five new tests are `.ci` files in `test/appliance/`, each drafted in `test/draft/appliance/` first. The one `internal/le` edit deletes a ledger entry and adds no tool or gate |
| `docs/architecture/appliance/builder.md` | Appliance builder | `// Design:` page of `config.go`, `cmd_init.go`, `cmd_show.go`, `cmd_build.go`; a page this spec modifies | "The named appliance's `image.kernel-profile` selects its installer kernel." | agrees | Extended, not departed from: a stated `image.kernel-profile` still selects the installer kernel, and when the field is empty the model's profile selects it, and `qemu` when the model states none (AC-13). The next sentence, that the disk-image build resolves the shared `runtime` profile for `image.arch`, still holds: a model selects no runtime profile. The sentence gains the case of an empty field, and the page gains the model as an input of the appliance config |
| `docs/architecture/appliance/kernel-profiles.md` | Go owns the guarantee | `// Design:` page of `cmd_kernel.go`; a page this spec modifies | "For a named appliance, `image.kernel-profile` selects the installer profile." | agrees | Extended, not departed from: a stated field still selects; when it is empty and the model states a profile, the model's profile is selected (AC-13), and `qemu` when neither states one. Disk images resolve the shared `runtime` profile separately, as before. The sentence gains the case of an empty field |
| `docs/architecture/appliance/build-artifacts.md` | Decisions | `// Design:` page of `cmd_kernel.go` | | silent | The page's decisions are about artifacts and doctor checks; this spec changes which installer profile `runKernel` selects, not how the artifact is built or found |
| `docs/architecture/appliance/iso-installer.md` | Traps | `// Design:` page of `cmd_iso.go` | | silent | This spec changes only how `resolveISOInput` reads the installer profile (the accessor); the ISO's console, its UEFI refusal and `--check` are `spec-onie-1-model-console-and-iso.md` |
| `docs/architecture/appliance/command-provider.md` | Appliance as a removable command provider | `// Design:` page of `register.go`; a page this spec modifies | "its blank import removes the surface, and nothing else needs editing." | agrees | The `appliance init` flags are declared in the package's own `register.go`, as the `appliance kernel` flags are, so the declaration goes with the package, and the ledger entry deleted from `internal/le` removes one spelling of an appliance path. The sentence holds for the command surface and not for the package as a whole: `internal/le/rfc/check_evidence.go` already imports `internal/appliance` for `RuntimeKernelLayers`, as do the QEMU and deployment harnesses, `le build gokrazy`, the Docker host setup and the scratch cleaner, so deleting the directory also needs an edit of each; the opening sentence is corrected to say so. "Consequences" says the blank import "lives in `cmd/ze/setup_features_appliance.go` behind the `ze_appliance` build tag", which is wrong at source (it is `cmd/ze/setup_features_setup.go` behind `ze_setup`); this work corrects it |
| `docs/architecture/cli/root-namespace-grammar.md` | Decision: the debt is a ledger, never an allowlist | `// Design:` page of `internal/le/cli/grammar/flagdebt.go` | "The F4 entries name the exact flags they forgive, so a listed path" | agrees | `--model` is a new flag on a listed path, so the entry does not forgive it. The design declares all six flags and deletes the entry, the ledger's own account of a fix landing, rather than adding `--model` to it. Each declared flag is one `runInit` parses, so F4's other half stays clean |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze-host appliance init --model <name> <appliance>`, or `image.model` in the JSON given to `--config`.
- Format at entry: a model name, validated against the names the registry finds.

### Transformation Path
1. `init` resolves the named model through the registry and writes the config with `image.model` set. On the interactive path the config starts from `DefaultConfig`; with `--model`, the model's architecture replaces the amd64 (a model that states none leaves it) and `image.kernel-profile` is emptied whatever the model. On the `--config` path a value the file states is the operator's: an architecture that contradicts the model is refused in step 2, a stated profile is kept. When the file also states `image.model`, the same name as `--model` is accepted and another name is refused, a stated `generic` included, naming both values and the two fixes (drop `--model`, or edit `image.model` in the file). Without `--model`, `init` writes no `image.model` on the interactive path and writes the file's value as stated on the `--config` path. `--batch` with any other flag or a name is refused before the manifest is read and before any model name is resolved (AC-1).
2. `Validate` reloads the model from the model directory under the working directory and refuses a contradiction (AC-4), an unknown model (AC-3) or a named model with no directory (AC-16). A config with no model, or `generic`, reads no directory. `Validate` is called by `init`, `build`, `iso` and `kernel`; `iso --check <name>` gains the call in `spec-onie-1-model-console-and-iso.md`.
3. `kernel` and `iso` take the installer kernel profile from the accessor (AC-13).
4. `appliance show` prints the model line (AC-1).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Appliance config ↔ model registry | `image.model` names a model; `Validate` and the accessor resolve it at each command | No |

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
| A-8 | No non-test file under `internal` or `cmd` reads `image.kernel-profile` but `runKernel`, `resolveISOInput` and `Validate` | The census search above | A reader keeps taking `qemu` for a model appliance | The same search, repeated in the implementation phase | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A model silently changes an existing appliance's image | A rebuilt image differs with no config change | An absent field is `generic`, which states nothing; `TestGenericModelLeavesBuildInputsUnchanged` compares the build inputs with and without it |
| R-2 | A model and an explicit option disagree and the builder picks one silently | An image built for the wrong architecture | `Validate` refuses the disagreement and names both values (AC-4) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An appliance is created with the wrong architecture or profile, or a valid config is refused. No running device is affected |
| How is it reverted? | A single commit revert; configs carrying `image.model` then fail to load until the field is removed |
| Who else touches this path? | `spec-appliance-perm-grows-at-install` and `spec-install-9-cloud-init` edit `internal/appliance`; `spec-onie-1-model-console-and-iso.md` reads `image.model` for the console and the ISO |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze-host appliance init --model box-a lab`, where `box-a` is a model the test writes into its scratch model directory | → | model lookup, config written with the model's name and architecture | `test/appliance/appliance-model-init.ci` |
| `ze-host appliance init --model no-such-box lab` | → | the unknown-model refusal | `test/appliance/appliance-model-unknown.ci` |
| `ze-host appliance show lab` | → | the model line of the appliance summary | `test/appliance/appliance-model-in-show.ci` |
| `ze-host appliance init --batch <file> --model box-a` | → | the refusal of a flag beside `--batch` | `test/appliance/appliance-model-batch-refused.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `init --model box-a lab` with no other image option, where `box-a` is a model that states an architecture and an installer profile; `init --config file.json --model box-a lab` where the file states `image.model`; `init --batch manifest.json --model box-a`; `appliance show` of the appliances so created | The written config holds `image.model` `box-a`, with the architecture that model states in place of the amd64 that `DefaultConfig` sets on this path, and an empty `image.kernel-profile` in place of its `qemu`. Every later command uses that architecture and takes the installer kernel profile from the model file through the accessor (AC-13). With `--config`, a file whose `image.model` is `box-a` is accepted, and a file that names another model, `generic` included, is refused, exit non-zero, naming both models and the two fixes (drop `--model`, or edit `image.model` in that file). `--batch` with `--model`, or with any other flag or a name, exits non-zero before the manifest is read and before the model name is resolved, names the flag, and says that a batch entry carries no such field, so the flag must be dropped or the appliance created with its own `init`. `appliance show lab` prints a `model:` line naming the model beside the `arch:` line, and `generic` for an appliance whose config holds no `image.model`, because an absent field reads as `generic` | An operator's explicit kernel profile, stated in a `--config` file or with `kernel --profile`, survives, because a profile is a choice within a model, not a fact of it. The `qemu` of `DefaultConfig` does not survive a `--model`, because the operator did not choose it. Neither refusal leaves an appliance directory. `init --batch` with no other flag works as today; a `--batch` run that also passed a flag no longer succeeds, because it succeeded only by ignoring that flag |
| AC-2 | `init` with no `--model` and a config with no `image.model` | The written config holds no `image.model` key: `init` writes the field only when `--model` is given or a `--config` file states it (`--model generic` writes `generic`, as for a file that states it), and an absent field reads as `generic`, which states no architecture, no profile and no console. The file `init` writes is byte-for-byte the one it writes today for the same input, no model directory is read, and the build inputs equal those of the same config before this work, on amd64 and on arm64 | Every existing option survives unchanged, because `generic` adds nothing |
| AC-3 | `init --model no-such-box lab`; and `build`, `iso` or `kernel` of a config whose `image.model` names no model the directory holds, whether hand-edited or written by `init --model` for a model whose file was since renamed or removed | The command exits non-zero. At `init` it prints the unknown name, says why it matters (the builder takes the box's architecture, installer kernel profile, console and drivers from the model, so no appliance is created), lists the known models, and ends with `./ze-host appliance model list` alone on its last line. At `build`, `iso` or `kernel` it names the appliance's config file and its field `image.model` with the unknown name, says the model directory holds no model of that name and why it matters (so it builds nothing for this appliance), lists the known models, says to set `image.model` in that file to one of the names the next command prints, or to remove the field for `generic`, and ends with `./ze-host appliance model list` alone on its last line | At `init`, no appliance directory survives, because a config with an unknown model could never build; at `build`, `iso` or `kernel`, the existing appliance survives unchanged and nothing is built |
| AC-4 | A config whose `image.arch` differs from the architecture its model states | `init`, `build`, `iso` and `kernel`, the four commands that call `Validate` today, refuse, naming both values and the edit that fixes it | A config whose architecture agrees survives; so does any architecture under a model that states none (`generic`) |
| AC-13 | `ze-host appliance kernel` for an appliance whose config holds a model and no profile | The command builds the installer kernel profile the model states, the same one `iso` then uses | An explicit `--profile` or `image.kernel-profile` survives and wins. A config written by `init --model` on the interactive path holds no profile and never the `qemu` default (AC-1), so the default cannot win over the model there, and the profile is read from the model file at each command: after the model file's profile is changed, the next `kernel` of that appliance builds the new one with no edit of its config |
| AC-14 | `init` with no `--model`, run from a directory that holds no model directory, as the appliance fixtures do | The appliance is created as today | No survivor question: a config with no model never reads the directory |
| AC-16 | `init --model box-a lab` from a directory that holds no model directory | The command exits non-zero, names the model directory it looked for, and says to run the command from the Ze source tree, as the kernel-profile refusals do | No appliance directory survives |
| AC-20 | `./le cli grammar` over the checkout after this work | No F4 finding for `appliance init`, and the ledger it prints holds no `appliance init` entry: the six flags `runInit` parses are each declared once in `register.go`, and each declared flag is one `runInit` parses. Before the declaration, with `--model` parsed, the same run reports F4 for `appliance init` `--model` | The other appliance paths' ledger entries survive unchanged, because this work touches no other path's flags |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Creates an appliance for a box by naming its model | `init --model` -> registry -> config -> `show` | `test/appliance/appliance-model-init.ci`, `test/appliance/appliance-model-in-show.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestValidateRefusesArchAgainstModel` | `internal/appliance/config_test.go` | AC-4 | |
| `TestValidateRefusesAnUnknownModel` | `internal/appliance/config_test.go` | AC-3: an appliance created with `init --model` for a model the test writes, whose model file the test then renames, is refused by `Validate` with the config file, the field `image.model`, the old name, why nothing is built, the known models (the renamed one among them), the edit of the field, and `./ze-host appliance model list` alone on the last line; `build`, `iso` and `kernel` of that appliance each exit non-zero with that refusal, build nothing and leave the appliance directory unchanged | |
| `TestGenericModelLeavesBuildInputsUnchanged` | `internal/appliance/config_test.go` | AC-2 | |
| `TestInitModelReplacesTheDefaultArchAndProfile` | `internal/appliance/cmd_init_test.go` | AC-1: on the `DefaultConfig` path `--model` writes the model's architecture and an empty `image.kernel-profile`, never the model's profile or `qemu`, and with no `--model` the defaults are written as today and the file holds no `image.model` key (AC-2) | |
| `TestInitModelAgainstTheConfigFileModel` | `internal/appliance/cmd_init_test.go` | AC-1: `--model` with a `--config` file whose `image.model` names the same model is accepted; another model is refused naming both, and no appliance directory is left | |
| `TestInitBatchRefusesAnotherFlag` | `internal/appliance/cmd_init_test.go` | AC-1: `--batch` with `--model`, with each other `init` flag and with a name, exits non-zero before the manifest is read and names the flag; `--batch` alone initializes the manifest as today | |
| `TestConfigWithoutModelReadsNoModelDirectory` | `internal/appliance/config_test.go` | AC-14, AC-2 | |
| `TestNamedModelWithoutDirectoryIsRefused` | `internal/appliance/config_test.go` | AC-16 | |
| `TestKernelCommandUsesTheModelProfile` | `internal/appliance/cmd_kernel_test.go` | AC-13: for an appliance `init --model` created, `kernel` selects the profile the model file states; after the test changes that profile in the model file, the next `kernel` selects the new one with the appliance config unchanged; a stated `image.kernel-profile` and `--profile` each win over the model's | |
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
| `appliance-model-unknown` | `test/appliance/appliance-model-unknown.ci` | An unknown model is refused with the list and the fix, whose last line is `./ze-host appliance model list` | |
| `appliance-model-arch-mismatch` | `test/appliance/appliance-model-arch-mismatch.ci` | A config contradicting its model is refused through the CLI | |
| `appliance-model-in-show` | `test/appliance/appliance-model-in-show.ci` | AC-1: the test creates `lab` with `--model` and `plain` with no `--model`; `appliance show lab` prints a model line naming the model beside the `arch:` line, and `appliance show plain` prints it as `generic`, which pins what an absent `image.model` prints | |
| `appliance-model-batch-refused` | `test/appliance/appliance-model-batch-refused.ci` | AC-1 at the entry point: `ze-host appliance init --batch <file> --model box-a`, where `<file>` is a valid manifest the test writes, so that a regression that dropped the flag would initialize the manifest and exit 0. It expects exit non-zero, stderr naming `--model` and saying that a batch entry carries no such field, and no appliance directory left. It runs with no model directory and asserts that AC-16's refusal text is absent, so it cannot pass for the wrong reason | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol and no peer.

## Files to Modify
- `internal/appliance/config.go` - `image.model`, the contradiction and unknown-model refusals in `Validate`, and the model-aware accessor of the installer kernel profile (a stated `image.kernel-profile`, else the model's, else `qemu`)
- `internal/appliance/cmd_init.go` - the `--model` flag of `runInit`; on its `DefaultConfig` path the model's architecture in place of amd64 and an empty `image.kernel-profile` in place of `qemu`; on the `--config` path the refusal of a `--model` that names another model than the file's; the refusal of `--batch` beside any other flag or a name, before `runInit` returns into `runBatchInit`. `promptConfig` asks nothing about a model, and a batch entry gains no model key
- `internal/appliance/register.go` - one `registry.RegisterCommandFlags` call for `appliance init`, declaring the six flags `runInit` parses, beside the existing `appliance kernel` call
- `internal/le/cli/grammar/flagdebt.go` - the `appliance init` entry of `flagDeclarationDebt` is deleted
- `internal/appliance/cmd_kernel.go` - the installer profile through the accessor
- `internal/appliance/cmd_iso.go` - `resolveISOInput` takes the installer profile through the accessor
- `internal/appliance/cmd_show.go` - the model line of the summary
- `docs/architecture/appliance/builder.md` - in "Appliance builder", the sentence "The named appliance's `image.kernel-profile` selects its installer kernel." gains the case of an empty field (AC-13), and the page gains the model as an input of the appliance config
- `docs/architecture/appliance/kernel-profiles.md`, "Go owns the guarantee" - the sentence "For a named appliance, `image.kernel-profile` selects the installer profile." gains the model's profile as the case of an empty field
- `docs/architecture/appliance/command-provider.md` - "Consequences": the blank import lives in `cmd/ze/setup_features_setup.go` behind `ze_setup`, and `ze_appliance` is reserved for on-device runtime features. The opening sentence gains that the `internal/le` tools importing the package (`check_evidence.go`, the QEMU and deployment harnesses, `le build gokrazy`, the Docker host setup, the scratch cleaner) are edited with it
- `docs/guide/appliance.md` - naming a model at init; its examples name a switch model (`dell-s4048-on`), never the captured board's model, so a rename of that model makes no example wrong (D-13)
- `docs/guide/command-reference.md` - `init --model` and the `--batch` refusal beside another flag, with a switch model or `<name>` as the example

## Files to Create
- `test/appliance/appliance-model-init.ci`, `appliance-model-unknown.ci`, `appliance-model-arch-mismatch.ci`, `appliance-model-in-show.ci`, `appliance-model-batch-refused.ci`, each drafted in `test/draft/appliance/` and promoted

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | The appliance config is the builder's own JSON, not daemon config |
| YANG validation constraints | N-A | Same reason; validation is in `config.go` `Validate` |
| YANG custom validators | N-A | Same reason |
| CLI commands/flags | Yes | `cmd_init.go` (`--model`), `register.go` (the `appliance init` flag declaration) |
| CLI grammar (keyword before value) | Yes | `ai/rules/cli.md` and `root-namespace-grammar.md`, feeder 7: the `ze appliance` surface is offline tooling, where a flag is legal, and every offline flag is declared through the flag registry. `./le cli grammar` proves it in the wiring phase (AC-20) |
| Editor autocomplete | N-A | Not a daemon config leaf; shell completion offers the declared flags |
| Functional test for new RPC/API | Yes | the five `.ci` files of Files to Create |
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
| 12 | Internal architecture changed? | Yes | `builder.md`, `kernel-profiles.md`, `command-provider.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | `ze appliance` is outside the daemon command registry |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors`; the pages of row 12 carry them |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/appliance.md` examples of `appliance init` |

## Design presentation

### What changes

`ze-host appliance init --model dell-s4048-on lab` writes a config whose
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

1. Creating an appliance for a box that has a model. Before: the operator writes a JSON file setting the architecture and kernel profile and passes it with `--config`. After: `ze-host appliance init --model dell-s4048-on lab`, and for the captured N100 board the same command with its model's name.
2. An unknown model. After: `init --model s4048` exits non-zero, says the model is unknown, lists the known names, and ends with `./ze-host appliance model list`. An appliance created with a model whose file is later renamed: `ze-host appliance build lab` exits non-zero, names `lab`'s config file, its field `image.model` and the old name, says the builder takes the box's facts from the model and so builds nothing, lists the known models, says to set the field to one of them or to remove it for `generic`, and ends with `./ze-host appliance model list`. Nothing is built and the appliance is left as it was (AC-3).
3. `init --batch` beside another flag or a name. Before: `ze-host appliance init --batch manifest.json --managed`, or the same with `--config`, `--cert`, `--key` or a name, initializes every appliance of the manifest and exits 0, and the other flag or the name is dropped without a word. After: the command exits non-zero before it reads the manifest, names the flag (or the name), says that a batch entry carries no such field, and says to drop it or to create that appliance with its own `init`. No appliance directory is left. `init --batch manifest.json` alone works as today.
4. `appliance show lab`. After: a `model:` line beside `arch:`, `generic` for an appliance with no model.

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
   - Files: `cmd_init.go`, `config.go`, `register.go` (the `appliance init` flag declaration), `internal/le/cli/grammar/flagdebt.go` (the entry deleted), `command-provider.md` (the "Consequences" sentence corrected, in the phase that edits `register.go`, whose `// Design:` page it is)
   - Verify: both tests fail because the config does not carry the model. `./le cli grammar`, owed to the main thread, is the proof of the flag declaration, and its exit code alone is not, because a ledger entry left behind only prints `FIXED, delete this entry`. Red before: with `--model` parsed and not yet declared, it reports F4 for `appliance init` `--model`. Green after: no F4 finding and no `appliance init` entry in the ledger it prints
2. **Phase: The model in the config** -- defaults, the refusals, `generic`, the accessor, the show line
   - Tests: `TestValidateRefusesArchAgainstModel`, `TestValidateRefusesAnUnknownModel`, `TestGenericModelLeavesBuildInputsUnchanged`, `TestInitModelReplacesTheDefaultArchAndProfile`, `TestInitModelAgainstTheConfigFileModel`, `TestInitBatchRefusesAnotherFlag`, `TestConfigWithoutModelReadsNoModelDirectory`, `TestNamedModelWithoutDirectoryIsRefused`, `TestKernelCommandUsesTheModelProfile`, `appliance-model-init.ci`, `appliance-model-arch-mismatch.ci`, `appliance-model-in-show.ci`, `appliance-model-batch-refused.ci`
   - Files: `config.go`, `cmd_init.go`, `cmd_kernel.go`, `cmd_iso.go`, `cmd_show.go`, `builder.md`, `kernel-profiles.md`, `docs/guide/appliance.md`, `docs/guide/command-reference.md`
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
- [ ] AC-1, AC-2, AC-3, AC-4, AC-13, AC-14, AC-16 and AC-20 all demonstrated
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
