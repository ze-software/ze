# Spec: bng-scale-0-umbrella

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | subscriber |
| Release reason | L2TP and PPPoE are opt-in and Experimental in the first release, and subscriber IPv6 is post-release by owner ruling (2026-08-30). A gateway for 50,000 lines is a new capability. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Make Ze a broadband gateway that holds 50,000 subscriber lines on one
ordinary Linux server, for internet providers.**

Thomas's final check: 50,000 lines survive a full reconnect storm and the death
of either server at any moment, with every byte billed exactly once.

### Children

| Child | Delivers | Depends |
|-------|----------|---------|
| `plan/post-release/engineering/spec-bng-scale-1-line-generator.md` | Simulated homes over L2TP and PPPoE, with BNG Blaster | - |
| `plan/post-release/features/spec-bng-scale-2-capacity-and-storm.md` | 50,000 lines on one server, and mass reconnects | 1 |
| `plan/post-release/features/spec-l2tp-ipv6-subscriber.md` (exists) | IPv6 for L2TP and PPPoE subscribers | - |
| `plan/post-release/features/spec-bng-scale-3-tunnel-across-cores.md` | One L2TP tunnel served by all processor cores | 1 |
| `plan/post-release/features/spec-bng-scale-4-twin-takeover.md` | A twin server that takes over with no line dropped | 2, and the IPv6 spec |
| `plan/post-release/features/spec-bng-scale-5-billing-exactness.md` | Accounting that never bills a byte twice and states what it can lose | 4 |

The first phases of children 3 and 4 are experiments, and either result can
change the design of the others. Do both early.

### What "a line" and "ordinary server" mean

| Term | Meaning |
|------|---------|
| Line | One PPP session with authentication, an IPv4 address, an IPv6 prefix, a rate limit, accounting and traffic |
| Survives | The PPP session stays up on the home's side: no new PPP negotiation and no new login. A short loss of packets is permitted, and child 4 sets its limit |
| Ordinary server | One server that a provider can buy, with no special network card. Choice C-2 fixes the model and the ports |
| Traffic | Choice C-1. It decides the forwarding design |

### Related specs that this set uses

