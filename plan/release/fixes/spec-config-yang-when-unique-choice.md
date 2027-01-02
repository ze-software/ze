# Spec: Config validator evaluates when, must, unique and the one-case rule

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Required correctness of shipped configuration, routing or forwarding behavior; existing partial implementations and remaining proof are retained. |
| Scope | config |
| Depends | `plan/release/fixes/spec-yang-defaults-applied-once.md` for AC-9 only: the defaults a plugin receives are computed in one place, with the whole tree in hand, once that spec lands, and that place is where a false `when` withholds a default. Every other criterion stands alone |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Disposition (2026-12-07): REWORK

The skeleton of 2026-09-21 described a tree that has moved. Its mechanism and its counts are replaced below; its requirement rows and the owner rulings stay.

| Skeleton claim | At HEAD |
|----------------|---------|
| The validator walks goyang's `yang.Entry` tree | Ze compiles its own model. `model.Node` carries `When`, `Must` and `List.Unique` as the texts the module wrote, and no validation code reads any of them |
| The modules carry 30 `when` and 9 `unique` | One `when`, seven `unique`, three choices (all mandatory), and `must` on one configuration leaf and on about thirty rpc input leaves |
| `flattenChoiceCases` drops the choice and case structure | That function is gone. The compiled model keeps choice and case nodes, and `activeCase` counts the cases that hold data |
| A mandatory leaf inside a case is never required (RFC7950-7.6.5-2) | Fixed and tagged: `requireMandatoryInPresentCases`, `rfc7950_mandatory_case_test.go` in `internal/component/config/yang` |
| No check of a `path` reference | `(*Validator).ValidateReferences` walks the whole tree for leafref and instance-identifier |

## Owner rulings carried

| Ruling | Words | What it decided |
|--------|-------|-----------------|
| 2026-09-21 | "our goal is RFC compliance" | Every row of the Task table is a requirement until the owner declines it. None is declined |
| RULING 4, 2026-09-30 | - | The five audit rows of AC-12 moved here from the services child |
| RULING 5, 2026-10-12 | "yes enforce" | A mandatory node under an absent non-presence container is required; a value every BGP session resolves from its group or carries itself counts as present. Implemented (`requireMandatoryUnderAbsent`, `EverySessionCarries`) |
| RULING 6, 2026-10-12 | "Like FRR/libyang (Recommended)" | Mandatory leaves are checked only in top-level sections present in the config. RFC7950-7.6.5-1 stays `{partial}` as an owner-approved deviation |
| RULING 7, 2026-10-16 | "a bgp section with no peers is refused: NO - it just does nothing !" | A `bgp` section with no peer and no group is accepted and requires neither `router-id` nor the local AS |

This spec changes none of the behavior those rulings fixed. The new checks follow RULING 6: a constraint is judged where its node, or the node that holds it, is in the config.

## Task

Ze's YANG modules state rules that nothing enforces. A module can say that a
leaf is valid only under a condition (`when`), that a relation between nodes
must hold (`must`), that a combination of leaves is unique across a list
(`unique`), and that the cases of a choice exclude each other. Ze reads all
four statements into its compiled schema and then accepts any data, so the
schema promises a refusal the product never gives.

Four examples from the shipped modules, each accepted today:

1. `ze-traffic-control-conf` says `rate` is valid only `when "../type = 'tbf'"`. A qdisc of type `htb` with a `rate` validates.
2. `ze-vpp-conf` says of `plugins dpdk`: `must ". = 'true' or not(../../dpdk/interface)"`. `dpdk false` beside a configured DPDK interface validates.
3. `ze-iface-conf` says `unique "mac/address"` on `list ethernet`. Two ethernet interfaces with one MAC address validate.
4. `ze-static-conf` has a mandatory `choice action`. A route that names two of its cases validates: `mandatoryPresent` stops at the first case holding data.

RFC 7950 Section 6.4 says: "An implementation is not required to implement an
XPath interpreter but MUST ensure that the requirements encoded in the data
model are enforced." The fix is to evaluate the four statements at the three
places a config is judged (`ze config validate`, the load at start and reload,
and the editor commit), and to refuse at schema link a statement Ze cannot
evaluate, so that no statement is ever read and then ignored.

Each row below is a MUST of RFC 7950 that `standards/rfc/short/rfc7950.md`
carries naming this spec, or that the same mechanism closes.

| Id | Requirement, in short | At HEAD | Criterion |
|----|-----------------------|---------|-----------|
| RFC7950-6.4-1 | The requirements the model encodes are enforced | `when`, `must`, `unique` and case exclusion are read and never evaluated | AC-1 to AC-5 |
| RFC7950-6.4-2 | An expression is syntactically correct and its prefixes are in the XPath context | No expression is parsed | AC-6 |
| RFC7950-7.5.3-1 | "All such constraints MUST evaluate to "true" for the data to be valid." | The summary row says Ze's modules carry no `must`; `ze-vpp-conf` carries one on configuration data | AC-2, AC-11 |
| RFC7950-7.8.3-1 | A `unique` argument names descendant leaves, all configuration or none; the combined values are unique across the entries where every leaf exists or has a default | `List.Unique` is read only to draw the web form | AC-3, AC-7 |
| RFC7950-7.9.4-1 | "at least one node from exactly one of the choice's case branches MUST exist" | "at least one" is tested; two cases are accepted | AC-4 |
| RFC7950-7.21.5-1 | A list key carries no `when`, nor does a `uses` that brings one | Not checked | AC-7 |
| RFC7950-7.21.5-2 | A `when` an expression depends on is evaluated first; no circular dependency | Not checked | AC-7, AC-8 |
| RFC7950-7.6.1-2 | The default of a leaf in a case | Closed 2026-10-20 (`CaseInEffect`) | none owed |
| RFC7950-7.6.1-4 | A default whose `when` is false is not in use | No `when` is evaluated | AC-8, AC-9 |
| RFC7950-7.6.5-2 | A mandatory leaf inside a case | Fixed and tagged | AC-13 closes the journal row |
| RFC7950-7.6.5-3 | A mandatory leaf under a present ancestor | Fixed 2026-10-12 | none owed |
| RFC7950-8.1-1 | A constraint on configuration data is true in a valid configuration tree | As 6.4-1 | AC-1 to AC-5, AC-11 for the other four bullets |
| RFC7950-8.1-4 | At most one case; no node whose `when` is false; every `must` true; every `unique` met; mandatory not owed under a false `when` | As 6.4-1 | AC-1 to AC-5, AC-8 |
| RFC7950-8.3.1-2 | Data for two cases, and data for a node whose `when` is false, are errors | Accepted | AC-1, AC-4 |
| RFC7950-8.3.2-1 | A change to a node whose `when` is false is an error, as are a delete of absent data and an insert beside an absent member | The `when` half is accepted; the request half is not verified at HEAD | AC-1, AC-14 |
| RFC7950-8.3.3-2 | The constraints are enforced at the end of the operation | The load and both editor commits run `ValidateCustomSections`, which evaluates none of the four | AC-10 |

