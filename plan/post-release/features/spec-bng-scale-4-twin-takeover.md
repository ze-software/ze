# Spec: bng-scale-4-twin-takeover

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | subscriber |
| Release reason | Session takeover between two gateways is a new capability for the post-release 50,000-line gateway. |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-bng-scale-2-capacity-and-storm.md`, `plan/post-release/features/spec-l2tp-ipv6-subscriber.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Copy live session state to a twin server that takes over without dropping a
line.** Child of `plan/post-release/features/spec-bng-scale-0-umbrella.md`.

Today VRRP moves an address to another router, but not the subscriber sessions.
Every home must log in again.

### What moves

| State | Examples | When it must reach the twin |
|-------|----------|-----------------------------|
| L2TP tunnel | IDs, peer address and ports, next send and receive numbers, unacknowledged messages | Before Ze acknowledges the message that changed it |
| L2TP or PPPoE session | IDs, MAC address, interface or VLAN, call data | Before the home sees the session as open |
| PPP | Negotiated LCP, IPCP and IPv6CP values, magic numbers, the authenticated identity | Before the home sees the protocol as open |
| Addresses | IPv4 address, IPv6 prefix, pool ownership, DHCPv6 binding | Before the address is given |
| Service | Rates, filters, VRF, routes, timeouts, later RADIUS changes | With the session, and at each change |
| Accounting | Session ID, start time, last counters, last record sent | Child 5 |
| Shared secrets | L2TP and RADIUS secrets | Configuration on both servers. Never sent in the session copy |

The rule is: **no message leaves Ze that tells the outside about a state which
the twin does not have.** When the twin is absent, Ze serves alone, says so, and
gives the twin a full copy when it returns.

### Who serves

Both servers must never answer the same line. A broken link between the twins
looks like the death of the other server, so silence alone cannot be the proof.
The design defines:

1. how a server decides to take over;
2. how the old server is stopped, or stops itself, first;
3. which path other than the copy link shows that the other server lives;
4. what occurs when both servers served for a time.

### How traffic moves

| Access | The outside must see | Method to examine |
|--------|----------------------|-------------------|
| PPPoE | The same MAC address and session ID | The VRRP virtual MAC address |
| L2TP | The same tunnel address, ports, IDs and sequence numbers | The VRRP address, or a route to it |
| Subscriber routes | The same next network | Routes advertised by the server that serves |

RFC 4951 defines a recovery of L2TP tunnels after a failure, with the help of
the other end. Ze has no summary of it. Research reads it and finds which LACs
support it. A takeover that the LAC cannot see is still the first choice.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`, `docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md` - election and virtual MAC address
- [ ] `docs/architecture/l2tp/subscriber-session-model.md` - decisions, notification order and traps
- [ ] `docs/research/osvbng-source-comparison.md`, section 7 - behavior of another gateway, and its limit with two active members
  → Constraint: clean-room rule in `ai/META-DECISIONS.md`

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc2661.md`, `standards/rfc/short/rfc2516.md`, `standards/rfc/short/rfc1661.md`, `standards/rfc/short/rfc9568.md`, `standards/rfc/short/rfc9915.md`
- [ ] RFC 4951 - a new summary, written before design

**Key insights:**
- A PPP session is state in Ze and in the kernel. The twin must create a kernel session that continues, with no new negotiation.

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-31)
- [ ] `internal/plugins/vrrp/telemetry.go` - publishes `state-change`
- [ ] `internal/component/l2tp/README.md` - owners of the tunnel, session, PPP and pool state

**Behavior to preserve:** a server with no twin configured behaves as today, at the same cost.

**Behavior to change:** with a twin configured, a takeover keeps each line.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| VRRP | `internal/plugins/vrrp` | Elects a server and moves an address | Extends: design decides whether its election is safe enough for this use |
| VRRP groups that move together | `plan/post-release/features/spec-vrrp-unicast-and-sync-group.md` | Planned | Used: the access side and the core side must move together |
| Connection tracking copy | `plan/post-release/features/spec-conntrack-sync.md` | Planned | Separate state. Both must use one authenticated link between twins |
| Fleet messages | `pkg/fleet`, `internal/component/managed` | Signed configuration between a hub and its devices | Examined for identity and transport. It carries configuration, not a fast state stream |
| Session registry | `internal/component/l2tp/subscriber` | Session state that `show` and plugins read | Extends: it does not hold all protocol state that a takeover needs |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A state change in the L2TP, PPPoE, PPP, pool or accounting owner on the serving server.

