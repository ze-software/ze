# Spec: Daemon runtime one-off defects (6) - Provision staging refuses iPXE placeholder files

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Stops `ze install remote` from silently staging 28-byte ASCII placeholder files (`third_party/ipxe/ipxe.efi` and `ipxe.pxe`) into the TFTP boot directory where firmware fails to boot |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-daemon-runtime-one-off-defects.md`. This child owns the one open `internal/plugins/provision/` journal row routed from the umbrella.

## Task

Fix iPXE placeholder detection in the PXE staging code of `internal/plugins/provision` (`placeholder-shipped-as-the-real-artifact`, 2026-08-28):

`third_party/ipxe/ipxe.efi` and `third_party/ipxe/ipxe.pxe` are 28-byte ASCII placeholder files (`iPXE UEFI binary placeholder` / BIOS equivalent). Today `stageArtifacts` and `validateStaging` in `internal/plugins/provision/staging.go` check only `os.Stat` and `info.Mode().IsRegular()`, so `ze install remote` copies those 28-byte text placeholders into `build/pxe/tftp/` and serves them over TFTP, causing PXE firmware to fail silently at chainload.

Validate each iPXE artifact in BOTH `stageArtifacts` (before copying from `cfg.IPXEDir`) and `validateStaging` (when checking staged files already in `tftpDir`, so a previously copied placeholder is also refused):
- `ipxe.efi` MUST start with the PE/COFF UEFI magic bytes (`MZ`, `0x4d 0x5a`) and exceed a minimum plausible binary size (at least 4096 bytes).
- `ipxe.pxe` MUST exceed a minimum plausible binary size (at least 4096 bytes) and MUST NOT be plain ASCII placeholder text (for example starting with `iPXE `).
- On failure, return an actionable `*opererr.Error` (`ai/rules/user-facing-errors.md`) naming the exact placeholder file path, stating why PXE boot would fail (it is a placeholder text file, not a bootable iPXE image), and giving the exact fix command from `third_party/ipxe/README.md` to obtain real iPXE binaries.

Note: `ze install remote` is an explicit operator provisioning CLI command, not `ze start` daemon boot, so refusing to stage a placeholder binary directly satisfies fail-closed operator safety without violating the 2026-11-26 "Ze always starts" daemon-boot rule.

Added 2026-12-22 (`secret-echoed-to-the-client`, read, not run): `ze provision` requires `--ssh-password` with the clear password (`validateFlags`, `internal/plugins/provision/main.go`), so every local user can read it in the process list while the servers run, and the shell history keeps it. The operator must be able to give the password without putting it in the arguments (AC-4). Which input replaces it, and what happens to the flag, are not designed.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, operator error contract
- [ ] `ai/doors/system-plugins.md` - provisioning plugins and PXE boot contracts
- [ ] `docs/architecture/provisioning/pxe-staging.md` - PXE artifact staging and validation
- [ ] `third_party/ipxe/README.md` - documented steps to fetch real iPXE binaries
- [ ] `ai/rules/user-facing-errors.md` - problem, why, and exact fix command

## Current Behavior (MANDATORY)

Verified at HEAD on 2026-11-26:

- [ ] `third_party/ipxe/ipxe.efi` and `third_party/ipxe/ipxe.pxe` - both are 28-byte ASCII placeholder files on disk.
- [ ] `internal/plugins/provision/staging.go` - `stageArtifacts` (L74-107) calls `copyFileIfRegular` without inspecting file contents or size, and skips a name already present in `tftpDir` (L97-99); `validateStaging` (L109-130) calls `os.Stat` only, accepting 28-byte placeholders as valid staged bootloaders. `internal/plugins/provision/main.go` (L69-87) is the entry point: `ze provision` stages, then validates, and exits 1 on either error. Line numbers re-verified at HEAD `ab1b1789a4` on 2026-12-07.

**Behavior to preserve:**
- Real UEFI PE (`MZ` header, >= 4096 bytes) `ipxe.efi` and real BIOS (`>= 4096` bytes, non-ASCII placeholder) `ipxe.pxe` files stage and validate unchanged.
- Existing valid files already present in `tftpDir` are not overwritten by `stageArtifacts` (unless they are invalid placeholders, which `validateStaging` refuses clearly).
- Kernel (`vmlinuz`) and initrd (`initrd.img.gz`) staging stay unchanged.

**Behavior to change:**
- `stageArtifacts` refuses to copy a placeholder `ipxe.efi` or `ipxe.pxe` into `tftpDir`, leaving no broken file staged.
- `validateStaging` refuses any placeholder `ipxe.efi` or `ipxe.pxe` already present in `tftpDir` with an `*opererr.Error` naming the file path, the reason, and the fetch command from `third_party/ipxe/README.md`.

## Existing Mechanisms (MANDATORY)

Verified at HEAD on 2026-11-26.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| PXE staging and validation | `internal/plugins/provision/staging.go` `stageArtifacts`, `validateStaging`, `copyFileIfRegular` | Copies and stats `ipxe.pxe` and `ipxe.efi` with no content or size check | Extends: adds `validateIPXEBinary(name, path)` called from both `stageArtifacts` and `validateStaging` |
| Structured operator errors | `internal/core/opererr` `opererr.New` | Formats Problem / Why / Fix messages consistently across CLI commands | Extends: formats the placeholder refusal with exact path, reason, and fetch instructions |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "**Every message a user sees names the problem, why, and the exact fix**, on every interface" | agrees | `validateIPXEBinary` returns an `*opererr.Error` naming the placeholder path, why firmware cannot boot it, and the exact fetch command from `third_party/ipxe/README.md`. |
| `docs/architecture/provisioning/pxe-staging.md` | The two-stage path | `// Design:` page of `internal/plugins/provision/staging.go` and `staging_test.go`; modified by this spec | "The firmware ROM and iPXE are different clients and get different answers:" | agrees | Ensures the staged `ipxe.efi` and `ipxe.pxe` files are real bootable images rather than 28-byte ASCII placeholders, and updates this page to document the refusal. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` page of the `ze provision` entry, registration and interface code in `internal/plugins/provision/` | "several versions are installed side by side" | agrees | Untouched: the fix reads iPXE files during PXE staging and installs, moves or lays out no Ze version. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "The launcher runs the latest installed version" | agrees | Untouched: the launcher and version selection are not changed. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "The systemd unit that ze install systemd writes runs the launcher" | agrees | Untouched: no systemd unit is written or changed. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "Old versions are kept: installing a version removes no other" | agrees | Untouched: no version is installed or removed; the refusal leaves `tftpDir` without the placeholder and deletes nothing an operator put there. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "The version commands take the spelling the CLI grammar requires" | agrees | Untouched: no command or flag is added or renamed. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "There is no install.sh" | agrees | Untouched: no installer script or release artifact is added. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "Ze does not require root to run" | agrees | The check only opens and reads files the staging code already stats and copies, so it needs no privilege the staging code did not already need. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "A first-release version directory holds ze alone" | agrees | Untouched: no version directory content changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "emits the root-privileged kernel-module loading pre-step" | agrees | Untouched: no `ze.service` unit or kernel-module step is generated or changed. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze install remote` invoking `stageArtifacts` and `validateStaging` in `internal/plugins/provision`.

