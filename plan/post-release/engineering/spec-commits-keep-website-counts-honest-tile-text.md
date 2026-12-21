# Spec: commits-keep-website-counts-honest-tile-text

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Website tooling: it changes where the text of the homepage countdown tiles comes from and changes no shipped binary, so the release-scope rule (`ai/META-DECISIONS.md`, "Goal and scope") files it after the release. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

A skeleton: the Task, the mechanisms that exist and the open question are
written. Every other section waits for the design.

## Task

Each component tile of the homepage countdown shows two texts that a person
writes by hand in `website/data/release-components.json`: `capabilities`, a list
of what the component does, and `limitations`, one line on what it does not do.
The feature declarations under `features/` state the same facts for each
feature, and nothing compares the two. A feature can gain a scope gap, or lose
one, while the tile goes on saying what it said before.

Decide where the two texts come from, so that a tile cannot contradict the
declarations of its component, and build that.

This item was the sixth of the request behind
spec-commits-keep-website-counts-honest. That spec evaluated it and left it out
(its Choice C-2): it checks what a commit adds, and this changes what the
website says.

### Open question

`website/AI.md`, "Owner rulings", holds the ruling of 2026-12-17 on the
countdown panel: it includes "implemented capabilities, known limits, indexed
feature/test/interop coverage", so that a reader can decide whether Ze does what
they need. It does not say whether the wording of the first two may be generated.

The two sources differ in form. A capability in the catalogue is one short
phrase, such as "Route-based XFRM interfaces and dynamic WAN address tracking".
A `Description` is prose, and one component has many features. Three answers are
possible, and none is chosen:

1. Generate both texts from the declarations. The wording of the tiles changes.
2. Generate `limitations` alone, from `Scope gaps`, and keep `capabilities`
   hand-written.
3. Keep both hand-written, and have a check refuse a text that a changed
   declaration may have made wrong.

Before Thomas is asked, the design reads every ruling of `website/AI.md` that
fixes wording on this section, and shows him the tiles of two components as each
answer would render them.

## Required Reading

### Architecture Docs
- [ ] `website/AI.md` - the owner rulings on the countdown panel and on website wording
  → Constraint: the panel shows implemented capabilities and known limits, and never spec titles.
- [ ] `docs/contributing/gh-pages.md` - "Homepage countdown to the first release", which describes the catalogue
- [ ] `docs/contributing/feature-maturity.md` - the declarations, and the surfaces that derive from them

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/site/components/components.go` - the catalogue holds the two texts as written.
- [ ] `internal/le/site/home_release_view.go` - `releaseViewCells` copies them into the cell.
- [ ] `internal/le/feature/declaration.go` - a declaration holds a Description and its Scope gaps.

## Existing Mechanisms (MANDATORY)

Each row was read at the named symbol on 2026-12-21. How a design uses them is
not decided here.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The component catalogue | `internal/le/site/components/components.go` `Component`, `Parse` | Holds `summary`, `capabilities` and `limitations` for each component, as written | to decide: it is the hand-written copy |
| The tile renderer | `internal/le/site/home_release_view.go` `releaseViewCells` | Copies the two texts into the cell, and `data/release-history.json` publishes them | to decide: it is where a derived text would enter |
| Features of a component | `internal/le/site/home_release.go` `collectReleaseFeatures` | Indexes the declarations by `Subsystem`, for the counts the tile shows beside the two texts | to decide: it already holds the declarations a derived text would read |
| The declarations | `internal/le/feature/declaration.go` `Declaration` | `Description` is prose, and `ScopeGaps` lists what a partial feature lacks | to decide: `ScopeGaps` answers the question `limitations` answers |
| Site feature cards | `internal/le/feature/render.go` `CardMaturity` | Derives a card's state from the declarations it names. The card's own bullets stay hand-written in `website/data/features.json` | to decide: the nearest precedent, and it derives the state, not the wording |
| Test of the tiles | `internal/le/site/home_release_rulings_test.go` `TestReleaseCellsCarryOverlayDataThroughHistoryMarkers` | Requires a summary and at least one capability for each release component, and refuses a capability that mentions VPP | to decide: a derived text must still meet it |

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

(fill during design)

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| (fill during design) | → | | |

## Acceptance Criteria

(fill during design, once the open question is answered)

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| (fill during design) | | |

## Subsystems changed

- `internal/le/site/components` - the reader of the catalogue that holds the two texts. The design adds the directories its answer needs

### Integration Checklist

(fill during design)

### Documentation Update Checklist (BLOCKING)

(fill during design)

## Implementation Steps

(fill during design)

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] The targeted tests pass, run by the main thread: `./le test unit pkg path internal/le/site/`
