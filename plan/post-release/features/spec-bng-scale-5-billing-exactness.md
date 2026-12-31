# Spec: bng-scale-5-billing-exactness

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | subscriber |
| Release reason | Accounting across a takeover belongs to the post-release twin gateway. |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-bng-scale-4-twin-takeover.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Bill every byte exactly once, also when a server dies.** Child of
`plan/post-release/features/spec-bng-scale-0-umbrella.md`.

### What can be promised

The kernel or VPP counts bytes as it forwards them. Ze reads those counters at
intervals. When a server loses power, the bytes forwarded after its last copied
reading are gone with it. No design inside the two servers can recover them
without a copy for each packet. So this spec promises:

| Promise | Strength |
|---------|----------|
| No byte is billed twice | Always |
| No byte is lost while the server lives, or in a planned move | Always |
| Bytes lost at a sudden death | At most the traffic of one copy interval for each line, and the record says that the server died |
| Bytes lost at a sudden death, with a counter outside both servers | Recovered later, if Thomas chooses C-3 (b) of the umbrella |

### The three places a byte can be counted wrongly

1. **Between servers.** The twin's counters start at zero. The record must add
   the last copied total, and must never add it twice.
2. **Between Ze and RADIUS.** A record can arrive when its answer is lost. Ze
   then sends it again, perhaps from the other server. The billing system must
   be able to see that both are the same record.
3. **Inside a session.** Counters wrap, and a session can renegotiate or change
   its interface.

### One session or two

After a takeover, the accounting can continue with the same `Acct-Session-Id`,
or close it and start a new one that refers to the first. One session is
simpler for billing and matches a line that stayed up. The design checks what
RFC 2866 and RFC 2869 permit, then what common billing systems accept.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/l2tp/bng-1-radius-attributes.md` - accounting attributes and server failover
- [ ] `docs/architecture/l2tp/subscriber-session-model.md` - counter sources and terminal counters

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc2866.md`, `standards/rfc/short/rfc2869.md` - records, retransmission, interim updates and Gigawords
  → Constraint: identify a repeated record by the means the RFC gives

**Key insights:**
- RADIUS accounting delivers a record at least once. Exactly once needs a stable identity for each record and totals that only increase.

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-31)
- [ ] `internal/component/l2tp/plugins/authradius/acct.go` - a session's records leave in order; the session ID contains a tag that is new at each start of the daemon
- [ ] `internal/component/l2tp/subscriber` - a counter capture for each session, with a terminal reading; PPPoE and L2TP each register a source

**Behavior to preserve:** Start, Interim and Stop of a server with no twin.

**Behavior to change:** accounting continues across a takeover. Records that no RADIUS server has confirmed survive the death of one server.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Counter capture | `RegisterCounterSource`, `CounterCapture` in `internal/component/l2tp/subscriber` | Reads the counters of the exact PPP unit | Extends: adds the total carried by the earlier server |
| Accounting task | `internal/component/l2tp/plugins/authradius/acct.go` | Sends Start, Interim and Stop in order | Extends: copies its progress to the twin |
| PPPoE accounting | `internal/component/l2tp/pppoe/subscriber_accounting.go`; `spec-lifecycle-invariants`, closed by `d79ea2800c` | PPPoE lines have their own counter source for RADIUS accounting | Extends in the same way as L2TP |
| Interim schedule | `plan/post-release/engineering/spec-radius-acct-timewheel.md` | Planned | The copy interval of counters is separate from the RADIUS interval |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Counters of 50,000 lines can be read and copied every few seconds | None | A longer interval, so a larger possible loss | Measure at 50,000 lines | unvalidated |
| A-2 | A provider's billing uses the last total of a session and not a sum of records | None | The format of records after a takeover changes | Read the rules of common billing systems | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Both servers send a Stop for one session | Two Stops in the RADIUS log | Only the serving server sends; the record identity shows the repeat |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| takeover of a line with traffic | → | carried total, RADIUS record | the RADIUS mock compares its records with the byte count of the home |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A line with traffic, no failure | Billed bytes equal the bytes of the generator, by the counting rule in the guide | None |
| AC-2 | A planned move | The same as AC-1 | None |
| AC-3 | 100 deaths at random moments with 50,000 lines | For every line, billed bytes are never more than carried bytes, and never less by more than one copy interval | Traffic of that interval, unless an outside counter is chosen |
| AC-4 | The RADIUS server is down during a takeover, then returns | Every Stop arrives, once or as a recognizable repeat | Repeats that the record identity shows |
| AC-5 | A line that passes 4 GiB before and after a takeover | The total is correct | None |
| AC-6 | A death | The final record or a report names the session, the time, and the longest interval that can be unbilled | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestCarriedTotalAddedOnce` | Place 1 | |
| `TestUnconfirmedRecordSurvivesTakeover` | AC-4 | |

## Subsystems changed
- `internal/component/l2tp` - counters, accounting task and the state it copies
- `docs/guide` - the promise in plain words for a provider

## Design presentation

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Copy interval for counters | (a) 5 seconds (recommended as a first target, then measured); (b) 1 second, at a higher cost | |

C-3 of the umbrella decides whether an outside counter is necessary.

## Implementation Steps

1. **Phase: Rules** - find how billing systems read the records, and define "a billed byte" in the guide.
2. **Phase: Wiring (MANDATORY FIRST in code)** - a comparison of generator and RADIUS totals with no failure.
3. **Phase: Carried totals** - planned move, then death.
4. **Phase: Unconfirmed records** - RADIUS down during a takeover.
5. **Phase: Final check** - AC-3 at 50,000 lines, with the umbrella's final check.
