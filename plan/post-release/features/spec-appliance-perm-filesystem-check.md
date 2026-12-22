# Spec: appliance-perm-filesystem-check

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | The first release does not say that the appliance checks its persistent filesystem. This adds the check and its report. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

This is a skeleton. It records the defect. No design is chosen, and the template
sections that need a design are not written.

## Task

**The problem.** `/perm` is the appliance's one writable partition. It holds the
configuration, the credentials and the runtime state. Nothing on the device checks
it for filesystem errors.

- gokrazy's `mountfs` (`mount.go` of the gokrazy module) mounts `/perm` at boot
  with no check first. A failed mount is only logged.
- `verifyE2fsck` (`internal/appliance/diskverify.go`) checks the image on the
  build host. It never runs on the device.
- `ReadSuperblock` (`internal/core/ext4fs/superblock.go`) reads no error state or
  error count, and a search found no other reader of them.

An ext4 filesystem that has recorded errors therefore stays in use, and the
operator learns of it when a file is lost.

It was read in the code on 2026-12-22. Nothing was run. That the kernel replays the
ext4 journal at mount is general knowledge, and a replay does not repair recorded
errors.

**The goal.** The operator is told when `/perm` has filesystem errors, and an error
that can be repaired safely is repaired before `/perm` is written.

**To settle at design.** Whether the device can carry a repair program, because the
appliance image has no C library. What happens when a repair would delete files.
The device must still start and be reachable in each case.

No existing spec fits. `plan/post-release/features/spec-doctor-coverage-5-appliance.md`
is `ready` and its design has no such check.

## Required Reading

### Architecture Docs
- [ ] `internal/appliance/README.md`
- [ ] `docs/architecture/appliance/README.md`
- [ ] `docs/architecture/appliance/on-device-installer.md` - the format of the persistent partition, and the decision that no update reformats it
- [ ] `docs/architecture/doctor-and-health-checks.md` - how a runtime finding is reported

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/appliance/diskverify.go` - `verifyE2fsck` runs `e2fsck -f -n` on the built image, on the build host
- [ ] `internal/core/ext4fs/superblock.go` - `ReadSuperblock` reads sizes and features, not the error state
- [ ] `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/mount.go` - `mountfs` mounts `/perm` with no check

**Behavior to preserve:**
- The device starts and can be reached when `/perm` does not mount.
- No boot and no update reformats `/perm`.

**Behavior to change:**
- What the device does, and what it tells the operator, when `/perm` has filesystem errors.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The `/perm` partition, at boot.

### Transformation Path
1. gokrazy's init mounts `/perm` (no check: the defect).
2. gokrazy starts Ze, which reads and writes `/perm/ze/`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| gokrazy init ↔ Ze | Processes; the mount is made before Ze starts | No |
| Ze ↔ block device | (fill at design) | No |

### Integration Points
- The runtime doctor checks - where the finding is reported

## Wiring Test (MANDATORY -- NOT deferrable)

Planned. No test exists.

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| (fill at design) a guest boots from an image whose `/perm` records an error | → | (fill at design) | (fill at design) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | An appliance boots with a `/perm` whose superblock records filesystem errors | `ze doctor` on the device names `/perm`, the recorded error and what the operator must do. The test boots a guest from such an image and is red without the repair |
| AC-2 | An appliance boots with a `/perm` whose errors can be repaired without the loss of a file | `/perm` is clean before Ze writes to it, and the repair is in the log |
| AC-3 | An appliance boots with a `/perm` that cannot be repaired or mounted | The device starts, can be reached, and names the problem and its fix |
| AC-4 | An appliance boots with a clean `/perm` | No finding, and no file on `/perm` changes because of the check |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| (fill at design) | `internal/core/ext4fs/superblock_test.go` | The error state and the error count are read from a damaged image | |

## Subsystems changed
- `internal/core/ext4fs/` - reading the error state
- `internal/appliance/` - (settle at design) what the image carries for a repair

## Implementation Steps
1. Settle the two questions of the Task.
2. Write the red test for AC-1, make the change, then prove AC-1 to AC-4.

## Checklist
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] `./le test unit pkg path internal/core/ext4fs` passes, and the `./le test qemu` case that boots the damaged image (name at design)

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `silent-fall-through` | 2026-12-22 | appliance `/perm` is mounted with no filesystem check on the device |
