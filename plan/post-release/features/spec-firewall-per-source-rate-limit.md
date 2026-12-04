# Spec: firewall-per-source-rate-limit

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Adds per-source dynamic firewall rate limiting (nftables meters / dynamic sets), absent from the supported release; existing global per-rule `limit-rate` remains required. |
| Depends | - |
| Phase | - |
| Updated | 2026-12-04 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file
2. `ai/rules/planning.md`
3. `ai/doors/forwarding.md`
4. `internal/component/firewall/yang/ze-firewall-conf.yang` and `internal/plugins/firewall/nft/lower_linux.go`

## Task

**Feature skeleton — full design not started.**

Reported in GitHub issue #52 during real VyOS 2026.03 router migration: VyOS firewall rules support per-source rate limiting (`recent count <N> time <unit>`, e.g., SSH brute-force throttling per source IP), which nftables expresses with dynamic sets / meters (`meter <name> { ip saddr limit rate over ... }`). Ze currently only supports a global per-rule `limit-rate` token bucket shared across all sources, not per-source tracking.

Add per-source dynamic rate limiting to Ze's firewall model, YANG schema (`ze:backend "kernel"`), nftables lowering, `show firewall`, and VPP refusal. Must go through full `/ze-spec` RESEARCH/DESIGN before implementation.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/forwarding.md` — firewall boundaries and kernel/VPP backend gating.
- [ ] `docs/guide/firewall.md` — current `limit-rate` and dynamic set semantics.

## Current Behavior (MANDATORY)

**Source files to read during RESEARCH:**
- [ ] `internal/component/firewall/yang/ze-firewall-conf.yang` — `limit-rate` container and dynamic `set` declarations.
- [ ] `internal/component/firewall/model.go` — `ActionLimitRate` / match types.
- [ ] `internal/plugins/firewall/nft/lower_linux.go` — `expr.Limit`, `expr.Dynset`, dynamic set flags.
- [ ] `internal/plugins/firewall/vpp/verify.go` — backend refusal path.

**Behavior to preserve:**
- Existing global `limit-rate` behavior and nftables lowering stay unchanged.

**Behavior to change:**
- Add a per-source (and/or key-selectable) rate-limit construct lowered to nftables dynamic sets (`expr.Dynset` + `expr.Limit`) with bounded table size and entry timeout to prevent memory exhaustion under spoofed-source floods.

## Risks & Assumptions

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Unbounded dynamic set grows under spoofed-source DDoS | kernel OOM / nft set full | require or default a bounded set `size` and element `timeout` |
| R-2 | Semantics mismatch between "drop over limit" vs "accept under limit" | inverted drop rules | make match-vs-over semantics explicit in YANG and docs |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Per-source rate limit configured on IPv4/IPv6 filter term | Lowered to bounded nftables dynamic set with per-source rate limit |
| AC-2 | One source exceeds rate while second source stays under | First source is rate-limited; second source is unaffected |
| AC-3 | Configured under VPP backend | Refused at config validation via `ze:backend "kernel"` |

## Implementation Phases

1. **RESEARCH/DESIGN (not started)** — run `/ze-spec` to finalize YANG syntax, key types (`source-address`, IPv4/IPv6/inet), over-vs-under semantics, bounded set size/timeout defaults, and nftables `Dynset` lowering.

## Known Limitations
- Skeleton only; provisional acceptance criteria and design questions to be resolved during `/ze-spec`.
