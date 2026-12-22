# Spec: radius-failed-send-uses-no-retry

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | component |
| Priority | P2 |
| Subsystem | mgmt-security |
| Release reason | RADIUS login and accounting are in the first release. A send that fails for a moment can refuse a login or lose an accounting record. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

This is a skeleton. It records the defect. No design is chosen, and the template
sections that need a design are not written.

## Task

**The problem.** The RADIUS client sends a request to a server and tries again
when no answer comes. When the local send itself fails, `exchange`
(`internal/component/radius/client.go`) returns at once from inside that loop.
The tries that are left on that server are not used. `sendToServers` then asks
the next server. With one server configured, or when each send fails, the request
fails although a try a few seconds later could succeed. A login is refused or an
accounting record is lost.

It was read in the code on 2026-12-22. Nothing was run. The effect on the login
and on the record is inferred.

**The goal.** A send that fails for a moment costs the request one try, as a lost
packet does. When every try fails, the error names the send failure.

**To settle at design.** Which send errors can pass by themselves (for example no
route while a link comes up) and which cannot, so that a permanent error does not
make a login wait for the whole schedule.

No existing spec fits. `plan/release/fixes/spec-network-services-one-off-defects.md`
was narrowed to four other subsystems, and the RADIUS specs under
`plan/post-release/` add features.

## Required Reading

### Architecture Docs
- [ ] `internal/component/radius/README.md`
- [ ] `docs/architecture/aaa-tacacs.md` - "Server order while a server is silent": a server that does not answer is asked last for one minute
  → Constraint: say what a failed send does to that mark

### RFC Summaries
- [ ] `standards/rfc/short/rfc2865.md` - retransmission of an Access-Request
- [ ] `standards/rfc/short/rfc2866.md` - a retransmitted Accounting-Request that carries Acct-Delay-Time needs a new Identifier

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/radius/client.go` - `exchange` sends and waits once for each try; `sendToServers` walks the servers

**Behavior to preserve:**
- An Access-Request is sent again byte for byte. An Accounting-Request that carries Acct-Delay-Time gets a new value and a new Identifier.
- A request whose context has ended is not sent again.

**Behavior to change:**
- What a failed local send costs the request.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A login (`internal/component/radius/authenticator.go`), or an accounting record of a subscriber session.

### Transformation Path
1. `sendToServers` chooses the server order.
2. `exchange` encodes the request, sends it, and waits for the answer.
3. A failed send leaves `exchange` at once (the defect).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Client ↔ RADIUS server | UDP | No |

### Integration Points
- `exchange` - the one place a request is sent

## Wiring Test (MANDATORY -- NOT deferrable)

Planned. No test exists.

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| (fill at design) a login with one RADIUS server whose route is absent for the first send | → | `exchange` | (fill at design) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | One server is configured. The first send of an Access-Request fails locally, and a later one works | The request is sent again within the configured tries, and the login gets the server's answer. The test is red without the repair |
| AC-2 | The same, for an Accounting-Request | The server receives the record once, with an Acct-Delay-Time that counts the wait |
| AC-3 | Each send to each configured server fails | The request ends within the configured schedule, and its error names the server and the send failure |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| (fill at design) | `internal/component/radius/*_test.go` | AC-1 to AC-3, with a socket whose send fails a set number of times | |

## Subsystems changed
- `internal/component/radius/` - the send and retry of one request

## Implementation Steps
1. Write the red test for AC-1.
2. Design and make the change, then prove AC-1 to AC-3.

## Checklist
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] `./le test unit pkg path internal/component/radius` passes

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `transient-failure-treated-as-fatal` | 2026-12-22 | RADIUS client `exchange` returns on the first failed send |