### Transformation Path
1. The owner registers what it must copy. The copy service does not know any protocol by name.
2. The service sends the change over an authenticated, encrypted link, in order.
3. The twin stores it and confirms.
4. The owner sends its answer to the home or LAC.
5. At a takeover, each owner on the twin creates its state and kernel sessions from the copy, then the address moves.

Design decides whether the twin creates the kernel sessions before a takeover.
Creation of 50,000 sessions after the failure can take longer than a home waits.

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A second kernel can continue a PPP session from copied values | PPP and L2TP data messages have little state when compression and sequence numbers are off | Refuse those options when a twin is configured, or use VPP | Phase 1, one session moved by hand | unvalidated |
| A-2 | A wait for the twin's confirmation does not slow a storm below the target | None | Confirm in groups | Child 2's storm, with a twin | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Both servers serve | The same line has traffic on both | The rules in "Who serves"; tests that cut each link alone |
| R-2 | A wrong state crashes both servers one after the other | The twin fails at the same step | The twin checks each received state and refuses a bad one by itself |
| R-3 | The two servers run different versions during an upgrade | The copy is refused | A version in the link, and a defined upgrade order |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | All lines of both servers |
| How is it reverted? | Remove the twin from the configuration; the server continues alone |
| Who else touches this path? | VRRP, address pools, RADIUS, route redistribution |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| two configured twins, and the serving one is killed | → | copy, takeover, traffic | one L2TP and one PPPoE line stay up in the lab |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | 50,000 lines, power removed from the serving server | Every line stays up with the same address and prefix, and traffic returns within the time of C-1 | Packets lost during that time |
| AC-2 | The serving server is stopped at each step of session setup, replayed with the seeded scheduler | An open line stays open; a line in setup completes or starts again; no address is given twice | A home that starts setup again |
| AC-3 | The link between the twins is cut and both servers live | One server serves, all lines stay up, and `ze doctor` on both says that the twin is not protected | None |
| AC-4 | The failed server returns | It gets a full copy while the other serves, and no line changes server until the operator or a stated rule moves it | None |
| AC-5 | The operator moves the lines on purpose, for an upgrade | The same result as AC-1 | None |
| AC-6 | A sender that does not hold the twin's key | The link refuses it, and no state changes | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestNoAnswerBeforeTwinConfirms` | The rule in the Task | |
| `TestTwinRefusesInvalidState` | R-2 | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| takeover with real clients | `test/interop-l2tp`, `test/interop-pppoe` | `pppd`, xl2tpd, kl2tpd | A client that Ze's authors did not write keeps its session | |

## Subsystems changed
- `internal/component/l2tp` - state owners register what they copy and how they restore it
- `internal/plugins/vrrp` - the signal and conditions to serve
- a new package for the copy service, which design names

## Design presentation

### What an operator writes

Configuration on each server names the twin, the address of the link, the key,
and the groups that move together. The design presents the exact syntax to
Thomas. The syntax follows the existing VRRP and L2TP configuration.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Longest loss of traffic at a takeover | (a) 3 seconds (recommended as a first target, because homes and LACs wait longer before they drop a line; research confirms this); (b) below 1 second | |
| C-2 | Work of the second server | (a) it waits (recommended first: it is simpler and shows that one server can carry all lines); (b) each server serves half and protects the other half | |
| C-3 | Serve when the twin is gone | (a) continue alone and warn (recommended); (b) refuse new lines | |

## Implementation Steps

1. **Phase: Experiment (MANDATORY FIRST)** - move one established L2TP line and one PPPoE line between two servers by hand, with real `pppd` clients. If this fails, stop and tell Thomas, because the final check depends on it.
2. **Phase: Research** - RFC 4951, waiting times of common LACs and modems, and the rules in "Who serves".
3. **Phase: Wiring and copy** - one state owner at a time, L2TP first.
4. **Phase: Takeover** - planned move first, then death.
5. **Phase: Every moment** - AC-2 with the seeded scheduler, then random power cuts at 50,000 lines.

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Link | Both ends authenticated, content encrypted, replay refused |
| Content | The copy contains no password and no shared secret |
| Input | A twin that is compromised cannot crash the other with a bad state |