## Required Reading

- [ ] `ai/doors/config-yang.md`
  → Constraint: `ze config validate`, the load and the editor commit judge a config through `config.ValidateCustomSections`. A rule placed anywhere else is seen by only some of them.
  → Constraint: the per-section walk covers only `validatedSections` ("A `ze:validate` can be declared and never run"). The whole-tree reference walk has no such list.
  → Constraint: an external plugin's YANG is joined at start and by every offline command that parses a config; a refusal at link is a refusal of that join.
- [ ] `ai/doors/system.md`
  → Constraint: a third-party module reaches Ze as YANG text. A rule that lives in Go beside one of Ze's own modules cannot serve it.
- [ ] `docs/architecture/config/yang-config-design.md`, Section 4 and `## Design decisions`
  → Decision: schema constraints are checked by the YANG validator, not by each parser. The compiled schema Ze caches is keyed on its YANG inputs, so this design changes nothing the cache stores.
- [ ] `standards/rfc/short/rfc7950.md`, and `standards/rfc/full/rfc7950.txt` at Sections 6.4, 6.4.1, 7.5.3, 7.8.3, 7.9, 7.21.5 and 8
  → Constraint: Section 6.4.1: "In the accessible tree, all leafs and leaf-lists with default values in use exist", and a non-presence container child of a node that exists also exists. A `must` is evaluated for each of them.
  → Constraint: Section 7.21.5: "an implementation does not have to use an XPath evaluator in the server". What is owed is the verdict, not the language.
- [ ] `ai/rules/rfc-compliance.md`, `ai/rules/simplicity.md`
  → Constraint: the default path complies; the machinery added is the least that gives every module, Ze's and a plugin's, the same verdict.

## Current Behavior

**Source files read:**
- [ ] `internal/component/config/yang/model/node.go` - `Node.When` and `Node.Must` are string slices; `List.Unique` holds the declared paths. `NodeChoice` and `NodeCase` are kinds of the compiled tree.
- [ ] `internal/component/config/yang/compiler/emit_node.go` - fills `When`, `Must` and `Unique` with `extraArguments`, the statement arguments only. The `error-message` of a `must` is not kept.
- [ ] `internal/component/config/yang/model/type.go` - `Leafref` holds a compiled path: `Absolute`, `Up`, and `Steps` of `PathStep` with resolved module names. This is the one path form the link compiles today.
- [ ] `internal/component/config/yang/validator_instance.go` - `(*Validator).ValidateReferences` walks the whole lowered tree once. `referenceWalk` keeps the chain of data nodes from the root (`frames`), follows a compiled path over data (`pathStartNodes`, `stepNodes`, `pathValues`), reads a leaf's value with its default where the default is in use (`leafValues`), compares in canonical form (`canonicalValue`), and enters only the schema subtrees that hold a reference (`holdsReference`). `stepNodes` answers an absent non-presence container as an empty node.
- [ ] `internal/component/config/yang/validator_default.go` - `defaultInUse` and `absentContainerInUse` decide by `CaseInEffect` alone; neither reads a `when`.
- [ ] `internal/component/config/yang/compiled_case.go` - `activeCase` counts the cases of a choice that hold data and stops at two. `CaseInEffect` already answers false when two hold data.
- [ ] `internal/component/config/yang/validator_mandatory.go` - `requireMandatoryChildren` checks a mandatory choice with `mandatoryPresent`, which is true as soon as any case holds data, and checks the mandatory nodes of each present case (`requireMandatoryInPresentCases`). No function reads a `when`.
- [ ] `internal/component/config/yang/validator.go` - `walkTree` calls the mandatory check, then validates each present value. It receives one section's map and no whole tree.
- [ ] `internal/component/config/yang/validator_error.go` - `ErrorType` has no member for a constraint, a uniqueness or a case finding; `String` panics on an unknown member.
- [ ] `internal/component/config/validate_sections.go` - `validateCustomSectionsSchema` runs the section walks, then `referenceFailures`, which lowers the tree with `ToPluginMap`, calls `ValidateReferences` and files each finding under the section its path starts with. `ValidateCustomSections` and the start-time exclusion share it.
- [ ] `internal/component/config/schema_defaults.go` - `ApplyDefaults` fills one map from one schema node and skips a case that is not in effect. It has no whole tree and reads no `when`.
- [ ] `internal/component/config/yang_schema.go` - copies `List.Unique` into `ListNode.Unique`, which the web form reads for display.
- [ ] `internal/component/traffic/yang/ze-traffic-control-conf.yang`, `internal/component/vpp/yang/ze-vpp-conf.yang`, `internal/component/iface/yang/ze-iface-conf.yang`, `internal/component/bgp/yang/ze-bgp-conf.yang`, `internal/component/bgp/plugins/healthcheck/yang/ze-healthcheck-conf.yang`, `internal/component/bfd/yang/ze-bfd-conf.yang`, `internal/plugins/static/yang/ze-static-conf.yang` - the statements the Task quotes. The other `unique` statements are `mac/match` and two more `mac/address` in the interface module, `connection/remote/ip` on both BGP peer lists, and `group` on the healthcheck probe list. The third choice is the tunnel `kind`.
- [ ] `internal/component/bgp/config/resolve.go` - `checkDuplicateRemoteIPs` refuses two peers with one remote address across every group, a wider population than the schema's `unique`, which binds one list.
- [ ] `internal/component/bfd/config.go` - the BFD plugin refuses a profile that names both secret forms, in its own parse.

