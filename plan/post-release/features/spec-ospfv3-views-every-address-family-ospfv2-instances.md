# Spec: ospfv3-views-every-address-family-ospfv2-instances

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | cli |
| Priority | P3 |
| Subsystem | ospf |
| Release reason | OSPF ships Experimental in the first release under the owner's scope rule, so this is post-release work. |
| RFC gaps | RFC6549-3.2-1, RFC6549-3.2-2 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-17 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Source: `spec-ospfv3-views-every-address-family` (closed 2026-11-15; its design is in
`docs/architecture/ospf/ospf-ext-15-multi-af.md`), which
fixes the same shape for OSPFv3 address families and leaves OSPFv2 instances
to this spec (its Known Limitations).

OSPFv2 runs one engine per configured Instance ID (RFC 6549):
`instanceManager` (`internal/plugins/ospf/multi_instance.go`) holds the base
(Instance 0) engine and one more per non-zero Instance ID. `show ospf instance`
lists them all (`instanceSnapshot`), but every other OSPFv2 view in the
`OnExecuteCommand` switch of `internal/plugins/ospf/register.go`
(`show ospf neighbor`, `interface`, `database` and its subviews, `route`,
`spf`, `border-routers`, `virtual-links`, `te-database`, `graceful-restart`,
`segment-routing`, the detail views) reads `eng`, the base engine. A non-zero
instance's adjacencies, LSDB and routes have no view, the same defect the
source spec fixes for OSPFv3.

The fix follows the source spec's design: each view answers for every running
instance with rows tagged by `instance-id`, and a typed keyword narrows it to
one; the source spec's Key Design Decisions carry the reasoning. Design starts
when this spec moves to `design`.

**Second part, added 2026-12-17: the table each OSPFv2 instance installs into
(RFC 6549 Section 3.2).** The section reads: Instance ID 1, "Base IPv4
Multicast Instance - This IPv4 instance corresponds to the separate IPv4
routing table used for the Reverse Path Forwarding (RPF) checking performed on
IPv4 multicast traffic."; Instance ID 2, "Base IPv4 In-band Management
Instance - This IPv4 instance corresponds to a separate IPv4 routing table used
for network management applications." Ze installs every OSPFv2 engine's SPF
routes into `ipv4/unicast` whatever its Instance ID: `engine.installFamily`
(`internal/plugins/ospf/multiaf.go`) returns `family.IPv4Unicast` for the
OSPFv2 codec, and `spf_wiring.go` hands that family to the Loc-RIB installer.
An Instance ID 1 or 2 instance's routes therefore steer unicast forwarding. The
requirement rows are `RFC6549-3.2-1` and `RFC6549-3.2-2`
(`standards/rfc/short/rfc6549.md`, both `{gap}`), and the defect is the
2026-12-17 row of `plan/journal/rfc-extension-not-implemented.md`. Found by the
design judge of `spec-show-rib-7-ospf`, whose `show rib ospf` rows report the
family each route is actually installed into, so they follow this fix with no
change of their own. The fix needs a design of its own for the two tables
before any install change: where the IPv4 multicast RPF table lives (the
`ipv4/multicast` family the RFC 5838 OSPFv3 IPv4-multicast address family
already installs into is the candidate to extend), what the in-band management
table is (a named routing table, a VRF, or a Loc-RIB table), and which consumer
reads each. Instance IDs 3 to 127 are Private Use, whose semantics the local
administrator defines, so they keep the unicast table unless that design
decides otherwise.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/ospf/ospf-ext-12-multi-instance.md` - [fill during design]
  → Decision: [fill during design]
- [ ] `standards/rfc/full/rfc6549.txt` Section 3.2, and `standards/rfc/short/rfc6549.md` rows `RFC6549-3.2-1`, `RFC6549-3.2-2` - the second part
  → Constraint: Instance ID 1 routes belong in the separate IPv4 multicast RPF table and Instance ID 2 routes in a separate management table, never in the unicast table

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/ospf/multi_instance.go` - `instanceManager`, `engineFor`, `instanceSnapshot`
- [ ] `internal/plugins/ospf/register.go` - the OSPFv2 view arms read `eng`

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- [Where data enters: wire bytes, API command, config, plugin message]

### Transformation Path
1. [fill during design]

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Daemon ↔ OSPF plugin | [fill during design] | No |

### Integration Points
- [fill during design]

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | [fill during design] | | | | unvalidated |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| [fill during design] | → | [fill during design] | [fill during design] |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | [fill during design] | [fill during design] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| [fill during design] | `internal/plugins/ospf/` | | |

## Files to Modify
- `internal/plugins/ospf/register.go` - [fill during design]

## Implementation Steps

1. [fill during design]

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `view-reads-one-instance-of-several.md` | 2026-11-02 | OSPFv2 views read only the base instance |
| `rfc-extension-not-implemented.md` | 2026-12-17 | OSPFv2 instances 1 and 2 install into the unicast table |

## Checklist

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] The targeted tests pass: the OSPF package tests, `./le test ospf` for the changed `.ci`, and `./le verify changed` over the closing commits
