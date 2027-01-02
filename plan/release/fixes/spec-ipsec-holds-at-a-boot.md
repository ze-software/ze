# Spec: ipsec-holds-at-a-boot

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P0 |
| Subsystem | ipsec |
| Release reason | A Linux router that boots sends the traffic of its tunnels in the clear until IPsec has applied |
| RFC gaps | - |
| Depends | `spec-ipsec-tunnel-traffic-never-in-clear` (the part before a later `bypass`, and the refusal of an unnamed tunnel) |
| Split from | `spec-ipsec-tunnel-traffic-never-in-clear` |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**The defect.** A Linux machine boots, and its kernel forwards as soon as `sysctl.conf` says so. `ze.service` starts after `network-online.target`. Until IPsec has applied, nothing in the kernel names the traffic of a tunnel, so it leaves in the clear. It was read in the code and not run. `docs/architecture/ike/ipsec-7-ikev2-engine.md` has the row "The machine starts, before the rules are in force". The links of VPP have their own spec, `spec-ipsec-links-wait-for-the-spd`.

**Goal:** the traffic of each tunnel is dropped from the first link that is up until the tunnel carries it. A person still reaches a router whose IPsec does not start.

**How, as worked out before the split.** It is a proposal, and the design checks it again. One function answers from the configuration which rules stand in the kernel before the engine runs:

| Entry | Why |
|-------|-----|
| The holds | They drop |
| Each `bypass` that the operator ranked before a tunnel and that overlaps a hold, each part before it with what passes before the part, and each `discard` that ranks before it and overlaps it | A person reaches the router when IPsec does not start, and no `bypass` passes more than it does while Ze runs |
| For an unnamed tunnel that the commit accepted: one entry for each family that drops all that is forwarded, at the rank of the final entry | Ze cannot tell its packets from others. The router itself stays in reach |

Two callers put them in, in the order of their ranks:

1. A unit that systemd runs before the network is configured: `ze ipsec hold load`, as the user `ze` with `CAP_NET_ADMIN` alone.
2. A step of `ze start` before any plugin starts, for the appliance and for a Ze that a person starts. IPsec registers it with its kernel modules, so no start code names IPsec.

When `vpn ipsec` is not there, has `backend vpp` or cannot be read, both change nothing. The same holds when the kernel has a rule of Ze's IPsec already, or when an engine has the sign.

**What is built since that proposal, and what the design has to answer:**

1. The engine takes rules in Ze's index range for those of an earlier Ze. At a boot these are the rules of the boot itself. Is that right in each case: a first commit that is refused, the forwarding default that an end gives back, and the doctor check `ipsec-old-kernel-rules`, which reports rules that no engine uses?
2. Who takes the entry of an unnamed tunnel out? Beside an engine it would stop the check of ICMP errors. The final entry of the engine has the same rank, and can have the same selector.
3. `ze ipsec hold remove` exists, and the removal of the package runs it. `ze uninstall all` and `ze uninstall systemd` do not, because they reach IPsec only through a registration that does not exist. This spec adds it, and removes the unit.
4. Can the unit read the configuration before the network is there? It is on the local file system.

**A second defect that this spec owns,** from `spec-ipsec-tunnel-traffic-never-in-clear`. An unnamed tunnel is one whose configuration does not say which networks are behind it:

| Moment | Linux and VPP today | What the design has to choose |
|--------|---------------------|-------------------------------|
| Ze starts with an unnamed tunnel that a commit would refuse, or returns to such a configuration, by `commit confirmed` or after a commit that failed late | The traffic of that tunnel can leave in the clear while it is down. `ze doctor` names the peer | Ze cannot tell the packets of that tunnel from others. So it drops all that is forwarded, as the third row of the table above does at a boot, or it reports it as now. The report alone leaves the defect open, so Thomas decides that |

## Required Reading

- [ ] `ai/doors/system.md`, `internal/component/ike/README.md`, `docs/architecture/ike/README.md`
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - "The holds", "The rules that outlive ze", "The sign that an engine uses the rules"
- [ ] `docs/architecture/cli/plugin-modes.md` - the units of `ze install systemd`, and the removal
  → Constraint: no unit starts a program as root that the user `ze` can write.
