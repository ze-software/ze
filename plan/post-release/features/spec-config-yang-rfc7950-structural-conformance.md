# Spec: Post-release RFC 7950 YANG module structural conformance

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | config |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | Full YANG (RFC 7950) conformance runs after the first release (`ai/META-DECISIONS-SITUATIONAL.md`, "Protocol and RFC scope"); v1.0 release fixes cover only the three crashing goyang bugs in `spec-config-yang-loader-structural-checks` (closed in b7e3dc565b). `RFC7950-7.7.2-1` and `RFC7950-7.8.2-1` were moved here from `plan/release/fixes/spec-config-yang-list-key-leaf-list.md` by the owner decision of 2026-11-24 recorded there. |
| RFC gaps | RFC7950-5.1-1, RFC7950-5.5-1, RFC7950-5.6.5-1, RFC7950-6.2.1-1, RFC7950-6.3.1-1, RFC7950-7.1.4-1, RFC7950-7.3-1, RFC7950-7.7.2-1, RFC7950-7.8.2-1, RFC7950-7.9.2-1, RFC7950-7.9.3-1, RFC7950-7.15-1, RFC7950-7.16-1, RFC7950-7.17-1, RFC7950-7.21.2-1, RFC7950-9.2.4-2, RFC7950-9.6.4-1, RFC7950-9.12-2 |
| Depends | `spec-config-yang-loader-structural-checks` (closed in b7e3dc565b), `plan/post-release/engineering/spec-gates-share-one-semantic-population.md` (for `coverPackages` vendor-producer coverage on `RFC7950-9.6.4.2-1`); for `RFC7950-7.7.2-1` only, `plan/release/fixes/spec-config-yang-when-unique-choice.md` (`when` evaluation) and `plan/post-release/features/spec-config-yang-if-feature.md` (`if-feature`); for `RFC7950-7.8.2-1` only, `plan/release/fixes/spec-update-block-name-is-the-list-key.md` (how the BGP `update` list names its entries) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Split out of `spec-config-yang-loader-structural-checks` (closed in b7e3dc565b) on 2026-11-26 per `ai/META-DECISIONS-SITUATIONAL.md` ("Full YANG (RFC 7950) coverage runs after the first release. Before it, YANG work is limited to what blocks something Ze needs.").

Ze loads YANG modules through goyang (`internal/component/config/yang/loader.go::AddModuleFromText`, `Resolve`). The three faults that crash goyang (cyclic `grouping`, cyclic `identity`, and `augment` targeting a non-augmentable node) stay in `spec-config-yang-loader-structural-checks` (closed in b7e3dc565b). The five earlier structural checks that already landed at HEAD (`RFC7950-7.19-1`, `RFC7950-9.4.4-1`, `RFC7950-9.6.4-2`, `RFC7950-7.2.2-1`, and the `RFC7950-9.6.4.2-1` enum assignment plus `goyang-enum-negative.patch`) are retired into `Existing Mechanisms` there.

This post-release spec owns the fifteen non-crashing RFC 7950 structural rows that goyang still accepts without crashing, the four remaining non-crashing clauses of `RFC7950-7.17-1` (whose target-kind crash guard lands in `spec-config-yang-loader-structural-checks.md`), any non-crashing uniqueness clauses of `RFC7950-7.12-1` and `RFC7950-7.18.2-1` needed to remove their `{gap}` rows, the remaining RFC 7950 audit proof work on landed checks (`RFC7950-9.6.4.2-1` and `RFC7950-9.6.4-2`), and the two requirements Thomas moved here on 2026-11-24 from `plan/release/fixes/spec-config-yang-list-key-leaf-list.md`: the default values of a leaf-list (`RFC7950-7.7.2-1`) and the key of a configuration list (`RFC7950-7.8.2-1`).

Note on `rfc/short/rfc7950.md`: the `{gap}` annotations for the rows below cite this spec; they were repointed here from `spec-config-yang-loader-structural-checks`, which closed in b7e3dc565b, and, for `RFC7950-7.7.2-1` and `RFC7950-7.8.2-1`, from `spec-config-yang-list-key-leaf-list` on 2026-12-07.

