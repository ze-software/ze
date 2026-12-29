# Spec: Daemon runtime one-off defects (6) - Provision staging refuses iPXE placeholder files

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Prevents `ze install remote` from serving placeholder boot files or requiring the target password in the process list. |
| Depends | - |
| Phase | 1/1 |
| Handoff | - |
| Updated | 2026-12-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-daemon-runtime-one-off-defects.md`. This child owns the staging and password rows for `internal/plugins/provision/`.

## Task

Fix iPXE placeholder detection in the PXE staging code of `internal/plugins/provision` (`placeholder-shipped-as-the-real-artifact`, 2026-08-28):

`third_party/ipxe/ipxe.efi` and `third_party/ipxe/ipxe.pxe` are 28-byte ASCII placeholder files (`iPXE UEFI binary placeholder` / BIOS equivalent). Today `stageArtifacts` and `validateStaging` in `internal/plugins/provision/staging.go` check only `os.Stat` and `info.Mode().IsRegular()`, so `ze install remote` copies those 28-byte text placeholders into `build/pxe/tftp/` and serves them over TFTP, causing PXE firmware to fail silently at chainload.

Validate each iPXE artifact in BOTH `stageArtifacts` (before copying from `cfg.IPXEDir`) and `validateStaging` (when checking staged files already in `tftpDir`, so a previously copied placeholder is also refused):
- `ipxe.efi` MUST start with the PE/COFF UEFI magic bytes (`MZ`, `0x4d 0x5a`) and exceed a minimum plausible binary size (at least 4096 bytes).
- `ipxe.pxe` MUST exceed a minimum plausible binary size (at least 4096 bytes) and MUST NOT be plain ASCII placeholder text (for example starting with `iPXE `).
- On failure, return an actionable `*opererr.Error` (`ai/rules/user-facing-errors.md`) naming the exact placeholder file path, stating why PXE boot would fail (it is a placeholder text file, not a bootable iPXE image), and giving the exact fix command from `third_party/ipxe/README.md` to obtain real iPXE binaries.

Note: `ze install remote` is an explicit operator provisioning CLI command, not `ze start` daemon boot, so refusing to stage a placeholder binary directly satisfies fail-closed operator safety without violating the 2026-11-26 "Ze always starts" daemon-boot rule.

AC-4 was added on 2026-12-22. Retire the clear password flag. Require `--ssh-password-stdin` with no value. Read one password from standard input, with echo disabled on a terminal. Use the registered command `ze install remote`, which the old help and investigation called `ze provision`. Do not add an alias.

## Required Reading

- `ai/doors/system.md`, `internal/plugins/provision/README.md` and `docs/architecture/provisioning/README.md`
  → Constraint: keep the staging checks in the installer. Leave daemon startup and the serving plugins alone.
- `docs/architecture/provisioning/pxe-staging.md`, `docs/architecture/provisioning/image-server.md` and `third_party/ipxe/README.md`
  → Decision: preserve existing valid files and the ZeFS delivery path. Name the iPXE build commands in the error.
- `ai/rules/user-facing-errors.md`, `docs/architecture/cli/plugin-modes.md` and `docs/guide/ze-install.md`
  → Decision: report refusals without disclosing input. Document the new invocation.

## Current Behavior

The two defects were confirmed at `171c10d1f0` in the facts below. The kernel and initrd still use ordinary file copies. Valid staged files take precedence over the source directory.

## Existing Mechanisms

| Mechanism | Where | Current role | Use |
|---|---|---|---|
| Artifact staging | `staging.go`, `stageArtifacts` and `validateStaging` | Copies missing sources and checks staged paths | Share a size and format check. Check every source needed before the first iPXE copy. |
| Source discovery | `staging.go`, `locateIPXEDir` | Looks next to an installation | Keep that default and allow an explicit `--ipxe-dir` for independently built files. |
| Action registration | `register.go`, `install.Register` and `main.go`, `parseFlags` | Dispatches remote installs | Update flags, validation and usage together. |
| Password input | `internal/plugins/passwd/main.go`, `readPlaintext` | Reads from a terminal or pipe | Use the terminal reader and bounded pipe input locally. Keep plugins independent. |
| Target credentials | `main.go`, `hashPassword`, `generateConfig`, `forkAndServe` and `internal/plugins/imageserver/handler.go`, `buildZefsDB` | Passes a bcrypt hash to the installer | Keep the hash and pipe contract. Never forward the clear input. |
| Actionable errors | `internal/core/opererr`, `New` | Problem, why and fix | Use for invalid images and password input. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "**Every message a user sees names the problem, why, and the exact fix**, on every interface" | agrees | `validateIPXEBinary` returns an `*opererr.Error` naming the placeholder path, why firmware cannot boot it, and the exact fetch command from `third_party/ipxe/README.md`. |
| `docs/architecture/provisioning/pxe-staging.md` | The two-stage path | `// Design:` page of `internal/plugins/provision/staging.go` and `staging_test.go`; modified by this spec | "The firmware ROM and iPXE are different clients and get different answers:" | agrees | Screen both boot files for placeholders without promising that firmware will boot them. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` page of the `ze install remote` entry, registration and interface code in `internal/plugins/provision/` | "several versions are installed side by side" | agrees | Untouched: the fix reads iPXE files during PXE staging and installs, moves or lays out no Ze version. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "The launcher runs the latest installed version" | agrees | Untouched: the launcher and version selection are not changed. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "The systemd unit that ze install systemd writes runs the launcher" | agrees | Untouched: no systemd unit is written or changed. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "Old versions are kept: installing a version removes no other" | agrees | Untouched: no version is installed or removed; the refusal leaves `tftpDir` without the placeholder and deletes nothing an operator put there. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "The version commands take the spelling the CLI grammar requires" | agrees | The install flags change. The version command grammar stays as it is. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "There is no install.sh" | agrees | Untouched: no installer script or release artifact is added. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "Ze does not require root to run" | agrees | The check only opens and reads files the staging code already stats and copies, so it needs no privilege the staging code did not already need. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "A first-release version directory holds ze alone" | agrees | Untouched: no version directory content changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "emits the root-privileged kernel-module loading pre-step" | agrees | Untouched: no `ze.service` unit or kernel-module step is generated or changed. |
| `docs/architecture/provisioning/image-server.md` | Design decisions | 2026-12-22 | "An enabled image server names the interfaces it listens on" | agrees | The generated configuration still names the selected interface. |
| `docs/architecture/provisioning/pxe-staging.md` | Facts | Boot files | "At `171c10d1f0`, both `third_party/ipxe` boot files held 28 bytes of placeholder text. The staging code checked only file type before copying and only existence before serving." | agrees | Check before copying and serving. |
| `docs/architecture/provisioning/pxe-staging.md` | Facts | Password | "At `171c10d1f0`, `ze install remote` required the administrator password as a command argument. The child already took the generated configuration over a pipe with a bcrypt hash." | agrees | Replace the clear argument with standard input. Keep the child pipe. |
| `docs/architecture/provisioning/pxe-staging.md` | Facts | Installer keys | "`buildZefsDB` writes the supplied password hash to both the SSH and local administrator keys in the installation database." | agrees | Preserve the hash delivered in the installation database. |

