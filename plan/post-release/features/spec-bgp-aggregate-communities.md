# Spec: bgp-aggregate-communities -- the communities of an aggregate route

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Three RFCs say that an aggregate should carry its contributors' communities. Ze's feature page says that the aggregate carries none, so no advertised feature fails without this work, and it follows the first release. |
| RFC gaps | RFC1997-Aggregation-1, RFC8092-4-1 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-23 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

The route that `bgp aggregate <prefix>` makes carries no communities, whatever
its contributors carry. A peer that selects routes by community cannot tell the
aggregate from an untagged route. This was read in the code and not run.

The cause is in `internal/component/bgp/plugins/rib/aggregate.go`, in three
functions. `parseContributorAttrs` does not read the three community attributes
of a contributor. `encodeAggregateAttributes` writes none into the attributes of
the aggregate. `formatAggregateAnnounceCommand` names none in the command that
announces it to peers.

**Goal:** the aggregate carries the communities that the RFCs ask for, in the
best-change event and towards peers, and the operator can read which ones it
inherits.

### What the RFCs ask

| RFC | Text | Condition |
|-----|------|-----------|
| RFC 1997, "Aggregation" | "If a range of routes is to be aggregated and the resultant aggregates attribute section does not carry the ATOMIC_AGGREGATE attribute, then the resulting aggregate should have a COMMUNITIES path attribute which contains all communities from all of the aggregated routes." | No ATOMIC_AGGREGATE |
| RFC 4360 Section 6 | "By default if a range of routes is to be aggregated and the resultant aggregates path attributes do not carry the ATOMIC_AGGREGATE attribute, then the resulting aggregate should have an Extended Communities path attribute that contains the set union of all the Extended Communities from all of the aggregated routes." | No ATOMIC_AGGREGATE. Local configuration can override it |
| RFC 8092 Section 4 | "If a range of routes is aggregated, then the resulting aggregate should have a BGP Large Communities attribute that contains all of the BGP Large Communities attributes from all of the aggregated routes." | None |

Each "should" is in lower case. `aggregateAtomic` sets ATOMIC_AGGREGATE when a
contributor carries it or when AS numbers were left out of the AS_PATH. For
those aggregates RFC 1997 and RFC 4360 ask nothing, and RFC 8092 still asks for
the large communities.

### Open choice: NO_EXPORT and BLACKHOLE of one contributor

A union gives the whole aggregate a community that one contributor carried. Two
of them change what happens to the aggregate itself.

| Community | What the RFC says | What it leaves open |
|-----------|-------------------|---------------------|
| NO_EXPORT | RFC 1997: "All routes received carrying a communities attribute containing this value MUST NOT be advertised outside a BGP confederation boundary". Its aggregation text says "all communities" and excepts none | The rule binds a route that was received, and Ze makes the aggregate itself. With the union, one contributor keeps the whole aggregate inside the AS. Without it, Ze announces outside the AS a prefix that covers a route its sender wanted kept inside. RFC 1997 discusses neither result |
| BLACKHOLE | RFC 7999 Section 3.2: "A BGP speaker receiving an announcement tagged with the BLACKHOLE community SHOULD add the NO_ADVERTISE or NO_EXPORT community as defined in [RFC1997], or a similar community, to prevent propagation of the prefix outside the local AS." Section 3.3 asks for a blackhole prefix length "as long as possible" | RFC 7999 says nothing about aggregation. With the union, one discarded host can ask a neighbor to discard the traffic of the whole aggregate |

The design settles the choice. What FRR and BIRD do was not read yet. An agent
reads both and reports it with its source (`ai/rules/rfc-compliance.md`).

## Required Reading

- [ ] `ai/doors/system.md` - platform-wide contracts and boundaries
- [ ] `internal/component/bgp/plugins/rib/README.md` - the plugin that makes the aggregate
- [ ] `docs/architecture/plugin/rib-storage-design.md` - section "Aggregates"
  → Constraint: `bgp-rib` makes the aggregate itself, and it is in no Adj-RIB-In. The best-change event and the command for each peer both carry its attributes, so the two must agree.
- [ ] `docs/features/bgp-protocol.md` - section "Route aggregation"
  → Constraint: the page says that the aggregate carries none of the contributors' communities. This work makes that sentence wrong.
- [ ] `standards/rfc/short/rfc4360.md` - section "Aggregation (Section 6)"
  → Constraint: the summary says that Ze does not apply the union. This work makes that sentence wrong too.

## Current Behavior

**Source files read:**
- [ ] `internal/component/bgp/plugins/rib/aggregate.go` - `parseContributorAttrs` reads ORIGIN, AS_PATH, NEXT_HOP, MED, ATOMIC_AGGREGATE and the two aggregator attributes. `encodeAggregateAttributes` writes attribute types 1 to 7. `formatAggregateAnnounceCommand` writes the same facts as text.

**Behavior to preserve:**
- An aggregate whose contributors carry no communities is announced as today.
- What RFC 4271 Section 9.2.2.2 and RFC 9774 decide for the other attributes.

**Behavior to change:**
- The aggregate drops its contributors' standard, extended and large communities.

## Data Flow

### Entry Point
- An election in `bgp-rib` changes a route more specific than a configured aggregate, and the aggregate is recomputed.

### Transformation Path
1. `parseContributorAttrs` reads the attributes of each contributor.
2. The contributors become one synthesized aggregate.
3. `encodeAggregateAttributes` writes its attributes, and `formatAggregateAnnounceCommand` writes the command for each peer that is owed it.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `bgp-rib` to the reactor | the `update text` command for each peer | No |

### Integration Points
- The `update text` grammar already has keywords for the three kinds of community (`internal/component/bgp/textparse/keywords.go`).

## Wiring Test

Names are planned at skeleton and fixed at design.

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `bgp aggregate` with two contributors that carry communities | → | the three functions named in Task | name at design, a `.ci` test in `test/plugin/` |

## Acceptance Criteria

Draft at skeleton; fixed at design.

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Two contributors carry different large communities | The aggregate carries each of them once, towards peers and in the best-change event, with ATOMIC_AGGREGATE or without it |
| AC-2 | Two contributors carry different standard and extended communities, and the aggregate has no ATOMIC_AGGREGATE | The aggregate carries each of them once |
| AC-3 | The same contributors, and the aggregate has ATOMIC_AGGREGATE | The aggregate carries what the design decides, and the feature page states it |
| AC-4 | One contributor carries NO_EXPORT or BLACKHOLE | The aggregate is announced as the open choice is settled, and the feature page states it |
| AC-5 | A contributor's communities change, and nothing else does | Peers that hold the aggregate are sent the new communities |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| names at design | AC-1 to AC-5 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| name at design | `test/plugin/` | A peer receives an aggregate with its contributors' communities | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| name at design | `test/interop/scenarios/` | FRR | FRR reads the three kinds of community on the aggregate | |

## Subsystems changed

- `internal/component/bgp/plugins/rib` - the communities of an aggregate: read from the contributors, encoded, and announced

## Implementation Steps

Not written at skeleton. The open choice is settled first, at design.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `rfc-extension-not-implemented.md` | 2026-12-23 | BGP aggregate, `parseContributorAttrs`: the contributors' communities are dropped |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by the main thread: `./le test unit pkg path internal/component/bgp/plugins/rib/` and `./le go lint run scope "internal/component/bgp/plugins/rib"`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete the review gate, land the two commits
