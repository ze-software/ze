# Spec: onie-1 -- one reader of the runtime kernel fragments, and the model driver report

| Field | Value |
|-------|-------|
| Status | design |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | The driver report serves the hardware model input, added platform support for the builder; today's images build and boot without it. |
| RFC gaps | - |
| Depends | spec-onie-1-hardware-model (the model file's `drivers` key, `model show` and the doctor check this report extends) |
| Phase | DESIGN |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-11-29 |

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
   `RuntimeKernelLayers`, walks the fragments `RuntimeKernelLayers` answers,
   in the builder's order, and answers for each symbol a fragment names its
   last value: built in (`=y`), loadable (`=m`), unset
   (`# CONFIG_X is not set`), or another value as written. `./le rfc check`
   reads the same answer: `readKernelFragment` and `kernelUnsetSuffix` are
   deleted from `internal/le/rfc/check_evidence.go`, never kept beside the
   new reader (`ai/rules/no-layering.md`), and `enabledKernelOptions` keeps
   only the `=y` symbols of the answer, with its refusal texts unchanged.
2. **The report.** `model show` and the doctor check `doctor-appliance-model`
   report a model driver the fragments leave unset, a boot-critical driver
   that is not `=y`, and a NIC driver that is not `=m`, naming the model, the
   symbol, the fragment file to add it to, and the form its kind needs.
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
- [ ] `docs/contributing/rfc-conformance-gates.md`, "The lower-layer annotation"
  → Constraint: a `linux:` layer path counts an option enabled only at `=y`, a later `is not set` disables it, and `m` does not count.
- [ ] `ai/doors/le-tooling.md`, "Boundaries"
  → Constraint: never import `internal/le` from product code; a helper both sides need lives outside `internal/le`.

**Key insights:**
- `check_evidence.go` already imports `internal/appliance` for `RuntimeKernelLayers`, so the one reader goes where both callers reach it, and `internal/appliance` imports no `internal/le` package for it.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/appliance/kernelreg.go` - `RuntimeKernelLayers` answers the runtime kernel's fragments and manifests: `gokrazy/kernel/kernel.config`, a `# ze-base:` profile when one is declared, `gokrazy/kernel/runtime.config`, then each `# ze-include:` fragment under `tools/kernel-builder/common/` (today `efi-console`, which `kernel.config` includes).
- [ ] `internal/le/rfc/check_evidence.go` - `enabledKernelOptions` walks the fragments `appliance.RuntimeKernelLayers` answers and reads each with its own `readKernelFragment`, which records `=y` as enabled, every other value as not, and a `# CONFIG_X is not set` line as not; later fragments override earlier ones and every include comes after every profile fragment. Its fourth header line is `// Related: internal/appliance/kernelreg.go -- RuntimeKernelLayers, ...`, which `checkCrossRefs` (`internal/le/doc/consistency/consistency.go`) resolves from the directory of the file that holds it, finds no file under `internal/le/rfc`, and reports as stale.
- [ ] `internal/appliance/kernelreq.go` - `readKernelConfig` reads the configuration a build emits and counts a symbol as enabled only at `=y`, for the one check of a built kernel.
- [ ] `internal/test/kernelfeature/kernelfeature.go` - `ParseConfig` keeps each `CONFIG_X=<value>` line and adds nothing for `# CONFIG_X is not set`, so an unset symbol and one the file never names read the same; `TestZesKernelBuildsEveryFeatureIn` merges `kernel.config` and `runtime.config` with it and wants `=y`.
- [ ] `internal/component/iface/tunnel_test.go` - `TestTunnelKindsAllHaveKernelSupport` reads `runtime.config` and `runtime.require` with its own two readers (`requestedSymbols` keeps a symbol only at `=y`).
- [ ] `internal/component/ike/dataplane/xfrm_kernelsym_linux_test.go` `TestXfrmTransformsHaveRequiredKernelSymbol`, `internal/le/setup/docker/kernel/hostdeps_test.go` `TestHostDependencyOptionsAreInTheRuntimeProfile` - each compares its own table of symbols with the fragment files.

**Behavior to preserve:**
- Every `linux:` layer verdict of `./le rfc check`, and its refusal texts.
- `readKernelConfig` and the one check of a built kernel.
- The four test readers above, each comparing its own table.

**Behavior to change:**
- The runtime fragments have one reader in product code, `RuntimeKernelOptions` (AC-22).
- `model show` and the doctor check report a model driver not requested in its kind's form (AC-6, AC-17, AC-19).
- `./le doc consistency` reports nothing for `check_evidence.go` (AC-23).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The runtime kernel's fragment list | `internal/appliance/kernelreg.go` `RuntimeKernelLayers` | Answers the fragments and manifests of the runtime kernel in the builder's order; `./le rfc check` already reads it | extends: `RuntimeKernelOptions` reads the fragment files it answers, so no second resolution of which files make the runtime kernel is added |
| Readers of the runtime fragments | `check_evidence.go` `enabledKernelOptions`, `readKernelFragment`; `kernelreq.go` `readKernelConfig`; `kernelfeature.go` `ParseConfig`; the tunnel, XFRM and host-dependency tests | Read symbol values out of the fragments, or out of a build's emitted configuration | replaces `readKernelFragment`: the runtime fragments get one reader, `RuntimeKernelOptions`, with `readKernelFragment`'s semantics (later wins, includes last, `is not set` unsets), and `enabledKernelOptions` derives its built-in set from it. `readKernelConfig` reads a build's output, not the fragments, and stays. `readKernelRequire` reads the manifests and stays. `ParseConfig` is not reused: it adds nothing for `is not set` and lives under `internal/test`, which no non-test file of `internal/appliance` imports. `requestedSymbols` keeps only `=y`, so it cannot answer `=m`. The four tests stay: each compares its own table, none a model's drivers |
| Kernel requirement manifests and the one kernel check | `kernelreq.go` `enforceKernelRequirements`, the `.require` files | Prove a built kernel carries the `=y` symbols its manifests name | does not apply: the report adds no check of a built kernel. Which model driver is asserted in `runtime.require` is `spec-onie-1-shipped-models.md` |
| Loadable hardware drivers | `kernel-profiles.md` "Built in or loadable", "Loading driver modules on the device" | Builds physical NIC drivers as modules and loads them at `ze start`; boot-critical devices are built in | extends: the report holds each model driver to the form that rule gives its kind, so a NIC driver a fragment builds in is reported as the wrong form too |
| The appliance doctor checks | `internal/appliance/doctor_checks.go` `applianceDoctorChecks` | The build-host checks, the model check among them (`spec-onie-1-hardware-model.md`) | extends: the model check also reports the driver gaps, under the same `doctor-appliance-model` code |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | The report iterates the registry's models and their drivers; no code names a model or a driver symbol |
| `ai/doors/appliance.md` | Boundaries | the door covering every `internal/appliance` file | "The `./ze` launcher binary has no `ze_setup`" | agrees | The report names a fragment file to edit, and any command it prints goes through `kernelbuilder.HostDriver` |
| `ai/doors/le-tooling.md` | Boundaries | the door covering `internal/le/rfc/check_evidence.go` | "A helper both sides need lives" | agrees | The fragment reader is needed by the report in `internal/appliance` and by `./le rfc check` in `internal/le/rfc`, so it lives in `internal/appliance`, which `check_evidence.go` already imports; `internal/appliance` imports no `internal/le` package |
| `ai/doors/le-tooling.md` | Where it sits | the door covering the `.ci` file this spec extends | "Functional `.ci` files live under `test/<suite>/` and run through" | agrees | The report's entry-point case is added to `appliance-model-show.ci` in `test/appliance/`, drafted in `test/draft/appliance/` first |
| `docs/architecture/appliance/kernel-profiles.md` | Decisions | `// Design:` page of `kernelreg.go`; a page this spec modifies | "there is no second check and no other kernel to check." | agrees | The built runtime kernel keeps its one check. The report reads the fragment files and never a built kernel, so it is no second check of that kernel. The page gains `RuntimeKernelOptions` as the one reader of the runtime fragments, read by the report and by `./le rfc check`, and the rule that a model's drivers are compared with the fragments in the form their kind needs |
| `docs/architecture/appliance/build-artifacts.md` | Decisions | `// Design:` page of `doctor_checks.go` | "Doctor checks test for the artifact, not for the build tool." | agrees | The driver report tests the model files and the runtime fragment files, never a build tool, a built kernel or a cached kernel |
| `docs/architecture/appliance/iso-installer.md` | Traps | anchored to `doctor_checks.go` | | silent | The page's anchor on `doctor_checks.go` covers the ISO prerequisite checks (GRUB, xorriso); the driver report this spec adds to the model check reads no ISO input and changes no ISO check |
| `docs/contributing/rfc-conformance-gates.md` | The lower-layer annotation | `// Design:` page of `internal/le/rfc/check_evidence.go` | "a later `# CONFIG_<name> is not set` disables it; `m` does not count, because the build accepts a required option only at `=y`" | agrees | `enabledKernelOptions` keeps that rule: it counts as enabled only a symbol whose last value `RuntimeKernelOptions` answers as built in. The fragments, their order, the base profile and the includes are the ones the page names. The page names the producer as `(*evidenceReader).layerPathGap`, which stays, and does not name `readKernelFragment`, so no sentence of it becomes wrong; `TestLowerLayerNamesItsLayerPath` proves the behavior unchanged (AC-22) |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze-host appliance model show <name>`, the doctor check, and `./le rfc check`.
- Format at entry: the runtime kernel fragment files `RuntimeKernelLayers` names, and a model's `drivers` list.

### Transformation Path
1. `RuntimeKernelOptions` walks the fragments `RuntimeKernelLayers` answers in the builder's order and answers the last value of each symbol a fragment names; a symbol no fragment names is absent, which a caller reads as not requested. A fragment it cannot read is an error that names the file.
2. For each driver of a model, the report compares the answer with the driver's kind: a boot-critical driver must be `=y`, a NIC driver `=m`. An absent or unset symbol, or another value, is reported with the model, the symbol, the fragment file to add it to (`gokrazy/kernel/runtime.config`), and the form. A NIC driver at `=y` is the wrong form, as "Built in or loadable" has it.
3. `model show` and the doctor check print the report; the other commands do not.
4. `enabledKernelOptions` keeps the `=y` symbols of the same answer for `./le rfc check`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `internal/le/rfc` ↔ `internal/appliance` | `check_evidence.go` calls `appliance.RuntimeKernelOptions` on the import it already has | No |

### Changed-Wire Census

**Search evidence:** no file format changes: the fragment files keep their grammar, and the change is which code reads them. Scope searched: `internal`, `cmd` and `test` for `runtime.config`, `RuntimeKernelLayers`, `readKernelFragment`, `kernelUnsetSuffix` and `is not set`. Positive control: `readKernelFragment` and `kernelUnsetSuffix` are found only in `check_evidence.go`; `RuntimeKernelLayers` in `kernelreg.go` and `check_evidence.go`. Every reader the search finds is a row below.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| runtime kernel fragment files | writer | `gokrazy/kernel/kernel.config`, `gokrazy/kernel/runtime.config`, `tools/kernel-builder/common/*.config`, written by hand | hand-edited fragments | preserved: this spec changes no fragment; the rows the shipped models need are `spec-onie-1-shipped-models.md` |
| runtime kernel fragment files | reader | `internal/appliance/kernelreg.go` `RuntimeKernelOptions` | new | the one product reader, with `readKernelFragment`'s semantics |
| runtime kernel fragment files | reader | `internal/le/rfc/check_evidence.go` `readKernelFragment` | reads `=y` and `is not set` per fragment | replaced: deleted, `enabledKernelOptions` reads `RuntimeKernelOptions`; `TestLowerLayerNamesItsLayerPath` guards the semantics |
| runtime kernel fragment files | reader | the kernel builder (`internal/appliance/kernelbuilder`), through `RuntimeKernelLayers` | merges the fragments into the build's configuration | preserved |
| runtime kernel fragment files | reader | `kernelfeature.go` `ParseConfig`, `tunnel_test.go` `requestedSymbols`, `xfrm_kernelsym_linux_test.go`, `hostdeps_test.go`, `install_fixture.go` `assertRuntimeKernelComposition` | test readers of their own tables | preserved: each keeps its own table and file list |

### Integration Points
- `RuntimeKernelLayers` - names the fragment files `RuntimeKernelOptions` reads.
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
| A-9 | `TestLowerLayerNamesItsLayerPath` pins every semantic of `readKernelFragment` that `./le rfc check` relies on: `=m`, `=n` and a string not enabled, a later `is not set` disabling, a base profile and an include read where the builder reads them | `internal/le/rfc/check_evidence_test.go`, through `layerPathGap` | A `linux:` verdict changes silently when the reader moves | The test passes unchanged after the move, and `TestRuntimeKernelOptionsFollowTheBuilder` covers the same cases on the new reader | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-3 | A model names a driver that no runtime fragment sets | The installed box has no management port | The doctor check and `model show` report it for any model, naming the symbol, the fragment file to add it to, and the form its kind takes; for a shipped model the registry test of `spec-onie-1-shipped-models.md` fails |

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
| `./le rfc check` over a `linux:` layer path | → | `enabledKernelOptions` on `RuntimeKernelOptions` | `TestLowerLayerNamesItsLayerPath` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-6 | A model names a driver that the runtime fragments, resolved in order, leave unset | `model show` and the doctor check name the model, the symbol, the fragment file to add it to, and the form its kind needs | A model whose every driver is set in the form its kind needs is reported clean. That proves a fragment requests the driver, not that a built kernel carries it; only a built-in driver `runtime.require` asserts is also proven in the built kernel |
| AC-17 | A model names a boot-critical driver that the fragments set to `=m` | `model show` and the doctor check report the wrong form and say it must be built in, because modules load at `ze start`, after the root is mounted | A boot-critical driver at `=y` is clean |
| AC-19 | A model names a physical NIC driver that the fragments set to `=y` | `model show` and the doctor check report the wrong form and say it must be loadable (`=m`), because `kernel-profiles.md` "Built in or loadable" builds a driver for physical hardware as a module, so a guest holds only the drivers of the devices it has | A NIC driver at `=m` is clean. No form other than the one its kind takes is clean, for either kind |
| AC-22 | The runtime fragments after this work, read by the report and by `./le rfc check` | One function, `RuntimeKernelOptions` in `internal/appliance`, reads them, in the order `RuntimeKernelLayers` answers, and both callers take their values from it: `readKernelFragment` and `kernelUnsetSuffix` no longer exist in `check_evidence.go`. `TestRuntimeKernelOptionsFollowTheBuilder` shows a later fragment overriding an earlier one, an include overriding every profile fragment, a later `is not set` unsetting, `=m` told apart from `=y`, `=n` and a string answered as other values, a symbol no fragment names answered as absent, and an unreadable fragment refused by name. `TestLowerLayerNamesItsLayerPath` passes with no edit | Every `linux:` layer verdict of `./le rfc check` survives unchanged, because the rule it applies (built in only, the last value wins) is unchanged; only the code that reads the files moves |
| AC-23 | `./le doc consistency` after this work | It reports no cross-reference finding for `internal/le/rfc/check_evidence.go`. Before the fix, its fourth header line, a `// Related:` line naming the appliance package's `kernelreg.go` by its path from the repository root, is reported as a stale reference, because `checkCrossRefs` resolves a `// Related:` target from the directory of the file that holds it | The header still tells a reader where the kernel config it judges comes from, as a plain comment naming `appliance.RuntimeKernelOptions` and `appliance.RuntimeKernelLayers`. A path relative to `internal/le/rfc` would resolve, but `checkCrossRefs` would then want a back-reference in `kernelreg.go`, product code that does not otherwise name the tooling that reads it |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 3 | Learns that a model names a driver no runtime fragment states | registry scan -> comparison with the runtime fragments -> `model show` and the doctor check, with the fix | `test/appliance/appliance-model-show.ci`, `TestModelReportsADriverNoFragmentSets` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestRuntimeKernelOptionsFollowTheBuilder` | `internal/appliance/kernelreg_test.go` | AC-22: over a scratch tree of fragments with a base profile and an include, `RuntimeKernelOptions` answers a later fragment's value over an earlier one's, an include's over every profile fragment's, unset for a later `is not set`, `=m` apart from `=y`, `=n` and a string as other values, a symbol no fragment names as absent, and an error naming an unreadable fragment | |
| `TestLowerLayerNamesItsLayerPath` (existing) | `internal/le/rfc/check_evidence_test.go` | AC-22: unchanged, it stays green after `readKernelFragment` is deleted and `enabledKernelOptions` reads `RuntimeKernelOptions` | |
| `TestModelReportsADriverNoFragmentSets` | `internal/appliance/modelreg_test.go` | AC-6, for a model the test writes, through `model show` and the doctor check | |
| `TestModelReportsABootCriticalDriverBuiltAsAModule` | `internal/appliance/modelreg_test.go` | AC-17 | |
| `TestModelReportsANICDriverBuiltIn` | `internal/appliance/modelreg_test.go` | AC-19: a NIC driver at `=y` is reported as the wrong form, with `=m` as the fix | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | This spec adds no numeric input | N/A | N/A | N/A |

### Functional Tests

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `appliance-model-show` (planned by `spec-onie-1-hardware-model.md`; this spec adds one case) | `test/appliance/appliance-model-show.ci` | AC-6 at the entry point: the test writes a scratch `gokrazy/kernel/kernel.config` and `runtime.config` under its scratch root and a model whose driver neither sets; `model show` of that model prints the report line naming the symbol, `gokrazy/kernel/runtime.config` and the form. The case is drafted in `test/draft/appliance/` and seen red before the comparison exists | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol and no peer.

## Files to Modify
- `internal/appliance/kernelreg.go` - `RuntimeKernelOptions`, the one reader of the runtime fragments: over the fragments `RuntimeKernelLayers` answers, in the builder's order, through an unexported reader of an ordered fragment list (which `spec-onie-1-model-console-and-iso.md` also applies to each installer profile's resolution), the last value of each symbol a fragment names, and an error naming a fragment it cannot read
- `internal/le/rfc/check_evidence.go` - `readKernelFragment` and `kernelUnsetSuffix` deleted first, then `enabledKernelOptions` derives its built-in set from `appliance.RuntimeKernelOptions`, keeping its refusal texts; the fourth header line is rewritten as a plain comment naming `appliance.RuntimeKernelOptions` and `appliance.RuntimeKernelLayers` (AC-23)
- `internal/appliance/doctor_checks.go` - the model check reports the driver gaps under `doctor-appliance-model`
- `docs/architecture/appliance/kernel-profiles.md` - `RuntimeKernelOptions` as the one reader of the runtime fragments, read by the report and by `./le rfc check`, and the rule that a model's drivers are compared with the fragments in the form their kind needs

## Files to Create
- `internal/appliance/modelreg.go` - created by `spec-onie-1-hardware-model.md`, which lands first; this spec adds the comparison of a model's drivers with `RuntimeKernelOptions`
- `internal/appliance/cmd_model.go` - created by `spec-onie-1-hardware-model.md`; this spec adds the report lines `model show` prints
- `test/appliance/appliance-model-show.ci` - created by `spec-onie-1-hardware-model.md`; this spec adds the report case, drafted in `test/draft/appliance/` and promoted

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No daemon config |
| YANG validation constraints | N-A | Same reason |
| YANG custom validators | N-A | Same reason |
| CLI commands/flags | No | `model show` gains report lines; no command or flag is added |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | N-A | Not a daemon config leaf |
| Functional test for new RPC/API | Yes | the report case of `appliance-model-show.ci` |
| Pipe completeness | N-A | Offline tooling with no pipe |
| Env var registration | No | No environment variable is added |
| Doctor check for runtime dependencies | Yes | `doctor_checks.go`: the runtime fragment files the report reads, under the model check |
| Doctor code per problem class | Yes | `doctor-appliance-model`, build-host phase: a model driver the fragments leave unset or set in the wrong form |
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
naming the symbol, the fragment file and the form. The runtime fragments get
one reader, which `./le rfc check` shares, and the second reader inside
`./le rfc check` is deleted. A request is not proof that the built kernel
holds the driver: the existing build check proves a built-in driver that
`runtime.require` asserts, and a unit's first boot proves the rest.

### Before and after

1. A model whose driver no runtime kernel fragment sets. Before: nothing says so, and the installed box has no management port. After: `ze-host appliance model show <name>` and the doctor check name the driver, the fragment file to add it to, and whether it goes in as a module or built in.
2. `./le doc consistency`. Before: a stale cross-reference for `check_evidence.go`. After: none.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Check each model's drivers against the built runtime kernel at `build` | The kernel-profiles page states there is one check of the runtime kernel and no second. NIC drivers are also modules, which the manifests cannot state. Comparing the model with the fragment files reports the same mistake earlier and adds no second kernel check |
| A second ordered reader in `internal/appliance` beside `readKernelFragment` | `check_evidence.go` already imports `internal/appliance`, so nothing forces two readers, and two readers of one file set can disagree about an override or an unset line with nothing to arbitrate (`ai/rules/no-layering.md`) |
| Reuse `ParseConfig` or the tunnel test's reader | The first adds nothing for `is not set` and lives under `internal/test`; the second keeps only `=y` |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | None in this spec | The choices of the set are in `spec-onie-1-shipped-models.md` | - |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- `model show` calls a comparison stub
   - Tests: the report case of `appliance-model-show.ci`, `TestModelReportsADriverNoFragmentSets`
   - Files: `internal/appliance/modelreg.go`, `internal/appliance/cmd_model.go`
   - Verify: both fail because the stub reports nothing
2. **Phase: One reader** -- `readKernelFragment` deleted first, then `RuntimeKernelOptions` written and `enabledKernelOptions` moved onto it, and the header line rewritten
   - Tests: `TestRuntimeKernelOptionsFollowTheBuilder`, `TestLowerLayerNamesItsLayerPath` (existing, unchanged), `./le doc consistency` (AC-23)
   - Files: `kernelreg.go`, `internal/le/rfc/check_evidence.go`, `kernel-profiles.md`
   - Verify: the tests pass; `./le doc consistency` reports nothing for `check_evidence.go`, where before it reported the stale `// Related:` line
3. **Phase: The report** -- the comparison, `model show` and the doctor check
   - Tests: `TestModelReportsADriverNoFragmentSets`, `TestModelReportsABootCriticalDriverBuiltAsAModule`, `TestModelReportsANICDriverBuiltIn`, `appliance-model-show.ci`
   - Files: `internal/appliance/modelreg.go`, `internal/appliance/cmd_model.go`, `doctor_checks.go`
   - Verify: the tests pass

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | The user story has a working path |
| Correctness | A driver is clean in one form only, `=y` for a boot-critical device and `=m` for a physical NIC; the last value wins and `is not set` unsets |
| Naming | `RuntimeKernelOptions` sits beside `RuntimeKernelLayers` |
| Data flow | The runtime fragments have one product reader; `readKernelFragment` no longer exists |
| Operator errors and doctor codes | Each report line names the model, the symbol, the fragment file and the form, under `doctor-appliance-model` |
| Rule: no layering | The old reader is deleted before the new one is written |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| One reader | `grep -n readKernelFragment internal/le/rfc/check_evidence.go` finds nothing; `TestLowerLayerNamesItsLayerPath` passes |
| The driver report | `TestModelReportsADriverNoFragmentSets`, `TestModelReportsABootCriticalDriverBuiltAsAModule`, `TestModelReportsANICDriverBuiltIn` and `appliance-model-show.ci` pass |
| The stale header | `./le doc consistency` reports nothing for `check_evidence.go` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | The reader reads only the files `RuntimeKernelLayers` names, under the working directory |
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

## Known Limitations
- Both kernels start from `defconfig` (`builder.md`), so the report can name a driver no fragment sets that `defconfig` supplies anyway; the fix it gives (state it in a fragment) is still correct. `CONFIG_SATA_AHCI` and `CONFIG_BLK_DEV_SD` are that case today, which `spec-onie-1-shipped-models.md` states in `runtime.config` for that reason.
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
- [ ] AC-6, AC-17, AC-19, AC-22 and AC-23 all demonstrated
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
