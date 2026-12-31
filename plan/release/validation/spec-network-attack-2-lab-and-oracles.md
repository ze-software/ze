# Spec: network-attack-2-lab-and-oracles

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | The attacks before the first release need a lab, and a way to see a freeze or a leak that is not a crash. |
| RFC gaps | - |
| Depends | `plan/release/validation/spec-network-attack-1-exposed-surface-gate.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Attack a running Ze and know within seconds that it crashed, froze or
starved.** Child of `plan/release/validation/spec-network-attack-0-umbrella.md`.

A fuzz target proves that one parser returns for one input. It does not see a
lock that a session never releases, a queue that fills, or a table that grows
for each spoofed sender. This spec supplies three things:

1. **An attack driver.** From one seed it produces message sequences against one
   entry point: valid, malformed, out of order, repeated, slow, half-open and
   from many spoofed senders. It records what it sent.
2. **Oracles.** They judge the daemon during and after each sequence.
3. **A finding record.** Seed, sequence, build, oracle and evidence, reduced to
   the smallest sequence that still fails.

### Oracles

| Oracle | Question | How it answers |
|--------|----------|----------------|
| Crash | Did the daemon exit, or did a guard contain a panic? | Process state and `ze_task_panics_total` |
| Valid peer | Does a correct peer of the attacked protocol still get service? | A separate client completes a real exchange during the attack |
| Other services | Do CLI, web login and an established BGP session still work? | One probe of each, with a bound measured on an idle daemon |
| Recovery | Does everything return to normal after the attack stops? | The same probes after a fixed quiet time |
| Growth | Do memory, goroutines, file descriptors and table sizes stop growing? | Samples during a constant attack; a steady rise is a finding |
| Release | Is what the attack took given back? | Goroutines, descriptors and table entries return to the level before it |

The bound of each probe comes from a measurement of the idle daemon in the same
lab run, multiplied by a stated factor. A fixed number of seconds would fail on
a loaded machine.

### Safety

The attack driver sends only inside the lab's own network. It refuses a target
address outside the lab, and it has no option that lifts this limit. It lives
under `internal/le` or `internal/test`, and no shipped binary contains it.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/testing/interop.md` - how a lab declares containers, networks and cleanup
- [ ] `docs/architecture/testing/qemu-integration.md` - guests with Ze's own kernel
- [ ] `ai/META-DECISIONS-SITUATIONAL.md`, "Test systems and labs" - which kernel and which machine a lab may use
- [ ] `docs/architecture/chaos-web-dashboard.md` - chaos orchestration and its virtual clock

**Key insights:**
- Two levels are necessary. In process, with a mock network, a run is fast and child 3 can replay it exactly. In the lab, with real sockets, it covers kernel paths but replays only what was sent.

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-31)
- [ ] `internal/chaos/README.md` - fault injection, shrinking and the reactor state checker, for BGP
- [ ] `internal/chaos/virtualclock.go` - an ordered timer heap that fires callbacks in the caller's goroutine
- [ ] `internal/le/test/stressrepro` - repeats a test under load to reproduce an intermittent failure

**Behavior to preserve:** `./le chaos` and `./le test fuzz` keep their commands and output.

**Behavior to change:** none in the product.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Swarm runner and reducer | `internal/chaos/fuzz`, `internal/chaos/shrink` | Runs many seeds and reduces a failing profile, for BGP | Extends to other protocols |
| Mock network | `internal/chaos/mocknet` | In-memory connections with seeded faults | Extends: datagram support, if design finds it absent |
| Lab framework | `internal/le/interoplab` | Containers, networks, readiness and cleanup | Extends: one attack scenario kind |
| Anomaly watchdog | `internal/chaos/watchdog` | Detects reconnect timeouts and stalled convergence | Extends: the freeze oracles |
| Panic counter | `internal/core/taskguard` | Counts each contained panic by component and task | Read by the crash oracle |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Each protocol engine can run in process on a mock network | BGP does so in `internal/chaos/inprocess` | That protocol is attacked only in the lab, without exact replay | One trial for each engine at design | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | An oracle never fails, so a clean run proves nothing | No oracle ever reported during development | AC-2: a planted fault for each oracle |
| R-2 | A loaded machine looks like a freeze | Findings that do not repeat | Compare with a second, unattacked daemon in the same run |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le` attack command for one entry point | → | driver, daemon, oracles, finding record | `TestAttackRunReportsPlantedFreeze` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | One command names an entry point of child 1 and a duration | The run attacks it, prints each oracle's result, and exits non-zero on a finding | None |
| AC-2 | A test build with one planted fault for each oracle: an exit, a contained panic, a lock kept, a table with no limit, a goroutine never ended | The matching oracle reports each fault and names what stopped or grew | None: an oracle that misses its own fault is not finished |
| AC-3 | A finding | The record holds the seed and a reduced sequence; one command sends it again and gets the same oracle result | In the lab, a finding that depends on kernel timing: the record states how many of 20 repeats failed |
| AC-4 | A target address outside the lab network | The driver refuses, names the address, and sends nothing | None |
| AC-5 | A healthy daemon for one hour with valid traffic only | Every oracle reports healthy | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestAttackRunReportsPlantedFreeze` | AC-1, AC-2 for the lock | |
| `TestGrowthOracleSeesUnboundedTable` | AC-2 for the table | |
| `TestFindingReplaysFromRecord` | AC-3 | |
| `TestDriverRefusesTargetOutsideLab` | AC-4 | |

## Subsystems changed
- `internal/chaos` - shared driver, reducer and oracle code for every protocol
- `internal/le/interoplab` - the attack lab
- `internal/le/test` - the command
- `docs/architecture/testing` - how to run an attack and read a finding

## Design presentation

### Choices for Thomas

None beyond those of the umbrella.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** - the command, and a run that reports a planted freeze.
2. **Phase: Oracles** - one planted fault for each, seen to fail before the oracle exists.
3. **Phase: DHCP end to end** - the first real target, and the first usable version for Thomas's page.
4. **Phase: Reducer and record** - replay a finding with one command.

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Containment | No route from the lab network to another network; the driver checks each target |
| Shipping | No package of the driver is linked into `ze` |
