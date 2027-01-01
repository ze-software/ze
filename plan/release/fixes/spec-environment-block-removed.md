# Spec: environment-block-removed

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | config |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | It changes configuration that people will have written. Before the first release the old place can go without a migration |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Move every setting out of the `environment { ... }` configuration block into the block that owns it, and remove the block.

Thomas ruled on 2027-01-01 that the block is legacy and is to be removed (`plan/records/ruling-environment-block-is-legacy.md`). The same day he agreed that the removal is first-release work, with this spec as its owner.

What an operator sees, with SSH as the example. The new place shown here is a proposal, not a decision:

- Before: `environment { ssh { idle-timeout 900; } }`
- After: `system { ssh { idle-timeout 900; } }`, and `environment { ... }` is refused as an unknown block

What the block holds on 2027-01-01, from the YANG modules that define or augment it:

| Defined in | Settings |
|------------|----------|
| `internal/component/hub/yang/ze-hub-conf.yang` | `daemon`, `backup`, `pprof`, `flight-recorder`, `hide-version`, `chaos`, `cli`, `exabgp` |
| `internal/component/bgp/yang/ze-bgp-conf.yang` | `bgp`, `reactor` |
| `internal/component/bgp/plugins/bmp/yang/ze-bmp-conf.yang` | `bmp` |
| The `yang` directory of each of `internal/component/ssh`, `web`, `mcp`, `gnmi`, `lg`, `mtu`, `l2tp` | `ssh`, `web`, `mcp`, `gnmi`, `looking-glass`, `mtu`, `l2tp` |
| `internal/component/api/yang`, with its `rest` and `grpc` modules | `api-server` |
| `internal/plugins/ntp/yang/ze-ntp-conf.yang` | `ntp` |

The design has to settle:

- The new place of each setting. Thomas said "probably under system" for SSH. He has not ruled on the others.
- The name of each environment variable and option. They come from the path of the setting, so a move can rename them.
- The listeners, the source access rules and the lockout guard, which may read service settings by their path.
- How a router that already stores an `environment` block starts after the change.

No alias and no second place is kept, because Ze is before its first release. Every configuration in the repository that uses the block is converted in the same work: the tests, the examples, the documentation and the website.

Related: `plan/post-release/features/spec-commit-monitored.md` puts `heartbeat` under `system ssh`. Whichever of the two lands second joins the block that the first one made.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/config/environment-block.md` - what the block holds, and the priority of its sources
  → Constraint: a command-line option wins over the environment, then the configuration, then the YANG default. The move keeps that order.
- [ ] `docs/architecture/config/environment.md` - "Design decisions"
  → Decision: no setting is added to the block, and the block is removed (Thomas, 2027-01-01).

## Current Behavior (MANDATORY)

**Source files read:** design has not started. The table in the Task comes from a search of the YANG modules for the block and its augments.
- [ ] `internal/component/hub/yang/ze-hub-conf.yang` - defines the `environment` container that the other modules augment

**Behavior to preserve:**
- Each setting keeps its meaning, its range and its default.
- Each setting can still be set from the environment and from the command line.

**Behavior to change:**
- The place of each setting in the configuration.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Settings from a configuration path | `internal/component/config/config_path_override.go` `LookupCLIConfigFlag`, `ApplyConfigPathOverrides` | Derives an option and a variable from the path of a setting | Extends: the moved settings use it |
| Settings of the block written to the environment at start | `docs/architecture/config/environment-block.md`, `config.ApplyEnvConfig` | Writes each leaf of the block to its variable, unless an option or a variable is already set | To be settled in design: its source block goes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration file, `set` in the editor, an environment variable, or a command-line option

### Transformation Path
1. To be traced in design for each setting: the YANG path, the code that reads it, and when a change takes effect

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Configuration ↔ each service | The path of the setting | No |

### Integration Points
- To be named in design

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The table in the Task names every setting of the block | A search of the YANG modules on 2027-01-01 | A setting loses its place | Design lists the block from the loaded schema | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | An access rule or a listener is still looked up at the old path, so a service opens with a default | A service answers where the configuration refuses it | Design names every reader by path, and a test covers each service |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A configuration with an `environment` block | → | the schema check at load | `test/parse/environment-block-refused.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Each setting of the Task's table, written in its new place | It has the effect that it has today, from the configuration, the environment and the command line | Its meaning, range and default, because only its place changes |
| AC-2 | A configuration that holds `environment { ... }` | It is refused, and the message names the new place of each setting found | none: no second place is kept before the first release |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestEnvironmentBlockIsGone` | The loaded schema has no `environment` block | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `environment-block-refused` | `test/parse/environment-block-refused.ci` | An operator loads an old configuration and is told where each setting goes | |

## Subsystems changed
- `internal/component/config` - the settings that the block writes to the environment
- `internal/component/hub` - the definition of the block
- `internal/component/ssh` - the first service to move. Design adds every other owner from the Task's table

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Each module in the Task's table |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md`, `docs/architecture/config/environment-block.md` |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the failing refusal test. Design writes the later phases, one for each owner

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1 and AC-2 demonstrated
- [ ] The targeted tests pass: `./le test unit config` and `./le test functional parse`, and the tests of each service that moves

### TDD
- [ ] Tests written
- [ ] Tests FAIL (output pasted)
- [ ] Tests PASS (output pasted)
