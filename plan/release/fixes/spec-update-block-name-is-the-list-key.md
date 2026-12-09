# Spec: update block name is the list key

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Preserve operator update identities consistently through parsing, formatting and display. |
| Scope | config |
| Depends | `plan/release/fixes/spec-editor-refusal-names-the-active-entry.md` lands first. Both change the admission of a second entry under a held key (`internal/component/config/parser_list.go`): that spec deletes the clause on deactivation from `addParsedListEntry`, the caller of `allowsDuplicateParsedListEntries`, and keeps the function's display-key condition, which its design and the 2026-12-05 decision row of `docs/architecture/config/syntax.md` name among the by-design lists; this spec replaces that condition with the keyless-and-anonymous one. In the reverse order that spec's design would name a display key that no longer exists. `plan/release/fixes/spec-config-yang-accepted-input-correctness.md` lands before this spec or with it: its AC-16 owns the merge of a container written in two blocks and makes `Tree.mergeFrom` ask `allowsDuplicateParsedListEntries` (corrected 2026-12-08: the editor-refusal spec no longer changes the merge), admitting across two blocks exactly the repeats the block parser admits, so the merged cases of AC-2 and AC-3 hold only once it has landed (R-4). AC-16 itself works in either order, because it asks whichever test the function holds |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A BGP update block can be named two ways today, and both work.

`update drop-ssh-scan { ... }` parses: `parseList` takes the word after the list
name as the entry key whether or not the YANG declares a key, so the word lands
in the config tree as the entry's key. `update { name drop-ssh-scan; ... }` also
parses, because `list update` in `internal/component/bgp/yang/ze-bgp-conf.yang`
is keyless and carries a `leaf name` marked `ze:display-key`.

Nothing reconciles the two. A block written the first way leaves the `name` leaf
empty. A block written the second way leaves the entry key at `default`. One
fact has two declarations, which `ai/rules/principles.md` bans, and the surfaces
disagree about which one to read.

The owner ruled on 2026-09-13 that `update <name> { ... }` is the sole spelling
and the `name` leaf form is retired. The owner ruled the same day that the name
is unique per container and a repeat is refused at config load. The parser
enforces that for ordinary names, but currently exempts the literal name
`default` because it uses `KeyDefault` (`"default"`) for anonymous blocks as
well. The name is operator memory: nothing keys behavior off it, it reaches no
BGP message, and it needs no lookup path and no registry. What it owes is that
it survives every read and write round trip and that the CLI and the web show
it.

Three defects follow from the split, all measured with `bin/ze` on 2026-09-13
and verified in HEAD on 2026-11-26:

1. The web finder never shows an operator's name. `buildListColumn` sets the
   display name to the entry key and then, for a list whose schema is keyless,
   overwrites it with `keylessEntrySummary` or with `#<key>`. An entry named
   `drop-ssh-scan` is labelled by its NLRI families.
2. `ze config fmt` and `ze config show` write the parser's internal
   disambiguation suffix into the operator's file. A config with two bare
   `update { }` blocks comes back with the second one as `update "default#1" {`.
   `WriteListEntry` compares the raw key against `KeyDefault` and writes
   anything else, so the generated key escapes into config text, while
   `serializeAnnotatedList` and `serializeBlameList` strip the suffix into
   `displayKey` and still test the raw `key` against `KeyDefault`, emitting
   `update default {`.
   Status 2026-12-07: that work is in HEAD (`Tree.ListEntryKey` and
   `listWritten` in `tree.go`, the record line `writeListKeyRecord` in
   `list_repeat.go`; `StripListKeySuffix` no longer exists), so defect 2 is
   fixed except for the literal name `default`, which every printer still
   drops because it compares the written key with `KeyDefault`.
   Status 2026-12-04, written and not yet run: the suffix leak is fixed by the
   work of `plan/release/fixes/spec-config-yang-accepted-input-correctness.md`
   AC-14. The tree records the key each repeat was written under
   (`Tree.ListEntryKey`), `StripListKeySuffix` and `storedListKeyTokens` are
   deleted, and every printer writes the written key, so two bare
   `update { }` blocks print as two bare blocks
   (`TestKeylessRepeatsKeepTheirOrder`,
   `internal/component/config/list_written_key_test.go`). `ListKeyTokens` now
   keeps every byte of the key it is given, so it keeps `#anonymous#N`
   verbatim: this spec's design assumption below holds with no change to it.
   The anonymous-versus-literal-`default` distinction stays this spec's work.
3. The web add form prompts for the `ze:display-key` leaf when creating a
   keyless entry, so a name typed there lands in the leaf that is being retired,
   and an entry created with no name gets a fabricated sequential key (`1`,
   `2`), which under the new rule reads as a name the operator never typed.

Additionally, `parseList` passes `KeyDefault` (`"default"`) for bare `update { }`
and the same string for an explicit `update default { }`, so the tree cannot
distinguish anonymous blocks from the legal, unique operator name `default`.

The goal:

- One declaration of the update block name, which is the list entry key, with
  `leaf name` and `ze:display-key` deleted rather than kept beside it.
- Collision-free internal representation of keyless-list anonymous entries via
  `config.KeyAnonymous = "#anonymous"` (disambiguated by `Tree.AddListEntry` as
  `#anonymous`, `#anonymous#1`, `#anonymous#2`, ...) paired with one shared
  identity API in `internal/component/config` (`AnonymousListKey`,
  `IsAnonymousKey`, `IsAnonymousEntryKey`, `ListEntryName`,
  `NextAnonymousListKey`), leaving `KeyDefault` untouched for legacy keyed-list
  anonymous entries.
- Keyless YANG lists receive the retired `leaf name` pattern
  `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*` on `ListNode.KeyLeaf` in `yangToList`, so
  `ValidateListKey` enforces the exact identifier grammar on every
  operator-supplied name (including refusing `#anonymous`, braces, quotes, and
  whitespace) while keeping `default` legal and unique.
- Bare `update { }` blocks remain legal and repeatable at `bgp`, `group`, and
  `peer` levels; every serializer, tree merge, CLI editor/diff/completer path,
  and web finder/add-form path preserves the distinction between named entries
  (including literal `default`) and anonymous entries.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/config/syntax.md` - the Update Block section and the Custom YANG Extensions table
  → Decision: the page documents only the bare `update { attribute {} nlri {} }` form, so it gains the named spelling and uniqueness rule in the same work as the code.
  → Constraint: the extension table (its `ze:display-key` row at line 2713 on 2026-12-08) declares `ze:display-key` as the label mechanism for keyless list entries, and that row goes with the extension.
- [ ] `docs/architecture/config/yang-config-design.md` - the Ze YANG extension inventory
  → Constraint: the extension row (line 122 on 2026-12-08) is a second declaration of `ze:display-key` and is deleted in this work.
- [ ] `docs/architecture/web-interface.md` - finder columns, URL transport, and the config entry handlers
  → Constraint: the finder column builder reads the config tree shape and `encodeConfigPath` already percent-encodes `#`, so `#anonymous` / `#anonymous#N` addresses travel cleanly with no new URL transport mechanism.
- [ ] `ai/rules/principles.md` - one fact, one declaration; a central enumeration is recognized by what it answers for a case it does not name
  → Decision: "which key is anonymous and what is its operator-visible name" is answered by one shared API in `internal/component/config`, generic to keyless lists and never special-casing `update`.
- [ ] `ai/rules/no-layering.md` - X is deleted, then Y is implemented
  → Constraint: `leaf name` and `ze:display-key` are deleted rather than kept beside the entry key.

### RFC Summaries (Scope: protocol)
Not applicable. Scope is `config`. The name reaches no BGP message:
`extractRoutesFromUpdateBlock` (`internal/component/bgp/config/bgp_routes.go`)
reads the `attribute` container and the `nlri` list of each entry in insertion
order and never reads the entry key or a `name` leaf.

**Key insights:** (minimal context to resume after compaction)
- `config.KeyAnonymous = "#anonymous"` cannot collide with any valid operator name because `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*` forbids `#`, and it cannot collide with CLI positional `#1`/`#2` selectors because `resolveListKey` parses only `#<positive-int>`.
- `config.ListEntryKeys` already preserves insertion order (`tree.listOrder`) in HEAD across all serializers and `cli/diff_tree.go`, and `cli/diff_tree.go` already delegates list-entry rendering to `config.WriteListEntry`.
- `list update` is the only keyless list in any `-conf.yang` module under `internal/` (re-verified on 2026-11-26).
- `allowsDuplicateParsedListEntries` is what keeps two bare `update { }` blocks legal, and today it checks `DisplayKey != ""` and `key == KeyDefault`. Replacing that with `node.KeyName == "" && IsAnonymousListKey(node, key)` in the same edit as deleting `DisplayKey` keeps every existing config with multiple bare `update { }` blocks valid.
- `ListKeyTokens` (`list_key.go`) already keeps every byte of the key it is given (HEAD, re-read 2026-12-07), so it needs no change: given a storage key, it yields `#anonymous` and `#anonymous#1` verbatim, and multiple anonymous blocks stay distinct in set-format serialization, per-user change files, CLI auto-select, and web URLs.
- The anonymous key is read outside the config package too (census, "Readers outside the config package"): the bgp-watchdog plugin and its doctor walk the update map in sorted key order, the BGP resolver merges inherited list entries by key for `ze config dump` and `ze config diff`, the AS112 doctor checks print the key and build a set line from it, the set-form record reader admits only `KeyDefault` unjudged, the CLI read-back pairs an anonymous path only with `KeyDefault`, and the ExaBGP migration builds its own tree under key `""`. Each has its disposition there.

## Current Behavior (MANDATORY)