### Transformation Path
1. `stageArtifacts` locates `src` in `cfg.IPXEDir` -> calls `validateIPXEBinary(name, src)` before copying -> refuses placeholders with `*opererr.Error` and writes nothing to `tftpDir`.
2. `validateStaging` stats each required boot and iPXE file -> for each `ipxeBinaries` entry in `tftpDir`, calls `validateIPXEBinary(name, path)` -> refuses any placeholder file already on disk with `*opererr.Error`.

### Boundaries Crossed
- Stays inside `internal/plugins/provision`. No new component imports or cross-plugin imports (`./le arch tier check` clean).

### Integration Points
- The PXE staging code in `internal/plugins/provision` (`stageArtifacts`, `validateStaging`) and `opererr.New` in `internal/core/opererr`, which it calls and does not change.

### Changed-Wire Census

No wire format, RPC payload, event schema, or external protocol changes in this spec. Validation runs locally before TFTP files are staged or served.

### Architectural Verification
- [ ] Staging the repository's 28-byte `third_party/ipxe/ipxe.efi` or `ipxe.pxe` fails closed with an `*opererr.Error` naming the file and fetch instructions
- [ ] Pre-existing placeholder files in `tftpDir` are also caught by `validateStaging`
- [ ] Valid PE/MZ `ipxe.efi` and binary `ipxe.pxe` (>= 4096 bytes) pass both `stageArtifacts` and `validateStaging`

## Risks & Assumptions

