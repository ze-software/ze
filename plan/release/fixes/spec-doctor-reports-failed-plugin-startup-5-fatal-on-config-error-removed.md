# Spec: doctor-reports-failed-plugin-startup-5-fatal-on-config-error-removed

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | A registration field that decides nothing must not stay in the tree: a plugin author who sets `FatalOnConfigError` after child 1 would believe a refused configuration stops ze by that flag, when the operator's `mandatory` value is the only decider. |
| RFC gaps | - |
| Depends | spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot |
| Phase | Child 5 of the set `plan/release/fixes/spec-doctor-reports-failed-plugin-startup.md`, split from child 1 on 2026-11-30. Design written. Not ready for the judge: `## Design documents` owes one row per derived page and decision row (`./le spec design check`) |
| Handoff | - |
| Updated | 2026-11-30 |

## Task

Remove the registration flag `FatalOnConfigError` once nothing reads it.

Child 1 of this set
(`plan/release/fixes/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md`)
makes the operator's `plugin { mandatory { } }` value the only decider of a
plugin's failure at start and deletes the flag's one reader,
`configRefusalIsFatal`. From then on the field
`registry.Registration.FatalOnConfigError`, its lookup
`registry.IsFatalOnConfigError` and the six registrations that set it are
dead. This child deletes them, with the comments and the pages that still
describe the flag, so the tree states one rule. The ruling it follows is
`plan/records/ruling-essential-services-hold-boot.md` (requirement 10: the
value decides, not what the plugin is).