**Behavior to preserve:**
- Every finding the validator gives today, and the route it travels to `ze config validate`, the load and the editor commit.
- The leafref and instance-identifier check, its cost (linear in the data) and its sorted output.
- A plugin's own checks of its config (`checkDuplicateRemoteIPs`, the BFD secret check). They guard a tree that reaches the plugin by any route and cover more than the schema states.
- What a start does with a section finding. A new finding is one more of them.
- The owner rulings above.
- A deactivated node is not configuration in effect: it is not judged, and it does not count toward a `unique` or a case.

**Behavior to change:**
- A `when`, `must` or `unique` statement and the one-case rule are evaluated on every path that validates.
- A module holding a statement Ze cannot evaluate is refused when it is linked.
- A default is not in use, and a mandatory node is not owed, where its `when` is false.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The whole-tree instance walk | `internal/component/config/yang/validator_instance.go`, `(*Validator).ValidateReferences`, `referenceWalk` | One pass over every section with the chain of data nodes from the root; checks leafref and instance-identifier | Extends: the four checks run in this walk. Each needs what it already holds: a path followed over data, defaults in use, canonical comparison, and sight of other sections |
| Path evaluation over data | Same file, `pathStartNodes`, `stepNodes`, `pathValues`, `leafValues` | Follows a compiled leafref path and answers the values it reaches, defaults in use included | Extends: a path inside a `when` or `must`, and each path of a `unique`, is followed by the same functions |
| The compiled path | `internal/component/config/yang/model/type.go`, `Leafref`, `PathStep`; the link that resolves its prefixes | The one XPath form the link parses and resolves | Extends: the expression of a `when` or `must` is a small tree whose leaves are such paths and literals, compiled by the same link step with the same prefix resolution |
| Canonical comparison | `internal/component/config/yang/validator_instance.go`, `canonicalValue` | Compares two values of one type | Extends: every `=`, `!=` and `unique` comparison uses it (RFC 7950 Section 9.1) |
| Subtree pruning | Same file, `holdsReference` | Keeps the walk out of a subtree with no reference | Extends: a subtree is entered when it holds a reference, a `when`, a `must`, a `unique` or a choice |
| Case counting | `internal/component/config/yang/compiled_case.go`, `activeCase` | Counts the cases holding data, up to two | Extends: the one-case rule reports what it already counts. `mandatoryPresent` is not changed: a choice with two cases gets the one-case finding, not a missing-choice finding |
| Default in use | `internal/component/config/yang/validator_default.go`, `defaultInUse`, `absentContainerInUse` | Decides by the case alone | Extends: both also answer false where the node's `when`, or that of an ancestor between it and the data, is false |
| The mandatory check | `internal/component/config/yang/validator_mandatory.go`, `requireMandatoryChildren` | Requires each mandatory child of a present node | Extends: a node whose `when` is false is not owed. The check stays one check in one place, wherever `plan/release/fixes/spec-validation-walks-every-schema-section.md` leaves it |
| The section-finding route | `internal/component/config/validate_sections.go`, `referenceFailures`, `ValidateCustomSections` | Carries the walk's findings to validate, load, commit and the start-time exclusion | Does not change: the new findings come back from the same call and travel the same route |
| `ze:validate` Go validators | `docs/architecture/config/yang-config-design.md`, Section 4 | A named Go function judges one value | Does not apply: a function is registered in Ze's own binary, so it cannot enforce a statement in a module a plugin ships |
| The default fill | `internal/component/config/schema_defaults.go`, `ApplyDefaults` | Fills defaults into one map | Extends through the dependency: the single place that computes delivered defaults asks whether the `when` holds (AC-9) |

## Design

### D-1: an expression is compiled when the schema is linked, or the module is refused

The link step turns each `when` and `must` text into an expression Ze can
evaluate, and each `unique` argument into the leaves it names. It works from
the texts the compiled model already carries, so the cached compiled schema
keeps its format and its hash.

The expression language is the part of XPath 1.0 the shipped modules use, and
no more:

| Construct | Meaning |
|-----------|---------|
| A location path: `.`, `..`, child names with or without a prefix, an absolute path from `/`, `current()` as the first step | The nodes it reaches in the data, as a leafref path is followed today |
| A string literal, a number literal | Itself |
| `=`, `!=`, `<`, `<=`, `>`, `>=` | XPath comparison: a path against a literal is true when some node it reaches compares true, in canonical form; a path against a path when some pair does |
| `and`, `or`, `not( )`, parentheses | Boolean logic; a path used as a truth value is true when it reaches a node |

Everything else is outside it: any other function, a predicate, an axis, a
union, arithmetic. A module that uses one is refused at link with a message
that names the module, the node, the statement and the construct, and says to
rewrite the statement within the list above. The same refusal answers an
expression that does not parse and a prefix the module does not import
(RFC7950-6.4-2).

The link also refuses what RFC 7950 forbids of these statements: a `when` on a
list key leaf, a `unique` path that is not a descendant path to a leaf or that
mixes configuration and state leaves, a `unique` path that crosses a list, and
a cycle among `when` expressions.

A `must` keeps its `error-message`, which the compiler drops today.

### D-2: the whole-tree walk evaluates them

One walk judges the lowered tree, the one `referenceFailures` already builds.
At each data node it visits:

| Check | Rule |
|-------|------|
| `when` | A node present in the data whose `when` is false is refused. The context node is the node itself, or its closest data ancestor when the `when` sits on a choice or a case |
| `must` | Evaluated for every node in the accessible tree: a present node, a leaf absent from the data whose default is in use, and an absent non-presence container whose parent is in the tree. False is refused |
| `unique` | For each statement of a list, the entries where every named leaf has a value or a default in use are compared by the tuple of those values in canonical form. A tuple met twice is refused once, naming both entries |
| One case | A choice with data from two cases is refused, naming the choice and one present node of each case |

A node whose `when` is false is not in the accessible tree. A path that
reaches such a node therefore reaches nothing, which is how "evaluated first"
(RFC7950-7.21.5-2) is met: the walk evaluates the `when` of a node before it
counts the node, remembers the answer for that data node, and cannot loop
because the link refused cycles.

### D-3: mandatory and defaults ask the same question

`defaultInUse` and the mandatory check each ask whether the `when` of the node,
or of an absent ancestor between the node and the data, holds at that position.
The answer comes from the evaluator of D-2 over the whole tree. A caller that
judges mandatory or a default therefore holds the whole lowered tree; a caller
that holds one section and meets a `when` it cannot evaluate reports that it
cannot judge the node, and never answers "not owed" or "in use" by default.

