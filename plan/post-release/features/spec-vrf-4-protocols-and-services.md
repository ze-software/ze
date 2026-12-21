# Spec: vrf-4-protocols-and-services -- Per-instance routing protocols, outbound clients, and feature gates

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); Phase 4 runs routing protocols and outbound clients inside non-default instances after Phase 3 creates devices, tables, and `vrfnet`. |
| RFC gaps | - |
| Depends | spec-vrf.md |
| Phase | 4 |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 4 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Companion to `spec-vrf-management-listeners.md` (inbound `zt:listener` services). Lifts Phase 1's verify refusal on nested `bgp`, `ospf`, `isis`, and `static` blocks inside non-default `network { instance }` entries:

- **Per-instance routing protocols:** instantiate `bgp`, `ospf`, and `isis` separately per `network { instance }` using valid plugin identifiers without `:` colons (`bgp:<name>` is invalid), passing each instance's `TableID` over both in-process and forked-plugin RPC paths (`spec-vrf-2-route-tables.md`).
- **Instance-first CLI handlers:** wire `clear network instance <name> <command>` and `request network instance <name> <command>` (e.g., clearing a BGP peer in `red` leaves `default`'s identical peer address untouched).
- **Shared VRF-aware components:** extend `static`, `sysctl`, `policy route` (`then { network-instance }`), and metrics labels (`network_instance="..."`).
- **BFD and unowned feature refusals:** rename `leaf vrf` in `internal/component/bfd/yang/ze-bfd-conf.yang` to `network-instance` (binding via Phase 3's `internal/core/vrfnet`); refuse `VRRP`, `DHCP` (until coordinated with `spec-dhcp-learned-routes-table-and-next-hop.md`), `LDP`, `RSVP-TE`, and `IPsec` in non-default instances at config verify.
- **Outbound clients:** add `network-instance <name>;` per server/profile entry (defaulting to `default`) on `TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, and `syslog`, dialing via Phase 3's `internal/core/vrfnet`.

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - unowned features matrix and Phase 4 scope
- [ ] `plan/post-release/features/spec-vrf-management-listeners.md` - inbound management listeners companion
- [ ] `docs/architecture/cli/command-namespacing.md` - instance-first `show`/`clear`/`request network instance`

### RFC Summaries
- [ ] N/A - orchestration and socket binding.

## Current Behavior

**Source files verified / to read at design time:**
- [x] `internal/component/bfd/yang/ze-bfd-conf.yang` - carries `leaf vrf` (to rename to `network-instance`).
- [ ] Outbound client dialers for `TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog` - read at design time.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| `internal/core/vrfnet/` | Phase 3 (`spec-vrf.md`) | `SO_BINDTODEVICE` helper | Reused by protocols, BFD, and outbound clients |
| Forked-plugin RPC `TableID` | Phase 2 (`spec-vrf-2-route-tables.md`) | Carries explicit `TableID` | Reused by per-instance OSPF/IS-IS |
| BFD `leaf vrf` | `internal/component/bfd/yang/ze-bfd-conf.yang` | Names VRF | Renamed to `network-instance` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-----------|
| AC-1 | Two `network { instance }` blocks with `bgp`/`ospf`/`isis`/`static` | Each protocol runs independently with valid plugin names (no `:`) and installs routes only in its own table |
| AC-2 | `clear`/`request network instance red ...` with same peer IP in `default` | Operates on `red` only; `default` untouched |
| AC-3 | Outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) and `BFD` with `network-instance mgmt` | Dial via `vrfnet` inside `mgmt`; BFD `leaf vrf` renamed to `network-instance` |
| AC-4 | `VRRP`, `DHCP`, `LDP`, `RSVP-TE`, or `IPsec` configured in a non-default instance | Refused at config verify |

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestPerInstanceProtocolPluginNames` | `internal/component/config/network_instance_test.go` | AC-1 | |
| `TestUnownedFeaturesRefusedInNonDefaultInstance` | `internal/component/config/network_instance_test.go` | AC-4 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-basic` | `test/plugin/ni-basic.ci` | AC-1 | |
| `ni-cli` | `test/plugin/ni-cli.ci` | AC-2 | |

## Files to Modify
- `internal/component/bfd/yang/ze-bfd-conf.yang`
- Protocol plugin instantiation, `static`, `sysctl`, `policyroute`, metrics, outbound clients, CLI `clear`/`request` handlers

## Checklist
- [ ] Full `/ze-spec` DESIGN completed (including `## Design documents` verdicts) before promotion to `ready`
- [ ] Unit and functional tests pass
