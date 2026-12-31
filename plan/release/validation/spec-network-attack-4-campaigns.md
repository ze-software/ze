# Spec: network-attack-4-campaigns

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | Finds and fixes the network-reachable crashes, freezes and starvation in shipped protocols before the first release. |
| RFC gaps | - |
| Depends | `plan/release/validation/spec-network-attack-1-exposed-surface-gate.md`, `plan/release/validation/spec-network-attack-2-lab-and-oracles.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Attack each entry point of child 1, fix what stops Ze, and keep the attack as
a test.** Child of `plan/release/validation/spec-network-attack-0-umbrella.md`.

### Order

| Wave | Targets | Reason |
|------|---------|--------|
| 1 | DHCP server, LDP, IKEv2 payloads, web login, REST and gRPC login | Named by Thomas |
| 2 | SSH, gNMI, MCP, looking glass, metrics, TLS handshakes | The other services that read before login |
| 3 | BGP before OPEN is accepted, BMP, BFD, VRRP, OSPF, IS-IS, RSVP-TE, router advertisements | Peers on the wire that are not authenticated, or can be configured without authentication |
| 4 | DNS, TFTP, NTP, DHCP client, RADIUS, TACACS+ | Servers on a LAN, and replies that a sender can forge |
| 5 | L2TP, PPPoE and PPP before authentication | Opt-in and Experimental in 1.0. The fixes are post-release work, but a crash of the whole daemon is fixed here |

### First questions for wave 1

These come from reading the source on 2026-12-31. They are questions, not
confirmed defects.

| Target | Known state | Question |
|--------|-------------|----------|
| DHCP | Two fuzz targets (`FuzzDHCPHandle`, `FuzzFindOption`); the serve task has a panic guard | Can spoofed clients take every lease, and how does a real client then get one? Does one slow step hold the single read loop? |
| LDP | No native fuzz target in the package; session and discovery tasks have panic guards | How many adjacencies and half-open TCP sessions can one host create? Does a peer that sends one byte at a time hold more than its own session? |
| IKEv2 | No native fuzz target in the `wire` package; one in `engine/cookie_test.go`; the engine has panic guards | Each payload parser needs a target. Which work before IKE_AUTH runs on the one dispatch goroutine, and what does it cost with cookies off and on? |
| Web login | `authlimit` limits refusals; the server sets header and idle timeouts, and no whole-request read timeout | Can a client that sends a body very slowly hold connections without a limit? Can logins that wait for an answer keep out a real administrator? |
| API login | `authlimit` in gRPC and gNMI; REST sets all four timeouts and caps the body | Does REST use the same login limit? What does a flood of password checks cost in CPU? |

### Rules for a fix

1. Fix the cause. A new `recover` or a longer timeout is not a fix by itself.
   A panic that unwinds past a held lock turns a crash into a freeze.
2. Every table that a stranger can fill gets a limit, and a defined behavior at
   the limit that keeps existing valid peers.
3. A limit that an operator can reach gets a doctor code and a message that
   says what to do (`ai/rules/user-facing-errors.md`).
4. Search for the same fault in every other protocol before the finding closes.
5. A fix that needs its own design gets its own spec under
   `plan/release/fixes/`. This campaign stays open until that spec closes.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/ldp/mpls-ldp.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `docs/architecture/ike/ipsec-14-responder.md` - wave 1 protocols
- [ ] `docs/architecture/security/02-authentication-and-session-management.md` - login behavior
- [ ] `plan/journal/README.md` - known problem classes; `lock-held-across-a-join` is one of them

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc2131.md`, `standards/rfc/short/rfc5036.md`, `standards/rfc/short/rfc7296.md` - wave 1
  → Constraint: a limit or an early drop must still give a valid peer the behavior the RFC requires

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-31, by search; each campaign reads its own reader in full)
- [ ] `internal/plugins/ldp/panic_guard.go` - contains panics in the session and discovery tasks
- [ ] `internal/plugins/dhcpserver/fuzz_test.go` - the two DHCP targets
- [ ] `internal/component/ike/engine/cookie.go` - challenges initiations at a configured number of half-open SAs
- [ ] `internal/core/authlimit/limiter.go`, `internal/core/authlimit/wait.go` - refusal window and bounded waiters

**Behavior to preserve:** RFC behavior toward valid peers, and the limits operators already configure.

**Behavior to change:** only what a finding proves.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Native fuzzing | `./le test fuzz run` | Runs each target for a time | Extends: one target for each parser that has none |
| Panic guards | `internal/core/taskguard` | Contains a panic in a task | Extends: a reader with no guard gets one, in addition to the fix |
| Login limit | `internal/core/authlimit` | Limits refused logins | Extends to a login surface that does not use it |
| Connection limit | `internal/core/dnsserver/connlimit.go` | Caps open DNS connections | Extends: move it to shared code if other services need the same limit |

## Risks & Assumptions

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A new limit refuses a valid busy network | Interop or scale tests go red | Derive each limit from a stated network size; show it in `ze doctor` |
| R-2 | The first findings are easy and hide deep ones | Coverage stops at the parser | Report which states of each protocol the attack reached |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le test fuzz run` | → | each new parser target | the sweep lists the target by name |
| the attack command of child 2 | → | the campaign of one protocol | one run for each protocol, named in its entry of child 1 |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Any byte sequence to a wave 1 parser | The parser returns a message or an error, and the task continues | None |
| AC-2 | A constant flood from many forged senders against one protocol | A configured valid peer completes its exchange within the bound of child 2, and CLI and BGP continue | New unknown peers can wait or be refused at the stated limit |
| AC-3 | A client that sends one byte at a time, on each TCP or TLS service | Ze closes it at a stated time, and a new valid client connects during the attack | None |
| AC-4 | The attack stops | Memory, goroutines, descriptors and tables return to the level before it, within a stated time | Entries that an RFC or a lease time keeps, with their expiry |
| AC-5 | Each finding | A test fails without the fix and passes with it; a hang also has a seed when its engine runs under child 3 | None |
| AC-6 | A finding in one protocol | Its record names every other reader that was checked for the same fault, with the result | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `FuzzLDPMessage`, `FuzzLDPDiscovery` | AC-1 for LDP | |
| `FuzzIKEPayload` for each payload type | AC-1 for IKEv2 | |
| `TestLoginSlowBodyIsClosed` for web, REST and gRPC | AC-3 | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| valid peer during attack | `test/interop*` | FRR for LDP, strongSwan for IKEv2, a DHCP client | AC-2 with a peer that Ze's authors did not write | |

## Subsystems changed
- `internal/plugins/dhcpserver` - targets and fixes
- `internal/plugins/ldp` - targets and fixes
- `internal/component/ike` - targets and fixes
- `internal/component/web` - login limits and fixes
- `internal/component/api` - login limits and fixes
- `internal/core/authlimit` - shared login limit
- Later waves add their directory when they start.

## Design presentation

### Choices for Thomas

Each new limit that an operator can see comes to Thomas with its name, default
and the network size it supports. None is known yet.

## Implementation Steps

1. **Phase: Parsers** - the missing fuzz targets for LDP and IKEv2. These need no lab and can start at once.
2. **Phase: Wave 1** - DHCP first, then LDP, IKEv2 and the logins in parallel.
3. **Phase: Waves 2 to 5** - in order.

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Disclosure | A finding lands with its fix in one commit |
| Fail closed | A limit never lets a caller skip authentication |