### D-4: what the operator reads

Each finding names the node by its config path, states the rule in words, and
ends with the command that fixes it. The `ErrorType` gains the members these
findings need, so every interface reports the class.

| Finding | The message, in substance |
|---------|---------------------------|
| `when` false | `<path>` is set, and the schema allows it only when `<expression>` holds (RFC 7950 Section 7.21.5). Delete it with `delete <path words>`, or change `<the leaf the expression reads>` |
| `must` false | The module's `error-message` when it has one, else: the schema requires `<expression>` at `<path>` (RFC 7950 Section 7.5.3). Then the values the expression read |
| `unique` | `<list>` entries `<a>` and `<b>` both hold `<leaf> <value>`; the schema allows that combination once (RFC 7950 Section 7.8.3). Change one of them |
| Two cases | `<parent>` holds `<x>` and `<y>`, two cases of `<choice>`; the schema allows one (RFC 7950 Section 7.9). Delete one with `delete <path words> <x>` or `delete <path words> <y>` |

### D-5: what is not evaluated here

- A `must` on rpc input (about thirty, in `ze-plugin-engine` and `ze-sysrib-api`). The link compiles and checks them like any other, so none is outside the language. Evaluating them belongs where an rpc invocation is validated, which `plan/release/fixes/spec-config-yang-rpc-mandatory-defaults.md` owns.
- `if-feature`: Ze accepts none; `plan/post-release/features/spec-config-yang-if-feature.md`.

## Data Flow

### Entry Point
- A config file given to `ze config validate`, read by the daemon at start and on reload, or a candidate committed in the SSH or web editor.
- A YANG module registered by a component's `init()`, or declared by an external plugin and joined.

### Transformation Path
1. Link: each module's `when`, `must` and `unique` texts are compiled, or the link fails with the D-1 message.
2. Parse: the config becomes a tree. Nothing changes here.
3. `validateCustomSectionsSchema` lowers the tree once and calls the whole-tree walk, which answers reference findings and the four new kinds, sorted by path.
4. The mandatory check and the default-in-use test consult the same evaluation for a `when`.
5. The caller prints the findings, refuses the load, or refuses the commit.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Module text to compiled expression | The link step, per node | No |
| Tree to walk | `Tree.ToPluginMap` | No |
| Walk to operator | `ValidationError` as `SectionValidationError` | No |
| External plugin module to schema | The join, which runs the same link | No |