## Data Flow

1. Parse flags, refuse the old password option without quoting its value and check inputs. Keep the normal interface resolution and cleanup.
2. Read only regular iPXE files. Check the two needed inputs before installing either. Check staged files again before serving. Require at least 4096 bytes, an MZ prefix for EFI, and binary content for BIOS. Reject a padded text placeholder. Report the exact path and build instructions. These are plausibility checks only.
3. Read the password from the terminal without echo or accept one line from a pipe or redirected file. Preserve spaces, allow a final line without a newline and remove a line terminator. Reject empty, invalid or oversized input without logging it. Hash it before starting servers. The serving child receives only the generated configuration by pipe and the independent rescue mechanism stays unchanged.

### Changed-Wire Census

**Search evidence:** Searched repository Go, shell, Python, embedded commands, installer cases, guides and website sources for `install remote`, `ze provision`, `--ssh-password`, `--ssh-password-stdin`, `--ipxe-dir`, `ssh-password-hash`, `StdinPipe`, `readStdinConfig` and `database.zefs`. The positive controls were the command in `test/install/install-remote-bad-network.ci` and `parseFlags` in `internal/plugins/provision/main.go`. No separate shell or Python caller supplies the retired option. The generated configuration and bootstrap database retain their existing formats.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Remote installer argv | writer | Operator shell or external automation following `docs/guide/ze-install.md`, `appliance.md`, `command-reference.md` or `internal/plugins/provision/main.go` `usage` | The shell passes the options to `ze install remote`. | Replace the old password argument with the bare `--ssh-password-stdin` switch. Optionally supply `--ipxe-dir`. |
| Remote installer argv | writer | `test/install/install-remote-bad-network.ci`, `install-remote-bad-pxe-dir.ci`, `install-remote-bad-reformat.ci`, `install-remote-missing-flags.ci`, `install-remote-help.ci`, `provision-refuses-ipxe-placeholder.ci` | Each `cmd` invokes the installed action. | Update the flag and help expectations. The refusal cases finish before the password read. |
| Remote installer argv | writer | `internal/plugins/provision/main_test.go` `TestReformatFlagReachesTheGeneratedConfig` and `password_flags_test.go` `TestProvisionRefusesPasswordArguments`, `TestProvisionPasswordStdinFlags` | Direct calls build argument slices. | Keep the old spelling only to verify rejection. Check that the next flag remains a separate option. |
| Remote installer argv | reader | `cmd/ze/install/dispatch.go` `Dispatch`, `internal/plugins/provision/register.go` `init`, `main.go` `Run`, `parseFlags` and `validateFlags` | The dispatcher invokes the registered action. The parser sets a boolean and a source directory. | Refuse the old option and inline values without repeating them. Keep the same command name. |
| Installer stdin | writer | External terminal, pipe or redirected file. Test inputs in `internal/plugins/provision/password_test.go` | The operator or automation supplies one line. The tests cover a terminal, a pipe and a file. | Supply the password only here. Never put it in an environment variable or argument. |
| Installer stdin | reader | `internal/plugins/provision/main.go` `Run` and `password.go` `hashPassword`, `readPassword`, `readPasswordLine` | After staging, read from `os.Stdin` with terminal echo disabled or a bounded line reader. | Accept 1 to 72 bytes without NUL, preserve spaces and hash before starting the child. |
| Generated config on child stdin | writer | `internal/plugins/provision/main.go` `generateConfig`, `forkAndServe` | Write `ssh-password-hash` in the config sent through `cmd.StdinPipe` to `ze -`, followed by a NUL sentinel. | Preserve the pipe and bcrypt setting. The child has its own stdin. |
| Generated config on child stdin | reader | `cmd/ze/hub/main.go` `readStdinConfig`, `internal/plugins/imageserver/config.go` `parseConfigMap`, `verifyConfig` | The hub reads the config and the image server validates the hash. | Preserve framing, setting name and validation. `TestProvisionPasswordPipe` checks the generated value. |
| Bootstrap ZeFS | writer | `internal/plugins/imageserver/config_tx.go` `prepareZefs` and `handler.go` `buildZefsDB`, `serveZefs` | The server writes both password keys and serves `/install/database.zefs`. | Keep the existing HTTP path and key format. The guest checked both hashes in the download. |
| Bootstrap ZeFS | reader | `internal/install/disk/system.go` `injectDB` | Download the database only when there is no existing store or seed. | Preserve existing credentials. The guest imported the downloaded database and exercised SSH login. |