**Re-verified against HEAD on 2026-12-07.** The entries below are as read on
2026-11-26; where HEAD has moved since, the correction follows them:
- `list_key.go`: `ListKeyTokens` keeps every byte of the key it is given (no stripping); `ListPathStep` still answers `KeyDefault` for an anonymous step.
- `tree.go`: `AddListEntry` stores a repeat under a generated key and records the key it was written under in `listWritten`, answered by `Tree.ListEntryKey`. `mergeFrom` keeps both entries when a list is a sequence or when one storage key holds two written keys, and otherwise still replaces the earlier entry under an equal key, so two `bgp { }` blocks each holding one bare `update { }` still lose the first (`bgp` is the only shipped container holding `update` directly; a `peer` or `group` written twice repeats its own list key). That merge is changed by AC-16 of `spec-config-yang-accepted-input-correctness.md`, not here (R-4).
- `serialize.go`, `serialize_annotated.go`, `serialize_blame.go`: every printer writes the written key (`Tree.ListEntryKey`) and asks one function, `listKeyImplicit`, whether to omit it (corrected 2026-12-09). It omits `KeyDefault` only where `default` cannot stand as the key: a keyless list (so an explicit `update default {` is still printed bare, this spec's work), a list with no schema node, a multi-leaf key, and a key type that refuses `default`. A keyed list whose key accepts `default` prints it like any key, so `public-keys default { ... }` and the anonymous `public-keys { ... }` (one entry in the tree) both print `default`. Moving keyless anonymous entries to `KeyAnonymous` changes that one function.
- `serialize_set.go`: an entry is addressed by its storage key, and a repeat is preceded by a record line (`writeListKeyRecord`, `list_repeat.go`) naming the key it was written under.
- `setparser_refusal.go`: `lineKeyRefusal` lets through the generated key of a repeat the tree recorded (`addressesRepeat`), and refuses every other key `ValidateListKey` refuses.
- `cli/completer.go`: `isDefaultKey` is gone; `holdsListKey` and `listKeyCompletions` compare `Tree.ListEntryKey` with `config.KeyDefault`, so a block named `default` is still offered as `#N`.
- `parser_list.go`: `allowsDuplicateParsedListEntries` still admits a repeat when `key == KeyDefault && node.KeyName == "" && node.DisplayKey != ""`; `addParsedListEntry` compares `Tree.ListEntryKey` of each held entry with the incoming key.

**Source files read (verified against HEAD on 2026-11-26):**
- [ ] `internal/component/config/parser.go` - declares `const KeyDefault = "default"` for anonymous list entries; no separate sentinel exists for keyless lists.
- [ ] `internal/component/config/parser_list.go` - `parseList` passes `KeyDefault` for `name { }` and `name { field ... }`, and validates a supplied word with `ValidateListKey`. `addParsedListEntry` skips `canonicalParsedListKey` when `key == KeyDefault`, and allows duplicates only when `allowsDuplicateParsedListEntries` returns true (`key == KeyDefault && node.KeyName == "" && node.DisplayKey != ""`, or a single-child `content` leaf list).
- [ ] `internal/component/config/schema.go` - `ListNode.DisplayKey` holds the `ze:display-key` leaf name.
- [ ] `internal/component/config/leaf_value.go` - `ValidateListKey` validates against `node.KeyLeaf` when non-nil (returning `configyang.PatternRefusal` etc.) and falls back to `ValidateValue(node.KeyType, key)` when `node.KeyLeaf == nil`, which for `TypeString` accepts any string.
- [ ] `internal/component/config/yang_schema.go` - `hasDisplayKeyExtension` matches `ze:display-key`, and `yangToList` scans children of a keyless list (`entry.Key == ""`) for it to set `l.DisplayKey`, leaving `l.KeyLeaf` nil.
- [ ] `internal/component/config/list_key.go` - on 2026-11-26 `ListKeyTokens` stripped `#N` via `StripListKeySuffix`; that is gone at HEAD (correction above: it keeps every byte). `ListPathStep` returns `ListAddress{Key: KeyDefault, First: KeyDefault}` for anonymous steps. `EnsureListEntry` calls `ValidateListKey` whenever `addr.Tokens > 0 && node != nil`. `ResolveListEntryTarget` already refuses `rename` and `copy` on keyless lists.
- [ ] `internal/component/config/tree.go` - `AddListEntry` appends `#1`, `#2`, ... on repeated keys and appends `uniqueKey` to `listOrder`. `mergeFrom` merges lists by overwriting `t.lists[k][key] = v[key]` for equal keys, so merging two parent blocks each holding a bare anonymous entry overwrites the first anonymous entry instead of keeping both.
- [ ] `internal/component/config/serialize.go` - `ListEntryKeys` preserves insertion order from `tree.listOrder`. `WriteListEntry` skips writing the key only when `key == KeyDefault`, so `default#1` is written as `update "default#1" {` and an explicit `update default {` would be stripped. `inlineLeafListEntry` likewise checks `key == KeyDefault`.
- [ ] `internal/component/config/serialize_annotated.go` - `serializeAnnotatedList` strips `#N` into `displayKey`, then tests raw `key != KeyDefault`, so `default#1` is written as `update default {`.
- [ ] `internal/component/config/serialize_blame.go` - `serializeBlameList` has the same `StripListKeySuffix` plus `key != KeyDefault` pair as the annotated serializer.
- [ ] `internal/component/config/serialize_set.go` - `serializeSetList` and `serializeSetMetaList` emit set-form entry paths through `setFormEntry` -> `ListKeyTokens`, so two anonymous entries collapse onto one key token if `#N` is stripped.
- [ ] `internal/component/config/setparser_refusal.go` - `lineKeyRefusal` runs `ValidateListKey` on `tokens[0]` for every set line on a list, so set/change-file replay of a serialized anonymous key token would be refused unless keyless `IsAnonymousKey` tokens are recognized as anonymous replay addresses.
- [ ] `internal/component/cli/diff_tree.go` - `diffPrintedListEntry` already delegates to `config.WriteListEntry` and `diffListKeys` already delegates to `config.ListEntryKeys`, so tree diff inherits plain serializer behavior automatically.
- [ ] `internal/component/cli/editor_walk.go` - `*config.ListNode` branches already delegate to `config.ListPathStep` and `config.EnsureListEntry`.
- [ ] `internal/component/cli/editor.go` - `walkBareListFrom` and `walkSchemaNode` look up `entries[config.KeyDefault]` for anonymous `*config.ListNode` entries, and `resolveListKey` maps `#<positive-int>` to 1-based entries in `GetListOrdered`.
- [ ] `internal/component/cli/editor_annotated.go` - anonymous `*config.ListNode` metadata lookup reads `listMeta.GetListEntry(config.KeyDefault)` and `entries[config.KeyDefault]`.
- [ ] `internal/component/cli/completer.go` - `isDefaultKey` matches `KeyDefault` and `KeyDefault#N` regardless of whether the list is keyless, hiding a literal `default` update block behind `#N`.
- [ ] `internal/component/web/fragment.go` - `buildListColumn` overwrites every keyless entry's label with `keylessEntrySummary` or `#<key>` (ignoring an operator-supplied key) and addresses entries via `ListKeyTokens`. `keylessEntrySummary` prefers `schema.DisplayKey`, then child list keys, then the first non-empty leaf.
- [ ] `internal/component/web/handler_config_entry.go` - `HandleConfigAddWithAuthorizer` accepts `name` from the form, and when empty on a keyless list fabricates sequential numeric keys (`"1"`, `"2"`). `HandleConfigAddForm` passes `listNode.DisplayKey` into `addFormData`.
- [ ] `internal/component/web/view_fragment.go` - `addFormData.DisplayKey` carries the `ze:display-key` leaf name.
- [ ] `internal/component/web/component_add_form_overlay.templ` - for `v.Keyless`, renders `name={"field:" + v.DisplayKey}` only when `v.DisplayKey != ""`, setting the retired leaf instead of the entry key.
- [ ] `internal/component/web/golden_fixtures_test.go` - `webAddFormView(true)` sets `data.DisplayKey = "address"`.
- [ ] `internal/component/bgp/yang/ze-bgp-conf.yang` - `list update` (line 436) is keyless and carries `leaf name` with pattern `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*` and `ze:display-key;`.
- [ ] `internal/component/config/yang/coreyang/ze-extensions.yang` - declares `extension display-key` (lines 374-383, re-read 2026-12-08; the path `yang/modules/` this entry named before holds no tracked file), whose sole user in the tree is `list update`'s `leaf name`.
- [ ] `internal/component/bgp/config/bgp_routes.go` - `extractRoutesFromTree` walks `tree.GetListOrdered("update")` and passes only `entry.Value` to `extractRoutesFromUpdateBlock`; the entry key is never read.

**Source files read on 2026-12-08 (the readers the 2026-12-07 census missed):**
- [ ] `internal/component/bgp/plugins/watchdog/config.go` - `collectWatchdogRoutes` walks the update map of the Stage 2 plugin map in `slices.Sorted(maps.Keys(updateMap))` order; it reads the key for nothing but that order, and a duplicate route is refused naming the peer, pool and route, never the block.
- [ ] `internal/component/bgp/plugins/watchdog/doctor.go` - `watchdogUpdateMapRouteFindings` walks the same map in the same sorted order.
- [ ] `internal/component/bgp/config/resolve.go` - `mergeListEntries` merges each inherited list entry into the entry the lower level holds under the same storage key (`deepMergeAt`), unless the list is `ReplaceWhole`. `list update` is neither keyed nor `ReplaceWhole`, so a bare block at the group level and a bare block at the peer level (both `default` today) are merged into one entry of the resolved peer, and so is a group's `update default { }` with a peer's bare block.
- [ ] `internal/component/bgp/config/peers.go` - `patchRoutes` extracts the routes of the bgp tree, the group tree and the peer tree one after the other (Layers 0 to 2), so the daemon announces every block of every level, as the YANG description of `list update` says ("the three accumulate"); the resolved view above shows fewer blocks than the daemon announces.
- [ ] `internal/component/config/infra/diff.go` (`NewDiffSide`, `DiffConfigs`) and `internal/component/config/cli/cmd_dump.go` (`dumpMap["bgp"] = bgpTree`) - `ze config diff` and `ze config dump` read the bgp block through `ResolveBGPTree`, so the merge above and the storage keys (`default`, `default#1`) are what they print for update blocks.
- [ ] `internal/component/doctor/checks_as112_coordination.go` - `configPlace.entry` names an entry by `Tree.ListEntryKey` (the written key, `default` for a bare block today) and `configPlace.command` builds the fix as a `set` line from the storage keys (`set bgp peer peer1 update "default#1" watchdog withdraw true`); `TestCheckAS112WatchdogWithdraw_RepeatedUpdateBlock` (`checks_as112_fix_line_test.go`) asserts both.
- [ ] `internal/component/config/list_repeat.go` - the set-form record reader (`listKeyRecord`) lets a written key of `KeyDefault` through unjudged and runs `ValidateListKey` on every other one, so once keyless lists carry the identifier pattern, the record line of an anonymous repeat (written key `#anonymous`) would be refused.
- [ ] `internal/component/cli/validated_span.go` - the read-back walk answers an anonymous path (no key in the path) only when the paired storage key equals `config.KeyDefault`.
- [ ] `internal/exabgp/migration/migrate_routes.go` and `internal/exabgp/migration/migrate_serialize.go` - the migration adds its update entries with `AddListEntry("update", "", update)` and prints them through its own `SerializeTree`, which writes every entry as a bare `update {` and never reads the key; no other reader takes that tree.
- [ ] `internal/component/config/list_key.go` (`EnsureListEntry`) - an entry already stored under the addressed key is returned unjudged; only the creation of an entry under an operator-typed key runs `ValidateListKey`.

Measured with `bin/ze` on 2026-09-13, on a peer holding `update drop-ssh-scan`,
`update scrubbing` and two bare `update { }` blocks:
- `ze config validate` exits 0 and reports no error.
- `ze config fmt` and `ze config show` both write the second bare block as `update "default#1" {`.
- Renaming `scrubbing` to `drop-ssh-scan` makes validate exit 1 with `line 21: duplicate list key for update: drop-ssh-scan`.
- A config using `update { name drop-ssh-scan; ... }` validates and formats unchanged, which is the spelling being retired.

**Behavior to preserve:**
- `update { attribute {} nlri {} }` with no name stays legal at the `bgp`, `group`, and `peer` levels, and several bare blocks in one container stay legal. Dozens of `.ci`, `.conf`, and interop scenario files depend on it, including seven bare blocks in `test/parse/simple-v4.ci`.
- Repeated names remain refused at load with `duplicate list key for update: <name>`, now including a repeated literal `default` even when anonymous blocks sit beside or between them.
- The routes an update block produces do not change. `extractRoutesFromUpdateBlock` keeps reading `attribute` and `nlri` only, and entries keep being walked in insertion order.
- CLI key completion keeps showing `#N` for unnamed entries and the operator-supplied name for named entries (now including `default`).
- Keyed lists (including `attach { process { } }`, `exabgp` `api`, multi-leaf-key lists, and Go-constructed `List(TypeString, ...)` unit test schemas with `KeyLeaf == nil`) keep their existing key handling and `KeyDefault` behavior.

**Behavior to change:**
- `update { name <x>; }` stops parsing: `leaf name` and `ze:display-key` are deleted, so the parser answers `unknown field in update: name`.
- Anonymous keyless-list entries are stored under collision-free `KeyAnonymous` (`#anonymous`, `#anonymous#1`, ...) and written with no key by plain, annotated, and blame serializers (and CLI tree diff). A literal operator name `default` is stored under `"default"` and written as `update default {`.
- Operator-supplied names on YANG keyless lists are validated against `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*` in `ValidateListKey`, rejecting `#anonymous` and other non-identifier tokens on every input surface.
- Merging two blocks of one container keeps every anonymous keyless entry and refuses a name both blocks write: the merge rule is AC-16 of `spec-config-yang-accepted-input-correctness.md`, which admits across two blocks the repeats the block parser admits, and this spec changes which repeats those are (R-4).
- `ze config dump` and `ze config diff` show every update block a peer inherits beside its own, as the daemon announces them, instead of merging a group's block into the peer's block that shares its storage key (AC-11).
- The AS112 doctor checks name a bare update block by its list path with no key word, and a block named `default` by its name (AC-12).
- The web finder labels a named keyless entry with its operator name under `NamedItems` and keeps the content summary (or `#<pos>` fallback when empty) under `UnnamedItems` for anonymous entries, with distinct per-entry URLs for multiple anonymous blocks.
- The web add form offers an optional `name` input posting the `name` form field; leaving it empty allocates the next anonymous key (`#anonymous`, `#anonymous#1`, ...) rather than a sequential number (`1`, `2`), and commits as a bare `update {`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Insertion-ordered list key iteration | `internal/component/config/serialize.go` (`ListEntryKeys`) | Returns list entry keys in `tree.listOrder` order (with unrecorded keys appended sorted) across `serialize.go`, `serialize_annotated.go`, `serialize_blame.go`, `serialize_set.go`, and `cli/diff_tree.go` | Does not apply (already preserves insertion order in HEAD; retires the earlier sorting limitation) |
| Delegated tree-diff list rendering | `internal/component/cli/diff_tree.go` (`diffPrintedListEntry`) | Calls `config.WriteListEntry` directly to format list entries for tree-aware diff instead of duplicating key checks | Does not apply (already delegates to `WriteListEntry` in HEAD, so updating `WriteListEntry` automatically updates CLI diff) |
| Unified list-address codec and creator | `internal/component/config/list_key.go` (`ListPathStep`, `ParseListAddress`, `EnsureListEntry`, `ListKeyTokens`, `WalkListEntryPath`, `ResolveListEntryTarget`), `internal/component/config/tree.go` (`Tree.ListEntryKey`) | Reads list entry addresses, validates typed keys via `ValidateListKey`, keeps every byte of the key it is given in `ListKeyTokens` (a printer gives it the key as written, `Tree.ListEntryKey`, never a repeat's generated storage key), and refuses rename/copy on keyless lists | Extends: uses `AnonymousListKey(node)` in `ListPathStep`, and adds `ListAddress.Anonymous` so internal `#anonymous` replay bypasses operator pattern checks. `ListKeyTokens` is used as it stands: it already keeps `#anonymous#1` verbatim |
| Schema-driven list key validation | `internal/component/config/leaf_value.go` (`ValidateListKey`) | Validates list keys against `ListNode.KeyLeaf` (emitting `configyang.PatternRefusal` operator errors) and falls back to `ValidateValue(node.KeyType, key)` | Extends: `yangToList` populates `ListNode.KeyLeaf` on YANG keyless lists with the identifier pattern `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*`, reusing `ValidateListKey` with no new validator path |
| `ze:display-key` extension and `ListNode.DisplayKey` | `internal/component/config/yang/coreyang/ze-extensions.yang`, `yang_schema.go` (`hasDisplayKeyExtension`), `schema.go` (`ListNode.DisplayKey`), `web/fragment.go`, `web/handler_config_entry.go`, `web/view_fragment.go`, `web/component_add_form_overlay.templ` | Declares and scans a child leaf as a UI display label for keyless lists | Replaces (deletes): the entry key is the sole declaration of the name, so `leaf name`, `ze:display-key`, `hasDisplayKeyExtension`, and `DisplayKey` are removed (`ai/rules/no-layering.md`) |
| Keyless entry content summary | `internal/component/web/fragment.go` (`keylessEntrySummary`) | Summarizes a keyless entry from `DisplayKey`, then child list keys (e.g. NLRI families), then first non-empty leaf | Extends: removes the `DisplayKey` branch and runs `keylessEntrySummary` only for anonymous entries (`ListEntryName` false) |
| Reversible web path token transport | `internal/component/web/path_transport.go` (`encodeConfigPath`, `decodeConfigPath`) | Percent-encodes each config path token segment individually, safely transporting `#` as `%23` | Does not apply (used as-is; `#anonymous` and `#anonymous#1` round-trip through browser URLs without transport changes) |
| CLI positional `#N` index resolution | `internal/component/cli/editor.go` (`resolveListKey`), `editor_annotated.go` (`resolveMetaListKey`) | Maps `#<positive-int>` tokens to 1-based entries in `GetListOrdered`; returns `nil` for non-numeric suffixes | Does not apply (used as-is; `#anonymous` and `#anonymous#1` fail `strconv.Atoi` and fall through to direct map lookup without colliding with `#1`, `#2`) |
| Route extraction from `update` blocks | `internal/component/bgp/config/bgp_routes.go` (`extractRoutesFromTree`, `extractRoutesFromUpdateBlock`) | Iterates `GetListOrdered("update")` and extracts `attribute` and `nlri` only, ignoring the entry key | Does not apply (preserved untouched; proves block names reach no BGP message) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "Config is YANG-modeled, and `ConfigProvider` is its single authority" | agrees | Retains `list update` in YANG with one authoritative entry-key identity read by CLI, web, and serializers through `internal/component/config` |
| `docs/architecture/api/update-syntax.md` | Config File Format | anchored to `internal/component/bgp/yang/ze-bgp-conf.yang` | "A config announces static routes with an `update` block" | agrees | Preserves `update` block route extraction (`attribute` and `nlri`) and leaves the API `update text` command surface untouched |
| `docs/architecture/config/syntax.md` | Custom YANG Extensions | `// Design:` of `parser.go`, `parser_list.go`, `list_key.go`, `setparser_refusal.go`, `schema.go`, `yang_schema.go`, `tree.go`, `serialize.go`, `serialize_annotated.go`, `serialize_blame.go`; anchored to `ze-bgp-conf.yang`, `ze-extensions.yang`, `fragment.go`; modified by this spec | "Display label for keyless list entries in web UI" | departs | Deletes the `ze:display-key` extension row and adds the `update <name> {` spelling and uniqueness rule under `Update Block (Ze-Native Routes)`, per Thomas's 2026-09-13 ruling retiring the `name` leaf |
| `docs/architecture/config/yang-config-design.md` | Extensions: `ze-extensions.yang` | `// Design:` of `leaf_value.go`, `editor.go`, `editor_walk.go`, `editor_annotated.go`, `completer.go`; anchored to `ze-bgp-conf.yang`, `ze-extensions.yang`, `yang_schema.go`, `schema.go`, `parser_list.go`, `tree.go`; modified by this spec | "Names the leaf the web interface shows for a keyless list entry" | departs | Deletes the `ze:display-key` row from the complete extension inventory because `extension display-key` is removed from `ze-extensions.yang`, per Thomas's 2026-09-13 ruling |
| `docs/architecture/core-design.md` | 19. Component Boundaries | anchored to `ze-bgp-conf.yang`, `ze-extensions.yang`, `yang_schema.go`, `tree.go` | "Each component under `internal/component/` is independently removable." | agrees | Keeps `internal/component/config` free of BGP imports and generic to keyless lists; `cli` and `web` continue calling into `config` |
| `ai/doors/bgp-engine.md` | Where it sits | the door covering `internal/component/bgp/yang/ze-bgp-conf.yang` | "The engine speaks the protocol and holds no policy." | agrees | Update block names remain operator-only config metadata and never enter the BGP engine, wire messages, or protocol policy |
| `docs/architecture/web-components.md` | Page Layout | `// Design:` of `web/fragment.go`, `web/view_fragment.go`; anchored to `ze-extensions.yang`, `handler_config_entry.go` | "Named containers (lists with YANG keys) appear above the separator line. Unnamed containers and settings appear below." | agrees | Places named keyless list entries in `NamedItems` above the separator and anonymous entries in `UnnamedItems` below it, keeping `.templ` markup rules intact |
| `ai/doors/config-yang.md` | Who depends on it from outside | the door covering `internal/component/config/*` | "A leaf rename breaks every saved config and every script that writes it." | agrees | Checked the entire repository for `update { name ...; }` (zero hits); deleting the unused retired leaf breaks no saved config and is explicitly approved by the owner's 2026-09-13 ruling |
| `docs/architecture/web-interface.md` | YANG Schema Integration | `// Design:` of `web/handler_config_entry.go`, `web/component_add_form_overlay.templ`; anchored to `schema.go`, `completer.go`, `fragment.go` | "The YANG schema drives the entire UI. No hardcoded field lists." | agrees | Derives the optional name input and finder labels generically from `ListNode.KeyName == ""` and `config.ListEntryName`, with no `update`-specific UI hardcoding |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | anchored to `internal/component/config/tree.go` | "Every structural wire record uses the configuration key quote codec in both directions;" | agrees | Anonymous keyless keys (`#anonymous`, `#anonymous#1`) are preserved by `ListKeyTokens`, quoted by `QuoteIfNeeded`, and replayed by `SetParser` and `ParseChangeFile` without changing structural directive grammar |
| `ai/doors/commands-cli.md` | Boundaries | the door covering `internal/component/cli/*` | "Help, usage and completion are derived" | agrees | CLI completion derives named vs. `#N` display from the YANG schema (`entry.Key == ""`) and shared `config.IsAnonymousEntryKey` helper rather than duplicating `KeyDefault` checks |
| `ai/doors/api-surfaces.md` | Boundaries | the door covering `internal/component/web/*` | "Markup is `.templ`, with no inline script or style" | agrees | Updates `component_add_form_overlay.templ` and regenerates `component_add_form_overlay_templ.go` with no inline script or style |
| `ai/doors/le-tooling.md` | Boundaries | the door covering `internal/le/site/testdata/`, a declared subsystem, and `test/`, where the planned functional tests land | "Never import `internal/le` from product code" | agrees | Only regenerates `internal/le/site/testdata/` fixtures and adds `.ci`, `.wb`, and `.et` tests; product packages never import `internal/le` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | This spec changes keyless-list entry naming only; no data-plane validation or `ze:backend` gate moves |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict" | agrees | No backend-mismatch verdict changes; the update-name refusals are parse refusals, the same at every entry point |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | No firewall annotation or VPP verifier is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No selector leaf, backend name or `ze:backend` value changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | The update block's name reaches no route (AC-8), so no next-hop rewriting surface is added or moved |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | No `policy { statement }` form or `next-hop:*` chain reference changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain compilation or export-chain auto-insertion changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | No next-hop folding or `wireOverride` provenance check changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No next-hop validation on either chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "preserves the originator-chosen next hop on locally originated routes" | agrees | Static routes from update blocks keep their extraction (`extractRoutesFromUpdateBlock` reads `attribute` and `nlri` only), and AC-8 proves a name changes no route |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is published through one queryable implied-filter seam" | agrees | No filter-chain member or `\| implied` rendering changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | The refusals this spec adds (a repeated name, a name outside the identifier pattern, the retired `name` leaf) are parse refusals of BGP's `update` blocks, static routes that the 2026-11-29 row counts as an essential service; no additional service gains or loses a start-time rule |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | No VPP and kernel mismatch handling changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The essential services, which are the interfaces, the firewall, the FIB, the RIB" | agrees | A config whose update blocks repeat a name was refused at load before this spec and still is; the refusal of a repeated `default` joins the same parse refusal of the same essential service, with no start-time exclusion added |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | No plugin boot, management-plane declaration or `mandatory` value changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock `r.mu`" | agrees | No reactor subscriber or peer list is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No peer failure reporting changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | Naming or renaming an update block changes no route (AC-8), so it changes no neighbour's effective definition and owes no retry |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall leaf or leaf-list editing changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | No MPLS, `locrib` or `sysrib` path is touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No engine operation or plugin authorization profile changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "never drops events on queue overflow" | agrees | No event delivery changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | No plugin boot or dependency edge changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No AS_SET grant or process launch changes; update blocks are static config, which the row denies AS_SET origination, and this spec leaves that untouched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | A named entry with nothing beneath it (`update default { }`) prints as `update default` on a screen and as the full block in every saved form; an anonymous entry has no key to write, so `keyOnlyListEntry` answers false for it as it does for `KeyDefault` today and it keeps its block on every screen, which reads back to the same tree |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block" | agrees | `update` is not a grouped list; no grouped-list form changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | The duplicate-name refusal names the line of the repeated block as today; no editor view changes where hints are drawn |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list. Every entry is addressed by the key the operator wrote, so a refusal, a fix line and a typed path all name it the same way. The parser refuses a file that writes `inactive: peer edge { }` beside `peer edge { }`, and the editor and every other door refuse the command that would create such a pair, naming both entries and the fix (rename one, or delete the deactivated one). The lists that hold several entries under one key by design keep doing so: a list the schema declares a sequence (`ze:ordered`), a keyless list with a display key, a list whose only child is its `content` leaf, and an inline list whose entries differ in `path-information`. Repeated members of a leaf-list are values, not entries, and keep their own rule. Thomas, shown that two entries under one key need generated addresses (`edge#1`) that no operator wrote, ruled (voice-transcribed): "we should simply forbid to have an inactive peer (or other key) with the same name as an active key", and, on two deactivated entries under one key: "how can you have two inactive peer with the same name if you could not have the active name to make inactive"" | departs | The row names "a keyless list with a display key" as a list that holds several entries under one key by design. This spec deletes the display key, so the by-design member becomes "the anonymous entries of a keyless list": bare `update { }` blocks, active or deactivated, keep repeating, and a named block, `default` included, is unique like any other key, so `inactive: update edge { }` beside `update edge { }` is refused. The population the row protects is the same (the `update` list is the only keyless list), and only the words that select it change; see `### Documents departed from` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "use/store the hash of the yang we pre-compiled" | agrees | Deleting `extension display-key` and `leaf name` changes YANG inputs, which regenerate the cache through the existing hash check; no cache is used stale |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG file is committed; only the `.yang` sources change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | No editor key binding changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass configuration is touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | The add form and finder sit behind the existing web login; no authentication changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No API route is added |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | No looking-glass dispatch changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no credential to the web UI" | agrees | No login redirect changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No authentication mode or leaf name changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | No looking-glass transport changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No RFC 8522 route changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No command path or pipe is added; `ze config show` keeps its pipes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | No pipe operation changes; the printed config text is the answer they work on |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | No graceful-restart marker or restore path is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No text or table renderer changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "BGP peer `capabilities` and `statistics` views are declared command-owned pipe operations" | agrees | No `show bgp` command or pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC address" | agrees | No interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell or CLI interface command is touched; this spec changes config naming, the BGP resolver's view and one doctor message |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree." | agrees | No operational subject, view or subcommand is added or split. `ze config dump` and `ze config diff` are config commands whose answer is the resolved config map; AC-11 changes what that one tree holds (every update block the peer announces), not its shape or how it is reached |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | No pipe is added, renamed or baked into a path; the dump and diff answers keep the pipes they take today |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | No renderer changes. The JSON keys of the dump change because the data does (AC-11), never with screen width |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | No FlowSpec next hop or session leaf changes; an update block's name reaches no UPDATE (AC-8) |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row (`refeed-local`)" | agrees | No refeed, replay or sent receipt changes; the resolver change (AC-11) feeds `ze config dump` and `ze config diff`, and the routes the daemon builds still come from `patchRoutes` unchanged |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | No OTC Attribute, role or egress path is touched; the resolver change keeps inherited update blocks apart and leaves every role leaf's inheritance as it is (keyed and scalar values merge as today) |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Keep the raw IP address as the map key and inject" | agrees | No `show bgp` answer and no `\| resolve` or `\| origin` decoration is touched. The keys that change are those of `update` entries in the configuration and in `ze config dump`, which are not identity-keyed answers a pipe decorates |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Carry both fields with distinct meanings on all five commands" | agrees | No peer row of any `show bgp` command is touched; the resolver change concerns the update blocks a resolved peer holds in `ze config dump` and `ze config diff`, not a peer row's `peer` or `address` field |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Nest `show bgp rib` path attributes under `attributes`" | agrees | No route payload of `show bgp rib` or `show bgp rib best` and no pipe lookup is touched. An update block's `attribute` container is configuration and keeps its shape |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | The YANG change removes `extension display-key` and the `update` list's `leaf name` and gives keyless lists a key pattern; `update` is BGP's own configuration in BGP's module, not a client's setting of another feature, and no node moves between modules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BFD leaf or augment is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | No BFD client grammar is touched |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement" | agrees | No community handling and no egress path is touched. The daemon already announces every update block of a peer (`patchRoutes`); this spec changes their keys and the resolver's display of them, not the routes sent |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | No GR egress filter or `send-community` path is touched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | The bgp-watchdog walk order of update blocks changes (anonymous keys sort first, census), which can change the order of different prefixes it hands over; that order was never owed, and no test this spec adds asserts it (`TestWatchdogPoolsIgnoreUpdateBlockName` compares pool contents) |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers" | agrees | No graceful-restart container or `family` list changes; AC-11 accumulates only keyless lists, and the keyed `list family` keeps merging by key |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing backup." | agrees | No restore path changes; a restored config with bare and named update blocks reads back through the same parser |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | No restore staging changes |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | No marker storage changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "places an inline `# implied: ...` comment on the same line after the statement" | agrees | No `\| implied` rendering changes; an anonymous update block is printed bare and a named one with its name, neither carrying an implied comment |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path." | agrees | No bus participant, registration or message is added; an update block is static config, not a participant |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list written on a participant replaces the destinations its messages have by registration" | agrees | No `send > to` list or destination changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list limits who may address a participant" | agrees | No `receive > from` list changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No allow-list changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | No participant filter is compiled differently |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No arbitration, role rule or commit refusal between participants is added; the refusals this spec adds are parse refusals of one list's keys |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | No registered default or implied relationship is added; an anonymous block's internal key is no default and is never printed in config text |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI listener or TLS rule changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | The update block name adds no RIB or distribution setting to a peer or to `bgp`; it reaches no route (AC-8) |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | No managed listener or certificate handling changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "can commit the first or a later version of a declared" | agrees | A device configuration committed through the fleet web surface parses through the same `parseList`, so named and bare update blocks load there as anywhere; no fleet edit path changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode, never its run loop" | agrees | No validation path or external-program query changes; offline validation reaches the same parse refusals as the daemon |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | No interop suite or kernel capability check changes; scenarios with bare `update { }` blocks keep loading (AC-2) |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | No interop comparison changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | No VPN helper or scenario fixture changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No looking-glass listener or `tls` leaf changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | No certificate selection changes; the web finder and add form change behind the same listener |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting." | agrees | No certificate or start-time handling changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | No RFC 8522 API transport changes |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "resolves next hops against directly connected networks without the operator writing" | agrees | Static routes from update blocks keep their extraction and next hops; nothing in next-hop resolution or the connected source changes |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | No fleet alarm timer changes |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-11-28 | "is named by calendar version with a two-digit year" | agrees | No release naming changes |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for Linux only." | agrees | No update backend changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The proposed alarm defaults apply together." | agrees | No fleet alarm default changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose the following rule for Resource high at reconnect." | agrees | No resource alarm handling changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "When a critical alarm becomes visible again after its cause clears" | agrees | No toast or alarm visibility changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "For Force complete on a staged rollout" | agrees | No rollout behavior changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Add the device Alarms tab" | agrees | No fleet alarm page changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | The web change lies in the root package of `internal/component/web`; nothing under `web/fleetui` and no build tag or `feature-gates.txt` entry changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator writes `update <name> { ... }` or bare `update { ... }` in a config file, edits it in the CLI editor, or fills (or leaves blank) the optional `name` input in the web add form.
- Format at entry: hierarchical config text read by `internal/component/config/parser_list.go`, set-format / change-file lines read by `internal/component/config/setparser*.go`, CLI editor token paths read by `internal/component/cli/editor*.go`, or HTTP POST form field `name` read by `internal/component/web/handler_config_entry.go`.

### Transformation Path
1. Schema build (`internal/component/config/yang_schema.go` `yangToList`): for every YANG keyless list (`entry.Key == ""`), removes the `ze:display-key` scan and sets `ListNode.KeyLeaf` to a string `LeafNode` enforcing pattern `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*` with a human-readable format description.
2. Hierarchical parse (`internal/component/config/parser_list.go`):
   - Bare `update { ... }` passes `AnonymousListKey(node)` (`KeyAnonymous = "#anonymous"` for keyless lists; `KeyDefault` for keyed lists) to `addParsedListEntry`.
   - Named `update <word> { ... }` validates `<word>` through `ValidateListKey` (accepting `default`, `drop-ssh-scan`, etc.; refusing `#anonymous`, braces, quotes, whitespace) and passes `<word>` verbatim.
   - `addParsedListEntry` allows duplicates on keyless lists only when `IsAnonymousListKey(node, key)` is true (`#anonymous`), so repeated bare blocks store as `#anonymous`, `#anonymous#1`, ... while any repeated operator name (including `default`) is refused with `duplicate list key for <list>: <name>`.
3. Tree storage and merge (`internal/component/config/tree.go`): `AddListEntry` disambiguates repeated anonymous keys as `#anonymous`, `#anonymous#1`, ... in `listOrder`; `Clone` copies them intact. This spec does not change `mergeFrom`: under AC-16 of `spec-config-yang-accepted-input-correctness.md` the merge of two `bgp { }` blocks keeps exactly the repeats the block parser admits, which after this spec are the anonymous entries of a keyless list, and refuses a name both blocks write (R-4).
4. Route extraction (`internal/component/bgp/config/bgp_routes.go`): `extractRoutesFromTree` walks `GetListOrdered("update")` and passes only `entry.Value` to `extractRoutesFromUpdateBlock`, so the entry key reaches no route and no BGP message.
5. Hierarchical serialization and CLI tree diff (`serialize.go`, `serialize_annotated.go`, `serialize_blame.go`, `cli/diff_tree.go`): `WriteListEntry`, `serializeAnnotatedList`, and `serializeBlameList` call `ListEntryName(node, key)`. When `named` is true (including literal `default`), they write `update <name> {`; when `named` is false (`#anonymous`, `#anonymous#1`, ...), they write bare `update {`. `cli/diff_tree.go` already delegates to `WriteListEntry`.
6. Set-format, change-file, CLI, and web addressing (`list_key.go`, `setparser_refusal.go`, `cli/editor*.go`, `cli/completer.go`, `web/fragment.go`, `web/handler_config_entry.go`):
   - `ListKeyTokens` preserves `IsAnonymousKey(key)` verbatim (`#anonymous`, `#anonymous#1`) so set lines, change files, CLI auto-select, and web URLs address each anonymous block distinctly.
   - `ListPathStep` and `ParseListAddress` mark anonymous steps and serialized `IsAnonymousKey` tokens on keyless lists with `ListAddress.Anonymous = true`; `EnsureListEntry` and `SetParser.lineKeyRefusal` admit those internal anonymous addresses while operator-facing surfaces (`parseList`, CLI `set`, web add form with non-empty `name`) continue calling `ValidateListKey` directly and refusing spoofed `#anonymous` input.
   - `cli/completer.go` calls `config.IsAnonymousEntryKey(keyless, entry.Key)`, showing `#N` for anonymous entries and the actual name (including `default`) for named entries.
   - `web/fragment.go` calls `config.ListEntryName(listNode, k)`: named entries show their name in `NamedItems`; anonymous entries show `keylessEntrySummary` (or `#<pos>` when empty) in `UnnamedItems`, each linked to its distinct `%23anonymous` / `%23anonymous%23N` URL.
   - `web/handler_config_entry.go` validates a non-empty `name` with `ValidateListKey` and, when `name` is empty on a keyless list, allocates `config.NextAnonymousListKey(existing)` so the new block is stored as anonymous and commits as bare `update {`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config text ↔ config tree | `parseList` assigns `KeyAnonymous` to bare keyless entries and validates named entries; `WriteListEntry`, `serializeAnnotatedList`, and `serializeBlameList` consult `ListEntryName` | No |
| Config tree ↔ set-format & per-user change files | `ListKeyTokens` preserves `#anonymous` / `#anonymous#N` through `QuoteIfNeeded`; `SetParser` and `ParseChangeFile` replay them with `ListAddress.Anonymous = true` | No |
| Config tree ↔ CLI editor, diff, and completion | `editor.go` and `editor_annotated.go` use `AnonymousListKey`; `editor_walk.go` uses `ListPathStep`; `diff_tree.go` delegates to `WriteListEntry`; `completer.go` uses `IsAnonymousEntryKey` | No |
| Config tree ↔ web finder and add form | `addFormOverlay` posts optional `name`; `HandleConfigAddWithAuthorizer` validates non-empty `name` or allocates `NextAnonymousListKey`; `buildListColumn` labels via `ListEntryName` and links via `encodeConfigPath` + `ListKeyTokens` | No |
| Config tree ↔ BGP reactor | `extractRoutesFromUpdateBlock` reads `attribute` and `nlri` only, never the entry key | No |

### Changed-Wire Census

No BGP protocol wire bytes change: `extractRoutesFromUpdateBlock`
(`internal/component/bgp/config/bgp_routes.go:80-120`) reads only `attribute`
and `nlri` children of each `update` entry and never reads the entry key or a
`name` leaf. The wires that change are the config text format, the set/change
file format, and the web add-form/finder HTTP transport for keyless list
entries.

**Search evidence:** Searched `internal/` and `docs/` with `grep -rn` for
`KeyDefault`, `DisplayKey`, `display-key`, `ValidateListKey`, `ListKeyTokens`,
`ParseListAddress`, and `StripListKeySuffix` on 2026-11-26, plus a brace-depth
scan of all `internal/**/*-conf.yang` files confirming `list update` in
`internal/component/bgp/yang/ze-bgp-conf.yang:436` is the sole keyless config
list. Positive controls matched `internal/component/config/serialize.go`
(`WriteListEntry`), `internal/component/config/parser_list.go` (`parseList`),
`internal/component/config/serialize_set.go` (`serializeSetList`),
`internal/component/config/setparser_refusal.go` (`lineKeyRefusal`),
`internal/component/web/component_add_form_overlay.templ` (`addFormOverlay`),
and `internal/component/web/handler_config_entry.go`
(`HandleConfigAddWithAuthorizer`). On 2026-12-08, after the design judge's
refusal, `KeyDefault` and `ListEntryKey(` were searched in non-test Go under
`internal/`, `cmd/` and `pkg/` outside the config, CLI and web packages,
`"update"` in `internal/component/bgp/config/`, `AddListEntry("update"` in
`internal/` and `cmd/`, and `update/default` in `test/` and the doctor,
watchdog, dump and diff packages. Every hit that reads the update list's key
is a row of the second table below (watchdog, resolver, AS112 doctor, record
reader, CLI read-back, ExaBGP migration); the other `KeyDefault` hits are
policy statements' own `default` field and the keyed `attach process` list
(`bgp/config/plugins.go`), which this spec leaves alone. `update/default` has
an expectation only in `internal/component/doctor/checks_as112_fix_line_test.go`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Hierarchical config text (`update` block header and body) | writer | `internal/component/config/serialize.go` (`WriteListEntry`), `serialize_annotated.go` (`serializeAnnotatedList`), `serialize_blame.go` (`serializeBlameList`), `internal/component/cli/diff_tree.go` (`diffPrintedListEntry`) | All four emit list headers; `WriteListEntry`, `serializeAnnotatedList`, and `serializeBlameList` compare raw `key != KeyDefault` today; `diffPrintedListEntry` delegates to `WriteListEntry` | Change: route all three config writers through `ListEntryName(node, key)` so anonymous blocks write bare `update {` and named blocks (including `default`) write `update <name> {`; `diffPrintedListEntry` inherits automatically |
| Hierarchical config text (`update` block header and body) | reader | `internal/component/config/parser_list.go` (`parseList`, `addParsedListEntry`), plus operator config files and `test/**/*.ci` fixtures | `parseList` assigns `KeyDefault` to bare blocks and accepts `leaf name` via `ze-bgp-conf.yang`; repo scan found zero configs using `update { name ...; }` | Change: assign `AnonymousListKey(node)` to bare blocks, delete `leaf name` so `update { name x; }` is refused as an unknown field, validate supplied names with `ValidateListKey`, and refuse duplicate literal `default` while keeping bare blocks repeatable |
| Set-format and change-file text (keyless list entry address token) | writer | `internal/component/config/serialize_set.go` (`serializeSetList`, `serializeSetMetaList`), `serialize_annotated.go` (`serializeAnnotatedSetList`), `change_file.go` (`SerializeChangeFile`) | All call `setFormEntry` / `ListKeyTokens` -> `QuoteIfNeeded` with the storage key; `ListKeyTokens` keeps every byte of it at HEAD, and a repeat's record line (`writeListKeyRecord`, `list_repeat.go`) names its written key | Preserved: no change to `ListKeyTokens` or the writers; the tokens become `"#anonymous"` and `"#anonymous#1"`, quoted by `QuoteIfNeeded`, and the record line of an anonymous repeat names `"#anonymous"` |
| Set-format and change-file text (keyless list entry address token) | reader | `internal/component/config/setparser.go` (`walkAndSet`), `setparser_entries.go` (`walkAndSetListEntry`), `setparser_refusal.go` (`lineKeyRefusal`), `change_file.go` (`ParseChangeFile`, `materializeMetaPaths`) | `walkAndSetListEntry` validates via `lineKeyRefusal` -> `ValidateListKey` and creates entries via `ParseListAddress` -> `EnsureListEntry`; `materializeMetaPaths` passes `Tokens == 0`; the record reader `listKeyRecord` (`list_repeat.go`) lets only a written key of `KeyDefault` through unjudged | Change: `ParseListAddress` marks keyless `IsAnonymousKey` tokens `Anonymous: true`; `EnsureListEntry` and `lineKeyRefusal` admit those internal replay tokens while rejecting all other invalid names; `listKeyRecord` lets through the written key `AnonymousListKey(list)` answers for the list (`#anonymous` for a keyless list, `KeyDefault` for any other), so the record line of an anonymous repeat replays (AC-10) |
| Web HTTP form & URL path (keyless list add and navigation) | writer | `internal/component/web/component_add_form_overlay.templ` (`addFormOverlay`), `internal/component/web/fragment.go` (`buildListColumn`), `internal/component/web/path_transport.go` (`encodeConfigPath`) | `addFormOverlay` currently posts `field:<display-key>` for keyless lists; `buildListColumn` builds `/show/.../<encoded-key>/` via `ListKeyTokens` + `encodeConfigPath` | Change: `addFormOverlay` posts optional `name` field for keyless lists; `buildListColumn` labels via `ListEntryName` and emits distinct `%23anonymous` / `%23anonymous%23N` links via `ListKeyTokens` |
| Web HTTP form & URL path (keyless list add and navigation) | reader | `internal/component/web/handler_config_entry.go` (`HandleConfigAddWithAuthorizer`), `internal/component/web/fragment.go` (`HandleFragment`), `internal/component/web/handler_config_walk.go` (`walkTree`), `internal/component/web/path_transport.go` (`decodeConfigPath`) | `HandleConfigAddWithAuthorizer` reads `r.FormValue("name")` and falls back to sequential `"1"`, `"2"` for keyless lists; `walkTree` resolves path tokens via `ListPathStep` | Change: validate non-empty `name` with `ValidateListKey` (refusing spoofed `#anonymous`), allocate `NextAnonymousListKey` when `name` is empty, and resolve `%23anonymous` / `%23anonymous%23N` through `ListPathStep` |

Added 2026-12-07, a wire the census above missed:

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Plugin config map (the Stage 2 JSON body a plugin receives, and the map a tree is rebuilt from) | writer and reader | `internal/component/config/tree.go` (`ToPluginMap`, `toMap`), `internal/component/config/plugin_map.go` (`TreeFromPluginMap`, which restores a written key from `configvalue.ListKeyField`) | `toMap` keys each list entry by its storage key and carries the written key of a repeat beside it; today two bare blocks lower as `default` and `default#1` | Change: they lower as `#anonymous` and `#anonymous#1` with the written key `#anonymous`, and a block named `default` as `default`. The route loader reads entry values only (`extractRoutesFromTree`); the readers that do touch the key are each given a disposition in the table below, which this row's earlier claim that no reader depends on the key had missed. A third-party plugin that receives the `bgp` root sees the new keys, which carry no meaning and owe no compatibility before the first release (`ai/META-DECISIONS.md`, "Ze is pre-release"). `TestConfigTextRoundTrip` adds a `ToPluginMap` then `TreeFromPluginMap` round trip of the AC-10 config |

Added 2026-12-08, the readers outside the config package that the census above missed (judge refusal of 2026-12-07):

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Plugin config map (the Stage 2 JSON body a plugin receives, and the map a tree is rebuilt from) | reader | `internal/component/bgp/plugins/watchdog/config.go` (`collectWatchdogRoutes`), `watchdog/doctor.go` (`watchdogUpdateMapRouteFindings`) | Both walk the update map in sorted storage-key order and read the key for that order only; a duplicate route is refused naming peer, pool and route, never the block | Preserved, no code change. The order changes: `#` sorts before every letter and digit, so anonymous blocks now come before named ones, where today `default` and `default#N` sort among the names. That order was never the config order (`default#10` sorts before `default#2`), the set of routes in each pool is the same, and which of two duplicate routes is met first does not change the refusal, which names no block. `TestWatchdogPoolsIgnoreUpdateBlockName` proves the pools are equal with names, `default` and bare blocks (AC-8) |
| Resolved bgp map (`ze config dump` JSON, `ze config diff` paths) | writer | `internal/component/bgp/config/resolve.go` (`ResolveBGPTree`, `deepMergeAt`, `mergeListEntries`) | Inherited list entries merge into the lower level's entry under the same storage key; today a group bare block and a peer bare block (both `default`) become one resolved entry, and so do a group `update default { }` and a peer bare block, while the daemon announces both (`patchRoutes`, Layers 0 to 2) | Change (AC-11): for a keyless list the resolver keeps every entry of every level instead of merging two that share a storage key; an inherited entry whose storage key the resolved list already holds is added under the next key `Tree.AddListEntry`'s rule generates (`#anonymous#1`, `x#1`). The keys change from `default` / `default#N` to `#anonymous` / `#anonymous#N`, and a block named `default` keeps `default` |
| Resolved bgp map (`ze config dump` JSON, `ze config diff` paths) | reader | `internal/component/config/cli/cmd_dump.go` (`dumpMap["bgp"] = bgpTree`), `internal/component/config/infra/diff.go` (`NewDiffSide`, `DiffConfigs`), and the operator or script reading their output | Both print the resolved map as it is, keys included | Change, no code edit: the dump and the diff show each block the daemon announces, under the keys above. A grep of `test/` and of the dump and diff tests on 2026-12-08 found no expectation on `update/default`; the implementation re-checks every `.ci` and fixture that reads dump or diff output of an update block (`ai/META-DECISIONS.md`, "Ze is pre-release": a changed output re-validates every user) |
| AS112 doctor message and fix line | writer | `internal/component/doctor/checks_as112_coordination.go` (`configPlace.entry`, `configPlace.command`) | The message names an entry by its written key (`bgp/peer/peer1/update/default` for a bare block); the fix is a `set` line built from storage keys (`update "default#1"`) | Change (AC-12): the message names an anonymous block by its list path with no key word (`bgp/peer/peer1/update`), because the operator wrote none; a named block keeps its name (`default` included). The fix line keeps the storage key (`set bgp peer peer1 update "#anonymous#1" watchdog withdraw true`) |
| AS112 doctor message and fix line | reader | the operator, who types the fix line in the CLI editor (`cli/editor_walk.go` -> `config.EnsureListEntry`) or replays it as a set line (`SetParser`, `lineKeyRefusal`) | `EnsureListEntry` returns an entry stored under the addressed key unjudged and judges only the creation of a new one | Preserved: the fix line reaches the stored block on both paths, by the unjudged lookup in the CLI and by `ListAddress.Anonymous` on replay (R-2). `TestCheckAS112WatchdogWithdraw_RepeatedUpdateBlock` is updated to the new keys and also applies each fix line, asserting it changes the block it names |
| Set-form record line of a repeat | writer | `internal/component/config/list_repeat.go` (`writeListKeyRecord`) | Writes the written key of a repeat (`#anonymous` for a second bare block) | Preserved, no change |
| Set-form record line of a repeat | reader | `internal/component/config/list_repeat.go` (`listKeyRecord`) | Only a written key of `KeyDefault` skips `ValidateListKey` | Change: the reader compares the written key with `AnonymousListKey(list)`, so `!list-key "#anonymous"` replays while an operator-typed invalid written key is still refused (AC-10) |
| Hierarchical config text (`update` block header and body) | reader | `internal/component/cli/validated_span.go` (the anonymous branch of the read-back walk, which pairs the printed read-back with the candidate) | An anonymous path pairs only with storage key `config.KeyDefault` | Change: the branch asks `config.IsAnonymousEntryKey` of the paired entry, so a bare update block's validation span is found again; `TestValidatedSpanFindsAnonymousUpdateBlock` |
| ExaBGP migration tree and text | writer and reader | `internal/exabgp/migration/migrate_routes.go` (`AddListEntry("update", "", ...)`), `internal/exabgp/migration/migrate_serialize.go` (`SerializeTree`) | The migration's own tree stores update entries under `""` (`#1`, `#2` for repeats) and its own printer writes every entry as a bare `update {` without reading the key; no shared serializer, `ToMap` or plugin map takes that tree | Preserved, no change: the migration's output text is the same before and after, and the configs it writes parse through `parseList` into `#anonymous` entries like any other bare block. Its existing tests (`internal/exabgp/migration`) keep asserting the text |

### Integration Points
- `config.KeyAnonymous` (`"#anonymous"`) - collision-free internal key root for anonymous keyless-list entries, declared beside `config.KeyDefault` in `internal/component/config/parser.go`.
- `config.AnonymousListKey`, `config.IsAnonymousKey`, `config.IsAnonymousEntryKey`, `config.ListEntryName`, `config.NextAnonymousListKey` - the single shared identity API in `internal/component/config`, consumed by `parser_list.go`, `tree.go`, `list_key.go`, `serialize.go`, `serialize_annotated.go`, `serialize_blame.go`, `setparser_refusal.go`, `cli/editor.go`, `cli/editor_annotated.go`, `cli/completer.go`, `web/fragment.go`, and `web/handler_config_entry.go`.
- `ListNode.KeyName` and `ListNode.KeyLeaf` - `KeyName` stays empty for `list update` (keeping the name optional, since YANG `key` makes a leaf mandatory), while `yangToList` populates `KeyLeaf` on every YANG keyless list with the `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*` identifier pattern so `ValidateListKey` enforces it uniformly.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Names enter through `parseList`, `SetParser`, CLI editor, or web add form, validate via `ValidateListKey`, store in `config.Tree`, and leave through `ListEntryName` / `ListKeyTokens`; no surface reads config text directly |
| No unintended coupling (components stay isolated) | Yes | `internal/component/web` and `internal/component/cli` call into `internal/component/config` (the existing allowed direction); `config` holds zero BGP imports and neither `config`, `cli`, nor `web` names `update` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Every surface calls the shared `config.ListEntryName` / `config.IsAnonymousEntryKey` / `config.AnonymousListKey` helpers, `cli/diff_tree.go` already delegates to `config.WriteListEntry`, and keyless name validation reuses `ValidateListKey` via `ListNode.KeyLeaf` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Config parsing and serialization are off the BGP packet hot path; serializers keep writing through `textbuf.Buffer` |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No new command, view, family, or per-feature field is added; deleting `ListNode.DisplayKey` shrinks `ListNode`, and keyless-list behavior is driven generically by `ListNode.KeyName == ""` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name (`ai/rules/principles.md`) | Yes | Searched `internal/component/config/`, `internal/component/cli/`, and `internal/component/web/` for `DisplayKey` and `KeyDefault`; every rule keys off `ListNode.KeyName == ""` (or YANG `entry.Key == ""`) and `IsAnonymousKey`, never hardcoding `"update"` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `list update` is the only keyless list the config parser reaches, so widening the duplicate-anonymous allowance and optional-name pattern to every YANG keyless list changes only update blocks | A brace-depth walk of every `internal/**/*-conf.yang` on 2026-11-26 returned exactly one hit: `internal/component/bgp/yang/ze-bgp-conf.yang:436: list update` | A second keyless config list would inherit the identifier pattern and repeatable-anonymous rule | Re-run the `-conf.yang` keyless-list check during implementation and confirm the list set | validated (2026-11-26) |
| A-2 | No config, test, doc, or fixture in the tree uses `update { name <x>; }` | A scan of `.ci`, `.conf`, `.et`, `.md`, and `.txt` returned zero hits on 2026-09-13; grep for `display-key` on 2026-11-26 found only the schema, Go plumbing, and the two extension doc rows | Deleting the leaf breaks a fixture, which is rewritten to `update <name> {` in this work | Scoped tests `./le test unit pkg path ./internal/component/bgp/config/`, `./le test functional parse`, and `./le test functional editor` after deleting `leaf name` | unvalidated |
| A-3 | Nothing reads the update entry key to decide routing behavior | `extractRoutesFromTree` and `extractRoutesFromUpdateBlock` (`internal/component/bgp/config/bgp_routes.go:80-120`) read `entry.Value` (`attribute` and `nlri`) only; owner ruling of 2026-09-13 confirms the name is operator memory | A rename would alter routing | AC-8 (`TestUpdateBlockNameDoesNotReachRoutes`) | unvalidated |
| A-4 | The web `name` form field carries the optional name for keyless lists without a new endpoint or handler route | `HandleConfigAddWithAuthorizer` (`internal/component/web/handler_config_entry.go:80`) already reads `r.FormValue("name")` before the keyless branch | Form submission would need a separate handler branch | AC-6, AC-7, `TestConfigAddKeylessEntryTakesOptionalName`, and `test/web/update-block-name.wb` | unvalidated |
| A-5 | `KeyAnonymous = "#anonymous"` cannot collide with any valid operator name or CLI positional `#N` selector | `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*` forbids `#`; `resolveListKey` (`cli/editor.go:1046`) and `resolveMetaListKey` (`cli/editor_annotated.go:222`) match only `#<positive-int>` | An operator could spoof an anonymous key or `#1` could misresolve | `TestKeylessListRefusesSpoofedAnonymousKey`, `TestConfigTextRoundTrip`, and CLI completion/walk unit tests | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Deleting `ze:display-key` without replacing the `DisplayKey` condition in `allowsDuplicateParsedListEntries` makes every config with two bare update blocks fail to load | `test/parse/simple-v4.ci` and `test/parse/simple-v6.ci` fail immediately | Replace the condition with `node.KeyName == "" && IsAnonymousListKey(node, key)` in the same edit as deleting `DisplayKey`, guarded by AC-2 |
| R-2 | Operator input spoofs `#anonymous` or `#anonymous#1` to create an anonymous block through a name input or bypass duplicate checks | Unit test submitting `update "#anonymous" { }` or web form `name=#anonymous` succeeds | Enforce `ValidateListKey` (pattern `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*`) on every operator-facing entry point that creates an entry (`parseList`, CLI `set`, web add form non-empty `name`), so no typed `#anonymous` ever creates one; admit `ListAddress.Anonymous` only for anonymous steps and serialized set/change-file replay. Addressing an entry that is already stored is not creation: `EnsureListEntry` returns it unjudged, which is how the AS112 doctor's fix line (`update "#anonymous#1"`) reaches the block it names; an existing entry reached that way is the same entry, so no duplicate check or name rule is bypassed |
| R-3 | Multiple anonymous blocks in a web session or set-format file collapse into one entry when serialized or clicked in the finder | Two bare blocks share one URL or one set path | `ListKeyTokens` already keeps every byte of the storage key (`#anonymous#1`), so nothing collapses; the set-format round trip and the web finder tests hold it |
| R-4 | Merging two blocks of the `bgp` container that each contain bare `update { }` blocks overwrites the first anonymous entry. `bgp` is the one shipped container that holds `update` directly (`uses update-block`, `ze-bgp-conf.yang` line 340); `group` and `peer` are lists, so writing `peer p1 { }` twice repeats the peer's own key, which AC-16 refuses before any update entry is merged (`mergeFrom` is reached only from `MergeContainer`) | `mergeFrom` assigns `t.lists["update"]["#anonymous"] = v["#anonymous"]` | Not this spec's rule. The merge of a container written in two blocks is owned by AC-16 of `plan/release/fixes/spec-config-yang-accepted-input-correctness.md` (decided by the main session on 2026-12-08): a repeated key across two blocks is refused as it is in one block, and the entries the block parser admits as repeats are kept. This spec changes only which repeats the block parser admits (`allowsDuplicateParsedListEntries`: the anonymous entries of a keyless list, in place of the display-key condition), so under AC-16 bare blocks in two `bgp { }` blocks are all kept, active or deactivated, as one block keeps them, and a named block (`default` included) written in both is refused. Of those outcomes this spec changes two: the bare blocks are stored under `#anonymous` keys, and `update default { }` written in both blocks, which the display-key condition admits today as a repeat of `KeyDefault`, is refused. A name other than `default` is refused across two blocks by AC-16 with or without this spec, in AC-16's words when both blocks are active, and in the editor-refusal spec's AC-12 words when one is deactivated (`inactive: update edge { }` in one `bgp` block, `update edge { }` in the other); this spec asserts neither wording. That spec lands before this one or with it (Depends), and AC-2's merged case and AC-3's two-block case prove the result here |
| R-6 | A reader outside the config package keeps reading `KeyDefault` as the anonymous key, or prints `#anonymous` where the operator wrote nothing | A watchdog, resolver, doctor, record-line or read-back test reds, or a message names `#anonymous` | Each reader has its disposition in the census ("Added 2026-12-08"); AC-8, AC-10, AC-11 and AC-12 test them |
| R-5 | The web golden fixture for the keyless add form (`add_form_overlay--keyless.html`) and the two published site fixtures (`published-configuration.md`, `published-yang-config-tree.json`) carry `DisplayKey` / `leaf name` and go red | `./le test unit pkg path ./internal/component/web/` and `./le test unit pkg path ./internal/le/site/` report golden mismatches | Regenerate `component_add_form_overlay_templ.go`, the web golden fixture, and both `internal/le/site/testdata/` fixtures in the same work and review every diff line |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Config load or save. A wrong duplicate-entry condition refuses every config with two bare update blocks (most of the BGP test corpus and interop scenarios). A wrong serializer emits a fabricated key into an operator's file on `ze config fmt -w` or drops a literal `default` name. A wrong `ListKeyTokens` collapses multiple bare blocks in set/change files or web finder links. No BGP protocol wire behavior changes either way |
| How is it reverted? | A single commit revert. Config text written with `update <name> {` and bare `update {` stays valid before and after; the only removed syntax is `update { name <x>; }`, which nothing in the tree uses |
| Who else touches this path? | `internal/component/config` serialization is shared by CLI show, tree diff, blame, and annotated views and by the web editor. `ze:display-key` has exactly one user in the tree (`list update`). Keyed lists keep `KeyDefault` untouched. The anonymous update key is also read by the bgp-watchdog plugin and its doctor (sorted walk, order only), the BGP resolver behind `ze config dump` and `ze config diff`, the AS112 doctor checks, the set-form record reader, the CLI read-back walk, and the ExaBGP migration's own tree; the census ("Added 2026-12-08") gives each its disposition. The migration's output text does not change |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate` on a config holding `update drop-ssh-scan { ... }` and `update default { ... }` mixed with bare `update { }` blocks | → | `parseList` + `addParsedListEntry` + `ValidateListKey` | `test-update-block-name` (`test/parse/update-block-name.ci`) |
| `ze config fmt -w -` on a config holding `update default { }` and two bare `update { }` blocks | → | `WriteListEntry` through `ListEntryName` | `TestSerializeOmitsGeneratedListKey` |
| `ze config validate` on a config holding `update { name x; }` | → | deleted `leaf name` -> parser unknown-field refusal | `TestUpdateBlockRejectsRetiredNameLeaf` |
| Web finder GET `/show/bgp/peer/p1/update/` | → | `buildListColumn` through `ListEntryName` and `ListKeyTokens` | `TestBuildListColumnShowsUpdateBlockName` |
| Web add form POST `/config/add/bgp/peer/p1/update/` with a name and with an empty name | → | `HandleConfigAddWithAuthorizer` through `ValidateListKey` and `NextAnonymousListKey` | `test-web-update-block-name` (`test/web/update-block-name.wb`) |
| CLI `edit bgp peer p1 update <tab>` | → | `Completer.listKeyCompletions` through `config.IsAnonymousEntryKey` | `test-editor-update-block-name` (`test/editor/completion/bgp-peer-update-name.et`) |
| `ze config dump` on a config with update blocks at the bgp, group and peer levels | → | `ResolveBGPTree` -> `mergeListEntries` keeping every keyless entry | `TestResolvedPeerKeepsEveryUpdateBlock`, and `test-update-block-name` (`test/parse/update-block-name.ci`) runs `ze config dump` on its config and asserts the peer's update entries |
| `ze doctor` AS112 watchdog check | → | `configPlace.entry` naming an anonymous block with no key, `configPlace.command` with the storage key | `TestCheckAS112WatchdogWithdraw_RepeatedUpdateBlock` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A config holds `update drop-ssh-scan { attribute {} nlri {} }` | Config load succeeds, the entry is stored under key `drop-ssh-scan`, plain/annotated/blame serializers write `update drop-ssh-scan {`, CLI completion offers `drop-ssh-scan`, and the web finder lists `drop-ssh-scan` under `NamedItems` | None; every surface must read the one entry-key fact |
| AC-2 | A config holds two or more bare `update { }` blocks in one container (at `bgp`, `group`, or `peer` level, or in two blocks of the `bgp` container, the one shipped container that holds `update` directly, merged by AC-16 of `spec-config-yang-accepted-input-correctness.md`) | Config load succeeds, each bare block is stored as a distinct anonymous entry (`#anonymous`, `#anonymous#1`, ...) in insertion order, and all routes from every block are extracted | Keyed lists continue to use `KeyDefault` for their legacy anonymous form (`attach process`, `exabgp` `api`, `InlineListNode`) because this spec scopes collision-free `KeyAnonymous` to keyless lists |
| AC-3 | A config holds two update blocks with the same name — including two explicitly named `default` with bare anonymous blocks before or between them, and `update default { }` written in each of two `bgp { }` blocks (the two-block case this spec changes: admitted today as a repeat of `KeyDefault`, refused after it by AC-16 of `spec-config-yang-accepted-input-correctness.md`, with that AC's message) — or an invalid name such as `#anonymous` or `bad name` | Config load refuses a duplicate in one block with the parser's duplicate-key refusal naming the line (`duplicate list key for update: <name>` today, in the words `spec-editor-refusal-names-the-active-entry.md`, which lands first, gives that refusal), and a duplicate across two blocks with AC-16's refusal, and refuses invalid names via `ValidateListKey` pattern refusal (`[a-zA-Z0-9_][a-zA-Z0-9_.\-]*`) | Bare blocks, active or deactivated (`update { }` beside `inactive: update { }`), stay repeatable, because they are the anonymous entries of a keyless list that the 2026-12-05 row of `docs/architecture/config/syntax.md` keeps by design (as departed from in this spec). Corrected 2026-12-07: a deactivated named block beside one under the same name (`inactive: update edge { }` beside `update edge { }`) is refused, not permitted, under that row and `spec-editor-refusal-names-the-active-entry.md`, which lands first |
| AC-4 | A config holds `update { name drop-ssh-scan; ... }` | Config load refuses the file, reporting `unknown field in update: name` | None; `leaf name` is deleted rather than deprecated (`ai/rules/no-layering.md`) |
| AC-5 | `ze config fmt` or `ze config show` (plain, annotated, or blame) runs over a peer holding `update default { }`, `update drop-ssh-scan { }`, and two bare `update { }` blocks | The output writes `update default {`, `update drop-ssh-scan {`, and two bare `update {` blocks in insertion order, preserving every supplied name verbatim and emitting bare `update {` for every anonymous block | Existing comment and indentation formatting rules remain unchanged |
| AC-6 | An operator adds an update block in the web add form with a valid name (such as `drop-ssh-scan` or `default`) typed into the optional `name` input | The handler creates the entry under that exact key, redirects to it, the finder shows it under `NamedItems` with that name, and committing writes `update <name> {` | Invalid names typed in the `name` input (including `#anonymous`) are refused by `ValidateListKey` with an inline add-form error |
| AC-7 | An operator adds one or more update blocks in the web add form with the optional `name` input left empty | Each block is created under a distinct anonymous key (`#anonymous`, `#anonymous#1`, ...), the finder shows its content summary (or `#<pos>` when empty) under `UnnamedItems` with a distinct clickable URL per block, and committing writes bare `update {` for each block | Existing `keylessEntrySummary` child-list-key and first-leaf fallbacks remain for anonymous entries so unnamed blocks stay recognizable in the finder |
| AC-8 | An update block's name is changed (or added/removed) while its `attribute` and `nlri` children stay identical | `extractRoutesFromTree` produces byte-for-byte identical `StaticRoutes` and `PluginRoutes`, confirming the name reaches no BGP wire message, and the bgp-watchdog plugin builds the same pools with the same routes from the Stage 2 map (`collectWatchdogRoutes`) | None; block identity is strictly operator memory. The order in which the watchdog walks the blocks changes (anonymous keys sort first); the pools it builds do not |
| AC-9 | The full YANG schema and compiled tree are inspected | The loaded schema has `list update` with `KeyName == ""`, a `KeyLeaf` enforcing `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*`, and zero `ze:display-key` declarations or `ListNode.DisplayKey` references across `internal/` and `docs/` | Prose in `plan/` historical records (outside `internal/` and `docs/`) may mention the retired extension by name as history |
| AC-10 | A config containing `update default { }`, `update drop-ssh-scan { }`, and two bare `update { }` blocks is round-tripped through plain, annotated, blame, and set/change-file serializers and re-parsed, and inspected via CLI diff and completion | Every round trip preserves both supplied names (`default` and `drop-ssh-scan`) and both distinct anonymous blocks; CLI completion offers `default`, `drop-ssh-scan`, `#N` for each anonymous entry, and CLI tree diff renders `update default {` and bare `update {` identically to `Serialize` | Set-format and change-file storage retain the quoted internal key token (`"#anonymous"`, `"#anonymous#1"`), and the record line of an anonymous repeat names `"#anonymous"` and replays (`listKeyRecord`), so replay keeps multiple anonymous blocks distinct; hierarchical config text always writes bare `update {`. The CLI read-back walk finds the validation span of a bare block (`validated_span.go`) |
| AC-11 | `ze config dump` and `ze config diff` run over a config with a bare block and `update default { }` at the bgp level, a bare block and `update x { }` in group `g`, and a bare block and `update x { }` in peer `p1` of that group | The resolved peer `p1` holds six update entries, one per block the daemon announces for it (`patchRoutes`, Layers 0 to 2): no block's `attribute` or `nlri` is merged into another's. Its keys are distinct: the entry the resolver meets first under a written key keeps that key, and each later one takes the next key `Tree.AddListEntry`'s rule generates, so the six keys are `#anonymous`, `#anonymous#1`, `#anonymous#2`, `default`, `x` and `x#1` in the order the resolver layers the levels | Keyed lists keep merging inherited entries by key, as today; only a keyless list accumulates |
| AC-12 | `ze doctor` runs the AS112 watchdog check over a peer holding two bare update blocks and one `update default { }`, each with a watchdog that lacks `withdraw` | Each finding names `bgp/peer/peer1/update` for a bare block and `bgp/peer/peer1/update/default` for the named one, and its fix line (`set bgp peer peer1 update "#anonymous" watchdog withdraw true`, `... "#anonymous#1" ...`, `... default ...`), applied to the config through the CLI editor and through set-form replay, sets `withdraw` on the block that finding names and on no other | None; the message carries no word the operator did not write, and every fix line works |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Writes `update drop-ssh-scan { ... }`, `update default { ... }`, and two bare `update { }` blocks and runs `ze config fmt` | config text → `parseList` → `Tree` (`drop-ssh-scan`, `default`, `#anonymous`, `#anonymous#1`) → `WriteListEntry` (`ListEntryName`) → config text | `test/parse/update-block-name.ci` |
| 2 | Names two update blocks the same (including two `update default { }` blocks with bare blocks between them) and validates | config text → `parseList` → `addParsedListEntry` → duplicate-key refusal | `test/parse/update-block-name.ci` |
| 3 | Opens the web finder on a peer holding named (including `default`) and bare update blocks | `Tree` → `buildListColumn` (`ListEntryName`, `ListKeyTokens`) → finder column with `NamedItems` and distinct `UnnamedItems` URLs | `TestBuildListColumnShowsUpdateBlockName` |
| 4 | Adds a named update block and an unnamed update block in the web add form and commits | form POST → `HandleConfigAddWithAuthorizer` → `EditorManager` change file (`SetParser`) → commit → hierarchical config text | `test/web/update-block-name.wb` |
| 5 | Types `edit bgp peer p1 update ` and presses tab in the CLI | `Tree` → `Completer.listKeyCompletions` (`config.IsAnonymousEntryKey`) → completion list showing named keys (including `default`) and `#N` for bare entries | `test/editor/completion/bgp-peer-update-name.et` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestUpdateBlockNameIsTheEntryKey` | `internal/component/config/parser_list_test.go` | `update drop-ssh-scan { }` and `update default { }` store entries under those keys while bare `update { }` stores under `KeyAnonymous` (AC-1, AC-2) | |
| `TestKeylessListAllowsSeveralAnonymousEntries` | `internal/component/config/parser_list_test.go` | Multiple bare blocks in one container, and bare blocks in two `bgp { }` blocks merged by AC-16, stay distinct anonymous entries after `DisplayKey` is removed (AC-2) | |
| `TestKeylessListRefusesRepeatedName` | `internal/component/config/parser_list_test.go` | Repeated names — including two explicit `default` entries with anonymous blocks between them — are refused in one block by the parser's duplicate-key refusal, and `update default { }` written in each of two `bgp { }` blocks is refused by the AC-16 merge of `spec-config-yang-accepted-input-correctness.md` while bare blocks in the two `bgp { }` blocks are all kept under `#anonymous` keys (AC-2, AC-3). It asserts that each refusal happens and names `update default`, not the words of either refusal, which the editor-refusal spec and AC-16 own; `update x { }` in two `bgp { }` blocks, refused with or without this spec, is AC-16's rule for two active entries under a held key, and this test does not pin it | |
| `TestKeylessListRefusesSpoofedAnonymousKey` | `internal/component/config/parser_list_test.go` | `update "#anonymous" { }`, `update "-bad" { }`, and `update "bad name" { }` are refused by `ValidateListKey` against the real BGP schema (AC-3, R-2) | |
| `TestUpdateBlockRejectsRetiredNameLeaf` | `internal/component/bgp/config/bgp_routes_test.go` | `update { name x; }` is refused as `unknown field in update: name` against the real BGP schema (AC-4) | |
| `TestSerializeOmitsGeneratedListKey` | `internal/component/config/serialize_test.go` | Multiple anonymous entries are written as bare `update {` by plain, annotated, and blame serializers (AC-5) | |
| `TestSerializeWritesOperatorName` | `internal/component/config/serialize_test.go` | Named entries — including literal `default` mixed with bare blocks — are written as `update <name> {` by plain, annotated, and blame serializers (AC-5, AC-10) | |
| `TestConfigTextRoundTrip` | `internal/component/config/serialize_test.go` | Mixed `default`, named, and multiple bare blocks survive hierarchical parse → serialize → parse and set-format / change-file serialize → `SetParser` → hierarchical serialize, and `ToPluginMap` → `TreeFromPluginMap` → hierarchical serialize, with every identity intact (AC-10, R-3) | |
| `TestCompleterDistinguishesDefaultFromAnonymous` | `internal/component/cli/completer_test.go` | CLI completion offers `default` and `named` by name and `#N` for anonymous `KeyAnonymous` entries; CLI tree diff renders `update default {` and bare `update {` accurately (AC-10) | |
| `TestBuildListColumnShowsUpdateBlockName` | `internal/component/web/fragment_test.go` | Named entries (including `default`) show their name in `NamedItems`, anonymous entries show content summary (or `#<pos>`) in `UnnamedItems` with distinct `%23anonymous` / `%23anonymous%231` URLs (AC-1, AC-7) | |
| `TestConfigAddKeylessEntryTakesOptionalName` | `internal/component/web/handler_config_entry_test.go` | A posted name becomes the entry key, a spoofed `#anonymous` is refused, and an empty name creates distinct anonymous entries (`#anonymous`, `#anonymous#1`) that commit as bare `update {` (AC-6, AC-7) | |
| `TestUpdateBlockNameDoesNotReachRoutes` | `internal/component/bgp/config/bgp_routes_test.go` | The same block under different names or bare produces identical `StaticRoutes` and `PluginRoutes` (AC-8) | |
| `TestNoDisplayKeyExtensionRemains` | `internal/component/config/yang_schema_test.go` | No loaded module declares or uses `ze:display-key`, and `list update` carries `KeyName == ""` with the optional-name pattern on `KeyLeaf` (AC-9) | |
| `TestWatchdogPoolsIgnoreUpdateBlockName` | `internal/component/bgp/plugins/watchdog/config_test.go` | The pools `collectWatchdogRoutes` builds from a Stage 2 map of named, `default` and bare watchdog blocks equal those built from the same blocks all bare (AC-8) | |
| `TestSetFormRecordLineReplaysAnonymousRepeat` | `internal/component/config/list_repeat_test.go` | A set-form file holding two bare update blocks, with the record line `!list-key "#anonymous"` its writer emits, replays to both blocks; a record line naming `bad name` is still refused (AC-10) | |
| `TestValidatedSpanFindsAnonymousUpdateBlock` | `internal/component/cli/validated_span_test.go` | The read-back walk pairs a bare update block of the candidate with its printed read-back and answers its span (AC-10) | |
| `TestResolvedPeerKeepsEveryUpdateBlock` | `internal/component/bgp/config/resolve_test.go` | The AC-11 config resolves to six update entries on peer `p1`, none merged into another, under distinct keys; a keyed list beside it still merges inherited entries by key (AC-11) | |
| `TestCheckAS112WatchdogWithdraw_RepeatedUpdateBlock` (updated) | `internal/component/doctor/checks_as112_fix_line_test.go` | Expectations move from `update/default` and `"default#1"` to `update` and `"#anonymous#1"`, a named `default` block is added, and each fix line is applied through the editor and through set-form replay and must set `withdraw` on the block it names (AC-12). The old expectation names a key the operator never wrote, against the check's own contract (`configPlace`: the key the operator wrote), so the change is shown wrong against its source; it still owes a `ze-test-judge` verdict before it lands | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| update block name | identifier pattern `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*` carried on `ListNode.KeyLeaf` for YANG keyless lists | `a`, `0`, `_`, `default` as valid identifiers | empty name (selects the bare anonymous block, not an error); leading `-`, `.`, `#`, or space is invalid and refused | N/A, no length ceiling in the schema |
| anonymous blocks in one container | 0 to N | N (no ceiling) | N/A (0 blocks is a container with no update block, which is legal) | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `test-update-block-name` | `test/parse/update-block-name.ci` | Named (`drop-ssh-scan`, `default`) and multiple bare blocks in one peer load, format back with names preserved and bare blocks bare, reparse cleanly, and refuse a repeated `default` or ordinary name; `ze config dump` of a config with bare and named blocks at the bgp, group and peer levels shows every block on the peer, none merged (AC-11) | |
| `test-update-block-name-retired-leaf` | `test/parse/update-block-name-retired-leaf.ci` | `update { name x; }` is refused with `unknown field in update: name` | |
| `test-web-update-block-name` | `test/web/update-block-name.wb` | An operator adds a named update block and an unnamed update block in the web, reads both in the finder, and commits | |
| `test-editor-update-block-name` | `test/editor/completion/bgp-peer-update-name.et` | Key completion offers `drop-ssh-scan` and `default` for named blocks and `#N` for bare ones | |

### Interop Tests (Scope: protocol)
Not applicable. Scope is `config` and no wire-visible behavior changes.
`internal/component/bgp/config/bgp_routes.go` reads only the `attribute` and
`nlri` children of an update block and never its key, and AC-8 asserts that a
rename leaves the announced routes identical. Interop scenarios that carry bare
`update { }` blocks, such as `test/interop/scenarios/bgp-update-delay-frr`,
keep loading under AC-2.

## Subsystems changed

Converted 2026-12-07 from the retired Files to Modify and Files to Create
lists (`ai/META-DECISIONS.md`, "A spec does not name the files its
implementation will change"). The config, CLI and web changes sit in the root
package of each component, so no narrower subpackage holds them. The pages the
work edits are named in the Documentation Update Checklist; the tests it adds
are named in the TDD Test Plan.

- `internal/component/bgp/yang/` - `list update` loses `leaf name` and its `ze:display-key`, and its `description` and `ze:help` state the optional `update <name> {` spelling, the uniqueness per container (the literal `default` included), and that the name is display-only.
- `internal/component/config/yang/coreyang/` - the `display-key` extension of `ze-extensions.yang` (lines 374-383 at HEAD on 2026-12-08) is deleted with its comment block.
- `internal/component/bgp/config/` - the resolver's merge of inherited list entries (`mergeListEntries`, `resolve.go`) keeps every entry of a keyless list across the bgp, group and peer levels instead of merging two entries that share a storage key (AC-11), so `ze config dump` and `ze config diff` show each update block a peer announces, as the route loader already does (`patchRoutes`, `peers.go`, Layers 0 to 2).
- `internal/component/doctor/` - the AS112 checks name an anonymous update block by its list path with no key, as the operator wrote it, while the fix line keeps addressing the block by its storage key (AC-12).
- `internal/component/config/` - the shared anonymous-identity API (`KeyAnonymous`, `AnonymousListKey`, `IsAnonymousKey`, `IsAnonymousEntryKey`, `ListEntryName`, `NextAnonymousListKey`) declared beside `KeyDefault`; the schema build drops the display-key scan and `ListNode.DisplayKey` and gives every YANG keyless list a `KeyLeaf` carrying the identifier pattern, so `ValidateListKey` judges every operator-supplied name; the parser hands a bare block `AnonymousListKey` and admits a repeat only for an anonymous entry of a keyless list; the list-address codec marks an anonymous step or a replayed `#anonymous` token `Anonymous` so set-format and change-file replay skip the operator pattern while operator input does not; the set-line refusal and the set-form record reader admit those replay tokens; the tree merge of a container written in two blocks is not changed here (AC-16 of `spec-config-yang-accepted-input-correctness.md` owns it, R-4); and the plain, annotated and blame printers, the screen short form and the inline leaf-list form write a key only when `ListEntryName` says the entry is named (the 2026-12-04 rows of `docs/architecture/config/syntax.md`).
- `internal/component/cli/` - the editor's anonymous list lookups and its annotated metadata lookups use `config.AnonymousListKey` in place of `config.KeyDefault`, and key completion asks `config.IsAnonymousEntryKey` of the written key, so a block named `default` is offered by name and only anonymous blocks as `#N`. Tree diff already prints through `config.WriteListEntry` and changes with it.
- `internal/component/web/` - the finder labels a named keyless entry by its name under `NamedItems` and an anonymous one by its content summary (or `#<pos>`) under `UnnamedItems`, the summary loses its display-key branch, the add handler validates a typed name with `config.ValidateListKey` and allocates `config.NextAnonymousListKey` for an empty one, the add form's view data loses `DisplayKey`, and the add-form overlay `.templ` offers an optional `name` input in place of the retired leaf's field; its generated templ output and the keyless add-form golden fixture are regenerated.
- `internal/le/site/testdata/` - the two published site fixtures (configuration page and YANG config tree) are regenerated without the retired `update` `leaf name`.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/bgp/yang/ze-bgp-conf.yang` deletes `leaf name`; `internal/component/config/yang/coreyang/ze-extensions.yang` deletes `extension display-key` |
| YANG validation constraints | Yes | `yangToList` (`internal/component/config/yang_schema.go`) attaches the retired leaf's `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*` pattern to `ListNode.KeyLeaf` on YANG keyless lists so `ValidateListKey` enforces it |
| YANG custom validators | N-A | The identifier pattern is a native regex constraint; no `ze:validate` is needed |
| CLI commands/flags | N-A | No command or flag is added or changed; `edit bgp peer p1 update <name>` already resolves through `editor_walk.go` |
| CLI grammar (keyword before value) | N-A | `update <name>` is a list key after its list name, which is the existing grammar for every list |
| Editor autocomplete | Yes | `internal/component/cli/completer.go` switches from `isDefaultKey` to `config.IsAnonymousEntryKey` |
| Functional test for new RPC/API | N-A | No RPC or API is added; the four functional tests cover config parsing, web, and CLI completion |
| Pipe completeness | N-A | No command output is added or changed |
| Env var registration | N-A | No leaf under `environment/` is touched |
| Doctor check for runtime dependencies | N-A | No file path, socket, service, kernel module, port, or certificate is introduced |
| Doctor code per problem class | N-A | No new runtime warning, error log class, or doctor check is introduced; invalid/duplicate update names use the existing config parse/validation refusal path (`ValidateListKey` / `duplicate list key`). The AS112 checks keep their codes and change only how they name an anonymous block (AC-12) |
| Prometheus counters/metrics | N-A | No observable runtime state is added; the name reaches no runtime decision |
| BGP family surface (new SAFI / capability / attribute) | N-A | No family, capability, or attribute is touched |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | The named spelling already parses; this work settles it as the single spelling and deletes the retired leaf. `docs/features.md` describes update blocks as route announcements, which does not change |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md` and `docs/architecture/config/syntax.md`: the named spelling, the uniqueness rule, and the removed `ze:display-key` row |
| 3 | CLI command added/changed? | No | No command, flag, or exit code changes. The output of `ze config dump` and `ze config diff` changes for update blocks (AC-11: every block shown, anonymous keys `#anonymous`); the implementation checks `docs/guide/command-reference.md` and the configuration guide for a dump or diff example of an update block and corrects any it finds |
| 4 | API/RPC added/changed? | No | No RPC is touched. `docs/architecture/api/update-syntax.md` documents the `send bgp ... update` API command and notes bare `update` config blocks, which stay valid |
| 5 | Plugin added/changed? | No | No plugin registration, command, or IPC schema changes |
| 6 | Has a user guide page? | Yes | `docs/guide/configuration.md` (update block section) and `docs/guide/as112.md` |
| 7 | Wire format changed? | No | The name reaches no BGP wire message; AC-8 asserts it |
| 8 | Plugin SDK/protocol changed? | No | `InProcessConfigRouteParser` reads `attribute` and `nlri` tokens of a block, never its key |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Scope is `config`; no RFC requirement changes level or proof |
| 10 | Test infrastructure changed? | No | The four new tests use existing `.ci`, `.wb`, and `.et` runners with no runner changes |
| 11 | Affects daemon comparison? | No | `docs/comparison.md` compares daemon features; no feature is added or removed |
| 12 | Internal architecture changed? | Yes | `docs/architecture/config/yang-config-design.md` deletes the `ze:display-key` row; `docs/architecture/config/syntax.md` deletes `ze:display-key` and documents `update <name> {`; `docs/architecture/web-interface.md` and `docs/architecture/web-components.md` were checked against HEAD and neither mentions `ze:display-key` or `leaf name` |
| 13 | Route metadata keys added/changed? | No | No metadata key is written or read |
| 14 | Prometheus counters added/changed? | No | None added or changed |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Nothing registers or deregisters |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | DERIVED via `./le spec citation anchors spec plan/release/fixes/spec-update-block-name-is-the-list-key.md` on 2026-11-26. Modified: `docs/architecture/config/syntax.md`, `docs/architecture/config/yang-config-design.md`, `docs/guide/configuration.md`, `docs/guide/as112.md`. Checked and unaffected: `docs/architecture/web-components.md` (DECLARED by `fragment.go`/`view_fragment.go`: describes component inventory and `NamedItems`/`UnnamedItems` layout, agrees with named-before-unnamed finder items), `docs/architecture/web-interface.md` (DECLARED by `handler_config_entry.go`/`component_add_form_overlay.templ`: describes schema-driven UI and URL segment encoding, does not mention `ze:display-key`), `docs/architecture/api/update-syntax.md` (API `update text` syntax; bare `update` config example stays valid), `docs/architecture/api/process-protocol.md` (plugin IPC protocol; mentions `tree.go` for config maps only), `docs/architecture/bgp/filter-path-asn.md` (AS-path filter config in `ze-bgp-conf.yang`), `docs/architecture/config/change-file-structural-ops.md` (structural change-file ops; agrees with quoted key codec), `docs/architecture/config/environment-block.md` and `docs/architecture/config/environment.md` (env block and vars), `docs/architecture/core-design.md` (architecture overview), `docs/architecture/hub-architecture.md` (hub startup and module loading), `docs/architecture/rib-transition.md` (RIB design), `docs/architecture/aaa-tacacs.md` and `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` (mention `schema.go` for unrelated containers/leaves), `docs/architecture/storage-backends.md` (mentions `editor.go` for storage backend locking), `docs/config-migration.md` (ExaBGP migration; mentions `tree.go`), `docs/config-reference.md` (event types), `docs/features/bgp-protocol.md`, `docs/features/configuration.md`, `docs/features/plugins.md`, `docs/features/srv6.md`, `docs/guide/add-path.md`, `docs/guide/bfd.md`, `docs/guide/bgp-peering.md`, `docs/guide/bgp-policy.md`, `docs/guide/config-deactivate.md`, `docs/guide/config-editor.md`, `docs/guide/debugging-tools.md` (mentions `parser.go` for config debug tools), `docs/guide/docker.md`, `docs/guide/flowspec-route-reflector.md`, `docs/guide/irr-filtering.md`, `docs/guide/looking-glass-howto.md`, `docs/guide/plugins.md`, `docs/guide/policy-routing.md`, `docs/guide/redistribution.md`, `docs/guide/route-policy.md`, `docs/guide/route-reflection.md`, `docs/guide/status.md`, `docs/guide/ubuntu-build-install.md`, `docs/guide/web-interface.md`, `docs/contributing/documentation-testing.md`, and `docs/plugin-development/schema.md` (each mentions `ze-bgp-conf.yang`, `tree.go`, `parser_list.go`, or `completer.go` for unrelated features or completion mechanics that keep their shape) |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/quickstart.md` and `docs/guide/healthcheck.md` show bare `update { }` blocks, which stay valid under AC-2; `docs/guide/configuration.md` adds the named `update <name> {` example, and `docs/guide/as112.md` names the two update blocks its prose distinguishes in words |

## Design presentation

### What changes

An operator names a BGP `update` block in one place only: as its list key (`update <name> { ... }`). The redundant `leaf name` and the `ze:display-key` YANG extension are deleted. Bare `update { ... }` blocks stay legal and repeatable everywhere (`bgp`, `group`, `peer`), and the literal name `default` becomes an ordinary, unique operator name that survives every round trip. Internally, anonymous keyless entries use a collision-free sentinel key (`#anonymous`, `#anonymous#1`, ...) and every surface — plain/annotated/blame serializers, CLI tree diff, CLI editor and completion, set-format and change-file replay, and the web finder and add form — reads one shared helper (`config.ListEntryName` / `config.IsAnonymousEntryKey`) instead of guessing from `"default"`.

### Before and after

1. **Formatting two bare update blocks and a block named `default`:**
   - Before: `ze config fmt` writes the second bare block as `update "default#1" {`, and collapses `update default {` with bare `update {` (dropping the `default` name and failing to refuse two explicit `update default {` blocks).
   - After: `ze config fmt`, `ze config show`, annotated, and blame views all write `update default {` for the named block and bare `update {` for every anonymous block, and `ze config validate` refuses two explicit `update default {` blocks with `duplicate list key for update: default`.
2. **Retired `name` leaf syntax:**
   - Before: `update { name drop-ssh-scan; attribute { ... } nlri { ... } }` loads silently while leaving the entry key at `default`.
   - After: `ze config validate` refuses it with `unknown field in update: name`.
3. **Web finder and add form on `bgp/peer/<p>/update/`:**
   - Before: the finder hides `update drop-ssh-scan` behind its NLRI family summary; the add form posts `field:name` into the retired leaf, and leaving it empty creates an entry keyed `"1"` that commits as `update 1 {`.
   - After: the finder lists `drop-ssh-scan` and `default` by name under `NamedItems` and lists bare blocks by content summary (or `#1`, `#2`) under `UnnamedItems` with distinct URLs; the add form asks for an optional `name` posting the entry key, and leaving it empty creates an anonymous entry that commits as bare `update {`.
4. **CLI tab completion (`edit bgp peer p1 update <tab>`):**
   - Before: a block explicitly named `default` is hidden behind `#N` because `isDefaultKey` treats `"default"` as anonymous.
   - After: completion offers `drop-ssh-scan` and `default` by name and `#N` only for genuinely anonymous blocks.
5. **`ze config dump` of a peer that inherits update blocks from its group:**
   - Before: the group's bare block and the peer's bare block (both stored as `default`) show as one merged block, and so do a group's `update default { }` and the peer's bare block, while the daemon announces each block's routes separately.
   - After: the peer shows every block it announces, under `#anonymous`, `#anonymous#1`, `default`, and so on; nothing is merged.
6. **`ze doctor` AS112 watchdog finding on a bare block:**
   - Before: `bgp/peer/peer1/update/default: ...`, fix `set bgp peer peer1 update default watchdog withdraw true`.
   - After: `bgp/peer/peer1/update: ...`, fix `set bgp peer peer1 update "#anonymous" watchdog withdraw true`, which reaches that stored block.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Add `key "name"` to `list update` in YANG in this spec | RFC 7950 Section 7.8.2 requires the `key` statement on a configuration list and requires every key leaf to have a value when an entry is created, so a keyed `list update` cannot hold a bare `update { }` block, and removing bare blocks is a grammar change that converts every config, `.ci` and interop scenario the repository carries. That work is owned by `plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md` (its AC-8), which depends on this spec; see the Key Design Decisions row on keeping `list update` keyless |
| Keep `leaf name` and reconcile it with the entry key at parse time | Violates `ai/rules/principles.md` (two declarations of one fact) and `ai/rules/no-layering.md` (retaining retired syntax beside its replacement); Thomas ruled on 2026-09-13 to retire `leaf name` |
| Track anonymity solely via an out-of-band `Tree.anonymous` boolean while still storing bare entries under `"default"` / `"default#1"` | Collides with an explicitly named `update default { }` in `t.lists["update"]`, `MetaTree`, `ToMap`, set-format replay, and web URLs |
| Use `#1`, `#2` as the internal map keys for anonymous entries | Collides with CLI positional `#N` resolution (`resolveListKey` indexes 1-based across all entries including named ones) |
| Keep a per-list opt-in extension in `allowsDuplicateParsedListEntries` after deleting `ze:display-key` | Introduces a central enumeration (`ai/rules/principles.md`); `node.KeyName == "" && IsAnonymousListKey(node, key)` is generic to keyless lists and `list update` is the only keyless config list |

### Documents departed from

1. `docs/architecture/config/syntax.md` — section `Custom YANG Extensions` (its `ze:display-key` row at line 2713 on 2026-12-08), statement `"Display label for keyless list entries in web UI"` (row for `ze:display-key`), and section `Update Block (Ze-Native Routes)` (line 2227 on 2026-12-08). After this work, the `ze:display-key` row is removed from `Custom YANG Extensions`, and `Update Block (Ze-Native Routes)` documents the optional `update <name> { ... }` spelling, uniqueness per container (including `default`), and display-only semantics, implementing Thomas's 2026-09-13 ruling.
2. `docs/architecture/config/yang-config-design.md` — section `Extensions: \`ze-extensions.yang\`` (its `ze:display-key` row at line 122 on 2026-12-08), statement `"Names the leaf the web interface shows for a keyless list entry"` (row for `ze:display-key`). After this work, the `ze:display-key` row is deleted from the extension inventory so the table stays complete and exact against `ze-extensions.yang`.
3. `docs/architecture/config/syntax.md` — `## Design decisions`, the row of 2026-12-05 ("A deactivated list entry never shares its key with another entry of the same list"), which lists "a keyless list with a display key" among the lists that hold several entries under one key by design. This spec deletes the display key, so the words no longer select any list. The design keeps the rule's purpose and states its member as "the anonymous entries of a keyless list". Approving this departure asks Thomas to let that row read so.
   - Before (HEAD once `spec-editor-refusal-names-the-active-entry.md` has landed, per Depends): `update { }` and `inactive: update { }` in one peer load, because the `update` list has a display key; `update edge { }` beside `inactive: update edge { }` is refused, because `allowsDuplicateParsedListEntries` admits a repeat of the `KeyDefault` key only; two `update default { }` load, because the literal name is that same key.
   - After: `update { }` and `inactive: update { }` in one peer still load, because both are anonymous entries of a keyless list; `update edge { }` beside `inactive: update edge { }` is still refused, and so are `update default { }` beside `inactive: update default { }`, and two `update default { }`, which load today.

### Choices for Thomas

none

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- prove the entry points before changing behavior
   - Tests: `TestUpdateBlockNameIsTheEntryKey`, `TestBuildListColumnShowsUpdateBlockName`, `test/parse/update-block-name.ci`
   - Subsystems: the tests above only, in `internal/component/config/`, `internal/component/web/` and `test/parse/`
   - Verify: the existing named parse succeeds while mixed named-`default`/anonymous round trip, web finder label, and `.ci` formatting assertions fail red before implementation.
2. **Phase: collision-free anonymous identity and shared readers** -- introduce `KeyAnonymous` and route parser, tree, serializers, set/change-file codec, and CLI through one helper
   - Tests: `TestUpdateBlockNameIsTheEntryKey`, `TestKeylessListRefusesRepeatedName`, `TestKeylessListRefusesSpoofedAnonymousKey`, `TestSerializeOmitsGeneratedListKey`, `TestSerializeWritesOperatorName`, `TestConfigTextRoundTrip`, `TestCompleterDistinguishesDefaultFromAnonymous`, `test/editor/completion/bgp-peer-update-name.et`
   - Subsystems: `internal/component/config/` (identity API, parser, list-address codec, set-line refusal, set-form record reader, printers) and `internal/component/cli/` (editor lookups, completion)
   - Verify: plain, annotated, blame, CLI tree diff, and set/change-file paths preserve `default`, ordinary names, and multiple distinct anonymous blocks; spoofed `#anonymous` is refused on every operator entry point.
3. **Phase: delete the retired spelling** -- remove `leaf name`, `ze:display-key`, `hasDisplayKeyExtension`, and `ListNode.DisplayKey`, and attach the identifier pattern to YANG keyless `KeyLeaf`
   - Tests: `TestUpdateBlockRejectsRetiredNameLeaf`, `TestKeylessListAllowsSeveralAnonymousEntries`, `TestUpdateBlockNameDoesNotReachRoutes`, `TestNoDisplayKeyExtensionRemains`, `test/parse/update-block-name-retired-leaf.ci`
   - Subsystems: `internal/component/bgp/yang/` (`list update`), `internal/component/config/yang/coreyang/` (the extension), `internal/component/config/` (schema build, `ListNode`, key validation, the duplicate-entry condition, the set-form record reader)
   - Verify: the duplicate-anonymous condition in `allowsDuplicateParsedListEntries` updates in the same edit as deleting `DisplayKey` (R-1), and existing parse tests (`test/parse/simple-v4.ci`, `test/parse/simple-v6.ci`) stay green.
4. **Phase: web finder and add form read the one fact** -- update finder labels, optional add-form name input, templ codegen, and golden fixture
   - Tests: `TestBuildListColumnShowsUpdateBlockName`, `TestConfigAddKeylessEntryTakesOptionalName`, `test/web/update-block-name.wb`
   - Subsystems: `internal/component/web/` (finder column, add handler, add-form view data and `.templ`, its generated output and golden fixture)
   - Verify: named entries (including `default`) show their name in `NamedItems`, anonymous entries show content summary (or `#<pos>`) in `UnnamedItems` with distinct URLs, and adding with an empty name commits as bare `update {`.
4b. **Phase: the readers outside the config package** -- the resolver, the AS112 doctor, the CLI read-back, and the watchdog proof
   - Tests: `TestResolvedPeerKeepsEveryUpdateBlock`, `TestCheckAS112WatchdogWithdraw_RepeatedUpdateBlock` (updated, after its `ze-test-judge` verdict), `TestValidatedSpanFindsAnonymousUpdateBlock`, `TestSetFormRecordLineReplaysAnonymousRepeat`, `TestWatchdogPoolsIgnoreUpdateBlockName`, and the dump step of `test/parse/update-block-name.ci`
   - Subsystems: `internal/component/bgp/config/` (`mergeListEntries`), `internal/component/doctor/` (`configPlace.entry`), `internal/component/cli/` (the read-back walk); the watchdog and the ExaBGP migration change no code
   - Verify: the dump shows every update block the peer announces, each doctor fix line sets `withdraw` on the block its message names, and every census row of "Added 2026-12-08" has its test green.
5. **Phase: documentation and published fixtures** -- update the architecture/guide pages and regenerate published site fixtures
   - Tests: scoped unit tests for `internal/component/config`, `internal/component/bgp/config`, `internal/component/cli`, `internal/component/web`, `internal/le/site`; functional tests `parse`, `web`, `editor`; `./le doc check all`; `./le doc check templ-output`; `./le spec citation anchors`
   - Subsystems: `internal/le/site/testdata/` (the two published fixtures), and the pages the Documentation Update Checklist names (rows 2, 6, 12 and 17)
   - Verify: `./le doc check all` and `./le spec citation anchors` are clean, and regenerated fixtures carry no trace of the retired `name` leaf.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-12 has an implementation at file:line, and AC-9 is verified by a tree-wide grep over `internal/` and `docs/` |
| Feature completeness | The name survives hierarchical config text, set/change files, CLI editor, CLI diff, CLI completion, web finder, web add form, and commit, with no surface reading a deleted field |
| Correctness | Anonymous identity (`#anonymous`, `#anonymous#1`, ...) survives parse, `Tree.Clone`, the AC-16 merge of two `bgp { }` blocks (owned by `spec-config-yang-accepted-input-correctness.md`), the BGP resolver (AC-11), set/change-file replay, and web URL transport without colliding with literal `default` or CLI `#1`/`#2` positional selectors |
| Naming | Shared helpers in `internal/component/config` name what they answer (`ListEntryName`, `IsAnonymousEntryKey`, `AnonymousListKey`, `NextAnonymousListKey`), and no caller re-implements `KeyDefault` guesses |
| Data flow | Nothing reads the update entry key to decide routing behavior; `extractRoutesFromUpdateBlock` is unchanged |
| Operator errors and doctor codes | Invalid operator-supplied names produce `ValidateListKey`'s standard `opererr` pattern refusal with its fix line; duplicate names produce `duplicate list key for update: <name>` with line number |
| Rule: `ai/rules/no-layering.md` | `leaf name` and `ze:display-key` are deleted, not deprecated, and no fallback reads a `name` leaf |
| Rule: `ai/rules/principles.md` | One shared operation answers the operator-visible name; no `update`-specific hardcoding exists in `config`, `cli`, or `web` |
| Rule: `ai/rules/documentation.md` | All four doc pages and both published fixtures update in phase 5 of this work, not in a follow-up |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| No `ze:display-key` in product code or docs | `grep -rn "display-key" --include="*.yang" --include="*.go" --include="*.md" internal/ docs/` returns nothing |
| No `DisplayKey` field or symbol | `grep -rn "DisplayKey" --include="*.go" internal/` returns nothing |
| One shared entry-name API | Every serializer, CLI, and web reader calls `config.ListEntryName`, `config.IsAnonymousEntryKey`, or `config.AnonymousListKey` |
| Mixed named-`default` and bare round trip | Scoped unit tests in `internal/component/config`, `internal/component/cli`, `internal/component/web`, `internal/component/bgp/config`, `internal/le/site` pass |
| Four functional tests pass | `./le test functional parse`, `./le test functional web`, and `./le test functional editor` pass on the new tests |
| Generated templ and docs clean | `./le doc check templ-output` and `./le doc check all` pass |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Operator-supplied update block names from config files, CLI `set`, and web add form POSTs are validated by `ValidateListKey` against `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*`, rejecting `#anonymous`, braces, quotes, whitespace, and newlines so no input can inject config syntax or spoof an anonymous sentinel |
| Output escaping | Serializers continue calling `QuoteIfNeeded` on emitted keys; templ escapes web finder labels automatically |
| Resource exhaustion | An unbounded number of anonymous entries is already possible; `NextAnonymousListKey` scans only existing entries in the single list |
| Error leakage | Duplicate-name and invalid-name refusals name only the operator's input and line number |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| A config in the corpus stops loading | R-1: inspect `allowsDuplicateParsedListEntries` before anything else |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- `config.KeyAnonymous = "#anonymous"` solves both collision problems at once: `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*` forbids `#` (so no valid operator name can collide with it), and `resolveListKey` parses only `#<positive-int>` (so CLI `#1`/`#2` positional indexing never collides with it).
- `config.ListEntryKeys` already preserves insertion order in HEAD across all serializers, and `cli/diff_tree.go` already delegates list-entry formatting to `config.WriteListEntry`. Retiring both old work items keeps the change set minimal and avoids duplicating existing mechanisms.
- YANG cannot declare an optional key because `key` makes its leaf mandatory. Keeping `list update` keyless (`KeyName == ""`) while populating `ListNode.KeyLeaf` with the optional-name pattern in `yangToList` enforces native key validation without breaking bare `update { }` blocks or Go-constructed `List(TypeString, ...)` unit test schemas.
- Preserving `IsAnonymousKey` verbatim in `ListKeyTokens` (which keeps every byte of the key it is given) prevents multiple anonymous blocks from collapsing in set-format serialization, per-user change files, CLI auto-select, and web finder URLs.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Represent anonymous keyless-list entries with `config.KeyAnonymous = "#anonymous"` (disambiguated as `#anonymous`, `#anonymous#1`, ...) while leaving `KeyDefault` for legacy keyed-list anonymous entries | Out-of-band `Tree.anonymous` flag over `"default"`; `#1`/`#2` keys | Avoids map-key collisions with literal `update default { }` across `Tree`, `MetaTree`, `ToMap`, change files, and web URLs, avoids colliding with CLI positional `#N` indexing, and avoids disturbing keyed-list callers of `KeyDefault` |
| Keep `list update` keyless in YANG (`KeyName == ""`) and attach the `[a-zA-Z0-9_][a-zA-Z0-9_.\-]*` pattern to `ListNode.KeyLeaf` in `yangToList` for every YANG keyless list | Add `key "name"` in YANG; put `pattern` directly on `list` (invalid YANG RFC 7950); hardcode `"update"` in `ValidateListKey` | Keeps bare `update { }` legal, enforces the retired leaf's exact identifier grammar via existing `ValidateListKey`, and keeps Go-built `List(TypeString, ...)` test schemas (`KeyLeaf == nil`) working. It is NOT valid RFC 7950 YANG, and this row said it was until 2026-12-08: RFC 7950 Section 7.8.2 says the `key` statement "MUST be present if the list represents configuration", so a keyless `list update` is the recorded gap `RFC7950-7.8.2-1` (`standards/rfc/short/rfc7950.md`, `{gap}`), homed in `plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md`, whose AC-8 gives `list update` a key and converts every config the repository carries, and which depends on this spec. The gap predates this spec, which neither widens nor closes it: the reason it waits is that a key leaf must have a value on every entry (Section 7.8.2), so closing it retires the bare block, a grammar change with its own conversion, and a missing RFC feature may wait until after the first release (`ai/META-DECISIONS.md`, "Release timing"). How this spec's keyless machinery behaves once that key lands: `list update` then has `KeyName != ""`, so the condition `node.KeyName == ""` that gives a keyless list the identifier `KeyLeaf` (`yangToList`), lets its anonymous entries repeat (`allowsDuplicateParsedListEntries`), accumulates its entries in the resolver (AC-11) and makes `AnonymousListKey` answer `#anonymous` matches no list in the tree, and `list update` takes the ordinary keyed-list path: its key leaf's own pattern judges a name, a repeated name is refused, and an entry with no name cannot be written. That spec then deletes the keyless-only branches with no list left to serve (`ai/rules/no-layering.md`); nothing in this design is reused by the keyed path, and nothing in it blocks that change |
| `update <name> { }` is the one spelling; `leaf name` and `ze:display-key` are deleted (owner ruling, 2026-09-13) | Keep `leaf name` and reconcile at load | Eliminates dual declarations (`ai/rules/principles.md`) and layering (`ai/rules/no-layering.md`); zero configs in the tree use `update { name ...; }` |
| Unique names refused at load, including literal `default` (owner ruling, 2026-09-13) | Exempt `default` or allow repeated names | Separating `KeyAnonymous` from `"default"` enforces uniform uniqueness on every operator-supplied name while keeping bare anonymous blocks repeatable |
| One shared identity API (`ListEntryName`, `IsAnonymousEntryKey`, `AnonymousListKey`, `NextAnonymousListKey`) in `internal/component/config` | Per-caller `KeyDefault` / `StripListKeySuffix` checks | Single declaration of anonymity and display identity across all serializers, CLI, and web |
| Preserve `IsAnonymousKey` verbatim in `ListKeyTokens` and admit it via `ListAddress.Anonymous` during set/change-file replay while refusing it via `ValidateListKey` on operator inputs | Strip `#N` on all keys; allow `#anonymous` through `ValidateListKey` | Keeps multiple anonymous entries distinct across change files and web URLs while blocking operators from spoofing internal sentinel keys |

## Known Limitations
- `ze:display-key` is deleted rather than repurposed. A future keyless list that wants a content-derived label for anonymous entries still has `keylessEntrySummary`, which keeps its child-list-key and first-leaf fallbacks.
- `rename` and `copy` on entries of a keyless list remain refused (`ResolveListEntryTarget`), matching `docs/architecture/config/syntax.md`.

## RFC Documentation (Scope: protocol)

Not applicable. Scope is `config`, no protocol behavior is implemented or
changed, and AC-8 asserts that a block's name reaches no BGP message.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-12 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/session/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-update-block-name-is-the-list-key.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