### Integration Points
- The link step that resolves leafref paths: the expression and `unique` paths are resolved beside them.
- `referenceWalk`: the four checks and the `when` answer.
- `defaultInUse`, `absentContainerInUse`, `requireMandatoryChildren`: the `when` question.
- `ErrorType`: the new members and their names.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The compiled model carries the `when` of a `uses`, an `augment`, a choice and a case on the nodes it conditions | `emit_node.go` reads `when` from each entry's extra statements; whether goyang copies a `uses` or `augment` `when` onto the nodes it adds was not read | `TestWhenOfUsesAndAugmentConditionsItsNodes`. If the compiler drops one, the compiler carries it: a `when` that is read and lost is the defect this spec removes | unvalidated |
| A-2 | `Tree.ToPluginMap` leaves deactivated nodes out | The reference check uses it and is not known to judge deactivated data; not read | `TestDeactivatedNodeIsNotJudged`. If it keeps them, the walk skips them | unvalidated |
| A-3 | Every expression in every module Ze ships is inside the D-1 language | Read: the one `when`, the configuration `must`, and the rpc input `must` texts use only paths, literals, `=`, `!=`, `>`, `and`, `or`, `not()` | `TestEveryRegisteredModuleLinks`, over the registry, not a list | unvalidated |
| A-4 | A functional `.ci` test can carry an `RFC requirement:` tag | Not read | If it cannot, the tagged reload test of AC-12 is a Go test in the package that owns the reload, and that directory joins Subsystems changed with its doors read first | unvalidated |
| A-5 | The editor refuses a `delete` of an absent node and an `insert` beside an absent member | Not read | AC-14's tests. If either is accepted today, the editor refuses it in this work | unvalidated |
| R-1 | A shipped config, `.ci` body or fixture breaks a rule nobody enforced: a `rate` on a non-TBF qdisc, two interfaces with one MAC, a route naming two actions | A new refusal in the `parse`, `plugin`, `reload` or `editor` suites | Each text is corrected in the same work; where the data is right and the statement wrong, the YANG statement is corrected and the commit body says so (`ai/META-DECISIONS.md`, "Ze is pre-release") | open |
| R-2 | A plugin's own check and the schema check both refuse one config, with two messages | Two findings for one cause in `ze config validate` | The schema finding comes first and names the fix; the plugin check stays, because it also guards routes that skip validation and covers more (all groups, not one list) | accepted |
| R-3 | The section walk has no whole tree, so D-3's question cannot be answered there today | `walkTree` receives one section's map | D-3: the caller is given the lowered tree; `TestMandatoryUnderWhenWithoutTreeIsReported` proves the fail-closed answer | open |
| R-4 | An address written two ways (`::1`, `0:0:0:0:0:0:0:1`) is two values to `canonicalValue`, so a `unique` over it misses the pair | `canonicalValue` canonicalises integers and decimal64 only | Out of this spec: the comparison is one function, and the type that needs a canonical form gains it there. The BGP remote address is covered by `checkDuplicateRemoteIPs` and `plan/release/fixes/spec-typed-identity-keys.md` | accepted |
| R-5 | An external plugin's module uses XPath outside the language and is refused where it loaded before | A join refusal naming the module | Intended: before, the statement was ignored in silence. The message names the construct and the rewrite | accepted |
| R-6 | The walk now enters far more of the tree than it did for references alone | Validation time on a config with thousands of peers or routes | Each check is linear: one map per `unique` statement per list, one count per choice. `TestInstanceWalkIsLinear` extends the existing cost test of the reference walk | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate <file>` with a `rate` on an `htb` qdisc | → | the `when` check of the whole-tree walk, through `ValidateCustomSections` | `test/parse/when-false-node-refused.ci` |
| `ze config validate <file>` with two ethernet interfaces sharing a MAC | → | the `unique` check | `test/parse/unique-combination-refused.ci` |
| `ze config validate <file>` with a static route naming two actions | → | the one-case check | `test/parse/choice-two-cases-refused.ci` |
| `ze config validate <file>` with `dpdk false` and a DPDK interface | → | the `must` check | `test/parse/must-false-refused.ci` |
| Config load of each | → | the same, through `refuseInvalidCustomSections` | `TestLoadRefusesViolatedInstanceConstraint` |
| Editor commit of each | → | the same, through `(*ConfigValidator).sectionErrors` | `TestEditorCommitRefusesViolatedInstanceConstraint` |
| Daemon reload with a violated constraint | → | the same, through the reload's load | `test/reload/reload-refuses-violated-constraint.ci` |
| A module with an expression outside the language, registered or joined | → | the link refusal | `TestRFC7950LinkRefusesExpressionOutsideLanguage` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | A node present in the data whose `when` is false, in any top-level section | Refused at validate, load and editor commit with the D-4 message naming the node, the expression and the delete command; `ErrorType` names the class. Removing the node, or making the condition true, validates. Permitted survivor: the same node where its `when` is true, because the condition is the only thing judged |
| AC-2 | A node in the accessible tree whose `must` is false: a present node, and a leaf left to a default that makes its `must` false | Refused with the module's `error-message` when it has one, the path and the values read. Permitted survivor: a node absent from the data with no default, whose `must` is not evaluated (RFC 7950 Section 7.5.3 evaluates it "for each node in the accessible tree") |
| AC-3 | Two entries of one list holding the same combination for one `unique` statement, written or by default, in one spelling or two of one value (`+7`, `7`) | Refused once per repeated combination, naming the list, both entries, the leaves and the value. Permitted survivors: an entry in which a named leaf has neither a value nor a default, because RFC 7950 Section 7.8.3 counts only entries "in which all referenced leafs exist or have default values"; two entries of two different lists, because the statement binds one list; a deactivated entry |
| AC-4 | A choice with data from two of its cases, mandatory or not, nested or not | Refused naming the choice, one present node of each case and both delete commands. For a mandatory choice: no case gives the existing missing-choice refusal, one case validates, two give this refusal and no missing-choice refusal. Permitted survivor: several nodes of one case, because a case may hold many nodes |
| AC-5 | Each of AC-1 to AC-4 in a section outside `validatedSections`, `bgp` and `static` included, and in a module an external plugin declares | Refused the same way, because the walk covers the whole tree and every joined module. Permitted survivor: a section absent from the config, which RULING 6 leaves unjudged |
| AC-6 | A module whose `when` or `must` does not parse, names a prefix the module does not import, or uses a construct outside the D-1 language | The link fails with one message naming the module, the node, the statement, the construct and the rewrite; `ze config validate` and `ze start` report it and judge no config against the module. Permitted survivor: every expression inside the language, in Ze's modules and in a plugin's; `TestEveryRegisteredModuleLinks` proves Ze's |
| AC-7 | A module with a `when` on a list key leaf, a `unique` path that names no descendant leaf, mixes configuration and state leaves or crosses a list, or `when` expressions that depend on each other in a cycle | The link fails naming the module, the node and the rule broken. Permitted survivor: a `unique` path through non-presence containers to a leaf, as `connection/remote/ip` is |
| AC-8 | A `must`, `when` or `unique` whose path reaches a node whose own `when` is false; a mandatory node whose `when`, or whose absent ancestor's, is false | The path reaches nothing there, so the dependent `when` was evaluated first; the mandatory node is not owed. Permitted survivor: the same mandatory node is owed, with the existing message, where the `when` is true; a caller with no whole tree reports that it cannot judge the node and never answers "not owed" |
| AC-9 | A leaf with a default whose `when`, or whose ancestor's, is false | The default is not in use: a path that reads the leaf reaches no value, and, once `spec-yang-defaults-applied-once` has landed, the defaults a plugin receives do not hold it. Permitted survivor: the default where the `when` is true or absent |
| AC-10 | RFC7950-8.3.3-1 and RFC7950-8.3.3-2 | A tagged test proves a violated `when`, `must`, `unique` and one-case rule each refused at the end of the load and of the editor commit, with nothing of the refused config installed, in both polarities with a discrimination record |
| AC-11 | `standards/rfc/short/rfc7950.md` | Each row of the Task table states what is tested and by which unit, and loses its `{gap}` where every sentence is tested. RFC7950-7.5.3-1 no longer says Ze's modules carry no `must`, and names the rpc input half and its spec. RFC7950-8.1-1 states its configuration bullet tested, its rpc input bullet owned by `spec-config-yang-rpc-mandatory-defaults`, and that Ze keeps no state or notification tree and validates no rpc output. RFC7950-8.1-4 and RFC7950-8.3.1-2 name `spec-config-yang-if-feature` for their `if-feature` bullets and the reference walk for the `path` bullet |
| AC-12 | The five audit rows moved here by RULING 4 | RFC7950-7.6.5-1 and RFC7950-9.1-1 are `enforced` in `standards/rfc/audit/rfc7950/` at HEAD and owe nothing. RFC7950-8.3.3-1 is met by AC-10. RFC7950-8.1-2 gains a tagged test that a daemon reload and an editor commit of an invalid config are refused and the running config is unchanged. RFC7950-8.3-1 gains a tagged test of the editor window: a `set` the parse window refuses, and a commit the whole-tree window refuses. A non-author re-judges each verdict |
| AC-13 | The journal row of 2026-10-12 in `plan/journal/gate-excludes-part-of-its-population.md` | Marked fixed: its choice-case half by `rfc7950_mandatory_case_test.go`, which is at HEAD, and its group-supplied leaf by RULING 5 and RULING 7 |
| AC-14 | In the editor: a `delete` of a node absent from the candidate, and an `insert` before or after a member the list does not hold | Each is refused naming what is absent and the command that lists what exists, with a tagged test for RFC7950-8.3.2-1. Permitted survivor: `set` of a node that exists, which replaces its value, because Ze's `set` is a merge and Ze has no create-only request; the summary row says so |
| AC-15 | Every config, `.ci` body and fixture the repository carries | Each still validates, or was corrected because it broke one of the four rules, or its YANG statement was corrected because the statement was wrong; the commit body lists each |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRFC7950WhenFalseNodeIsRefused` (`internal/component/config/yang`) | Tagged RFC7950-8.1-4 and RFC7950-8.3.1-2: present under a false `when` is refused with path and expression; under a true one it is accepted | |
| `TestRFC7950MustFalseIsRefused` (same) | Tagged RFC7950-7.5.3-1: false is refused with the module's `error-message`; true is accepted | |
| `TestMustIsEvaluatedForADefaultInUse` (same) | AC-2: a default that falsifies the `must` is refused; an absent leaf with no default is not judged | |
| `TestRFC7950UniqueRefusesRepeatedCombination` (same) | Tagged RFC7950-7.8.3-1: one repeated tuple gives one finding naming both entries; distinct tuples are accepted | |
| `TestUniqueCountsDefaultsAndSkipsIncompleteEntries` (same) | AC-3 survivors, and canonical comparison | |
| `TestRFC7950ChoiceRefusesTwoCases` (same) | Tagged RFC7950-7.9.4-1 and RFC7950-8.1-4: "exactly one" in both polarities, for a mandatory, an optional and a nested choice | |
| `TestRFC7950LinkRefusesExpressionOutsideLanguage` (same) | Tagged RFC7950-6.4-1 and RFC7950-6.4-2: a parse error, an unknown prefix and each excluded construct are refused naming module, node and construct; an expression inside the language links | |
| `TestRFC7950LinkRefusesWhenOnKeyAndWhenCycle` (same) | Tagged RFC7950-7.21.5-1 and RFC7950-7.21.5-2 | |
| `TestLinkRefusesMalformedUnique` (same) | AC-7's `unique` cases | |
| `TestFalseWhenHidesNodeFromPaths` (same) | AC-8: a path through a node whose `when` is false reaches nothing | |
| `TestRFC7950MandatoryNotOwedUnderFalseWhen` (same) | Tagged RFC7950-8.1-4, last bullet, both polarities | |
| `TestMandatoryUnderWhenWithoutTreeIsReported` (same) | R-3: the fail-closed answer | |
| `TestRFC7950DefaultNotInUseUnderFalseWhen` (same) | Tagged RFC7950-7.6.1-4 for the walk's own reading of defaults | |
| `TestWhenOfUsesAndAugmentConditionsItsNodes` (same) | A-1 | |
| `TestDeactivatedNodeIsNotJudged` (`internal/component/config`) | A-2 | |
| `TestEveryRegisteredModuleLinks` (`internal/component/config`) | A-3: every module the registry holds links, so none of Ze's statements is outside the language | |
| `TestInstanceWalkIsLinear` (`internal/component/config/yang`) | R-6 | |
| `TestLoadRefusesViolatedInstanceConstraint` (`internal/component/config`) | Tagged RFC7950-8.3.3-1 and RFC7950-8.3.3-2: each of the four at the end of the load | |
| `TestDeliveredDefaultsOmitFalseWhen` (`internal/component/config`) | AC-9, after the dependency | |
| `TestEditorCommitRefusesViolatedInstanceConstraint` (`internal/component/cli`) | Tagged RFC7950-8.1-2 and RFC7950-8.3-1: the commit refuses and the running config is unchanged | |
| `TestEditorRefusesDeleteOfAbsentAndInsertBesideAbsent` (`internal/component/cli`) | Tagged RFC7950-8.3.2-1 | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `when-false-node-refused` | `test/parse/when-false-node-refused.ci` | An operator validates a `rate` on an `htb` qdisc, reads which leaf, which condition and the delete command; the corrected file validates | |
| `must-false-refused` | `test/parse/must-false-refused.ci` | `dpdk false` beside a DPDK interface is refused with the module's own sentence | |
| `unique-combination-refused` | `test/parse/unique-combination-refused.ci` | Two interfaces with one MAC are refused naming both | |
| `choice-two-cases-refused` | `test/parse/choice-two-cases-refused.ci` | A static route with two actions is refused naming both and the two delete commands | |
| `reload-refuses-violated-constraint` | `test/reload/reload-refuses-violated-constraint.ci` | A reload onto a config that breaks one of the rules is refused and the daemon keeps what it ran | |