### Assumptions
- Real `ipxe.efi` binaries are UEFI PE/COFF executables starting with `MZ` (`0x4d, 0x5a`) and well above 4 KiB (typically > 100 KiB), and real `ipxe.pxe` UNDI images are binary payloads well above 4 KiB (typically > 60 KiB).

### Risks
- Existing unit tests in `internal/plugins/provision/` might create tiny dummy `ipxe.efi` / `ipxe.pxe` fixture files (for example `[]byte("dummy")`). Any such test fixture must be updated to use a realistic synthetic fixture (4096+ bytes with `MZ` header for `.efi`, non-ASCII binary for `.pxe`) with `ze-test-judge` approval if any existing test assertion changes.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `stageArtifacts` and `validateStaging` given `third_party/ipxe/ipxe.efi` / `ipxe.pxe` | → | `validateIPXEBinary` (`internal/plugins/provision`) | `TestStageArtifactsRefusesIPXEPlaceholder` and `TestValidateStagingRefusesIPXEPlaceholder` (`internal/plugins/provision/staging_test.go`) |
| `ze provision` run with the repository's placeholder iPXE directory (`internal/plugins/provision/main.go` calls `stageArtifacts` then `validateStaging`) | → | `validateIPXEBinary` through `stageArtifacts` | `test/install/provision-refuses-ipxe-placeholder.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Calling `stageArtifacts` with `cfg.IPXEDir` pointing to the 28-byte ASCII placeholder `ipxe.efi` or `ipxe.pxe` (`placeholder-shipped-as-the-real-artifact`, 2026-08-28) | `stageArtifacts` returns an `*opererr.Error` naming the placeholder file path, explaining why PXE firmware cannot boot it, and giving the fetch command from `third_party/ipxe/README.md`, leaving `tftpDir` free of the placeholder file | Kernel (`vmlinuz`) and initrd (`initrd.img.gz`) staging continue operating unchanged |
| AC-2 | Calling `validateStaging` when a 28-byte placeholder `ipxe.efi` or `ipxe.pxe` is already present in `tftpDir` (`placeholder-shipped-as-the-real-artifact`, 2026-08-28) | `validateStaging` returns the same actionable `*opererr.Error` naming the staged placeholder file path, cause, and fetch command | None; pre-existing placeholder files in `tftpDir` are never accepted as valid bootloaders |
| AC-3 | Calling `stageArtifacts` and `validateStaging` with a real PE `MZ` (`0x4d 0x5a`, >= 4096 bytes) `ipxe.efi` and a binary (>= 4096 bytes, non-ASCII placeholder) `ipxe.pxe` (`placeholder-shipped-as-the-real-artifact`, 2026-08-28) | Both `stageArtifacts` and `validateStaging` succeed with nil error and stage both binaries into `tftpDir` | Existing valid iPXE binaries already present in `tftpDir` remain untouched by `stageArtifacts` rather than being overwritten |
| AC-4 | An operator runs `ze provision` and gives the target's admin password by the supported input (added 2026-12-22) | The password is in neither the process arguments nor the environment of any process while the servers run, and the installed target accepts it. `ze provision --help` and the examples show no command that carries a password | None: a clear password that another local user can read is the defect |

## 🧪 TDD Test Plan

### Unit Tests

| Test | File | AC |
|------|------|----|
| `TestStageArtifactsRefusesIPXEPlaceholder` | `internal/plugins/provision/staging_test.go` | AC-1 |
| `TestValidateStagingRefusesIPXEPlaceholder` | `internal/plugins/provision/staging_test.go` | AC-2 |
| `TestStageAndValidateAcceptRealIPXEBinaries` | `internal/plugins/provision/staging_test.go` | AC-3 |

### Functional Tests

| Test | AC |
|------|----|
| `test/install/provision-refuses-ipxe-placeholder.ci`: runs `ze provision` with `--pxe-dir` in the test's own directory and the repository's placeholder `third_party/ipxe/`, on an interface and address that already exist so no address is added, and expects exit 1 with stderr naming the placeholder path and the fetch command from `third_party/ipxe/README.md`, and no `ipxe.efi` or `ipxe.pxe` left in `<pxe-dir>/tftp` | AC-1 |

The functional test carries `option=needs-linux` if resolving the interface and address needs the QEMU guest.

## Subsystems changed
- `internal/plugins/provision/` - the PXE staging code gains `validateIPXEBinary`, called by `stageArtifacts` before it copies an iPXE binary out of `cfg.IPXEDir` and by `validateStaging` for each staged iPXE binary in `tftpDir`; both return its `*opererr.Error` (from `internal/core/opererr`, used unchanged).