## Risks & Assumptions

| ID | Assumption | Basis | Check | Status |
|---|---|---|---|---|
| A-1 | Existing hash delivery accepts the new input | `buildZefsDB` receives a bcrypt hash | The Linux guest checked both hashes in the downloaded database and logged in over SSH after import. | confirmed |

| ID | Risk | Mitigation |
|---|---|---|
| R-1 | A small ASCII fixture passes a type check | Check 4095 and 4096 byte boundaries, padded text, wrong magic and the real repository placeholders. |
| R-2 | A help example or error exposes a password | Test both old flag spellings and synthetic input. Do not read real credentials. |

## Wiring Test

| Entry point | → | Feature code | Test |
|---|---|---|---|
| `ze install remote` | → | Run, stageArtifacts and validateStaging | `test/install/provision-refuses-ipxe-placeholder.ci` and staging unit tests |
| `ze install remote --ssh-password-stdin` | → | Password input, bcrypt and generated configuration | Provision credential tests and a guest check of the ZeFS credential |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Calling `stageArtifacts` with `cfg.IPXEDir` pointing to the 28-byte ASCII placeholder `ipxe.efi` or `ipxe.pxe` (`placeholder-shipped-as-the-real-artifact`, 2026-08-28) | `stageArtifacts` returns an `*opererr.Error` naming the placeholder file path, explaining why PXE firmware cannot boot it, and giving the fetch command from `third_party/ipxe/README.md`, leaving `tftpDir` free of the placeholder file | Kernel (`vmlinuz`) and initrd (`initrd.img.gz`) staging continue operating unchanged |
| AC-2 | Calling `validateStaging` when a 28-byte placeholder `ipxe.efi` or `ipxe.pxe` is already present in `tftpDir` (`placeholder-shipped-as-the-real-artifact`, 2026-08-28) | `validateStaging` returns the same actionable `*opererr.Error` naming the staged placeholder file path, cause, and fetch command | None; pre-existing placeholder files in `tftpDir` are never accepted as valid bootloaders |
| AC-3 | Calling `stageArtifacts` and `validateStaging` with a real PE `MZ` (`0x4d 0x5a`, >= 4096 bytes) `ipxe.efi` and a binary (>= 4096 bytes, non-ASCII placeholder) `ipxe.pxe` (`placeholder-shipped-as-the-real-artifact`, 2026-08-28) | Both `stageArtifacts` and `validateStaging` succeed with nil error and stage both binaries into `tftpDir` | Existing valid iPXE binaries already present in `tftpDir` remain untouched by `stageArtifacts` rather than being overwritten |
| AC-4 | An operator runs `ze install remote` and gives the target's admin password by the supported input (added 2026-12-22) | The password is in neither the process arguments nor the environment of any process while the servers run, and the installed target accepts it. `ze install remote --help` and the examples show no command that carries a password | None: a clear password that another local user can read is the defect |
| AC-5 | A staged link resolves outside the TFTP directory | Refuse it before copying the other image and again before serving. Identify the link and explain the TFTP rule. | Preserve links within the TFTP root and copy source files reached through links. TFTP can serve both results. |
| AC-6 | A source changes to a placeholder after preflight | Refuse the temporary copy before publication and name the changed source. | Leave any image already in place intact. Its owner can have installed it concurrently. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Starts remote installation with the repository placeholders | Dispatch, source preflight and actionable refusal before copying either image | `test/install/provision-refuses-ipxe-placeholder.ci` and the Linux guest with the repository files |
| 2 | Supplies the bootstrap password by standard input and logs in after import | Registered action, bcrypt, generated configuration, image server, database and SSH | `TestProvisionPasswordPipe` and the guest HTTP download, import and password login |