## Subsystems changed
- `internal/component/config/yang` - the link compiles `when`, `must` and `unique` or refuses the module; the whole-tree walk evaluates them and the one-case rule; default-in-use and the mandatory check ask whether a `when` holds; `ErrorType` gains the new classes.
- `internal/component/config` - the caller hands the lowered tree to the walks that need it; the delivered defaults omit a leaf under a false `when`.
- `internal/component/cli` - the editor commit tests, and the refusals of AC-14 if A-5 is wrong.
- `test/parse` - four functional tests, and any fixture corrected under AC-15.
- `test/reload` - the reload functional test.

### Integration Checklist
- [ ] YANG schema: no node is added; a statement is corrected only under R-1. CLI grammar: N-A. Doctor check: N-A, no runtime dependency; a link refusal and a validation finding travel routes that already report. RFC summary: AC-11. Docs: the checklist below.

### Documentation Update Checklist
- [ ] `docs/architecture/config/yang-config-design.md`, Section 4: the validation layers gain the four checks, the expression language of D-1 and the link refusal, in the phase that builds each. `docs/plugin-development/schema.md`: what a plugin's module may write in a `when` or `must`. `./le spec citation anchors spec plan/release/fixes/spec-config-yang-when-unique-choice.md` names the anchored claims.

## Design documents

