# Spec: network-attack-0-umbrella

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | Thomas asked on 2026-12-31 for every network-reachable crash, freeze and starvation to be found and fixed before the first release. `plan/README.md` puts hardening, race and security fixes in release preparation. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Find and fix everything on the network that can crash, freeze or starve Ze
before its first release.** The work covers every message Ze accepts before a
login or a protocol peer is authenticated. It starts with DHCP, LDP, IKEv2
payloads, and the web and API logins. It runs in a lab only, against Ze only.

Goal: no emergency release after 1.0.

Thomas's final check has two parts:

1. The tools find, without help, past hangs that a separate agent put back by
   undoing their fixes.
2. A full week of attacks finds no new way to stop Ze.

### Three failures, defined

| Failure | Meaning for this set |
|---------|----------------------|
| Crash | The daemon exits, or a contained panic ends a task that then does not come back |
| Freeze | The daemon runs, but a valid peer, a new login or a CLI command gets no answer within the bound of its oracle |
| Starve | Hostile input makes memory, goroutines, file descriptors, disk or CPU grow without a limit, or takes from valid clients the share they need |

A panic that `internal/core/taskguard` contains is still a finding. The guard
limits the damage. It does not make the input safe.

### Children

| Child | Delivers | Depends |
|-------|----------|---------|
| `plan/release/validation/spec-network-attack-1-exposed-surface-gate.md` | The list of what a stranger can reach, derived from the code, and a check that refuses a new listener with no attack | - |
| `plan/release/validation/spec-network-attack-2-lab-and-oracles.md` | The lab, the attack driver and the crash, freeze and starve oracles | 1 |
| `plan/release/validation/spec-network-attack-3-seeded-scheduler.md` | The test mode that controls goroutine order, so a hang found once replays every time | - |
| `plan/release/validation/spec-network-attack-4-campaigns.md` | The attacks for each protocol, and the fixes | 1, 2; uses 3 when it exists |
| `plan/release/validation/spec-network-attack-5-acceptance.md` | The blind test with old hangs put back, and the week of attacks | 1 to 4 |

Children 1 and 3 can start at the same time. Child 3 has the most technical
risk, so its first phase is a small experiment.

### Boundary with other specs

| Spec | Boundary |
|------|----------|
| `plan/release/validation/spec-release-audit-7-resilience-security.md` | It records audit findings and changes no code. It can cite the results of this set. |
| `plan/release/validation/spec-release-audit-1-surface-inventory.md` | It lists user-visible surfaces for an audit. Child 1 lists input that arrives before authentication, and keeps the list checked. |
| `plan/post-release/engineering/spec-improve-3-event-replay-deferred-deterministic-scheduler.md` | Child 3 builds the scheduler. That spec keeps the replay of a captured production session on top of it. |
| `plan/post-release/engineering/spec-improve-8-fuzz-decode-context.md` | It owns negotiated-capability fuzzing for BGP. |
| `plan/post-release/engineering/spec-rfc-evidence-strength-6-error-handling-fuzz.md` | It checks that malformed input gets the outcome the RFC states. This set checks that Ze stays up. |
| `plan/post-release/engineering/spec-bng-scale-1-line-generator.md` | Its simulated homes reuse the lab of child 2, and can supply background load to it. |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/security/07-exposed-network-services-and-tls.md` - exposed services and their trust boundary
- [ ] `docs/architecture/security/11-findings-register-and-recommendations.md` - findings already recorded
  → Constraint: recheck an old finding before you call it current
- [ ] `ai/owner/machines.md` - which machine runs what
  → Constraint: development stays in the main checkout; time and throughput figures from the server `claude` are not evidence

**Key insights:**
- Ze already contains panics (`taskguard`), limits refused logins (`authlimit`) and runs every native fuzz target each night. The gap is input sequences, freezes, starvation and exact replay.

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-31)
- [ ] `internal/core/taskguard/guard.go` - contains a panic in a named task and counts it in `ze_task_panics_total`
- [ ] `internal/core/authlimit/limiter.go` - limits refused logins for each client over a fixed window
- [ ] `.github/workflows/evidence-nightly.yml` - runs `./le test fuzz run` each night on a hosted runner; advisory
- [ ] `internal/chaos/README.md` - seeded BGP chaos with a virtual clock, mock network, replay and shrinking

**Behavior to preserve:** production builds do not change except for the fixes child 4 lands.

**Behavior to change:** each network-reachable crash, freeze or starvation that the campaigns find.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Native fuzz sweep | `internal/le/test/fuzz` | Discovers and runs each `func Fuzz` | Extends: child 4 adds targets, child 2 adds stateful runs |
| Seeded chaos | `internal/chaos` | Seeds, faults, virtual clock, mock network, shrinking, for BGP | Extends: children 2 and 3 reuse these packages |
| Panic containment | `internal/core/taskguard` | Keeps the daemon up after a panic in a guarded task | Extends as an oracle input: each contained panic is a finding |
| Login limit | `internal/core/authlimit` | Bounds refused logins | Attacked by child 4, not replaced |
| Patched toolchain | `internal/le/go/stdpatch` | Applies patches to a GOROOT at build time | Extends: child 3 adds a separate test-only set |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | One seed can replay the goroutine order of the in-process daemon | Child 3, analysis of Go scheduler options | Replay covers a smaller unit, such as one protocol engine | The experiment in phase 1 of child 3 | unvalidated |
| A-2 | A week of attack fits beside other work on the server | `ai/owner/machines.md`: 32 CPUs, 4 job slots | The week needs another machine | Choice C-1 and a one-day trial | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A clean week is read as proof that no fault remains | A report that says "secure" | Report what was attacked, for how long, and with what coverage. State what was not reached |
| R-2 | A public commit or page describes a crash before its fix | A finding on a page or in a journal row with no fix | Land the finding with its fix in one commit; keep the page private while a finding is open |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | The tools ship nothing. A wrong fix in child 4 can refuse valid traffic. |
| How is it reverted? | One commit for each fix |
| Who else touches this path? | Every protocol owner named in child 4 |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Children 1 to 4 are closed | Each entry point in the list of child 1 names the attack that covered it, its running time and its result | An entry point that only an authenticated peer reaches, listed as such with the check that authenticates it |
| AC-2 | The blind test of child 5 | The tools report each hang that was put back and give a seed or an input that replays it | None: a missed hang fails the check |
| AC-3 | The week of child 5 | Ze answers its health checks for 168 hours of continuous attack on one unchanged build | Findings fixed before the week started |

## Subsystems changed

This umbrella changes no code. Each child names its directories.

## Design presentation

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Where the week of attacks runs | (a) the server `claude`, one of its four job slots (recommended); (b) another Linux machine | |
| C-2 | What a finding does to the week | (a) fix it and start the 168 hours again (recommended: the check says "a full week finds no new way"); (b) continue and count only the clean time | |
| C-3 | Where the status page goes while findings are open | (a) a private page only Thomas can read (recommended); (b) a local HTML file | |

## Implementation Steps

1. **Phase: surface and experiment** - child 1, and phase 1 of child 3, in parallel.
2. **Phase: first usable version** - child 2 with DHCP attacked and one hang replayed. Publish the page Thomas asked for, with what he must supply at the top.
3. **Phase: campaigns** - child 4, one agent for each protocol; the main thread runs the tests.
4. **Phase: acceptance** - child 5.
