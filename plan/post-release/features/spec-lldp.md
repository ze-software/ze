# Spec: lldp

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Adds IEEE 802.1AB Link Layer Discovery Protocol (LLDP) neighbor discovery and advertisement (`service lldp`), absent from the supported release. |
| Depends | - |
| Phase | - |
| Updated | 2026-12-04 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file
2. `ai/rules/planning.md`
3. `ai/doors/system-plugins.md`
4. `ai/doors/forwarding.md`

## Task

**Feature skeleton — full design not started.**

Reported in GitHub issue #52 during real VyOS 2026.03 router migration: VyOS `service lldp` advertises router identity (chassis ID, port ID, system name, management address) and collects Link Layer Discovery Protocol (IEEE 802.1AB) neighbor tables on Ethernet interfaces. Ze currently has no LLDP plugin.

Add a native Go LLDP plugin (`internal/plugins/lldp/`) supporting receive and transmit on configured interfaces, `show lldp neighbors`, and `ze doctor` capability checks. Must go through full `/ze-spec` RESEARCH/DESIGN before implementation.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system-plugins.md` — plugin registration, raw-socket privilege checks, and CLI verb registration.
- [ ] `internal/plugins/vrrp/transport/` — Linux AF_PACKET / raw-socket handling and `CAP_NET_RAW` diagnostics precedent.

### Standards (MUST for protocol work)
- [ ] IEEE 802.1AB-2016 (LLDP) — EtherType `0x88CC`, destination MAC `01:80:C2:00:00:0E`, mandatory TLVs (Chassis ID, Port ID, TTL, End of LLDPDU), optional TLVs (Port Description, System Name, System Description, System Capabilities, Management Address).

## Current Behavior (MANDATORY)

**Source files to read during RESEARCH:**
- [ ] `internal/component/iface/` — interface enumeration, MAC/MTU/description lookup, link up/down watch.
- [ ] `internal/component/config/system/` — hostname / system description source.

**Behavior to preserve:**
- No raw L2 sockets opened when `service lldp` is disabled or unconfigured.

**Behavior to change:**
- Open AF_PACKET sockets filtered on EtherType `0x88CC` on configured interfaces, transmit periodic LLDPDUs (and TTL=0 shutdown frames on disable/stop), parse received LLDPDUs into an expiring neighbor table, and expose `show lldp neighbors`.

## Risks & Assumptions

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Malformed or adversarial TLV lengths cause panic or OOM | fuzzer crash / memory spike | bounds-check every TLV header/value, cap neighbor table size per interface, fuzz the decoder |
| R-2 | Missing `CAP_NET_RAW` on unprivileged daemon | silent receive failure | surface dedicated `doctor-lldp-raw-socket` diagnostic |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | LLDP enabled on interface `eth0` | Transmits IEEE 802.1AB LLDPDUs with mandatory TLVs and system name/management address |
| AC-2 | Valid LLDPDU received on `eth0` | Neighbor recorded and shown by `show lldp neighbors`; expires when TTL elapses or TTL=0 received |
| AC-3 | Malformed/truncated LLDPDU received | Discarded safely, counted in error stats, no crash |

## Implementation Phases

1. **RESEARCH/DESIGN (not started)** — run `/ze-spec` to define YANG schema, TLV codec + fuzz tests, per-interface AF_PACKET loop, neighbor table limits, `show lldp` commands, and QEMU interop test against `lldpd`.

## Known Limitations
- Skeleton only; provisional acceptance criteria and design questions to be resolved during `/ze-spec`.
