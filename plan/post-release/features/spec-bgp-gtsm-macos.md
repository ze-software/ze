# Spec: bgp-gtsm-macos

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Post-release per `ai/META-DECISIONS.md` ("Production is Linux, and no other operating system (macOS, the BSDs, DragonFly, WASI, Windows) is a release target. A check, test or defect that exists only on a non-Linux system waits until after the first release."). Production Linux GTSM (RFC 5082) works unchanged. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-06 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Transferred from `spec-bgp-one-off-defects-1-bgp-engine` (closed) so the open macOS-only GTSM journal row stays owned post-release.

## Task

On macOS (`darwin`), configuring BGP GTSM (`ttl { set ...; minimum ...; }`) on a peer silently logs at `DEBUG` in `internal/component/bgp/reactor/session_connection.go` without applying outbound `IP_TTL` or refusing unsupported inbound min-TTL enforcement. Implement supported outbound `IP_TTL` / `IPV6_UNICAST_HOPS` on `darwin` and refuse or clearly report unsupported inbound `IP_MINTTL` / `IPV6_MINHOPCOUNT` enforcement instead of falling through silently at `DEBUG`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `silent-fall-through.md` | 2026-09-27 | BGP GTSM socket setup (`internal/component/bgp/reactor/session_connection.go`) on darwin |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `ai/doors/bgp-engine.md`, `ai/doors/core.md`
  → Constraint: Linux GTSM behavior stays untouched; darwin socket helpers follow `internal/core/network` platform file conventions (`*_darwin.go` / `*_linux.go`).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/reactor/session_connection.go` - GTSM socket setup logs unsupported platform setup at `DEBUG` on darwin instead of setting supported outbound `IP_TTL` and refusing or diagnosing unsupported inbound min-TTL.

**Behavior to preserve:** Linux GTSM (`IP_TTL`, `IP_MINTTL`, `IPV6_UNICAST_HOPS`, `IPV6_MINHOPCOUNT`, and `internal/component/gtsm` kernel rules) stays unchanged.

**Behavior to change:** macOS (`darwin`) GTSM socket setup and operator refusal/reporting.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| BGP socket TTL/GTSM setup | `internal/component/bgp/reactor/session_connection.go` and `internal/core/network` (`SetIPTTL`, `SetIPMinTTL`) | Enforces RFC 5082 outbound TTL and inbound min-TTL on Linux; falls through at `DEBUG` on darwin | Extends: implements darwin outbound TTL and explicit unsupported-platform refusal/reporting for inbound min-TTL |
| Host-verdict platform doctor checks | `internal/core/diagnostic` | Reports unsupported host kernel features cleanly on non-Linux dev hosts | Extends: aligns macOS GTSM refusal/warning with declared doctor codes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- BGP peer TCP dial/accept with `ttl` / GTSM settings configured on `darwin`.

### Transformation Path
1. `session_connection.go` calls `internal/core/network` TTL socket options.
2. Supported outbound TTL options apply; unsupported inbound min-TTL refuses or reports explicitly.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| BGP reactor ↔ OS socket options (`internal/core/network`) | Platform-specific `setsockopt` wrappers | No |

### Integration Points
- `internal/core/network` darwin socket wrappers.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | No | Pending design |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| BGP peer configured with GTSM on darwin | → | `session_connection.go` + `internal/core/network` darwin socket setup | Darwin unit test verifying `IP_TTL` socket option and explicit min-TTL refusal |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Peer configured with outbound TTL on darwin | Socket sets `IP_TTL` / `IPV6_UNICAST_HOPS` rather than falling through at `DEBUG` |
| AC-2 | Peer configured with GTSM inbound min-TTL on darwin | Refuses or reports with a declared doctor code rather than silently accepting any hop count |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| Darwin GTSM socket tests | `internal/component/bgp/reactor/` & `internal/core/network/` | AC-1, AC-2 | |

## Implementation Steps
1. Design darwin outbound TTL and inbound min-TTL behavior.
2. Implement and verify on macOS without altering Linux behavior.
