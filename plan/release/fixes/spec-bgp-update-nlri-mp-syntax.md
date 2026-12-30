# Spec: bgp-update-nlri-mp-syntax

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | cli |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Changes config, command, and received-event syntax (`update hex`/`b64`, static config `update { nlri / mp }`, and received UPDATE event text) to match `update text`'s `nlri` / `mp <family>` grammar (Option A); syntax must settle before the first release. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-29 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

A skeleton: the Task, the mechanisms that exist and the scope of Thomas's
2026-12-29 ruling are written. Every other section waits for the design.

## Task

On 2026-12-29, Thomas chose Option A (`plan/records/ruling-2026-12-29-handover-decisions.md`, item 7: `"Option A is the right one. An NLRI is a shortcut for MP IPv4/unicast."`): every surface should adopt the `(nlri | mp <family>)` grammar that `update text` already uses, where bare `nlri` defaults to IPv4 unicast without parsing a family and `mp <family>` names every other family (and `mp ipv4/unicast` for explicit IPv6 next-hop RFC 8950 announces).

Three surfaces still use the older `nlri <family> add ...` form and must be unified onto Option A:

1. **`update hex` and `update b64`** (`internal/component/bgp/plugins/cmd/update/update_wire.go`): accept `nlri add/del` (no family token) for IPv4 unicast and `mp <family> add/del` for other families (and explicit IPv6 next-hop RFC 8950), refusing `nlri <family>` by name as `update text` does.
2. **Static route config `update { ... }`** (`internal/component/bgp/yang/ze-bgp-conf.yang`, `internal/component/bgp/config/bgp_routes.go`, `internal/component/bgp/nlriconfig/`): replace `nlri { <family> add ... }` with `nlri { add ... }` for IPv4 unicast and `mp <family> { add ... }` for other families, converting all in-repo configs directly (pre-release rule, no migration path).
3. **Received UPDATE event text** (`internal/component/bgp/format/text_human.go`): emit `nlri add/del` for IPv4 unicast and `mp <family> add/del` for other families, and update all event consumers (plugins, ExaBGP bridge, tests, and docs).

Also add an explicit end-to-end wire test proving `update text next-hop self nlri add <prefix>` (and `update hex`/`b64 nhop set self nlri add <bytes>`) resolving to an IPv6 local address emits `MP_REACH_NLRI` under RFC 8950.

Added 2026-12-30 from the RFC summary review: no interop scenario configures
`session capability nexthop` (capability 5), so no other implementation has shown
that it accepts what that wire test asserts. The design adds one FRR scenario over
an IPv6 session with the capability negotiated for `ipv4/unicast`:

- FRR installs an IPv4 route from Ze through Ze's IPv6 address.
- Ze installs an IPv4 route from FRR through FRR's IPv6 address.
- With the capability removed on one side, neither route is exchanged.

Read FRR's source for the capability and the next-hop check before writing the
steps (a research agent reads it, never the author of the scenario).

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `test-type-not-backfilled.md` | 2026-12-30 | BGP extended next hop: no interop scenario configures `nexthop` |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/api/update-syntax.md` - current unified text syntax vs config and received examples
- [ ] `docs/architecture/api/text-format.md` - received UPDATE event text format
- [ ] `docs/architecture/api/commands.md` - wire UPDATE command registrations and syntax rules
- [ ] `docs/guide/route-injection.md` - operator guide examples for `text`, `hex`, and `b64`
- [ ] `plan/records/ruling-2026-12-29-handover-decisions.md` - Thomas's 2026-12-29 Option A ruling

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/plugins/cmd/update/update_wire.go` - `ParseUpdateWire` / `parseWireNLRISection` require `nlri <family>` after `nlri` for hex/b64.
- [ ] `internal/component/bgp/plugins/cmd/update/update_text_nlri.go` - `parseLegacySection` / `parseMPSection` implement Option A (`nlri` for IPv4 unicast, `mp <family>` for MP-BGP / RFC 8950).
- [ ] `internal/component/bgp/config/bgp_routes.go` - `extractRoutesFromUpdateBlock` reads `nlri` list entries keyed by family name in `update { nlri { <family> add ... } }`.
- [ ] `internal/component/bgp/format/text_human.go` - `appendTextFamilyNLRIs` formats every family as `nlri <fam> add/del ...`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Wire UPDATE parser | `internal/component/bgp/plugins/cmd/update/update_wire.go` `ParseUpdateWire`, `parseWireNLRISection` | Parses `nlri <family> [addpath] add/del ...` for `hex` and `b64` | extends/replaces: align section dispatch onto `nlri` (IPv4 unicast) and `mp <family>` |
| Text UPDATE NLRI parser | `internal/component/bgp/plugins/cmd/update/update_text_nlri.go` `parseLegacySection`, `parseMPSection` | Implements `(nlri \| mp <family>)` with `next-hop self` deferred to reactor | extends: shares grammar model with `hex`/`b64`; add end-to-end `next-hop self` test |
| Config `update` block parser | `internal/component/bgp/config/bgp_routes.go` `extractRoutesFromUpdateBlock` | Reads `update { nlri { <family> ... } }` from YANG | replaces: update YANG + parser to `nlri { add ... }` and `mp <family> { add ... }` |
| Human received UPDATE formatter | `internal/component/bgp/format/text_human.go` `appendTextFamilyNLRIs` | Renders `nlri <fam> add/del ...` for all families | replaces: render `nlri add/del` for IPv4 unicast and `mp <fam> add/del` otherwise |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- (fill during design)

### Transformation Path
1. (fill during design)

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| (fill during design) | | |

### Integration Points
- (fill during design)

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| (fill during design) | | | | |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| (fill during design) | → | | |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Ze and FRR hold an IPv6 session with capability 5 negotiated for `ipv4/unicast`, and each announces an IPv4 route (added 2026-12-30; the ACs of the three surfaces wait for the design) | Each router installs the other's route through the other's IPv6 address. With the capability removed on one side, neither route is exchanged and the session stays Established | (fill during design) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| (fill during design) | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| (fill during design) | `test/plugin/` | | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| (name at design time) | `test/interop/scenarios/` | FRR | AC-1 | |

## Subsystems changed
- `internal/component/bgp/plugins/cmd/update` - the `hex` and `b64` grammar
- `internal/component/bgp/config` - the static route `update` block
- `internal/component/bgp/nlriconfig` - the static route rows
- `internal/component/bgp/yang` - the static route schema
- `internal/component/bgp/format` - the received UPDATE event text
- `test/interop/scenarios` - the scenario of AC-1
- `internal/le/interoplab/bgp` - the checker of AC-1

## Implementation Steps

1. (fill during design)

## Checklist

### Goal Gates (MUST pass)
- [ ] `./le test unit pkg path` over each changed package, and `./le test integration interop` selecting the scenario of AC-1

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
