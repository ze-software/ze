# Spec: one-owner-per-domain-fact

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Umbrella only: its release fixes live in its two children under `plan/release/fixes/`, and its tooling in `plan/post-release/engineering/`. It owns no criterion, row or work of its own |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Root cause, shared by the children.** A domain fact Ze relies on (who is an IBGP neighbour, what LOCAL_PREF Ze adds, how an RFC 6811 origin AS is derived, how a labelled withdrawal is framed, which IP protocol number has which name, how a sysctl is written, where an env key is registered) has no single owner, so each path that needs it writes its own copy, and a guard or a correction lands only on the copy its author was looking at.

**Split on 2026-12-07** (`ai/META-DECISIONS.md`, "Split a spec that mixes fixes with new features when release planning needs them apart", and Goal and scope, release scope: tooling is post-release). The Disposition of 2026-12-07 found the spec REWORK: part of it had landed, the rest mixed BGP fixes, non-BGP fixes and tooling across eleven doors. Every acceptance criterion and every owned journal row now has exactly one owner below; this file keeps none.

| Child | Owns |
|-------|------|
| `plan/release/fixes/spec-one-owner-per-domain-fact-1-bgp.md` | Umbrella AC-2 (IBGP rule and the two stale `LocalAS == PeerAS` comments), AC-3, AC-4, AC-5, the BGP surfaces of AC-7 (`update text` EVPN, CIDR family set, legacy next-hop, mrt direction) and AC-10 (blackhole gate; simultaneous announce and withdraw, done in fb3251e5b5), the BGP part of AC-11, and the BGP rows outside an AC (`peer` selector, MP_REACH next-hop reader, forward pool release, `Event.GetPeerGroup`); it holds the `Session.SendAnnounce` and role `configuredPeerKeys` rows until `spec-wire-or-delete-unreached-code.md` and `spec-typed-identity-keys.md` take them |
| `plan/release/fixes/spec-one-owner-per-domain-fact-2-non-bgp.md` | The non-BGP surfaces of AC-7 (IP protocol names, rp_filter words; RADIUS rate forms done in 2be6e0b199 and 0cc6cb1b22) and AC-10 (web commit audit, web `ChangeCount`, web rollback, geodns TTL bound; firewall ARP literal done in 6da2c99b2c; IKE SK failure done in 9019fe4d21), the non-BGP part of AC-11, the VRRP sysctl and `dockerDefaultHead` rows, and the record of AC-8 (done in 83df428503) and AC-9 (done in `spec-fib-depth` Phase 13, 01250d9b63) |
| `plan/post-release/engineering/spec-one-owner-per-domain-fact-tooling.md` | AC-1 (the fact-owner analyzer), the `ze.config.dir` and `ze.plugin.hub.*` double registrations, the `system command list` two-producer row, and the completion generators' root verb arms |
| Elsewhere | AC-6, the bounded govpp channel: done in 7ad23a4c0d, `(*Connector).NewChannel` in `internal/component/vpp/conn.go`. The VPP ARP/ND verifier pair: `plan/post-release/features/spec-firewall-vpp-apply-before-connect.md` (AC-2). The iface `onLinkEvent` row: `plan/release/fixes/spec-network-services-1-iface-dataplane-defects.md` (AC-2). Hub TLS rotation, hub CR handling and the policy-route protocol leaf: `spec-daemon-runtime-one-off-defects.md`, `spec-daemon-runtime-one-off-defects-4-hub-runtime.md`, `plan/post-release/features/spec-network-services-2-firewall-policyroute-defects.md` |

With nothing of its own left, this file is due for removal through `./le commit create ... remove`, which the main session decides.

## Required Reading

### Architecture Docs
- [ ] The children's own Required Reading

## Current Behavior (MANDATORY)

**Source files read:** each child names its own; the one shared fact is that the comment on `localPrefAllowedTo` still defines internal as `LocalAS == PeerAS`.
- [ ] `internal/component/bgp/reactor/forward_local_pref.go` - `localPrefAllowedTo`, cited by the BGP child

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- See the children.

### Transformation Path
1. See the children.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| See the children | - | - |

### Integration Points
- See the children.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| See the children | → | - | - |

## Acceptance Criteria

None of its own: every criterion moved to the owner the table above names.

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates |
|------|------|-----------|
| See the children | - | - |

## Subsystems changed

None: this umbrella changes nothing itself.

## Implementation Steps

1. None: the children carry the work.

## Checklist

- [ ] Removed once the main session confirms no criterion or row remains here; the children name their tests (`./le test unit` over each changed package)
- [ ] Tests written, Tests FAIL, Tests PASS: in the children
