# Spec: Config lists carry a key and leaf-lists carry unique values and every default

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Required correctness of shipped configuration, routing or forwarding behavior; existing partial implementations and remaining proof are retained. |
| Scope | config |
| Depends | `plan/release/fixes/spec-validation-walks-every-schema-section.md` lands first, and no phase of this spec is implemented before it. The walk that carries this check reaches every top-level section only once that spec lands; until then `bgp` and every section outside `validatedSections` is a section this check does not see, and the file parser's skip, which this spec deletes, is all that keeps a repeat there from loading twice (R-3) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions (2026-11-24)

| Requirement | Decision |
|-------------|----------|
| `RFC7950-7.7-1` (duplicate leaf-list values) | Keep in v1.0 release fixes: refuse duplicate leaf-list values at validate and commit. |
| `RFC7950-7.7.2-1` (multi-default leaf-lists) and `RFC7950-7.8.2-1` (keyless config lists) | Move both remaining RFC 7950 loader rows to `plan/post-release/` so this release-fix spec covers leaf-list uniqueness only. |

## Task

A leaf-list in Ze's configuration can hold the same value twice, and no check
refuses it. RFC 7950 Section 7.7 says: "In configuration data, the values in a
leaf-list MUST be unique." Thomas ruled on 2026-11-24 that Ze refuses a
duplicate leaf-list value at validate and at commit, and that this spec covers
that one rule.

Four things are wrong at HEAD.

1. The validator never compares the members of a leaf-list. The leaf-list
   branch of `(*Validator).walkTree` (`internal/component/config/yang/validator.go`)
   checks the count (`checkCardinality`) and each member's type, and nothing
   else. The tree writers that state a whole list store the members exactly as
   they are given: `Tree.SetSlice`, `Tree.SetLeafListMembers` and
   `Tree.SetMemberStates` (`internal/component/config/tree.go`). A whole-list
   write that names a value twice stores it twice, and the config loads. The
   table "Where a repeat can enter" below names which write is a whole-list
   write and which adds one member.
2. The file parser hides the duplicate instead of refusing it.
   `storeBracketLeafList` and `storeValueOrArray` in
   `internal/component/config/parser_list.go` call `Tree.AppendSlice`, whose
   body `appendMembersLocked` skips a value the leaf-list already holds. A
   file that writes `member [ eth0 eth0 ];` loads as one `eth0` with no
   message, so `ze config validate` accepts a text the owner decision refuses.
   The REST, gRPC and gNMI commit check validates the candidate as a file
   (`configValidationHookWithStore`, `cmd/ze/hub/api.go`), so it reads a
   candidate that holds a value twice as holding it once, and commits it.
3. Two spellings of one value are two values to every comparison but the
   integer and decimal64 ones. `canonicalValue`
   (`internal/component/config/yang/validator_instance.go`) answers the
   canonical form of an integer and of a decimal64 and answers every other
   type as written, so a union whose member is an integer, a leafref to an
   integer leaf and a bits value written in two orders each compare as text.
4. A deactivation marker can hide a repeat. The marker of a leaf-list member
   is keyed by value (`inactiveMembers`), so it covers every copy of that
   value. `Tree.DeactivateMultiValue` and `Tree.MergeContainer` refuse to
   mark a value the list holds twice, and `Tree.SetLeafListMembers` and
   `Tree.SetMemberStates` do not: a whole-list write of `[ eth0 eth0 ]` over a
   deactivated `eth0` leaves both copies deactivated. The validator reads the
   members in effect (`Tree.ToMap`, which leaves a deactivated member out),
   sees no `eth0`, and the commit passes. The saved file then reads back
   differently, so a commit and the reload of what it saved disagree.

The fix has one rule and one invariant.

The rule: the validator refuses a configuration leaf-list whose members in
effect hold one value twice, compared in canonical form. It is one check in
the leaf-list branch of `walkTree`, so it judges the stored data whatever
wrote it. The file parser stops dropping the repeat, so the rule sees it.

The invariant: the tree never holds a deactivation marker for a value its
leaf-list holds more than once, so the members in effect that the validator
reads never hide a repeat. `DeactivateMultiValue` and the block merge already
keep it; `SetLeafListMembers` and `SetMemberStates` are brought to it. A file
cannot break it, because the file parser places each marker through
`DeactivateMultiValue`.

A deactivated member is not in effect: it is not part of the configuration
data RFC 7950 Section 7.7 speaks of, and `ToMap`, `GetSlice` and every plugin
payload already leave it out. A leaf-list that holds `7` in effect and `+7`
deactivated holds one value. Activating `+7` makes it two, and that commit is
refused.

### Where a repeat can enter

A write either states the whole list or adds one member. A member add of a
value the list already holds writes nothing (`Tree.AddMultiValueMember`), and
that is the behavior to keep: it is the merge of RFC 7950 Section 7.7.9, which
creates an entry only "if it does not exist".

| Path | Writer | Kind of write | Today | After |
|------|--------|---------------|-------|-------|
| File, one statement or repeated statements in one block, both leaf-list kinds | `storeBracketLeafList`, `storeValueOrArray` through `Tree.AppendSlice` | Whole list | The repeat is dropped without a message | Stored as written; the validator refuses it |
| File, a repeated value with a deactivated copy (`[ eth0 inactive:eth0 ]`, `[ inactive:eth0 inactive:eth0 ]`) | `storeValueOrArray`, which passes over the refusal of `Tree.DeactivateMultiValue` for a leaf-list that is not `ze:ordered` | Whole list | One `eth0`, deactivated | Both copies are stored and `DeactivateMultiValue` places no marker on a value held twice, so both are in effect and the validator refuses the list as it refuses `[ eth0 eth0 ]`. The parser code does not change; its comment, which says the value is unique there, does |
| File, one container written in two blocks | `Tree.mergeFrom` | Merge | The members written the same are united; a `ze:ordered` leaf-list keeps its repeats | Unchanged |
| Set line on a plain leaf-list (`ValueOrArrayNode`), bare or in brackets | `storeValueOrArrayMembers`, which calls `Tree.AddMultiValueMember` once per item | Member add, once per item | `set <path> [ a a ]` is `set <path> a` twice: the second names a held member and writes nothing | Unchanged. No repeat reaches the tree, so nothing is refused |
| Set line on a bracket leaf-list (`BracketLeafListNode`) | `setBracketLine` through `Tree.SetSlice` | Whole list | Stored twice, and loads | Stored twice; the validator refuses it |
| Set-meta `replace-members` line | `Tree.SetLeafListMembers` | Whole list | Stored twice, and loads; a marker on the value hides both copies | The validator refuses it; with a marker on the value, the writer refuses |
| Editor, REST, gRPC and gNMI `set` of a plain leaf-list | `(*Editor).SetValue`, then `setLeafListMember` | Member add | A held member writes nothing | Unchanged |
| Editor, REST, gRPC and gNMI `set` of a bracket leaf-list | `(*Editor).SetValue`, then `storeLeaf` and `Tree.SetLeafListMembers` | Whole list | Stored twice; the editor commit validates the tree and the API commit validates its text, which drops the repeat | Refused at commit on both; with a marker on the value, the write itself is refused |
| Web editor member save | `Tree.SetMemberStates` on a copy, which is then written as set lines and loaded through the set parser | The two set-line rows above | As those rows | As those rows; a member sent both active and deactivated is refused by the writer |
| ExaBGP migration | `Tree.SetSlice` in `internal/exabgp/migration/migrate_bus.go` | Whole list | Every list is the sorted keys of a map, or sorted and compacted, so it holds no repeat | Unchanged. The migration states each list from a set, so it cannot write a repeat (A-6) |
| Copies of a list another tree holds (commit, discard, the running map) | `Tree.SetMemberStates` | Copy | Carries what the source holds | Unchanged: the source obeys the invariant, so the copy does |

