# Spec: config yang accepted input correctness

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Deferring full YANG coverage does not permit silently wrong accepted configuration; separate shipped reference/action correctness from full YANG expansion. |
| Scope | config |
| Depends | `plan/release/fixes/spec-validation-walks-every-schema-section.md` (AC-17 reaches every top-level section only once that spec lands; until then a state node under `bgp` is not seen by the walk). `plan/release/fixes/spec-editor-refusal-names-the-active-entry.md`, for AC-16 only: its deletion of the clause on deactivation from `addParsedListEntry` and `addParsedInlineListEntry` (its AC-1 and AC-2) and its refusal of a deactivated flex named block (AC-11) land before AC-16 or with it, and its AC-12 and the two-block case of its AC-13, which word the merge refusal of a pair with a deactivated entry (AC-13 where the incoming entry repeats several held entries), land with AC-16, in the same commit: never before it, because the merge refusal they word does not exist yet, and never after it. In that order one block has already stopped admitting the pair when the merge starts asking one block's question, and the merge never refuses a pair with a deactivated entry in AC-16's own words |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Ze accepts three kinds of configuration text and then does something other
than what the text says, with no message. This spec makes each one a refusal
that names the text and the fix. It also finishes the review of the landed
grouped-action fix, and records which of its earlier obligations landed.

The criteria keep their numbers, because other specs and the journal cite
them. Four are met at HEAD and stay in the table as a record: AC-8, AC-13,
AC-14, and the third case of AC-16.

**Open work, by producer.**

1. **A word after a presence container (AC-15).** `(*Parser).parseContainer`
   (`internal/component/config/parser.go`) gives every presence container a
   value mode: a word or a string after the container's name is stored as
   the container's value, whatever the word is. `graceful-restart disable`
   stores `disable`. The consumer expects a block, finds a string, and the
   feature is off. `graceful-restart enable` and a typing error do the same.
   The set form refuses the same word (`unknown field: disable`), so a
   config that boots cannot be committed again from the editor. 964 `.ci`
   bodies under `test/` write `graceful-restart disable`.
2. **A list entry written in two blocks of one container (AC-16).**
   `Tree.mergeFrom` (`internal/component/config/tree.go`, its list branch)
   stores the later block's entry in place of the earlier one under a key
   both blocks use, in every list that is not a sequence, and no message
   says so. Read, not run, and confirmed by the design judge of
   `plan/release/fixes/spec-editor-refusal-names-the-active-entry.md`:
   - `bgp { group g { peer a { } } }` then `bgp { group g { peer b { } } }`:
     the second `group g` replaces the first, and peer a is gone.
   - `bgp { group g { inactive: peer a { } } }` then
     `bgp { group g { peer a { } } }`: the deactivated peer is gone.
   - Under the ExaBGP migration schema, two active inline routes for one
     prefix that differ only in `path-information`, written in two
     `static { }` blocks. At HEAD the merge keeps both
     (`allowsDuplicateInlineListEntry`, since commit 7327b0564c), so this
     case is met and owes only its test.
   - `static { inactive: route 10.0.0.0/8 next-hop 192.0.2.1
     path-information 1; }`, then the same route with `path-information 2`,
     then the same route with `path-information 1`, in three blocks. The
     merge compares the third route only with the entry stored under the
     prefix, replaces the deactivated route, and the file loads although
     its text writes a deactivated entry and an active one under one key.
     This case is a pair with a deactivated entry, so its refusal and its
     words are `spec-editor-refusal-names-the-active-entry`'s AC-12, reached
     through the merge question AC-16 adds (below).

   Thomas ruled, in the words that approved the editor-refusal design
   (voice-transcribed), that this loss is "fixed separately": that spec
   keeps its own rule, and this one takes the loss.

   **Decided 2026-12-08, by the main session, from how the design fits: a
   list entry written again, under a key it holds, in a second block of one
   container is refused, as one block refuses it.** One block refuses it at
   the producer: `(*Parser).addParsedListEntry`
   (`internal/component/config/parser_list.go`) compares the new entry with
   every entry written under its key and answers "duplicate list key for
   <list>: <key>" on the new entry's line, unless
   `allowsDuplicateParsedListEntries` admits the repeat or either entry is
   deactivated. An inline list's entries take the same refusal in
   `(*Parser).addParsedInlineListEntry`
   (`internal/component/config/parser_freeform.go`), which admits a repeat
   `allowsDuplicateInlineListEntry` tells apart (both read 2026-12-08). The
   clause on deactivation sits in those two callers, not in the two
   admission functions, and `spec-editor-refusal-names-the-active-entry`
   deletes it (its AC-1 and AC-2). The named blocks of a flex container
   take no check in one block: `(*Parser).parseFlexValue`
   (`internal/component/config/parser_freeform.go`) stores every named block
   with `AddListEntry`, so two active blocks of one name are both kept. The
   reasons:
   - `docs/architecture/config/syntax.md`, "Leaf-List (single or multiple
     values)", says a container written as two blocks merges into one, its
     leaf-lists keeping the members of both "as repeated statements in one
     block do". The list branch of the same merge is the one place that
     does something else, so the same text loads or not by where a brace
     sits.
   - RFC 7950 Section 7.8.2: the key values "uniquely identify a list
     entry". A file that writes two entries under one key in two blocks
     says two things about one entry, and keeping either one silently
     drops the other.

   AC-16 decides two active entries. Two behaviours stay as they are
   today, because the block parser keeps them too: an inline list keeps
   two active entries written in two blocks when they differ in
   `path-information` or in their route distinguisher
   (`allowsDuplicateInlineListEntry`), and a list declared a sequence
   with `ze:ordered` keeps every entry (`keepsRepeatedEntries`). One
   inline case changes. The merge at HEAD compares an incoming inline
   entry only with the entry stored under the key (`mergeFrom` asks
   `allowsDuplicateInlineListEntry` of `t.lists[k][key]` alone), so three
   active routes under one prefix with `path-information` 1, 2 and 2, in
   three blocks, load with three routes: the third differs from the
   first, stored under the prefix. Two blocks show it as well, the first
   holding the routes of 1 and 2 and the second the route of 2: what
   changes follows from the key holding more than one entry. One block refuses the same three
   routes, the third against the second (`addParsedInlineListEntry`
   compares it with every route written under the prefix, read
   2026-12-08), and AC-16 makes the merge do the same. That departs from
   the page's inline-exception sentence, and it is decided with the rule
   above, for the same reason: two blocks behave as one block. A keyless list whose block parser admits
   several anonymous entries (`update`; today the parser knows it by its
   display key, which `spec-update-block-name-is-the-list-key` replaces
   with the keyless-and-anonymous test, and the merge asks the same
   function, so it follows), a list
   whose only child is `content`, and two active named blocks of one name
   in a flex container that is no sequence, which one block keeps, are
   kept across two blocks for the same reason; today the merge replaces
   them, which is the loss this spec removes.

   A pair of which either entry is deactivated, in one block or across
   two, is decided by the 2026-12-05 row of the syntax page and owned by
   `spec-editor-refusal-names-the-active-entry`, not by AC-16: which such
   pairs are refused (its AC-1, AC-2, AC-11 and AC-12), and the words and
   fix of the refusal, which name the deactivated entry and offer AC-1's
   fix (delete the deactivated entry, or write one of the two under
   another key), never "write it once in one block", where AC-1 refuses the
   two again; when the incoming entry repeats several held entries, its
   AC-13 gives the fix that names the incoming entry alone, as AC-16 does
   for several active entries. The merge reaches that refusal through
   AC-16's question, because the merge code never reads deactivation (the
   flex admission function it asks does, once that spec's AC-11 lands) and
   editor-refusal has deleted the clause that made one block admit the
   pair; the landing order is in `Depends`. This spec owns the rule for active entries: that
   spec's AC-12 and AC-13 and
   `plan/release/fixes/spec-update-block-name-is-the-list-key.md`'s R-4 cite
   AC-16 and keep no merge rule of their own. The sentence of the syntax
   page that says "any other list keeps the second block's entry under a key
   both use" describes the loss, and the sentence after it, the inline
   exception, describes a comparison with the entry stored under the key
   alone; both are corrected in this spec's implementation (Documentation
   Update Checklist), which departs from that section text and from no
   decision row.
3. **Data written under a state node (AC-17, added 2026-12-07).**
   `(*schemaBuilder).yangToNodeOfAnyOS`
   (`internal/component/config/yang_schema.go`) builds a schema node for
   every node of a `-conf` module and never asks whether the node is
   `config false`. RFC 7950 Section 7.21.1 says: "Data nodes representing
   state data are not part of configuration datastores." The two
   `config false` listener anchors of the AS112 `-conf` module
   (`ipv4-anycast-listener`, `ipv6-anycast-listener`) are therefore lists an
   operator can write, in a file and in the editor, and the editor offers
   them. Read, not run. This is the producing boundary the 2026-11-12
   journal row names. The CoS and shaper request roots left it because
   their declarations moved (AC-13); the boundary itself did not change.
4. **The review and the two goyang rows (AC-10, AC-11, AC-12).** Review
   round 10 over commit a639bb22e9 (each use of a grouped action owns its
   input and output) has not run. Of the two goyang journal rows of
   2026-10-21, the uses-augment row is fixed (the `goyang-uses-augment`
   vendor patch), and the action row is open: an augment of the `input` of
   an action that declares neither `input` nor `output` is refused
   "not found".

**Landed, kept as a record.**

