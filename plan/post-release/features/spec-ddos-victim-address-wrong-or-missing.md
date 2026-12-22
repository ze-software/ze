# Spec: ddos-victim-address-wrong-or-missing

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | services |
| Release reason | DDoS mitigation ships Experimental in the first release under the owner's scope rule, so this is post-release work. It is a defect of implemented behavior, not a new capability. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

This is a skeleton. It records the defect, the evidence and the questions. No
design is chosen. The template sections that need a design (Design documents,
census, Design presentation, integration and documentation checklists) are not
written.

## Task

**The problem.** `ddos detect` detects an attack on an interface, then names the
address under attack. The address it reads from `traffic usage` can be wrong or
missing. The responders act on that address, so they can act against an innocent
address, or not act at all while the attack continues.

**The goal.** The address in an attack event is the address the attack is sent
to. When the box cannot tell which address that is, the event says so and no
responder acts on a guess.

### Evidence

Every row was read in the code on 2026-12-22. Nothing was run.

| # | Fact | Where |
|---|------|-------|
| E-1 | The ingress program records the source address of each packet. Only the egress program records a destination. The destination of traffic that arrives on the attacked interface is recorded nowhere. | `buildCollectionSpec`, `directionInsns` (`internal/plugins/trafficusage/program_linux.go`) |
| E-2 | An address the router owns is delivered locally and leaves by no interface, so no egress list holds it. Loopback is the exception, because its traffic both leaves and arrives there. Replies that leave by the attacked interface put the remote ends in its egress list. | E-1, and the comment on `characterizeTargetBoxWide` (`internal/plugins/ddos/detect/characterize.go`) |
| E-3 | The detector asks the attacked interface's own egress list first. It asks the other interfaces only when that list names no destination, so any traffic that leaves the attacked interface supplies the victim. | `characterizeTarget` (`internal/plugins/ddos/detect/characterize.go`) |
| E-4 | The choice ranks byte totals that the maps have held since the programs were attached, or since the entry was last evicted. Bytes of the attack are in the total and are not told apart. A destination busy for days wins over one attacked for seconds. The box-wide search ranks the same totals. | `bestDestinationBytes`, `parseTopDestinationAcrossInterfaces` (same file); `accountInsns` (`program_linux.go`) |
| E-5 | The flow query is limited to the victim already chosen. The detector derives a victim from the flows only when `traffic usage` named none. Conntrack therefore never corrects a wrong victim. | `queryRecentFlows`, `awaitClassifiableFlows`, `characterizeFromFlows` (`characterize.go`) |
| E-6 | When `traffic usage` does not account the attacked interface, the query answers an error and the detector stops there. It does not try the other interfaces. | `characterizeTarget`; `handleShowTrafficUsage` (`internal/plugins/trafficusage/show.go`) |
| E-7 | `traffic usage` counts as naming the victim when it is enabled and any one listed interface has `track-ip`. `ze doctor` then reports nothing, both for the detector and for the FlowSpec fallback. | `TrafficUsageNamesVictim` (`internal/core/ddosevent/flowsource.go`); `checkFlowSource` (`internal/plugins/ddos/detect/doctor.go`); `checkFlowData` (`internal/plugins/ddos/flowspec/doctor_flow_data.go`) |

### What the operator gets

Each row assumes `response-level enforce`.

| Responder and configuration | Result of a wrong or missing victim |
|-----------------------------|-------------------------------------|
| `ddos local`, attack on an owned address, `forward-mitigation false` (default) | The wrong address is remote, so nothing is installed and the attack continues. `hookForDirection` (`internal/plugins/ddos/local/responder.go`) |
| `ddos local`, `forward-mitigation true` | A drop on the FORWARD hook for transit traffic to the innocent address |
| `ddos flowspec`, `blackhole-fallback true`, `critical` severity | A FlowSpec discard is announced for the innocent address. `onDetected` (`internal/plugins/ddos/flowspec/responder.go`) |
| `ddos flowspec`, characterization with conntrack | The innocent address's own flows are classified, and a FlowSpec rule can be announced for it at any severity. `onCharacterized` (same file) |
| Any responder, no victim named | No mitigation |

