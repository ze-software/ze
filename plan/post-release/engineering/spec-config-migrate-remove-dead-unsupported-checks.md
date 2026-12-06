# Spec: remove unreachable ExaBGP unsupported-feature checks from `ze config migrate`

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | Post-release dead-code cleanup; ExaBGP capability warnings already live in `ze exabgp migrate` (`internal/exabgp/migration/migrate_unimplemented.go`), and `ze config migrate` is Ze-to-Ze schema migration whose YANG parser refuses `capability.multi-session`, `capability.operational`, and peer-level `operational` blocks before `findUnsupportedFeatures` can ever run. |
| Scope | config |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-06 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

`findUnsupportedFeatures` and `checkUnsupportedInPeerTree` (`internal/component/config/cli/cmd_migrate.go:270,282`) inspect `result.Tree` (the already-migrated Ze config tree) for `capability.multi-session`, `capability.operational`, and a peer-level `operational` block. None of those nodes exist in Ze's YANG schema or in the output of `migration.Migrate`, so all three branches are unreachable dead code; ExaBGP capability warnings belong to `ze exabgp migrate` (`internal/exabgp/migration/migrate_unimplemented.go`, completed under `spec-exabgp-bridge-refuses-untranslated` AC-4).

Confirm no third caller or config route can supply a peer-level `operational` block to `ze config migrate`, then remove `findUnsupportedFeatures` and `checkUnsupportedInPeerTree` (or rewire if a live Ze-to-Ze case exists) with unit tests covering `configMigrateBytes`.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/config/deprecated-options.md` - verify no stale warning claim remains
- [ ] `docs/exabgp/exabgp-migration.md` - ExaBGP migration owns ExaBGP capability warnings

### RFC Summaries (Scope: protocol)
Not applicable. Scope is `config`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/config/cli/cmd_migrate.go` - `findUnsupportedFeatures` (`:270`), `checkUnsupportedInPeerTree` (`:282`), called from `configMigrateBytes` (`:380`) on `result.Tree`.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze config migrate` (`configMigrateBytes`, `internal/component/config/cli/cmd_migrate.go:335`).

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No Ze-to-Ze migration input can produce `capability.multi-session`, `capability.operational`, or a peer-level `operational` container | `plan/journal/check-cannot-see-the-change-it-looks-for.md` (2026-09-06) | Keep and test the live branch instead of deleting it | Check `config.MigrationSchema()` for all three nodes | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | An older Ze config migration rule emits one of those nodes | Unit test over `MigrationSchema()` | Verify before deleting |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | `ze config migrate` on a Ze config | Dead unreachable `findUnsupportedFeatures` / `checkUnsupportedInPeerTree` branches are removed (or wired to a proven live input) and covered by unit tests |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestConfigMigrateRemovesDeadUnsupportedChecks` | `internal/component/config/cli/cmd_migrate_test.go` | AC-1 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N-A | no numeric input | N/A | N/A | N/A |

## Files to Modify
- `internal/component/config/cli/cmd_migrate.go`

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `check-cannot-see-the-change-it-looks-for.md` | 2026-09-06 | `findUnsupportedFeatures` and `checkUnsupportedInPeerTree` (`internal/component/config/cli/cmd_migrate.go:270,282`) |