A plain leaf-list and a bracket leaf-list differ here because their set lines
always have: a set line of a bracket leaf-list "states the whole list"
(`setBracketLine`), and a set line of a plain leaf-list adds members. This
spec keeps both meanings.

### How two members are compared

`canonicalValue` is the one function that answers the form two values are
compared in. The leaf-list rule uses it, and it is extended where RFC 7950
Section 9 gives a type a canonical form it does not yet answer. Its other
callers (the leafref instance check, the list key index, a key predicate) get
the same answer, which Section 9.1 asks of them too: "any XPath expression
evaluations are done using the canonical form if the data type has a
canonical form".

| Type | RFC 7950 | Compared as | Change |
|------|----------|-------------|--------|
| Integers | 9.2.2 | The number: `+7`, `07` and `7` are one value | None |
| decimal64 | 9.3.2 | `canonicalDecimal64`: `1.50` and `1.5` are one value | None |
| string, and every type derived from it | 9.4.2: "The canonical form is the same as the lexical representation. No Unicode normalization of string values is performed." | The stored text. The canonical formats RFC 6991 gives its address types are not RFC 7950's and are not applied; the one spelling Ze does unify, a bare host stored as its prefix (`NormalizeLeafListMember`), is unified by the writers before the comparison | None |
| boolean, enumeration | 9.5.2, 9.6.2 | The stored text: one lexical form per value | None |
| bits | 9.7.3: "the bit values are separated by a single space character and they appear ordered by their position" | The set bit names in position order, joined by one space. `validateBits` accepts the names in any order, so `b a` and `a b` are one value | New arm |
| binary | 9.8.3: "follows the rules of "Base 64 Encoding" in [RFC4648]" | The stored text. `validateBinary` accepts only strict, padded base64 with no line break, so each octet string has one accepted text | None |
| leafref | 9.9.5: "The canonical form of a leafref is the same as the canonical form of the leaf it references." | The canonical form under the type of the referenced leaf (`leafrefTarget`), followed through a leafref to a leafref. A path that does not resolve leaves the value as written | The leaf-list rule resolves the target; the instance check already passes the target's type |
| union | 9.12.3: "The canonical form of a union value is the same as the canonical form of the member type of the value." | The canonical form under the member type of the value, which is the first member type that accepts it, in the order `validateUnion` tries them (Section 9.12: "in the order they are specified in the "type" statement, until a match is found") | New arm |
| identityref, instance-identifier | 9.10.4, 9.13.3: "this type does not have a canonical form" | The stored text (Section 9.1: "the exact format is implementation dependent"). No configuration leaf-list in the shipped modules has either type | None |

A value that does not parse under its type is compared as written, as today:
the type check has already refused it, and it equals only itself.

A leaf-list marked `ze:ordered` is a sequence, not a set: an AS path prepend
writes one AS several times and an MPLS label stack may repeat a label
(`Tree.AppendSequence`). That is an extension Ze declares in its own extension
module, the operator selects it by using such a leaf-list, and it keeps its
repeats.

The rows below are the sentences of RFC7950-7.7-1, the one requirement row of
`standards/rfc/short/rfc7950.md` this spec owns, and the two rows the owner
decision moved away.

| Id | RFC text | Producer or absence | Owner |
|----|----------|---------------------|-------|
| RFC7950-7.7-1 | "In configuration data, the values in a leaf-list MUST be unique." (Section 7.7) | `(*Validator).walkTree`, leaf-list branch: no comparison of members | This spec |
| RFC7950-7.7-1 | "The definitions of the default values MUST NOT be marked with an "if-feature" statement." (Section 7.7) | Ze accepts no `if-feature` | `plan/post-release/features/spec-config-yang-if-feature.md` |
| RFC7950-7.7-1 | "Conceptually, the values in the data tree MUST be in the canonical form (see Section 9.1)." (Section 7.7) | `canonicalValue` answers the canonical form of the integer and decimal64 types only. This spec completes it for the types of the table above and compares in it; the stored text is not rewritten, which the word "conceptually" allows | This spec, for the comparison |
| RFC7950-7.7.2-1 | Default values of a leaf-list (Section 7.7.2) | The leaf-list branch of the schema build reads no default | `plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md`, by the owner decision above |
| RFC7950-7.8.2-1 | A configuration list carries a key (Section 7.8.2) | The schema build tolerates a keyless list: `list update` in `internal/component/bgp/yang/ze-bgp-conf.yang` declares no key and labels its entries with a `ze:display-key` leaf | The same post-release spec, by the owner decision above |

## Required Reading

- [ ] `ai/doors/config-yang.md` - the config and YANG boundaries
  → Constraint: `ze config validate`, the daemon load and the editor commit all judge a config through `config.ValidateCustomSections`; a rule that lives only in a parser is not seen by the editor's whole-list writers.
  → Constraint: the walk checks only the sections in `validatedSections` until `spec-validation-walks-every-schema-section` lands ("A `ze:validate` can be declared and never run").
- [ ] `docs/architecture/config/yang-config-design.md` - the validation layers and where a validator runs
  → Decision: schema constraints (type, range, cardinality) are checked by the YANG validator walk, not by each parser.
- [ ] `docs/architecture/config/syntax.md`, `## Design decisions`, row of 2026-12-05
  → Constraint: repeated members of a leaf-list are values and keep a rule of their own, apart from the rule on list entries that share a key. This spec states that rule.
- [ ] `standards/rfc/short/rfc7950.md`, and `standards/rfc/full/rfc7950.txt` at Sections 7.7, 7.7.9, 9.1 and the Canonical Form subsection of each type of Section 9
  → Constraint: uniqueness binds configuration data; canonical form is the form two values are compared in, and Section 9 says which types have one (the table "How two members are compared").
  → Constraint: Section 7.7.9 makes a merge create a leaf-list entry only "if it does not exist", so a member add of a held value is not an error.
- [ ] `ai/rules/rfc-compliance.md`
  → Constraint: the default path (a leaf-list with no `ze:ordered`) complies; the `ze:ordered` extension stays and is described as an extension.

## Current Behavior

