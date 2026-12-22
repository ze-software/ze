# Spec: bgp-automatic-retry-limits

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Three SHOULD-level rules about when a BGP speaker dials a peer again are absent. No feature Ze advertises fails without them, so the work follows the first release. |
| RFC gaps | RFC4486-4-8, RFC5492-3-5, RFC5492-3-6 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

After a BGP session ends on an error, Ze dials the peer again with a growing
delay, for ever, and offers the same capabilities each time. Three RFC sentences
ask for something else in a case Ze can meet. All three are decided in the same
reconnect loop, so one spec owns them.

| Requirement | RFC sentence | What Ze does today |
|-------------|--------------|--------------------|
| `RFC4486-4-8` (SHOULD) | RFC 4486 Section 4: "An implementation SHOULD impose an upper bound on the number of consecutive automatic retries. Once this bound is reached, the implementation would stop re-trying any BGP connections until some administrative intervention, i.e., set the AllowAutomaticStart attribute [BGP-4] to FALSE." | `Peer.run` counts its attempts for the debug log only. The delay doubles up to its maximum, and no count is compared with a bound |
| `RFC5492-3-5` (SHOULD) | RFC 5492 Section 3, after a NOTIFICATION with subcode Unsupported Optional Parameter answers an OPEN that carried capabilities: "In this case, the speaker SHOULD attempt to re-establish a BGP connection with the peer without sending to the peer the Capabilities Optional Parameter." | `notificationEvent` singles out only Unsupported Version Number, so this subcode is an ordinary NOTIFICATION. `Peer.run` dials again and `buildOpenMessage` sends the capabilities again, so a peer that refuses the parameter never establishes |
| `RFC5492-3-6` (SHOULD NOT) | RFC 5492 Section 3, on a speaker that ends the peering because of an unsupported capability: "If terminated, such peering SHOULD NOT be re-established automatically." | `Session.validateCapabilityModes` and `validateAddPathFamilyModes` send Unsupported Capability and end the session. `Peer.run` treats that end as any other error and dials again. Reached only when the operator requires or refuses a capability |

The producers were read on 2026-12-22. Nothing was run.

The goal is that Ze meets the three sentences. The design is not started:
`## Questions for the design` lists what it has to settle.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide contracts
- [ ] `internal/component/bgp/README.md` - BGP reading list
- [ ] `docs/architecture/behavior/peer-lifecycle.md` - the reconnect loop, its backoff and the holds that already park a peer
  → Constraint: an inbound connection that arrives during the backoff resets the delay and is served at once, so a limit on outbound retries alone does not describe the whole loop
- [ ] `docs/architecture/core-design.md` - `## Design decisions`, the row of 2026-12-01 on a commit that retries neighbours
  → Decision: an accepted commit retries every neighbour whose effective definition requires re-establishment
- [ ] `docs/architecture/bgp/filter-irr.md` - `## Design decisions`, the first row of 2026-12-22
  → Decision: a peer that waits for its IRR list does not start until the list is stored, and the wait must not make the peer stop or damp its retries

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4486.md` - `[RFC4486-4-8]`, and `[RFC4486-4-9]` on damping after a Cease
  → Constraint: once the bound is reached, retries stop until an administrative intervention
- [ ] `standards/rfc/short/rfc5492.md` - `[RFC5492-3-5]` and `[RFC5492-3-6]`
  → Constraint: the fallback without capabilities applies only when the refused OPEN carried the Capabilities Optional Parameter
- [ ] `standards/rfc/short/rfc4271.md` - the FSM events and session attributes for automatic start

**Key insights:**
- The three rules meet in `Peer.run`, which has no arm for any of the three cases: each ends in the ordinary backoff.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/reactor/peer_run.go` - `Peer.run` waits a jittered delay after an error, doubles it up to the maximum and loops. A local teardown reconnects at once. The loop ends when the peer stops
- [ ] `internal/component/bgp/reactor/session_handlers.go` - `notificationEvent` and `Session.handleNotification`; the latter returns `ErrNotificationRecv` whatever the subcode
- [ ] `internal/component/bgp/reactor/session_negotiate.go` - `buildOpenMessage` adds the Capabilities parameter whenever it has a capability to send, and takes no input that says the peer refused it
- [ ] `internal/component/bgp/reactor/session_validation.go` - `Session.validateCapabilityModes` and `validateAddPathFamilyModes`

**Behavior to preserve:**
- The backoff and its jitter below any bound
- The administrative hold and the prefix-limit hold

