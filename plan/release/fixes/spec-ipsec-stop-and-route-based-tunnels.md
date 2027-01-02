# Spec: ipsec-stop-and-route-based-tunnels

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P0 |
| Subsystem | ipsec |
| Release reason | On Linux a stop, `systemctl restart ze` and each upgrade of the package send the traffic of the tunnels in the clear. So does a route-based tunnel whose route is withdrawn |
| RFC gaps | - |
| Depends | `spec-ipsec-holds-at-a-boot` (the rules of the boot), `spec-ipsec-tunnel-traffic-never-in-clear` (the refusal of an unnamed tunnel) |
| Split from | `spec-ipsec-tunnel-traffic-never-in-clear` |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Two moments of the table in `docs/architecture/ike/ipsec-7-ikev2-engine.md`, "Tunnel traffic goes through the tunnel or is dropped", wait for an answer of Thomas. The design is written once he has given it. What is here is enough to ask him, and to see what each answer costs. All of it was read in the code on 1 January 2027, and nothing was run.

### C-1: a stop on Linux

Ze is stopped, and the Linux router stays up and forwards. Does the traffic of its tunnels stay dropped?

This reverses on Linux his decision of 20 October 2026 (Q6 B), that Ze takes every IPsec rule out at an exit. For VPP he already changed it: VPP ends with Ze. For a planned restart (`ze request restart`) `spec-ipsec-rules-outlive-a-planned-restart` changes it on Linux too, by the rule in `core-design.md`. He has not been asked about that one on Linux.

**A stop is more than `systemctl stop ze`.** systemd sends Ze the same signal for `systemctl restart ze`, and the package runs `systemctl restart ze.service` at each upgrade (`internal/le/build/release/scripts/postinstall.sh`).

| Answer | What happens at `systemctl stop ze` | What happens at `systemctl restart ze` and at each upgrade of the package |
|--------|-------------------------------------|---------------------------------------------------------------------------|
| (a) Yes, it stays dropped, until Ze runs again or a person removes the rules (recommended) | Two offices with a tunnel between them do not reach each other. A tunnel from the LAN to `0.0.0.0/0` cuts the LAN off, and SSH from it needs a `bypass` before the tunnel. Everything else works. The way out is `sudo ze ipsec hold remove` | The traffic of the tunnels is dropped for the seconds until the new tunnels are up |
| (b) No, the kernel sends it on in the clear, as today | The offices reach each other without protection | **The traffic of every tunnel leaves in the clear until the new Ze has applied, at each of them** |

With (b) nothing is built, and the table of moments names it as his decision.

**What (a) builds.** At an announced stop the engine leaves the rules of the boot: the holds, each `bypass` that the operator ranked before a tunnel, and what has to stand before it. Everything else goes, the keys first. For an unnamed tunnel, whose packets Ze cannot tell from others, the router forwards nothing until Ze is back.

An agent derived (a) from his words "If you must go through the tunnel, you must go through the tunnel", which he said about VPP.

### C-3: a route-based tunnel is down

A static route into the interface of `vti bind` stays when the tunnel goes down, and the interface drops the packet. A route that BGP or an IGP learned over the tunnel is withdrawn, and the packet takes the next route, often in the clear. Asked whether routing decides or the traffic is dropped, Thomas answered: "config option for each behaviour on the tunnel". Open are the names and the default. In the container `vti`, beside `bind`:

| Leaf (proposed) | Values | Meaning |
|-----------------|--------|---------|
| `down-action` | `discard`, `reroute` | `discard` drops the traffic of this tunnel when it has no way into the interface. `reroute` lets it take the next route, also in the clear |
| `remote-network` | A list of prefixes or `@group` | The networks behind the tunnel, for `discard`, when the `traffic-selector` says every address |

```text
vti {
    bind branch-tunnel;
    down-action discard;
    remote-network [ 10.2.0.0/16 ];
}
```

| The default | What it changes |
|-------------|-----------------|
| `discard` (recommended) | A peer with `0.0.0.0/0` on both sides, `unmatched bypass` and neither leaf is refused at its next commit. One line fixes it: the networks, or `reroute` |
| `reroute` | It is accepted, and its traffic can leave in the clear, as today |

Other names change the leaves alone.

**What is built under both defaults.** With `discard` the peer has the holds of a policy-based one: for each `traffic-selector` that names its networks, and for each `remote-network` from any address. They stand at `if_id` 0, where the exemption of the interface passes what is routed into it. The commit refuses a `remote-network` that is every address, that no `traffic-selector` contains, or that stands beside `reroute`, and either leaf without `bind`.

## Required Reading

- [ ] `ai/doors/system.md`, `internal/component/ike/README.md`, `docs/architecture/ike/README.md`
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - the table of moments
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - "The holds", "SPD dispositions"
- [ ] `plan/records/ruling-ipsec-drops-rather-than-leaks.md`

## Current Behavior

**Source files read:** (on 1 January 2027)
- [ ] `internal/component/ike/engine/apply.go` - `releaseSPD` takes every entry out at an exit
- [ ] `internal/component/ike/engine/tunnel_hold.go` - a peer with `vti bind` has no hold

## Data Flow

### Entry Point
- The stop drain with the kind `stop`. And the two leaves of `vti`.

### Transformation Path
1. The configuration to the rules of the boot, by the function of the sibling spec. The exit leaves them.
2. The two leaves to holds, by the projection that policy-based peers have.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Daemon ↔ engine | The stop drain | No |

### Integration Points
- `releaseSPD`, `tunnelHolds` of the engine.

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze signal stop` on Linux | → | The exit of a stop | `test/ipsec/ipsec-stop-keeps-the-drop.ci` |
| `ze config validate` with the two leaves | → | The refusals | `test/parse/ipsec-vti-down-action.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | (C-1 (a)) `systemctl stop ze`, `systemctl restart ze` and an upgrade of the package, on a Linux router that forwards | The traffic of each tunnel is dropped until the next Ze has it up. `ip xfrm state` lists no SA of Ze. Other traffic passes | The rules of the boot, and SSH through a `bypass` before the tunnel |
| AC-2 | (C-1 (a)) The same with an unnamed tunnel under `unmatched discard`, on Linux without another policy-based tunnel that can bring its packets | No forwarded packet leaves, and SSH to the router answers | The router's own packets for that tunnel: nothing tells them from others |
| AC-3 | (C-3) `discard`, the example above, `0.0.0.0/0` on both sides, `unmatched bypass`, and a BGP route for 10.2.0.0/16 over the tunnel, which goes down and comes back | Packets to 10.2.0.7 are carried, then dropped, then carried again. A second tunnel for that network carries them meanwhile | A packet to another network follows its route |
| AC-4 | (C-3) The same with `reroute` and a second route over another line | The packets take that line while the tunnel is down, and the tunnel afterwards | They are in the clear there, because the operator asked for it |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestStopLeavesTheRulesOfTheBoot` (`engine`) | AC-1, AC-2 | |
| `TestRouteBasedHold` (`engine`) | AC-3, AC-4 | |

## Subsystems changed
- `internal/component/ike` - the exit of a stop, and the two leaves with their holds

## Implementation Steps

1. **Phase: The stop.** Waits for C-1, and is not built with (b)
2. **Phase: Route-based tunnels.** Waits for C-3, and not for the first phase

## Checklist

- [ ] C-1 and C-3 answered, and recorded in `plan/records/ruling-ipsec-drops-rather-than-leaks.md`
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] The targeted tests pass: `./le test unit pkg path ./internal/component/ike/...` and `./le test functional ipsec`
