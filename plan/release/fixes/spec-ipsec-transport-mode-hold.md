# Spec: ipsec-transport-mode-hold

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P2 |
| Subsystem | ipsec |
| Release reason | Under `unmatched bypass` the traffic of a transport-mode tunnel that is down leaves in the clear |
| RFC gaps | - |
| Depends | `spec-ipsec-hold-before-delivery` (the holds, on `main` since `67e2b236cf`) |
| Split from | `spec-ipsec-tunnel-traffic-never-in-clear` |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**The defect.** A peer with `mode transport` protects what this router itself exchanges with one address. It has no hold (`policyBased` in `internal/component/ike/engine/tunnel_hold.go`). So while its tunnel is down, a packet meets the final entry, and leaves in the clear under `unmatched bypass`. With the default, `unmatched discard`, it is dropped. It was read in the code and not run. The table in `docs/architecture/ike/ipsec-7-ikev2-engine.md` has a row for it. VPP has no transport mode, and `spec-ipsec-tunnel-traffic-never-in-clear` refuses it there.

**Goal:** that traffic goes through the tunnel or is dropped, and the tunnel still comes up.

**What the design has to answer:**

1. **Neighbor discovery.** The design judge found this on 1 January 2027. When both ends have IPv6 addresses on one link, a hold for the pair of addresses also covers the ICMPv6 neighbor messages between them (types 135 and 136). Neither end then finds the other, and the tunnel never comes up. So these two types stay out of the hold, and out of its part before a later `bypass`. Ze takes an IPv4 `remote-address` alone today, so it is to be found out first which configuration reaches this: a `traffic-selector` with IPv6 addresses is the one to try.
2. **Which packets.** The `traffic-selector`, or the pair of `local-address` and `remote-address` when both are written as addresses. With `local-address auto` or a name, nothing in the configuration says the pair. A hold from every address would also drop what hosts behind the router send to that address, which the tunnel never takes. The peer is then unnamed, and the commit says what to write, as for an unnamed tunnel in tunnel mode.
3. **The session of the person who commits.** The check of today asks the holds, so it covers such a peer once it has one.

Ze's own IKE passes in any case, by the policy of its socket.

## Required Reading

- [ ] `ai/doors/system.md`, `internal/component/ike/README.md`, `docs/architecture/ike/README.md`
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - "The holds"
- [ ] `docs/architecture/ike/rfcgate-1b-rfc7296-pilot.md` - the selectors of transport mode

## Current Behavior

**Source files read:** (on 1 January 2027)
- [ ] `internal/component/ike/engine/tunnel_hold.go` - `policyBased` leaves transport mode out

## Data Flow

### Entry Point
- A `vpn ipsec site-to-site peer` with `mode transport`.

### Transformation Path
1. The peer to its one pair of addresses, and the pair to a hold.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ dataplane package | `InstallPolicy`, role `tunnel-hold` | No |

### Integration Points
- `trafficOf` of the engine. The judgements about a delivery entry must not ask it for such a peer, because it has none.

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` with such a peer | → | The hold | `test/ipsec/ipsec-transport-mode-hold.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A transport-mode tunnel between 192.0.2.1 and 198.51.100.7 is down, `unmatched bypass`, with both addresses written, and with a `traffic-selector` | What the router sends to 198.51.100.7 is dropped, and goes through the tunnel once it is up | IKE itself. What a host behind the router sends there passes, because the tunnel never takes it |
| AC-2 | The same with IPv6 addresses of one link | The tunnel comes up, and comes up again after the far end was away | ICMPv6 types 135 and 136, because without them no packet reaches the far end |
| AC-3 | A commit from a session with 198.51.100.7 adds the peer | It needs `commit confirmed`, or the `bypass` that the message names | A session that the tunnel does not name |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestTransportModeHold` (`engine`, integration) | AC-1 and AC-2 with packets | |

## Subsystems changed
- `internal/component/ike` - the hold of a transport-mode peer

## Implementation Steps

1. **Phase: Prove.** The lab counts clear packets, and shows whether the IPv6 case exists
2. **Phase: The hold,** with the two ICMPv6 types left out

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] The targeted tests pass: `./le test unit pkg path ./internal/component/ike/engine/`
