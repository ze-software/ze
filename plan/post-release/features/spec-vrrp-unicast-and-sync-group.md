# Spec: vrrp-unicast-and-sync-group

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | bfd-vrrp |
| Release reason | Adds unicast VRRP peer transport (`hello-source-address` / `peer-address`) and multi-group failover coordination (`sync-group`), absent from the supported multicast-only single-group VRRP release. |
| Depends | - |
| Phase | - |
| Updated | 2026-12-04 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file
2. `ai/rules/planning.md`
3. `ai/doors/system-plugins.md`
4. `internal/plugins/vrrp/` and `docs/guide/vrrp.md`

## Task

**Feature skeleton — full design not started.**

Reported in GitHub issue #52 during real VyOS 2026.03 router migration: VyOS `high-availability vrrp` supports unicast VRRP peering (`hello-source-address` and `peer-address` for segments or cloud/overlay fabrics where multicast `224.0.0.18`/`ff02::12` is blocked) and `sync-group` (coupling multiple VRRP groups across WAN/LAN interfaces so they fail over together as one fate-shared router). Ze's VRRP plugin currently only supports link-local multicast transport and independent per-group elections.

Add unicast VRRP peering and VRRP `sync-group` coordination to `internal/plugins/vrrp/`. Must go through full `/ze-spec` RESEARCH/DESIGN before implementation.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` — current VRRP transport, FSM, and macvlan architecture.
- [ ] `docs/guide/vrrp.md` — current multicast and interface-tracking model.
- [ ] `standards/rfc/short/rfc9568.md` — RFC 9568 wire rules (TTL/hop-limit 255, checksum pseudo-header with unicast dst).

## Current Behavior (MANDATORY)

**Source files to read during RESEARCH:**
- [ ] `internal/plugins/vrrp/yang/ze-vrrp-conf.yang` — per-unit VRRP group config.
- [ ] `internal/plugins/vrrp/transport/` — raw socket multicast send/receive and checksum dst address.
- [ ] `internal/plugins/vrrp/fsm/` — single-group state machine.
- [ ] `internal/plugins/vrrp/engine.go` and `instance.go` — group lifecycle and cross-group coordination.

**Behavior to preserve:**
- Default multicast VRRP (RFC 9568 / RFC 3768) and independent group elections remain unchanged when neither unicast nor `sync-group` is configured.

**Behavior to change:**
- Unicast mode: send advertisements to configured peer address(es) from `hello-source-address` (or parent primary IP), recomputing pseudo-header checksums (IPv6 and RFC 5798 IPv4) per destination peer, and accept unicast VRRP packets addressed to local IP while enforcing GTSM TTL/hop-limit 255.
- Sync-group: coordinate state transitions across member VRRP groups so fault/backup on one member demotes the whole sync-group without deadlock or flapping.

## Risks & Assumptions

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Unicast peer-address + RFC 5798 / IPv6 checksum depends on per-peer dst IP | checksum failures with multi-peer unicast | compute checksum per destination peer before send |
| R-2 | Sync-group split-brain or election oscillation when one link flaps | continuous master/backup churn | design strict fault/backup propagation rules matching keepalived semantics and prove in QEMU interop lab |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Unicast VRRP group configured with `peer-address` (and optional `hello-source-address`) | Adverts sent unicast to each peer and accepted from configured peers without multicast |
| AC-2 | Unicast VRRP interop against keepalived (`unicast_peer`) | Stable Active/Backup election and VIP failover in QEMU lab |
| AC-3 | Two VRRP groups in one `sync-group`, one interface loses link or peer wins | All members of the sync-group transition together without split-brain |

## Implementation Phases

1. **RESEARCH/DESIGN (not started)** — run `/ze-spec` to split into child specs if warranted (unicast transport first, `sync-group` coordination second), define YANG placement (`sync-group` spans multiple interfaces), and design QEMU keepalived interop tests.

## Known Limitations
- Skeleton only; provisional acceptance criteria and design questions to be resolved during `/ze-spec`.
