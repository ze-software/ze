# Spec: publish-the-regenerated-command-catalog

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Release-independent publish the regenerated command catalog work; historical findings do not establish a current product defect. |
| Scope | docs |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Two published artifacts live in sibling checkouts and are regenerated from this
repository's live command registries. They cannot ride in a commit made here.
The 2026-09-08 review recorded the drift below; these counts are historical,
and the current sibling artifacts have not been compared in this reconciliation.
`checkPublishedCommandSurfaces` compares sibling publications when present, so
a command-surface change can leave those checks red until publication catches up.

| Artifact | Generator | What is stale on 2026-09-08 |
|----------|-----------|------------------------------|
| `../gh-pages/data/cli-commands.json` and the `reference/cli` and `reference/command-equivalents` pages under it | `./le site build` | 411 commands published, 463 live. Every plugin-declared command is absent: `clear bgp healthcheck`, the seven `request bgp adj-rib-in *`, `request bgp rib fastpath`, `mark-stale`, `purge-stale`, and the rest of the 52. The `column-orders` key is carried by no published entry |
| `../wiki/command-catalog.md` | `./le cli catalog update file <catalog.md>` | the same 52 commands, and `show bgp rpki` is missing the `summary` pipe alias it now declares |

`compareWebsiteCommandCatalog` and `compareWikiCommandCatalog`
(`internal/le/doc/yangcontract/command_surfaces.go`) are the two checks that report it.

**Where it came from.** `spec-daemon-backed-command-catalog` (closed 2026-09-08,
`plan/learned/007-declaration-on-the-registration.md`) made every catalog reader
derive from `registry.Registration`, so 52 plugin-declared commands and one new
key became publishable. It recorded the staleness under Known Limitations and
did not regenerate, because both writes land outside this repository's commit.

Re-establish the current drift, then regenerate both artifacts and commit them
in their own checkouts with the required permissions. Confirm both present
artifacts agree with the live catalog and `./le doc check all` reports no
drift for either file; an absent sibling checkout is not publication evidence.

**The question this spec was opened for, and its answer.** The condition recurs
on every command-surface change, and nothing scheduled the regeneration. Two
rulings now settle who does it: the site is rebuilt and published with the
weekly update, on Thomas's order, and the wiki is synced with each update
report (`ai/rules/documentation.md`). So publication does not belong to a
command-surface spec's closure. What is left to design is the consequence: the
comparison with the sibling checkouts leaves `./le doc check all`, which judges
this tree, and becomes a check the update report runs.

The tooling that finds the public pages a change reaches is
`spec-public-pages-a-change-reaches`.

### Owner publication handoff from GitHub integration

On 2026-11-16 Thomas accepted responsibility for the reviewed contribution-page publication and live confirmation left by `spec-github-development-integration`: "It's okay, I will do it. You can take my word for it and close." This supersedes the earlier conditional closure hold. It is an OWNER HANDOFF, not an observed Pages deployment or a command to an agent to push.

This spec now owns that remaining publication alongside the existing catalog work. Preserve the exact reviewed artifact and source identities. Use the source/final-byte receipt and deployment-confirmation contract in `docs/contributing/gh-pages.md`, section "Record and confirm reviewed publication bytes". If the artifact changed, obtain review of its current bytes before recording and publication. The earlier canonical render and site check covered 1118 routes; those historical results do not identify a later deployment. Record actual artifact commit, newest Pages status and changed live-route/asset checks when the owner performs publication. Keep the GitHub front-door/README proposal outside this inherited scope.

### Looking glass replay, inherited on 2026-11-19

spec-lg-peer-history-origin-search-and-named-nodes closed with its replay of
the looking glass built and recorded, and not published. This spec owns what
is left before `labs/looking-glass-graph/` shows it:

| Item | Producer | State on 2026-11-19 |
|------|----------|---------------------|
| The recording names a commit of `main` | `website/data/lg-replay.json`, written by `./le site lg-replay record`; `refuseUncommitted` (`internal/le/site/lgreplay/actions.go`) | It names `af2c9677aa`, the branch commit it was made at. The branch landed by rebase, so that commit is not an ancestor of `main`. The recorder refuses a tree with any uncommitted change, so it needs a moment when the shared checkout holds none |
| The site build refuses a recording whose commit it does not hold | `readLGReplay` (`internal/le/site/lgreplay.go`) | It refuses a recording of a dirty tree only |
| The first site build and site check with the replay block | `./le site build`, `./le site check` | Never run: the build refused on the branch for the dependency data, a cause outside the replay |

Publishing `gh-pages` stays the owner's order. The journal row is listed under
Owned journal rows.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `tree-state-claim-published-unverified` | 2026-11-19 | `website/data/lg-replay.json` names a commit that is not on `main` |

## Required Reading

### Architecture Docs
- [ ] `docs/contributing/documentation-testing.md` - what `./le doc check all` runs, and which of its findings judge this tree rather than a sibling

**Key insights:** (minimal context to resume after compaction)
- Both sibling checkouts were CLEAN on 2026-09-08, so the regeneration is the only thing that dirties them.

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `internal/le/doc/yangcontract/command_surfaces.go` - `compareWebsiteCommandCatalog` and `compareWikiCommandCatalog` compare a published file in a sibling checkout against the live registries. `Drift` runs them through `checkPublishedCommandSurfaces`

**Behavior to preserve:** (unless the user explicitly said to change it)
- Every per-command contract field the wiki carries survives a regeneration.

**Behavior to change:** (only what the user asked for)
- The two published artifacts name what the live registries hold.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- <not designed yet>

### Transformation Path
1. <not designed yet>

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| this checkout <-> `../gh-pages` and `../wiki` | a generator writes a file in another git checkout | No |

### Integration Points
- <not designed yet>

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| <not designed yet> | → | <not designed yet> | <not designed yet> |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | `./le doc check all` runs over a checkout whose command surface just changed | it names neither `../gh-pages/data/cli-commands.json` nor `../wiki/command-catalog.md` |
| AC-2 | The update report runs | It names each published catalog that differs from the live commands and the command that regenerates it, and both match once the update is published |
| AC-3 | Owner performs the inherited reviewed contribution-page publication | Record the exact approved artifact/source identity and observed Pages/live-byte confirmation, or the specific refusal requiring a fresh build/review. The 2026-11-16 owner handoff alone is never labeled deployment evidence |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| <not designed yet> | <not designed yet> | AC-1 | planned |

## Files to Modify
- <not designed yet>

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| CLI commands/flags | <not designed yet> | <not designed yet> |

### Documentation Update Checklist
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | <not designed yet> | <not designed yet> | <not designed yet> |

## Implementation Steps

1. **Phase: design** -- move the comparison with the sibling checkouts out of `./le doc check all` and into a check the update report runs

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] Current Behavior and Data Flow sections completed

### Goal Gates (MUST pass)
- [ ] AC-1 and AC-2 demonstrated
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
