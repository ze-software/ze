# Spec: subsystem-declared-fact

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | daemon |
| Release reason | Refactor and tooling. No shipped behavior is wrong today: this makes "which parts of Ze are subsystems" a fact a command answers, and adds the check behind an agreed import boundary. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

A skeleton: the Task, the state read on 2026-12-30 and the existing mechanisms are written. The other sections wait for the design.

## Task

Two rulings of Thomas have no code behind them. Both were recorded in handover
08, which `git show ca2ccb3a2b` holds.

**1. A subsystem is a declared fact (2026-10-20, ruling 4).** The question put to
him: is "subsystem" a declared fact, so that the list comes from a command and
not from an agent's reading? The recorded ruling: "Yes. BGP, interfaces, FIB,
firewall and traffic are all subsystems".

**2. A package imports a component only to use its service (2026-10-21, ruling 5).**
His words: "the code should only import subsystem/plugin which are used". The
decision is a row of `docs/architecture/plugin/component-boundaries.md`,
"Design decisions". The recorded ruling adds that "a check enforces it", and no
check does.

**Goal:** one declaration names every subsystem, a command prints the list from
it, no page holds a hand-written copy, and a check refuses an import made only to
read another component's config.

### The open question

`ze.Subsystem` is the existing declaration, and it describes "a first-class
daemon that owns external I/O". Interfaces, FIB, firewall and traffic do not
implement it. The ruling can be met in two ways:

| Option | What it means | What it costs |
|--------|---------------|---------------|
| (a) Each of them implements `ze.Subsystem` and runs under the Engine | One declaration and one lifecycle | A design change: they start as plugins today, and the start order moves |
| (b) The definition is rewritten, and the declaration is separate from the Engine lifecycle | The list is right and nothing starts differently | The name `ze.Subsystem` then covers less than the list, or changes |

Either way there is one declaration. The design presents the choice to Thomas.
L2TP and PPPoE stay on the list. The handover keeps SSH on it too, but SSH no
longer implements the interface, so its place is part of the question.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/plugin/component-boundaries.md` - the four interfaces, what the Engine does with a subsystem, and the import decision
  → Constraint: "A subsystem is not a plugin, and neither is a subtype of the other." The design has to answer this for BGP and the other four, which all start as plugins today.
- [ ] `ai/doors/system.md` - "The core knows nothing, and everything registers"
  → Constraint: the list derives from registrations, never from a central enumeration.
- [ ] `docs/architecture/hub-architecture.md` - "Design decisions", the order in which configuration is applied
  → Constraint: interfaces first, then SSH, then routing by distance. Option (a) must keep it.
- [ ] `docs/architecture/module-tiers.md` - what `./le arch tier check` refuses

**Key insights:** (minimal context to resume after compaction)
- The rulings are agreed. Only the shape of the declaration is open.

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-30)
- [ ] `pkg/ze/subsystem.go` - declares `Subsystem` with Name, Start, Stop and Reload, and says the BGP daemon is one.
- [ ] `internal/component/l2tp/subsystem.go` - implements it, with a compile-time check.
- [ ] `internal/component/l2tp/pppoe/subsystem.go` - implements it, with a compile-time check.
- [ ] `cmd/ze/hub/register_l2tp.go` - registers both with `RegisterOptionalSubsystem`. A search found no other registration with the Engine.
- [ ] `internal/component/ssh/ssh.go` - its server has the Start shape, and its comment says it is not a `ze.Subsystem`.
- [ ] `internal/component/bgp/plugin/register.go` - registers BGP as a plugin, and attaches its reactor to the coordinator.

What is true today:

| Part | State |
|------|-------|
| BGP | A subsystem by the definition, and registered as a plugin. It does not go through the Engine |
| L2TP, PPPoE | Implement `ze.Subsystem` and run under the Engine |
| SSH | Not a `ze.Subsystem` |
| Interfaces, FIB, firewall, traffic | A search found no implementation of it |
| The list | No command was found that prints one |
| `slogutil.RegisterSubsystem` | Registers names for log levels. It is another meaning of the word, not this declaration |

Ruling 5 was made for one import: the hub and the plugin server read the
interface component's config to choose the data plane. The plugin server no
longer does. The hub's call was being replaced on 2026-12-30 by other work, not
committed when this was written. This spec owns the check alone.

**Behavior to preserve:** (unless the user explicitly said to change it)
- The start, stop and reload order the Engine gives L2TP and PPPoE, and the order in which configuration is applied.

**Behavior to change:** (only what the user asked for)
- A command prints the subsystems, and a check refuses the import that ruling 5 forbids.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Subsystem interface | `pkg/ze/subsystem.go` `Subsystem` | The declaration a subsystem implements | extends or redefines: the open question |
| Engine registration | `internal/component/engine`, `RegisterSubsystem` and `RegisterOptionalSubsystem` | Holds the subsystems the Engine runs | extends under option (a) |
| Plugin registry | `internal/component/plugin/registry` | Holds each plugin's declared facts | a candidate home for the declaration under option (b) |
| Tier check | `./le arch tier check`, `internal/le/arch/tier` | Judges the direction of imports | a candidate home for the ruling 5 check. It reads the import graph, not what an import is used for |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The command that prints the list, and the check (names chosen at design)

### Transformation Path
1. (fill during design)

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| (fill during design) | | No |

### Integration Points
- (fill during design)

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A check can tell an import used for a service from one used only to read config | None yet | The ruling needs a declared list of config readers, or stays a review rule | A trial over the current imports of the interface component | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Option (a) moves when interfaces or the FIB start | A boot test that orders them goes red | Choose option (b) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| The list command | → | the declaration | named at design |
| The import check | → | its judge | named at design, with a fixture that imports a component only to read its config |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The list command runs on a full build | It prints BGP, interfaces, FIB, firewall and traffic, with L2TP and PPPoE | SSH, by the answer to the open question |
| AC-2 | A build leaves one of them out with its compile tag | The list leaves it out too, with no edit to a list | None |
| AC-3 | A package imports a component and uses only a function that reads that component's config | The check refuses it and names the import, the reason and the registry route | An import that also uses the component's service |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| (fill during design) | AC-1 to AC-3 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| (fill during design) | | | |

## Subsystems changed

- `pkg/ze` - the declaration, under either option
- `internal/component/engine` - under option (a)
- `internal/le/arch` - the import check

## Implementation Steps

1. Design: put the open question to Thomas with both options.
2. The declaration and the list command, wiring first.
3. The import check.

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] `./le test unit pkg path ./internal/component/engine/` and `./le test unit pkg path ./internal/le/arch/tier/` pass, with the package that holds the declaration

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