**Source files read:**
- [ ] `internal/component/config/yang/validator.go` - the leaf-list branch of `walkTree` reads the members with `leafListItems`, checks `checkCardinality`, then each member with `validateEntry` and `applyCustomValidators`. No member is compared with another.
- [ ] `internal/component/config/yang/validator_instance.go` - `canonicalValue` answers the form two values of a type are compared in ("+1", "01" and "1" agree for an integer, "1.50" and "1.5" for a decimal64) and answers every other kind as written; `sameValue` compares through it. Its callers are the leafref instance check (`checkLeafrefInstance`, which passes the type of the resolved target), `instanceSet`, the list key (`canonicalKey`) and the key predicate.
- [ ] `internal/component/config/yang/validator_lexical.go` - `validateBits` accepts the bit names in any order, separated by spaces, and refuses a name written twice. `validateBinary` accepts strict padded base64 and refuses a line break.
- [ ] `internal/component/config/tree.go` - `appendMembersLocked` skips a value already held when `dedup` is true (`AppendSlice`) and keeps every value when false (`AppendSequence`). `SetSlice` stores a clone of the items it is given and clears the markers. `AddMultiValueMember` returns without writing when the leaf-list already holds the value, active or deactivated. `mergeFrom` adds each member of the second block that the first does not hold as text (`slices.Contains`), and keeps every member of a leaf-list `keepsRepeats` answers for. `setActiveMembersLocked` (behind `SetLeafListMembers`) keeps the marker of every value the new list names, and `SetMemberStates` sets a marker for every state marked inactive; neither counts the copies. `DeactivateMultiValue` refuses a value the list holds more than once, and `checkMergedRepeatsLocked` refuses a merge that would leave one. `toMap` emits the members `activeMembersLocked` answers, so a deactivated member is absent from what the validator reads.
- [ ] `internal/component/config/parser_list.go` - `storeBracketLeafList` and `storeValueOrArray` validate the members, normalize them (`normalizeLeafListMembers`), then call `AppendSequence` for an `Ordered` node and `AppendSlice` otherwise. `storeValueOrArray` then deactivates each member written with the `inactive:` prefix and reports the refusal of `DeactivateMultiValue` only when the node is `Ordered`. A search of `internal`, `cmd` and `pkg` finds no other caller of `AppendSlice`.
- [ ] `internal/component/config/setparser.go` - on a `ValueOrArrayNode`, `storeValueOrArrayMembers` calls `AppendSequence` for an ordered node and otherwise adds each item with `Tree.AddMultiValueMember`, whether the line wrote brackets or not; `storeWholeLeafListNop` calls `SetLeafListMembers` for an ordered node. On a `BracketLeafListNode`, `setBracketLine` replaces the list with `SetSlice` and deactivates again each member that was deactivated, returning the refusal of `DeactivateMultiValue`.
- [ ] `internal/component/config/setparser_meta.go` - a `replace-members` line writes the list with `SetLeafListMembers`; any other line takes the member-add path of the set parser.
- [ ] `internal/component/cli/editor_commands.go` - `(*Editor).SetValue` adds one member to a plain leaf-list (`setLeafListMember`, `AddMultiValueMember`) and writes a bracket leaf-list whole (`storeLeaf`, `SetLeafListMembers`).
- [ ] `internal/component/api/config_session.go` - `ConfigSessionManager.Set` and `SetSegments` call the editor's `SetValue`; `Commit` hands the candidate text to the validation hook.
- [ ] `cmd/ze/hub/api.go` - `configValidationHookWithStore` validates the candidate text with `ValidateContentWithContext`, the walk `ze config validate` runs. The REST and gRPC sessions and the gNMI sessions (`cmd/ze/hub/service_gnmi.go`) install it.
- [ ] `internal/component/web/handler_graphical_values.go` - the member save calls `SetMemberStates` on a clone of the candidate, serializes the clone as set lines and loads them into the editor.
- [ ] `internal/exabgp/migration/migrate_bus.go` - every `SetSlice` there is given the sorted keys of a map, a one-member list, or a slice sorted and compacted.
- [ ] `internal/component/config/validate_sections.go` - `ValidateCustomSections` runs `ValidateTreeAllModules` over each section of `validatedSections`, lowered with `ToMap`, then the mandatory and reference walks. `refuseInvalidCustomSections` turns the findings into the load's refusal.
- [ ] `internal/component/config/cli/cmd_validate.go` - `ze config validate` calls `config.ValidateCustomSections` and prints each finding; `ValidateContentWithContext` is the same run for a caller that holds the text.
- [ ] `internal/component/cli/validator.go` - `(*ConfigValidator).sectionErrors`, the editor's commit check, calls `config.ValidateCustomSections` on the candidate tree.
- [ ] `internal/component/config/yang_schema.go` - `getOrderedExtension` reads `ze:ordered` from a schema node and documents the sequence leaf-list.
- [ ] `internal/component/bgp/yang/ze-bgp-conf.yang` - `list update` carries no key; its `name` leaf is marked `ze:display-key`. Read only to place RFC7950-7.8.2-1, which this spec does not change.

**Behavior to preserve:**
- A `ze:ordered` leaf-list keeps every repeat, in order, on every path.
- A member add naming a member the leaf-list already holds, active or deactivated, leaves the leaf-list unchanged and is not an error: it writes a value the data already has. A set line on a plain leaf-list is a member add for each item it names, with or without brackets, so `set <path> [ a a ]` stores `a` once and commits.
- One container written in two blocks keeps the union of the members the two blocks write the same (`Tree.mergeFrom`).
- Member order and the mirror value of a leaf-list are untouched. A deactivation marker is untouched wherever its value is held once.
- A deactivated member is not judged: not for uniqueness, and, as today, not for type or count.
- Every other check of the leaf-list branch (cardinality, member type, `ze:validate`) reports as it does today.
- The new finding is a section finding like a type or cardinality finding: validate, reload, commit and daemon start each treat it as they treat those today. Nothing about what a start keeps or leaves out changes.
- The stored text of a member is not rewritten into its canonical form.