**Behavior to change:**
- The three cases in `## Task`, once designed

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Reconnect backoff | `internal/component/bgp/reactor/peer_run.go`, `Peer.run` | Spaces the retries, without limiting their number | To be decided by the design |
| Administrative hold | `Peer.holdAdminDown`, called by `Peer.run` | Parks a peer the operator disabled until the operator enables it | To be decided by the design |
| Prefix-limit hold | `internal/component/bgp/reactor/peer_run.go`, `Peer.holdDownAfterPrefixTeardown` | Parks a peer that exceeded its limit when the family asks for no reconnect, and refuses its inbound connections | To be decided by the design |
| AS migration fallback | `Session.noteASMigrationRejection`, called by `Session.handleNotification`, and the `asMigrationFallback` input of `buildOpenMessage` | Lets a peer's rejection change the AS number of a later OPEN | To be decided by the design |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

This is today's flow. The design says what changes in it.

### Entry Point
- A received NOTIFICATION message, or a peer's OPEN that fails a capability the operator requires or refuses

### Transformation Path
1. `Session.handleNotification`, `Session.validateCapabilityModes` or `validateAddPathFamilyModes` ends the session with an error
2. `Peer.run` receives the error, waits the backoff and starts a new session
3. `buildOpenMessage` builds the next OPEN from the peer's settings and the plugins' capabilities

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Peer ↔ Ze | NOTIFICATION and OPEN messages on the BGP session | No |

### Integration Points
- `Peer.run` - decides whether and when to dial again
- `buildOpenMessage` - the single producer of Ze's OPEN

## Questions for the design

Each is open. Where the RFC gives no answer, read what FRR and BIRD do.

1. What the bound of `RFC4486-4-8` is, whether it is configurable, and what
   ends a run of consecutive retries.
2. Which failures count towards the bound. The sentence closes a section on
   Cease, and a peer that is merely unreachable also fails every attempt.
3. What happens to an inbound connection from a peer whose automatic retries
   have stopped.
4. How long Ze remembers that a peer refused the Capabilities parameter, and
   what it does with a configured family or a required capability that cannot be
   negotiated without it. The review of the RFC 5492 summary recorded that FRR
   10.5.3 clears a per-peer flag in `bgpd/bgp_packet.c`; read it before
   designing.
5. Which administrative actions start a stopped peer again, and how the
   operator sees that it is stopped and why.

## Acceptance Criteria

These state what the RFC sentences require. The design completes them.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A peer's consecutive automatic retries reach the bound (`RFC4486-4-8`) | The peer stays configured and visible as stopped with its cause, and Ze dials it again only after an administrative intervention | Retries below the bound continue with today's backoff |
| AC-2 | A peer answers an OPEN that carried capabilities with Unsupported Optional Parameter (`RFC5492-3-5`) | Ze's next OPEN to that peer carries no Capabilities Optional Parameter, and the session establishes with a peer that accepts it | A peer that refuses for another reason keeps today's OPEN |
| AC-3 | Ze ends a session because of a required or refused capability (`RFC5492-3-6`) | The peer stays configured and visible as stopped with its cause, and Ze dials it again only after an administrative intervention | Sessions that end for any other cause keep their own retry rule |

## Wiring Test (MANDATORY -- NOT deferrable)

The test names are proposals, one per AC. The design confirms them.

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A peer that refuses every connection attempt | → | `Peer.run` | `bgp-automatic-retry-bound` |
| A NOTIFICATION with Unsupported Optional Parameter | → | `Session.handleNotification`, `Peer.run`, `buildOpenMessage` | `bgp-open-without-capabilities` |
| An OPEN that lacks a required capability | → | `Session.validateCapabilityModes`, `Peer.run` | `bgp-required-capability-no-redial` |

## Subsystems changed

- `internal/component/bgp/reactor` - the reconnect loop and the OPEN it sends

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestAutomaticRetryBound` | AC-1 | |
| `TestOpenWithoutCapabilitiesAfterRefusal` | AC-2 | |
| `TestCapabilityTerminationIsNotRedialed` | AC-3 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `bgp-automatic-retry-bound` | `test/plugin/` | A peer that never accepts is shown stopped with its cause | |
| `bgp-open-without-capabilities` | `test/plugin/` | A peer that refuses the Capabilities parameter establishes | |
| `bgp-required-capability-no-redial` | `test/plugin/` | A peer without the required capability is shown stopped with its cause | |

### Interop Tests (Scope: protocol)
AC-2 changes what Ze sends, so it owes an interop scenario
(`ai/rules/interop-and-goal-validation.md`). The design picks a peer daemon that
answers the Capabilities parameter with Unsupported Optional Parameter.

## Implementation Steps

1. **Phase: Design** -- answer the questions above, then write the phases, wiring first

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1 to AC-3 demonstrated
- [ ] `./le test unit pkg path internal/component/bgp/reactor/` and `./le test functional plugin` pass for what changed

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `rfc-extension-not-implemented.md` | 2026-12-22 | BGP `Peer.run`: no bound on consecutive automatic retries (RFC4486-4-8) |
| `rfc-extension-not-implemented.md` | 2026-12-22 | BGP reconnect after a capability refusal (RFC5492-3-5, RFC5492-3-6) |