### Non-crashing RFC 7950 structural rows

| Id | RFC text | Producer or absence |
|----|----------|---------------------|
| RFC7950-5.1-1 | Within a server, all module names MUST be unique. (§5.1) A submodule MUST NOT include different revisions of other submodules than the revisions that its module includes. (§5.1) A module or submodule MUST NOT include submodules from other modules, and a submodule MUST NOT import its own module. (§5.1) For a module or submodule to reference definitions in an external module, the external module MUST be imported. (§5.1) A module MUST include all its submodules. (§5.1) There MUST NOT be any circular chains of imports. (§5.1) When a definition in an external module is referenced, a locally defined prefix MUST be used, followed by a colon (":") and then the external identifier. (§5.1) Multiple revisions of the same submodule MUST NOT be included. (§7.1.6) Note: the §7.2.2 foreign-submodule include clause (`RFC7950-7.2.2-1`) is already landed and `enforced` in `loader_structure.go::moduleIncludeErrors`. | goyang (`vendor/github.com/openconfig/goyang/pkg/yang`, `Modules.Process`); Ze producer `internal/component/config/yang/loader.go::(*Loader).Resolve` |
| RFC7950-5.5-1 | Scoped definitions MUST NOT shadow definitions at a higher scope. (§5.5) | absent in Ze; goyang duplicate checks unverified for nested scopes |
| RFC7950-5.6.5-1 | A server MUST NOT implement more than one revision of a module. (§5.6.5) If a server implements a module A that imports a module B, and A uses any node from B in an "augment" or "path" statement that the server supports, then the server MUST implement a revision of module B that has these nodes defined. (§5.6.5) | `internal/component/config/yang_schema.go::loadYANGModules` |
| RFC7950-6.2.1-1 | All identifiers defined in a namespace MUST be unique. (§6.2.1) Any descendant node may use a typedef and MUST NOT define a typedef with the same name. (§6.2.1) All grouping names defined within a parent node or at the top level of the module or its submodules share the same grouping identifier namespace, and any descendant node MUST NOT define a grouping with the same name. (§6.2.1) | goyang (`Modules.Process`); Ze producer `internal/component/config/yang/loader.go::(*Loader).Resolve` |
| RFC7950-6.3.1-1 | When an imported extension is used, the extension's keyword MUST be qualified using the prefix with which the extension's module was imported. (§6.3.1) If an extension is used in the module where it is defined, the extension's keyword MUST be qualified with the prefix of this module. (§6.3.1) Any supported extension MUST be processed in accordance with the specification governing that extension. (§6.3.1) | `loader.go::checkExtensions`; Ze processes `ze:` extensions in `internal/component/config/yang_schema.go::getSyntaxExtension` and siblings |
| RFC7950-7.1.4-1 | If two different modules that both defined the same prefix are imported, at least one MUST be imported with a different prefix. (§7.1.4) All prefixes, including the prefix for the module itself, MUST be unique within the module or submodule. (§7.1.4) | goyang (`Modules.Process`); Ze producer `internal/component/config/yang/loader.go::(*Loader).Resolve` |
| RFC7950-7.3-1 | The "typedef" statement's argument is an identifier that is the name of the type to be defined and MUST be followed by a block of substatements. (§7.3) The name of the type MUST NOT be one of the YANG built-in types. (§7.3) If the typedef is defined at the top level of a YANG module or submodule, its name MUST be unique within the module. (§7.3) The "type" statement MUST be present. (§7.3.2) | goyang (`Modules.Process`); Ze producer `internal/component/config/yang/loader.go::(*Loader).Resolve` |
| RFC7950-7.9.2-1 | The identifiers of all child nodes MUST be unique within all cases in a choice. (§7.9.2) Schema node identifiers (Section 6.5) MUST always explicitly include case node identifiers. (§7.9.2) The case identifier MUST be unique within a choice. (§7.9.2) | goyang (`Modules.Process`); Ze producer `internal/component/config/yang/loader.go::(*Loader).Resolve` |
| RFC7950-7.9.3-1 | The "default" statement MUST NOT be present on choices where "mandatory" is "true". (§7.9.3) There MUST NOT be any mandatory nodes (Section 3) directly under the default case. (§7.9.3) | absent; `yang_schema.go::flattenChoiceCases` drops choice/case structure |
| RFC7950-7.15-1 | An action MUST NOT be defined within an rpc, another action, or a notification. (§7.15) An action MUST NOT have any ancestor node that is a list node without a "key" statement. (§7.15) | goyang (`Modules.Process`); Ze producer `internal/component/config/yang/loader.go::(*Loader).Resolve` |
| RFC7950-7.16-1 | A notification MUST NOT be defined within an rpc, action, or another notification. (§7.16) A notification MUST NOT have any ancestor node that is a list node without a "key" statement. (§7.16) Mandatory and default leaf/leaf-list semantics in notification instances. (§7.16) | goyang (`Modules.Process`); Ze producer `internal/component/config/yang/loader.go::(*Loader).Resolve` |
| RFC7950-7.17-1 (non-crashing clauses) | Top-level "augment" MUST use `absolute-schema-nodeid`; "augment" under "uses" MUST use `descendant-schema-nodeid`; "augment" MUST NOT add multiple nodes with the same name from the same module to the target node; cross-module augmentation adding mandatory config nodes MUST be conditional with a "when" statement. (§7.17) Note: the crashing target-kind clause (container, list, choice, case, input, output, or notification) is owned by `spec-config-yang-loader-structural-checks` (closed in b7e3dc565b). | goyang (`Modules.Process`); Ze producer `internal/component/config/yang/loader.go::(*Loader).Resolve` |
| RFC7950-7.21.2-1 | A "current" definition MUST NOT reference a "deprecated" or "obsolete" definition within the same module. (§7.21.2) A "deprecated" definition MUST NOT reference an "obsolete" definition within the same module. (§7.21.2) | absent in Ze; goyang status-reference check unverified |
| RFC7950-9.2.4-2 | Multiple range values or ranges MUST be disjoint and in ascending order. (§9.2.4) Each explicit value and range boundary value MUST match the type being restricted or be "min" or "max". (§9.2.4) | goyang `types.go` range parsing; Ze producer `internal/component/config/yang_schema.go::numericRangesFromType` |
| RFC7950-9.6.4-1 | The "enum" statement MUST be present if the type is "enumeration". (§9.6.4) The assigned name string MUST NOT be zero-length and MUST NOT have leading or trailing Unicode `White_Space` characters. (§9.6.4) All assigned names in an enumeration MUST be unique. (§9.6.4) | goyang (`Modules.Process`); Ze producer `internal/component/config/yang/loader.go::(*Loader).Resolve` |
| RFC7950-9.12-2 | When the type is "union", the "type" statement (Section 7.4) MUST be present. (§9.12) | goyang (`Modules.Process`); Ze consumes member types in `internal/component/config/yang/validator.go::(*Validator).validateUnion` |