| Criterion | What landed | Evidence at HEAD |
|-----------|-------------|------------------|
| AC-8 | `default-class` is a leafref to `../class/name` | `internal/component/traffic/yang/ze-traffic-control-conf.yang`; the functional test `yang-leafref-default-class` under `test/parse` asserts the refusal names the leaf, the absent name and the classes that exist, and that a present class validates (commits bccd1e7cf5, 65a25421f0) |
| AC-13 | The CoS and shaper request roots left the `-conf` modules | Commits 6db3da0fdf and 8f4e7bc2ef. `TestCoSSessionCommandStaysOutsideConfiguration` and `TestShaperRateCommandStaysOutsideConfiguration`, in the `yang` package of each plugin, assert the schema holds no `request` root, the profile configuration stays, and the hidden transaction command stays declared once. The body of 6db3da0fdf records both web navigation goldens passing unchanged |
| AC-14 | A literal `#N` key ending is key data in every writer | See Provenance and retained evidence |

Full YANG coverage, new YANG forms and whole-RFC enrollment are not in this
spec. They stay with
`plan/post-release/features/spec-config-yang-reference-types.md`.

## Required Reading

- [ ] `ai/doors/config-yang.md` - the config and YANG boundaries
  → Constraint: `schemaFromResolved` takes the top-level nodes of every module whose name ends in `-conf`; a node of such a module is in the config schema whatever its `config` statement says.
  → Constraint: `ze config validate`, the load and the editor commit judge a tree through `config.ValidateCustomSections`, and the walk reaches only `validatedSections` until `spec-validation-walks-every-schema-section` lands.
  → Constraint: config text changes through a parsed tree or `set` lines only, so the fixture conversion of AC-15 is judged by the parser, never by a text match alone.
- [ ] `ai/doors/commands-cli.md` - the editor
  → Constraint: "One surface fixed, the other not" is a recorded trap: the file form and the set form must refuse the same text with the same words.
- [ ] `docs/architecture/config/syntax.md`, "Entries written under one key" and `## Design decisions`, row of 2026-12-05
  → Decision: a list holds one entry per key; the parser refuses a second entry as a duplicate list key and admits it in five named cases. A deactivated entry never shares its key with another entry.
  → Constraint: the page says a container written in two blocks keeps the second block's entry under a key both use, and that an inline list keeps both when the second block's entry differs from the entry the first block stores under the key. AC-16 changes both sentences: the merge refuses, and it compares an inline entry with every entry written under the key.
  → Constraint: "Leaf-List (single or multiple values)" says two blocks of one container merge "as repeated statements in one block do". AC-16 makes the list branch of the merge follow that sentence, so the refusal and the admitted repeats across two blocks are exactly the block parser's.
- [ ] `plan/release/fixes/spec-editor-refusal-names-the-active-entry.md`
  → Constraint: its AC-1 and AC-2 delete the clause on deactivation from `addParsedListEntry` and `addParsedInlineListEntry`, its AC-11 refuses a deactivated flex named block beside one of the same name, and its AC-12 words the merge refusal of a pair with a deactivated entry: it names the deactivated entry and gives AC-1's fix (delete the deactivated entry, or write one of the two under another key). Its AC-13 names every held entry in written order and, when there are several, gives the fix that names the incoming entry alone; AC-16 gives that same fix for several active entries. AC-16 takes those words and those fixes for a pair with a deactivated entry, and lands with AC-12 and AC-13's two-block case after the clause deletion or with it (`Depends`).
  → Constraint: its planned `TestMergeRefusesDeactivatedTwinAcrossBlocks` asserts nothing about two active entries (its test plan, 2026-12-08), so no test of that spec pins a merge behaviour AC-16 owns.
- [ ] `standards/rfc/short/rfc7950.md`, and the full text at Sections 7.5.1, 7.15, 7.17 and 7.21.1
  → Constraint: a presence container's meaning is its existence; a container holds child nodes and no value. State data is not part of a configuration datastore.
- [ ] `ai/rules/user-facing-errors.md`
  → Constraint: each refusal names the text, why it is refused, and the line that fixes it.

## Current Behavior

**Source files read:**
- [ ] `internal/component/config/parser.go` - `parseContainer`: for a presence container, a semicolon stores `true`; a word or a string stores that word as the container's value with no check; a parenthesis stores the joined content. A non-presence container given a word that is not a child is refused by `containerGivenValue`, which names the container's fields.
- [ ] `internal/component/config/tree.go` - `MergeContainer` and `mergeFrom`: leaves of the later block replace, leaf-lists accumulate, containers recurse. In the list branch a sequence (`keepsRepeatedEntries`, which answers a list, a flex node or an inline list by its `Ordered` flag alone) keeps every entry; when the storage key the later block uses is held under another written key (one entry is a repeat under a generated key, the other was written with that spelling, `hop "x#1"` beside a second `hop x`), both are kept as two entries; an inline list keeps both entries when `allowsDuplicateInlineListEntry` tells them apart, comparing only the entry stored under the storage key; any other entry under a held key replaces the stored one, a flex container's named block and an anonymous `update { }` entry or a `content` list's entry included. With no schema the answer is replace. No branch reads deactivation.
- [ ] `internal/component/config/parser_list.go` - `addParsedListEntry` refuses a second entry written under a held key as "duplicate list key for <list>: <key>", on the new entry's line only, comparing with every entry written under that key, unless `allowsDuplicateParsedListEntries` admits it (a `ze:ordered` list, the anonymous entries of a keyless list with a display key, a list whose only child is `content`) or either entry is deactivated.
- [ ] `internal/component/config/line_error.go` - `LineError`, built by `lineErrorf` and `newLineError`, ties a parse refusal to one line and owns the "line N: " prefix. The tree records no source line for an entry, so today nothing can name the line of the earlier of two entries.
- [ ] `internal/component/config/parser_freeform.go` - `addParsedInlineListEntry` refuses a second inline entry under a held key as "duplicate list key for <list>: <key>", comparing with every entry written under the key, unless `allowsDuplicateInlineListEntry` admits it (a `ze:ordered` inline list, or two entries that both carry `path-information`, or both a route distinguisher, and differ in it) or either entry is deactivated. `parseFlexValue` stores a flex container's named block (`vpls site5 { }`) with `AddListEntry` and asks nothing, so two named blocks of one name in one block are both kept, active or not; a nameless block of a flex container that is no sequence goes through `MergeContainer`.
- [ ] `internal/component/config/yang_schema.go` - `buildResolved` walks `ConfModuleNames`; `yangToNodeOfAnyOS` converts leaves, leaf-lists, lists, containers, rpcs and actions and reads no `config` statement. `hasHiddenExtension` and `hasListenerExtension` set the `Hidden` and `Listener` marks.
- [ ] `internal/component/config/yang/validator.go` - `walkTree` walks each key of a lowered section against the compiled model cursor and recurses into containers and list entries. It never asks whether a node is state.
- [ ] `internal/component/config/validate_sections.go` - `validatedSections` lists the sections the walk reaches; `bgp` is not among them.
- [ ] `internal/component/config/serialize.go` - `serializePresenceContainer` writes a presence container's value after its name unless the value is `true`.
- [ ] `docs/architecture/config/syntax.md` - "Entries written under one key" documents the five admitted repeats and the later-block-wins sentence.

Also found by search, as evidence only: `MergeContainer` has seven call sites: two in the block parser's `parseContainer` (the child written inline and the block), two in the freeform parser (the freeform block, which passes no schema, and the nameless block of a flex container), one in `ApplyRelocations`, and the ExaBGP migration's `overlayNeighbor` and `overlayCapability`. A list is a container's child, never a container, so two entries of one list never reach `mergeFrom` against each other: two blocks of one peer are two entries of `peer`, which AC-16 itself judges, and the only shipped place where two anonymous `update { }` blocks meet in the merge is a container written twice that holds `update` directly, `bgp` (`uses update-block` in `ze-bgp-conf.yang`). The flex container the merge can reach in shipped code is the ExaBGP migration schema's `announce { l2vpn { vpls { ze:syntax "flex"; } } }`, which is no sequence (`internal/exabgp/migration/yang/exabgp.yang`); the top-level `l2vpn { vpls }` of that schema is declared `ze:ordered`. No shipped container written twice holds a `content` list directly: `nlri` sits under `update`, a list. The set parser stores `true` for a presence container named alone and descends into it otherwise. No shipped module declares an `action` statement, and no shipped augment targets an `input` or `output`. Two shipped presence containers declare no child and carry a value their consumer parses: `bgp-prefix-sid` and `bgp-prefix-sid-srv6`.

**Behavior to preserve:**
- A presence container written alone, or as a block, loads as today. `name true` stays the written-out flag.
- A presence container that declares no child keeps its value and parenthesis forms: its consumer reads the value (`bgp-prefix-sid-srv6`).
- Leaves, leaf-lists and containers of a container written twice merge as today, the later leaf winning.
- Every list the page says holds several entries under one key keeps two active entries across blocks: a sequence, a keyless list whose block parser admits several anonymous entries, a list whose only child is `content`, an inline list whose entries differ in `path-information` or in their route distinguisher. Two active named blocks of one name in a flex container are kept across blocks as in one.
- The AS112 listener anchors stay in the schema with their `ze:listener` mark, so `DiscoverListenerServices` still finds them and the port conflict check still fires.
- The hidden CoS and shaper transaction commands stay declared and dispatched.
- Every reference check of the landed reference work (leafref, identityref, instance-identifier) refuses and accepts what it does today.

