# Spec: dynamic-dns

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | services |
| Release reason | Adds a Dynamic DNS client plugin (`service dynamic-dns`) to update external DNS records when a WAN interface address changes, absent from the supported release. |
| Depends | - |
| Phase | - |
| Updated | 2026-12-04 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file
2. `ai/rules/planning.md`
3. `ai/doors/system-plugins.md`
4. `internal/component/iface/` (interface address change events)

## Task

**Feature skeleton — full design not started.**

Reported in GitHub issue #52 during real VyOS 2026.03 router migration: VyOS `service dns dynamic` automatically updates external DNS A/AAAA records (RFC 2136 TSIG, Cloudflare, dyndns2, custom HTTPS endpoints) whenever a dynamic WAN interface (DHCP or PPPoE) changes IP address. Ze currently has no Dynamic DNS client.

Add a Dynamic DNS client plugin triggered by interface address events with secret-safe credential storage and backoff. Must go through full `/ze-spec` RESEARCH/DESIGN before implementation.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system-plugins.md` — plugin lifecycle and interface event subscriptions.
- [ ] `ai/rules/security.md` — secret handling (`ze:secret`), TLS verification, SSRF/URL validation.

## Current Behavior (MANDATORY)

**Source files to read during RESEARCH:**
- [ ] `internal/component/iface/` — address-change subscription API used by other plugins (e.g., IKE dynamic WAN, VRRP).
- [ ] `internal/plugins/dnsresolver/yang/ze-dns-resolver-conf.yang` — `service` container YANG conventions.

**Behavior to preserve:**
- Zero outbound HTTP/DNS traffic when dynamic DNS is not configured.

**Behavior to change:**
- Watch configured WAN interface(s) for IPv4/IPv6 address changes, compare against last-published address, and update configured provider(s) (starting with RFC 2136 TSIG and standard HTTPS APIs like dyndns2/Cloudflare) with exponential backoff and operational status visibility.

## Risks & Assumptions

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Provider rate-limiting or account ban on flapping WAN | repeated 429 / abuse responses | cache last-updated IP, enforce minimum update interval and exponential backoff on errors |
| R-2 | API tokens or TSIG secrets leaked in config show / logs | secrets in `show` or slog output | mark credentials `ze:secret` in YANG and never log credential fields |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Configured WAN interface acquires or changes IPv4/IPv6 address | Plugin sends update to configured DDNS provider and records success |
| AC-2 | Interface event fires with unchanged address | No redundant provider update sent |
| AC-3 | Provider returns transient error | Plugin retries with bounded exponential backoff and surfaces failure in `show` / `ze doctor` |

## Implementation Phases

1. **RESEARCH/DESIGN (not started)** — run `/ze-spec` to pick initial provider set (RFC 2136, dyndns2, Cloudflare, generic HTTPS), YANG schema under `service`, secret handling, and unit/functional tests against local mock servers.

## Known Limitations
- Skeleton only; provisional acceptance criteria and design questions to be resolved during `/ze-spec`.