### Leaf-list defaults and the list key (moved here on 2026-11-24)

Thomas ruled on 2026-11-24 (`plan/release/fixes/spec-config-yang-list-key-leaf-list.md`, "Owner decisions") that the release fix covers leaf-list uniqueness only, and that these two rows move to `plan/post-release/`. This spec owns them: their implementation, their tagged tests in both polarities, their discrimination records, and the removal of their `{gap}` annotations from `standards/rfc/short/rfc7950.md`.

| Id | RFC text | Producer or absence |
|----|----------|---------------------|
| RFC7950-7.7.2-1 | "The default values of a leaf-list are the values that the server uses if the leaf-list does not exist in the data tree." The default values MUST be used when the leaf-list's closest ancestor that is not a non-presence container does not exist in the schema tree; when it is a case node, if a node of the case exists in the data tree or the case is the choice's default case, and no node of another case exists; otherwise, when that ancestor exists in the data tree. "When the default values are in use, the server MUST operationally behave as if the leaf-list was present in the data tree with the default values as its values." The values are those of the "default" statements, in their order for a user-ordered leaf-list, or else one instance of the type's default when the leaf-list has no "min-elements" of one or more. (§7.7.2) | The schema build checks a leaf-list's "default" statements against its type (`internal/component/config/yang_schema.go::(*schemaBuilder).validateLeafDefaults`, called from the `model.NodeLeafList` branch of `yangToNode`), then builds the node with `yangToValueOrArray` or `yangToBracketLeafList` (`internal/component/config/yang_schema_leaflist.go`), whose node types carry no default field. No default value reaches the tree, so none is ever in use. |
| RFC7950-7.8.2-1 | "The "key" statement, which MUST be present if the list represents configuration and MAY be present otherwise, takes as an argument a string that specifies a space-separated list of one or more leaf identifiers of this list. A leaf identifier MUST NOT appear more than once in the key. Each such leaf identifier MUST refer to a child leaf of the list." "All key leafs MUST be given values when a list entry is created." "All key leafs in a list MUST have the same value for their "config" as the list itself." (§7.8.2) | `internal/component/config/yang_schema.go::(*schemaBuilder).yangToList` reads `entry.List.Key`, accepts an empty key on a configuration list, builds the list with no key leaf, and labels its entries from a child marked `ze:display-key`. `list update` (grouping `update-block` in `internal/component/bgp/yang/ze-bgp-conf.yang`) is such a list: it declares no key and marks its `name` leaf `ze:display-key`. Which of the other clauses goyang already refuses is unverified. |