**Behavior to change:**
- A word after a presence container that declares children is refused, in the file form and the set form, unless the word is `true`.
- An entry of a later block under a key an earlier block holds is refused, unless the list admits the repeat.
- An inline entry of a later block is compared with every entry written under its key, where today it is compared with the entry stored under the key alone. The change shows once the key holds more than one entry: after `static { route 10.0.0.0/8 next-hop 192.0.2.1 path-information 1; route 10.0.0.0/8 next-hop 192.0.2.2 path-information 2; }`, a second block `static { route 10.0.0.0/8 next-hop 192.0.2.3 path-information 2; }` is refused, where today it is kept.
- Data under a `config false` node is refused at validate, load and commit, and the editor and the web editor no longer offer such a node.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Refusal of a value on a container | `internal/component/config/parser_diagnostics.go`, `containerGivenValue` and `containerValueFix`, called from `parseContainer` (`parser.go`) | Refuses a word after a non-presence container and names the fields the container takes | Extends: a presence container that declares children takes the same refusal for a word that is not `true` |
| Presence value mode | `internal/component/config/parser.go`, `parseContainer` | Stores any word after any presence container | Replaces, for a container that declares children: the unchecked store is deleted there. Kept for a container with no child, where the value is the container's whole content |
| The block parser's duplicate question | `internal/component/config/parser_list.go`, `addParsedListEntry` and `allowsDuplicateParsedListEntries`; `allowsDuplicateInlineListEntry` in the freeform parser | Decides, inside one block, whether a second entry under a held key is a duplicate or an admitted repeat; the callers also admit any pair with a deactivated entry, a clause `spec-editor-refusal-names-the-active-entry` deletes | Extends: the merge of two blocks asks the same question of the same functions, its own code never reading deactivation (the flex admission function reads it once editor-refusal AC-11 lands), so one rule decides both once that clause is gone (`Depends`) |
| A flex container's named blocks | `internal/component/config/parser_freeform.go`, `(*Parser).parseFlexValue` | Stores every named block with `AddListEntry`, asking nothing, so two active blocks of one name are both kept | Extends: the merge keeps two active named blocks of one name, as this parser does. A pair with a deactivated block is the editor-refusal spec's (its AC-11 in one block, its AC-12 across two) |
| Later-block-wins for a list entry | `internal/component/config/tree.go`, `mergeFrom`, list branch | Replaces the stored entry | Replaces: the replacement is deleted, not kept beside the refusal |
| The inline list's one-block refusal | `internal/component/config/parser_freeform.go`, `(*Parser).addParsedInlineListEntry` | Refuses a second inline entry under a held key as "duplicate list key", comparing with every entry written under the key, unless `allowsDuplicateInlineListEntry` tells them apart or either is deactivated | Extends: the merge asks the same question of every entry written under the key, where today it compares only the entry stored under the storage key (Task case 4) |
| The line of a parse refusal | `internal/component/config/line_error.go`, `LineError`, `lineErrorf`, `newLineError` | Ties a refusal to the one line that holds it and owns the "line N: " prefix every surface prints | Extends: the merge refusal is a `LineError` on the later entry's line, and its text names the earlier entry's line. The parser, which read both lines, records for the length of one parse the line each list entry opened on; the tree gains no line field, so no printer, lowered map or plugin payload changes |
| The merge's existing refusal | `internal/component/config/tree.go`, `checkMergedRepeatsLocked` | Refuses a merge that would deactivate a repeated member of an ordered leaf-list, and returns the error through `MergeContainer` | Extends: the new refusal travels the same error route, so every caller already carries it |
| Sequence declaration | `ze:ordered`, read by `getOrderedExtension`; `keepsRepeatedEntries` | Declares that a list keeps repeats | Does not change. It is also the way a list of the ExaBGP migration schema is declared to keep both entries, should A-3 prove wrong |
| The hidden mark | `internal/component/config/yang_schema.go`, `hasHiddenExtension`; `ListNode.Hidden` and its siblings | Keeps a node out of completion, the web editor and the annotated views | Extends: the schema build sets the mark on a `config false` node, so no completion or web code changes |
| State knowledge in the compiled model | `(*Node).ReadOnly` of the compiled YANG model | Answers whether a node's effective `config` is false; read today only by the leafref load check | Extends: the validator walk reads it |
| The section walk | `internal/component/config/validate_sections.go`, `ValidateCustomSections`; `internal/component/config/yang/validator.go`, `(*Validator).walkTree` | Carries every validator finding to `ze config validate`, the load and the editor commit | Extends: the state finding is one more finding of the walk |
| The listener anchor | `ze:listener` on a `config false` list, `config.RegisterListenerDefault` | Lets a service that binds a fixed address take part in the port conflict check | Does not change: the node stays in the schema |
| The goyang action patch | The `goyang-entry-dup-rpc` vendor patch; `TestAugmentCreatesInputOfAction` | Gives each use of a grouped action its own input and output, and parents an input created by an augment | Does not change. The action that declares neither section stays with the post-release spec (AC-11) |

## Design documents