### Why the tests do not show it

- Most DDoS functional tests flood `lo`. The interface the flood arrives on is
  also the one it leaves by, so E-1 to E-3 cannot appear.
- `test/plugin/ddos-transit-forward-drop.ci` uses a veth pair, but its setup
  keeps the receiving end free of outgoing traffic. It covers only the case
  where the attacked interface's egress list is empty.
- Inferred, not measured: a fresh daemon has near-empty maps, so E-4 cannot
  appear in a test that does not first build an old total.

### Relation to other specs

`plan/post-release/features/spec-ddos-per-destination-detection.md` adds a
capability: to detect an attack on one destination while the total looks normal.
This spec corrects the address named after a detection that already happened. Both
need a rate for each destination. The design here must say whether that spec can
use the same source, and must not take on its baselines or thresholds.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/ddos/cp-survival-5-detect-5-characterization.md` - how the victim and the vector are found
  → Constraint: a design that changes the order of the two stages changes this page
- [ ] `docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md` - the detector and responder split
- [ ] `docs/architecture/traffic/traffic-usage.md` - what each map counts
- [ ] `internal/plugins/trafficusage/README.md`, `internal/plugins/ddos/README.md` - invariants before an edit

**Key insights:**
- The two sources fail differently. `traffic usage` never sees the destination of
  arriving traffic. Conntrack sees it, but holds no interface and is refreshed
  only after the detector has already named a victim.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/trafficusage/program_linux.go` - builds one ingress and one egress program for each interface
- [ ] `internal/plugins/trafficusage/show.go` - prints the live maps
- [ ] `internal/plugins/ddos/detect/characterize.go` - chooses the victim, then classifies its flows
- [ ] `internal/plugins/ddos/local/responder.go` - chooses the hook from the direction and installs the drop
- [ ] `internal/plugins/ddos/flowspec/responder.go` - announces on characterization, or early through the fallback
- [ ] `internal/core/ddosevent/flowsource.go` - says which configuration can name a victim
- [ ] `internal/plugins/flowexport/register.go`, `internal/plugins/flowexport/conntrack/delta.go` - forced dump and byte differences

**Behavior to preserve:**
- The meaning of `ingress-ips` (sources) and `egress-ips` (destinations) in `show traffic usage`, and of the metrics built from them.
- A responder does not act on an event whose victim is unresolved.
- A missing source degrades the event and never stops detection.

**Behavior to change:**
- How the victim is chosen, and what an operator is told when it cannot be.

## Existing Mechanisms (MANDATORY)

The last column says what the mechanism lacks. Whether each one is extended or
replaced is for the design.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Address maps | `internal/plugins/trafficusage/program_linux.go` `buildCollectionSpec` | Bytes by source on ingress, by destination on egress | Open: lacks the destination on ingress |
| Box-wide search | `internal/plugins/ddos/detect/characterize.go` `characterizeTargetBoxWide` | Finds a forwarded victim on the interface it leaves by | Open: runs only on an empty list, and cannot find an owned address |
| Recent-flow ring | `internal/plugins/flowexport/recent.go`, `show flow recent` | Holds recent conntrack flows with destination and byte difference | Open: holds no ingress interface |
| Forced conntrack dump | `internal/plugins/flowexport/register.go` `startFlowSubsystems` | Dumps conntrack when `AttackDetected` arrives | Open: runs after the victim is named |
| Victim from flows | `internal/plugins/ddos/detect/characterize.go` `dominantDestination` | Names the destination with the most packets in the window | Open: used only when `traffic usage` named none |
| Unresolved-victim guard | `applyMitigation` (`internal/plugins/ddos/local/responder.go`), `announce` (`internal/plugins/ddos/flowspec/responder.go`) | Refuses to act without a victim | Expected to stay: it is the safe result when no source is trusted |
| Direction | `internal/plugins/ddos/detect/characterize.go` `classifyDirection` | Local or remote, from the victim address | Does not apply: correct once the victim is |
| Readiness checks | `internal/core/ddosevent/flowsource.go` `TrafficUsageNamesVictim` and its two doctor callers | Warn when nothing can name a victim | Open: accept a configuration that cannot name it (E-7) |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Packets that arrive on, and leave by, an accounted interface; conntrack entries of the host.