### Remaining RFC 7950 audit proof work on landed checks

| Item | Current state at HEAD | What remains |
|------|-----------------------|--------------|
| `RFC7950-9.6.4.2-1` audit verdict (`weak` -> `enforced`) | Code and goyang vendor patch (`internal/le/vendorpatch/patches/goyang-enum-negative.patch`) and tests (`rfc7950_enum_value_test.go`, `goyang_enum_numbering_test.go::TestGoyangNumbersAnEnumAfterANegativeValue`) are all landed. | Once `plan/post-release/engineering/spec-gates-share-one-semantic-population.md` fixes `internal/le/rfc/discriminate_observe.go::coverPackages` to map `vendor/` producers to their import paths, tag `TestGoyangNumbersAnEnumAfterANegativeValue` positive for `RFC7950-9.6.4.2-1`, record its revert discrimination against `vendor/github.com/openconfig/goyang/pkg/yang/types_builtin.go::Set`, and have an independent `ze-rfc-audit` re-judge `RFC7950-9.6.4.2-1`. |
| `RFC7950-9.6.4-2` audit verdict | Code (`loader_structure.go::enumRestrictionErrors`), tagged pair (`rfc7950_loader_structural_test.go::TestRFC7950EnumRestrictionKeepsTheBaseValue`), and discrimination record (`rfc/discrimination/rfc7950/RFC7950-9.6.4-2.json`) are landed; `{gap}` already left `rfc/short/rfc7950.md`. | Run an independent `ze-rfc-audit` judgment to record the verdict in `rfc/audit/rfc7950/`. |
| `RFC7950-7.12-1` and `RFC7950-7.18.2-1` full RFC tagging and `{gap}` removal | The crashing cycle guards are owned by `spec-config-yang-loader-structural-checks` (closed in b7e3dc565b). | Verify top-level grouping uniqueness (§7.12) and undefined local base identity (§7.18.2), add positive/negative RFC tags and discrimination records, obtain `ze-rfc-audit` verdicts, and clear their `{gap}` rows in `rfc/short/rfc7950.md`. |

## Required Reading