## 🧪 TDD Test Plan

Run the new unit tests against the old behavior before implementing the checks. Rebuild and check both invalid and valid synthetic images and credentials. Exercise the installed command in a disposable Linux guest on an existing interface with no address changes. Verify that neither placeholder appears under the test TFTP directory. Repeat the draft 80 times and promote it. Keep prior assertions when replacing unrealistic four-byte success fixtures.

## Subsystems changed

- `internal/plugins/provision/` owns the CLI, validation and password input.
- `test/install/` checks the registered command and its help.

### Integration Checklist

| Surface | Applies | Evidence |
|---|---|---|
| Install remote | Yes | Use both the source and staged paths. Preserve valid files, kernel, initrd, generated configuration and rescue authentication. |
| Wire protocols and daemon startup | No | No change to protocol behavior or daemon startup. |

### Documentation Update Checklist

| # | Question | Applies? | File to update or evidence |
|---|----------|----------|----------------------------|
| 1 | Feature evidence | Yes | `features/installation.md`, Description, Doc review and Real-path tests |
| 2 | Config syntax | No | `generateConfig` still writes `ssh-password-hash` |
| 3 | CLI | Yes | `docs/guide/command-reference.md`, ze install remote |
| 4 | API or RPC | No | `register.go` uses the local install dispatcher |
| 5 | Plugin | Yes | `internal/plugins/provision/README.md`, command name and ownership. No runtime plugin change. |
| 6 | User guide | Yes | `docs/guide/ze-install.md`, Remote Provisioning and first install. `docs/guide/appliance.md`, provisioning example |
| 7 | Wire format | No | The DHCP, TFTP and HTTP handlers are unchanged. |
| 8 | SDK and process protocol | No | `forkAndServe` sends the same configuration format. |
| 9 | RFC behavior | No | The installer checks local files before it starts any server. |
| 10 | Test infrastructure | No | The cases use existing installer tests and guest support. |
| 11 | Comparison | No | The network OS comparison already requires operator images. |
| 12 | Architecture | Yes | `docs/architecture/provisioning/pxe-staging.md`, Before the servers start. `third_party/ipxe/README.md`, Building from Source |
| 13 | Route metadata | No | Local install command only |
| 14 | Metrics | No | No counters in the changed functions |
| 15 | Inventory | No | `install.Register` still registers only the remote action here. |
| 16 | Existing source links | Yes | The guides and PXE design above. `image-server.md` still describes the same reformat policy. |
| 17 | CLI examples | Yes | All three guides above use the password flag without a value and show the iPXE source directory. |