The goal: no declaration in the tree says a plugin's configuration refusal
stops ze, and each of the six plugins that said so still refuses the boot
when it refuses its configuration, because its `mandatory` default is `yes`.

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-essential-services-hold-boot.md` - the ruling
  → Decision: requirement 10 replaces requirement 3: what a plugin is no longer decides, so a per-plugin flag has no meaning left.
- [ ] `ai/rules/no-layering.md`
  → Constraint: the replaced decider is deleted, never kept beside the value. Child 1 deletes the reader; this child deletes what the reader read.
- [ ] `ai/doors/system.md`, `ai/doors/plugin-infra.md`, `ai/doors/bgp-engine.md`, `ai/doors/bgp-plugins.md`, `ai/doors/le-tooling.md`
  → Constraint: a registration field is read by every plugin's `register.go`; removing one is a compile-time change in each package that sets it, and no central list is edited.
  → Constraint: an untagged package test does not link BGP, so the tests of the six plugins run under `ze_bgp`.

**Key insights:**
- Six registrations set the flag, and one function read it. A search finds no other reader.
- The behaviour the flag bought (a BGP configuration refusal never yields a running ze without BGP) is kept by the default `yes` of child 4 and the decision of child 1, for every plugin and not only these six.

## Current Behavior

**Source files read:**
- [ ] `internal/component/plugin/registry/registry.go` - the field `Registration.FatalOnConfigError` and its doc comment ("Set by BGP because an invalid BGP config should not silently produce a running ze with no BGP"), and the lookup `IsFatalOnConfigError`.
- [ ] `internal/component/plugin/server/startup.go` - `configRefusalIsFatal`, the one caller of `IsFatalOnConfigError`; child 1 deletes it.

A search of `internal/`, `pkg/` and `cmd/` for `FatalOnConfigError` on
2026-11-30 finds, outside tests: the field and the lookup in the registry;
the one call in `startup.go`; a setting in the `register.go` of
`internal/component/bgp/plugin` and of the BGP plugins `filter_modify`, `gr`,
`llnh`, `rpki` and `rs`; comments that cite the flag in `gr` (two) and `llnh`
(one); and a comment in `internal/test/plugins/optionalboot` saying the test
plugin does not set it. In tests it is named by `filter_modify`, `gr` and `rs`
(their config-refusal tests), by `optionalboot`, and by two plugin server
tests that child 1 converts. The pages that name it are
`docs/architecture/plugin/plugin-system.md` (the registration field table),
`docs/architecture/plugin/plugin-relationships.md` (the BGP row),
`docs/architecture/api/architecture.md` (a source anchor),
`docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`
and `docs/functional-tests.md`.

**Behavior to preserve:**
- Each of the six plugins refuses a configuration it cannot serve at Stage 2, with the same message.
- A refused configuration of any of them at boot stops ze from starting in service, through its `mandatory` value (child 1, AC-3).

**Behavior to change:**
- None a user sees. A plugin author can no longer set the flag.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Config-refusal flag | `registry.Registration.FatalOnConfigError`, `registry.IsFatalOnConfigError` | Before child 1, made a compiled-in plugin's Stage 2 refusal stop ze; after it, read by nothing | Replaces: deleted, with the six settings. The `mandatory` value of children 4 and 1 is what replaced it |
| The registration's default | The `mandatory` default of `registry.Registration` (child 4) | Declares `yes` for every plugin of the tree | Does not apply: the six plugins already declare `yes`; nothing is added to their registrations in place of the flag |
| Config refusal at Stage 2 | Each plugin's `OnConfigure` callback | Refuses a configuration the plugin cannot serve | Does not apply: untouched |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | A field leaves `registry.Registration` and each package that set it drops its own line; no list elsewhere names the six plugins |

## Data Flow

No data moves differently. Before this child a registration carries a boolean
nothing reads; after it the boolean does not exist.

### Entry Point
- A compiled-in plugin's `registry.Register` call from `init()`.

### Transformation Path
1. Each of the six plugins hands the registry a registration without the flag.
2. At boot the plugin server resolves the plugin's `mandatory` value (child 1) from the registration's default (child 4); nothing asks the registry for a config-refusal flag.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin package ↔ registry | The registration value handed over at `init()` | No |

### Integration Points
- `registry.Registration` - one field fewer.

### Changed-Wire Census

No wire changes: `FatalOnConfigError` is a field of the in-process
`registry.Registration` and was never part of the Stage 1 declaration
(`rpc.DeclareRegistrationInput` holds no such field, read on 2026-11-30), so
no external plugin, script or fixture writes or reads it.

## Risks & Assumptions

| ID | Kind | Statement | Early signal | Mitigation or validation |
|----|------|-----------|--------------|--------------------------|
| A-1 | Assumption | Child 1 has landed, so `configRefusalIsFatal` is gone and nothing reads the flag | A compile error in `internal/component/plugin/server` naming `IsFatalOnConfigError` | The Depends row; the implementation searches for a reader before it deletes |
| R-1 | Risk | A config-refusal test of `filter_modify`, `gr` or `rs` asserts the flag is set, and deleting the assertion lowers what the test proves | The test names `FatalOnConfigError` | Each such assertion is replaced by one on the outcome (the refusal's message, and the registration's `mandatory` default), judged by `ze-test-judge` |
| R-2 | Risk | A comment or a page keeps describing the flag | A search for the name finds a hit outside `plan/` | AC-16 is that search |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A BGP configuration that the `bgp` plugin refuses at Stage 2, with no `plugin` section written | → | the registration of `bgp` without the flag, judged by its `mandatory` default | `test/plugin/bgp-refuses-config-boot-refused.ci` |

## Acceptance Criteria

The id continues those of the set (AC-1 to AC-15 are the other children's).

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-16 | The tree after this child | ze builds in every flavor with no `FatalOnConfigError` field, no `IsFatalOnConfigError` and no setting of it, and a BGP configuration the `bgp` plugin refuses at boot still ends in exit 1 with the mandatory message of child 1's AC-3. A search of `internal/`, `pkg/`, `cmd/`, `docs/`, `ai/` and `test/` for `FatalOnConfigError` finds nothing | Files under `plan/` (specs, records, learned summaries) keep the name: they are history |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| The config-refusal tests of `filter_modify`, `gr` and `rs`, each with its assertion on the flag replaced by one on the refusal and on the registration's `mandatory` default | AC-16, R-1 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `bgp-refuses-config-boot-refused` | `test/plugin/` | A BGP configuration `bgp` refuses: ze exits 1 before `Ze running.`, names `bgp`, the cause, that `bgp` is mandatory, and both fixes | |

## Subsystems changed
- `internal/component/plugin/registry` - the field `FatalOnConfigError` and the lookup `IsFatalOnConfigError` are deleted.
- `internal/component/bgp/plugin` - its setting removed.
- `internal/component/bgp/plugins/filter_modify` - its setting removed; its config-refusal test asserts the outcome.
- `internal/component/bgp/plugins/gr` - its setting and the two comments that cite the flag removed; its test asserts the outcome.
- `internal/component/bgp/plugins/llnh` - its setting and the comment that cites the flag removed.
- `internal/component/bgp/plugins/rpki` - its setting removed.
- `internal/component/bgp/plugins/rs` - its setting removed; its config-refusal test asserts the outcome.
- `internal/test/plugins/optionalboot` - the comment and the test that say the test plugin does not set the flag.

Pages edited in the same phase: `docs/architecture/plugin/plugin-system.md`
(the field's row), `docs/architecture/plugin/plugin-relationships.md` (the
BGP row), `docs/architecture/api/architecture.md` (the source anchor that
names the symbol), `docs/architecture/api/process-protocol.md`,
`docs/plugin-development/protocol.md` and `docs/functional-tests.md`.

## Design presentation

### What changes

The registration flag `FatalOnConfigError` is deleted, with its lookup and the
six lines that set it. Nothing an operator sees changes: after child 1 the
flag decides nothing, and this child removes it so no plugin author sets a
flag that does nothing.

### Before and after

A plugin author's registration. Before: BGP's registration holds
`FatalOnConfigError: true`, and the field's comment says a refused
configuration then stops ze. After: the field does not exist; a refused
configuration stops ze because the plugin's `mandatory` default is `yes`, and
an operator who writes `bgp no;` under `plugin { mandatory { } }` starts ze
without BGP.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Delete the field in child 1, with its reader | Child 1 would name seven more directories and derive their pages for a one-line deletion in each; the reader is the decider, and it is deleted there |
| Keep the field as documentation of intent | A field nothing reads is a second, false declaration of who decides (no-layering) |

### Documents departed from

none

### Choices for Thomas

none

## Implementation Steps

1. **Phase: Delete** -- the field, the lookup, the six settings and the comments that cite the flag; the three plugin tests assert the outcome; the six pages are edited.
   - Tests: the Unit Tests row, `bgp-refuses-config-boot-refused`
   - Verify: AC-16.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| none | - | - |

## Checklist

- [ ] Design judged by `ze-design-judge`
- [ ] AC-16 demonstrated
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/plugin/registry/` and the same for each package under Subsystems changed, then `./le test functional plugin` for `bgp-refuses-config-boot-refused`
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