Seventy-two decision rows sit on the pages derived for these directories. Six bear on this change: how a refusal reads, where a hint is drawn, what a start does with a finding, the one verdict shared by every door, the compiled schema's cache, and offline validation against a plugin's declaration. Each other row decides a subject the change does not reach and says so.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "**Every message a user sees names the problem, why, and the exact fix**" | agrees | D-4: each finding names the path, the rule and the command; a link refusal names the module, the node, the construct and the rewrite. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "Repeated members of a leaf-list are values, not entries, and keep their own rule" | agrees | No entry shares a key with another because of this change. A deactivated entry is not judged and does not count toward a `unique` or a case, so the rule on deactivated entries is not touched. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "The short form at the edge of the tree is a screen display only" | agrees | No printer changes. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "A list the printer groups into one multi-entry block" | agrees | Grouped lists print as they do. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "is not shown in the view under that context's path" | agrees | A `unique` finding sits on the line that opens the second entry, as a duplicate remote address does today, and is drawn by the existing hint route under the same rule. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Member editing is not touched; AC-14 only refuses an `insert` beside a member the list does not hold. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | The new findings are section findings from the walk the start-time exclusion already shares. What a start does with a finding is not changed. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is superseded for the start" | agrees | The data-plane mismatch verdict is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Which services hold the boot is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "ze keeps only the management plane running" | agrees | Plugin boot failure handling is not touched. A module refused at link is reported by the path that reports a join refusal today. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The data-plane gate is not touched. The `rate` leaf keeps its `ze:backend` annotation; its `when` is judged beside it. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "by one verdict that is the same at each" | agrees | The four checks are likewise one walk whose findings validate, load, reload and commit all read. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The VPP firewall verifier, not a YANG annotation" | agrees | No verifier and no `ze:backend` annotation is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "Every data-plane selector names the plane it programs" | agrees | No selector value is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP session or filter configuration is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "exposed in two authoring forms" | agrees | The policy statement's `when` block is a config container, not a YANG `when` statement, and is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | The export chain is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "use standard last-write-wins folding" | agrees | Next-hop folding is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Next-hop address support is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Route origination is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is published through one queryable implied-filter seam" | agrees | Implied members are not written into the tree the walk reads. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "reaches the peers without the reactor lock `r.mu`" | agrees | The reactor is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is reported for the affected peers" | agrees | Peer definition failures are not touched. The `unique` on a peer list is a validation finding, before any peer is defined. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Commit-time peer retry is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "flow through `locrib` and `sysrib` in the hybrid router model" | agrees | MPLS route installation is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "use/store the hash of the yang we pre-compiled" | agrees | D-1 compiles expressions at link from the texts the cached schema already holds, so the cache keeps its format and no stale compiled schema is used. A statement corrected under R-1 is a YANG input change and regenerates normally. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is added to Git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "follow shell key conventions" | agrees | No key binding is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "The pipe wins" | agrees | No command or pipe is added or changed. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "A pipe operation works on the answer of the command before it" | agrees | No pipe operation is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "reserve storage for its restart marker before it is needed" | agrees | The restart marker is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "renders its scalar key-value block above" | agrees | No renderer is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "are declared command-owned pipe operations" | agrees | No BGP peer view is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "no `request interface` command" | agrees | No command is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "Every engine operation names the message it carries" | agrees | No engine operation is added. The `must` statements of the engine's rpc inputs are compiled at link and not evaluated here (D-5). |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "never drops events on queue overflow" | agrees | Event delivery is not touched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "is dropped when it fails, and ze starts without it" | agrees | Plugin boot is not touched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "mints one internal, non-wire boolean grant" | agrees | No grant is touched. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived for `internal/component/config` and `internal/component/cli` | "starts each declared external program in query mode" | agrees | Offline validation still joins a declared plugin's schema first. Its `when`, `must` and `unique` are then enforced like Ze's own, and a module outside the language fails the join closed with its message, never an unchecked configuration. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "it keeps the line intact and places an inline `# implied: ...` comment" | agrees | The `\| implied` display is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "Everything on the bus is a participant named by its configuration path" | agrees | Bus participants are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "replaces the destinations its messages have by registration" | agrees | The `send > to` list is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "limits who may address a participant" | agrees | The `receive > from` list is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "A send and a receive allow-list of message names" | agrees | The allow-lists are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "compile into one filter per participant" | agrees | Filter compilation and its commit refusal are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "The bus does not arbitrate between participants" | agrees | No arbitration is added. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | The display is not touched. A default withheld by a false `when` is not in use, so nothing presents it as one. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "Keep allowing plaintext gNMI on loopback" | agrees | Listener TLS rules are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "is controlled on the bus only, never on a BGP peer" | agrees | No RIB distribution setting is added. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "refuse to start Looking Glass unless auth-mode" | agrees | Looking-glass authentication is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Login form + session cookie" | agrees | No login surface is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Gate the JSON API under the same per-user authentication" | agrees | No API route is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Enforce each authenticated user's RBAC profile" | agrees | Authorization is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "is sent to the login page and returned to the page it asked for after login" | agrees | No redirect is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "are both named `secret` on every surface" | agrees | No leaf is renamed. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Looking-glass transport is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The API's transport rule is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "uses the active saved filter records in an existing backup" | agrees | Restore is not touched. A restored config is judged by the walk a load runs. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "stage the selected configuration with its filter inputs" | agrees | Restore staging is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is not touched. |
| `docs/architecture/fleet-config.md` | Design decisions | derived for `internal/component/config` | "installs it on the running listener at that reload" | agrees | Managed listener reload is not touched. |
| `docs/architecture/fleet-config.md` | Design decisions | derived for `internal/component/config` | "while it is offline, through the post-release fleet web surface" | agrees | Fleet device editing is not touched. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "checks only the kernel capabilities it actually requires" | agrees | No interop suite is touched; the functional tests need no kernel feature. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "End the historical 4.2 api-flow comparison" | agrees | No historical fixture is touched. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "Repair the scoped VPN helper startup race in spec #4" | agrees | That repair is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "The looking glass may serve plain HTTP" | agrees | Listener protocol choice is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "use the shared `listenerTLSMaterial` precedence" | agrees | Certificate selection is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "A certificate that cannot be presented never stops ze from starting" | agrees | Certificate handling at start is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | The API's transport is not touched. |
| `docs/architecture/route-selection.md` | Design decisions | derived for `internal/component/config` | "resolves next hops against directly connected networks" | agrees | Implied plugin loading is not touched, and no engine or config code names a plugin: the evaluator reads statements, never module names. |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived for `internal/component/config` | "After the configured offline grace period from declaration" | agrees | Fleet alarms are not touched. |
| `docs/architecture/config/system-update.md` | Design decisions | derived for `internal/component/config` | "is named by calendar version with a two-digit year" | agrees | Release naming is not touched. |
| `docs/architecture/appliance/self-update.md` | Design decisions | derived for `internal/component/config` | "The automatic update is for Linux only" | agrees | Self-update is not touched. |

## Design presentation