### Integration Checklist
- [ ] `stageArtifacts` rejects placeholder files before copying
- [ ] `validateStaging` rejects placeholder files already present in `tftpDir`
- [ ] Error message satisfies `ai/rules/user-facing-errors.md` (Problem, Why, Fix)

### Documentation Update Checklist (BLOCKING)
- [ ] `docs/architecture/provisioning/pxe-staging.md` - document iPXE binary validation and placeholder refusal

## Design presentation

### What changes
- Adds `validateIPXEBinary` to the PXE staging code in `internal/plugins/provision`, called from both `stageArtifacts` and `validateStaging`, rejecting placeholder `ipxe.efi` (missing PE `MZ` magic or < 4096 bytes) and `ipxe.pxe` (< 4096 bytes or plain ASCII placeholder) with an actionable `*opererr.Error`.

### Before and after
- **Before:** `ze install remote` copied 28-byte ASCII placeholder files from `third_party/ipxe/` into `build/pxe/tftp/` and reported staging valid, failing at PXE firmware boot.
- **After:** Both staging and validation fail closed with an `*opererr.Error` naming the placeholder file and the exact instructions to fetch real iPXE binaries.

### Alternatives set aside
- **Checking in real third-party binary blobs into git under `third_party/ipxe/`:** Rejected because binary redistribution and licensing in git is an owner decision (`ai/META-DECISIONS-SITUATIONAL.md`); refusing placeholders at staging closes the silent-failure defect immediately without committing third-party binaries.

### Documents departed from
None.

### Choices for Thomas
none

## Implementation Steps
1. Read `third_party/ipxe/README.md` and `internal/plugins/provision/staging_test.go` to align exact remedy wording and existing test fixtures.
2. Add red unit tests `TestStageArtifactsRefusesIPXEPlaceholder`, `TestValidateStagingRefusesIPXEPlaceholder`, and `TestStageAndValidateAcceptRealIPXEBinaries` and confirm red at HEAD.
3. Implement `validateIPXEBinary` in the PXE staging code of `internal/plugins/provision` and call it from `stageArtifacts` and `validateStaging`.
4. Update `docs/architecture/provisioning/pxe-staging.md`, verify `go test -race ./internal/plugins/provision/...` passes, and mark the owned journal row `fixed:` in `plan/journal/placeholder-shipped-as-the-real-artifact.md`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `placeholder-shipped-as-the-real-artifact` | 2026-08-28 | `tools/ipxe-binaries/ipxe.efi` |
| `secret-echoed-to-the-client` | 2026-12-22 | AC-4: `ze provision --ssh-password` puts the clear password in the process list |

## Work Not Done

Sibling runtime defects routed from `plan/release/fixes/spec-daemon-runtime-one-off-defects.md` live in Children 1 through 5 and Child 7.

## Review Gate

- [ ] Code review clean (`/ze-review`)
- [ ] Spec compliance verified (`/ze-review-spec`)
- [ ] Owned journal row marked `fixed:` in `plan/journal/placeholder-shipped-as-the-real-artifact.md`

## Checklist

### TDD
- [ ] Tests written
- [ ] Tests FAIL (red recorded per AC)
- [ ] Tests PASS
- [ ] Scoped runs: `./le job run label provision-ipxe command go test -race ./internal/plugins/provision/...`, `./le arch tier check`, `./le test functional installer` (the installer, PXE and kernel config suite, which runs the new `provision-refuses-ipxe-placeholder.ci`)

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | `ab1b1789a4` |
| Verdict | CURRENT |
| Evidence | `third_party/ipxe/ipxe.efi` and `third_party/ipxe/ipxe.pxe` are still 28-byte files on disk |
| Evidence | `internal/plugins/provision/staging.go` `stageArtifacts` (L74-107) and `validateStaging` (L109-130) still check only existence and file type, never contents or size |
| Evidence | The commits since the baseline in `staging.go` (`4acf6f2544` moving `tools/ipxe-binaries/` to `third_party/ipxe/`, `7a143acaf0` textbuf) add no content check; the spec already names the new path |

The defect is still present at the producer. Two corrections were owed: the line numbers in Current Behavior had moved, and the test plan had no functional test through the real entry point (`ze provision`), which the spec edit gate requires and `ai/rules/principles.md` asks for. The Task, the acceptance criteria, the design documents and the design presentation are unchanged.
