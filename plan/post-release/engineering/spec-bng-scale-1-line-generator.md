# Spec: bng-scale-1-line-generator

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P3 |
| Subsystem | subscriber |
| Release reason | Test tooling for the post-release 50,000-line gateway. No shipped behavior depends on it. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Drive Ze with 50,000 simulated homes from BNG Blaster, and check what the
homes get.** Child of
`plan/post-release/features/spec-bng-scale-0-umbrella.md`.

Thomas, 2026-12-31: use BNG Blaster, because there is no point in new code when
something exists. So Ze writes no session generator. This spec adds only the
lab scenario, its configuration, and the checks that BNG Blaster does not do.

### First step: the control plane on one machine

Thomas, 2026-12-31: the control plane matters most, because Ze's own code is
there. The data plane is the kernel or VPP. So the first scenarios pass no
traffic. They run Ze and BNG Blaster on one machine, and check that sessions
connect, disconnect and leave nothing behind.

| Scenario | Command |
|----------|---------|
| `pppoe-many-lines-bngblaster` | `./le test deployment docker-pppoe-accel` |
| `l2tp-many-lines-bngblaster` | `./le test deployment docker-l2tp-ppp` |

The code is in `internal/le/interoplab/bngblaster`. The lab guides
`docs/labs/pppoe-interop.md` and `docs/labs/l2tp-interop.md` give the steps.
Traffic, IPv6, RADIUS accounting and separate machines are still to do.

### What BNG Blaster supplies

Read on 2026-12-31 from https://github.com/rtbrick/bngblaster (`docsrc/sources`
on `main`, and the release notes). Version 1.3.0 is dated 2026-12-09. Nothing
here has been run against Ze.

| Need | BNG Blaster | Source |
|------|-------------|--------|
| PPPoE homes | Yes: PPPoE, LCP, PAP and CHAP, IPCP, IPv6CP, DHCPv6 | `access/pppoe.rst` |
| L2TP homes toward an LNS | Yes, "LAC Mode": access type `pppol2tp` with `l2tp-client` entries | `access/l2tp.rst` |
| 50,000 lines in one tunnel | Permitted: it opens another tunnel only when all 65535 session IDs are used | `access/l2tp.rst` |
| Proxy LCP and proxy authentication | Yes, since 1.3.0 | release notes |
| Mass reconnect | `session-start`, `session-stop` and `session-restart`, for one session or a group; `start-rate` (default 400 a second, maximum 65535) and `max-outstanding` | `api/sessions.rst`, `configuration/sessions.rst` |
| Setup rate | Setup time, and minimum, average and maximum rate, in a JSON report | `reports.rst` |
| Traffic, loss and order | Streams with a sequence number for each flow, for IPv4, IPv6 and delegated prefixes | `streams.rst`, `access/traffic.rst` |
| Random failures of homes | "Monkey" mode, for PPPoE and IPoE only, **not** `pppol2tp` | `access/monkey.rst` |
| Speed | The documentation reports tests at 8 million packets a second; more with AF_XDP, or with DPDK, which it calls experimental | `performance.rst` |

Its license is the BSD 3-Clause License. The two conditions apply to
redistribution: "Redistributions of source code must retain the above copyright
notice" and "Redistributions in binary form must reproduce the above copyright
notice". Ze runs it as a separate program and redistributes nothing. A Ze image
that contains it and is published must carry the notice.

### What Ze must add

| Gap | Work |
|-----|------|
| No RADIUS server found in its documentation | Extend Ze's RADIUS mock to 50,000 users, and keep every accounting record |
| No check for one address given to two homes found in its documentation | Compare the addresses in the session report |
| L2TP homes that vanish without a message | Stop the BNG Blaster process, or cut its link. Its session commands can be graceful |
| Billed bytes for each line (child 5) | Compare its session statistics with the RADIUS records. Phase 1 confirms which byte counters it reports for each session |

## Required Reading

### Architecture Docs
- [ ] `docs/labs/l2tp-interop.md` - "Many sessions in each tunnel"
- [ ] `docs/architecture/testing/interop.md` - lab declaration and cleanup
- [ ] `ai/META-DECISIONS-SITUATIONAL.md`, "Third-party dependencies and licensing" and "Test systems and labs"
- [ ] BNG Blaster documentation, the pages named above, at the version the lab pins

