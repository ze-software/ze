# Spec: ssh-server-hardening

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | mgmt-security |
| Release reason | Adds operator-configurable SSH server cryptography lists, password-auth disable toggle, and per-source brute-force rate limiting (`dynamic-protection`), absent from the supported release. |
| Depends | - |
| Phase | - |
| Updated | 2026-12-04 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file
2. `ai/rules/planning.md`
3. `ai/doors/api-surfaces.md`
4. `internal/component/ssh/`

## Task

**Feature skeleton — full design not started.**

Reported in GitHub issue #52 during real VyOS 2026.03 router migration: VyOS `service ssh` lets operators restrict SSH ciphers, key-exchange algorithms, and MACs (`ciphers`, `key-exchange`, `mac`), disable password authentication globally (`disable-password-authentication`), and enable built-in brute-force throttling (`dynamic-protection`). Ze's `environment ssh` currently exposes listeners, host keys, and user accounts, without algorithm allow-lists, a global password-auth disable switch, or per-IP auth failure throttling.

Add SSH server hardening controls to `environment ssh`. Must go through full `/ze-spec` RESEARCH/DESIGN before implementation.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/api-surfaces.md` — management surface boundaries.
- [ ] `internal/component/ssh/yang/ze-ssh-conf.yang` — current SSH server config.
- [ ] `internal/component/ssh/` — `golang.org/x/crypto/ssh` server config and auth callbacks.

## Current Behavior (MANDATORY)

**Source files to read during RESEARCH:**
- [ ] `internal/component/ssh/yang/ze-ssh-conf.yang` — current `environment ssh` schema.
- [ ] `internal/component/ssh/` — `ssh.ServerConfig` setup (ciphers, kex, macs, password callback, connection accept loop).

**Behavior to preserve:**
- Secure defaults from `golang.org/x/crypto/ssh` when algorithm lists are unset; existing key-based and password-based logins when `disable-password-authentication` is false.

**Behavior to change:**
- Explicit YANG allow-lists for `ciphers`, `key-exchange`, and `mac` validated against supported algorithms (refusing known-broken/insecure legacy algorithms or warning clearly).
- `disable-password-authentication` boolean leaf preventing password auth callback registration/acceptance.
- Per-source failed-authentication throttling (`dynamic-protection` equivalent) with bounded tracking map to prevent memory DoS.

## Risks & Assumptions

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Operator locks themselves out by disabling password auth with no SSH public keys configured | unreachable management plane | refuse or warn via config validator / `ze doctor` when disabling password auth with zero authorized keys |
| R-2 | Per-IP brute-force tracker grows unbounded under distributed scan | memory growth | bounded LRU/TTL table with hard cap |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | `ciphers`, `key-exchange`, `mac` configured | SSH handshake negotiates only configured algorithms and rejects disallowed ones |
| AC-2 | `disable-password-authentication true` | Server refuses password authentication while continuing to accept public-key authentication |
| AC-3 | Repeated failed auth attempts from one source IP | Source is temporarily blocked/throttled without blocking legitimate peers |

## Implementation Phases

1. **RESEARCH/DESIGN (not started)** — run `/ze-spec` to align algorithm enum names with `x/crypto/ssh`, lockout safeguards, dynamic-protection parameters, and `ze doctor` checks.

## Known Limitations
- Skeleton only; provisional acceptance criteria and design questions to be resolved during `/ze-spec`.