- [ ] `ai/doors/system.md` and `ai/doors/config-yang.md` - config/YANG boundaries and gates
- [ ] `docs/architecture/config/yang-config-design.md` - how `Loader.Resolve`, `checkStructure`, and goyang vendor patches compose
- [ ] `rfc/short/rfc7950.md` and `rfc/full/rfc7950.txt` - exact MUST sentences for each row above
- [ ] `internal/component/config/yang/rfc7950_loader_test.go` - existing untagged pins for what goyang already refuses
- [ ] `plan/release/fixes/spec-config-yang-list-key-leaf-list.md` - the owner decision of 2026-11-24 that moved `RFC7950-7.7.2-1` and `RFC7950-7.8.2-1` here
- [ ] `plan/release/fixes/spec-update-block-name-is-the-list-key.md` - how the keyless BGP `update` list names its entries, which the `RFC7950-7.8.2-1` design must build on

## Current Behavior

Source files read for the two moved rows (2026-12-07):

- [ ] `internal/component/config/yang_schema.go` - `yangToNode` sends a `model.NodeLeafList` through `validateLeafDefaults` and then `yangToValueOrArray`; `yangToList` takes the key from `entry.List.Key`, builds a keyless list when it is empty, and sets `DisplayKey` from a `ze:display-key` child.
- [ ] `internal/component/config/yang_schema_leaflist.go` - `yangToValueOrArray`, `yangToBracketLeafList` and `yangToMultiLeaf` copy type restrictions into the node and no default.
- [ ] `internal/component/bgp/yang/ze-bgp-conf.yang` - `list update` in grouping `update-block` has no `key` statement; its `name` leaf is marked `ze:display-key`.

The current behavior of the other rows is stated in their Producer column, and is re-read when this spec moves to `design`.

## Open Design Questions (to resolve when moving to `design`)

1. For each of the fifteen non-crashing rows, separate what goyang already refuses (pinned untagged in `rfc7950_loader_test.go`) from what Ze must check in `loader_structure.go` (or a goyang vendor patch where post-expansion state is required, such as `7.9.3-1` or `7.17-1` cross-module mandatory `when`).
2. Confirm whether `RFC7950-7.16-1` notification instance semantics belong in `validator.go` rather than `loader_structure.go` (or are already covered elsewhere).
3. `RFC7950-7.7.2-1`: where leaf-list defaults enter the tree (the schema node, the implied view, the config each plugin receives at Stage 2), and how the case-node bullet is judged while `flattenChoiceCases` drops the choice and case structure. The `when` and `if-feature` conditions under which defaults are not in use come from `spec-config-yang-when-unique-choice` and `spec-config-yang-if-feature`.
4. `RFC7950-7.8.2-1`: how `list update` gains a `key` statement while keeping the anonymous update blocks that `spec-update-block-name-is-the-list-key` designs, and so which further directory (`internal/component/bgp/yang`) this spec declares under Subsystems changed.

## Data Flow

### Entry Point

- A YANG module, shipped or joined from an external plugin, reaches the loader and the schema build.
- A config file or a `set` line reaches the parser and the validator.

### Transformation Path

1. The loader resolves the module through goyang; a structural refusal belongs here.
2. The schema build turns each resolved node into a schema node (`yangToNode`, `yangToList`); a leaf-list default would be recorded here.
3. The parser builds the config tree, the validator walks it, and the tree is delivered to each plugin as its config section.

### Boundaries Crossed

- Config reaches a plugin at Stage 2 as JSON, so a leaf-list default in use must reach an external plugin the same way a written value does.

### Integration Points

- `ze config validate`, daemon start and editor commit share the loader, the schema build and the validator.

## Risks & Assumptions