Eighty-nine decision rows sit on the pages derived for `internal/component/config`, `internal/component/cli`, `internal/exabgp/migration` and `test/parse`. Four rows say something about this change: the user-message rule of the system door, the 2026-12-05 row on entries that share a key, the start row of `core-design.md`, and the page section AC-16 rewrites. The others decide subjects this change does not reach, and each says in a few words why. The section AC-16 rewrites is documentation, not a decision row: the main session decided the two-block rule on 2026-12-08 from how the design fits (Task, item 2), so the two `departs` rows below, one for each of the section's two sentences on a container written in two blocks, are on that section's text alone.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "**Every message a user sees names the problem, why, and the exact fix**" | agrees | Each of the three refusals names the text, the reason and the line that fixes it (AC-15, AC-16, AC-17). Where AC-16's refusal carries several held entries, its fix names the later entry alone (delete it, write it under a key no entry of the list uses, or give an inline route a `path-information` or a route distinguisher that tells it apart from each held entry), the one edit that ends the refusal in one step; writing all of them in one block would be refused again by one block. |
| `docs/architecture/config/syntax.md` | Entries written under one key | derived for `internal/component/config` | "where any other list keeps the second block's entry under a key both use" | departs | The page describes the loss this spec removes, and contradicts its own "Leaf-List" paragraph, which says two blocks merge "as repeated statements in one block do". After the change two active entries under such a key are refused as one block refuses them. `ze:ordered` sequences keep the entries of both blocks as today, and two active inline entries written in two blocks, one held entry against the incoming one, that differ in `path-information` or in their route distinguisher keep both as today; what changes for an inline entry once the key already holds more than one entry is the next row's. A keyless list's anonymous entries, a `content` list and two active flex named blocks keep both as one block does. A pair with a deactivated entry takes the editor-refusal spec's refusal (its AC-12). The sentence is rewritten in the same work (AC-16). See Documents departed from. |
| `docs/architecture/config/syntax.md` | Entries written under one key | derived for `internal/component/config` | "An inline list is the one exception to that last rule: when the second block's entry differs in `path-information` or in its route distinguisher from the entry the first block stores under the key, the merge keeps both, as the parser does in one block." | departs | The sentence describes the merge at HEAD: `mergeFrom` asks `allowsDuplicateInlineListEntry` of the incoming entry and the one entry stored under the key (`t.lists[k][key]`) alone. AC-16 makes the merge compare the incoming entry with every entry written under the key, as `addParsedInlineListEntry` does in one block. With two blocks, one held entry, nothing changes: two routes that differ in `path-information` or route distinguisher are both kept. With three blocks it does: active routes under one prefix with `path-information` 1, 2 and 2 load today with three routes, because the third differs from the route stored under the prefix (1), and after AC-16 the third is refused against the second, which it is not told apart from (`TestMergeJudgesEveryEntryWrittenUnderTheKey`). The main session decided this departure on 2026-12-08 from how the design fits, with the rule of the row above: a container written as two blocks behaves as one block, and one block already refuses the same three routes, the third against the second, so the sentence's own clause "as the parser does in one block" is what the new rule makes true. The sentence is rewritten in the same work (Documentation Update Checklist). See Documents departed from. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "Repeated members of a leaf-list are values, not entries, and keep their own rule" | agrees | The row forbids a deactivated entry and another entry under one key, and says the lists that hold several entries by design keep doing so. AC-16 decides only pairs of active entries, which the row does not address: every survivor it keeps (two active inline entries that differ in `path-information` or in their route distinguisher, a sequence, a keyless list's anonymous entries, a `content` list, two active flex named blocks) is two active entries, so none is a pair the row forbids. A pair with a deactivated entry, the fourth Task case among them, is `spec-editor-refusal-names-the-active-entry`'s, which implements the row: it deletes the parsers' clause on deactivation and words the merge refusal (its AC-12), and AC-16 lands with AC-12 after that deletion or with it (`Depends`), so the merge refuses what the row forbids by the question one block asks. Where editor-refusal keeps a deactivated route beside one with another route distinguisher, that is its own recorded departure from the row, not this spec's. Leaf-list members are not touched. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "The short form at the edge of the tree is a screen display only" | agrees | No printer changes. A presence container that declares children never printed a value other than the flag, so no printed form is lost. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "A list the printer groups into one multi-entry block" | agrees | Grouped lists and their one-line form are not touched. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "is not shown in the view under that context's path" | agrees | Where a hint is drawn is unchanged; the state finding is reported through the existing hint route. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No leaf-list form or edit command is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | AC-15 and AC-16 refuse a text, in the class the parser's unknown-field and duplicate-key refusals already are; what a start does with a file that does not parse is not changed. AC-17 is one more section finding, and what a start does with a section finding is decided by the existing start path. No service-level refusal is added. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is superseded for the start" | agrees | The data-plane mismatch verdict is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Which services hold the boot is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "ze keeps only the management plane running" | agrees | Plugin boot failure handling is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The data-plane gate is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "by one verdict that is the same at each" | agrees | The data-plane verdict is not touched. The state finding is likewise one finding of one walk that validate, load and commit share. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The VPP firewall verifier, not a YANG annotation" | agrees | No `ze:backend` annotation and no verifier is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "Every data-plane selector names the plane it programs" | agrees | No selector value is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP session or filter configuration is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "exposed in two authoring forms" | agrees | The policy statement and the built-in chain references are not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | The export chain's built-in steps are not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "use standard last-write-wins folding" | agrees | Next-hop folding inside a chain is not touched. The later leaf of a container written twice still wins; only a list entry stops being replaced. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Next-hop address support is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Route origination is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is published through one queryable implied-filter seam" | agrees | The implied display is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "reaches the peers without the reactor lock `r.mu`" | agrees | The reactor is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is reported for the affected peers" | agrees | Peer definition failures are not touched. A peer whose capability block holds a refused word is a text refusal of the file, before any peer is defined. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Commit-time peer retry is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "flow through `locrib` and `sysrib` in the hybrid router model" | agrees | MPLS route installation is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "use/store the hash of the yang we pre-compiled" | agrees | No YANG input changes; the state mark is read from the compiled model as built. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG file is added to Git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "follow shell key conventions" | agrees | No key binding is touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration" | agrees | No YANG node is added or moved. AC-17 marks a `config false` node hidden where its own module declares it, and asks no module to define another feature's settings. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BFD leaf or augment is touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Standardize all BFD clients on the BGP form `bfd { profile <name>; }`" | agrees | No BFD client grammar is touched. A refusal of AC-15 or AC-16 that names a `bfd` block refuses the text it was given and changes no form a BFD client takes. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "The pipe wins" | agrees | No command or pipe is added or changed. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "A pipe operation works on the answer of the command before it" | agrees | No pipe operation is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "reserve storage for its restart marker before it is needed" | agrees | The restart marker is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "renders its scalar key-value block above" | agrees | No renderer is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "are declared command-owned pipe operations" | agrees | No BGP peer view is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "no `request interface` command" | agrees | No command is added. The hidden CoS and shaper transaction commands stay as they are. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell command and no CLI command is added or removed. An interface change from the CLI still goes through configuration editing and `commit`, and the three refusals are refusals of that configuration text. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "Each operational subject owns one rich, logically nested data tree" | agrees | No operational subject, show command or data tree is touched. The refusals are parse and validation messages of the configuration, not operational answers. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "are standard pipe commands across subjects" | agrees | No pipe is added, renamed or removed. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "fits the terminal horizontally" | agrees | No renderer is touched. A refusal is one line of text whose shape does not depend on the screen. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "Keep the raw IP address as the map key and inject `<key>-name` / `<key>-origin` inside each row object" | agrees | No operational answer and no `\| resolve` or `\| origin` decoration is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "`peer` holds the configured peer name" | agrees | No `show bgp` peer row is touched. The refusals name a configured list entry by the key the operator wrote, which is configuration text, not a peer row. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "Nest `show bgp rib` path attributes under `attributes`" | agrees | No route payload and no pipe lookup is touched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "Every engine operation names the message it carries" | agrees | No engine operation is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "never drops events on queue overflow" | agrees | Event delivery is not touched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "is dropped when it fails, and ze starts without it" | agrees | Plugin boot is not touched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "mints one internal, non-wire boolean grant" | agrees | No grant is touched. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived for `internal/component/config` and `internal/component/cli` | "starts each declared external program in query mode" | agrees | Offline validation still joins a declared external plugin's schema first. A presence container or a state node that schema declares is then judged by the same rules, with no list of names in the engine. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "it keeps the line intact and places an inline `# implied: ...` comment" | agrees | The `\| implied` display is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "Everything on the bus is a participant named by its configuration path" | agrees | Bus participants are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "replaces the destinations its messages have by registration" | agrees | What a written `send > to` list means is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "limits who may address a participant" | agrees | The meaning of an absent or empty list is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "A send and a receive allow-list of message names" | agrees | Absent and empty keep their meanings. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "compile into one filter per participant" | agrees | Filter compilation is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "The bus does not arbitrate between participants" | agrees | No arbitration is added. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | The display is not touched. A listener default registered for a state anchor is still shown from its registration. |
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
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "uses the active saved filter records in an existing backup" | agrees | Restore is not touched. A restored config that holds a refused text is refused by the parse a load runs. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "stage the selected configuration with its filter inputs" | agrees | Restore staging is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | The restart marker is not touched; the `graceful-restart` capability container is configuration, not that marker. |
| `docs/architecture/fleet-config.md` | Design decisions | derived for `internal/component/config` | "installs it on the running listener at that reload" | agrees | Managed listener reload is not touched. |
| `docs/architecture/fleet-config.md` | Design decisions | derived for `internal/component/config` | "while it is offline, through the post-release fleet web surface" | agrees | Fleet device editing is not touched. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "checks only the kernel capabilities it actually requires" | agrees | No interop suite's requirement check is touched; the new functional tests need no kernel feature. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "End the historical 4.2 api-flow comparison" | agrees | No historical fixture's verdict is touched. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "Repair the scoped VPN helper startup race in spec #4" | agrees | That repair is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "The looking glass may serve plain HTTP" | agrees | Listener protocol choice is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "use the shared `listenerTLSMaterial` precedence" | agrees | Certificate selection is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "A certificate that cannot be presented never stops ze from starting" | agrees | Certificate handling at start is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | The API's transport is not touched. |
| `docs/architecture/route-selection.md` | Design decisions | derived for `internal/component/config` | "resolves next hops against directly connected networks" | agrees | Implied plugin loading is not touched. |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived for `internal/component/config` | "After the configured offline grace period from declaration" | agrees | Fleet alarms are not touched. |
| `docs/architecture/config/system-update.md` | Design decisions | derived for `internal/component/config` | "is named by calendar version with a two-digit year" | agrees | Release naming is not touched. |
| `docs/architecture/appliance/self-update.md` | Design decisions | derived for `internal/component/config` | "The automatic update is for Linux only" | agrees | Self-update is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "answers a route refresh the way ExaBGP does" | agrees | Route refresh is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "Use the 5.0 format for API 4 neighbor inspection" | agrees | Neighbor inspection is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | What the migration writes for a script is not touched. Only what it answers when a template and its neighbor write one entry changes, from a silent replacement to a refusal. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "The routes of a migrated ExaBGP script skip the RIB" | agrees | The `rib` lines the migration writes are not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5" | agrees | The wrapper's transport is not touched. |
| `docs/architecture/update-building.md` | Design decisions | derived for `internal/exabgp/migration` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | The leaf the migration writes for Simpson actions is not touched. |
| `docs/architecture/update-building.md` | Design decisions | derived for `internal/exabgp/migration` | "A condition-flip rebuild of a direct row" | agrees | UPDATE building is not touched. |

## Data Flow

### Entry Point
- A config file read by `ze config validate`, by the daemon at start and on reload, and by `ze config migrate`; a `set` line typed in the SSH editor or the web editor; a set or set-meta file replayed; an ExaBGP file read by the migration.