### What changes
- Four kinds of rule a YANG module states are enforced where a config is judged: a node valid only under a condition, a relation that must hold, a combination unique across a list, and one case per choice.
- A module that states a rule Ze cannot evaluate is refused when it is loaded, with the rewrite.
- A default is not used, and a mandatory node is not demanded, where the module's condition for it is false.

### Before and after
- **Before:** a qdisc of type `htb` with `rate 10mbit` validates and the rate is ignored or refused later by the backend. **After:** `ze config validate` says `traffic-control ... qdisc rate` is set and the schema allows it only when `../type = 'tbf'` holds, and gives the `delete` command.
- **Before:** `plugins { dpdk false; }` beside a DPDK interface validates. **After:** refused with the module's sentence, "Configured DPDK interfaces require vpp plugins dpdk true."
- **Before:** two `ethernet` entries with `mac address 02:00:00:00:00:01` validate. **After:** refused naming both entries and the address.
- **Before:** a static route with both `blackhole` and `reject` validates. **After:** refused naming the two cases and the two `delete` commands.
- **Before:** an external plugin's module with `when "count(../x) > 1"` loads and the condition is ignored. **After:** the join is refused: the module, the node, `count()`, and the constructs Ze evaluates.
- A config that breaks none of these rules validates as it does today.

### Alternatives set aside
- **A Go function per statement.** Section 7.21.5 allows it ("specially written code"), and Ze has the registry (`ze:validate`). It needs a function in Ze's binary for every statement, so a module a plugin ships would keep its statements unenforced, and each new statement in Ze's own modules would be ignored until someone wrote its function. The modules already state the rule; a second statement of it in Go is a second copy to keep in step.
- **A complete XPath 1.0 interpreter.** It would accept every module. It is a large machine for the eight operators and one function the modules use, and RFC 7950 does not require it. The language of D-1 grows by one construct when a module needs one, and until then the refusal says so.
- **Evaluate in the per-section walk.** That walk sees one section's map, covers only `validatedSections`, and has no chain of data nodes from the root, so `../../dpdk/interface` and a path into another section cannot be followed. The whole-tree walk already has all three.
- **Accept a module with an expression outside the language and warn.** The config would validate against a rule nobody checked, which is today's defect with a log line.

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Link** -- write the link tests red (`TestRFC7950LinkRefusesExpressionOutsideLanguage`, `TestRFC7950LinkRefusesWhenOnKeyAndWhenCycle`, `TestLinkRefusesMalformedUnique`, `TestEveryRegisteredModuleLinks`, `TestWhenOfUsesAndAugmentConditionsItsNodes`); compile `when`, `must` (with its `error-message`) and `unique` at link, with the D-1 refusal; green.
2. **Phase: Walk** -- write the four evaluation tests and their survivors red; add the checks, the `when` answer and the pruning to the whole-tree walk; add the `ErrorType` members and the D-4 messages with the RFC quote above each check; green.
3. **Phase: Mandatory and defaults** -- write `TestRFC7950MandatoryNotOwedUnderFalseWhen`, `TestMandatoryUnderWhenWithoutTreeIsReported`, `TestRFC7950DefaultNotInUseUnderFalseWhen` red; give the callers the lowered tree and ask the `when` question; green. `TestDeliveredDefaultsOmitFalseWhen` follows the dependency.
4. **Phase: Doors** -- write the load, editor and reload tests red, then green; AC-14's editor tests; correct every repository text a new refusal names (AC-15, R-1).
5. **Phase: Proof and summary** -- promote the functional tests through `/ze-test`; take the discrimination record of each tagged test; rewrite the summary rows (AC-11); have a non-author re-judge the audit rows (AC-12); mark the journal row (AC-13); update the pages of the Documentation checklist. When this spec closes after `spec-validation-walks-every-schema-section.md`, it adds the `{partial}` annotation of RFC7950-8.3-1, moves the tag of `TestRFC7950RunningDatastoreRefusesAViolationAtParse` to RFC7950-8.1-3 if the test judge agrees, and has an independent agent judge the row `partial`.

## Work Not Done

| Item | Destination |
|------|-------------|
| Evaluating a `must` on rpc input (RFC7950-8.1-1, fourth bullet; the rpc half of RFC7950-7.5.3-1) | `plan/release/fixes/spec-config-yang-rpc-mandatory-defaults.md`, which owns the validation of an rpc invocation. This spec gives it the compiled expression and the evaluator. That spec does not name the work yet |
| `if-feature` (bullets of RFC7950-8.1-4 and RFC7950-8.3.1-2) | `plan/post-release/features/spec-config-yang-if-feature.md` |
| A canonical form for address types in `canonicalValue` (R-4) | The type's owner; the BGP peer address is `plan/release/fixes/spec-typed-identity-keys.md` |

## Owned journal rows

The row's choice-case half and its group-supplied leaf are both fixed at HEAD; AC-13 marks it.

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `gate-excludes-part-of-its-population.md` | 2026-10-12 | `bgpMandatoryFailures`, `walkTree`: peer and group half fixed; choice-case half open |

## RFC Documentation

Above each check, the sentence it enforces: Section 7.21.5 and the `when` bullet of Section 8.1 above the `when` check; Section 7.5.3, "All such constraints MUST evaluate to "true" for the data to be valid.", above the `must` check; the last sentence of the first paragraphs of Section 7.8.3 above the `unique` check; Section 7.9.4 and the one-case bullet of Section 8.1 above the case check; Section 6.4 above the link refusal.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 7950 Sections 6.4, 7.5.3, 7.8.3, 7.9.4, 7.21.5, 8.1, 8.3 | Any config judged against any linked module: the four rules are enforced at validate, load, reload and commit; a module outside the language is refused at link | `ze:validate` functions, `ze:required`, and each plugin's own checks keep working beside the schema rules. RULING 6: a section absent from the config is not judged, an owner-approved deviation recorded against RFC7950-7.6.5-1 | The tagged tests of the TDD plan and the five functional tests | `TestRFC7950MandatoryRefusesBGPConfig` and the existing `ze:validate` tests, unchanged |

## Review Gate

| Run | Scope | Lenses | BLOCKER | ISSUE | NOTE | Verdict |
|-----|-------|--------|---------|-------|------|---------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path ./internal/component/config/yang/`, `./le test unit pkg path ./internal/component/config/`, `./le test unit pkg path ./internal/component/cli/`, the named functional tests, and the changed-code lint of each package
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