- Adding a key to `list update` changes the config grammar operators write; the configs the repository carries are converted in the same work.

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate` on a config that leaves a defaulted leaf-list unset | → | the schema build's leaf-list default and the tree it delivers | a `.ci` test named at design |
| a YANG module declaring a keyless configuration list, joined at start | → | the loader's key check | a `.ci` test named at design |

## Acceptance Criteria

Rows for `RFC7950-7.7.2-1` and `RFC7950-7.8.2-1`. The rows for the other requirements are written when this spec moves to `design`.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A configuration leaf-list with two `default` statements whose only ancestors are non-presence containers, in a config that does not write it | The validated tree, the config the owning plugin receives, and the config shown with implied values hold both default values, in `default` statement order when the leaf-list is ordered by user | A leaf-list the operator writes holds exactly the written values, with no default added, because defaults are used only when the leaf-list does not exist in the data tree |
| AC-2 | The same leaf-list under a presence container or a list entry | When the ancestor exists in the data tree, the leaf-list's defaults are in use as in AC-1 | When the ancestor does not exist, no leaf-list appears, because the RFC uses the defaults only if the ancestor exists |
| AC-3 | The same leaf-list directly under a case of a choice | Its defaults are in use when a node of that case exists, or when the case is the choice's default case and no node of another case exists | When a node of another case exists, the defaults are not in use, because that case is the one selected |
| AC-4 | A leaf-list with no `default` statement whose type has a default value | The leaf-list holds one instance of the type's default when its defaults are in use | A leaf-list with `min-elements` of one or more gets no default, because the RFC gives it none |
| AC-5 | A defaulted leaf-list whose ancestor carries a `when` that evaluates to false, once `spec-config-yang-when-unique-choice` has landed | The defaults return as soon as the condition evaluates to true | While the condition is false, the defaults are not in use, because the RFC says so |
| AC-6 | A YANG module declaring a configuration list with no `key` statement, shipped or joined from an external plugin | The load is refused with a message naming the module, the list path, RFC 7950 Section 7.8.2, and the fix (declare a `key`) | A keyless list that does not represent configuration (`config false`, rpc input or output, a notification) loads, because the RFC makes the key optional there |
| AC-7 | A key naming one leaf twice, a key naming a leaf that is not a child of the list, a key leaf whose `config` differs from the list's | Each is refused at load with a message naming the clause of Section 7.8.2 it breaks and the fix | A key leaf defined in a grouping the list uses loads, because the RFC allows it |
| AC-8 | Every `-conf` module Ze ships, `list update` included | Each loads under the AC-6 and AC-7 checks; `list update` declares a key, and every config, `.ci` body and fixture the repository carries loads or is converted in the same work | None: a shipped module that fails the check is a defect of this spec |
| AC-9 | `standards/rfc/short/rfc7950.md`, rows RFC7950-7.7.2-1 and RFC7950-7.8.2-1 | Each row carries tagged tests in both polarities with discrimination records, and its `{gap}` annotation is removed | None: the rows are this spec's to close |
| AC-10 | Two spellings of one IP address (`2001:db8::1` and `2001:DB8:0::1`) as two keys of one list, or two members of one leaf-list, outside the BGP peer address (taken on 2026-12-30 from `spec-config-yang-list-key-leaf-list`, not designed yet) | Ze stores the canonical format RFC 6991 gives the type and refuses the second as a duplicate, on every write path. Today `addressType.normalize` (`internal/component/config/setparser.go`) does this only for a value of Ze's own `address` type written without a prefix length | The BGP peer address: `plan/release/fixes/spec-typed-identity-keys.md` owns it |

## 🧪 TDD Test Plan

### Unit Tests

| Test | Package | Validates | Status |
|------|---------|-----------|--------|
| leaf-list default tests, named at design | `internal/component/config` | AC-1 to AC-5 | planned |
| keyless configuration list tests, named at design | `internal/component/config/yang` | AC-6 and AC-7 | planned |

## Subsystems changed

- `internal/component/config` - the schema build records and applies leaf-list defaults
- `internal/component/config/yang` - the loader refuses a configuration list without a valid key, and the other structural checks this spec owns

## Implementation Steps

1. **Phase: Design** - resolve the open design questions and write the remaining acceptance criteria.
2. **Phase: Implement** - one phase per group of rows, each with its tagged tests and discrimination records.

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path internal/component/config/` and `./le go lint run scope "internal/component/config/..."`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
