# Spec: network-attack-3-seeded-scheduler

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | Thomas asked on 2026-12-31 for a test mode that controls the order in which Ze's goroutines run, so that a hang found once replays every time, before the first release. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Build a test mode in which one seed decides the order of Ze's goroutines.**
The same build, input and seed give the same order, so a hang found once
replays every time. Child of
`plan/release/validation/spec-network-attack-0-umbrella.md`.

### What decides the order today, and what this mode does

| Source of chance | In this mode |
|------------------|--------------|
| Which goroutine runs next, and on which processor | One goroutine runs at a time. The seed chooses the next one |
| When a running goroutine is interrupted | No timed preemption. A switch occurs only at a known point: a channel, lock, wait group, `select`, sleep, goroutine start, or an explicit yield |
| Which ready case a `select` takes | The seed chooses |
| Map iteration order and runtime random numbers | Derived from the seed |
| Time | The virtual clock moves only when no goroutine can run |
| Network | The mock network of `internal/chaos/mocknet` |
| Real sockets, kernel, VPP, cgo | Not controlled. A run that touches one is refused, not silently made random |

### Finding hangs

The runner tries many seeds. It does not only choose at random. It also runs a
strategy that keeps one goroutine back for a long time, because many hangs
need one slow goroutine.

It reports these states:

| State | Report |
|-------|--------|
| Nothing can run and no timer is pending | Deadlock: each goroutine, what it waits for, and who holds that lock |
| Some goroutines wait for each other while the rest continue | Partial deadlock: the cycle |
| A goroutine is ready but the program makes no progress within a bound of steps | Livelock or starvation |
| An oracle of child 2 fails | That oracle, at a step number |

### Why a runtime patch

`plan/records/deterministic-simulation-analysis.md` compared the options and
preferred injected clocks and connections. Its objection to a changed Go
runtime was the cost to maintain a fork. Ze has since built
`internal/le/go/stdpatch`, which applies a patch to the pinned toolchain at
build time with no fork, and already carries one runtime patch. The clock and
network parts of that analysis stay in use here.

The patch of this mode is a separate set. The toolchain that builds a shipped
binary never contains it.

### Boundary with the older spec

`plan/post-release/engineering/spec-improve-3-event-replay-deferred-deterministic-scheduler.md`
keeps two things: replay of a session captured in production in its captured
order, and timer-driven and multi-peer replay from a capture. It uses the
scheduler that this spec builds.

## Required Reading

### Architecture Docs
- [ ] `plan/records/deterministic-simulation-analysis.md` - sections 4 and 6
  → Decision: keep injected clocks and connections; this spec adds only the scheduling layer
- [ ] `docs/contributing/patching-the-standard-library.md` - how a patch is applied, keyed and retired
  → Constraint: a Go release that moves the patched code makes the build refuse
- [ ] Go runtime source at the version `go.mod` pins: the scheduler, `select`, semaphores and `testing/synctest`
  → Constraint: read the pinned source; do not design from memory

**Key insights:**
- `testing/synctest` gives virtual time and sees a bubble in which every goroutine is durably blocked. It does not choose the order of goroutines, and it does not count a goroutine that waits for a mutex as durably blocked.

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-31)
- [ ] `internal/chaos/virtualclock.go` - virtual time; callbacks fire in the caller's goroutine
- [ ] `internal/chaos/inprocess/runner.go` - runs the BGP reactor in process from a seed; the Go scheduler still chooses the order
- [ ] `internal/le/go/stdpatch/patches` - two patches, one of them in the runtime

**Behavior to preserve:** normal test and production builds use the toolchain they use today.

**Behavior to change:** none in the product.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Patched toolchain | `internal/le/go/stdpatch` | Builds a patched GOROOT | Extends: a second, test-only patch set with its own key |
| Virtual clock | `internal/chaos/virtualclock.go`, `internal/core/clock` | Injected time | Extends: time moves when nothing can run |
| Mock network | `internal/chaos/mocknet` | Injected connections | Extends |
| `testing/synctest` | Go standard library, used in many Ze tests | Virtual time in one bubble | Does not replace it. Design decides whether the mode builds on its bubble |
| Stress reproduction | `internal/le/test/stressrepro` | Repeats a test under load | Does not apply: it raises probability, this mode gives certainty |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A small runtime patch can choose the next goroutine and the `select` case | The analysis records a published example that changed about ten lines and was "mostly" deterministic | Rewrite the source at build time instead, with a yield at each synchronization call | Phase 1 | unvalidated |
| A-2 | The daemon, or one protocol engine, runs with no uncontrolled source | BGP already runs in process | The mode covers fewer engines; the list says which | Phase 3, engine by engine | unvalidated |
| A-3 | Switching only at synchronization points finds the hangs that matter | A hang is a lock, channel or wait cycle | Data races need the race detector as well | Compare with the old hangs of child 5 | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A run looks repeatable but is not | Two runs of one seed differ | Hash the sequence of choices and compare it on every replay |
| R-2 | The test patch reaches a shipped binary | A release build key that names it | AC-5 |
| R-3 | Each Go upgrade breaks the patch | The build refuses at an upgrade | Keep the patch small; the normal build does not depend on it |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le` command that runs a named test with a seed | → | the patched toolchain and the seeded scheduler | `TestSeedReplaysSameOrder` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | One seed, 1,000 runs, on macOS arm64 and Linux amd64 | On each platform, every run has the same sequence of choices | The two platforms can differ from each other: their compiled code differs |
| AC-2 | A set of small programs, each with one known fault: lock order, lost wakeup, full channel, missing unlock, starvation | The runner finds each fault and names the goroutines and what they wait for | None |
| AC-3 | A failing seed from AC-2 | It fails on every one of 1,000 replays, and passes with the fault corrected | None |
| AC-4 | Code under test opens a real socket | The run stops and names the call | Calls on an explicit list with a stated reason |
| AC-5 | A shipped binary | Its toolchain key and symbols show that it does not contain the scheduler patch | None |
| AC-6 | The BGP reactor in process | A failing seed replays at the same step | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestSeedReplaysSameOrder` | AC-1 | |
| `TestSchedulerFindsKnownFaults` | AC-2, AC-3 | |
| `TestSchedulerRefusesUncontrolledInput` | AC-4 | |
| `TestReleaseBinaryHasNoSchedulerPatch` | AC-5 | |

## Subsystems changed
- `internal/le/go/stdpatch` - a separate test-only patch set
- `internal/chaos` - the runner, strategies and deadlock report
- `internal/le/test` - the command
- `docs/contributing` - how to find and replay a hang

## Design presentation

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| `testing/synctest` alone | It controls time, not order, and can miss a deadlock on a mutex |
| One processor and no patch | The Go scheduler still makes choices that no seed controls |
| A scheduler interface in Ze's own code | Every lock and channel in the product would have to go through it |
| Record a real run and replay it | It replays one run. It does not search for the order that hangs |

### Choices for Thomas

None. The mode is a development tool and changes nothing an operator sees.

## Implementation Steps

1. **Phase: Experiment (MANDATORY FIRST)** - patch the pinned runtime, run two goroutines that contend for a lock, and show AC-1 for that case. If this fails, use the alternative in A-1 before any other work.
2. **Phase: Known faults** - AC-2 and AC-3.
3. **Phase: Ze** - the BGP reactor first, because it already runs in process. Then DHCP, LDP and IKE.
4. **Phase: Hand over** - child 4 uses the mode for each engine that runs in it.