### Public Pages

| Surface | Page, or search | What the change makes wrong or missing | Phase |
|---------|-----------------|----------------------------------------|-------|
| Feature declaration | `features/installation.md` | The files are placeholders. The password comes from standard input. | Closure |
| User documentation | `docs/guide/ze-install.md` | Supply both boot files and enter one password. | Closure |
| User documentation | `docs/guide/appliance.md` | Correct the provisioning command. | Closure |
| User documentation | `docs/guide/command-reference.md` | Explain the two directories and the new flag. | Closure |
| User documentation | `docs/guide/quickstart.md` | Local lab and native installs only. | Checked |
| Website-only | `website/labs/appliance-install/index.html` | Uses the unchanged reformat policy and QEMU actions. | Checked |
| Comparison | `website/data/comparisons/nos.json` | PXE already says the operator supplies both files. No conflicting claim for iPXE or install remote in the BGP comparison. | Checked |
| Wiki | `ze-install.md`, `command-reference.md`, `appliance.md` | The first two show the retired flag. The appliance guide adds the new example. | Wiki sync |

## Design presentation

### What changes

Provisioning refuses invalid iPXE images and takes the target password from standard input. The optional `--ipxe-dir` selects a source directory without changing where TFTP serves files.

### Before and after

1. A placeholder used to pass staging. Now the command names the invalid file and shows how to build a replacement.
2. Use `ze install remote --interface eth0 --network 10.0.0.0/24 --image router.img --ssh-username admin --ssh-password-stdin`. Enter the password at the terminal or redirect standard input from a protected file.

### Alternatives set aside

| Alternative | Why set aside |
|---|---|
| Keep the old clear password flag alongside a new input | The original disclosure would remain possible. |
| Read an environment variable | The clear value would enter the process environment. |
| Download or commit binary images | Staging stays offline and the operator selects the binaries. |

### Documents departed from

None.

### Choices for Thomas

None.

## Implementation Steps

1. Test source and staged placeholders, both size boundaries, valid destinations and password refusals.
2. Implement the checks and input path. Update the real command help and examples.
3. Verify the operator command, target credential and scoped package and installer tests.

### Deliverables Checklist

| Deliverable | Verification |
|---|---|
| Boot checks | `TestProvisionIPXERefusals` drives both source and staged paths. `TestProvisionIPXEStaging` compares staged bytes at the lower bound. |
| Password input | `TestProvisionPasswordPipe` reads the generated configuration. The guest check must also use the downloaded database. |

### Security Review Checklist

| Boundary | Verification |
|---|---|
| Secret input | Synthetic only. `parseFlags` suppresses raw parser messages. `readPasswordLine` bounds the pipe read to 74 bytes including CRLF. `hashPassword` clears its input. `forkAndServe` passes the generated configuration by pipe. |
| Boot files | `validateIPXEBinary` reads 4096 bytes. `stageIPXE` closes a temporary file before `zefs.RenameNoReplace` publishes it. `validateStaging` checks the served files. |
| Privileges and delivery | No new listener or command execution. `generateConfig` binds the three services to the chosen interface. `serveZefs` exposes the database on the isolated provisioning network. |

### Critical Review Checklist

| Check | What to verify |
|---|---|
| AC-1 to AC-3 | Verify source preflight, no partial pair on validation failure, no overwrite and the second on-disk check. |
| AC-4 | No old clear flag accepted. Bound input without truncating it, preserve spaces and check the hash delivered to the target. |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `placeholder-shipped-as-the-real-artifact` | 2026-08-28 | `tools/ipxe-binaries/ipxe.efi` |
| `secret-echoed-to-the-client` | 2026-12-22 | AC-4: `ze install remote --ssh-password` puts the clear password in the process list |

