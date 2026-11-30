# Spec: cli-pipe-column-modifiers

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | Adds a capability absent from the supported release; existing supported behavior and its obligations remain required. |
| Scope | cli |
| Depends | - |
| Phase | 0/1 |
| Handoff | - |
| Updated | 2026-08-19 |

## Task

`spec-cli-order-pipe` shipped two column operators, `| display <field>...` and
`| fill [alpha] [reverse]`. It named two modifiers it deliberately left
out, and this spec is where both live until somebody decides they run. Neither
is started. Both rows are recorded in the retired deferral shard "cli-order-pipe".

## The two deferred modifiers

### 1. Exclusion, so an operator names what to DROP

Today "every column except these two" means naming the other seventeen. This is
the modifier `spec-cli-order-pipe` judged worth adding next, ahead of any
positional wildcard variant.

Open questions a design phase owes an answer to:

- Which operator carries it. A third operator (`| hide <field>...`) keeps the
  one-argument-kind rule. A prefix on a field name inside `| display` breaks
  that rule, because a token would then be a field name in one spelling and a
  modifier in another.
- What it means beside `| display`. Naming a field in both is a contradiction
  the grammar has to answer rather than resolve by accident.
- Whether it selects in the programmatic formats. `| display` does, because
  which fields to answer with is a data question the operator asked out loud
  (`docs/features/formatting.md`). The same argument reaches an exclusion.

### 2. Row ordering, which is a different axis entirely

Sorting the ROWS of an answer by a field's value is neither `| display` nor
`| fill`: both order and select COLUMNS. `knownPipeOps`
(`internal/component/command/pipe.go`) holds no operator that sorts rows at all.

Open questions:

- Its own name, because folding it into `display` would make one operator carry
  two axes.
- Where it applies. `renderList` has rows in an array, `renderMapOfMaps` has
  rows keyed by a parent value that already sorts alphabetically, and
  `renderRecord` has no rows at all.
- Whether it is client-side over the dispatcher's JSON like every other generic
  operator, or a server-side fold for the commands that own pipe filters.

## Why this is parked rather than open

`spec-cli-order-pipe` closed with the syntax the owner specified and nothing
more (`ai/rules/simplicity.md`). Neither modifier blocks anything the shipped
operators do. This file exists so the two rows have a destination that names
the work rather than the word "later" (`ai/rules/planning.md`).

## Work Inherited From a Deferral Row

<!-- The deferral directory was deleted on 2026-09-05. A row that named this spec as
     its destination is reproduced here, so the item and the reasoning behind it
     survive the directory. Each row is outstanding work this spec owns. -->

### From `cli-order-pipe.md`, 2026-08-19

Deferred by spec-cli-order-pipe.

Row ordering: an operator that sorts the ROWS by a field's value, as distinct from `display` and `fill`, which order and select the COLUMNS

### From `cli-order-pipe.md`, 2026-08-19

Deferred by spec-cli-order-pipe.

Exclusion syntax, so an operator can say "every column except these two" rather than naming the other seventeen
