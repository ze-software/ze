# Spec: onie-1 -- one reader of the runtime kernel fragments, and the model driver report

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | The driver report serves the hardware model input, added platform support for the builder; today's images build and boot without it. |
| RFC gaps | - |
| Depends | spec-onie-1-hardware-model (the model file's `drivers` key, `model show` and the doctor check this report extends) |
| Phase | 3/3 |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-12-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent: `spec-onie-0-umbrella.md` (owner decisions D-1 to D-16). One of the five hardware model specs, listed in `spec-onie-1-hardware-model.md`.

## Task

A model names the kernel drivers its box cannot work without, each with its
kind: a boot-critical device, built in, or a physical NIC, loadable. The form
is the one rule of `kernel-profiles.md`, "Built in or loadable". This spec
makes the builder say when the shared runtime kernel's fragments do not
request a model's driver in that form, and gives the runtime fragments one
reader to say it from.

1. **One reader.** `RuntimeKernelOptions`, in `internal/appliance` beside
   `RuntimeKernelLayers`, takes the ordered fragment list
   `RuntimeKernelLayers` answers and walks it in that order, the builder's.
   For each symbol a fragment names, it answers the
   last value, which is built in (`=y`), loadable (`=m`), unset
   (`# CONFIG_X is not set`) or another value as written, and the fragment
   that set it. `./le rfc check` reads the same answer: `readKernelFragment`
   and `kernelUnsetSuffix` are deleted from
   `internal/le/rfc/check_evidence.go`, never kept beside the new reader
   (`ai/rules/no-layering.md`), and `enabledKernelOptions` keeps only the
   `=y` symbols of the answer, with its refusal texts unchanged.
2. **The report.** `model show` and the doctor check `doctor-appliance-model`
   report a model driver the fragments leave unset, a `boot-critical` driver
   that is not `=y`, and a `nic` driver that is not `=m`, naming the model,
   the symbol, its value now, the fragment file to edit, and the form its
   kind needs. When the fragments cannot be read, both say that the drivers
   were not checked, and why. "What the driver report prints" (Design
   presentation) is the whole contract.
3. **A stale cross-reference.** The fourth header line of `check_evidence.go`,
   a `// Related:` line naming the appliance package's `kernelreg.go` by its
   path from the repository root, is reported stale by `./le doc consistency`
   and is rewritten as a plain comment (AC-23).

The report reads fragment files. It is not proof that a built kernel carries
the driver: a built-in driver is proven by the one existing check of the
built kernel only when `runtime.require` asserts it, and a loadable driver
only by the unit's first boot. The shipped models and the fragment rows they
need are `spec-onie-1-shipped-models.md`.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/appliance/kernel-profiles.md`
  → Constraint: "there is no second check and no other kernel to check": the built runtime kernel is proven once, by `enforceKernelRequirements`. The report adds no check of a built kernel.
  → Constraint: "Built in or loadable": a driver for physical hardware is loadable (`=m`), and the device loads it at `ze start`; a boot-critical device, such as a disk controller, is built in (`=y`).
  → Constraint: "Traps": a test profile goes in a scratch root, never in the tracked directory, because resolution follows the working directory. So each test writes its own tree. The page says this of the installer directory only. For the runtime directory the source is the code: `RuntimeKernelLayers` joins the tree it is given with `runtimeKernelConfigDir`, the relative path `deploy/kernel/runtime` (`internal/appliance/cmd_kernel.go`), and `checkRuntimeKernel` gives its resolution the working directory. The report does the same, so it reads the tree the command runs in.
- [ ] `ai/rules/principles.md`, `ai/rules/cli.md` and `ai/rules/user-facing-errors.md`
  → Constraint: "code that cannot answer MUST say so" (`principles.md`): neither surface may be silent about drivers it did not check (AC-29).
  → Constraint: "A check that cannot run MUST return an error rather than a zero result" (`cli.md`), and a message says what is wrong, why, and the fix. The doctor check is that check, and it says that it could not run. `model show` answers another question, what the model states (AC-29).
- [ ] `docs/contributing/rfc-conformance-gates.md`, "The lower-layer annotation"
  → Constraint: a `linux:` layer path counts an option enabled only at `=y`, a later `is not set` disables it, and `m` does not count.
- [ ] `internal/appliance/README.md` and `docs/architecture/appliance/README.md`
  → Constraint: `internal/appliance` is build-host code, compiled in behind `ze_setup`, so a kernel reader there reaches no device image.
- [ ] `docs/architecture/appliance/builder.md`
  → Constraint: the page describes the `ze appliance` build-host commands, and the driver report changes none of the commands it describes.
- [ ] `docs/architecture/le-tooling.md`, "Boundaries and invariants"
  → Constraint: never import `internal/le` from product code; a helper both sides need lives outside `internal/le`.

**Key insights:**
- `check_evidence.go` already imports `internal/appliance` for `RuntimeKernelLayers`, so the one reader goes where both callers reach it, and `internal/appliance` imports no `internal/le` package for it.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/appliance/kernelreg.go` - `RuntimeKernelLayers` answers the runtime kernel's fragments and manifests: `deploy/kernel/runtime/kernel.config`, a `# ze-base:` profile when one is declared, `deploy/kernel/runtime/runtime.config`, then each `# ze-include:` fragment under `deploy/kernel/builder/common/` (today `efi-console`, which `kernel.config` includes). `resolveKernelProfileFrom` does the work, and the kernel build and the cache key reach it through `resolveKernelProfile`. It fails when any of these is missing or is a directory: `kernel.config`, `kernel.require`, `runtime.config`, `runtime.require`, and the `.config` and `.require` of the base and of each include. It reads the text of every fragment for its directives, so a fragment that cannot be read fails there too. It does not open a manifest.
- [ ] `internal/le/rfc/check_evidence.go` - `enabledKernelOptions` walks the fragments `appliance.RuntimeKernelLayers` answers and reads each with its own `readKernelFragment`, which records `=y` as enabled, every other value as not, and a `# CONFIG_X is not set` line as not; later fragments override earlier ones and every include comes after every profile fragment. It has two refusal texts for the fragments. "cannot resolve Ze's runtime kernel config" answers an error of `RuntimeKernelLayers`. "cannot read <file>" answers a failure of `readKernelFragment`, which happens only when a file changes after the resolution has read it; its text holds the path relative to the tree and the error of `os.ReadFile`, which is an `*fs.PathError` that holds the path. It also takes the manifests from `RuntimeKernelLayers` and reads each with `readKernelRequire`. Its fourth header line is `// Related: internal/appliance/kernelreg.go -- RuntimeKernelLayers, ...`, which `checkCrossRefs` (`internal/le/doc/consistency/consistency.go`) resolves from the directory of the file that holds it, finds no file under `internal/le/rfc`, and reports as stale.
- [ ] `internal/appliance/kernelreq.go` - `readKernelConfig` reads the configuration a build emits and counts a symbol as enabled only at `=y`, for the one check of a built kernel.
- [ ] `internal/test/kernelfeature/kernelfeature.go` - `ParseConfig` keeps each `CONFIG_X=<value>` line and adds nothing for `# CONFIG_X is not set`, so an unset symbol and one the file never names read the same; `TestZesKernelBuildsEveryFeatureIn` merges `kernel.config` and `runtime.config` with it and wants `=y`.
- [ ] `internal/component/iface/tunnel_test.go` - `TestTunnelKindsAllHaveKernelSupport` reads `runtime.config` and `runtime.require` with its own two readers (`requestedSymbols` keeps a symbol only at `=y`).
- [ ] `internal/component/ike/dataplane/xfrm_kernelsym_linux_test.go` `TestXfrmTransformsHaveRequiredKernelSymbol`, `internal/le/setup/docker/kernel/hostdeps_test.go` `TestHostDependencyOptionsAreInTheRuntimeProfile` - each compares its own table of symbols with the fragment files.
- [ ] `internal/appliance/doctor_checks.go` - `checkRuntimeKernel` resolves the fragments from the working directory, and when it cannot, it warns "cannot check the runtime kernel", gives the error, and tells the operator to run `ze doctor` from the top of the Ze source tree. `checkApplianceSigningKeys` reports a directory it cannot read as one warning with its fix. Both are the precedent for a doctor check that could not run.
- [ ] `internal/appliance/register_doctor_codes.go` - registers the text `ze show diagnostic <code>` prints for a doctor code. `spec-onie-1-hardware-model.md` adds the one of `doctor-appliance-model`, for a malformed model file and an unreadable directory.

**Behavior to preserve:**
- Every `linux:` layer verdict of `./le rfc check`, and its refusal texts.
- `readKernelConfig` and the one check of a built kernel.
- The test readers above and in the census, each comparing its own table.
- Every line of stdout and every exit code of `model show` (`spec-onie-1-hardware-model.md`, AC-10 and AC-25).

**Behavior to change:**
- The runtime fragments have one reader of symbol values in product code, `RuntimeKernelOptions` (AC-22).
- `model show` and the doctor check report a model driver not requested in its kind's form (AC-6, AC-17, AC-19, AC-28), and say so when they could not check (AC-29). A model that names no driver has nothing to report (AC-30).
- `./le doc consistency` reports nothing for `check_evidence.go` (AC-23).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The runtime kernel's fragment list | `internal/appliance/kernelreg.go` `RuntimeKernelLayers` | Answers the fragments and manifests of the runtime kernel in the builder's order; `./le rfc check` already reads it | extends: `RuntimeKernelOptions` takes the fragment list it answers, so each caller resolves once which files make the runtime kernel |
| Readers of the runtime fragments | `check_evidence.go` `enabledKernelOptions`, `readKernelFragment`; `kernelreq.go` `readKernelConfig`; `kernelfeature.go` `ParseConfig`; the tunnel, XFRM and host-dependency tests | Read symbol values out of the fragments, or out of a build's emitted configuration | replaces `readKernelFragment`: the runtime fragments get one reader, `RuntimeKernelOptions`, with `readKernelFragment`'s semantics (later wins, includes last, `is not set` unsets), and `enabledKernelOptions` derives its built-in set from it. `readKernelConfig` reads a build's output, not the fragments, and stays. `readKernelRequire` reads the manifests and stays. `ParseConfig` is not reused: it adds nothing for `is not set` and lives under `internal/test`, which no non-test file of `internal/appliance` imports. `requestedSymbols` keeps only `=y`, so it cannot answer `=m`. The tests stay: each compares its own table, none a model's drivers |
| Kernel requirement manifests and the one kernel check | `kernelreq.go` `enforceKernelRequirements`, the `.require` files | Prove a built kernel carries the `=y` symbols its manifests name | does not apply: the report adds no check of a built kernel. Which model driver is asserted in `runtime.require` is `spec-onie-1-shipped-models.md` |
| Loadable hardware drivers | `kernel-profiles.md` "Built in or loadable", "Loading driver modules on the device" | Builds physical NIC drivers as modules and loads them at `ze start`; boot-critical devices are built in | extends: the report holds each model driver to the form that rule gives its kind, so a NIC driver a fragment builds in is reported as the wrong form too |
| The appliance doctor checks | `internal/appliance/doctor_checks.go` `applianceDoctorChecks` | The build-host checks, the model check among them (`spec-onie-1-hardware-model.md`) | extends: the model check also reports the driver gaps, and drivers it could not check, under the same `doctor-appliance-model` code; the `CodeMeta` text of that code in `register_doctor_codes.go` covers both |
| Operator errors | `internal/core/opererr` `New`, `Error` | Renders the problem, the reason and a last line `fix: <command>` | extends: the two warnings of `model show` carry the same three parts, after the word `warning:` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | The report iterates the registry's models and their drivers; no code names a model or a driver symbol |
| `docs/architecture/appliance/kernel-profiles.md` | Decisions | `// Design:` page of `kernelreg.go`; a page this spec modifies | "there is no second check and no other kernel to check." | agrees | The built runtime kernel keeps its one check. The report reads the fragment files and never a built kernel, so it is no second check of that kernel. The page gains `RuntimeKernelOptions` as the one reader of the runtime fragments, read by the report and by `./le rfc check`, and the rule that a model's drivers are compared with the fragments in the form their kind needs |
| `docs/architecture/appliance/kernel-profiles.md` | Built in or loadable | the rule the report applies (AC-17, AC-19); a page this spec modifies | "A guest then holds only the drivers of the devices it has." | agrees | The report holds each driver to the value that section's table gives its kind: `=y` for a boot-critical device, `=m` for a driver of physical hardware. A NIC driver built in would be in every guest, so `=y` is reported as the wrong form for a `nic` driver, and not accepted as more than was asked |
| `docs/architecture/appliance/kernel-profiles.md` | Loading driver modules on the device | the reason of AC-17; a page this spec modifies | "Ze loads the modules the devices present at boot need, at `ze start`, before anything lists the NICs." | agrees | `ze start` runs from the root filesystem, so a disk driver built as a module would load only after the disk was needed: a `boot-critical` driver at `=m` is reported. A NIC driver loads in time there, so `=m` is its form |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact the design rests on (the wording of the report, and its first Known Limitation) | "The emitted configuration of the runtime kernel holds `CONFIG_SATA_AHCI=y` and `CONFIG_BLK_DEV_SD=y` on arm64 and on amd64, though no runtime fragment names either symbol: both come from the `defconfig` the build starts from." | agrees | A driver no fragment names can still be in the built kernel. So the report says that no fragment requests the driver, and never that the kernel lacks it |
| `docs/architecture/appliance/kernel-profiles.md` | Traps | a constraint of Required Reading (the scratch tree of each test); a page this spec modifies | "Resolution follows the process working directory through the relative `kernelInstallerConfigDir`." | agrees | Each test writes its fragments under a scratch root and none in `deploy/kernel`. The sentence speaks of the installer directory. The runtime directory follows the working directory by the code: the report gives it to `RuntimeKernelLayers`, which joins it with the relative `runtimeKernelConfigDir` |
| `docs/architecture/le-tooling.md` | Boundaries and invariants | a constraint of Required Reading (where the one reader lives) | "A helper shared by both sides lives outside `internal/le`." | agrees | `RuntimeKernelOptions` serves the report, which is product code, and `./le rfc check`, so it lives in `internal/appliance`. `check_evidence.go` imports that package, and no product package imports `internal/le` |
| `docs/architecture/appliance/build-artifacts.md` | Decisions | `// Design:` page of `doctor_checks.go` | "Doctor checks test for the artifact, not for the build tool." | agrees | The driver report tests the model files and the runtime fragment files, never a build tool, a built kernel or a cached kernel |
| `docs/architecture/appliance/iso-installer.md` | Traps | anchored to `doctor_checks.go` | | silent | The page's anchor on `doctor_checks.go` covers the ISO prerequisite checks (GRUB, xorriso); the driver report this spec adds to the model check reads no ISO input and changes no ISO check |
| `docs/contributing/rfc-conformance-gates.md` | The lower-layer annotation | `// Design:` page of `internal/le/rfc/check_evidence.go` | "a later `# CONFIG_<name> is not set` disables it; `m` does not count, because the build accepts a required option only at `=y`" | agrees | `enabledKernelOptions` keeps that rule: it counts as enabled only a symbol whose last value `RuntimeKernelOptions` answers as built in. The fragments, their order, the base profile and the includes are the ones the page names. The page names the producer as `(*evidenceReader).layerPathGap`, which stays, and does not name `readKernelFragment`, so no sentence of it becomes wrong; `TestLowerLayerNamesItsLayerPath` proves the behavior unchanged (AC-22) |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | decision of 2026-12-21 (a lower-layer requirement and its positive test) | "A requirement the kernel or a library meets for Ze counts as proven once a positive test shows that behavior. The negative test is accepted as missing where it cannot be checked." | agrees | This spec moves the code that reads the kernel fragments and changes no rule of what counts as proven: a `linux:` layer path is judged by the same options, and no row is asked for a recorded break, a patched kernel or a changed library |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | decision of 2026-12-21 (a commit that starts to follow an RFC no profile lists) | "A commit whose shipped Go code starts to follow an RFC that no profile lists waits until Thomas brings that RFC into a profile, or decides that it stays out of scope." | agrees | No Go code this spec adds or changes follows an RFC or cites one: the reader and the report read kernel configuration files, and `check_evidence.go` keeps the citations it has |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze-host appliance model show <name>`, the doctor check, and `./le rfc check`.
- Format at entry: the runtime kernel fragment files `RuntimeKernelLayers` names, and a model's `drivers` list.

### Transformation Path
1. A model with no `drivers`, `generic` included, stops here: no fragment is read for it (AC-30).
2. The report calls `RuntimeKernelLayers` with the working directory, then gives the fragment list it answers to `RuntimeKernelOptions`, which walks the list in order. It answers, for each symbol a fragment names, the last value and the fragment that set it. Its keys are spelled as the fragments spell them, `CONFIG_IGC`. A symbol no fragment names is absent, which a caller reads as not requested. A fragment it cannot read is an error that wraps the `*fs.PathError` of the read, which holds the file's path.
3. The report puts `CONFIG_` before each driver symbol of the model, which the model file writes without it (`IGC`), and looks the result up. A `boot-critical` driver must be `=y`, a `nic` driver `=m`. An absent or unset symbol, or any other value, is a gap. A `nic` driver at `=y` is one, as "Built in or loadable" has it. The fix names a file:
   - No fragment names the symbol: add the line to `deploy/kernel/runtime/runtime.config`.
   - A fragment names it: change the line in the fragment that set the last value. Every include is read after `runtime.config`, so a line added there would not win over an include. An include is a file of `deploy/kernel/builder/common/` (`kernelCommonDir`), the directory of the fragments kernels share: `efi-console.config` is read by the runtime kernel and by the installer's `hardware` kernel. When the fix names a file of that directory, the message says that other kernels share it. No include is spelled in code.
4. An error of either call of step 2 is not a gap: the report says that the drivers were not checked, and why (AC-29).
5. `model show` prints its facts on stdout and the report on stderr; the doctor check answers it as warnings. The other commands do not report.
6. `enabledKernelOptions` calls `RuntimeKernelLayers` once, as today, for the fragments and the manifests, and keeps the `=y` symbols `RuntimeKernelOptions` answers for those fragments. The call that failed chooses the refusal: an error of `RuntimeKernelLayers` gives "cannot resolve", and an error of `RuntimeKernelOptions` gives "cannot read". The "cannot read" text takes its path and its cause from the wrapped `*fs.PathError`, so it is the text of today.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `internal/le/rfc` ↔ `internal/appliance` | `check_evidence.go` calls `appliance.RuntimeKernelOptions` on the import it already has | Yes |

### Changed-Wire Census

**Search evidence:** no file format changes: the fragment files keep their grammar, and the change is which code reads them. Scope searched on 2026-12-22: `internal`, `cmd`, `test` and `.github` for `runtime.config`, `RuntimeKernelLayers`, `resolveKernelProfile`, `readKernelFragment`, `kernelUnsetSuffix` and `is not set`, and again for `kernel.config` and `deploy/kernel`, which finds the workflow keys and the files a check lists by name. Positive control: `readKernelFragment` and `kernelUnsetSuffix` are found only in `check_evidence.go`; `RuntimeKernelLayers` in `kernelreg.go` and `check_evidence.go`. Every reader of the checked-in files the search finds is a row below. The tests that write a scratch copy of the fragments for the code under test (the kernel command, cache key, manifest and file ownership tests) read no checked-in fragment, and no row names them.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| runtime kernel fragment files | writer | `deploy/kernel/runtime/kernel.config`, `deploy/kernel/runtime/runtime.config`, `deploy/kernel/builder/common/*.config`, written by hand | hand-edited fragments | preserved: this spec changes no fragment; the rows the shipped models need are `spec-onie-1-shipped-models.md` |
| runtime kernel fragment files | reader | `internal/appliance/kernelreg.go` `RuntimeKernelOptions` | new | the one product reader, with `readKernelFragment`'s semantics |
| runtime kernel fragment files | reader | `internal/le/rfc/check_evidence.go` `readKernelFragment` | reads `=y` and `is not set` per fragment | replaced: deleted, `enabledKernelOptions` reads `RuntimeKernelOptions`; `TestLowerLayerNamesItsLayerPath` guards the semantics |
| runtime kernel fragment files | reader | the kernel builder (`internal/appliance/kernelbuilder`), over the files `resolveKernelProfile` answers | merges the fragments into the build's configuration | preserved |
| runtime kernel fragment files | reader | `internal/appliance/kernelreg.go` `readKernelProfileBase`, `readKernelProfileIncludes` | read the `# ze-base:` and `# ze-include:` lines, and no symbol | preserved |
| runtime kernel fragment files | reader | `internal/appliance/cache.go` `kernelCacheVariantFor`, through `cacheFileHash`; the `hashFiles` keys of `.github/workflows/qemu-nightly.yml` and of `.github/workflows/evidence-nightly.yml` | hash the files' bytes into a cache key, and read no symbol | preserved |
| runtime kernel fragment files | reader | `internal/le/doc/check/retired_selector.go` `sweepRetiredSelectors`, with `kernel.config` and `runtime.config` in `retiredSelectorExceptions` | `./le doc check retired-selector-values` reads every tracked file for retired selector words, and excuses named comment lines of these two files; it reads no symbol | preserved: this spec changes no line of a fragment |
| runtime kernel fragment files | reader | `kernelfeature.go` `ParseConfig`, `tunnel_test.go` `requestedSymbols`, `xfrm_kernelsym_linux_test.go`, `hostdeps_test.go`, `install_fixture.go` `assertRuntimeKernelComposition`, `internal/appliance/kernelconfig_pairing_test.go` `readKernelFile` | test readers of their own tables | preserved: each keeps its own table and file list |
| runtime kernel fragment files | reader | `internal/core/kernelrelease/kernelrelease_test.go`, `internal/le/interoplab/kernelcheck_test.go`, `internal/le/setup/docker/kernel/dockerkernel_test.go` | tests that read the `CONFIG_LOCALVERSION` line of `runtime.config` alone | preserved: a string value, which no model driver has |

### Integration Points
- `RuntimeKernelLayers` - answers the fragment list both callers give to `RuntimeKernelOptions`.
- The model registry and `model show` (`spec-onie-1-hardware-model.md`) - the report reads each model's `drivers` and prints beside them.
- `applianceDoctorChecks` - the model check gains the driver report.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The report reads models through the registry and fragments through `RuntimeKernelOptions` only |
| No unintended coupling (components stay isolated) | Yes | `check_evidence.go` gains a symbol on the `internal/appliance` import it has; no product package imports `internal/le` |
| No duplicated functionality (extends existing, does not recreate) | Yes | The second fragment reader, `readKernelFragment`, is deleted when `RuntimeKernelOptions` is written (AC-22) |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Build-host tooling reading small text files |
| Registration over hardcoding, outbound | Yes | No shared package gains a field or a case |
| Registration over hardcoding, inbound | Yes | Lists searched for the driver symbols a model names: `unverifiedRuntimeSymbols` (`kernelconfig_pairing_test.go`) and `assertRuntimeKernelComposition` (`install_fixture.go`), both edited for the shipped models in `spec-onie-1-shipped-models.md`; the report itself derives every symbol from the registry |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-9 | `TestLowerLayerNamesItsLayerPath` pins these semantics of `readKernelFragment`: `=m`, `=n` and a string are not enabled; an unset line disables, alone and after an earlier `=y`, in `runtime.config` and in a base profile; an include overrides an unset line of `runtime.config`; the manifests of the include and of the base are read; and a tree with no fragments gives the "cannot resolve" refusal. It does not pin a later `=m` or `=n` over an earlier `=y`, two lines for one symbol in one file, or the "cannot read" refusal | `internal/le/rfc/check_evidence_test.go`, through `layerPathGap` | A `linux:` verdict changes silently when the reader moves | The test passes unchanged after the move. What it does not pin is pinned by `TestRuntimeKernelOptionsFollowTheBuilder` and `TestKernelOptionsRefusalKeepsItsTwoTexts` | confirmed by reading the test's fixture and cases on 2026-12-24; its green run is owed ("Assumptions Resolved") |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-3 | A model names a driver that no runtime fragment sets | The installed box has no management port | The doctor check and `model show` report it for any model, naming the symbol, the fragment file to edit, and the form its kind takes; for a shipped model the registry test of `spec-onie-1-shipped-models.md` fails |
| R-11 | The report runs outside the source tree, finds no fragment, and reads as "every driver is missing" or as "nothing is wrong" | An operator adds drivers the fragments already request, or trusts a check that did not run | The report says that the drivers were not checked, gives the resolution's error, and says to run from the top of the Ze source tree (AC-29) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | `./le rfc check` judges a `linux:` layer path wrongly, or the report says a driver is missing when it is not. No image changes |
| How is it reverted? | A single commit revert restores `readKernelFragment` |
| Who else touches this path? | `./le rfc check` (`internal/le/rfc`); `spec-onie-1-shipped-models.md` edits the fragments the report reads |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze-host appliance model show <name>` for a model whose driver no fragment sets | → | the comparison with `RuntimeKernelOptions` | `test/appliance/appliance-model-show.ci` (the case this spec adds), `TestModelReportsADriverNoFragmentSets` |
| `ze-host doctor` on a build host with that model | → | the driver report of the model check | `TestModelReportsADriverNoFragmentSets`, through the registered doctor check |
| `ze-host appliance model show <name>` where the fragments cannot be resolved | → | the "drivers not checked" warning | `test/appliance/appliance-model-show.ci`, `TestModelDriversNotChecked` |
| `./le rfc check` over a `linux:` layer path | → | `enabledKernelOptions` on `RuntimeKernelOptions` | `TestLowerLayerNamesItsLayerPath` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-6 | A model names a driver that the runtime fragments, resolved in order, leave unset | `model show` and the doctor check name the model, the symbol, the fragment file to edit, and the form its kind needs, as AC-28 gives it. "Unset" is a symbol no fragment names, and one whose last value is `# CONFIG_X is not set` | A model whose every driver is set in the form its kind needs is reported clean. That proves a fragment requests the driver, not that a built kernel carries it; only a built-in driver `runtime.require` asserts is also proven in the built kernel |
| AC-17 | A model names a boot-critical driver that the fragments set to `=m` | `model show` and the doctor check report the wrong form and say it must be built in, because modules load at `ze start`, after the root is mounted | A boot-critical driver at `=y` is clean |
| AC-19 | A model names a physical NIC driver that the fragments set to `=y` | `model show` and the doctor check report the wrong form and say it must be loadable (`=m`), because `kernel-profiles.md` "Built in or loadable" builds a driver for physical hardware as a module, so a guest holds only the drivers of the devices it has | A NIC driver at `=m` is clean. No form other than the one its kind takes is clean, for either kind |
| AC-22 | The runtime fragments after this work, read by the report and by `./le rfc check` | One function, `RuntimeKernelOptions` in `internal/appliance`, reads their symbol values. Both callers give it the ordered fragment list `RuntimeKernelLayers` answered them, and take their values from it: `readKernelFragment` and `kernelUnsetSuffix` no longer exist in `check_evidence.go`. `TestRuntimeKernelOptionsFollowTheBuilder` shows a later fragment overriding an earlier one, an include overriding every profile fragment, a later `is not set` unsetting, a later `=m` and a later `=n` replacing an earlier `=y`, the second of two lines for one symbol in one file winning, `=m` told apart from `=y`, `=n` and a string answered as other values, a symbol no fragment names answered as absent, and each answer naming the fragment that set it. Keys are spelled `CONFIG_<name>`. An unreadable fragment is refused by name: by the error of `RuntimeKernelLayers`, or, when that call had read it before, by an error of `RuntimeKernelOptions` that wraps the read's `*fs.PathError`. `enabledKernelOptions` resolves the list once, and answers its "cannot resolve" text for an error of the first call and its "cannot read" text for an error of the second, both worded as today. `TestLowerLayerNamesItsLayerPath` passes with no edit | Every `linux:` layer verdict of `./le rfc check` survives unchanged, because the rule it applies (built in only, the last value wins) is unchanged; only the code that reads the files moves |
| AC-23 | `./le doc consistency` after this work | It reports no cross-reference finding for `internal/le/rfc/check_evidence.go`. Before the fix, its fourth header line, a `// Related:` line naming the appliance package's `kernelreg.go` by its path from the repository root, is reported as a stale reference, because `checkCrossRefs` resolves a `// Related:` target from the directory of the file that holds it | The header still tells a reader where the kernel config it judges comes from, as a plain comment naming `appliance.RuntimeKernelOptions` and `appliance.RuntimeKernelLayers`. A path relative to `internal/le/rfc` would resolve, but `checkCrossRefs` would then want a back-reference in `kernelreg.go`, product code that does not otherwise name the tooling that reads it |
| AC-28 | A model has one or more driver gaps: a driver whose symbol is absent, `is not set`, `=n`, any other value, or in the other kind's form (AC-6, AC-17, AC-19) | `model show` prints every fact of the model on stdout, then one warning per gap on stderr, and exits 0. Each warning names the model, the symbol as the fragments spell it, its value now with the fragment that set it (or that no fragment names it), the form its kind needs and why. Its last line is the fix. For a symbol no fragment names: `fix: add CONFIG_<symbol>=<form> to deploy/kernel/runtime/runtime.config`. For a symbol a fragment names: `fix: change CONFIG_<symbol> to =<form> in <fragment>`, with the fragment that set the last value, which can be an include. When it is an include, the warning also says, before the fix, that other kernels share the file, so the change reaches each kernel that includes it. The doctor check answers one warning per gap under `doctor-appliance-model`, with the same facts and fix, for every well-formed model | A driver in its kind's form survives with no word, beside a gap of another driver. The text never says that the kernel lacks the driver, because `defconfig` can supply it. The exit code stays 0, because the command answered what it was asked: the facts of the model file |
| AC-29 | A model states drivers, and the runtime fragments cannot be resolved or read | `model show` prints every fact of the model on stdout, then one warning on stderr that the drivers of the model were not checked against the runtime kernel's fragments, with the error, which names the file. It says to run the command from the top of the Ze source tree, or to restore the file. Its last line is `fix: ./bin/ze-host appliance model show <name>`. It exits 0. The doctor check answers one warning under `doctor-appliance-model`, for all models together, with the same reason and `./bin/ze-host doctor` as the fix. No driver is reported as unset, and nothing is silent. `principles.md` says that "code that cannot answer MUST say so": the driver report cannot answer here, so both surfaces say it. `cli.md` says that a check that cannot run must return an error. That sentence binds the check, which is the doctor check, and it says that it could not run. `model show` is asked for the model's facts, which it has in full, and the driver report is secondary to them | Every fact of `model show` survives, because none of them rests on a fragment. The doctor check's reports of malformed model files (`spec-onie-1-hardware-model.md`, AC-9) survive beside the warning |
| AC-30 | `model show generic`; `model show` of a model with no `drivers`; the doctor check when no well-formed model states a driver | No fragment is resolved or read, and nothing is said about drivers, also where `deploy/kernel/runtime` does not exist. The exit code is 0 | A host that has no source tree, and a model that names no driver, stay clean, because there is nothing to compare |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 3 | Learns that a model names a driver no runtime fragment states | registry scan -> comparison with the runtime fragments -> `model show` and the doctor check, with the fix | `test/appliance/appliance-model-show.ci`, `TestModelReportsADriverNoFragmentSets` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestRuntimeKernelOptionsFollowTheBuilder` | `internal/appliance/kernelreg_test.go` | AC-22: over a scratch tree of fragments with a base profile and an include, `RuntimeKernelOptions`, given the list `RuntimeKernelLayers` answers for that tree, answers a later fragment's value over an earlier one's, an include's over every profile fragment's, unset for a later `is not set`, a later `=m` and a later `=n` over an earlier `=y`, the second of two lines for one symbol in one file, `=m` apart from `=y`, `=n` and a string as other values, a symbol no fragment names as absent, and for each answer the fragment that set it. The scratch tree holds every file the resolution requires: `kernel.config`, `kernel.require`, `runtime.config`, `runtime.require`, and the `.config` and `.require` of the base and of the include. The tree without `runtime.require`, and the tree without the include's `.require`, are each an error of `RuntimeKernelLayers` that names the missing file | |
| `TestKernelFragmentReadFailureNamesTheFile` | `internal/appliance/kernelreg_test.go` | AC-22: `RuntimeKernelOptions`, given a list whose second path does not exist, answers no symbol and an error that wraps an `*fs.PathError` with that path and the cause. The test writes the list itself, because `RuntimeKernelLayers` reads every fragment before it answers one | |
| `TestKernelOptionsRefusalKeepsItsTwoTexts` | `internal/le/rfc/check_evidence_test.go` | AC-22: a tree with no fragments, through `layerPathGap`, gives today's "cannot resolve" text. The step of `enabledKernelOptions` that reads the resolved list, a function of the tree and the list, gives today's "cannot read" text for a list whose second path does not exist, with the path relative to the tree. The test calls that function because no fixed tree reaches the second text. Both texts are pinned whole, as literals around the scratch path | |
| `TestLowerLayerNamesItsLayerPath` (existing) | `internal/le/rfc/check_evidence_test.go` | AC-22: unchanged, it stays green after `readKernelFragment` is deleted and `enabledKernelOptions` reads `RuntimeKernelOptions` | |
| `TestModelReportsADriverNoFragmentSets` | `internal/appliance/modelreg_test.go` | AC-6, AC-28, for a model the test writes, each case through `model show` and through the doctor check. The model has a `nic` driver no fragment names, and beside it a `nic` driver at `=m` and a `boot-critical` driver at `=y`. Exactly one gap is reported, it names the first driver, and neither control's symbol appears in the report. More cases: the driver at `=n`, and at `is not set` after an earlier `=m`, for each kind; one set to a wrong value by an include, whose fix says "change" and names the include and not `runtime.config`, and whose message says that other kernels share the file, which the message of a value `runtime.config` set does not say. With every driver in its form, both surfaces report nothing. `model show` exits 0 in every case, and its stdout is the same bytes with and without the gap | |
| `TestModelReportsABootCriticalDriverBuiltAsAModule` | `internal/appliance/modelreg_test.go` | AC-17, AC-28, through `model show` and the doctor check: a `boot-critical` driver at `=m` is reported as the wrong form, with `=y` as the fix in the fragment that set it; the same driver at `=y` is clean | |
| `TestModelReportsANICDriverBuiltIn` | `internal/appliance/modelreg_test.go` | AC-19, AC-28, through `model show` and the doctor check: a `nic` driver at `=y` is reported as the wrong form, with `=m` as the fix in the fragment that set it; the same driver at `=m` is clean | |
| `TestModelDriversNotChecked` | `internal/appliance/modelreg_test.go` | AC-29, one case each: no `deploy/kernel/runtime` directory, no `runtime.require`, an include with no `.require`. `model show` prints every fact, says on stderr that the drivers were not checked with the missing file's path, names no driver as unset, and exits 0; the doctor check answers one warning with the same path, for two models that state drivers. A malformed third model is still reported | |
| `TestModelWithoutDriversReadsNoFragment` | `internal/appliance/modelreg_test.go` | AC-30: with no `deploy/kernel/runtime` directory, `model show generic` and `model show` of a model with no `drivers` print nothing on stderr and exit 0, and the doctor check reports nothing. The same tree with a model that states a driver does warn, so the silence is not a report that never runs | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | This spec adds no numeric input | N/A | N/A | N/A |

### Functional Tests

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `appliance-model-show` (planned by `spec-onie-1-hardware-model.md`; this spec adds three cases) | `test/appliance/appliance-model-show.ci` | AC-6 and AC-28 at the entry point: the test writes under its scratch root `deploy/kernel/runtime/kernel.config`, `kernel.require`, `runtime.config` and `runtime.require`, with an include and its `.config` and `.require` under `deploy/kernel/builder/common/`, and a model with one driver none of them sets and one the fragments set in its form. `model show` of that model exits 0, prints the facts on stdout, and on stderr names the first symbol, `deploy/kernel/runtime/runtime.config` and the form, and not the second symbol. A model whose drivers are all in their form prints nothing on stderr. AC-29: from a second scratch root with the same model and no fragment directory, stderr says the drivers were not checked, and the command exits 0. The cases are drafted in `test/draft/appliance/` and seen red before the comparison exists | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol and no peer.

## Files to Modify
- `internal/appliance/kernelreg.go` - `RuntimeKernelOptions`, the one reader of the runtime fragments: given the ordered fragment list `RuntimeKernelLayers` answers (`spec-onie-1-model-console-and-iso.md` also gives it each installer profile's list), the last value of each symbol a fragment names and the fragment that set it, or an error that wraps the `*fs.PathError` of a fragment it cannot read
- `internal/le/rfc/check_evidence.go` - `readKernelFragment` and `kernelUnsetSuffix` deleted first, then `enabledKernelOptions` derives its built-in set from `appliance.RuntimeKernelOptions` over the list it already resolves, and keeps one refusal text per call; the fourth header line is rewritten as a plain comment naming `appliance.RuntimeKernelOptions` and `appliance.RuntimeKernelLayers` (AC-23)
- `internal/appliance/doctor_checks.go` - the model check reports the driver gaps, and drivers it could not check, under `doctor-appliance-model`
- `internal/appliance/register_doctor_codes.go` - the `CodeMeta` of `doctor-appliance-model`, which `spec-onie-1-hardware-model.md` writes for a malformed file and an unreadable directory, also covers a model driver that no runtime kernel fragment requests in the form its kind needs, and drivers that could not be checked because the fragments could not be read
- `docs/architecture/appliance/kernel-profiles.md` - `RuntimeKernelOptions` as the one reader of the runtime fragments, read by the report and by `./le rfc check`, and the rule that a model's drivers are compared with the fragments in the form their kind needs

## Files to Create
- `internal/appliance/modelreg.go` - created by `spec-onie-1-hardware-model.md`, which lands first; this spec adds the comparison of a model's drivers with `RuntimeKernelOptions`
- `internal/appliance/cmd_model.go` - created by `spec-onie-1-hardware-model.md`; this spec adds the warnings `model show` prints on stderr
- `test/appliance/appliance-model-show.ci` - created by `spec-onie-1-hardware-model.md`; this spec adds the report cases, drafted in `test/draft/appliance/` and promoted

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No daemon config |
| YANG validation constraints | N-A | Same reason |
| YANG custom validators | N-A | Same reason |
| CLI commands/flags | No | `model show` gains report lines; no command or flag is added |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | N-A | Not a daemon config leaf |
| Functional test for new RPC/API | Yes | the report cases of `appliance-model-show.ci` |
| Pipe completeness | N-A | Offline tooling with no pipe |
| Env var registration | No | No environment variable is added |
| Doctor check for runtime dependencies | Yes | `doctor_checks.go`: the runtime fragment files the report reads, under the model check |
| Doctor code per problem class | Yes | `doctor-appliance-model`, build-host phase: a model driver the fragments leave unset or set in the wrong form, and drivers that could not be checked; its `CodeMeta` text covers both |
| Prometheus counters/metrics | N-A | Build-host tooling exports no metrics |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | The feature page is `spec-onie-1-shipped-models.md`'s |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | `model show` output only; `command-reference.md` describes the command, not each line |
| 4 | API/RPC added/changed? | No | No RPC |
| 5 | Plugin added/changed? | No | No plugin |
| 6 | Has a user guide page? | No | None |
| 7 | Wire format changed? | No | No wire |
| 8 | Plugin SDK/protocol changed? | No | Untouched |
| 9 | RFC behavior implemented, changed, or newly proven? | No | `./le rfc check` keeps its verdicts (AC-22) |
| 10 | Test infrastructure changed? | No | `./le rfc check` keeps its behavior; `rfc-conformance-gates.md` names no function this spec deletes |
| 11 | Affects daemon comparison? | No | Not a daemon feature |
| 12 | Internal architecture changed? | Yes | `docs/architecture/appliance/kernel-profiles.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors`; `kernel-profiles.md` and `rfc-conformance-gates.md` carry them |
| 17 | Existing docs show config/CLI/API examples for this area? | No | None |

## Design presentation

### What changes

`ze-host appliance model show <name>` and the doctor check say when the shared
runtime kernel's fragments do not request a model's driver in the form its
kind needs (built in for a boot-critical device, loadable for a physical NIC),
naming the symbol, the fragment file and the form. When they cannot read the
fragments, they say that the drivers were not checked. The runtime fragments get
one reader, which `./le rfc check` shares, and the second reader inside
`./le rfc check` is deleted. A request is not proof that the built kernel
holds the driver: the existing build check proves a built-in driver that
`runtime.require` asserts, and a unit's first boot proves the rest.

### Before and after

1. A model whose driver no runtime kernel fragment sets. Before: nothing says so, and the installed box has no management port. After: `ze-host appliance model show <name>` and the doctor check name the driver, the fragment file to edit, and whether it goes in as a module or built in.
2. The same command outside the Ze source tree. After: every fact of the model, and a warning that its drivers were not checked.
3. `./le doc consistency`. Before: a stale cross-reference for `check_evidence.go`. After: none.

### What the driver report prints

| Case | `model show <name>` | Doctor check, `doctor-appliance-model` |
|------|---------------------|-----------------------------------------|
| Every driver is in its kind's form | The facts on stdout, nothing on stderr, exit 0 | Nothing |
| One or more gaps (AC-28) | The facts on stdout, one warning per gap on stderr, exit 0 | One warning per gap |
| The fragments cannot be resolved or read (AC-29) | The facts on stdout, one warning on stderr that the drivers were not checked and why, exit 0 | One warning that the drivers were not checked and why |
| `generic`, or a model with no `drivers` (AC-30) | The facts on stdout, nothing on stderr, no fragment read, exit 0 | Nothing, no fragment read |

A `boot-critical` driver takes `=y`, a `nic` driver `=m`. The file a fix names
depends on where the value comes from:

| Value now | Fix |
|-----------|-----|
| No fragment names the symbol | Add the line to `deploy/kernel/runtime/runtime.config` |
| `=n`, `is not set`, the other kind's form, or any other value | Change it in the fragment that set the last value. An include is read after `runtime.config`, so a line added to `runtime.config` would lose to it. When the fragment is an include, the message also says that other kernels share the file: `efi-console.config`, for one, is also in the installer's `hardware` kernel |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Check each model's drivers against the built runtime kernel at `build` | The kernel-profiles page states there is one check of the runtime kernel and no second. NIC drivers are also modules, which the manifests cannot state. Comparing the model with the fragment files reports the same mistake earlier and adds no second kernel check |
| A second ordered reader in `internal/appliance` beside `readKernelFragment` | `check_evidence.go` already imports `internal/appliance`, so nothing forces two readers, and two readers of one file set can disagree about an override or an unset line with nothing to arbitrate (`ai/rules/no-layering.md`) |
| `RuntimeKernelOptions` resolves the fragments itself and marks a read failure with an error type of its own | `./le rfc check` needs `RuntimeKernelLayers` for the manifests, so it would resolve twice, and the type would only say which of two steps failed. With two calls, the call that failed says it |
| Reuse `ParseConfig` or the tunnel test's reader | The first adds nothing for `is not set` and lives under `internal/test`; the second keeps only `=y` |
| A fix that always names `runtime.config` | Every include is read after it, so for a symbol an include sets, the added line would change nothing |
| `model show` exits 1 when the drivers have a gap or could not be checked | The command is asked for the model's facts and prints them all. A script that reads a fact would fail for a reason outside the model file, and outside the source tree every model that states a driver would fail. The doctor check is the check |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | None in this spec | The choices of the set are in `spec-onie-1-shipped-models.md` | - |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- `model show` calls a comparison stub
   - Tests: the report cases of `appliance-model-show.ci`, `TestModelReportsADriverNoFragmentSets`
   - Files: `internal/appliance/modelreg.go`, `internal/appliance/cmd_model.go`
   - Verify: both fail because the stub reports nothing
2. **Phase: One reader** -- `readKernelFragment` deleted first, then `RuntimeKernelOptions` written and `enabledKernelOptions` moved onto it, and the header line rewritten
   - Tests: `TestRuntimeKernelOptionsFollowTheBuilder`, `TestKernelFragmentReadFailureNamesTheFile`, `TestKernelOptionsRefusalKeepsItsTwoTexts`, `TestLowerLayerNamesItsLayerPath` (existing, unchanged), `./le doc consistency` (AC-23)
   - Files: `kernelreg.go`, `internal/le/rfc/check_evidence.go`, `kernel-profiles.md`
   - Verify: the tests pass; `./le doc consistency` reports nothing for `check_evidence.go`, where before it reported the stale `// Related:` line
3. **Phase: The report** -- the comparison, `model show` and the doctor check
   - Tests: `TestModelReportsADriverNoFragmentSets`, `TestModelReportsABootCriticalDriverBuiltAsAModule`, `TestModelReportsANICDriverBuiltIn`, `TestModelDriversNotChecked`, `TestModelWithoutDriversReadsNoFragment`, `appliance-model-show.ci`
   - Files: `internal/appliance/modelreg.go`, `internal/appliance/cmd_model.go`, `doctor_checks.go`, `register_doctor_codes.go`
   - Verify: the tests pass

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | The user story has a working path |
| Correctness | A driver is clean in one form only, `=y` for a boot-critical device and `=m` for a physical NIC; the last value wins and `is not set` unsets |
| Naming | `RuntimeKernelOptions` sits beside `RuntimeKernelLayers` |
| Data flow | The runtime fragments have one product reader; `readKernelFragment` no longer exists |
| The report's streams | No line of the report is on stdout, and no gap or unread fragment changes the exit code of `model show` |
| Not checked is not unset | An error of `RuntimeKernelLayers` or of `RuntimeKernelOptions` never becomes a gap and never becomes silence |
| Operator errors and doctor codes | Each gap names the model, the symbol, its value now, the fragment file and the form, and ends with its fix, under `doctor-appliance-model`; the `CodeMeta` text covers gaps and drivers not checked |
| Rule: no layering | The old reader is deleted before the new one is written |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| One reader | `grep -n readKernelFragment internal/le/rfc/check_evidence.go` finds nothing; `TestLowerLayerNamesItsLayerPath` passes |
| The driver report | `TestModelReportsADriverNoFragmentSets`, `TestModelReportsABootCriticalDriverBuiltAsAModule`, `TestModelReportsANICDriverBuiltIn`, `TestModelDriversNotChecked`, `TestModelWithoutDriversReadsNoFragment` and `appliance-model-show.ci` pass |
| The two refusal texts | `TestKernelFragmentReadFailureNamesTheFile` and `TestKernelOptionsRefusalKeepsItsTwoTexts` pass |
| The doctor code's text | `./bin/ze-host show diagnostic doctor-appliance-model` names driver gaps and drivers not checked |
| The stale header | `./le doc consistency` reports nothing for `check_evidence.go` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Both callers give the reader only the list `RuntimeKernelLayers` answers, under the tree they judge, which for the report is the working directory |
| Error leakage | An unreadable fragment is named by its path, nothing else |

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
| The runtime fragments have one reader, `RuntimeKernelOptions` in `internal/appliance`, which the report and `./le rfc check` both read, and `readKernelFragment` is deleted | A second ordered reader beside `readKernelFragment` | Two readers of one file set can disagree with nothing to arbitrate (`ai/rules/no-layering.md`, `ai/rules/principles.md`) |
| A model's drivers are compared with the runtime fragments, which request them | A check of the built kernel at build | One kernel check exists and the page forbids a second; the fragment comparison reports the gap without building anything |
| The driver report is a warning on stderr that leaves `model show` at exit 0, for a gap and for fragments it cannot read | Exit 1 for either | The command answers with the model's facts, and the report is secondary; the doctor check is the check, and it says when it could not run |
| The reader answers the fragment that set each last value | A fix that always names `runtime.config` | Includes are read after `runtime.config` |
| `RuntimeKernelOptions` takes the list `RuntimeKernelLayers` answered | It resolves the list itself, and an error type of its own tells a read failure from a resolution failure | `./le rfc check` keeps two refusal texts, and which of the two calls failed already chooses between them. The path of an unreadable file is in the wrapped `*fs.PathError` |

## Known Limitations
- Both kernels start from `defconfig` (`builder.md`), so the report can name a driver no fragment sets that `defconfig` supplies anyway; the fix it gives (state it in a fragment) is still correct. `CONFIG_SATA_AHCI` and `CONFIG_BLK_DEV_SD` are that case today (`kernel-profiles.md`, "Facts"), which `spec-onie-1-shipped-models.md` states in `runtime.config` for that reason.
- The report proves that a fragment requests a symbol. A symbol the kernel build then drops, because one of its own dependencies is unmet, is not detected until the unit's first boot (R-6 of `spec-onie-1-shipped-models.md`) for a loadable driver, and for a built-in driver that exists on one architecture only, which `runtime.require` cannot assert.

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
- [ ] AC-6, AC-17, AC-19, AC-22, AC-23, AC-28, AC-29 and AC-30 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/appliance/`, `./le test unit pkg path ./internal/le/rfc/`, `./le test functional appliance`, `./le rfc check` and `./le doc consistency`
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

"Owed" below means that the closing agent had seen no result of that run when it
wrote this on 2026-12-24. Each log named was read by that agent.

### What Was Implemented
- Phase 2, the reader, landed in `cdf1af79d9`: `internal/appliance/kernelreg.go` `RuntimeKernelOptions` and `KernelOption`; `internal/le/rfc/check_evidence.go` `builtInKernelOptions`, called by `enabledKernelOptions`; `readKernelFragment` and that file's `kernelUnsetSuffix` deleted; the stale header line rewritten.
- The report: `internal/appliance/modeldrivers.go`, with `driverKind.form` (the one form of each kind), `requestedKernelOptions` (the two calls), `driverGaps` (one operator error for each gap) and `driversNotChecked`.
- Its two surfaces: `internal/appliance/cmd_model.go` `reportModelDrivers`, called by `runModelShow` after the facts, and `internal/appliance/doctor_checks.go` `checkModelDrivers`, called by `checkHardwareModels`.
- The text of `doctor-appliance-model` in `internal/appliance/register_doctor_codes.go` covers the gaps and the drivers not checked.

### Bugs Found/Fixed
- None in shipped code at closure. The review of phase 2 on 2026-12-22 found back-references missing from the header of `check_evidence.go`, fixed in `cdf1af79d9`.

### Documentation Updates
- `docs/architecture/appliance/kernel-profiles.md`: "One reader of the runtime fragments" (`cdf1af79d9`, and its second caller in commit A) and "A model's drivers against the fragments" (commit A). Anchors: `modeldrivers.go`, `cmd_model.go`, `doctor_checks.go`.
- `docs/guide/command-reference.md`, "ze appliance model": the comparison, and the exit code beside a driver warning. Anchor: `modeldrivers.go` `driverGaps`, `driversNotChecked`.
- `deploy/appliance/models/README.md`: what the two commands compare, and what that does not prove.
- `ai/INDEX.md` already names the report and its file.
- `./le doc index check` on 2026-12-24 has one finding, `docs/functional-tests.md` on `KernelSuite.argv`, which is not this spec's.
- Wiki pages left behind until the next wiki sync: `command-reference.md` ("ze appliance") and `appliance.md` ("Appliance management CLI"), which do not describe `appliance model` yet.

### Public Pages
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing |
|---------|-------------------------------|----------------------------------------|
| Feature declaration | none: `features/installation.md` read | Its scope gains the hardware model when a model ships (`spec-onie-1-shipped-models`) |
| User documentation | `docs/guide/command-reference.md`, "ze appliance model" | The warnings of `show` were missing; commit A adds them |
| User documentation | none: `docs/guide/appliance.md` read at `model show <name>` and at the `ze-host doctor` checks | "Show every fact of one hardware model" stays right, and the list of doctor checks says "includes" |
| Website-only and comparison | none: `git grep -il "hardware model\|appliance model\|doctor-appliance-model" -- website features docs/comparison.md` finds one news fragment | The two cells of `website/data/comparisons/nos.json` that link `doctor_checks.go` say that appliance checks are registered, which stays right |
| Wiki | `command-reference.md`, `appliance.md` | They have no `appliance model` |

### Deviations from Plan
- AC-29 has a functional test of its own, `test/appliance/appliance-model-show-unchecked.ci`, and is not a case of `appliance-model-show.ci`. One `.ci` runs in one directory, and AC-29 needs a directory with no fragments.
- The comparison is in `internal/appliance/modeldrivers.go`, and its five tests are in `modeldrivers_test.go`. The plan put them in `modelreg.go` and `modelreg_test.go`. The registry reads model files, and the comparison reads kernel fragments.
- `docs/guide/command-reference.md` changed. Row 3 of the Documentation Update Checklist says that it does not.
- Phase 2 landed before phases 1 and 3, in the commit of `spec-onie-1-hardware-model`.
- `warnModel` (`cmd_model.go`) is shared with `spec-onie-1-model-in-appliance-config`, whose config check calls it too.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | The Documentation Update Checklist answered No for the command reference, because it "describes the command, not each line" | The page states when `show` exits 0 and what reaches stderr, so the warnings made it incomplete | Implementation of phase 3 | The page is in commit A |
| assumption | "Functional Tests" planned AC-29 as a second scratch root of one `.ci` | A `.ci` has one working directory | Drafting the test | A second file |
| approach | The break prepared for `appliance-model-show.ci` changes the word for a default console and the rows of `model list` | That red proves the older assertions, and says nothing of the driver warning | Closure, by reading the overlay | The suite ran on a build with the `driver-report-no-gaps` overlay, and this test alone failed (`job-onie-reader-*.log`, "no-gaps") |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| One reader of the fragments, shared with `./le rfc check` | Done | `internal/appliance/kernelreg.go` `RuntimeKernelOptions`; `internal/le/rfc/check_evidence.go` `builtInKernelOptions` | `cdf1af79d9` |
| `model show` and the doctor check report each driver not in its form | Done | `modeldrivers.go` `driverGaps`; `cmd_model.go` `reportModelDrivers`; `doctor_checks.go` `checkModelDrivers` | |
| Both say when the drivers were not checked, and why | Done | `modeldrivers.go` `driversNotChecked` | |
| The stale cross-reference | Done | The fourth header line of `check_evidence.go` | `cdf1af79d9` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-6 | Done | `TestModelReportsADriverNoFragmentSets`, `appliance-model-show.ci` | |
| AC-17 | Done | `TestModelReportsABootCriticalDriverBuiltAsAModule` | |
| AC-19 | Done | `TestModelReportsANICDriverBuiltIn` | |
| AC-22 | Done | `TestRuntimeKernelOptionsFollowTheBuilder`, `TestKernelFragmentReadFailureNamesTheFile`, `TestKernelOptionsRefusalKeepsItsTwoTexts`, `TestLowerLayerNamesItsLayerPath` | All four pass. The `internal/le/rfc` package has three other failures, which the message of `cdf1af79d9` names as known |
| AC-23 | Done | `./le doc consistency check` | |
| AC-28 | Done | The three `TestModelReports` tests, `appliance-model-show.ci` | |
| AC-29 | Done | `TestModelDriversNotChecked`, `appliance-model-show-unchecked.ci` | |
| AC-30 | Done | `TestModelWithoutDriversReadsNoFragment`, `appliance-model-show-unchecked.ci` | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestRuntimeKernelOptionsFollowTheBuilder`, `TestKernelFragmentReadFailureNamesTheFile` | Done | `internal/appliance/kernelreg_test.go` | |
| `TestKernelOptionsRefusalKeepsItsTwoTexts` | Done | `internal/le/rfc/check_evidence_test.go` | |
| `TestLowerLayerNamesItsLayerPath` | Done | `internal/le/rfc/check_evidence_test.go` | An existing test, kept as it was |
| `TestModelReportsADriverNoFragmentSets`, `TestModelReportsABootCriticalDriverBuiltAsAModule`, `TestModelReportsANICDriverBuiltIn`, `TestModelDriversNotChecked`, `TestModelWithoutDriversReadsNoFragment` | Changed | `internal/appliance/modeldrivers_test.go` | Another file than planned |
| `appliance-model-show` | Done | `test/appliance/appliance-model-show.ci` | Its expected list of known models gains the new model `marble-4`; every other earlier assertion stays |
| `appliance-model-show-unchecked` | Changed | `test/appliance/appliance-model-show-unchecked.ci` | Beyond the plan |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/appliance/kernelreg.go`, `internal/le/rfc/check_evidence.go` | Done | `cdf1af79d9` |
| `internal/appliance/doctor_checks.go`, `register_doctor_codes.go`, `cmd_model.go` | Done | |
| `internal/appliance/modelreg.go` | Changed | Only a header line; the comparison is in `modeldrivers.go` |
| `docs/architecture/appliance/kernel-profiles.md` | Done | |
| `test/appliance/appliance-model-show.ci` | Done | |

### Audit Summary
- **Total items:** 4 requirements, 8 acceptance criteria, 9 unit tests, 2 functional tests, the planned files
- **Done:** all are implemented; "Pre-Commit Verification" states the runs
- **Partial:** none
- **Skipped:** none
- **Changed:** recorded in "Deviations from Plan"

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| The builder says when the fragments do not request a model's driver in its form | unit, red seen | With `driverGaps` answering nothing, `TestModelReportsADriverNoFragmentSets`, `TestModelReportsABootCriticalDriverBuiltAsAModule` and `TestModelReportsANICDriverBuiltIn` fail (`red-reader-no-gaps.log`). With `=m` accepted for each kind the boot-critical test fails (`red-reader-m-passes.log`), and with `=y` accepted the NIC test fails (`red-reader-y-passes.log`) |
| The same, from the command an operator runs | functional | `appliance-model-show.ci` passes against `ze` built from this tree (`draft-tree.log`). `draft-break-model-ci.log` is a red of its console assertion. With the `driver-report-no-gaps` overlay it is the only test that fails (`job-onie-reader-*.log`, "no-gaps") |
| The fix names the file that holds the last line, and says when other kernels share it | unit, red seen | `red-reader-fix-names-runtime.log` and `red-reader-no-shared-note.log` each fail in the include case |
| A check that could not run says so | unit and functional, red seen | With an unread list answered as an empty one, `TestModelDriversNotChecked` fails (`red-reader-unread-is-unset.log`), and `appliance-model-show-unchecked.ci` fails with "output does not contain "deploy/kernel/runtime/kernel.config not found"" (`draft-driver-report-unread-is-unset.log`). It passes on the tree (`draft-tree.log`) |
| One reader, with every verdict of `./le rfc check` unchanged | unit, red seen; comparison of two reports | The overlay without the reader fails both `kernelreg_test.go` tests (`job-unit-pkg-e2f76cca.log`, 2026-12-22), and the refusal overlay fails both refusal texts (`job-unit-pkg-b576610f.log`, 2026-12-22). The message of `cdf1af79d9` says that the report of `./le rfc check` was identical before and after. The two reports of 2026-12-23, `job-rfc-check-f2bb299a.log` and `job-rfc-check-new-4fea72ad.log`, are the same text; which source each ran on is known from the file name alone |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Nothing in scope is left undone. The shipped models and the fragment lines they need were never in this spec | - | `plan/post-release/features/spec-onie-1-shipped-models.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | Written under `tmp/review/` by `./le spec review record`, after this text, because the record pins the content that lands |
| `./le spec review check` | run after the record, before commit A |
| Rounds | 1 |
| Reviewer lenses used | logic and guards, wiring, edge cases, operator messages, security, style, design documents, spec completeness |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | 0 BLOCKER, 0 ISSUE in the code, the tests and the pages | - | - |

NOTE, not fixed: the doctor report of a driver gap is proven through the check by unit tests, and no `.ci` drives it through `ze doctor` (`test/ui/doctor-appliance-model.ci` proves that the check is reached there, for a malformed file).

Security: the report reads only the files `RuntimeKernelLayers` names under the working directory. A symbol reaches a message only after the registry accepted it, and a fragment's value is quoted (`KernelOption.statement`). `driverKind.form` panics only on a kind that the registry never gives an accepted file. No step runs a command or allocates by a size that input states.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/appliance/modeldrivers.go`, `internal/appliance/modeldrivers_test.go` | Yes | Both read whole on 2026-12-24 |
| `test/appliance/appliance-model-show.ci`, `test/appliance/appliance-model-show-unchecked.ci` | Yes | `ls -l test/appliance` on 2026-12-24, after promotion: 4.8K and 2.2K |
| `website/changes/fragments/onie-1-runtime-fragment-reader.md` | Yes | Written at closure |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-6, AC-17, AC-19, AC-28, AC-29, AC-30 | The five tests of `modeldrivers_test.go` pass | `ok github.com/ze-software/ze/internal/appliance 32.887s` (`job-unit-pkg-52bd5f28.log`, 2026-12-24). An earlier run that day (`job-unit-pkg-0fbd9cdd.log`) was red with nine failures, none of them one of these tests: four tests of config push could not bind a socket under a long temporary path, four are of the initrd cache, and one is `TestISOBuildUsesTheAdmittedModuleDirectory` |
| AC-6, AC-28, AC-29, AC-30 | The two functional tests pass | `draft-tree.log` (2026-12-24, before promotion): `pass 8/8 100.0%`, with `appliance-model-show` and `appliance-model-show-unchecked` among the eight. Both pass at their promoted paths (`job-onie-live-5c9be14d.log`) |
| AC-22 | One reader, and the old one is gone | `grep readKernelFragment` over the Go files of `internal/` finds nothing on 2026-12-24. The four tests pass (`job-unit-pkg-b30ebcb9.log`). `./le rfc check` runs to its end (`job-onie-final2-*.log`), and none of its refusals is about a runtime kernel fragment |
| AC-23 | No stale cross-reference in `check_evidence.go` | `./le doc consistency check` on 2026-12-24 reports for this file only its length. Three warnings name it as the target that `summary.go`, `check_quote.go` and `check_baseline.go` lack a reference to, and are findings of those files |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze-host appliance model show <name>`, a driver no fragment names | `test/appliance/appliance-model-show.ci` | Read: `marble-4` names one driver no fragment sets and one in its form. It matches the warning, the fix line and exit 0, and rejects the second symbol. `basalt-9`, whose drivers are in their form, has an empty stderr |
| `ze-host appliance model show <name>`, no fragments | `test/appliance/appliance-model-show-unchecked.ci` | Read: it matches the facts, the warning with the missing file, the fix and exit 0, and rejects any `CONFIG_` name |
| `ze-host doctor` with that model | none planned | The tests of `modeldrivers_test.go` run the doctor check beside the command and compare its whole findings |
| `./le rfc check` over a `linux:` layer path | none planned | `TestLowerLayerNamesItsLayerPath` judges `linux:` paths through `enabledKernelOptions` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-9 | confirmed | The fixture of `TestLowerLayerNamesItsLayerPath`, read on 2026-12-24, holds `=m`, `=n` and a string value, unset lines, a base profile, and an include that sets an option `runtime.config` unset. The cases pin each verdict. It passes in the package run of 2026-12-24 (`job-unit-pkg-b30ebcb9.log`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `kernel-profiles.md`, "A model's drivers against the fragments" | `modeldrivers.go` `driverKind.form`, `driverGaps`, `driversNotChecked`; `cmd_model.go` `reportModelDrivers` | Yes |
| `kernel-profiles.md`, "One reader of the runtime fragments": two callers | `requestedKernelOptions` and `builtInKernelOptions` are the only callers outside tests | Yes |
| `command-reference.md`, "ze appliance model": the warnings and exit code 0 | `cmd_model.go` `runModelShow` answers `exitOK` after `reportModelDrivers` | Yes |
| `deploy/appliance/models/README.md`: a driver with no warning is requested, not proven | `RuntimeKernelOptions` reads fragments only | Yes |
| RFC behavior: no | The diff cites no RFC and changes no tagged test | Yes |
