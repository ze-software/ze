# Spec: dns-resolver-split-dns

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | services |
| Release reason | Adds per-domain conditional DNS forwarding and static local host-record overrides to `service dns-resolver`, absent from the supported release. |
| Depends | - |
| Phase | - |
| Updated | 2026-12-04 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file
2. `ai/rules/planning.md`
3. `ai/doors/system-plugins.md`
4. `internal/plugins/dnsresolver/`

## Task

**Feature skeleton — full design not started.**

Reported in GitHub issue #52 during real VyOS 2026.03 router migration: VyOS `service dns forwarding` supports conditional per-domain forwarding (`domain <zone> name-server <ip>`, used for split-horizon internal zones and VPN domains) and static local host mappings (`system static-host-mapping` / local A, AAAA, PTR overrides). Ze's `service dns-resolver` currently forwards all queries to one global upstream server list.

Add split-horizon domain forwarding rules and static local host overrides to `service dns-resolver`. Must go through full `/ze-spec` RESEARCH/DESIGN before implementation.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system-plugins.md` — plugin boundaries and config reload contract.
- [ ] `internal/plugins/dnsresolver/yang/ze-dns-resolver-conf.yang` — current resolver schema.
- [ ] `internal/plugins/dnsresolver/` — query dispatch, upstream selection, cache keying.

## Current Behavior (MANDATORY)

**Source files to read during RESEARCH:**
- [ ] `internal/plugins/dnsresolver/yang/ze-dns-resolver-conf.yang` — global `forward server` and `dns-source`.
- [ ] `internal/plugins/dnsresolver/config.go` — config parsing and validation.
- [ ] `internal/plugins/dnsresolver/resolver.go` (or query handler files) — lookup, cache, and forwarding path.

**Behavior to preserve:**
- Default global forwarding, caching, `allow-from` access control, and `dns-source` selection remain unchanged when no domain override or static host matches.

**Behavior to change:**
- Longest-suffix domain matching to route matching QNAMEs to per-domain upstream servers (with optional `ignore-hosts-file` / negative-cache separation).
- Static local host overrides answering A/AAAA (and optional PTR) directly without querying upstreams.

## Risks & Assumptions

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Cache poisoning / stale answers across config reload when domain rules change | clients get global upstream answer after adding split-DNS zone | flush affected cache entries (or whole cache) on reload |
| R-2 | DNS label normalization / case-sensitivity bugs | `Example.LOCAL` misses `example.local` rule | canonicalize lowercase FQDN with trailing dot in matcher |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Query under configured conditional-forward domain | Forwarded to that domain's configured server(s) instead of global upstreams |
| AC-2 | Overlapping domain rules (e.g. `corp.example` and `sub.corp.example`) | Longest-suffix domain rule wins deterministically |
| AC-3 | Query for configured static host record | Answered locally with configured A/AAAA address(es) without contacting upstream |
| AC-4 | Query outside configured domains/hosts | Handled by existing global forwarder and cache |

## Implementation Phases

1. **RESEARCH/DESIGN (not started)** — run `/ze-spec` to define YANG schema under `service dns-resolver`, longest-suffix matching, PTR generation, cache invalidation on reload, and VyOS migration guide updates.

## Known Limitations
- Skeleton only; provisional acceptance criteria and design questions to be resolved during `/ze-spec`.