**Behavior to change:**
- A configuration leaf-list that is not `ze:ordered` and holds one value twice in effect is refused by the validator, on every path that validates.
- The file parser no longer drops a repeated member: it stores what the file wrote, and the validator refuses it.
- A file that writes a value twice with one or both copies marked `inactive:` is refused by the validator as a repeat, where today it loads as one deactivated member.
- `Tree.SetLeafListMembers` and `Tree.SetMemberStates` refuse a write that would leave a marker on a value the written list holds more than once.
- A union, a leafref and a bits value are compared in canonical form, in the leaf-list rule and in every other caller of `canonicalValue`.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The validator's leaf-list branch | `internal/component/config/yang/validator.go`, `(*Validator).walkTree` | Checks the member count and each member's type and `ze:validate` | Extends: the uniqueness check is one more check of the same branch, reporting through the same error list |
| Canonical comparison | `internal/component/config/yang/validator_instance.go`, `canonicalValue` and `sameValue` | Compares a leafref value and a list key in canonical form, for the integer and decimal64 types; every other type as written | Extends: the leaf-list members are compared with the same function, and the function gains the union and bits forms RFC 7950 Section 9 defines. No second comparison is written beside it |
| Leafref target resolution | `internal/component/config/yang/validator_instance.go`, `leafrefTarget` | Resolves the leaf a leafref names, for the instance check | Extends: the leaf-list rule asks it for the type a leafref member is compared under |
| Union member choice | `internal/component/config/yang/validator.go`, `validateUnion` | Accepts a value under the first member type that accepts it | Extends: the canonical form of a union value is taken under that same member type, found the same way |
| Block merge | `internal/component/config/tree.go`, `Tree.mergeFrom` and `keepsRepeats` | Unites the members two blocks of one container write the same; keeps the repeats of a `ze:ordered` leaf-list | Does not change. Two blocks that write one value in two spellings are not united, so the validator refuses them, as it refuses the two spellings in one block (AC-5) |
| The marker never covers a repeat | `internal/component/config/tree.go`, `Tree.DeactivateMultiValue` and `checkMergedRepeatsLocked` | Refuse to leave a deactivation marker on a value the list holds more than once | Extends: `SetLeafListMembers` and `SetMemberStates`, the two writers that carry markers and do not check, refuse the same state. The file parser already places its markers through `DeactivateMultiValue`, so a repeat a file writes stays in effect and is seen |
| Active view | `internal/component/config/tree.go`, `toMap` and `activeMembersLocked` | Leaves a deactivated member out of what the validator, the plugins and gNMI read | Does not change: the rule judges the members in effect, and the invariant above keeps that view from hiding a repeat |
| The section walk | `internal/component/config/validate_sections.go`, `ValidateCustomSections` | Carries every validator finding to `ze config validate`, the load and the editor commit | Does not change: the new finding travels the route every validator finding takes |
| Set semantics in the file parser | `internal/component/config/tree.go`, `AppendSlice` and `appendMembersLocked` | Skips a value the leaf-list already holds, by text | Replaces: the skip hides the duplicate the owner decision refuses and misses two spellings of one value. The accumulating write keeps what was written; the `dedup` argument and the skip are deleted, not kept beside the new check |
| The sequence leaf-list | `internal/component/config/yang_schema.go`, `getOrderedExtension`; `Tree.AppendSequence` | Keeps repeats where a repeat is data (AS path prepend, label stack) | Does not apply the new check: the extension is the declared exception and stays |
| Member add | `internal/component/config/tree.go`, `AddMultiValueMember`; called by the set parser for every item of a plain leaf-list line and by the editor's `setLeafListMember` | Adds a named member only when the leaf-list does not hold it | Does not change: naming a held member writes nothing, which is the preserved behavior and the merge of RFC 7950 Section 7.7.9. A bracket line on a plain leaf-list reaches it once per item, so it stores no repeat and is not a whole-list write |
| API commit check | `cmd/ze/hub/api.go`, `configValidationHookWithStore` | Validates the candidate's text with the walk `ze config validate` runs | Does not change: once the file parser keeps the repeat, this check refuses the candidate it accepts today |

## Design documents