## Implementation Summary

### What Was Implemented

- The remote installer checks both boot files before it copies either. It checks the staged pair before it starts the servers.
- The command reads one password from standard input. The child still receives a configuration with a bcrypt hash.

### Bugs Found/Fixed

- `TestProvisionIPXERefusals` checks both source and staged placeholders. `TestProvisionRefusesPasswordArguments` checks the old flag and values attached to the new flag.

### Documentation Updates

The guide examples and source links above are part of this change. The installer fragment records who could see the password. The source search for `install remote`, `ze provision`, `--ssh-password`, `ipxe` and `internal/plugins/provision` covered docs, website pages, comparison data and the wiki. Publication and wiki synchronization are separate.

### Deviations from Plan

The unit fixtures reproduce the original 28-byte text so a local iPXE build cannot invalidate the test. The guest also checks the original repository files. Firmware bootability is outside the format check.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|-----------------------|----------------|--------|
| approach | The guides still described bundled binaries and showed a clear password. | `stageArtifacts` needs operator images and `parseFlags` requires standard input. | Checked the public pages against both functions. | Correct the examples, prerequisites, and source instructions together. |
| test fixture | The first SSH check used an empty store. | `resolve.StoreDir` uses the directory of an explicit config file. | The first guest config was separate from the imported database. | Put the SSH config beside the imported store and repeat the login. No product code change. |
| spec | The original data flow described the new input without a census of callers. | The current template requires both ends of each changed input. | Commit preparation reported the missing census. | Record the installer arguments, standard input and unchanged downstream formats together. |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Stop placeholders | Done | `staging.go` `stageArtifacts`, `validateStaging` | Same checks at both stages |
| Keep valid files | Done | `staging.go` `stageIPXE` | No replacement of existing names |
| Keep password out of command arguments | Done | `main.go` `parseFlags`, `password.go` `hashPassword` | New input, unchanged bcrypt delivery |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestProvisionIPXERefusals`, source cases | Each refusal checks the path, boot explanation and build commands. Neither image is copied. |
| AC-2 | Done | `TestProvisionIPXERefusals`, staged cases | The existing file stays intact. |
| AC-3 | Done | `TestProvisionIPXEStaging`, `TestProvisionStaging` | Exact 4096-byte synthetic images, both local overrides, kernel and initrd contents |
| AC-4 | Done | `TestProvisionPasswordPipe`, `TestProvisionPasswordTerminal`, Linux guest | Password absent from both processes' arguments and environment. SSH accepted it after database import. |
| AC-5 | Done | `TestProvisionIPXEStagedLinks` | The staged target must remain within the TFTP directory. A source link can point to a regular image elsewhere. |
| AC-6 | Done | `TestProvisionIPXESourceChanged` | No placeholder or temporary file left after rejection. |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Old behavior | Done | `TestProvisionIPXERefusals`, `TestProvisionRefusesPasswordArguments` | Old code returned nil for all four placeholder cases and accepted both password forms. |
| Password inputs | Done | `password_test.go`, `password_flags_test.go` | Pipe, file, terminal and refusal tests. The old Linux command rejected the new option as unknown. |
| Staged images | Done | `ipxe_test.go`, `staging_test.go` | The Linux command also refused the actual repository files without copying either. |
| Target password | Done | Linux guest, `imageserver/handler.go` `buildZefsDB` | Checked both entries in the downloaded store, imported it and authenticated through SSH. |
| Guest repetition | Done | `test/install` | All six selected cases passed, then passed 80 runs each. All 480 stress runs executed. |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/provision/` | Done | The registered action owns both checks. |
| `test/install/` | Done | Five remote installer tests updated and one new placeholder refusal promoted. |
| Guides, design, feature and news | Done | The public pages table identifies each change. |

### Audit Summary

