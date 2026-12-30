# Spec: pushed-config-boots-and-reverts

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | config |
| Priority | P1 |
| Subsystem | appliance |
| Release reason | A configuration file an operator puts in the boot inbox is reported as used and is not run, and its automatic revert changes nothing the daemon reads |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

An operator or a provisioning system puts a configuration in the boot inbox,
`/perm/ze/config-pushed.conf`, and starts Ze. Ze says that it uses the file. On
every start after the first one, it runs the stored configuration instead. When
a BGP session closes in the first 30 seconds, Ze logs that it reverted the
configuration. That revert never changes what runs now or what the next start
runs.

The goal is that a pushed file either runs or is refused with its reason, that
the revert restores the configuration accepted before it, and that every message
and stored hash describes the configuration the daemon runs.

## Trace of the current behavior

### Who meets it

Only a start with no configuration path on a device that is not managed reaches
the inbox (`cmdStart`). A managed device and a start with an explicit file never
read it. Nothing in the repository writes the file: `ze appliance config-push`
uses the SSH upload and does not arm this monitor. The operator who copies the
file to an appliance meets the defect, and so will the planned cloud-init agent
(`plan/post-release/features/spec-install-9-cloud-init.md`), whose design writes
this file.

### What each step does

| Step | Producer | What it does |
|------|----------|--------------|
| Arm | `checkPushedConfig`, then `newHealthRevert` and `Start` in `cmdStart` | Writes the pushed text to `file/active/<name>` (the mirror), prints that it uses the file, saves the previous mirror and starts a 30 second timer |
| Select | `ReadConfigSource`, `ReadAuthorityConfigStamped` | Runs the version that `meta/config/<name>/active` names. Reads the mirror only when that pointer is absent |
| Record | `recordBootConfig`, `EnsureActiveVersion` | On the first start, records the text the daemon booted from as the active version. Leaves an existing pointer alone |
| Trigger | `notifyPeerClosed`, `HealthRevert.OnPeerClosed` | Any close of an established BGP session in the window, whatever closed it, on the goroutine of the peer |
| Revert | `HealthRevert.revert` | Writes the previous mirror, or the seed template, to the mirror. Moves no pointer and asks for no reload |
| Healthy | `HealthRevert.onHealthy` | Records the hash of the mirror as the last known good pushed configuration |

### What runs

| State at the start | The daemon runs | After the revert | The next start runs |
|--------------------|-----------------|------------------|---------------------|
| No active pointer: the first start from an image | The pushed file | The pushed file | The pushed file, because the boot record made it the active version |
| An active pointer: every later start | The stored version, not the pushed file | The stored version | The stored version |

Three more effects follow from the same cause:

- The inbox file is removed only when it is invalid, so each start applies it to
  the mirror and arms the monitor again.
- When the boot refuses the stored version and the pushed file was left for boot
  to judge, `revertPushedConfig` blames and deletes the pushed file, which was
  not the text that boot read.
- The active hash and the last known good hash describe the mirror. The
  description of `KeyConfigActiveHash` says it is the running configuration.

## Options

| Option | What an operator gets | Cost and limits |
|--------|-----------------------|-----------------|
| A. Revert through the pointer and a reload only | Nothing new: with a pointer the pushed file never ran, so there is nothing to revert | Small, and it does not reach the defect |
| B. Import the file once as a confirmed commit (recommended) | The pushed file becomes the active version, runs, and is removed from the inbox. A session that closes in the window restores the version accepted before it, live and for the next start. A crash in the window restores it at the next start | Reuses the confirmed-commit record, `StagedReloadRevert` and `recoverConfirmWindow`. The window ends the other way round: its deadline accepts the change. Commits wait or are refused for 30 seconds |
| C. Import the file once, with no monitor | The pushed file runs or is refused. A bad but valid file stays until an operator acts, as a live upload does today | Smallest correct result. Deletes `HealthRevert` and its three keys |
| D. Remove the inbox | One way to change a configuration: SSH upload, web, API or hub | cloud-init needs another way in |

Recommendation: B. It is the only option that keeps the promise the monitor was
written for, and every part of the revert exists. C is right if the automatic
revert is not wanted.

A part of the revert cannot be live. A reload refuses a change of an external
plugin declaration or of `pki local-ca`. When the previous version differs in
one of them, the revert must select it for the next start and tell the operator
to restart Ze.

## Decisions owed by Thomas

