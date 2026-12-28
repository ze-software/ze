# Spec: ldp-ipv6-and-rfc4659-ipv6-tunneling -- RFC 7552 IPv6 LDP and RFC 4659 Section 4 native IPv6 tunneling

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | mpls |
| Release reason | Post-release work: RFC 4659 Section 4 (RFC4659-4-3) native IPv6 LDP LSP tunneling awaits RFC 7552 IPv6 LDP support in `internal/plugins/ldp`. |
| RFC gaps | RFC4659-4-3 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Add RFC 7552 IPv6 LDP discovery, session transport, Address/FEC prefix bindings, and transport-address negotiation in `internal/plugins/ldp`, and wire end-to-end native IPv6 LDP LSP tunneling for IPv6 VPN (`RFC4659-4-3`) across `bgp-rib`, `sysrib`, and kernel/VPP dataplanes.

Follow-up work split from `spec-vrf-8b-l3vpn-pe`: `sysrib` (`nhResolver.ResolveWithTransport`) already preserves native IPv6 next hops in table 254 and `fib-kernel` (`buildGatewayForEncap`) / `fib-vpp` already program MPLS labels over IPv6 gateways, while `internal/plugins/ldp` currently establishes IPv4 LDP sessions only.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/ldp/mpls-ldp.md` - LDP discovery, TCP session FSM, LIB, and MPLS FIB integration
  → Decision: LDP currently supports IPv4 transport sessions only; IPv6 transport and FEC bindings follow the same `(mpls-fib, label-binding)` and `(mpls-fib, entry)` boundaries.
- [ ] `docs/architecture/mpls/mpls-kernel.md` - Kernel `AF_MPLS` and VPP label programming contracts
  → Constraint: IPv6 LDP egress pop and swap entries flow through `mplsfib.Apply` and remote bindings reach `sysrib` via `(mpls-fib, label-binding)`.
- [ ] `docs/architecture/rib/unified-locrib.md` - `sysrib` cross-table transport label resolution
  → Constraint: `nhResolver.ResolveWithTransport` already preserves non-mapped native IPv6 next hops in table 254 (`RFC4659-4-2` negative).

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4659.md` - `RFC4659-4-3` (native IPv6 BGP next hop requires IPv6 tunneling)
- [ ] `standards/rfc/short/rfc5036.md` - Base LDP session, discovery, and label distribution specification
- [ ] `standards/rfc/full/rfc7552.txt` (to be fetched/summarized if absent) - Updates to LDP for IPv6

**Key insights:**
- `internal/component/sysrib/nhresolver.go` and `internal/plugins/fib/kernel/nexthop_linux.go` (`buildGatewayForEncap` `RTA_VIA`) already handle native IPv6 MPLS transport hops once table 254 carries IPv6 FEC bindings.
- Remaining gap for `RFC4659-4-3` is IPv6 LDP signaling in `internal/plugins/ldp` plus end-to-end functional/interop proof against FRR over an IPv6 MPLS backbone.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/ldp/session.go` - IPv4-only TCP session establishment and LSR transport address handling.
- [ ] `internal/component/sysrib/nhresolver.go` - `ResolveWithTransport` preserves non-mapped native IPv6 next hops for table-254 lookup.
- [ ] `internal/plugins/fib/kernel/nexthop_linux.go` - `buildGatewayForEncap` handles IPv6 gateways and `RTA_VIA` for MPLS-encapsulated routes.

**Behavior to preserve:**
- Existing IPv4 LDP discovery, Downstream Unsolicited sessions, and IPv4-mapped `::ffff:a.b.c.d` VPNv6-over-IPv4 LDP tunneling.

**Behavior to change:**
- Extend `internal/plugins/ldp` to support IPv6 Hello discovery (`ff02::2` UDP 646), IPv6 TCP port 646 sessions, IPv6 Address/FEC prefix bindings (`AFIIPv6`), and RFC 7552 dual-stack transport preference.
- Verify `RFC4659-4-3` end-to-end over IPv6 LDP LSPs (unit, `.ci`, and FRR interop) and close the `{gap}` annotation in `standards/rfc/short/rfc4659.md`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| LDP session & wire codec | `internal/plugins/ldp/session.go`, `wire.go` | Implements RFC 5036 IPv4 LDP UDP discovery, TCP FSM, and IPv4/IPv6 FEC TLV encoding | extends: adds IPv6 discovery sockets, IPv6 TCP dial/listen, and RFC 7552 dual-stack capabilities |
| Cross-table L3VPN transport resolution | `internal/component/sysrib/nhresolver.go` (`ResolveWithTransport`) | Resolves native IPv6 table-254 transport hops and stacks `[transport, vpn]` | extends: consumes IPv6 LDP `(mpls-fib, label-binding)` events once LDP emits them |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- LDP UDPv6 discovery packets on port 646 and TCPv6 LDP session messages, plus configured `network { instance ... }` IPv6 VPN routes.

### Transformation Path
1. LDP establishes IPv6 LDP sessions and emits IPv6 `LabelBindingBatch` events on `(mpls-fib, label-binding)`.
2. `sysrib` decorates table-254 IPv6 IGP routes and cross-table IPv6 VPN routes with IPv6 LDP transport labels.
3. `fib-kernel` / `fib-vpp` installs `[ldp, vpn]` MPLS stacks with IPv6 next hops.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `ldp` ↔ `sysrib` | EventBus `(mpls-fib, label-binding)` | No |
| `sysrib` ↔ `fib-kernel` / `fib-vpp` | `(system-rib, best-change)` | No |

### Integration Points
- `internal/plugins/ldp` - RFC 7552 IPv6 discovery, session FSM, and IPv6 FEC LIB bindings.
- `internal/component/sysrib` - IPv6 LDP binding decoration and cascade.

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Two LDP peers configured on an IPv6 link | LDP forms an IPv6 Downstream Unsolicited session and distributes IPv6 FEC label bindings per RFC 7552 | None |
| AC-2 | IPv6 VPN route with native non-mapped IPv6 BGP next hop over IPv6 LDP core | Ingress PE installs VRF IPv6 route pushing `[ldp, vpn]` MPLS stack over IPv6 tunnel next hop (`RFC4659-4-3`) | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRFC4659NativeIPv6BGPNextHopUsesIPv6LDP` | `RFC4659-4-3` positive/negative over IPv6 LDP FEC bindings | pending |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ldp-ipv6-l3vpn` | `test/plugin/ldp-ipv6-l3vpn.ci` | IPv6 L3VPN forwarding over native IPv6 LDP LSP | pending |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ldp-ipv6-l3vpn-frr` | `test/interop/scenarios/ldp-ipv6-l3vpn-frr/` | FRR | Native IPv6 LDP + VPNv6 PE interop (`RFC4659-4-3`) | pending |

## Subsystems changed
- `internal/plugins/ldp` - RFC 7552 IPv6 LDP signaling and IPv6 FEC bindings
- `internal/component/sysrib` - IPv6 LDP transport label cascade verification