All 17 rows complete. The three requirements map to six acceptance criteria, five test groups and three file groups. The host package run reported `ok github.com/ze-software/ze/internal/plugins/provision 2.977s`. Scoped lint found no issues. The Linux image server package passed, including `TestServeZefsDB` and `TestImageServerSourceAccessAllowDenyGroupAndReload`. On macOS the latter failed its denial counter check at `source_access_test.go:202`. The test needs a second loopback address and the host only has 127.0.0.1.

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Stop invalid files before staging or serving (AC-1, AC-2) | Linux guest and unit | The actual repository placeholders left no files in the guest TFTP directory. `TestProvisionIPXERefusals` checks both paths again with an existing file. |
| Preserve valid images and reject unusable replacements (AC-3, AC-5, AC-6) | Unit | `TestProvisionIPXEStaging` compares the staged bytes. `TestProvisionIPXEStagedLinks` and `TestProvisionIPXESourceChanged` reached the failures before the fixes and passed afterwards. |
| Keep the password private and usable (AC-4) | Linux guest | Checked the arguments and environment of the installer and server in `/proc` and the log. None contained the synthetic value. Downloaded `database.zefs` over HTTP, verified both keys, imported it with `ze init --from` and logged in with that password at 127.0.0.1:2222. This tested the bootstrap store and SSH, without a physical PXE boot. |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/daemon-runtime-one-off-defects-6-provision-ipxe-01a2be35-dc2e-7e23-a840-6c156c2b4f21.md` (29 files including the two installer hunks in the shared command reference) |
| `./le spec review check` | OK (15 code files, clean, hashes match) |
| Rounds | 3 |
| Reviewer lenses used | Entry points and data flow, refusal paths and credentials, acceptance tests, Go style and design documents |
| Final verdict | CLEAN, 0 BLOCKER and 0 ISSUE in the reviewed change |

### Diagnosis

Commit preparation refused the missing census in Data Flow. The spec uses the current acceptance table, so `internal/le/spec/mechanisms/census.go` `censusProblem` requires both ends of each input in the spec. [workaround] Claiming unchanged network protocols would miss the installer inputs. [source] Trace the two changed inputs and the unchanged child pipe and store.

1. A staged link outside the TFTP root passes the installer check but fails when the client requests the file.
2. `staging.go` `validateIPXEBinary` follows the link with `os.Stat`. `tftpserver/handler.go` `resolvePath` refuses to serve its target.
3. The installer owns the preflight check.
4. [workaround] Warn the operator to avoid links. [source] Check the directory entry before accepting the staged file.
5. A warning leaves the unusable boot path available. The serving root must stay restricted.

The guide examples also fail because `main.go` `parseFlags` refuses the old password argument. The installation guides own those examples. [workaround] A warning beside the examples leaves the commands unusable. [source] Change each command and document both inputs.

`main.go` `usage` and the `defaultPXEDir` comment described a builder that supplied the boot files. The installer owns that claim and `stageArtifacts` needs operator input. [workaround] Guide edits alone leave misleading terminal instructions. [source] Correct the help and comment.

`stageIPXE` could publish a source that changed after preflight. The copy writer owns this check. [workaround] Refusing only at server startup leaves a bad file in TFTP. [source] Check the closed temporary copy before the rename.

Commit preparation flagged plain errors from `Run` and an unexplained empty result from `locateIPXEDir`. The installer owns the diagnostic and the check that makes the fallback safe. [workaround] Suppressing errors loses useful paths. [source] Keep the cause and remedy when rendering errors and identify the mandatory staged file check on the fallback path.

### Run 1

Two issues in staging and help, code-1 and code-2 above. The design rows agree. The version launcher, service units and interface selection are unchanged. The style pass covered the changed Go files, including loop bounds, error paths, publication and the terminal test. No network input reaches a new panic.

The search for `--ssh-password`, `ipxe.efi` and `install remote` covered Go, shell, Python and test files. The live command consumer is `parseFlags`. The old invocations were in installer tests and guides. `generateConfig` still writes the same hash setting. The network formats are unchanged.

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | ISSUE | A staged link outside the TFTP directory passed the file check. | `staging.go` | `validateStagedIPXE` checks the resolved path against the TFTP root. |
| code-2 | ISSUE | Help credited the appliance builder with staging files. | `main.go`, `staging.go` | `usage` describes the source and serving directories. The comment on `defaultPXEDir` agrees. |
| code-3 | ISSUE | A source changed after preflight could publish a placeholder. | `staging.go` | `stageIPXE` validates the closed copy before `RenameNoReplace`. |
| code-4 | ISSUE | Staging diagnostics could omit a remedy, and the source lookup fallback lacked its guard explanation. | `main.go`, `staging.go` | `writeProvisionError` renders operator errors and keeps the underlying cause. `locateIPXEDir` identifies `validateStaging` as the required check. |

### Run 2

The independent check of code-1 covered both calls from staging, the destination collision in `stageIPXE` and `tftpserver/handler.go` `resolvePath`. The new test previously reported `expected refusal of outside link, got <nil>`. It also checks that the other file is absent and that the link stays intact. For code-2, the help and comment now agree with `pxeDirs`.

The implementation session also identified code-3. `TestProvisionIPXESourceChanged` originally reported `expected no published or temporary files, found [- ipxe.efi]`. The independent check confirmed that `stageIPXE` now reads the temporary file and reports the source path before any rename.

The second review resolved code-1 through code-3 and covered the nine Go files, all six promoted tests and the documentation changes. The independent fixture review approved all nine existing tests. No weakening or design departure was found in this change.

The Linux install suite passed 32 of 48 cases, including all six here. The other 16 failures covered appliance workers, kernel build and ownership, full QEMU and ISO tests and `doctor-update-package-managed`. The weakened test check reported 14 other findings. Repository checks reported issues outside provisioning, including VPP exports and a direct Docker call in `vppiface_cc_bridge_integration_linux_test.go`. The final RFC check reported 312 violations outside this change. This change touches no RFC unit. These are scoped results, with no claim of a green repository run.

### Run 3

Code-4 resolved. `writeProvisionError` preserves the original problem and build command on typed refusals. For other staging errors, `opererr.Wrap` retains the file error or missing paths and adds a remedy. `textbuf.Buffer.Quoted` quotes the image or link name. When `locateIPXEDir` cannot find the executable, `Run` still calls `validateStaging` before it reads a password or starts a server. Both boot images must pass.

The final style review covered `main.go`, `staging.go` and `password.go`. The only writes to the prompt in `readPasswordLine` use `io.WriteString` for fixed text and a newline. The terminal read still uses `term.ReadPassword`. No unresolved finding. The package and guest results above predate the diagnostic changes.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/provision/ipxe_test.go`, `password.go`, `password_flags_test.go`, `password_test.go` | Yes | 8310, 2879, 1993 and 5130 bytes |
| `test/install/provision-refuses-ipxe-placeholder.ci` | Yes | 1121 bytes |
| `website/changes/fragments/daemon-runtime-one-off-defects-6-provision-ipxe.md` | Yes | 1466 bytes |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Check before copying | `stageArtifacts` calls `validateIPXEBinary(src, src)` before the loop that calls `stageIPXE`. The Linux guest refused the repository files with neither destination present. |
| AC-2 | Check installed files | `validateStaging` calls `validateStagedIPXE(path)` for both names. |
| AC-3 | Keep a local image | `stageArtifacts` chooses a source only on `os.ErrNotExist`. `stageIPXE` rechecks the destination after `os.ErrExist`. |
| AC-4 | No inline value | The guest refused the old option and a value attached to the new option without printing the synthetic marker. The SSH login after import succeeded with the supplied value. |
| AC-5 | Stay inside the TFTP root | `validateStagedIPXE` calls `filepath.IsLocal` on the path relative to the resolved root. |
| AC-6 | Check the copy | `stageIPXE` calls `validateIPXEBinary(src, out.Name())` before publication. |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze install remote` | `test/install/provision-refuses-ipxe-placeholder.ci` | The Linux command reached the source check before asking for a password. Both destinations stayed absent. |
| `ze install remote --help` | `test/install/install-remote-help.ci` | Help lists the new flags. The four bad input cases exercise the same parser. |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | The guest verified the supplied password against both SSH and local administrator hashes in the HTTP download and rejected an unrelated value. SSH password authentication succeeded with the imported store. |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Invocation and flags | `cmd/ze/setup_features_setup.go` imports the plugin. `register.go` binds `remote` to `Run`. `parseFlags` takes a boolean and a directory. | Yes |
| Boot files | Both files under `third_party/ipxe` contain the 28-byte placeholders. `stageArtifacts` keeps existing files. | Yes |
| Bootstrap credentials | `buildZefsDB` writes the same hash twice. `internal/install/disk/system.go` `injectDB` preserves an existing store or seed. | Yes |
| Other categories | Searching docs for `source: internal/plugins/provision` found the guides and the PXE and image server pages. No registration, YANG, SDK, routing, metrics, protocol or test harness edit. | Yes |
| Documentation checks | The full documentation and feature checks reported failures outside this change. The installation feature remains experimental. | Manual page review complete. Neither full check passed. |
