# Spec: bng-scale-2-capacity-and-storm

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | subscriber |
| Release reason | Scale of an opt-in, Experimental capability. No first-release claim depends on it. |
| RFC gaps | - |
| Depends | `plan/post-release/engineering/spec-bng-scale-1-line-generator.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Hold 50,000 lines on one server, and bring all of them back after a mass
reconnect. Fix whatever breaks on the way.** Child of
`plan/post-release/features/spec-bng-scale-0-umbrella.md`.

Work in steps of 1,000, 10,000 and 50,000 lines. At each step, measure first,
fix the first limit, and measure again. Do not fix a limit that no measurement
has shown.

### Limits that reading the source suggests

These are places to measure, not confirmed limits.

| Place | Seen on 2026-12-31 | Why it can matter |
|-------|--------------------|-------------------|
| Session limits | `max-sessions` defaults to 8192 for each tunnel (1024 until 2026-12-31); the protocol permits 65,535 | One tunnel with 50,000 lines needs a changed setting |
| PPPoE discovery limit | `NewPADILimiter` permits 100 requests a second by default: for each line when the access network adds a line tag, and for the whole interface when it does not | With no line tag, 50,000 homes on one interface need more than 8 minutes only to be heard |
| Goroutines | PPP starts a goroutine for each session and more for its readers; RADIUS accounting starts one for each session | Several hundred thousand goroutines at 50,000 lines |
| RADIUS identifiers | `Client.NextID` cycles through 256 values for all servers and sockets | A storm needs thousands of requests in flight. Identifiers must not repeat among pending requests on one socket |
| L2TP receive | 64 receive slots and one reactor goroutine | A storm in one tunnel sends every control message there |
| Interim accounting | One ticker for each session, started when the line comes up | After a storm, all lines report at the same time (`spec-radius-acct-timewheel.md`) |
| Kernel interfaces | One `pppN` interface, address, route and shaper for each line | The time for each netlink operation, and every listener that receives each event |
| Route redistribution | One route for each line | 50,000 withdrawals and announcements during a storm |
| Interface tools | `show`, web pages, metrics with a label for each line | Output and memory grow with the number of lines |

### Measured on 2026-12-31

BNG Blaster and Ze shared one busy 32-CPU server, one run each, control plane
only. The times show a trend and are not a performance figure.

| 1,000 lines | L2TP before the fixes | L2TP after | PPPoE |
|-------------|-----------------------|------------|-------|
| All up, first time | 41 s | 11 s | 13 s |
| All up after a power cut | 41 s | 13 s | 14 s |
| Failed attempts, first connect | 228 | 0 | 0 |
| All down | 33 to 41 s | 38 to 39 s | 3 s |
| Power cut noticed, lines removed | 22 s | 19 s | 40 s |

The fixes: the L2TP reactor no longer waits for the kernel worker or the PPP
driver, the control send queue limit follows the session count, and Ze hands the
first LCP frame to PPP when it arrives before the kernel session.

Limits still open:

- Threads: closed on 2026-12-31. Each line used two OS threads, and Go ends a
  process at 10,000. The readers now wait in Go's poller. 6,000 lines, L2TP or
  PPPoE, used at most 111 threads through a mass disconnect and a power cut.
- Interface removal. In a mass disconnect of 8,000 L2TP lines, Ze removed about
  260 to 375 interfaces a second on a busy server. One 8,192-line run left 1,597
  interfaces one minute after the disconnect; a later one passed. Two changes to
  Ze were measured with 8,000 lines and gave no gain: no final counter read, and
  no address removal before the interface goes. Lines wait at the counter lock,
  but with no counter read they wait in the kernel instead.
  A test program that only closed PPP units, 64 at a time, removed 400 to 900 a
  second. The same program put each interface in a group and deleted 256 with
  one `RTM_DELLINK`: 1,400 to 1,800 a second, the group change included. This was
  not measured in Ze, where each line also needs a disconnect.
  Ze does not delete by group, because a group number can also select an
  interface that Ze does not own. Since 2026-12-31 Ze's kernel has a request that
  takes many original files and removes only their interfaces
  (`docs/architecture/appliance/kernel-profiles.md`, "Removing many PPP
  interfaces together"). In a VM with that kernel, one run each, the last 7,500
  of 8,000 lines went in 16.5 s with the request and in 33.7 s without it. The
  same request alone removed about 3,000 a second, so the other steps of each
  line are the next limit: the channel disconnect and the address removal.
- The BNG Blaster lab needs about 64,000 open files for 8,000 lines. A Docker
  daemon that allows 4,096 stops it at about 500 lines.
- Each line uses eight open files, so 50,000 lines need about 400,000.
- Both access types connect about 80 to 95 lines a second. The L2TP worker spends about
  10 ms in the kernel for each line, one line at a time.
- The L2TP disconnect time follows BNG Blaster, which sends one window of 16
  messages and then waits for its one-second timer. It is not a Ze figure.

### The reconnect storm

All homes disappear and return together, for example after a power cut or the
restart of a LAC. Ze must:

1. admit lines at the rate that it and the RADIUS server can finish, and not
   start work that will expire before it completes;
2. keep every line that already works;
3. clean up old sessions of a home without a wait for a long timeout;
4. never give one address to two lines;
5. show the operator that a storm is in progress, how many lines are back, and
   what limits the speed.

Homes that get no answer try again, so a gateway that accepts too much can stay
overloaded. The design states how Ze avoids that.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/l2tp/subscriber-session-model.md` - order of notifications, pool ownership, and known traps
- [ ] `docs/architecture/l2tp/bng-5-pppoe.md` - discovery, AC-Cookie and session limits
- [ ] `docs/guide/radius.md` - what operators configure today

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc2865.md`, `standards/rfc/short/rfc2866.md` - identifiers, retransmission and source ports
- [ ] `standards/rfc/short/rfc2661.md` - reliable control delivery and its window

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-31, the parts that the table above names)
- [ ] `internal/component/l2tp/config.go`, `internal/component/l2tp/listener.go`, `internal/component/l2tp/session.go`
- [ ] `internal/component/l2tp/ppp/manager.go`, `internal/component/l2tp/ppp/session_run.go`
- [ ] `internal/component/l2tp/plugins/authradius/acct.go`
- [ ] `internal/component/radius/client.go`

**Behavior to preserve:** RADIUS server failover, address pool rules and all configured limits.

**Behavior to change:** the limits that measurement shows, and storm admission.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| PADI rate limit | `internal/component/l2tp/pppoe` | Limits PPPoE discovery floods | Extends to storm admission |
| Session admission limits | `sessionSlotsFull`, `tunnelSlotsFullLocked` in `internal/component/l2tp` | Refuse above a configured count | Extends: admission also looks at work in progress |
| RADIUS client | `internal/component/radius/client.go` | One socket for each VRF and source address | Extends: more sockets when identifiers run out |
| Accounting time wheel | `plan/post-release/engineering/spec-radius-acct-timewheel.md` | Planned | Owned there. This spec supplies the measurement it waits for |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The Linux kernel holds 50,000 PPP interfaces with acceptable setup time | None yet | Move the lines to VPP | The 10,000-line step, then 50,000 | unvalidated |
| A-2 | The provider's RADIUS server can answer a storm | None yet | Ze queues lines, and the time in AC-3 depends on the server | Measure with the mock, and state the rate it needs | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A fix for 50,000 lines slows a small installation | The existing labs become slower | Measure 1 and 100 lines at each step also |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| generator storm against a configured Ze | → | admission, RADIUS, PPP, pool | a storm of 1,000 lines in the lab |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | 50,000 lines, mixed L2TP and PPPoE, idle except for echo and accounting, for 24 hours | All stay up, and memory and goroutines are constant after the first hour | None |
| AC-2 | One L2TP tunnel with 50,000 sessions | All sessions come up | None |
| AC-3 | All 50,000 lines disconnect and reconnect at once | All are back within the time of C-1, each with a unique address | None |
| AC-4 | A storm of 25,000 lines while 25,000 others carry traffic | The 25,000 others stay up and keep their rate | None |
| AC-5 | A storm with a RADIUS server that answers slowly | Ze continues to admit lines at the speed of the server, and `show` and `ze doctor` name the server as the limit | Lines still in the queue |
| AC-6 | 50,000 lines up | `show subscriber`, the web page and a metrics request answer within a stated time | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRadiusNoDuplicatePendingIdentifier` | More than 256 requests in flight | |
| `TestStormAdmissionKeepsEstablishedLines` | AC-4 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| storm of 1,000 lines | the L2TP and PPPoE labs | Every home is online again | |

## Subsystems changed
- `internal/component/l2tp` - admission, sessions, PPP, accounting and `show`
- `internal/component/radius` - identifiers and sockets
- Measurement can add an owner for interface or route programming.

## Design presentation

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Longest time for 50,000 lines to come back | (a) 5 minutes, about 170 lines a second (recommended as a first target); (b) another time that Thomas sets | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** - the storm scenario at 1,000 lines, with a profile of Ze.
2. **Phase: 10,000 lines** - measure, fix the first limit, repeat.
3. **Phase: 50,000 lines** - the same, on the hardware of the umbrella.
4. **Phase: Storm** - admission and the operator view.
