# Spec: ipsec-forged-clear-packet-enters-a-tunnel

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | ipsec |
| Release reason | On a Linux hub whose spokes have different `policy-priority` values, a packet from the WAN with no key can enter the tunnel of a spoke under the address of another spoke |
| RFC gaps | - |
| Depends | - |
| Split from | `spec-ipsec-forward-entry-hides-another-tunnel` |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**The defect.** Ze is a hub on the Linux kernel. Its side of both tunnels is `10.0.0.0/8`. Spoke A is `10.1.0.0/16` at `policy-priority` 2000, and spoke B is `10.2.0.0/16` at 1000. Somebody on the WAN side of the hub sends a clear packet from 10.1.0.5 to 10.2.0.5. Ze encrypts it into the tunnel of B, and B takes it for a packet of A. The sender needs no key. It was read in the code and not run.

**The cause.** Linux looks the packet up in FWD. The forward entry of B, at 1001, passes what the LAN sends to B, and it comes before the inbound entry of A, which would ask for the SA of A. In FWD nothing compares the interface that a packet came in on, so the packet looks like one of the LAN (Facts of `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`). `spec-ipsec-forward-entry-hides-another-tunnel` has it as row 8 and does not change it.

**Who meets it.** The sender has to get a packet with the inner destination to the hub. Somebody on the same link can, and so can the provider. When the network of B has public addresses, anybody can whose own provider lets a false source through. The sender sees no answer: what B answers goes into the tunnel of A.

**When it does not happen** (all read):

| Case | Why |
|------|-----|
| A and B have one number, such as the default 2000 | The inbound entry of A comes first, and drops the packet |
| A ranks before B | The same. What is forged from B for A then passes |
| The destination is the LAN of the hub | No forward entry names it, so the inbound entry of A drops it |
| VPP | The inbound lookup judges each clear packet, and there is no forward entry |

**What `rpf-check` does.** It compares the source with the route back to it.

| The forged source | `rpf-check strict` on the WAN interface |
|-------------------|------------------------------------------|
| A host of the LAN, such as 10.0.0.5. This one passes into the tunnel of A or B whatever the numbers | Drops it: the route to it goes out of the LAN |
| A host of spoke A | Does not drop it when the route to A's network goes out of the WAN, which is usual for a policy-based tunnel |
| An address of the hub's side with no route of its own, such as 10.9.0.5 | Does not drop it when the default route goes out of the WAN |

**Goal:** a clear packet that arrives on the WAN with a source that belongs behind a tunnel does not enter any tunnel, whatever the numbers, and what the LAN and the tunnels bring still does.

**An idea to test, and not a decision** (from the design judge, 2 January 2027): drop, on the WAN, a clear packet whose source is in the remote side of a tunnel.

**What the design has to answer:**
1. Which interface is the WAN. `vpn ipsec interface` names one, and a hub can have several, or one interface for the LAN and the WAN.
2. How Ze tells a clear packet from a decrypted one. After decryption a packet shows the WAN as its interface too.
3. A head office with the remote side `0.0.0.0/0`. Every source is in it, so the idea alone would drop all clear traffic from the WAN that is not for the router itself.
4. A network that is behind a tunnel and also reached in the clear on purpose, such as by a `bypass` of the operator.
5. A forged source of the hub's own side. The idea does not cover it. Is `rpf-check strict` the answer, and does Ze say so?
6. Where the drop lives, so that the operator sees and counts it: the firewall of Ze, or the IPsec rules.

## Required Reading

- [ ] `ai/doors/system.md`, `internal/component/ike/README.md`, `docs/architecture/ike/README.md`
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - Facts, "Transit traffic", "On VPP, the inbound cleartext verdict"
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - Decisions, "The entry has one optional template on Linux". The table "Each packet" of the closed `spec-ipsec-forward-entry-hides-another-tunnel` is in the git history, and its row 8 is this defect
- [ ] RFC 4301 Section 5.2, steps 2 and 3b: what arrives unprotected on the unprotected side is judged by the inbound SPD

## Current Behavior

**Source files read:** (on 1 January 2027)
- [ ] `internal/component/ike/engine/child.go` - `childOutboundForwardPolicy` builds the forward entry. It names no interface

**Behavior to preserve:**
- What the LAN sends to a spoke reaches its tunnel, also beside a head office.
- What one tunnel brings for the network of another one.

## Data Flow

### Entry Point
- A clear packet that arrives on the WAN interface of a hub.

### Transformation Path
1. The design fills it.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|

### Integration Points
- `childOutboundForwardPolicy` - the entry that passes the packet.

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A clear packet on the WAN, from the network of one spoke to another | → | The design names it | `TestForgedClearPacketEntersNoTunnel` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The packet of the Task, with B at 1000 and A at 2000, and with the numbers the other way round for a packet from B to A | Dropped, and no outbound SA counts it | None: its source is behind a tunnel |
| AC-2 | The LAN sends to A and to B, and A and B send to each other | Each goes through its tunnel | None in the clear |
| AC-3 | A head office with the remote side `0.0.0.0/0`, and clear traffic from the WAN that a `bypass` names | It passes | The operator named it |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestForgedClearPacketEntersNoTunnel` (`engine`, integration) | AC-1 and AC-2 with packets | |

## Subsystems changed
- `internal/component/ike` - what keeps the packet out

## Implementation Steps

1. **Phase: Prove.** The packet of the Task in the two-namespace lab, with the counter of B's outbound SA, and each row of the two tables
   - Verify: AC-1 is red. A green one closes this spec with the evidence
2. **Phase: Design.** The six questions

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] The targeted tests pass: `./le test unit pkg path internal/component/ike/engine/`, and the packet test as root on Ze's kernel
