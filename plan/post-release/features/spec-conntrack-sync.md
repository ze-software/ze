# Spec: conntrack-sync

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Adds stateful HA connection-tracking synchronization across active/standby routers (VyOS `service conntrack-sync`), absent from the supported release. |
| Depends | - |
| Phase | - |
| Updated | 2026-12-04 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file
2. `ai/rules/planning.md`
3. `ai/doors/forwarding.md`
4. `ai/doors/system-plugins.md`

## Task

**Feature skeleton — full design not started.**

Reported in GitHub issue #52 during real VyOS 2026.03 router migration: VyOS `service conntrack-sync` synchronizes Linux Netfilter conntrack entries between active/standby VRRP routers so established stateful firewall and NAT flows survive VRRP failover without dropping TCP sessions. Ze has no conntrack synchronization service today.

Add a Linux conntrack synchronization plugin integrating with netlink `nfnetlink_conntrack` and VRRP state-change events. Must go through full `/ze-spec` RESEARCH/DESIGN before implementation.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/forwarding.md` — firewall/conntrack boundaries.
- [ ] `ai/doors/system-plugins.md` — plugin registration and VRRP event consumption (`vrrp:state_change`).
- [ ] `docs/guide/vrrp.md` — VRRP failover events and HA topology.

## Current Behavior (MANDATORY)

**Source files to read during RESEARCH:**
- [ ] `internal/plugins/vrrp/telemetry.go` — VRRP `state_change` event bus contract.
- [ ] `internal/component/config/system/yang/ze-system-conf.yang` — existing `system conntrack` config.

**Behavior to preserve:**
- Standalone firewall and VRRP behavior unchanged when conntrack-sync is not configured.

**Behavior to change:**
- Subscribe to local Linux `nfnetlink_conntrack` new/update/destroy events (filtered by configured protocols/ignore addresses), replicate state to HA peer(s) over a dedicated sync interface, and commit/flush external cache into the kernel conntrack table on VRRP Active/Backup transitions.

## Risks & Assumptions

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | High CPU / netlink buffer overrun under heavy NAT flow churn | dropped conntrack events on failover | batch sync messages, bound internal cache, tune netlink receive buffer, expose drop counters |
| R-2 | Unauthenticated sync packets allow remote conntrack injection | spoofed state on shared LAN | require dedicated sync interface or authenticated transport (e.g. PSK/HMAC or WireGuard) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Active router establishes NAT/stateful TCP flow | Conntrack entry replicated to standby router's external cache |
| AC-2 | VRRP failover promotes standby router to Active | Standby commits replicated conntrack entries into kernel; established TCP flow continues without reset |
| AC-3 | `show conntrack-sync` operational command | Displays sync status, peer health, internal/external cache counts, and replication counters |

## Implementation Phases

1. **RESEARCH/DESIGN (not started)** — run `/ze-spec` to decide wire protocol (native Ze sync vs conntrackd compatibility), authentication, netlink batching, VRRP integration, and QEMU two-router failover tests.

## Known Limitations
- Skeleton only; provisional acceptance criteria and design questions to be resolved during `/ze-spec`.
