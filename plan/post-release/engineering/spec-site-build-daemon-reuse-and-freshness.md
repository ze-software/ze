# Spec: site-build-daemon-reuse-and-freshness

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Website build tooling optimization (daemon reuse keyed by commit for catalog/YANG generation and moving feature-freshness out of `./le site build` to CI and `./le feature check`); changes no shipped binary and belongs post-release. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-29 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

A skeleton: the Task and the existing mechanisms are written. Every other section waits for the design.

## Task

Record and implement Thomas's 2026-12-29 ruling (`plan/records/ruling-2026-12-29-handover-decisions.md`, item 9):

1. **Daemon reuse keyed by commit:** `./le site build` currently compiles a fresh `ze` daemon from the working tree (`liveDaemon` in `internal/le/site/build.go`) inside `refreshNativeSurfaces` on every full build before calling `publishCommandCatalog` and `publishYANGConfigTree`. Reuse a cached `ze` daemon keyed by commit (`HEAD`) so a build compiles only when `HEAD` changes.
2. **Move feature-freshness out of `./le site build`:** `runBuild` (`internal/le/site/actions.go`) runs `freshness` / `feature.StaleSupported` (`internal/le/site/freshness.go`) before every full build. Move that freshness check out of `./le site build` to CI and `./le feature check`.

3. **Three accidental costs of the same build (added 2026-12-30, not part of the ruling):** each can go without giving anything up.

| Cost | State of the evidence |
|------|-----------------------|
| The artifact is copied out and then back over itself | Read at the producers: when the output directory is the last published artifact, `snapshotArtifact` copies it out and `seedArtifact` copies it back (`internal/le/site/build.go`). An analysis measured the artifact at 158 MB |
| Repository activity is measured a second time, for a talk that is frozen | Read at the producer: `refreshTalks` (`internal/le/site/talks.go`) measures the activity of `linx-2026-06` again on each call, for a window that always ends on 11 June 2026. That the build measures activity once more for its own page is an analysis agent's reading |
| Every page is written about three times, where about 7 of 1,107 change | An analysis agent's reading, not checked. Count the writes of one build first |

Note: `plan/release/validation/spec-site-rfc-recorded-data.md` (currently on hold by Thomas's choice) cited the previous freshness placement as "decision 3" in its design notes; reconcile that reference if `spec-site-rfc-recorded-data.md` is picked up later.

## Required Reading

### Architecture Docs
- [ ] `website/AI.md` - owner rulings and build structure for `website/`
- [ ] `docs/contributing/gh-pages.md` - full vs producer `./le site build` workflow
- [ ] `docs/contributing/feature-maturity.md` - `StaleSupported` and `./le feature check`
- [ ] `plan/records/ruling-2026-12-29-handover-decisions.md` - Thomas's 2026-12-29 ruling (item 9)

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/site/build.go` - `refreshNativeSurfaces` builds a `ze` daemon (`liveDaemon`) and runs `publishCommandCatalog` and `publishYANGConfigTree`.
- [ ] `internal/le/site/actions.go` - `runBuild` invokes `freshness(..., feature.StaleSupported)` on every full site build.
- [ ] `internal/le/site/freshness.go` - warns and optionally refreshes stale supported feature run records before build.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Native surface refresh | `internal/le/site/build.go` `refreshNativeSurfaces`, `liveDaemon` | Compiles `ze` daemon from the working tree on each full build | replaces: key daemon binary reuse by `HEAD` commit |
| Pre-build freshness pass | `internal/le/site/actions.go` `runBuild`, `internal/le/site/freshness.go` `freshness` | Runs `feature.StaleSupported` before every full build | replaces/moves: drop from `./le site build`; run in CI and `./le feature check` |
| Feature staleness checker | `internal/le/feature/staleness.go` `StaleSupported` | Computes stale supported feature run records via git | extends: invoked by `./le feature check` and CI rather than site builds |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- (fill during design)

### Transformation Path
1. (fill during design)

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| (fill during design) | | |