- [ ] `docs/architecture/core-design.md` - Design decisions
  → Constraint: Ze always starts. A hold that cannot go in is reported, and ends nothing.

## Current Behavior

**Source files read:** (on 2 January 2027)
- [ ] `internal/component/kernelcap/loader/loader.go` - `LoadForStart` loads the modules of each enrolled feature
- [ ] `internal/plugins/systemd/unit.go` - `ze.service` starts after `network-online.target`

## Data Flow

### Entry Point
- The boot of a machine whose configuration has `vpn ipsec` on the Linux kernel.
- A start of Ze, or a return, with an unnamed tunnel that can leak, on Linux and on VPP.

### Transformation Path
1. The configuration to the rules of the boot, in a pure function.
2. The rules to the kernel, through the dataplane package.
3. The takeover of the engine.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| systemd ↔ `ze` | One unit, and `ze ipsec hold load` | No |
| `ze start` ↔ IPsec | The enrolment of IPsec in `kernelcap` | No |

### Integration Points
- `tunnelHolds` of the engine, and the parts of `spec-ipsec-tunnel-traffic-never-in-clear`.

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` with `vpn ipsec` | → | The start step | `test/ipsec/ipsec-hold-before-interfaces.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-5 | Ze starts with an unnamed tunnel and a way out for its traffic, such as `unmatched bypass`, and the tunnel is down. And Ze returns to such a configuration. Each on Linux and on VPP | None of the forwarded traffic of that tunnel leaves in the clear until the tunnel carries it. The router itself answers, and `ze doctor` names the peer and the fix | The router's own packets, as in AC-1 |
| AC-1 | A Linux machine boots with systemd, with forwarding on in `sysctl.conf` and `unmatched bypass`. And the appliance boots | The traffic of each tunnel is dropped from the first link that is up until the tunnel carries it | The router's own packets for an unnamed tunnel. A `traffic-selector` closes it |
| AC-2 | The same boot, and IPsec does not start, or the start leaves `vpn ipsec` out because of a mistake in it. Order 50 discards Telnet, order 100 is a `bypass` for the management network, and a tunnel names both | SSH from the management network answers, Telnet from there is dropped, and so is the other traffic of the tunnel. The log and `ze doctor` say so | The two operator entries, because they rank before the tunnel. Traffic that no tunnel names passes |
| AC-3 | `ze start` after a kill and after a planned restart, and the unit beside a running engine | The step and the unit change nothing in the kernel | The old rules, until the settlement of the engine |
| AC-4 | `ze uninstall all`, `ze uninstall systemd`, and the removal of the package | No rule of Ze's IPsec, and no unit of it, is left | The policies of other programs |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRulesOfTheBoot` (`engine`) | AC-1, AC-2: which entries, and their order in time | |
| `TestStartStepLeavesOldRulesAlone` (`engine`, integration) | AC-3 | |
| `TestStartStepRunsAfterTheModules` (`kernelcap/loader`) | The registration, on a vendor kernel and on Ze's own | |
| `TestUnitBeforeTheNetwork` (`internal/plugins/systemd`) | The unit, its order, its user, and AC-4 | |

The proof with packets is a check of `./le test qemu`, `ipsec-hold-before-network`: AC-1 and AC-2, with systemd and on the appliance.

## Subsystems changed
- `internal/component/ike` - the rules of the boot, and the command that puts them in
- `internal/plugins/systemd` - the unit before the network, and its removal
- `internal/component/kernelcap` - the step that an enrolled feature runs after its modules, before the first plugin

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** - the check of `./le test qemu` counts clear packets at a boot of today. When it counts none, this goes back to research. The design writes the other phases

## Known Limitations
- **A host without systemd where a person starts Ze.** Before `ze start` the kernel forwards as the host tells it. An interface that the initial RAM disk sets up is earlier than the unit too.

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] AC-1 to AC-5 demonstrated
- [ ] The targeted tests pass: `./le test unit pkg path ./internal/component/ike/...` and `./le test qemu`