| Spec | Use |
|------|-----|
| `plan/post-release/features/spec-pppoe-vpp-dataplane.md` | PPPoE forwarding in VPP |
| `plan/post-release/features/spec-vpp-subscriber-shaping.md` | Rate limits for each line in VPP |
| `plan/post-release/engineering/spec-radius-acct-timewheel.md` | Interim accounting with no goroutine and ticker for each line |
| `plan/post-release/features/spec-pppoe-subscribers-produce-no-accounting-or-telemetry.md` | PPPoE telemetry |
| `plan/post-release/features/spec-vrrp-unicast-and-sync-group.md` | Several VRRP groups that move together |
| `plan/post-release/features/spec-bng-one-endpoint-down-others-serve.md` | One failed listener does not stop the others |
| `plan/proposals/spec-l2tp-12-xdp-policing.md` | A possible part of child 3 |
| `plan/release/validation/spec-network-attack-2-lab-and-oracles.md` | Shared lab and health probes |
| `plan/release/validation/spec-network-attack-3-seeded-scheduler.md` | Replays "the server dies at this step" for child 4 |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/l2tp/README.md` and `docs/architecture/l2tp/subscriber-session-model.md` - the subsystem and its decisions
- [ ] `ai/digests/subscriber.md` - one session from the first packet to shaping
- [ ] `docs/research/osvbng-source-comparison.md` - how another gateway moves sessions between members
  → Constraint: clean-room rule in `ai/META-DECISIONS.md`: an agent that writes Ze code does not open that project's source
- [ ] `ai/owner/machines.md` - machines
  → Constraint: the server `claude` gives no time or throughput figure

**Key insights:**
- The largest lab with real PPP clients has 48 sessions: three tunnels of sixteen (`docs/labs/l2tp-interop.md`). `le test scale l2tp` opens 2,000 by default, with no traffic and with Ze's own L2TP code on both sides.

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-31)
- [ ] `internal/component/l2tp/config.go` - `max-tunnels` and `max-sessions` both default to 1024; `max-sessions` applies to each tunnel
- [ ] `internal/component/l2tp/session.go` `sessionSlotLimit` - a tunnel can hold at most 65,535 sessions
- [ ] `internal/component/l2tp/pppoe/config.go` - 65,535 PPPoE sessions by default, 8 for each MAC address
- [ ] `internal/component/radius/client.go` `NextID` - one counter of 256 request identifiers for the client
- [ ] `docs/research/osvbng-source-comparison.md` - VRRP moves the address and not the subscriber sessions

**Behavior to preserve:** an L2TP or PPPoE setup that works today keeps its configuration and its behavior.

**Behavior to change:** scale, distribution over cores, takeover, and accounting across a takeover.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Subscriber session model | `internal/component/l2tp/subscriber` | One registry for L2TP and PPPoE sessions, keyed by access type | Extends: the source of the state that child 4 copies |
| VRRP | `internal/plugins/vrrp` | Moves an address and publishes `state-change` | Extends: decides which twin serves |
| Route redistribution | `internal/component/l2tp` | Advertises subscriber routes, for example into BGP | Extends: moves reachability at a takeover |
| VPP PPPoE data plane | `internal/component/l2tp/pppoe/dataplane/vpp` | In progress in its own spec | Used by child 3 if the kernel is too slow |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | One server can carry the traffic of C-1 | None yet | More servers with fewer lines each, or VPP | Child 3, phase 1, on the real hardware | unvalidated |
| A-2 | A PPP session can move to another server unseen by the home | osvbng's manual reports a switchover with no new login; not checked by us | The final check cannot be met as written | Child 4, phase 1 | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Lab homes behave better than real ones | Faults that only real modems show | Interop with real modems before any customer uses it |
| R-2 | "Every byte billed exactly once" is read as absolute | A bill disputed after a takeover | Child 5 states the limit in the guide; choice C-3 |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Up to 50,000 homes lose service, or get a wrong bill |
| How is it reverted? | The twin is optional configuration. With it off, one server works as today |
| Who else touches this path? | The specs in the table above |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | 50,000 lines with the traffic of C-1 on the server of C-2, for 24 hours | Every line stays up and gets its configured rate | Lines the test itself closes |
| AC-2 | All 50,000 lines reconnect at once | Every line is back within the time child 2 sets, and no working line is lost during the storm | None |
| AC-3 | Either server loses power at a random moment, at least 100 times, including during a storm | Every line that was up stays up, as "survives" is defined above | A line still in negotiation at that moment can start again |
| AC-4 | The accounting records after AC-1 to AC-3 | No byte is billed twice, and the unbilled part is inside the limit child 5 states | Traffic inside that limit, unless Thomas chooses an outside counter in C-3 |

## Subsystems changed

This umbrella changes no code. Each child names its directories.

## Design presentation

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Peak traffic for 50,000 lines | (a) a measured average for each line at the busy hour (recommended); (b) a fixed target that Thomas sets | |
| C-2 | Hardware | (a) two matching servers and at least one load machine, with the model and ports that Thomas chooses (recommended); (b) start on existing machines and give no speed figure | |
| C-3 | Meaning of "every byte billed exactly once" when a server dies | (a) never twice, with a small stated amount that can go unbilled (recommended); (b) add a counter outside both servers, such as on the switch, to recover that amount | |
| C-4 | Start before 1.0 | (a) only the line generator and the two experiments before 1.0 (recommended: it keeps the ruling on release order); (b) everything now | |

## Implementation Steps

1. **Phase: Generator and experiments** - child 1, and phase 1 of children 3 and 4.
2. **Phase: First usable version** - 1,000 lines on one server, with the page Thomas asked for and what he must supply at the top.
3. **Phase: Scale** - child 2 to 10,000, then 50,000. The IPv6 spec in parallel.
4. **Phase: Cores and twin** - children 3 and 4.
5. **Phase: Billing and final check** - child 5, then AC-1 to AC-4 on the hardware of C-2.