### Transformation Path
1. The kernel programs add bytes to the maps of each interface.
2. A rate over the threshold confirms an attack on one interface.
3. The detector asks `show traffic usage` for that interface and chooses a victim (the defect).
4. It emits `AttackDetected`. `flow-export` forces a conntrack dump.
5. It asks `show flow recent` for the chosen victim, classifies, and emits `AttackCharacterized`.
6. The responders act on the address in each event.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Kernel program ↔ `traffic usage` | Maps read when the command runs | No |
| Detector ↔ `traffic usage`, `flow-export` | Command dispatch, JSON answer | No |
| Detector ↔ responders | `AttackDetected`, `AttackCharacterized` | No |

### Integration Points
- `characterizeTarget` - the one place the first victim is chosen
- `characterizeFromFlows` - the one place a victim is taken from flows
- `TrafficUsageNamesVictim` - the shared answer both doctor checks read

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No duplicated functionality (extends existing, does not recreate) | No | Owed by the design, against the Existing Mechanisms table |

## Open Design Questions

| # | Question | What the code says |
|---|----------|--------------------|
| Q-1 | Count the destination on ingress in the eBPF program, or take the victim from conntrack first? | Q-1a and Q-1b |
| Q-1a | Cost of counting on ingress | `track-ip` already creates four LRU maps for each interface, `max-entries` 10240 by default. One destination map for each family adds two, and one more lookup and update for each arriving packet. A flood over many destinations can evict entries. The unit holds `CAP_BPF` without `CAP_PERFMON`, so the program must initialize every stack byte it passes, use only constant packet offsets, and read the packet before its first helper call. `TestTrafficUsageLoadsUnderTheUnitCapabilities` tests the load under those capabilities. The design must also say what `show traffic usage` and the metrics print. |
| Q-1b | Cost of conntrack first | The dump is forced by the event that already carries the victim, so the order must change and the first event waits for a dump. The ring is for the whole host, with no ingress interface, and drops its oldest records (4096 by default). A flow seen for the first time carries its whole total, not the bytes of the window. `dominantDestination` ranks packets, not bytes. Conntrack export is optional, and the comment on `DeltaTracker` says it does not scale to 100G churn. |
| Q-2 | How are the bytes of the attack window ranked, and not lifetime totals? | The maps hold totals only, and the detector keeps no earlier reading. A difference needs two readings: one kept from before the attack, or two taken after confirmation, which delays the event. The design must handle a total that falls after a re-attach or an eviction. |
| Q-3 | What happens when two sources name different victims? | Today the first source wins and the other is never heard. `ddos local` applies again on `AttackCharacterized`, so a corrected victim can replace the first drop. `ddos flowspec` cannot: `onCharacterized` keeps a fallback rule already announced, so it would stay on the first address. |
| Q-4 | What happens when the attack has no single victim, or no source is trusted? | The guard refuses an unresolved victim. The event does not say why it is unresolved. |
| Q-5 | What does the detector do when the attacked interface is not accounted (E-6)? | It takes no victim from `traffic usage`. Conntrack can still name one in the second stage. |
| Q-6 | Which answers change `ze doctor`? | Any answer that keeps a configuration unable to name the victim must be reported (E-7). An answer that counts on ingress makes accounting of the attacked interface the condition, not of any interface. An answer that needs conntrack makes `flow-export conntrack` a condition. |
| Q-7 | Which answers change `docs/guide/ddos-mitigation.md`? | All of them: the page tells the operator which source names the victim. Q-1a also changes `docs/guide/traffic-usage.md` and the command and metric pages. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The wrong victim occurs on a live box as the code reads | Evidence table, read and not run | The defect is narrower than stated | The planned functional tests, red before the fix | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | More work for each packet lowers the forwarding rate | Throughput with `track-ip` before and after | Measure before the design is chosen |
| R-2 | Waiting for a better answer delays the first mitigation | Time from confirmation to the first drop | State the limit in the design |