Seventy-eight decision rows sit on the pages derived for `internal/component/config`, `internal/component/cli`, `internal/component/web`, `cmd/ze/hub` and `test/parse`. Four say something about a leaf-list or about how a refusal is carried (the system door's message rule, the two leaf-list rows of `syntax.md` and `core-design.md`, and the start rule of `core-design.md`); the others decide subjects this change does not reach, and each of those rows says in a few words why the change stays clear of what the row forbids.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "**Every message a user sees names the problem, why, and the exact fix**" | agrees | The validator's refusal names the leaf-list path, the repeated value in each spelling written, the RFC rule and the fix (AC-1). The whole-list writers' refusal names the leaf-list, the value, that it is deactivated and written more than once, and the fix (AC-9). Both reach the CLI, the web and the API through the routes that already carry a commit refusal and a `set` refusal. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "Repeated members of a leaf-list are values, not entries, and keep their own rule" | agrees | This spec is that rule: a repeated member is judged as a value, by uniqueness of the members in effect in canonical form, and no list entry or key is touched. The row's rule for entries (a deactivated entry never shares its key) is not borrowed: a leaf-list may hold a value in effect and another spelling of it deactivated. What it may not hold is a marker on a value written twice, which the tree could never tell apart and already refuses in two writers. The lists that keep several entries under one key are not leaf-lists and are not judged here. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "The short form at the edge of the tree is a screen display only" | agrees | No printer changes: a leaf-list prints as it does today in every form. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "A list the printer groups into one multi-entry block" | agrees | Grouped lists and their one-line form are not touched; a leaf-list is not a grouped list. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "is not shown in the view under that context's path" | agrees | The finding is reported on the leaf-list's own line through the existing hint route; where a hint is drawn is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Member-at-a-time editing stays: `set` of a new member adds it, `set` of a held member writes nothing, `delete` and `insert` are unchanged. The two address leaf-lists are plain leaf-lists, so a set line that names one address twice, in brackets or not, is two member adds and stores it once. Only a whole-list statement that names one value twice, such as the file's `source-address [ a a ];`, is refused. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | The new finding is one more section finding. What a start does with a section finding (leave the service out, or hold the boot for an essential one) is decided by the existing start path and is not changed. No new parse-time refusal is added: a file that writes a value twice with a deactivated copy is stored and reaches the same section finding, so it is treated at start as any other invalid value of its section. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is superseded for the start" | agrees | The data-plane mismatch verdict is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Which services hold the boot is not touched; a duplicate in an essential service's section is refused as any other invalid value there is. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "ze keeps only the management plane running" | agrees | Plugin boot failure handling is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The data-plane gate is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "by one verdict that is the same at each" | agrees | The data-plane verdict is not touched. The uniqueness finding is likewise one finding of one walk that validate, load and commit share. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The VPP firewall verifier, not a YANG annotation" | agrees | No `ze:backend` annotation and no verifier is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "Every data-plane selector names the plane it programs" | agrees | No selector value is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP session or filter configuration is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "exposed in two authoring forms" | agrees | The policy statement and built-in chain references are not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | The export chain's built-in steps are not touched. A filter list that is `ze:ordered` keeps its repeats; one that is not is judged like any leaf-list (R-4). |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "use standard last-write-wins folding" | agrees | Next-hop folding is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Next-hop address support is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Route origination is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is published through one queryable implied-filter seam" | agrees | Implied members are shown beside what the operator wrote and are not written into the leaf-list the validator reads. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "reaches the peers without the reactor lock `r.mu`" | agrees | The reactor is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is reported for the affected peers" | agrees | Peer definition failures are not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Commit-time peer retry is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "flow through `locrib` and `sysrib` in the hybrid router model" | agrees | MPLS route installation is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "use/store the hash of the yang we pre-compiled" | agrees | A YANG input changes only if a node gains `ze:ordered` under R-4, and then through the normal regeneration, so no stale compiled schema is used. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG file is added to Git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "follow shell key conventions" | agrees | No key binding is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "The pipe wins" | agrees | No command or pipe is added or changed. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "A pipe operation works on the answer of the command before it" | agrees | No pipe operation is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "reserve storage for its restart marker before it is needed" | agrees | The restart marker is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "renders its scalar key-value block above" | agrees | No renderer is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "are declared command-owned pipe operations" | agrees | No BGP peer view is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "no `request interface` command" | agrees | No command is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "Every engine operation names the message it carries" | agrees | No engine operation is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "never drops events on queue overflow" | agrees | Event delivery is not touched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "is dropped when it fails, and ze starts without it" | agrees | Plugin boot is not touched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "mints one internal, non-wire boolean grant" | agrees | No grant is touched. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived for `internal/component/config` and `internal/component/cli` | "starts each declared external program in query mode" | agrees | Offline validation still joins a declared external plugin's schema first; a leaf-list that schema declares is then judged by the same rule. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "it keeps the line intact and places an inline `# implied: ...` comment" | agrees | The `\| implied` display is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "Everything on the bus is a participant named by its configuration path" | agrees | Bus participants are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "replaces the destinations its messages have by registration" | agrees | What a written `send > to` list means is not touched; if that list is a non-ordered leaf-list, naming one destination twice is refused, which changes no destination. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "limits who may address a participant" | agrees | The meaning of an absent or empty list is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "A send and a receive allow-list of message names" | agrees | Absent and empty keep their meanings; the bus still enforces the lists. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "compile into one filter per participant" | agrees | Filter compilation is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "The bus does not arbitrate between participants" | agrees | No arbitration is added. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | The display is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "Keep allowing plaintext gNMI on loopback" | agrees | Listener TLS rules are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "is controlled on the bus only, never on a BGP peer" | agrees | No RIB distribution setting is added anywhere. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "refuse to start Looking Glass unless auth-mode" | agrees | Looking-glass authentication is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Login form + session cookie" | agrees | No login surface is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Gate the JSON API under the same per-user authentication" | agrees | No API route is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Enforce each authenticated user's RBAC profile" | agrees | Authorization is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "is sent to the login page and returned to the page it asked for after login" | agrees | No redirect is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "are both named `secret` on every surface" | agrees | No leaf is renamed. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Looking-glass transport is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The API's transport rule is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "uses the active saved filter records in an existing backup" | agrees | Restore is not touched. A restored config that holds a duplicate is refused by the same walk a load runs. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "stage the selected configuration with its filter inputs" | agrees | Restore staging is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is not touched. |
| `docs/architecture/fleet-config.md` | Design decisions | derived for `internal/component/config` | "installs it on the running listener at that reload" | agrees | Managed listener reload is not touched. |
| `docs/architecture/fleet-config.md` | Design decisions | derived for `internal/component/config` | "while it is offline, through the post-release fleet web surface" | agrees | Fleet device editing is not touched. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "checks only the kernel capabilities it actually requires" | agrees | No interop suite is touched; the new functional test needs no kernel feature. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "End the historical 4.2 api-flow comparison" | agrees | No historical fixture is touched. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "Repair the scoped VPN helper startup race in spec #4" | agrees | That repair is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "The looking glass may serve plain HTTP" | agrees | Listener protocol choice is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "use the shared `listenerTLSMaterial` precedence" | agrees | Certificate selection is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "A certificate that cannot be presented never stops ze from starting" | agrees | Certificate handling at start is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | The API's transport is not touched. |
| `docs/architecture/route-selection.md` | Design decisions | derived for `internal/component/config` | "resolves next hops against directly connected networks" | agrees | Implied plugin loading is not touched. |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived for `internal/component/config` | "After the configured offline grace period from declaration" | agrees | Fleet alarms are not touched. |
| `docs/architecture/config/system-update.md` | Design decisions | derived for `internal/component/config` | "is named by calendar version with a two-digit year" | agrees | Release naming is not touched. |
| `docs/architecture/appliance/self-update.md` | Design decisions | derived for `internal/component/config` | "The automatic update is for Linux only" | agrees | Self-update is not touched. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived for `internal/component/web` | "A missing relay grant stays visible while the device is offline" | agrees | Fleet alarms are not touched; the change in the web package is the config editor's member save. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived for `internal/component/web` | "Show a new alarm only if fresh samples qualify" | agrees | Resource alarms are not touched. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived for `internal/component/web` | "show its toast to an authorized viewer of the affected device" | agrees | Alarm toasts are not touched. The member save's refusal is shown where that save already shows its errors. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived for `internal/component/web` | "Leave unstarted devices on their prior version" | agrees | Staged rollout is not touched. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived for `internal/component/web` | "Add the device Alarms tab" | agrees | The fleet device page is not touched. |
| `docs/architecture/fleet-interface.md` | Design decisions | derived for `internal/component/web` | "Do not build the fleet interface in ze by default" | agrees | Nothing under the fleet interface package is changed or linked; the member save is in the web package every `ze` with the web surface builds. |

## Data Flow

### Entry Point
- A config file read by `ze config validate`, by the daemon at start and on reload; a `set` line typed in the SSH editor or the web editor; a member save of the web editor; a set or set-meta file replayed; a REST, gRPC or gNMI `set` followed by a commit.

### Transformation Path
1. The writer of the path stores the leaf-list members in the tree. A whole-list write stores what it is given; a member add stores a member the list does not hold and writes nothing for one it holds (the table "Where a repeat can enter").
2. A whole-list write that carries markers (`SetLeafListMembers`, `SetMemberStates`) answers an error, and writes nothing, when it would leave a marker on a value the written list holds more than once. The caller that carries operator input (the editor's whole-leaf write, the `replace-members` line, the web save) reports it as the refusal of that command or line.
3. `ValidateCustomSections` lowers each walked section to a map of the members in effect and hands it to `ValidateTreeAllModules`. The API commit check does the same from the candidate's text, after the file parser has read it.
4. `walkTree` reaches the leaf-list, reads its members, and, when the schema node is configuration and is not `ze:ordered`, compares them in canonical form (the table "How two members are compared"). A value met a second time adds one error for that value, naming every spelling it was written in.
5. The caller prints the error (`ze config validate`), refuses the load, or refuses the commit.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Tree to validator | `Tree.ToMap` gives the members in effect of a leaf-list as a string or a string slice (`leafListItems`) | No |
| Validator to operator | `ValidationError` carried as `SectionValidationError` | No |
| Editor candidate to API commit check | The candidate's text, read by the file parser | No |

### Integration Points
- `(*Validator).walkTree` leaf-list branch: the new check sits beside `checkCardinality`.
- `canonicalValue`: the comparison form, with its union and bits arms; `leafrefTarget` for the type of a leafref member.
- The schema node's `ze:ordered` marker: the exemption. The node's configuration flag: RFC 7950 Section 7.7 binds configuration data only.
- `SetLeafListMembers` and `SetMemberStates`: the marker invariant, beside `DeactivateMultiValue`.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | Every member add stores a held member once: the set parser's plain leaf-list line and the editor's `setLeafListMember` both end in `AddMultiValueMember` | Both callers read (`storeValueOrArrayMembers`, `setLeafListMember`); the editor's session write-through (`writeThroughSetMember`) was not read | `TestSetOfHeldLeafListMemberWritesNothing`, run with and without an editor session. If a writer stores the member twice, the fix is in that writer: a member add of a held member must write nothing, because the preserve list says so | unvalidated |
| A-2 | The validator can read `ze:ordered` and the configuration flag from the schema node it walks | `getOrderedExtension` reads the extension from the same compiled node | `TestOrderedLeafListKeepsRepeats`, `TestStateLeafListIsNotJudgedForUniqueness` | unvalidated |
| A-3 | No path other than the two parser calls relies on `AppendSlice` dropping a repeat | The caller search recorded under Current Behavior | The scoped tests of `internal/component/config` | unvalidated |
| A-4 | `validateUnion` and the union arm of `canonicalValue` choose the same member type for a value | Both try the member types in declared order and stop at the first that accepts | `TestCanonicalValueOfUnionFollowsTheAcceptingMember`; the arm calls the validator's own acceptance check and keeps no second one | unvalidated |
| A-5 | The callers that copy a list from another tree (`SetMemberStates` in the commit, discard and running-map paths) never meet the new refusal | Their source tree obeys the invariant | Each treats the error as a defect report and returns it; `TestCopiedMemberStatesKeepTheirMarkers` | unvalidated |
| A-6 | The ExaBGP migration writes no repeat into a leaf-list | Every `SetSlice` of `migrate_bus.go` is given the sorted keys of a map, one member, or a slice sorted and compacted (read); its values are peer paths, message names and directions, all strings, so equal text is the only way to be equal | None further is owed: the reading is the evidence. Were a later change to break it, the migrated config would be refused by `ze config validate` with the AC-1 message, not accepted | validated by reading |
| R-1 | A shipped config, a `.ci` body or a fixture writes one member twice and loads today | A refusal naming a leaf-list in the `parse`, `plugin`, `reload` or `editor` suites | Each such text is corrected in the same work (`ai/META-DECISIONS.md`, "Ze is pre-release": a change to a refusal converts every user of it) | open |
| R-2 | Two blocks of one container write one value in two spellings (`7` and `+7`); the merge compares text, keeps both, and the config that loads today is refused | A refusal on a config that writes one container in two blocks | This is the rule working: the two spellings in one block are refused too. AC-5 states both halves. The merge is not given a second, canonical comparison: the tree holds no YANG type, and the validator names both spellings in its message | accepted |
| R-3 | Until the dependency lands the check reaches only the walked sections, and the file parser's skip is the only thing that keeps a repeat under an unwalked section (`bgp`) from loading twice | `validatedSections` | `Depends` is an order, not a preference: no phase of this spec is implemented before `spec-validation-walks-every-schema-section` has landed. AC-6 proves the `bgp` case | open |
| R-5 | `canonicalValue` is shared, so the union and bits arms change what the leafref instance check, the list key index and a key predicate call equal: a list keyed by a union whose member is an integer now treats `7` and `+7` as one key | A new duplicate-key or a newly satisfied reference in the scoped suites | It is the answer RFC 7950 Section 9.1 asks of those comparisons too. `TestListKeyOfUnionTypeComparesInCanonicalForm` pins it, and a shipped config that relied on the text comparison is corrected under AC-8 | open |
| R-6 | A caller of `SetLeafListMembers` or `SetMemberStates` drops the new error | A marker hiding a repeat after a whole-list write | Every caller returns or reports it; the changed-code lint refuses an unchecked error | open |
| R-4 | A leaf-list whose repeats are data is not marked `ze:ordered` today and only worked because nothing refused it | A refusal on a list such as a filter chain or a prepend list in the scoped suites | The YANG node gains `ze:ordered`, which is what the extension is for, in the same work; the commit body names each node | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate <file>` with a leaf-list written `[ a a ]` | → | `walkTree` leaf-list branch, through `ValidateCustomSections` | `test/parse/leaf-list-duplicate-refused.ci` |
| Editor commit after a whole-list `set` of a bracket leaf-list naming one value twice | → | the same branch, through `(*ConfigValidator).sectionErrors` | `TestEditorCommitRefusesDuplicateLeafListValue` |
| Config load of the same file | → | the same branch, through `refuseInvalidCustomSections` | `TestLoadRefusesDuplicateLeafListValue` |
| REST, gRPC or gNMI `set` of a bracket leaf-list naming one value twice, then commit | → | `ConfigSessionManager.Set`, `(*Editor).SetValue`, then the same branch through `configValidationHookWithStore` | `TestAPICommitRefusesDuplicateLeafListValue` (`cmd/ze/hub`) |
| Web editor member save naming one member twice | → | `SetMemberStates`, the set parser, then the commit check | `TestGraphicalSaveOfRepeatedMember` (`internal/component/web`) |
| Editor whole-list `set` naming twice a value the list holds deactivated | → | `Tree.SetLeafListMembers`, through `(*Editor).SetValue` | `TestEditorRefusesRepeatOfDeactivatedMember` |

## Acceptance Criteria

"Refused as AC-1" means the AC-1 message, on a leaf-list that is configuration and is not `ze:ordered`.

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | A leaf-list holding one value twice in effect, in a walked section | `ze config validate` exits non-zero with one message per repeated value that names the leaf-list path, the value, RFC 7950 Section 7.7, and the fix (write the value once). The same config with the repeat removed validates. Permitted survivors: a leaf-list whose values all differ, in any order and of any count the schema allows, because uniqueness is the only thing judged; and a leaf-list of state data (`config false`), because Section 7.7 binds configuration data. |
| AC-2 | The same leaf-list holding two spellings of one value, for each type of the table "How two members are compared" that has more than one spelling: `+7` and `7` under an unsigned type; `1.50` and `1.5` under a decimal64; `b a` and `a b` under a bits type; `+7` and `7` under a union whose accepting member is an integer; `+7` and `7` under a leafref to an integer leaf | Refused as AC-1, the message quoting both spellings. Permitted survivors: two values that differ in canonical form (`7` and `70`); under a union of an integer and a string, `7` and `seven`; and two texts of a type with no second spelling (string, enumeration, boolean, binary, identityref, instance-identifier) that differ as text, such as `2001:db8::1` and `2001:DB8::1` under a string type, because RFC 7950 Section 9.4.2 makes the text of a string its canonical form. |
| AC-3 | A `ze:ordered` leaf-list holding one value several times (an AS path prepend) | Loads, validates, and keeps every repeat in order, in the file form and the set form. Every such list survives: the extension is the declared exception, and its other checks (type, cardinality) still apply. |
| AC-4 | The same repeat stated by each whole-list write: a file statement in brackets and as repeated statements, for both leaf-list kinds; a set line of a bracket leaf-list; a set-meta `replace-members` line; an editor `set` of a bracket leaf-list; a REST, gRPC or gNMI `set` of a bracket leaf-list followed by commit; a web member save of a bracket leaf-list | Each stores the repeat and is refused as AC-1 at validate or at commit; none drops it in silence, and the API commit refuses the candidate the editor commit refuses. Permitted survivors, each storing the value once and committing because it adds no second value: a member add naming a held member, by the set parser, the editor or the API; a set line on a plain leaf-list that names one member twice, in brackets or on two lines; a web member save of a plain leaf-list that names one member twice. |
| AC-5 | One container written in two blocks, each giving the same leaf-list a member the other also gives | Written the same in both blocks, the merged leaf-list holds the member once and validates. Written in two spellings of one value (`7` in one block, `+7` in the other), the config is refused as AC-2. Permitted survivor: the union of members written the same; a repeat inside one block is still refused. |
| AC-6 | A repeat in a leaf-list under `bgp`, after `spec-validation-walks-every-schema-section` has landed | Refused as AC-1 at validate, load, editor commit and API commit. Permitted survivor: as AC-1 and AC-3. |
| AC-7 | `standards/rfc/short/rfc7950.md`, row RFC7950-7.7-1 | The uniqueness sentence carries a tagged test in both polarities with a discrimination record. The row states what is tested (uniqueness of the members in effect, compared in the canonical form of RFC 7950 Section 9) and what is not (the `if-feature` sentence, owned by `plan/post-release/features/spec-config-yang-if-feature.md`), names `ze:ordered` as the extension that keeps repeats, and no longer names a keyless list or defaults. |
| AC-8 | Every config, `.ci` body and fixture the repository carries | Each still loads, or was corrected because it wrote one member twice, or its YANG node gained `ze:ordered` because its repeats are data; the commit body lists each. |
| AC-9 | A whole-list write that names more than once a value the leaf-list holds deactivated, or a member save that sends one value both active and deactivated: the editor `set` of a bracket leaf-list, a `replace-members` line, the web member save | The write is refused with a message that names the leaf-list, the value, that it is deactivated there and written more than once, and the fix (write it once); the candidate is unchanged. Permitted survivor: a whole-list write that names a deactivated value once, which keeps its marker as today, because one copy is unambiguous. |
| AC-10 | A file that writes one value twice with one or both copies marked `inactive:`, in a leaf-list that is not `ze:ordered` | Refused as AC-1 at validate, load and API commit; no marker is placed, and neither copy is dropped. Permitted survivors: a value written once and marked `inactive:`, which loads deactivated; and a value in effect beside another spelling of it marked `inactive:` (`[ 7 inactive:+7 ]`), which loads and validates because a deactivated member is not in effect, and is refused as AC-2 at the commit that activates it. |
| AC-11 | What a commit saved, read again | For every candidate of AC-4, AC-9 and AC-10 that commits, the saved file loads to the same members and markers the commit held; for every candidate the commit refuses, the same text is refused by `ze config validate`. No survivor differs between the two: commit and reload judge the same members in effect. |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRFC7950LeafListRefusesDuplicateValue` (`internal/component/config/yang`) | Tagged RFC7950-7.7-1: two equal members are refused with the path and the value; distinct members are accepted | |
| `TestLeafListDuplicateComparedInCanonicalForm` (`internal/component/config/yang`) | One row per type of AC-2: the two spellings are one value, and the survivor of that type is two | |
| `TestCanonicalValueOfBitsIsInPositionOrder` (`internal/component/config/yang`) | `b a` and `a b` answer one form, in position order with one space | |
| `TestCanonicalValueOfUnionFollowsTheAcceptingMember` (`internal/component/config/yang`) | The form is taken under the first member type that accepts the value (A-4) | |
| `TestListKeyOfUnionTypeComparesInCanonicalForm` (`internal/component/config/yang`) | A list keyed by a union with an integer member treats `7` and `+7` as one key (R-5) | |
| `TestOrderedLeafListKeepsRepeats` (`internal/component/config/yang`) | A `ze:ordered` leaf-list with repeats produces no uniqueness error | |
| `TestStateLeafListIsNotJudgedForUniqueness` (`internal/component/config/yang`) | A `config false` leaf-list with a repeat produces no uniqueness error | |
| `TestBraceParserKeepsRepeatedLeafListMember` (`internal/component/config`) | A file writing `[ a a ]`, and one writing the statement twice, reach the tree with both members for both leaf-list kinds, and `ValidateCustomSections` refuses each | |
| `TestFileRepeatWithDeactivatedCopyIsRefused` (`internal/component/config`) | AC-10: both refused texts, and both survivors | |
| `TestSetOfHeldLeafListMemberWritesNothing` (`internal/component/config`) | A member add of a held member, and a plain leaf-list set line naming one member twice, leave one member and validate (A-1) | |
| `TestWholeListWritersRefuseDuplicate` (`internal/component/config`) | A bracket leaf-list set line and a `replace-members` line that name one value twice are refused at validation | |
| `TestWholeListWriteRefusesRepeatOfDeactivatedMember` (`internal/component/config`) | AC-9 on `SetLeafListMembers` and `SetMemberStates`: the error, the unchanged list, and the survivor | |
| `TestCopiedMemberStatesKeepTheirMarkers` (`internal/component/config`) | A list copied from a tree that obeys the invariant is copied whole, with no error (A-5) | |
| `TestMergedBlocksUniteLeafListMembers` (`internal/component/config`) | AC-5, both halves | |
| `TestLoadRefusesDuplicateLeafListValue` (`internal/component/config`) | The load path refuses | |
| `TestCommittedLeafListReloadsTheSame` (`internal/component/config`) | AC-11: each candidate serialized and parsed again holds the same members and markers, or is refused by both | |
| `TestEditorCommitRefusesDuplicateLeafListValue` (`internal/component/cli`) | The editor commit refuses and names the leaf-list | |
| `TestEditorRefusesRepeatOfDeactivatedMember` (`internal/component/cli`) | AC-9 through `(*Editor).SetValue`, with and without a session | |
| `TestAPICommitRefusesDuplicateLeafListValue` (`cmd/ze/hub`) | A `ConfigSessionManager` built as the hub builds it refuses the commit after a `Set` naming one value twice in a bracket leaf-list, and commits the member add of a held member | |
| `TestGraphicalSaveOfRepeatedMember` (`internal/component/web`) | A member save naming one member twice is refused at commit for a bracket leaf-list and stores it once for a plain one; a member sent both active and deactivated is refused | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `leaf-list-duplicate-refused` | `test/parse/leaf-list-duplicate-refused.ci` | An operator validates a file that writes one member twice and reads which leaf-list, which value and how to fix it; the corrected file validates | |

## Subsystems changed
- `internal/component/config/yang` - the validator's leaf-list branch refuses a repeated value of a configuration leaf-list, compared in canonical form, unless the node is `ze:ordered`; the canonical comparison gains the union and bits forms and, for a leaf-list member, the type of the leaf a leafref names.
- `internal/component/config` - the file parser stores a repeated member as written; the accumulating leaf-list write loses its skip; the two whole-list writers that carry markers refuse a marker on a repeated value, and their callers in the set-meta parser and the tree-copy paths carry the error.
- `internal/component/cli` - the editor's whole-leaf write reports the writer's refusal; tests of the editor commit.
- `internal/component/web` - the member save reports the writer's refusal; its test.
- `cmd/ze/hub` - a test of the API commit check only.
- `test/parse` - the functional test, and any fixture corrected under AC-8.

### Integration Checklist
- [ ] YANG schema: N-A, no node is added; a node gains `ze:ordered` only under R-4. CLI grammar: N-A. Doctor check: N-A, no runtime dependency; the refusal is a validation message on a path that already reports. RFC summary: `standards/rfc/short/rfc7950.md`, row RFC7950-7.7-1 (AC-7). Docs: the Documentation checklist below.

### Documentation Update Checklist
- [ ] `docs/architecture/config/syntax.md` and `docs/architecture/config/yang-config-design.md`: wherever either says a repeated leaf-list member is dropped or accepted, it states the refusal, the `ze:ordered` exception, that a member add of a held member writes nothing, and that a set line on a plain leaf-list is a member add per item while a set line on a bracket leaf-list states the whole list, in the phase that changes the code. `yang-config-design.md` gains, where it describes the validator, which types are compared in canonical form. `./le spec citation anchors spec plan/release/fixes/spec-config-yang-list-key-leaf-list.md` names the anchored claims.

## Design presentation

### What changes
- A leaf-list that holds one value twice is refused at validate, at load and at commit, on the CLI, the web and the API alike, with a message that names it. Today it loads, or the repeat is dropped without a word.
- Two spellings of one value count as one value for every type RFC 7950 gives a canonical form, where today only integers and decimals do.
- A deactivated member can no longer hide a repeat from the commit check.
- Adding a member the list already holds still does nothing and is still no error.

### Before and after
- **Before:** a file holds `member [ eth0 eth0 ];`. `ze config validate` answers that the config is valid, and the running config holds `eth0` once. A bracket leaf-list written whole through the REST API as `[ eth0 eth0 ]` is stored twice and its commit passes, because the API's commit check reads the candidate as a file.
- **After:** both are refused. The message says, in substance: the leaf-list at this path holds `eth0` twice, a leaf-list holds each value once (RFC 7950 Section 7.7), write it once. `as-path [ 65001 65001 65001 ]` still loads and keeps three entries, because that leaf-list is a sequence.
- **Before:** `member` holds `eth0`, deactivated. The operator writes the whole list as `[ eth0 eth0 ]`. Both copies are stored deactivated, the commit passes, and the saved file reads back as one `eth0`.
- **After:** the write is refused: `eth0` is deactivated in `member` and written twice, write it once.
- **Unchanged:** `set firewall ... source-address 10.0.0.1` typed twice, or `set ... source-address [ 10.0.0.1 10.0.0.1 ]`, stores the address once and commits: each is a member add, and the address is already there.

### Alternatives set aside
- Refuse in each parser, at the line that writes the repeat. It gives a line number, but it is one rule written in each whole-list writer of the table "Where a repeat can enter", and a writer added later would have none. The validator sees the stored data whatever wrote it.
- Keep the file parser's skip and add the validator check only. A file that writes a value twice would still validate, which the owner decision of 2026-11-24 refuses; the API commit check, which reads the candidate as a file, would still pass a candidate the editor commit refuses; and the skip compares text, so it already misses two spellings of one value.
- Deduplicate everywhere, in silence. It makes the data unique without telling the operator the file said something else; the owner decision is to refuse.
- Refuse a set line on a plain leaf-list that names one member twice. Such a line is a member add per item, the same as two lines, and RFC 7950 Section 7.7.9 makes a merge of an existing entry a no-op. Refusing it would make one line an error and the same two lines not.
- Judge the deactivated members too, by handing the validator every member. A deactivated member is not in effect, is not checked for type or count today, and would have to be judged for those as well or be a special case of this one rule. The marker invariant closes the hole with a check the tree already makes in two places.
- Store every member in canonical form, so the tree's text comparisons become canonical. The tree and its parsers hold Ze's value types, not the YANG type, and rewriting what an operator typed is a change to every reader of the stored text. RFC 7950 Section 7.7 asks for the canonical form "conceptually"; comparing in it satisfies the rule.

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

No phase starts before `spec-validation-walks-every-schema-section` has landed (R-3).

1. **Phase: Canonical comparison** -- write the two `canonicalValue` tests and `TestListKeyOfUnionTypeComparesInCanonicalForm` red; add the union and bits forms, each under the quote of its RFC 7950 Section 9 subsection; green.
2. **Phase: Validator rule** -- write `TestRFC7950LeafListRefusesDuplicateValue`, `TestLeafListDuplicateComparedInCanonicalForm`, `TestOrderedLeafListKeepsRepeats` and `TestStateLeafListIsNotJudgedForUniqueness` red; add the comparison to the leaf-list branch with the RFC 7950 Section 7.7 quote above it; green.
3. **Phase: Marker invariant** -- write `TestWholeListWriteRefusesRepeatOfDeactivatedMember`, `TestCopiedMemberStatesKeepTheirMarkers` and `TestEditorRefusesRepeatOfDeactivatedMember` red; make the two writers refuse and every caller carry the error; green.
4. **Phase: File parser** -- write the parser, set, merge, load, reload, API and web tests; those that depend on the skip are red; delete the skip from the accumulating leaf-list write and correct the comment of `storeValueOrArray`; green. Correct every repository config the new refusal names, or mark the node `ze:ordered` where its repeats are data (AC-8, R-4).
5. **Phase: Proof and summary** -- promote the functional test through `/ze-test`; take the discrimination record of the tagged test; rewrite the RFC7950-7.7-1 row; update the pages of the Documentation checklist.

## Work Not Done

| Item | Destination |
|------|-------------|
| RFC7950-7.7.2-1, the defaults of a leaf-list | `plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md` owns it, by the owner decision of 2026-11-24: its header, Task and acceptance criteria name the row, and `standards/rfc/short/rfc7950.md` points the row there |
| RFC7950-7.8.2-1, the key of a configuration list | The same spec owns it, on the same terms. The one keyless list, the BGP `update` list, stays keyless under `plan/release/fixes/spec-update-block-name-is-the-list-key.md`; how it gains a key is that post-release spec's design |
| The canonical formats RFC 6991 gives its address types (an IPv6 address in lower case, compressed) | Not RFC 7950's: Section 9.4.2 makes the text of a string type its canonical form, so this spec's row is complete without them. Unifying those spellings is a change to what the writers store (`NormalizeLeafListMember`). `plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md` owns it (AC-10) |
| The `if-feature` sentence of RFC7950-7.7-1 | `plan/post-release/features/spec-config-yang-if-feature.md` |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## RFC Documentation

Add `// RFC 7950 Section 7.7: "In configuration data, the values in a leaf-list MUST be unique."` above the comparison, and the quote of its Section 9 subsection (9.7.3, 9.9.5, 9.12.3, as the table "How two members are compared" gives them) above each form `canonicalValue` gains.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 7950 Section 7.7 | A configuration leaf-list with no `ze:ordered`: a value held twice in effect is refused at validate, load and commit | `ze:ordered`: a sequence leaf-list keeps its repeats; this differs from Section 7.7 by declaration and is described as a Ze extension. A deactivated member (`inactive:`) is Ze's own notion of a member that is written and not in effect; it is outside the configuration data the section judges | `TestRFC7950LeafListRefusesDuplicateValue`, `leaf-list-duplicate-refused` | `TestOrderedLeafListKeepsRepeats`, `TestFileRepeatWithDeactivatedCopyIsRefused` |
| RFC 7950 Sections 9.1, 9.7.3, 9.9.5, 9.12.3 | Two values of a type are compared in the canonical form the section gives it | None | `TestLeafListDuplicateComparedInCanonicalForm`, `TestCanonicalValueOfBitsIsInPositionOrder`, `TestCanonicalValueOfUnionFollowsTheAcceptingMember` | N-A |
| RFC 7950 Section 7.7.9 | A member add of a value the leaf-list holds creates nothing and is not an error | None | `TestSetOfHeldLeafListMemberWritesNothing` | N-A |

## Review Gate

| Run | Scope | Lenses | BLOCKER | ISSUE | NOTE | Verdict |
|-----|-------|--------|---------|-------|------|---------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path ./internal/component/config/yang/`, `./le test unit pkg path ./internal/component/config/`, `./le test unit pkg path ./internal/component/cli/`, `./le test unit pkg path ./internal/component/web/`, `./le test unit pkg path ./cmd/ze/hub/` and the changed-code lint of each
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
