# Spec: ipsec-forward-entry-hides-another-tunnel

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | ipsec |
| Release reason | On a Linux hub, two spokes with different `policy-priority` values cannot reach each other while both tunnels are up |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Found by `spec-ipsec-hold-before-delivery`, AC-5. The drop was seen on Ze's kernel 7.4.0-ze on 1 January 2027. What is marked "read" was read in the code and not run.

**The defect.** Ze is a hub on the Linux kernel, and two tunnels are up. A packet comes out of the first one and is for the network of the second. When the second has the lower `policy-priority`, so that it comes before the first, the kernel drops the packet. It does not leak. The defect is older than the holds.

**The cause.** Linux looks a forwarded packet up in FWD before it looks it up in OUT. Two entries match it there:

| Entry in FWD | Its rank | What it asks for |
|--------------|----------|------------------|
| The inbound entry of the tunnel that brought the packet | The `policy-priority` of that peer | The SA that the packet came through |
| The forward entry of the tunnel that has to carry it (`childOutboundForwardPolicy`) | The `policy-priority` of that peer, plus 1 | Nothing |

When the second is tried first, the kernel refuses the packet, because it came out of an SA and the entry asks for none. The counter is `XfrmInTmplMismatch`.

**Who meets it.** An operator with two spokes at different numbers. With spoke B at 1000 and spoke A at 2000, what A sends to B is dropped, and what B sends to A is carried. So no ping between the two gets an answer (read: it follows from the two ranks). `hub-spoke-ranked-no-cleartext-leak` has these numbers and does not see it, because it sends from B alone and nothing answers there.

**The way out today.** Give both peers the same `policy-priority`. Each forward entry then stands behind both inbound entries. Two peers whose own selectors overlap need different numbers, so for them this is no way out.

**Goal:** what one tunnel brings for the network of another tunnel that is up goes into that other tunnel, whatever the two numbers.

### First step: the red test

`TestPacketReachesATunnelThatRanksBeforeItsOwn`, in a new file `tunnel_hold_rank_integration_linux_test.go` of the `engine` package, with the build tags `integration` and `linux` and the directive `ze:guest-root`. It uses what `tunnel_hold_carry_integration_linux_test.go` has.

1. Build the lab with `newHoldLab`, first packet number 0x7ec0. Its tunnel is at 2000 and brings 10.1.0.5 to 10.2.0.2. Install no hold.
2. For each row below, bring up a `hubSpoke` with the name `other`, the far end `holdOtherOuter`, the local side `10.1.0.0/16`, the remote side `10.2.0.0/16`, and the priority of the row. Use a new `innerSelectorRegistry` each time.
3. Call `want` of the lab with that Child SA and `holdWayOtherTunnel`. It sends one packet, and requires that the host does not get it in the clear and that the outbound SA of the other tunnel counts one.
4. Take the Child SA out with `removeChildSA`.

| Row | Priority of the other tunnel | Result on 1 January 2027 |
|-----|------------------------------|--------------------------|
| behind the tunnel that brings the packet | 3000 | passes |
| before it | 1000 | fails: `XfrmInTmplMismatch` rises by 1, and the other tunnel carries 0 packets |

### Why one late rank for every forward entry fails

It looks like the answer: put each forward entry behind every inbound entry, as the delivery entries have one late rank. It repairs the case above and breaks another one, which works today (read).

| | |
|---|---|
| The configuration | Spoke A at 1000, from `10.0.0.0/8` to `10.1.0.0/16`. A head office behind it at 2000, with the remote side `0.0.0.0/0` and the local side `10.0.0.0/8` |
| The packet | In the clear, from a host of the hub's LAN, 10.0.0.5, to 10.1.0.5 |
| Today | In FWD the forward entry of spoke A, at 1001, is tried first and passes it. OUT then sends it into the tunnel of spoke A |
| With a late rank | In FWD the inbound entry of the head office, from `0.0.0.0/0` to `10.0.0.0/8` at 2000, is tried first. It asks for the SA of the head office, which the packet does not have, so the packet is dropped |

The head office does not carry the packet: its entry makes the kernel drop it. This needs a head office whose remote side contains the sender and whose local side contains the network of the spoke. With a local side that is the LAN alone it does not happen.

So one rank for all forward entries cannot decide both packets. They differ in whether they came out of an SA, and the selector of a policy does not say that.

**For the design to judge:**
- The kernel. Ze's patch already lets an ICMP error out of an SA go past a template-free entry in FWD to the entry that its payload selects (K1 bit 7, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "Transit traffic").
- Entries for the overlap of two tunnels alone. Their number grows with the pairs of peers, and no rank may depend on which peers exist (`spec-ipsec-hold-before-delivery`, Required Reading).
- Whether VPP has the same defect. It gets no forward entry, and nobody looked.

## Required Reading

- [ ] `ai/doors/system.md`, `internal/component/ike/README.md`, `docs/architecture/ike/README.md`
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - "One selector and several entries", "The holds", "Transit traffic"
- [ ] RFC 4301 Sections 4.4.1 and 5.2

## Current Behavior

**Source files read:** (on 1 January 2027)
- [ ] `internal/component/ike/engine/child.go` - `childOutboundForwardPolicy` ranks the forward entry one behind its own tunnel, so that an inbound entry of that rank with the reversed selector comes first. A peer with a higher number is not covered

**Behavior to preserve:**
- A packet in the clear that the inbound entry of a tunnel names, and that no entry before it passes, is refused.
- What a host of the LAN sends to a spoke reaches the tunnel of the spoke, also beside a head office that ranks behind.

## Data Flow

### Entry Point
- A decrypted packet from one tunnel whose destination is behind another one.

### Transformation Path
1. The design fills it.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|

### Integration Points
- `childOutboundForwardPolicy` - gives the forward entry its rank.

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A decrypted packet for a tunnel that ranks before its own | → | The forward entries of a Child SA | `TestPacketReachesATunnelThatRanksBeforeItsOwn` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Spoke B at 1000, spoke A at 2000, both up. A host of each sends to the other | Each packet goes through the tunnel of the other spoke | None |
| AC-2 | AC-5 of `spec-ipsec-hold-before-delivery`, with B at 3000 and A up | The packet goes through the tunnel of A | None |
| AC-3 | The table of "Why one late rank for every forward entry fails" | The packet of the LAN host goes through the tunnel of spoke A | None |
| AC-4 | A packet in the clear from outside, with a source behind spoke A and a destination in the LAN | Dropped, as today | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestPacketReachesATunnelThatRanksBeforeItsOwn` (`engine`, integration) | AC-1, AC-2 | red on 2027-01-01, to be written again from "First step: the red test" |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| The design names it | `test/interop-ipsec/scenarios/` | Two spokes with different numbers ping each other, and each gets an answer | |

## Subsystems changed
- `internal/component/ike/engine` - the forward entries of a Child SA. A repair in the kernel would also change `deploy/kernel/runtime/patches`

## Implementation Steps

1. **Phase: Red.** Write the test of "First step: the red test" again, and one for AC-3.
   - Verify: the first fails in its second row, and the one for AC-3 passes
2. **Phase: Design.** The design fills the rest.

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] AC-1 to AC-4 demonstrated
- [ ] The targeted tests pass: `./le test unit pkg path internal/component/ike/engine/`, the packet tests as root on Ze's kernel, and `./le test integration interop-ipsec` for the hub scenarios
