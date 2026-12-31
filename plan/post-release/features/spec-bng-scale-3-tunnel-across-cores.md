# Spec: bng-scale-3-tunnel-across-cores

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | subscriber |
| Release reason | Forwarding speed of an opt-in, Experimental capability, for the post-release 50,000-line gateway. |
| RFC gaps | - |
| Depends | `plan/post-release/engineering/spec-bng-scale-1-line-generator.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Spread the traffic of one L2TP tunnel over all processor cores.** Child of
`plan/post-release/features/spec-bng-scale-0-umbrella.md`.

A wholesale network can deliver all lines in one tunnel. Every packet of a
tunnel has the same two IP addresses and the same two UDP ports. A network card
chooses a receive queue from those fields, so it sends the whole tunnel to one
queue and one core. That core then limits all 50,000 lines.

The session ID inside the L2TP header differs for each line. The goal is to
choose the core from the tunnel ID and session ID. All packets of one line stay
on one core, so their order does not change.

### Options to measure

| # | Option | Good | Bad |
|---|--------|------|-----|
| 1 | XDP program that reads the session ID and passes the packet to another core, then the kernel L2TP and PPP path | Keeps the present kernel data plane. Ze already builds and loads eBPF programs in Go, at the TCX hook; the XDP hook is new to Ze | One core still receives every packet first, so that core sets a limit |
| 2 | A card that can hash on the session ID in hardware | No software step | Depends on the card. The goal is an ordinary server |
| 3 | L2TP and PPP in VPP, with the packet handed to the worker of its session | The highest expected speed; PPPoE in VPP is already in progress | Ze's VPP needs an L2TPv2 and PPP path that must be found or written |
| 4 | More than one tunnel from the LAC | No code | The other network controls it, so Ze cannot require it. A guide can recommend it |

Phase 1 measures option 1 before any design. The traffic of C-1 in the umbrella
decides whether option 1 is enough.

The direction toward the homes needs the same check: routing, shaping for each
line, and the L2TP header can also collect on one core or one lock.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/traffic/traffic-usage.md` - how Ze builds and loads an eBPF program in Go
- [ ] `plan/proposals/spec-l2tp-12-xdp-policing.md` - XDP that already needs to parse the L2TP session
- [ ] `docs/architecture/vpp-host-tuning.md` - VPP workers and queues
- [ ] the L2TP and PPP code of the kernel that Ze ships
  → Constraint: find each lock that all sessions of a tunnel share, before a choice

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc2661.md` - data message header, optional fields and sequence numbers

**Key insights:**
- Length, sequence and offset fields are optional in the L2TP header, but the tunnel ID and session ID always come before the optional sequence and offset fields. The length field moves them by two octets.
- Control messages must continue to reach Ze's own reader.

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-31)
- [ ] `internal/component/l2tp/listener.go` - each tunnel has a connected UDP socket; Ze reads its control messages there
- [ ] `internal/component/l2tp/kernel_linux.go`, `internal/component/l2tp/genl_linux.go` - the kernel carries session data

**Behavior to preserve:** packet order in each line; rate limits; accounting counters; setups with many tunnels.

**Behavior to change:** the core that handles a packet.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| eBPF in Go | `internal/plugins/trafficusage` | Builds, loads and attaches programs at the TCX hook, and reads their counters | Extends: same build and load method, new program at the XDP hook |
| Kernel L2TP data plane | `internal/component/l2tp/kernel_linux.go` | Creates tunnels and sessions | Kept by option 1 |
| VPP data plane registry | `internal/component/l2tp/pppoe/dataplane` | Kernel or VPP for PPPoE | Extends to L2TP in option 3 |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The receive queue, and not a shared lock, is the first limit | Reasoning from the packet headers | Remove the lock first, or use option 3 | A profile of one tunnel under load, in phase 1 | unvalidated |
| A-2 | One core can receive and pass on the packets of C-1 | None | Option 2 or 3 | The same measurement | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Packets of one line change order | Sequence errors in the generator | Choose the core from the session only; AC-2 |
| R-2 | Fragmented tunnel packets have no session ID after the first fragment | Lost or slow large packets | Keep all fragments on one path; set an MTU that prevents them |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| one configured tunnel with many sessions | → | session to core distribution | traffic from the generator, with the load of each core recorded |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | One tunnel, 50,000 lines, the traffic of C-1, both directions | The traffic passes with loss below the limit of design, and no core is full while another is idle | A core reserved for reception in option 1 |
| AC-2 | The same run | Every line receives its packets in order | None |
| AC-3 | One line that sends far above its rate | Its own rate limit applies, and the other lines keep theirs | None |
| AC-4 | A card or kernel that cannot do this | Ze runs as today, and `ze doctor` says why the tunnel uses one core and what to change | None |
| AC-5 | The byte counters of each line | They equal the count of the generator | None |

## Subsystems changed
- `internal/component/l2tp` - the distribution, its configuration and its doctor check
- the VPP data plane, only if option 3 is chosen

## Design presentation

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Kernel or VPP for L2TP lines | Presented with the figures of phase 1 | |

## Implementation Steps

1. **Phase: Measurement (MANDATORY FIRST)** - one tunnel under load on real hardware: which core, which queue, which lock. Then a trial of option 1.
2. **Phase: Design** - choose an option with Thomas.
3. **Phase: Wiring and distribution** - both directions.
4. **Phase: Operator view** - the doctor check and the guide.