### Transformation Path
1. AC-15. The file parser reaches a presence container's name. A semicolon, a block, or the word `true` is the flag or the block, as today. For any other word, string or parenthesis, a container that declares no child stores it, and a container that declares children is refused. The set parser refuses the same word with the same message.
2. AC-16. While it parses, the file parser records the line each list entry opened on, for the length of that parse. It closes a block of a container the tree already holds and calls `MergeContainer`. For each entry of the later block, in a list, written under a key the earlier block holds, the merge asks the question the block parser asks (`allowsDuplicateParsedListEntries` for a list, `allowsDuplicateInlineListEntry` for an inline list, and for a flex container's named blocks the answer `parseFlexValue` gives, which keeps two active blocks): is this repeat admitted, compared with every entry written under that key? The merge code never reads deactivation; the flex admission function it asks does, once the editor-refusal spec's AC-11 lands (its Data Flow step 2a), because the flex rule keeps two active named blocks and refuses a deactivated one beside its name. Admitted: the entry is added under a generated storage key, as in one block. Not admitted: the merge returns a typed refusal that carries the list, the written key, every stored entry written under the key that the incoming entry is not told apart from, in the order written, and the incoming entry. The merge holds that order: it ranges over the list's `listOrder` and keeps each storage key whose written key (`listEntryKeyLocked`) is the incoming entry's, the walk the comparison against every entry under the key makes anyway (at HEAD the list branch of `mergeFrom` compares only the entry stored under the incoming entry's storage key). The parser turns it into a `LineError` on the incoming entry's line whose text names the line of each stored entry it carries, in that order. The words and the fix follow one rule. When the refusal carries several held entries, all active or any deactivated, its fix names the incoming entry alone: delete it, write it under a key no entry of the list uses, or, for an inline route, give it a `path-information` or a route distinguisher that tells it apart from each held entry, because deleting one held entry would leave the others (AC-16 for the all-active case, the editor-refusal spec's AC-13 for the deactivated case). When it carries exactly one held entry, the fix is AC-16's when both are active (write the entry once, in one block, holding the statements of both; for an inline route, which cannot hold two routes' statements, the fix one block gives the same two active routes in the editor-refusal spec's AC-1: delete one of the two, write one of them under a key no entry of the list uses, or give the two routes different `path-information` values, or different route distinguishers, each route carrying one, since the list's rule tells two routes apart only when both carry the value) and the editor-refusal spec's AC-12 when either is deactivated (the deactivated entry named; delete it, or write one of the two under another key). Wherever an entry the refusal names is deactivated, the refusal says so, in the editor-refusal spec's words (AC-12, AC-13). With no schema node the repeat cannot be shown admitted and is refused. `ApplyRelocations` and the migration overlay, which read no text lines, receive the same refusal through the error they already return and name the two places instead: the old and the new path of the move, and the template and the neighbor.
3. AC-17. The schema build marks a `config false` node hidden. `ValidateCustomSections` lowers each walked section and `walkTree` reaches a key whose node is state: it adds one finding for the path. The caller prints it, refuses the load, or refuses the commit.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Parser to tree, two blocks | `Tree.MergeContainer(name, child, schema)` returns an error | No |
| Tree to validator | `Tree.ToMap`, walked with the compiled model cursor | No |
| Validator to operator | `ValidationError` carried as `SectionValidationError` | No |
| Schema to completion and web | The `Hidden` mark on the schema node | No |

### Integration Points
- `containerGivenValue`: the refusal text and its fix line for AC-15.
- `allowsDuplicateParsedListEntries` and `allowsDuplicateInlineListEntry`, and the flex named block's answer in `parseFlexValue`: the one admission question for AC-16.
- The list's `listOrder` and the written key of each storage key (`listEntryKeyLocked`) in `mergeFrom`: the held entries under the written key, in the order written, that the comparison walks and the typed refusal carries.
- The fix of the merge refusal: with several held entries, all active or any deactivated, it names the incoming entry alone (AC-16 for the all-active case, `spec-editor-refusal-names-the-active-entry` AC-13 for the deactivated case, in matching words); with one held entry, AC-16's fix when both are active (for an inline route, the words of that spec's AC-1 for two active routes in one block) and that spec's AC-12 when either is deactivated. The typed refusal carries the held entries in written order for both.
- `(*Node).ReadOnly`: the state answer for AC-17.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | A presence container that declares children and holds a word reaches no consumer that reads the word, so removing the line from a fixture keeps what the fixture tested | The journal row of 2026-09-20 traced `graceful-restart disable` to "no graceful restart at all" in three traffic fixtures; the other 961 were not traced | The converted suites. A fixture that goes red names a consumer that read the string as presence; its test intent then decides between the flag form and no line, and the commit body lists each | unvalidated |
| A-2 | The only presence containers whose value a consumer parses are the ones that declare no child | `bgp-prefix-sid` and `bgp-prefix-sid-srv6` were found by search; the 80 presence statements were not each read | `TestEveryPresenceContainerWithChildrenRefusesAWord` walks the shipped schema; a fixture that writes a parsed value on a container with children shows as a refusal in the converted suites, and that container's value becomes a leaf in the same work | unvalidated |
| A-3 | No ExaBGP file that ExaBGP accepts gives a template and its neighbor one key in a list the migration schema does not declare a sequence | `overlayNeighbor`'s comment says ExaBGP unions the api blocks; ExaBGP's source was not read for the other lists | The ExaBGP compatibility fixtures and the migration tests. If one trips the refusal, ExaBGP's rule for that list is read at its source by a design agent, recorded in the `## Facts` of `docs/architecture/exabgp-bridge.md`, and the list is declared `ze:ordered` in the migration schema when ExaBGP keeps both | unvalidated |
| A-4 | Every node kind a state node can be carries the hidden mark | `ListNode.Hidden` read; the container and leaf kinds were not | `TestStateNodeIsHiddenInConfigSchema` covers a list, a container and a leaf | unvalidated |
| A-5 | An operator can write the AS112 anchors today | Read at `yangToNodeOfAnyOS`, not run | `TestStateNodeDataRefusedInConfiguration` red before the fix. If it is green before the fix, another guard already refuses, AC-17 closes on that test, and the spec names the guard | unvalidated |
| A-6 | The value of a presence container with no child survives the set form | The file printer and parser were read; the set parser descends into a presence container given tokens | `TestPresenceValueRoundTripsThroughSetForm`. Red means the set form loses a value the file form holds, which is fixed here as related code | unvalidated |
| R-1 | A shipped config, a `.ci` body, a doc example or a benchmark writes one container in two blocks with a shared list key and loads today | A merge refusal in a scoped suite | Each such text is corrected in the same work (`ai/META-DECISIONS.md`, "Ze is pre-release") | open |
| R-2 | The conversion of 964 fixtures touches an ExaBGP-syntax body, where `graceful-restart` is a flex node and the word is legal | The fixtures of the ExaBGP compatibility suite and of the migration package | The conversion script parses each body with the Ze schema and edits only a body the Ze parser refuses for this reason | open |
| R-3 | A web golden or a completion fixture lists an AS112 anchor | A golden diff naming `anycast-listener` | The golden is corrected through `/ze-test-judge`, since the old expectation shows a state node as editable | open |
| R-4 | This spec, the editor-refusal spec and the leaf-list spec all change `mergeFrom` | Their Tasks | Each changes one branch: this one the list branch, the leaf-list spec the leaf-list branch, the editor-refusal spec the words of the refusal of a pair with a deactivated entry, which this rule's question reaches once that spec has deleted the parsers' clause on deactivation. The two-block rule for active entries is this spec's alone: the editor-refusal spec's AC-12 and AC-13 and the update-block spec's R-4 cite AC-16, and no test of the editor-refusal spec asserts what the merge does with two active entries. Landing order: the editor-refusal clause deletion before AC-16 or with it, AC-12 and the two-block case of AC-13 with AC-16, in the same commit (`Depends`). Should AC-16 be ready first, it waits for the clause deletion rather than copy the clause into the merge | open |
| R-6 | The line of an earlier entry is not known on a path that merges two blocks | `ApplyRelocations` and the migration overlay merge trees that carry no text lines | Those paths name the two places instead (Data Flow step 2). The file parser always holds both lines, and `TestMergeRefusalNamesBothLines` proves it. A refusal that names one line and not the other is a test failure, never a fallback | open |
| R-5 | A state node sits in a section the walk does not reach | `validatedSections` | `Depends`; AC-17's `bgp` case is proven only after it | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate` on a file with `graceful-restart disable` | → | `parseContainer` | `test/parse/presence-container-word-refused.ci` |
| Editor `set` of the same word | → | the set parser's container branch | `TestEditorRefusesWordAfterPresenceContainer` |
| `ze config validate` on a file with `bgp { group g { ... } }` twice | → | `mergeFrom`, through `MergeContainer` | `test/parse/list-entry-in-two-blocks-refused.ci` |
| `ze config validate` on a file that writes an AS112 anchor | → | `walkTree`, through `ValidateCustomSections` | `test/parse/state-node-not-configurable.ci` |
| Editor commit after a `set` under a state node | → | the same walk, through `(*ConfigValidator).sectionErrors` | `TestEditorCommitRefusesStateNodeData` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-8 | Traffic-control `default-class` naming an absent class, and naming a present one | Met at HEAD. `ze config validate` refuses the first with the leaf, the name and the classes that exist, and accepts the second. This spec owes one green run of `yang-leafref-default-class`. Permitted survivor: a qdisc with no `default-class`, because the leaf is optional. |
| AC-10 | Commit a639bb22e9 and the tests it added | An agent that wrote none of it reviews the commit as round 10 and records the round in this spec's Review Gate: the producers at HEAD, each form it judged, and each finding. A finding that makes an accepted module load wrong is fixed here with a test. A finding that refuses a valid form no shipped module uses goes to the post-release spec. Permitted survivor: a clean round. |
| AC-11 | The two goyang journal rows of 2026-10-21 | The uses-augment row is fixed and owes nothing. The action row is classified: no shipped module declares an `action`, the result is a refusal and never a wrong load, so it is post-release work. Its ownership moves to `plan/post-release/features/spec-config-yang-reference-types.md`, whose owned journal rows table gains the row in the commit that removes it from this spec's table. Permitted survivor: the refusal itself, until that spec runs. |
| AC-12 | The landed reference checks | The tests of `internal/component/config/yang` named `reference` and `rfc7950_reference`, and the `reference-*` functional tests under `test/parse`, pass unchanged after this spec's changes. No RFC row is enrolled or changed by this spec. Permitted survivor: every accepted reference form, because nothing here narrows one. |
| AC-13 | The CoS and shaper request roots | Met at HEAD (see the Landed table). This spec marks the 2026-11-12 journal row fixed when AC-17 lands, because the row names the boundary AC-17 closes. |
| AC-14 | A literal `#N` key ending | Met and run green on 2026-12-04; see Provenance. |
| AC-15 | A word, a string or a parenthesis after a presence container that declares children, in the file form and in the set form | Refused, naming the container, the word, the fields the container takes and the fix: the block form, the container alone to turn it on, or no line to leave it off. Both forms give the same message. Permitted survivors: the container alone; the container with a block; `name true`, the written-out flag; and any value on a presence container that declares no child, because that value is the container's whole content and its consumer judges it. |
| AC-16 | A container written in two blocks of one file, the later block writing a list entry under a key the earlier block holds, both entries active | Refused, as one block refuses the same two active entries: the merge asks the admission question one block asks (`allowsDuplicateParsedListEntries` for a list, `allowsDuplicateInlineListEntry` for an inline list, and for a flex container's named blocks the answer of `parseFlexValue`, which keeps two active blocks), of the incoming entry against every entry written under the key; the merge code never reads deactivation (the flex admission function it asks reads it once the editor-refusal spec's AC-11 lands, its Data Flow step 2a). The file parser's refusal is on the later entry's line and names: the container written twice, the list, the key, the line of every earlier entry written under the key that the later one is not told apart from, in the order written, and the line of the later one, and the fix. With exactly one such earlier entry, the fix for an entry that opens a block (`group g`) is to write the entry once, in one block, holding the statements of both; an inline route is one line, and one route cannot hold two routes' statements (two `next-hop` values), so its fix is the one block gives the same two active routes (the editor-refusal spec's AC-1, in the same words): delete one of the two, write one of them under a key no entry of the list uses, or give the two routes different `path-information` values, or different route distinguishers, each route carrying one. The list's rule (`allowsDuplicateInlineListEntry`) tells two routes apart only when both carry a `path-information` and the two differ, or both carry a route distinguisher and the two differ, so a value given to one of two plain routes alone would be refused again. With several, the fix names the later entry alone: delete it, write it under a key no entry of the list uses, or, for an inline route, give it a `path-information` or a route distinguisher that tells it apart from each held entry, because deleting one held entry would leave the others, and writing all of them in one block is refused by one block too; the editor-refusal spec's AC-13 gives the same fix, in the same words, where one of the entries is deactivated. In substance: `line 7: group g is written again in a second bgp block; line 2 already holds group g, and a list holds one entry per key. Fix: write group g once, in one bgp block, with the statements of both`. `ApplyRelocations` and the migration overlay refuse the same repeat and name the two places in place of lines (the two paths of the move; the template and the neighbor). A model with no schema node refuses the pair, since nothing shows the repeat admitted. Tests: the first Task case is refused; the second is refused at `group g`, two active entries (the fix leaves `inactive: peer a` beside `peer a` in one block, which the editor-refusal spec's AC-1 then refuses with its own fix); the third keeps both routes; and three active inline routes under one prefix, with `path-information` 1, 2 and 2, in three blocks, refuse the third against the second, naming the second's line alone and giving the fix for one held inline route, although the entry stored under the prefix differs from it and today the third is kept (the departure from the page's inline-exception sentence, Documents departed from); the same three routes in two blocks, the first holding the routes of `path-information` 1 and 2 and the second the route of 2, are refused alike, because the change follows from the key holding more than one entry, not from a third block; two active routes under one prefix in two `static` blocks, neither carrying a `path-information` or a route distinguisher, are refused with the fix for one held inline route, word for word, the case where giving one route a value alone would not end the refusal; and an active route under one prefix with no `path-information`, in a block after two blocks holding active routes under that prefix with `path-information` 1 and 2, is told apart from neither and is refused naming the lines of both, in the order written, with the fix that names the later route alone. **A pair of which either entry is deactivated is not this AC's subject**: it is `spec-editor-refusal-names-the-active-entry`'s, whose AC-12 decides which such pairs the merge refuses, the fourth Task case among them, and words the refusal: it names the deactivated entry and gives AC-1's fix (delete the deactivated entry, or write one of the two under another key), never "write it once in one block", where AC-1 refuses the two again; where the incoming entry repeats several held entries, its AC-13 names each and gives the fix above that names the incoming entry alone. The merge reaches that refusal through this AC's question once that spec has deleted the parsers' clause on deactivation, and AC-16 lands with AC-12 and the two-block case of AC-13 after that deletion or with it, in the same commit (`Depends`), so no build refuses such a pair in this AC's words. The fourth Task case's test is written here against AC-12's words and runs once AC-12 has landed with AC-16. Permitted survivors, each with a test: two active inline entries under one key that differ in `path-information`, and two that both carry a route distinguisher and differ in it, are both kept, as today and as in one block; a list declared a sequence with `ze:ordered` keeps the entries of both blocks in order, as today; a keyless list whose block parser admits several anonymous entries keeps them across two blocks, as one block does (today the merge replaces the first): two `update { }` blocks with no name, one in each of two `bgp` blocks, load with both, whichever test the block parser uses to admit them (a display key today, the keyless-and-anonymous test of `spec-update-block-name-is-the-list-key`), since the merge asks the same function; a list whose only child is `content` keeps the entries of both blocks, as one block does, tested on a synthetic schema because no shipped container written twice holds such a list directly; two active named blocks of one name in a flex container that is no sequence keep both, as `parseFlexValue` keeps them in one block (today the merge replaces the first), as under the ExaBGP migration schema `announce { l2vpn { vpls site5 { } } }` written as two `l2vpn` blocks of one `announce`; and every leaf, leaf-list and container of the two blocks merges as before, the later leaf winning. The sentence of `docs/architecture/config/syntax.md`, "Entries written under one key", that says "any other list keeps the second block's entry under a key both use", and the inline-exception sentence after it, which compares the incoming inline entry with the entry stored under the key alone, are rewritten in the same work to state the refusal, the admitted repeats and the comparison with every entry written under the key. |
| AC-17 | Data under a `config false` node of a `-conf` module, written by any writer | Refused at validate, load and editor commit with one finding that names the path, says the node is state the daemon fills, and says to delete the line. The editor's completion and the web editor do not offer the node. Permitted survivors: the node itself in the schema, with its `ze:listener` mark, so the AS112 port conflict is still detected; and a tree that writes nothing under a state node. |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestPresenceContainerRefusesUndeclaredWord` (`internal/component/config`) | `disable`, `enable`, `false`, a quoted string and a parenthesis after a presence container with children are each refused, and the message names the container and its fields | |
| `TestPresenceContainerKeepsFlagAndBlock` (`internal/component/config`) | The container alone, with `true`, and with a block load as before | |
| `TestPresenceContainerWithoutChildrenKeepsItsValue` (`internal/component/config`) | `bgp-prefix-sid-srv6` keeps its value and its parenthesis form | |
| `TestEveryPresenceContainerWithChildrenRefusesAWord` (`internal/component/config`) | Walks the shipped schema: no presence container with children stores a word (A-2) | |
| `TestSetFormRefusesWordAfterPresenceContainer` (`internal/component/config`) | The set form gives the file form's message | |
| `TestPresenceValueRoundTripsThroughSetForm` (`internal/component/config`) | A-6 | |
| `TestEditorRefusesWordAfterPresenceContainer` (`internal/component/cli`) | The editor refuses the `set` and the session stays committable | |
| `TestMergeRefusesListEntryWrittenInTwoBlocks` (`internal/component/config`) | Task case 1: refused, naming `bgp`, `group` and `g` | |
| `TestMergeRefusesEntryUnderRepeatedParentKey` (`internal/component/config`) | Task case 2: refused at `group g`, and the deactivated peer is not lost | |
| `TestMergeRefusalNamesBothLines` (`internal/component/config`) | Task case 1 through the file parser: the refusal is on the later entry's line and its text names the earlier entry's line, the container, the list, the key and the fix | |
| `TestMergeKeepsInlineRoutesDifferingInPathInformation` (`internal/component/config`) | Task case 3: two inline routes under one prefix in two blocks, differing in `path-information`, are both kept, in order | |
| `TestMergeKeepsInlineRoutesDifferingInRouteDistinguisher` (`internal/component/config`) | Two active inline routes under one prefix in two blocks, differing in `rd`, are both kept | |
| `TestMergeKeepsSequenceEntriesOfBothBlocks` (`internal/component/config`) | A `ze:ordered` list written under one key in two blocks keeps both entries, the first block's first | |
| `TestMergeKeepsAnonymousUpdateBlocksOfBothBlocks` (`internal/component/config`) | Two `update { }` blocks with no name, one in each of two `bgp` blocks, are both kept, in order, as two `update { }` blocks in one `bgp` block are; red today, where the second replaces the first | |
| `TestMergeKeepsContentEntriesOfBothBlocks` (`internal/component/config`) | On a synthetic schema (no shipped container written twice holds a `content` list directly), two entries of a list whose only child is `content`, in two blocks of its container, are both kept, as in one block | |
| `TestMergeKeepsFlexNamedBlocksOfBothBlocks` (`internal/exabgp/migration` or `internal/component/config` under the ExaBGP migration schema) | `announce { l2vpn { vpls site5 { ... } } }` written as two `l2vpn` blocks of one `announce`, both blocks active: both named blocks are kept, as two in one `l2vpn` block are; red today | |
| `TestMergeStillMergesLeavesLeafListsAndContainers` (`internal/component/config`) | In two blocks that repeat no list key, a leaf takes the later value, a leaf-list keeps the members of both and a container merges | |
| `TestMergeJudgesEveryEntryWrittenUnderTheKey` (`internal/component/config`) | Three active inline routes under one prefix in three `static` blocks, `path-information` 1, 2 and 2: the third is refused against the second, its refusal names the second's line and not the first's, and its fix is the one for one held inline route, word for word (`delete one of the two, write one of them under a key no entry of the list uses, or give the two routes different path-information values, or different route distinguishers, each route carrying one`), never "write it once in one block", although the entry stored under the prefix differs from it; red today, where the third is kept. The same three routes in two blocks, the routes of 1 and 2 in the first and the route of 2 in the second: refused alike against the route of 2; red today. Two active routes under one prefix in two `static` blocks, neither carrying a `path-information` or a route distinguisher: refused, with that same fix word for word, the case where a value given to one route alone would be refused again; red today, where the second replaces the first. Then a route with no `path-information` in a block after the blocks holding 1 and 2: refused, and its refusal names the lines of both held routes in the order written, the same on every run, and its fix names the later route alone (delete it, another key, or a `path-information` that tells it apart), never "write it once in one block"; red today | |
| `TestMergeRefusesTaskCaseFourInEditorRefusalWords` (`internal/component/config`) | Task case 4, which relies on the editor-refusal spec's AC-12 and lands with it (`Depends`): the third block's active route is refused against the deactivated one, although a repeat sits between them, and the refusal names the deactivated route and gives AC-1's fix, never "write it once in one block" | |
| `TestMergeWithoutSchemaRefusesSharedKey` (`internal/component/config`) | With no schema node, a shared key is refused, never replaced | |
| `TestRelocationRefusesEntryHeldAtBothLocations` (`internal/component/config`) | `ApplyRelocations` carries the refusal and names the move | |
| `TestOverlayRefusesEntryOfTemplateAndNeighbor` (`internal/exabgp/migration`) | The overlay carries the refusal, prefixed by the neighbor and its templates | |
| `TestStateNodeIsHiddenInConfigSchema` (`internal/component/config`) | A `config false` list, container and leaf carry the hidden mark; the AS112 anchors keep `Listener` (A-4) | |
| `TestStateNodeDataRefusedInConfiguration` (`internal/component/config/yang`) | Data under a state node gives one finding naming the path; a tree without it gives none (A-5) | |
| `TestAS112ListenerConflictStillDetected` (`internal/component/config`) | The port conflict check still finds the anchors after the mark | |
| `TestEditorCommitRefusesStateNodeData` (`internal/component/cli`) | The editor commit refuses and names the path | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `presence-container-word-refused` | `test/parse/presence-container-word-refused.ci` | An operator validates a file with `graceful-restart disable`, reads which container, which word and what to write, and the corrected file validates | |
| `list-entry-in-two-blocks-refused` | `test/parse/list-entry-in-two-blocks-refused.ci` | An operator validates a file that writes `group g` in two `bgp` blocks, reads which entry, which container and the lines of both, and the file with one block validates with both peers | |
| `state-node-not-configurable` | `test/parse/state-node-not-configurable.ci` | An operator validates a file that writes an AS112 listener anchor and reads that the node is state; the file without it validates | |
| `yang-leafref-default-class` | `test/parse/yang-leafref-default-class.ci` | Exists; one green run is AC-8's evidence | |

## Subsystems changed
- `internal/component/config` - the file parser and the set parser refuse a word after a presence container that declares children; the merge of two blocks refuses a list entry under a held key unless the list admits it; the schema build marks a state node hidden.
- `internal/component/config/yang` - the validator walk refuses data under a state node.
- `internal/component/cli` - tests of the editor only.
- `internal/exabgp/migration` - a test of the overlay's refusal only.
- `test/parse` - the three functional tests. The fixtures the new refusals name are corrected wherever they sit in the repository, by a script, and each corrected suite is run.

### Integration Checklist
- [ ] YANG schema: N-A, no node is added or changed. CLI grammar: N-A, no command. Doctor check: N-A, no runtime dependency; the three refusals are parse and validation messages on paths that already report. Completion: the hidden mark removes state nodes from it (AC-17). Functional tests: the three under `test/parse`. RFC summary: N-A, no row is enrolled (AC-12).

### Documentation Update Checklist
- [ ] `docs/architecture/config/syntax.md`: "Container (block)" states that a presence container that declares children takes no word but `true`. In "Basic Syntax Patterns", "Entries written under one key", the sentence "where any other list keeps the second block's entry under a key both use", and the inline-list exception sentence after it, are replaced by the rule of AC-16: a container written in two blocks refuses a second active list entry under a key both blocks write, as one block does, comparing an incoming inline entry with every entry written under the key, never with the entry stored under it alone, naming the lines of the entries and the fix (the later entry alone when it repeats several held entries); a `ze:ordered` sequence, two active inline entries that differ in `path-information` or route distinguisher, a keyless list's anonymous entries, a `content` list and two active named blocks of a flex container keep the entries of both blocks; a pair with a deactivated entry is refused as the editor-refusal spec's page edit states. The flex paragraph's "Its named blocks (`vpls site5 { }`) are always entries" is kept true across two blocks. The `<!-- source: -->` anchors of that section name the merge function that refuses. Each page edit lands in the phase that changes its code. `docs/architecture/config/yang-config-design.md`: where it describes the schema build, it states that a `config false` node of a `-conf` module is in the schema, hidden, and refused when written. The AS112 design page: the anchors are state. `./le spec citation anchors spec plan/release/fixes/spec-config-yang-accepted-input-correctness.md` names the anchored claims.

## Design presentation

### What changes
- A word after a presence container is refused unless the container has nothing else to hold. Today any word is stored and the feature is silently off.
- A list entry written again in a second block of its container is refused. Today the second replaces the first and everything in the first is lost.
- A line under a state node is refused, and the editor stops offering the node. Today it is stored as configuration.

### Before and after
- **Before:** `capability { graceful-restart disable; }` loads. The peer has no graceful restart, as it would with `graceful-restart enable` or `graceful-restart requrie`. In the editor, `commit` on that config answers `unknown field: disable`.
- **After:** the file is refused, in substance: `graceful-restart` takes no value `disable`; it holds `short-lived`, `long-lived`, ...; write `graceful-restart { ... }` to configure it, `graceful-restart` alone to turn it on, or remove the line to leave it off. `bgp-prefix-sid-srv6 ( l3-service 2001:db8:: )` still loads.
- **Before:** `bgp { group g { peer a { } } }` followed by `bgp { group g { peer b { } } }` loads with peer b only.
- **After:** the file is refused, in substance: line 7: `group g` is written again in a second `bgp` block; line 2 already holds `group g`, and a list holds one entry per key; write `group g` once, in one `bgp` block, with the statements of both. Two active ADD-PATH routes under one prefix and two flow routes of an ExaBGP config still load from two blocks, as today. Once the prefix holds two routes, a later route is compared with each: a third active route under that prefix with the `path-information` of the second, in a later block (a second block after one holding the first two routes, or a third block), loads today, because the merge compares it only with the first route; it is now refused naming the second's line, as one block refuses it, with the fix for one held route: delete one of the two, write one of them under a key no entry of the list uses, or give the two routes different `path-information` values, or different route distinguishers, each route carrying one. Two plain routes under one prefix in two blocks, neither carrying a `path-information`, get the same fix, which ends the refusal whether or not a route already carries a value. A third active route under that prefix with no `path-information`, in a later block, is told apart from neither and is refused naming the lines of both, in the order written; its fix names that route alone (delete it, write it under another prefix, or give it a `path-information` of its own), because writing the three in one block is refused too. Two `update { }` blocks with no name, one in each of two `bgp` blocks, now load with both, as they do in one `bgp` block, where today the second replaces the first (read at `mergeFrom`, not run); so do two active `vpls site5 { }` blocks of an ExaBGP file written in two `l2vpn` blocks of one `announce`. A pair with a deactivated entry, such as `bgp { inactive: peer edge { } }` then `bgp { peer edge { } }`, is refused in the words of `spec-editor-refusal-names-the-active-entry` (its AC-12): delete the deactivated entry, or write one of the two under another key.
- **Before:** `as112 { ipv4-anycast-listener x { ip 192.0.2.1; } }` loads, and the editor completes `ipv4-anycast-listener`.
- **After:** validate, load and commit answer, in substance: `as112 ipv4-anycast-listener` is state the daemon fills, not configuration; delete the line. The port conflict between AS112 and another listener on port 53 is still reported.

### Alternatives set aside
- AC-15, accept `disable` and `enable` as words of every presence container. It invents a vocabulary no YANG node declares, and a typing error would still need the refusal. The container alone and no line already say on and off.
- AC-15, read a word after a presence container as one of its children, as a non-presence container does. A text that stored a value yesterday would silently mean something else today; a refusal says so.
- AC-16, merge the two entries leaf by leaf. It loses nothing, but one block refuses the same two entries as a duplicate list key, so the same text would load or not by where a brace sits, and a deactivated twin would be merged into its active entry against the 2026-12-05 row.
- AC-16, keep the replacement and print a warning. The earlier entry is still lost, and a warning is not read at boot.
- AC-16, keep the later-block-wins sentence and refuse only the deactivated pair, as the editor-refusal spec alone would. Two active entries under one key would still load or not by where a brace sits, against the page's own "as repeated statements in one block do" and RFC 7950 Section 7.8.2.
- AC-16, name only the later entry's line, as the one-block refusal does today. The operator then searches the file for the earlier block; the parser read both lines, so the refusal names both.
- AC-17, leave state nodes out of the config schema. The AS112 anchors are found through the schema, so the port conflict check would lose them.
- AC-17, refuse in each writer. It is one rule in the file parser, the set parser, the editor and the web editor, and a writer added later would have none; the walk sees the stored data whatever wrote it.

### Documents departed from
- `docs/architecture/config/syntax.md`, "Basic Syntax Patterns", "Entries written under one key". The page says that in a container written in two blocks a list that is no sequence "keeps the second block's entry under a key both use", where its own "Leaf-List" paragraph says two blocks merge "as repeated statements in one block do". Before: `bgp { group g { peer a { } } }` on line 2, then `bgp { group g { peer b { } } }` on line 7, loads with peer b only. After: the file is refused on line 7, naming `group g`, the two `bgp` blocks, lines 2 and 7, and the fix. `ze:ordered` sequences keep both entries, as today, and so do two active inline routes written in two blocks that differ in `path-information` or route distinguisher (one held entry; the next item says what changes once the key holds more than one entry); anonymous `update { }` blocks, a `content` list and two active flex named blocks keep both, as one block does. A pair with a deactivated entry is the editor-refusal spec's (its AC-12). The sentence is rewritten in this spec's implementation to say so. The main session decided the rule on 2026-12-08 from how the design fits (Task, item 2: the page's own merge sentence, the producer's one-block refusal, and RFC 7950 Section 7.8.2); it is documentation, so no decision row is departed from.
- `docs/architecture/config/syntax.md`, "Basic Syntax Patterns", "Entries written under one key", the sentence after it: "An inline list is the one exception to that last rule: when the second block's entry differs in `path-information` or in its route distinguisher from the entry the first block stores under the key, the merge keeps both, as the parser does in one block." The merge at HEAD compares an incoming inline entry with the one entry stored under the key; AC-16 compares it with every entry written under the key, as one block does. Before: under the ExaBGP migration schema, `static { route 10.0.0.0/8 next-hop 192.0.2.1 path-information 1; }` on line 2, `static { route 10.0.0.0/8 next-hop 192.0.2.2 path-information 2; }` on line 5 and `static { route 10.0.0.0/8 next-hop 192.0.2.3 path-information 2; }` on line 8 load with three routes, two of them under `path-information` 2, because the third is compared only with the route of line 2. The same three routes in one `static` block are refused today, as `duplicate list key for route: 10.0.0.0/8` on the third (`addParsedInlineListEntry` compares it with every route written under the prefix). After: the three-block file is refused on line 8, naming `static` written again, `route 10.0.0.0/8` already written at line 5 and not the route of line 2, which its `path-information` tells apart, and the fix for one held inline route: delete one of the two, write one of them under a key no entry of the list uses, or give the two routes different `path-information` values, or different route distinguishers, each route carrying one. Three blocks are not needed: the first two routes written in one `static` block, then the third in a second, load today with three routes and are refused alike, because the change follows from the key holding more than one entry. Two blocks holding one route each keep what they keep today: the routes of lines 2 and 5 alone load with both. The main session decided this departure on 2026-12-08 for the reason of the item above: two blocks behave as one block, and one block already refuses the third route against the second. The sentence is rewritten in the same work; it is documentation, so no decision row is departed from.

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Presence word** -- write the AC-15 unit tests red; make the file parser refuse through the existing container-value refusal and make the set parser give the same message; green. Write the conversion script, run it over the bodies the Ze parser now refuses, and run each converted suite (A-1, A-2, R-2). Update "Container (block)" in the syntax page. Promote `presence-container-word-refused` through `/ze-test`.
2. **Phase: Two blocks** -- start only once the editor-refusal spec's clause deletion has landed, or in the same work (`Depends`); write the AC-16 unit tests red, the refusal tests and the survivor tests alike (a survivor test that is green before the change is recorded as such: it guards the behaviour kept); record in the parser the line each list entry opened on, for one parse; make the list branch of the merge ask the block parser's admission question against every entry written under the key, never reading deactivation, keep a flex container's two active named blocks, delete the replacement, refuse with no schema, and return a refusal the parser ties to every line it names, with the fix that names the later entry alone when it repeats several held entries, worded by the editor-refusal spec's AC-12, and by its AC-13 for several held entries, when an entry is deactivated; green, Task case 4's test with AC-12, and AC-13's two-block texts with AC-13, in the same commit. Correct each text R-1 names. Rewrite the sentence of "Entries written under one key". Promote `list-entry-in-two-blocks-refused`.
3. **Phase: State nodes** -- write the AC-17 tests red (A-5 first); set the hidden mark in the schema build and add the finding to the walk, with the RFC 7950 Section 7.21.1 sentence quoted above it; green. Update the two design pages. Promote `state-node-not-configurable`. Mark the 2026-11-12 journal row fixed.
4. **Phase: Review and records** -- run round 10 over a639bb22e9 in an independent agent and record it (AC-10); move the action row's ownership (AC-11); run the reference tests and `yang-leafref-default-class` (AC-12, AC-8); mark the two `unwired-feature.md` rows and the `silent-fall-through.md` row fixed with their tests.

## Work Not Done

| Item | Destination |
|------|-------------|
| Full YANG coverage, new unsupported forms, whole-RFC judgment and enrollment; historical AC-1 to AC-7 and AC-9 beyond the accepted release surface | `plan/post-release/features/spec-config-yang-reference-types.md` |
| An augment of the `input` of an action that declares neither `input` nor `output` (AC-11) | `plan/post-release/features/spec-config-yang-reference-types.md` |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `operational-schema-enters-configuration.md` | 2026-11-12 | CoS/shaper operational request roots enter editable schema; closes with AC-17 |
| `format-cannot-hold-a-state-the-tree-holds.md` | 2026-11-13 | literal numeric suffix in serialized list keys; fixed, AC-14 |
| `parser-refuses-a-form-its-producer-emits.md` | 2026-10-21 | goyang `ToEntry` refuses an augment of an action's absent `input`; AC-11 moves it to the post-release spec |
| `unwired-feature.md` | 2026-09-20 | a bare word after any presence container is stored as its value (`parseContainer` value mode); AC-15 |
| `unwired-feature.md` | 2026-10-10 | the same `parseContainer` value mode seen from the SSH editor; AC-15 |
| `silent-fall-through.md` | 2026-12-05 | `Tree.mergeFrom` replaces a list entry written in two blocks of a container written twice, with no message; AC-16 |

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | 2f0d41480d |
| Verdict | REWORK |
| Landed | AC-8 (bccd1e7cf5, 65a25421f0), AC-13 (6db3da0fdf, 8f4e7bc2ef), AC-14 (502ca26aac, b7cb35b1df), the third case of AC-16 (7327b0564c) |
| Still occurs | AC-15 at `parseContainer`; AC-16 at the list branch of `mergeFrom`; the state boundary at `yangToNodeOfAnyOS` |
| Not run | AC-10 (review round 10), AC-11 (classification), AC-12 (regression run) |
| Other specs | None owns an item of this spec. `spec-editor-refusal-names-the-active-entry` owns the deactivated pair, `spec-config-yang-list-key-leaf-list` the leaf-list branch of the merge, `spec-config-verify-rejects-unknown-keys` unknown keys, `spec-config-yang-when-unique-choice` `when`, `unique` and `choice` |

The goal holds: three producers still accept text and do something else. The
skeleton's shape did not fit `main`. It listed files, three of its criteria
had landed, its third Task case for AC-16 described a merge that commit
7327b0564c had already changed, and it left the merge decision open. This
design decides it from the rule the block parser already applies. The goyang
rows were written against a loader that has since gained the uses-augment
patch and the parenting of an augmented input, so one is fixed and the other
is a refusal of a form no shipped module writes. The state boundary is added
because the 2026-11-12 row names it and the landed fix moved two
declarations without changing it.

## Provenance and retained evidence

AC-14 evidence, 2026-12-04: implemented and run green, so AC-14 is met.
The tree/writer half is implemented, under Thomas's order "fix the duplicate
entry" (voice-transcribed). The tree records the key each repeat was written
under beside the list (`Tree.ListEntryKey`). A repeat keeps its generated
`#N` storage key. `StripListKeySuffix` is deleted, and every printer writes
the key as written, so a literal `edge#3` stays `edge#3` in set and brace
output. The lowered maps carry a repeat's written key as `!list-key`, which
plugins read with `configvalue.EntryKey`; the watchdog's own `#N` stripper is
replaced by it. The tests are in the config package's written-key test file:
`TestListRepeatIsWrittenUnderItsKey`,
`TestListRepeatRoundTripsThroughTheFileForm`,
`TestListKeyEndingInHashDigitsIsKeyData`,
`TestGeneratedKeyNeverTakesAWrittenKey`,
`TestKeylessRepeatsKeepTheirOrder`,
`TestPruneInactiveLeavesTheActiveRepeatUnderItsKey` and
`TestLoweredMapKeepsWrittenKeys`. The functional test is
`config-fmt-repeated-list-key` under `test/parse`, already promoted out of
the draft tree. It goes red when the file printer is given the storage
key instead of the written key (observed). The round-trip proofs of literal
suffixes are in the config package's hash-suffix test file.
`TestCompositeKeyFinalHashSuffixRoundTrips` proves a two-leaf key whose final
value is `beta#3`, beside `beta`, through the file form, the set form and the
set-meta form, read back to the same tree with its metadata.
`TestCompositeKeyRepeatBesideFinalHashSuffix` proves a generated repeat of
`alpha interface beta` beside a written `beta#1` in the file form.
`TestLiteralHashSuffixKeyPrintsInEveryFileWriter`,
`TestLiteralHashSuffixKeyFoldsAsWritten`,
`TestLiteralHashSuffixKeySurvivesSetForm` and
`TestLiteralHashSuffixKeySurvivesSetMetaForm` prove a single key `edge#3`
beside `edge` in the named block, grouped positional, Flex and InlineList
writers, the key-only line, the folded container line and the one-row line,
and through the set and set-meta forms. The ordinary key `edge` keeps its
exact file form in the same goldens. The main thread ran these six tests
with the earlier AC-14 tests on 2026-12-04, all green
(`./le test unit pkg path ./internal/component/config/`, exit 0). With
`ListKeyTokens` made to strip a trailing `#<digits>` from its last token,
`TestLiteralHashSuffixKeySurvivesSetForm` went red, because the set lines
lost `edge#3`, and it went green again once the code was restored.
`TestCompositeKeyFinalHashSuffixRoundTrips` stayed green under that break,
because a composite key's final value reaches the set line as a pair value
(`SplitListKey`), not as the first token that break cut. With
`ListKeyTokens` made to strip a trailing `#<digits>` from each pair value,
`TestCompositeKeyFinalHashSuffixRoundTrips` went red, because the set lines
for the `beta#3` entry read `set routing session alpha interface beta`, and
it went green again once the code was restored.

Split from `plan/post-release/features/spec-config-yang-reference-types.md` during the approved release-organization migration. The complete original planning record, requirements, decisions, risks, implementation narrative and evidence are retained under Historical planning record in `plan/post-release/features/spec-config-yang-reference-types.md`.

## Review Gate

| Run | Scope | Lenses | BLOCKER | ISSUE | NOTE | Verdict |
|-----|-------|--------|---------|-------|------|---------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path ./internal/component/config/`, `./le test unit pkg path ./internal/component/config/yang/`, `./le test unit pkg path ./internal/component/cli/`, `./le test unit pkg path ./internal/exabgp/migration/`, the functional suites of each converted fixture, and the changed-code lint of each package
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