## Wiring Test (MANDATORY -- NOT deferrable)

All tests are planned. None exists.

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Flood arriving on a veth, with `ddos detect` and `ddos local` configured | → | victim choice in `internal/plugins/ddos/detect` | `test/plugin/ddos-victim-owned-address-veth.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A flood arrives on a veth at an address the router owns, while larger traffic to another address leaves the same interface | The incident in `show ddos \| status` names the owned address, and `ddos local` in `enforce` drops the flood on the INPUT hook | The other traffic keeps flowing, because it is not under attack |
| AC-2 | A flood arrives on one interface for a forwarded address, while other traffic leaves the attacked interface | The incident names the flooded address, and with `forward-mitigation true` the drop on the FORWARD hook matches that address | Traffic to every other address keeps flowing |
| AC-3 | One destination holds a large total from before the attack, and another is flooded | The incident names the flooded address | The older destination keeps its traffic and its totals in `show traffic usage` |
| AC-4 | AC-1 and AC-3 with IPv6 addresses | The incident names the flooded IPv6 address | As AC-1 and AC-3 |
| AC-5 | The box cannot tell which address is attacked | The incident is recorded with its victim shown as unresolved and the reason, and each responder reports that it took no action | All traffic, the flood included, because a drop on a guess harms an innocent address |
| AC-6 | `blackhole-fallback true`, a `critical` attack on a forwarded address, and a busier innocent destination | The FlowSpec discard is announced for the attacked address | The innocent address keeps its traffic and has no route announced |
| AC-7 | A configuration in which no source can name the victim of an attack on a monitored interface | `ze doctor` reports a warning that names the interface and the setting to add | A configuration that can name the victim gets no warning |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestVictimIgnoresLifetimeTotal` | AC-3, AC-4: an old total does not win | planned |
| `TestVictimSourcesDisagree` | AC-5: the result the design gives Q-3 and Q-4 | planned |
| `TestDoctorReportsInterfaceThatCannotNameVictim` | AC-7 | planned |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ddos-victim-owned-address-veth` | `test/plugin/ddos-victim-owned-address-veth.ci` (Linux) | AC-1, AC-4: flood over a veth at an owned address, other traffic leaving the same interface | planned |
| `ddos-victim-old-total` | `test/plugin/ddos-victim-old-total.ci` (Linux) | AC-3: a destination with a large old total is not the one attacked | planned |
| `ddos-victim-forwarded-busy-egress` | `test/plugin/ddos-victim-forwarded-busy-egress.ci` (Linux) | AC-2: forwarded victim, attacked interface not silent | planned |
| `ddos-victim-flowspec-fallback` | `test/plugin/ddos-victim-flowspec-fallback.ci` (Linux) | AC-6: the announced prefix is the attacked one | planned |

The flood of AC-1 must really cross the veth. Linux delivers traffic between two
addresses of one network namespace over `lo`, so the sender needs its own
namespace. The test must assert that the veth received the flood, and must fail
on the code of 2026-12-22.

## Subsystems changed

Candidates. The answers to Q-1 to Q-7 decide which of them change.

- `internal/plugins/ddos/detect` - how the victim is chosen, and its doctor check
- `internal/plugins/ddos/flowspec` - what a corrected victim does to a rule already announced, and its doctor check
- `internal/plugins/trafficusage` - only if the destination is counted on ingress
- `internal/core/ddosevent` - which configuration can name a victim

## Implementation Steps

The design adds the later phases once Q-1 to Q-7 are answered.

1. **Phase: Wiring (MANDATORY FIRST)** -- write the functional tests above
   - Tests: `ddos-victim-owned-address-veth`, `ddos-victim-old-total`
   - Verify: each one fails on the code of 2026-12-22 because the incident names the wrong address, or none

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-7 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior: `./le test functional plugin` on Linux, run by the main thread

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `counter-counts-the-wrong-packets.md` | 2026-12-22 | `ddos detect` victim choice from `traffic usage` |

## Known Limitations
- Detection of an attack too small to raise the interface total stays with `plan/post-release/features/spec-ddos-per-destination-detection.md`.