**Key insights:**
- BNG Blaster counts a session as established only when every configured protocol is up. A test with IPv4 only must turn IPv6 off.
- It starts DHCPv6 only after a router advertisement with the M or O flag. Check what Ze sends when the IPv6 spec lands.
- Each `l2tp-client` entry needs its own source address.

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-31)
- [ ] `internal/test/cli/cmd_l2tp_scale.go` - `le test scale l2tp`: a control-plane test with a mock RADIUS server, 10 tunnels of 200 sessions by default. It imports Ze's own L2TP and RADIUS packages, so a codec fault can be on both sides
- [ ] `internal/le/interoplab/l2tp/register_scale.go`, `internal/le/interoplab/l2tp/scale_plan.go` - three kl2tpd containers, sixteen real `pppd` sessions in each tunnel
- [ ] `internal/test/peer/inject.go` - Ze's BGP injector replaced an earlier BNG Blaster pipeline. That was for BGP updates only

**Behavior to preserve:** both tests above. Real `pppd` clients stay the interoperability evidence.

**Behavior to change:** none in the product.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| L2TP control-plane scale test | `CmdL2tpScale` in `internal/test/cli/cmd_l2tp_scale.go` | Fast check with no PPP traffic | Kept for quick local checks. It is not evidence for the 50,000 lines |
| L2TP scale scenario | `internal/le/interoplab/l2tp` | 48 real sessions | Extends: a new scenario beside it, with BNG Blaster as the peer |
| PPPoE lab | `internal/le/interoplab/pppoe` | Real PPPoE clients | Extends in the same way |
| RADIUS mock | `internal/le/interoplab/l2tp/radiusmock` | An independent RADIUS peer | Extends: many users and a full record |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | LAC mode works against Ze | Its own tests cover accel-ppp and xl2tpd | Report the fault to RtBrick, or fix Ze if Ze is wrong | Phase 1 | unvalidated |
| A-2 | One load machine runs 50,000 lines and the traffic of C-1 in the umbrella | Its published packet rates; no 50,000-line figure was found | More instances, or AF_XDP | Phase 3 | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The generator is the limit, and Ze gets the blame | Ze's CPU is idle while lines fail | Record the generator's CPU and its dropped packets in each result; refuse a result above a set load |
| R-2 | LAC mode is new, so it can have faults | A failure that `pppd` does not show | Repeat a failure with a real client before a change to Ze |
| R-3 | The published packages and image are for amd64 only | It does not run on the Mac | Run it on the Linux machines |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le` lab command with a number of lines and an access type | → | BNG Blaster, Ze, RADIUS mock, combined report | a run of 100 lines of each type |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | 100 PPPoE lines, then 100 L2TP lines, against Ze | Every line gets an address and passes verified traffic | None |
| AC-2 | 50,000 lines of each type, with one L2TP tunnel in the L2TP run | The report gives the result of each line and shows the generator below its load limit | More than one instance, if A-2 is wrong |
| AC-3 | "Stop all, then start all" | The report gives the time until every line is back, and the setup rate | None |
| AC-4 | A RADIUS mock set to give one address to two homes | The check names both homes and the address | None |
| AC-5 | The lab's BNG Blaster | One pinned version, recorded in each result with its license notice | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestLineReportNamesDuplicateAddress` | AC-4 | |
| `TestLineReportRefusesOverloadedGenerator` | R-1 | |

## Subsystems changed
- `internal/le/interoplab` - the scenarios, the combined report, and the RADIUS mock
- `docs/labs` - how to run it

## Design presentation

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A new generator in Ze | BNG Blaster exists, and its code is independent of Ze |
| `le test scale l2tp` made larger | It shares code with Ze, and has no PPPoE and no traffic |
| One `pppd` for each home | One process and one interface for each home does not reach 50,000 on a load machine |

### Choices for Thomas

None beyond C-1 and C-2 of the umbrella.

## Implementation Steps

1. **Phase: Trial (MANDATORY FIRST)** - 10 lines of each type against Ze, by hand. Record what works, and the counters of each session.
2. **Phase: Wiring** - the lab command, AC-1, and the RADIUS mock.
3. **Phase: Scale** - 1,000, 10,000 and 50,000 lines, with the load of the generator.
4. **Phase: Storms and checks** - AC-3 and AC-4.