| Question | Recommended answer | What the other answer changes |
|----------|--------------------|-------------------------------|
| Does a pushed file win over a configuration committed on the device later? | It is applied once and then removed, so a later commit stays | A file that stays wins at every start and discards each commit |
| Is the automatic revert wanted on a boot push, when a live upload has none? | Yes, option B | Option C |
| Which session closes count as a failure? | A session that the previous configuration also had, closed by anything but an operator command | Any close, as today: a peer that restarts by itself reverts a good configuration |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/appliance/device-config.md` - the inbox and its monitor
  → Constraint: a pushed file passes the same validation as any configuration
- [ ] `docs/architecture/storage-backends.md` - "Version pointers and recovery"
  → Constraint: a durable version comes before its pointer, and a writer no operator decides stages through `StageMachineCandidate`
- [ ] `docs/architecture/hub-architecture.md` - "Store ownership and configuration authority"
  → Constraint: a revert reloads, so it ends before the commit reloads close

**Key insights:**
- The push and its revert both write the mirror, and the mirror is read only when no pointer exists.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `cmd/ze/pushed_config.go` - applies the inbox to the mirror
- [ ] `cmd/ze/health_revert.go` - the monitor and its mirror write
- [ ] `cmd/ze/ze_core_start.go` - arms the monitor in `cmdStart`
- [ ] `cmd/ze/hub/config_source.go` - boot record and promotion
- [ ] `cmd/ze/hub/confirm_window.go` - live and boot revert of a confirmed commit
- [ ] `internal/component/config/storage/pointer.go` - which text is active
- [ ] `internal/component/config/confirm/store.go` - `StagedReloadRevert`

**Behavior to preserve:**
- An invalid pushed file is refused and removed, and the stored configuration boots.
- A start that runs an earlier configuration after a refusal reads no inbox.
- The hub returns without waiting for the window.

**Behavior to change:**
- The rows of "What runs" and the three effects below it.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Confirmed-commit window | `internal/component/config/confirm/confirm.go` `Window` | Reverts an unconfirmed commit live, and at the next start after a crash | Extends: a window that accepts at its deadline |
| Staged reload revert | `internal/component/config/confirm/store.go` `StagedReloadRevert` | Stages the rollback and applies it through the reload | Extends: the monitor calls it |
| Boot publication | `cmd/ze/hub/config_source.go` `publishRecoveredConfig` | Makes a text the active version before the boot | Extends: the import of the inbox |
| Health monitor | `cmd/ze/health_revert.go` `HealthRevert` | Writes the mirror on a session close | Replaces its store writes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The text of `/perm/ze/config-pushed.conf`, read once by `cmdStart`.

### Transformation Path
1. Validation as any configuration (`judgeConfigBeforeBoot`, or the boot when an external plugin is declared).
2. Publication as the active version, with the previous version recorded as the rollback.
3. Boot from the active version.
4. A session close stages the rollback and reloads. The end of the window accepts the push.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| BGP reactor to hub | The session close crosses to a worker, because a reload MUST NOT run on the goroutine of a peer | No |

### Integration Points
- `confirm.Window` - the push opens it, and a session close ends it with a revert
- `registry.PeerLifecycleCallback` - the session close reaches the monitor through it, as today

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | An image holds no active pointer before its first start | `assembleZeFS` writes the seed template and no pointer | The first row of "What runs" changes | A `.ci` start from a seed with an inbox file | unvalidated |
| A-2 | A window can accept at its deadline without a change for other users | `Window` has one worker and one deadline | Option B needs its own timer | Design | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The monitor reverts a good push because a peer closed for its own reason | Reverts with no configuration cause | The third owner decision |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An appliance boots a configuration its operator did not choose |
| How is it reverted? | Single commit revert |
| Who else touches this path? | `spec-doctor-coverage-11-hub-engine.md` (its push outcome rows, AC-29 to AC-31) and `spec-install-9-cloud-init.md` |

## Wiring Test (MANDATORY -- NOT deferrable)

The inbox path is a constant, so a `.ci` needs a way to name another path in the
test build. No functional test covers the inbox today.

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` with a file in the inbox and an active pointer | → | `checkPushedConfig` | `test/reload/pushed-config-boots.ci` |
| A BGP session that closes in the window | → | `HealthRevert.OnPeerClosed` | `test/reload/pushed-config-reverts.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A valid file in the inbox, on a device with an active version | The daemon runs the pushed text, `show config running` shows it, and it is the active version | The previous version stays in the history, for the rollback |
| AC-2 | A session closes in the window | The running daemon and the active version return to the previous text, and the log says so | A part that needs a restart stays, with a message that names the restart |
| AC-3 | The daemon crashes in the window | The next start runs the previous text | None: the push was not accepted |
| AC-4 | The window ends with no close | The push is accepted, and the recorded hash is the hash of the running text | None |
| AC-5 | An operator commits a change after the push, then restarts | The daemon runs the operator's change | None: the inbox was used up |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestPushedConfigBecomesTheActiveVersion` | `cmd/ze/pushed_config_test.go` | AC-1, AC-5 | |
| `TestHealthRevertRestoresTheActiveVersion` | `cmd/ze/health_revert_test.go` | AC-2 | |

The tests of `cmd/ze/health_revert_test.go` assert the mirror write. Their change
needs an independent `ze-test-judge`.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `pushed-config-boots` | `test/reload/pushed-config-boots.ci` | An operator pushes a file and restarts | |
| `pushed-config-reverts` | `test/reload/pushed-config-reverts.ci` | The pushed file breaks a session | |

## Subsystems changed

- `cmd/ze` - the inbox import and the monitor
- `cmd/ze/hub` - the window that accepts at its deadline
- `internal/component/config/confirm` - the same
- `pkg/zefs` - the descriptions of the hash keys

## Implementation Steps

1. Get the three owner decisions, and complete the design sections.
2. Write the two functional tests and see them fail.
3. Import the inbox as the active version.
4. Connect the monitor to the staged reload revert.
5. Correct the pages: `docs/architecture/appliance/device-config.md`, `docs/guide/appliance.md`, `docs/architecture/core-design.md`.

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-5 all demonstrated
- [ ] Wiring Test table complete
- [ ] The scoped tests pass in the main checkout: `./le test unit pkg path cmd/ze/`, `./le test unit pkg path internal/component/config/confirm/`, `./le test functional reload`
- [ ] Every A-N confirmed or broken

### TDD
- [ ] Tests written
- [ ] Tests FAIL
- [ ] Tests PASS
