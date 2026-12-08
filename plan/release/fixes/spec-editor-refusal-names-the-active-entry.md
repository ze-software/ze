# Spec: editor refusal names the active entry

<!-- DESIGN-TIME template: everything that must exist BEFORE code is written.
     The closure half (Implementation Summary, Audit, Goal Validation, Review
     Gate, Pre-Commit Verification, Mistake Log) lives in
     plan/templates/TEMPLATE-CLOSURE.md and is APPENDED by /ze-close at step 1.
     Do not copy it in advance: sections copied 300 lines ahead of their use
     reach closure untouched, the ones created when needed get filled. -->

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | A configuration may hold a deactivated entry and another entry under one key. The second is stored under a generated key (`edge#1`) that no operator wrote, and a refusal about it, with its fix line, names the deactivated one. The editor's messages and fix lines are a shipped feature, and these give a wrong answer. |
| RFC gaps | - |
| Depends | `plan/release/fixes/spec-config-yang-accepted-input-correctness.md`, its AC-16, which owns the merge of a container written in two blocks; the landing order is the one that spec's `Depends` states, and this spec keeps it. AC-1 and AC-2 (the deletion of the clause on deactivation from `addParsedListEntry` and `addParsedInlineListEntry`) and AC-11 (the refusal of a deactivated flex named block) land before AC-16 or with it, and need nothing of it: AC-16's merge asks their question. AC-12 and the two-block case of AC-13 land with AC-16, in the same commit: never before it, because the merge refusal they word does not exist yet, and never after it, because AC-16 would then refuse a pair with a deactivated entry in its own words, whose fix ("write it once, in one block") meets AC-1's refusal. Every other AC stands alone. This spec lands before `plan/release/fixes/spec-update-block-name-is-the-list-key.md`, whose `Depends` names this spec first: both change the admission of a second entry under a held key, and that spec re-reads the admission functions as this spec leaves them |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Provenance.** Found 2026-12-05 by the main thread during the config-printer
review work (`plan/handover/2026-12-04-config-printer-review-findings.md`,
item 18). It is recorded in `plan/journal/identity-default-hides-a-mapping.md`,
row of 2026-12-05 on BGP config refusals.

**The problem.** The parser admits a second list entry under a key the list
already holds when either of the two is deactivated. The tree stores the
later one under a generated key: `peer edge` written after
`inactive: peer edge` is stored as `edge#1`. The editor validates the
configuration without its deactivated entries, where pruning stores the
active entry under `edge` again. So a refusal about the active entry names
`edge`, and at the editor prompt `edge` is the deactivated one. A `fix:` line
built from that name changes the deactivated entry and leaves the faulty one
as it was.

**The owner's ruling.** `docs/architecture/config/syntax.md`,
`## Design decisions`, the row of 2026-12-05 on a deactivated list entry: a
deactivated entry never shares its key with another entry of the same list,
every entry is addressed by the key the operator wrote, and no refusal is
translated from one key to another. The lists that hold several entries under
one key by design keep doing so. This spec implements that row.

**Goal.**
1. No configuration holds a deactivated entry and another entry under one key,
   outside the lists that hold several entries under one key by design. Every
   reader of a configuration text refuses the pair, and no editor or API
   command creates one.
2. A refusal, its fix line and a typed path name an entry by the key the
   operator wrote. The editor holds no translation of keys.
3. A refusal about a dynamic group names it `group <name>`, which the
   operator's path reaches, never `peer <name>`.

**State (2026-12-05).** The earlier design of this spec (commit 0e7221da36
and an uncommitted second round) kept the pair and readdressed every refusal
to the generated key: an entry-refusal type, a translation in the editor, a
structured refusal on the plugin protocol, a reordered BGP verify frame and a
census of producers. The design judge refused its first form. The owner's
ruling ends it: with no pair there is nothing to readdress. This revision
removes that design ("Alternatives set aside") and owes a fresh verdict from
a judge that did not write it, then Thomas's `./le spec design approve` from
his terminal. No approval of the earlier design carries over, except one of
its points that does not depend on the pair and is kept as goal 3. No code is
written.

**State (2026-12-07).** A design judge refused the revision of 2026-12-05
(digest 9270bfe9c470) on four findings, all repaired here at the producers:
the inline list's rule after commit 7327b0564c (a sequence, a route
distinguisher), the two-block merge that already keeps inline entries,
`pairedListKey`, and the reasons for the "None" survivors. The repair adds
one departure from the decision row's words (the route distinguisher, first
item of "Documents departed from") and one small fix in the merge loop the
design already changes (AC-13). The design owes a fresh verdict from a judge
that did not write it, then Thomas's approval from his terminal.
`plan/release/fixes/spec-update-block-name-is-the-list-key.md` changes the
same admission functions; whichever of the two is implemented second re-reads
them first.

**State (2026-12-08).** A second design judge refused the revision of
2026-12-07 (digest 19dfbda830ee): AC-13 did not say what the merge does when
an incoming inline route is told apart from none of several held routes, and
its later-block-replaces rule departed from a page sentence without saying
so. The main session has since decided the merge of a container written in
two blocks, for every list: a list entry repeated under a held key across two
blocks is refused, as one block refuses it; two inline entries that differ in
`path-information` or in their route distinguisher are both kept; a
`ze:ordered` sequence keeps its repeats (RFC 7950 Section 7.8.2: the key
values "uniquely identify a list entry"). That rule is owned by
`plan/release/fixes/spec-config-yang-accepted-input-correctness.md`, its
AC-16, which also rewrites the page sentence on two blocks. This revision
removes every merge behaviour of this spec's own: the later-block-wins rule
it preserved, the widened comparison and the replacement of the former
AC-13, and the departure from that page sentence. What stays is this spec's
subject at the merge: the refusal AC-16 adds says which entry is deactivated
and names the entries it repeats (AC-12, AC-13). The new AC-13 settles which
entries a refusal names when the entry being read is told apart from none of
several held entries, in one block and across two.

**State (2026-12-08, later).** Aligned with the final text of AC-16 of
`spec-config-yang-accepted-input-correctness` (commit c8cd4557a2): the
landing order in `Depends` is that spec's (AC-1, AC-2 and AC-11 before AC-16
or with it, AC-12 and the two-block case of AC-13 with it); AC-12 names
AC-16's fourth Task case among the pairs it words, and leaves its test to
AC-16; a refusal names both lines, as AC-16's does; the flex question is one
function the merge asks; and AC-13 says which refusal of several held entries
is this spec's and which is AC-16's. No behaviour of the merge is added here.
After the design judge's refusal of that spec (digest 5c044f6db324), one fix
rule holds in both specs: a refusal that carries several held entries names
the entry being read alone in its fix (AC-13 here for the deactivated case,
AC-16 there for the all-active case, in matching words), and with exactly one
held entry AC-1's and AC-12's fix and AC-16's stand. Integration Points no
longer says AC-16 names one stored entry or that the merge at HEAD compares
against every held entry.

**State (2026-12-08, third revision).** A design judge refused the revision
above (digest d108e8b71a39): the parsers' reworded refusal of two active
entries in one block had words and a fix in the design but no AC and no test,
so the one rule across one and two blocks was unproven. The main session
decided one rule everywhere: AC-1 now covers one held entry with both active,
and AC-13 several held entries all active in one block, each with its words,
its fix and a test (`TestParserRefusesActiveRepeatInOneBlock`,
`TestRefusalNamesEveryRepeatedEntryInWrittenOrder`), so the one-block refusal
AC-16 of `spec-config-yang-accepted-input-correctness` matches is pinned
here. Two active inline routes, one held, get one fix in one block and across
two. `Depends` states that this spec lands before
`spec-update-block-name-is-the-list-key`.

**State (2026-12-08, fourth revision).** A design judge refused the third
revision (digest 534a660a0fed, finding F-8): the fix AC-1 gave two active
inline routes ("give one a path-information or a route distinguisher that
tells it apart from the other") does not end the refusal for two plain
routes, because `allowsDuplicateInlineListEntry` tells two routes apart only
when both carry the value and the two differ. AC-1, its presentation and
`TestParserRefusesActiveRepeatInOneBlock` now give, in the words AC-16 of
`spec-config-yang-accepted-input-correctness` uses, "give the two routes
different `path-information` values, or different route distinguishers, each
route carrying one", and the test asserts it on two routes that carry
neither. The several-held fix of AC-13 is unchanged.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress. -->

### Architecture Docs
- [ ] `docs/architecture/config/syntax.md`, `## Design decisions`, the row of 2026-12-05 on a deactivated list entry
  → Decision: the rule this spec implements, and what it forbids: the pair, a generated key for it, and any translation of a refusal from one key to another.
- [ ] `docs/architecture/config/syntax.md`, "Entries written under one key"
  → Constraint: the tree keeps the key as written beside a generated storage key for a repeat, in the hierarchical form, in the set form (the `!list-key` record line) and in the lowered map (the `!list-key` field). The four by-design cases of its table keep all of that. Its first case, "either entry is deactivated", is the one the ruling removes; the page's body is changed by the implementation.
- [ ] `docs/architecture/config/syntax.md`, "Inactive prefix (deactivate / activate)"
  → Constraint: any structural statement can be deactivated, and a deactivated node stays in the file and is pruned before a consumer reads the tree.
- [ ] `docs/guide/config-editor.md`, "Editor Commands" - the paragraph on what `commit verify` judges
  → Constraint: a fix line is a command the operator can type where they are. The sentences on `peer edge#1` describe the pair and are rewritten.
- [ ] `docs/architecture/cli/error-surface.md`, "The operator error" and "A fix is framed for where the operator types it"
  → Constraint: a refusal renders a problem, why it matters and a fix, the fix alone on the last line; an editor fix is written for the operator's position.
- [ ] `ai/rules/user-facing-errors.md`
  → Constraint: the refusal names what the operator wrote, and its fix is exact.
- [ ] `ai/rules/no-layering.md`
  → Constraint: what served only the pair is deleted, never kept beside the rule.
- [ ] `ai/doors/config-yang.md`, "Boundaries"
  → Constraint: config text changes through a parsed tree or `set` lines only, so the two parsers are the doors every text passes.
- [ ] `ai/doors/api-surfaces.md`, "Where it sits"
  → Constraint: config edits from the web editor and from the REST and gRPC config sessions go through the config editor, and gNMI Set goes through a config session manager.

**Key insights:**
- A second entry under one written key is stored in two places only: where the tree adds an entry under a key already taken, and where the set parser files a record line. Every other writer adds an entry under a free key, returns the entry a key holds, or refuses a held key.
- The pair is admitted by one clause in each of three judges: the hierarchical parser for a list, the same parser for an inline list, and the set parser's judgement of a record line. Remove the clause and each list's own rule is the only admission left.
- Two more places take a file that writes the pair, and neither asks today: the named blocks of a flex container, which only the ExaBGP migration schema declares, keep both blocks, and the merge of a container written in two blocks keeps the later entry and drops the earlier one, or, in an inline list whose rule tells the two apart, keeps both. The decision row says the parser refuses such a file. The named blocks refuse the pair here (AC-11) and keep two active blocks. The merge refuses every repeat its list's rule does not admit under AC-16 of `spec-config-yang-accepted-input-correctness`, the pair included once this spec deletes the clause on deactivation; this spec words that refusal and changes nothing else in the merge.
- A refusal names the entries the entry being read repeats in the order they were written, never in the order a Go map yields them: the parser's loop over the held entries ranges over a map today, so a text with several held entries under one key would get a different refusal from run to run (AC-13).
- The generated key, the written-key record and the re-keying on prune are not twin machinery: `update` blocks and `nlri` lines use them every day. Only the editor's translation and the completion view's displacement served the pair alone.
- Once no pair exists, the active configuration and the candidate store every entry of a list that admits no repeat under the same key, so a refusal made from the active configuration already names the entry the operator reaches.

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-05, by the Read tool, the ranges that hold the symbols named)
- [ ] `internal/component/config/parser_list.go` - `addParsedListEntry`, `allowsDuplicateParsedListEntries`: a second entry under a key is admitted when the list's rule admits it, when the incoming entry is deactivated, or when the held one is
- [ ] `internal/component/config/parser_freeform.go` - `addParsedInlineListEntry`, `allowsDuplicateInlineListEntry`: the same three admissions for an inline list. Its own rule (re-read 2026-12-07, after commit 7327b0564c) admits a second entry in three cases: the inline list is declared a sequence (`node.Ordered`); the two entries both carry `path-information` and differ in it; the two entries both carry a route distinguisher (`rd` or `route-distinguisher`, read by `inlineRouteRD`) and differ in it. `parseFlex`, `parseFlexValue`: a named block of a flex container is stored with no question about a held name
- [ ] `internal/component/config/list_repeat.go` (whole) - `listKeyRecord`, `inlineListKeyRecord`, `declaredRepeat.refusal`, `refuseUnadmittedRepeats`, `recordListRepeat`, `EnsureListRepeat`: the set parser files a record line's entry at once and judges it when the text is read; the judgement lets a repeat through when either entry is deactivated, and the fix line of its refusal is the `inactive` line that makes a pair
- [ ] `internal/component/config/tree.go` - `AddListEntry`, `ListEntryKey`, `promoteListRepeats`, `mergeFrom`, `RenameListEntry`, `CopyListEntry`, `listEntryTakenLocked`: the generated key, the written-key record, the re-keying after a removal, the merge of a container written in two blocks, and the refusal of a rename or copy onto a held key. The merge at HEAD (re-read 2026-12-07, lines 797 to 830, after commit 7327b0564c): `keepsRepeatedEntries` answers the sequence declaration of a list node, a flex node and an inline list node, and a sequence keeps every entry of both blocks. In any other list the incoming entry is matched by its storage key. When the earlier block holds an entry under that storage key with the same written key, and the list is an inline list, the merge asks `allowsDuplicateInlineListEntry` of that one held entry and the incoming one: when the list's rule tells them apart, both are kept, the incoming one under a generated key. Otherwise the incoming entry replaces the held one, deactivated or not
- [ ] `internal/component/config/yang_schema.go` - `yangToInlineListWithKey`: `ze:syntax "inline-list"` becomes an `InlineListNode`, which takes `ze:ordered` (`getOrderedExtension`); `internal/exabgp/migration/yang/exabgp.yang` - `static { route }` is declared so
- [ ] `internal/component/cli/model_commands_edit.go` - `listEntryMove`: frames a value refusal of the destination key, and wraps any other error of the rename or copy as `<verb> failed: %w`
- [ ] `internal/component/config/prune.go` - `PruneInactive`, `pruneNode`: removes deactivated entries, then stores a survivor under its written key when that key is free
- [ ] `internal/component/config/parser.go` - the two calls of `Tree.MergeContainer`, for a container block and for a child written inline
- [ ] `internal/component/config/relocated.go` - `ApplyRelocations`: it refuses a list entry configured under both positions before it merges
- [ ] `internal/component/config/plugin_map.go` (whole) - `TreeFromPluginMap`: it restores the written key of a repeat and the deactivation of leaf-list members, and marks no entry inactive
- [ ] `internal/component/cli/validated_span.go` - `Editor.validatedSpanAt`, `validatedSpan.positions`, `readBackWalk.entry`, `readBackWalk.pairedListKey`: entries of the candidate and of the text read back pair by place in the printed order, never by storage key. The doc comment of `pairedListKey` gives two entries written `peer edge`, the survivor held as `edge#1`, as its example
- [ ] `internal/component/config/list_key.go` - `EnsureListEntry`, `ListPathStep`: a path that names a key the list holds returns that entry, and creates one only under a free key
- [ ] `internal/component/config/yang/validator.go` - the list step of `walkTree`: an entry is spelled `name[key]` in a refusal's path
- [ ] `internal/component/config/infra/bgp.go` - `BGPPeerRefusal`: the peer, the reason and the setting that ends the refusal
- [ ] `internal/component/cli/validator.go` - `activeTree`, `sectionErrors`, `bgpPeerErrors`, `engineRefusalIssue`, `activePeer`, `validatePeer`, `peerIssue`, `candidateRefusal`: the editor judges a pruned clone and translates keys back to the candidate
- [ ] `internal/component/cli/validator_candidate_keys.go` (whole) - `candidateKeys`, `entryAddress`, `recordCandidateKeys`, `candidatePath`
- [ ] `internal/component/cli/completer.go` - `completion.data`, `activateLeafBlocks`, `yieldRepeats`
- [ ] `internal/component/cli/editor_commands.go` - the list step of `walkOrCreate`, the entry creation behind `CreateEntry`, `holdsRepeat`, `DeactivatePath`, `ActivatePath`: both toggles change the flag of the entry the path reaches and nothing else; `Editor.RenameListEntry`, `Editor.CopyListEntry`: each hands the destination key to the tree, which refuses a held one, or to the session's write-through
- [ ] `internal/component/cli/editor_walk.go` - `walkOrCreateTreeLike`, `repeatIn`
- [ ] `internal/component/cli/editor_discard_path.go` (whole) - `DiscardPath`, `restoreList`
- [ ] `internal/component/cli/editor_load.go` - `loadNodeState`: a loaded entry toggles the flag of the entry its key holds
- [ ] `internal/component/cli/fix_frame.go` - `FixCommand`, `FrameFix`
- [ ] `internal/component/web/editor.go` - `EditorManager.CreateEntry`, `SetValue`, `RenameListEntry`, `CopyListEntry`: each calls the user's editor. The rename form's handler calls the manager; no web handler that calls the manager's copy was found by search
- [ ] `internal/component/api/config_session.go` - `ConfigSessionManager.Set`, `SetSegments`, `DeleteSegments`: each calls the session's editor
- [ ] `internal/component/gnmi/set.go` - the update of a Set calls `SetSegments` of the session manager
- [ ] `internal/component/config/cli/cmd_set.go` - `ze config set` opens the file as an editor and saves through it
- [ ] `internal/component/bgp/yang/ze-bgp-conf.yang` - the `update-block` grouping: the keyless `update` list with its display key, and the `nlri` list
- [ ] `internal/component/bgp/config/bgp_routes.go` - the route refusals of an `update` block: they name a family or `update block`, in words
- [ ] `internal/component/bgp/plugins/watchdog/config.go` - the watchdog's refusals of an `update` block: they name the peer and the watchdog
- [ ] `internal/component/bgp/config/peers.go` - the chain-name context, the connection-mode check, `dynamicGroupsFromTree`, `patchRoutes`, `patchStaticRoutes`: each prints `peer <name>` from the settings' name
- [ ] `internal/component/bgp/config/library_chains.go` - `compileLibraryChains`: the same context
- [ ] `internal/component/bgp/config/filter_insertion.go` - `insertionHolds`, `requiredInsertionRefusal`: `peer <name>: ...`
- [ ] `internal/component/bgp/config/flowspec_binding.go` - `hasFlowSpecFamily`: `peer <name>: ...`
- [ ] `internal/component/bgp/config/statement_checks.go` - `peerOrGroupLabel`
- [ ] `internal/component/bgp/reactor/config.go` - `peerRefusal`, `groupTemplateError`: the template parser is handed the group's name, and its refusal is rebuilt as `peer <group>: <reason>`

Seen by search, not by the Read tool (2026-12-05): the `gopls references` of
`AddListEntry`, `EnsureListRepeat`, `RestoreListEntry` and `recordListRepeat`;
`editorReportsSectionFailure`; `errListEntryExists`; the session's
write-through of a rename and of a copy, which call the tree's
`RenameListEntry` and `CopyListEntry`; the three lowerings `ToMap`,
`ToPluginMap` and `ToRunningMap`.

**Where a second entry under one key can be stored.** From the references of
the two storing functions.

| Writer | What it does with a key the list holds | Can it make the pair |
|--------|----------------------------------------|----------------------|
| `addParsedListEntry`, `addParsedInlineListEntry` (the hierarchical parser) | Admits by the list's rule, or when either entry is deactivated; the tree then generates the key | Yes: the clause on deactivation |
| `listKeyRecord`, `inlineListKeyRecord`, then `declaredRepeat.refusal` (the set parser) | Files the record line's entry under the generated key it names; lets it stand when either entry is deactivated | Yes: the same clause |
| `EnsureListEntry`, and the inline-list steps of `walkOrCreate` and `walkOrCreateTreeLike` (every `set` and every entry creation, in the editor and in the set parser) | Returns the entry the key holds | No |
| `Tree.RenameListEntry`, `Tree.CopyListEntry` | Refuses: `<key> already exists in <list>: delete it first` | No |
| `DeactivatePath`, `ActivatePath`, `loadNodeState` | Change a flag | No |
| `EnsureListRepeat` from `walkOrCreateTreeLike` (a session's change tree) | Mirrors a repeat the working tree already holds | Only a pair the working tree holds |
| `restoreList`, `Tree.RestoreListEntry` (`discard`) | Put back what the committed text holds, which the hierarchical parser read | Only a pair the committed text holds |
| `Tree.mergeFrom` (a container written in two blocks), reached through `Tree.MergeContainer` from the hierarchical parser, from `ApplyRelocations` and from the ExaBGP migration | In a list that is no sequence, the later block's entry replaces the earlier one stored under the same storage key, whether either is deactivated or not, unless that storage key holds an entry written under another key (a repeat stored under a generated key beside an entry written with that spelling, `hop "x#1"` beside a second `hop x`): then both are kept, as two entries. An inline list is the exception since commit 7327b0564c: when its own rule tells the incoming entry from the one held under that storage key (a differing `path-information` or route distinguisher), both are kept. The merge compares the incoming entry with that one held entry only, never with a repeat the earlier block holds under a generated key | Yes and no. `bgp { inactive: peer edge { } }` then `bgp { peer edge { } }` is accepted, and the deactivated peer is dropped: no pair is left, but the file wrote one. Under the ExaBGP migration schema, `static { inactive: route 10.0.0.0/8 next-hop 192.0.2.1; }` then `static { route 10.0.0.0/8 next-hop 192.0.2.1; }` is accepted the same way. The inline list can also keep a pair: an earlier block with `inactive: route 10.0.0.0/8 path-information 2 ...` and a later block with the same prefix under `path-information 1` then `path-information 2` ends with the deactivated route and an active route of the same `path-information`, because the later block's second route is compared only with the entry the merge has just added under its storage key. Once AC-2 makes the parser refuse the pair written in one block, the two-block form would be its only way in |
| `parseFlexValue` and the sequence branch of `parseFlex` (a named block of a flex container, and a nameless block of one declared a sequence) | Store the block with no question about a held name: two named blocks under one name are both kept, active or not | Yes, in the ExaBGP migration schema only: no module of Ze's own schema declares a flex container (search). The set parser creates a flex entry only under a free name (`ensureFlexListEntry`) |
| `TreeFromPluginMap`, through `setListEntryKeyLocked` | Restores the written key of an entry a delivered map carries under a generated key | No: it marks no entry inactive, and a delivered map is lowered from the active configuration, which holds no deactivated entry |
| The ExaBGP migration: `overlayNeighbor` (read), and its other entry writers (seen by search, not read) | The overlay adds each list entry of a neighbor after its template's, under a key the template used too, and the tree generates the key. No file of the migration sets an entry inactive (search), and no file ExaBGP accepts carries a deactivated statement | No, on real input: neither side can be deactivated |

The web forms, a REST or gRPC configuration session and a gNMI Set hold an
editor and call it, so they are the third and fourth rows.

**The lists that hold several entries under one key by design.** In Ze's own
schema they are the keyless `update` list, by its display key, and the `nlri`
list, whose only child is its `content` leaf. Both sit in the `update-block`
grouping, which holds no reference, no required field and no mandatory leaf. A
list declared a sequence (`ze:ordered`) and an inline list exist in the
ExaBGP migration schema only: no module of Ze's own schema declares
`ze:syntax "inline-list"` (`grep -rn 'inline-list' --include='*.yang'`,
2026-12-07, hits outside `exabgp.yang` are the extension's own definition).

An inline list holds several entries under one key in three ways, all three
answered by `allowsDuplicateInlineListEntry`:

| The inline list's rule | Example | In the decision row's list |
|------------------------|---------|----------------------------|
| It is declared a sequence (`ze:ordered`) | none today: no inline list of `exabgp.yang` carries the declaration (its `ze:ordered` lines are two leaves, the `api` list, and the `l2vpn` and `flow` lists) | Yes: "a list the schema declares a sequence" |
| The two entries both carry `path-information` and differ in it | two ADD-PATH routes under one prefix | Yes |
| The two entries both carry a route distinguisher and differ in it | `route 10.0.0.0/8 rd 65000:1 ...` and `route 10.0.0.0/8 rd 65000:2 ...`, two VPN routes under one prefix | No: commit 7327b0564c added it on 2026-12-06, the day after the row was written |

This design treats the third as it treats the second: two routes that differ
in their route distinguisher are two entries by the list's own rule,
deactivated or not ("Documents departed from", first item).

**Who can name an entry by a key the candidate does not hold.** Pruning still
re-keys one kind of entry once the pair is gone: an active `update` block or
`nlri` line written after a deactivated one under the same key. The editor's
path translation has four callers, and none carries such an entry:

| Caller | Why no by-design entry reaches it |
|--------|-----------------------------------|
| The required-field warnings of the sections other than `bgp` | The `bgp` section is taken out of what they read, and the by-design lists are under `bgp` only |
| `candidateRefusal`, for a failure of the section walk | For the `bgp` section the editor reports a reference failure only, and the `update-block` grouping holds no reference |
| `peerIssue`, for a field under a peer | The field path comes from the YANG walk, which spells a list step `name[key]`; the translation does not follow that word and stops |
| `engineRefusalIssue` through `activePeer`, and the duplicate-address check | They translate a peer's or a group's key only |

The BGP route producers name a family or `update block` in words, with no key
path and no fix line.

**A dynamic group is named as a peer.** The settings of a dynamic group carry
the group's name as their name. `peerOrGroupLabel` tells the two apart and
answers `group <name>`; the connection-mode check, the chain contexts, the
route patches, the filter-insertion refusals and the family check print
`peer <name>` from the settings' name instead. The template parser's refusal
is rebuilt as `peer <group>: <reason>` and wrapped as `bgp/group <group>:`, so
it reads `bgp/group ix: peer ix: <reason>`. No `peer ix` exists for the
operator to reach.

**Behavior to preserve:**
- The four by-design cases of "Entries written under one key": their parse, their printed forms, the `!list-key` record of the set form and of the lowered map, the generated storage key, and the re-keying of a survivor on prune. A deactivated entry among them stays legal.
- A deactivated entry with a key of its own (`inactive: peer scratch`), a deactivated leaf, container and leaf-list member.
- The merge of a container written in two blocks, as AC-16 of `spec-config-yang-accepted-input-correctness` leaves it: which entries it keeps and which it refuses is that AC's, and this spec changes only the words of its refusal (AC-12, AC-13). This spec carries no merge rule of its own, and no test of this spec asserts what the merge does with two active entries.
- An inline list's own rule, whole: a sequence, a differing `path-information`, a differing route distinguisher. A deactivated entry among entries the rule tells apart stays legal, in one block and across two.
- Two active named blocks of a flex container under one name: the parser keeps both. ExaBGP has no syntax that deactivates a statement (`docs/architecture/exabgp-bridge.md`, `## Facts`, row of 2026-12-05), so the refusals of AC-2, AC-11 and the inline and flex cases of AC-12 cannot fire on a file ExaBGP accepts. They fire on an ExaBGP file edited by hand with Ze's `inactive:` prefix, which Ze's reader of that file accepts because it is Ze's own parser.
- A nested pair across two blocks: `bgp { group g { inactive: peer a { } } }` then `bgp { group g { peer a { } } }`. AC-16 refuses the repeated `group g` itself, two active entries, in its own words, so the two peers are never entries of one list in the tree and no pair results. Its fix, written once in one block, leaves `inactive: peer a` beside `peer a`, which AC-1 then refuses with its own fix. This spec adds no refusal of its own there.
- The ExaBGP migration's overlay of a template and its neighbor (`overlayNeighbor`). It merges their blocks through `Tree.MergeContainer`, so AC-16's refusal, worded by AC-12, reaches it; no input ExaBGP accepts holds a deactivated entry, so it cannot fire there. On a hand-edited file it would read `neighbor <address>: inherit <templates>:` followed by the merge's refusal, whose "two blocks" are then the template's block and the neighbor's. The overlay also adds every list entry of the upper layer after the lower layer's, under a held key too, as ExaBGP unions them; that stays.
- The fix line of a peer refusal that names its setting (`infra.BGPPeerRefusal`): `set bgp [group <g>] peer <p> <setting> <value>`.
- Every message of a configuration that holds no pair, byte for byte, except the two this spec rewords, the duplicate-key refusal of the parsers and the held-key refusal of `rename` and `copy`, and except the label of a dynamic group.

**Behavior to change:**
- A deactivated entry and another entry under one key, in a list whose own rule admits no repeat, is refused by both parsers, whichever of the two is deactivated and in either order.
- The same pair written as two named blocks of a flex container that is no sequence is refused. Two active named blocks stay as today.
- The same pair written across two blocks of one container is refused when the blocks are merged, by the refusal AC-16 of `spec-config-yang-accepted-input-correctness` adds for every repeat the list's rule does not admit. This spec deletes the clause on deactivation that would otherwise admit the pair, and words that refusal: it says which entry is deactivated, and its fix deletes the deactivated entry or renames one (AC-12).
- The refusal names the list, the key, both entries with their lines where the reader holds them, which one is deactivated, and the fix.
- The parsers' refusal of two active entries under one key, in one block, is reworded by the same rule: both lines, no word on deactivation, and the fix of AC-1 for two active entries, or of AC-13 when the entry being read repeats several held entries. Today it reads `duplicate list key for <list>: <key>` on the later line alone.
- When the entry being read is told apart from none of several entries the list holds under its key, the refusal names every one of them, in the order written, and its fix names the entry being read, the one edit that ends the refusal in one step (AC-13). Today the parser's refusal names the key alone, and its loop over the held entries runs in map order.
- `rename` and `copy` onto a key a deactivated entry holds keep refusing, and the refusal says the holder is deactivated and gives the command that removes it.
- The editor names every entry by the key the operator wrote, and holds no key translation. The completion view no longer marks the siblings of an entry inactive.
- A refusal about a dynamic group names it `group <name>`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Admission of a second entry under a key, hierarchical form | `addParsedListEntry`, `allowsDuplicateParsedListEntries` (`internal/component/config/parser_list.go`); `addParsedInlineListEntry`, `allowsDuplicateInlineListEntry` (`parser_freeform.go`) | Admits the entry when the list's own rule admits it, or when either entry is deactivated; refuses otherwise as `duplicate list key for <list>: <key>` | replaces: the clause on deactivation is deleted, so the list's own rule is the only admission. `allowsDuplicateInlineListEntry` stays as commit 7327b0564c left it: a sequence, a differing `path-information`, a differing route distinguisher. The refusal is reworded to name both entries and the fix |
| Admission of a repeat, set form | `listKeyRecord`, `inlineListKeyRecord`, `declaredRepeat.refusal`, `refuseUnadmittedRepeats` (`internal/component/config/list_repeat.go`) | Files a record line's entry, and judges it once the text is read: a repeat stands when either entry is deactivated or the list's rule admits it. The fix of its refusal is an `inactive` line | replaces: the two passes on deactivation are deleted, and the fix that deactivates one entry with them. The judgement stays at the end of the text, because a later line can delete either entry or set the `path-information` that tells two inline entries apart |
| Generated storage key and written-key record | `Tree.AddListEntry`, `Tree.ListEntryKey`, `Tree.recordListRepeat` (`internal/component/config/tree.go`, `list_repeat.go`) | Stores a second entry under `key#N` and records the key it was written under | does not apply: the by-design lists use it every day. It stays whole |
| The `!list-key` record | `writeListKeyRecord` and the set-form writers; `ToPluginMap`, `TreeFromPluginMap`, `configvalue.EntryKey` (`docs/architecture/config/syntax.md`, "Entries written under one key") | Carries the written key of a repeat through the set form and through the lowered map | does not apply: same reason. No field is added or removed |
| Re-keying on prune | `PruneInactive`, `Tree.promoteListRepeats` (`internal/component/config/prune.go`, `tree.go`) | After deactivated entries are removed, stores a survivor under its written key when that key is free | does not apply: it still serves an `update` block or an `nlri` line written after a deactivated one. Its comments, which give the pair as the example, are rewritten |
| Editor key translation | `candidateKeys`, `entryAddress`, `recordCandidateKeys`, `candidatePath` (`internal/component/cli/validator_candidate_keys.go`); `candidateRefusal`, `activePeer` and the readdressing in `engineRefusalIssue` (`validator.go`) | Records where each entry sat before pruning, and rewrites the keys of a refusal's path, of a peer and of a group to the candidate's | replaces: deleted. With one entry under a key, the active configuration and the candidate name every such entry alike, and no caller carries a by-design entry ("Who can name an entry by a key the candidate does not hold") |
| Typed peer refusal and its fix | `infra.BGPPeerRefusal` (`internal/component/config/infra/bgp.go`), `engineRefusalIssue` (`internal/component/cli/validator.go`) | Names the refused peer and the setting that ends the refusal; the editor writes `set bgp [group <g>] peer <p> <setting> <value>` | does not apply: the fix is not twin machinery. It is built from the peer's own key and its group, which the editor still finds by name. The type's comment, which explains it by the pair, is rewritten |
| Completion view of a deactivated block | `completion.data`, `activateLeafBlocks`, `yieldRepeats` (`internal/component/cli/completer.go`) | Activates the blocks around the cursor in a clone, marks every other entry written under the same key inactive, prunes, and rewrites the path to the keys pruning left | replaces in part: `yieldRepeats` is deleted. In a list that admits no repeat it finds nothing, and in a by-design list it hides entries a commit keeps. The rewrite of the path stays, because pruning can still re-key a by-design entry |
| Held-key refusal of rename and copy | `Tree.RenameListEntry`, `Tree.CopyListEntry`, `listEntryTakenLocked`, `errListEntryExists` (`internal/component/config/tree.go`) | Refuses a destination key the list holds: `<key> already exists in <list>: delete it first` | extends: this is the editor door of the ruling, and it already refuses. The refusal gains the holder's state and an exact fix |
| Entry creation by path | `EnsureListEntry`, `ListPathStep` (`internal/component/config/list_key.go`) | Returns the entry a key holds, and creates one only under a free key | does not apply: it is why a `set` cannot make a pair. A test pins it at every door |
| Session doors that hold an editor | `EditorManager` (`internal/component/web/editor.go`), `ConfigSessionManager` (`internal/component/api/config_session.go`), the gNMI Set (`internal/component/gnmi/set.go`); `ai/doors/api-surfaces.md`, "Where it sits" | Each hands a set, a delete, an entry creation, a rename or a copy to the editor it holds | does not apply: no door builds an entry itself, so none needs a rule of its own. Each gets a test |
| Mirror of a repeat in a change file | `walkOrCreateChange`, `EnsureListRepeat`, `repeatIn` (`internal/component/cli/editor_walk.go`) | Files in the session's change tree an entry the working tree holds as a repeat | does not apply: it mirrors, and the working tree holds by-design repeats only |
| Restore on discard | `Tree.RestoreListEntry`, `restoreList` (`internal/component/cli/editor_discard_path.go`) | Puts back the entries of the committed text | does not apply: the committed text is read by the hierarchical parser |
| Merge of a container written in two blocks | `Tree.MergeContainer`, `Tree.mergeFrom`, `keepsRepeatedEntries` (`internal/component/config/tree.go`); it already refuses one merge, a deactivated member an ordered leaf-list repeats (`checkMergedRepeatsLocked`) | In a list that is no sequence, the later block's entry replaces the one the earlier block stores under the same storage key, deactivated or not. `keepsRepeatedEntries` answers the sequence declaration of a list, a flex node and an inline list. For an inline list that is no sequence the merge already calls `allowsDuplicateInlineListEntry` on the held entry and the incoming one, and keeps both when the rule tells them apart | does not apply, except for the words of a refusal: AC-16 of `spec-config-yang-accepted-input-correctness` owns what the merge keeps and refuses (it asks the block parser's question against every entry written under the key, deletes the replacement, and refuses a repeat the list's rule does not admit). Once this spec deletes the clause on deactivation, that question refuses the pair too. This spec words AC-16's refusal where either entry is deactivated, and names the entries it repeats in written order (A-10, AC-12, AC-13) |
| Named blocks of a flex container | `parseFlex`, `parseFlexValue` (`internal/component/config/parser_freeform.go`); `docs/architecture/config/syntax.md`, "Entries written under one key" | Stores every named block, and every nameless block of a sequence, with no question about a held name | extends: a named block under a name another block holds is refused when either is deactivated and the container is no sequence. Two active named blocks, and a sequence, are stored as today |
| Place of an entry in the text read back | `readBackWalk.entry`, `readBackWalk.pairedListKey` (`internal/component/cli/validated_span.go`); `docs/architecture/config/syntax.md`, "Container (block)" | Matches a view's rows to the validated text by an entry's place in the printed order, never by its storage key | does not apply: a by-design entry can still be stored under a generated key in the candidate and under its written key in the text read back, so `pairedListKey` stays as it is. Its doc comment and the page give the same example, two entries written `peer edge` with the survivor held as `edge#1`, a pair that can no longer exist: both are rewritten to a by-design list (two `update` blocks) |
| Operator error | `internal/core/opererr`; `docs/architecture/cli/error-surface.md`, "The operator error" | Renders a problem, why it matters and a fix on three lines | extends: the two reworded refusals are operator errors |
| Editor fix command | `cli.FixCommand`, `cli.FrameFix` (`internal/component/cli/fix_frame.go`) | Writes a proposed command for the operator's position, once for every editor surface | extends: the fix of the held-key refusal is written by it |
| Label of peer settings | `peerOrGroupLabel` (`internal/component/bgp/config/statement_checks.go`) | Answers `group <g>` for a dynamic group and `peer <p>` otherwise | extends: every producer that prints the settings' name as `peer <name>` uses it, so a dynamic group is named as the operator addresses it |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A deactivated list entry never shares its key with another entry of the same list. Every entry is addressed by the key the operator wrote, so a refusal, a fix line and a typed path all name it the same way. The parser refuses a file that writes `inactive: peer edge { }` beside `peer edge { }`, and the editor and every other door refuse the command that would create such a pair, naming both entries and the fix (rename one, or delete the deactivated one). The lists that hold several entries under one key by design keep doing so: a list the schema declares a sequence (`ze:ordered`), a keyless list with a display key, a list whose only child is its `content` leaf, and an inline list whose entries differ in `path-information`. Repeated members of a leaf-list are values, not entries, and keep their own rule. Thomas, shown that two entries under one key need generated addresses (`edge#1`) that no operator wrote, ruled (voice-transcribed): "we should simply forbid to have an inactive peer (or other key) with the same name as an active key", and, on two deactivated entries under one key: "how can you have two inactive peer with the same name if you could not have the active name to make inactive"" | departs | The decision this spec implements, in everything but one case. Both parsers refuse the pair, in a list, in an inline list, in the named blocks of a flex container and across two blocks of one container. No command creates one, the editor's key translation is deleted, and the four by-design cases the row names are left as they are; an inline list declared a sequence is the row's first case. The one departure: the row's list of by-design cases names an inline list whose entries differ in `path-information` and no other inline case, and its "It forbids" cell covers "any other list". Since commit 7327b0564c, of the day after the row, an inline list also holds two entries that differ in their route distinguisher. This design admits a deactivated route beside a route of another route distinguisher, as it admits one beside a route of another `path-information`. Presented under "Documents departed from", first item |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "The short form at the edge of the tree is a screen display only" | agrees | No printer changes. A refused text prints nothing |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No printer changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A validation hint whose line is the line that opens a context" | agrees | The editor still places a peer's hint on the line that opens the peer. It finds that line by the peer's key alone, since no second block carries the key |
| `docs/architecture/config/syntax.md` | Entries written under one key | `internal/component/config` | "Either entry is deactivated, in any list, in either order" | departs | The decision row above removes this case. Presented under "Documents departed from"; the section's body is rewritten by the implementation |
| `docs/architecture/config/syntax.md` | Entries written under one key | `internal/component/config` | "Its named blocks (`vpls site5 { }`) are always entries." | departs | A named block under a name another block holds is refused when either is deactivated and the container is no sequence (AC-11). Two active named blocks are still two entries. Presented under "Documents departed from" |
| `docs/architecture/config/syntax.md` | Entries written under one key | `internal/component/config` | "so a deactivated entry and an active one written under one key read back as two entries" | departs | The set form's row on how a repeat is read back. With no pair, the set parser refuses a record line that files a deactivated entry and another under one key in a list that admits no repeat (AC-3); the sentence holds for the by-design lists only. Presented under "Documents departed from" |
| `docs/architecture/config/syntax.md` | Entries written under one key | `internal/component/config` | "active entry written beside a deactivated one is its key's only entry there," | departs | The paragraph on the active configuration. Its first sentence, that the active configuration holds no deactivated entry, stays. Its example, an active entry written beside a deactivated one under the same key, exists only in a by-design list once the pair is refused. Presented under "Documents departed from" |
| `docs/architecture/config/syntax.md` | Entries written under one key | `internal/component/config` | "A later one is stored under a generated key, the written key followed by `#N` with the first free N" | agrees | The design relies on it for the four by-design cases, and changes nothing of it |
| `docs/architecture/cli/error-surface.md` | The operator error | `internal/component/cli` | "The fix is always the last line, so a layer that prepends context to line 1 never moves it." | agrees | Each reworded refusal has one fix line, last |
| `docs/architecture/cli/error-surface.md` | A fix is framed for where the operator types it | `internal/component/cli` | "`cli.FrameFix` writes it for the operator's position, once, for every editor surface" | agrees | The fix of the held-key refusal is a `cli.FixCommand` written by `FrameFix` |
| `docs/architecture/config/syntax.md` | Container (block) | `internal/component/config` | "two entries written `peer edge` the candidate can hold the survivor as" | departs | The rule the passage states stays: a view's rows are placed by an entry's place in the printed order, never by its storage key. Its example cannot exist any more, and the implementation rewrites it to a by-design list. Presented under "Documents departed from" |
| `docs/guide/config-editor.md` | Editor Commands | `internal/component/config/cli` | "the active `peer edge` written after `inactive: peer edge` is" | departs | The passage says a list entry written beside a deactivated one under the same key is judged under that key, and that the editor names it `peer edge#1`. With no pair, neither can happen. The sentence after it, that a plugin's own refusal names the entry as written, stays true. Presented under "Documents departed from" |
| `docs/guide/config-editor.md` | YANG Completion | `internal/component/config/cli` | "deactivated entry under the same name is offered under that name" | departs | No entry is written beside a deactivated one under the same name, so the clause is removed. The rest of the bullet stays: a deactivated entry is not offered, and the block the cursor is in counts as active. Presented under "Documents departed from" |
| `docs/architecture/config/yang-config-design.md` | Where a validator actually runs | `internal/component/config` | "never the generated key" | departs | The passage explains the editor's translation to the generated key. The translation is deleted. Presented under "Documents departed from" |
| `docs/architecture/config/yang-config-design.md` | Layer 4: The BGP peer pipeline | `internal/component/config` | "the peer by the key the candidate stores it under (`edge#1`), the one a typed" | departs | The editor no longer readdresses a peer refusal: the key the engine names is the key the candidate holds. The refusal type and the `set` fix of its setting stay as the passage says. Presented under "Documents departed from" |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/config` | "neither does the active configuration's copy of an entry written beside a deactivated one" | departs | The paragraph's rule for `!list-key` stays, and the `update` and `nlri` examples stay. Its final sentence gives an active entry written beside a deactivated one as an example of an entry delivered under its written key, which holds only in a by-design list once the pair is refused. Presented under "Documents departed from" |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The pipe wins: a command path names the subject and stops" | agrees | No command or pipe is added or changed |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A pipe operation works on the answer of the command before it" | agrees | No pipe operation is touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "reserve storage for its restart marker before it is needed" | agrees | The restart marker is not touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass setting or check is touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | No authentication path is touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No API route is touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | No dispatch or authorization is touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "A browser that presents no credential to the web UI" | agrees | The web editor is reached after login, as today |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The shared-secret authentication mode, and the leaf that holds its value, are both named" | agrees | No authentication leaf or message of those modes is touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | No listener rule is touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No listener rule is touched |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Restore is not touched. A saved configuration that holds the pair is refused when it is read, as any text is |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | Restore is not touched |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The data-plane verdict is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and" | agrees | That row is about a data-plane mismatch. The pair is refused by the parser, which every reader of a text calls, so its verdict is one too |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | No firewall verifier is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Every data-plane selector names the plane it programs" | agrees | No selector is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No authoring form changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "are BGP engine steps compiled into" | agrees | The built-in steps are not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Within an export chain, explicit next-hop sets" | agrees | No folding rule is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Explicit next-hop addresses in" | agrees | The import-chain refusal keeps its rule. For a dynamic group its message names `group <name>` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | No route handling is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Every automatic filter-chain member Ze inserts" | agrees | The implied-filter seam is not touched. The refusal of a declared insertion keeps its rule, and for a dynamic group names `group <name>` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Ze always starts. The configuration of one service never makes" | agrees | That row is about one service whose configuration cannot be served. The pair is a text the parser does not read: the design adds one case to the parser's existing duplicate-key refusal, and changes nothing in what the daemon does with a text that does not parse |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "is superseded for the start: ze starts, that feature stays off, and" | agrees | No start behavior is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | No boot rule is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "fails at boot, ze keeps only the management plane running" | agrees | No boot rule is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "reaches the peers without the reactor lock" | agrees | No reactor lock or subscriber is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Those reports keep their peers and their verdict. A dynamic group's refusal is still reported, under the label `group <name>` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No commit or retry behavior is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | A repeated member of a leaf-list is a value, not an entry, and keeps its own rule |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "modifies an existing config line (such as inserting automatic members into a" | agrees | The implied display is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Everything on the bus is a participant named by its configuration path." | agrees | A participant's path names a peer by the key the operator wrote, which is now the only key a peer has |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "list written on a participant replaces the destinations its messages have by registration" | agrees | No bus list changes meaning |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | No bus list changes meaning |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "A send and a receive allow-list of message names" | agrees | The allow-lists are not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "What is written on the participant and what is written in the" | agrees | The compile and its refusal of a disagreement are not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "The bus does not arbitrate between participants" | agrees | No arbitration is added |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | No display is touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI listener is touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | No distribution setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "check against it to prevent to use changed yang cache" | agrees | No schema or cache is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The interactive CLI and config editor follow shell key conventions" | agrees | No key handling changes |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config/cli` | "installs it on the running listener at that reload" | agrees | No listener or certificate is touched |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config/cli` | "An authorized operator can commit the first or a later version of a declared" | agrees | The fleet web editor is post-release and not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/config/cli` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | The pair is refused by the parser, with or without a declared external program. No verifier is added |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config/cli` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop suite is touched |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config/cli` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | No interop fixture is touched |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config/cli` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "Every engine operation names the message it carries or" | agrees | No engine operation and no field is added or changed. The `!list-key` field of a delivered map keeps its shape |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No delivery policy is touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "At boot, a plugin that only an optional dependency edge loads" | agrees | No load rule is touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener is touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The web and looking glass use the shared" | agrees | No certificate selection is touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "A certificate that cannot be presented never stops ze from starting." | agrees | No start behavior is touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | No listener is touched |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/config` | "The BGP RIB resolves next hops against directly connected networks without the operator writing a" | agrees | No RIB dependency is touched |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/config` | "For a declared device that has never connected, Thomas chose" | agrees | No alarm is touched |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named by calendar version with a two-digit year" | agrees | No release name is touched |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` | "The automatic update is for Linux only. The appliance is immutable infrastructure." | agrees | No update path is touched |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "The proposed alarm defaults apply together." | agrees | No fleet surface is touched |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "Thomas chose the following rule for Resource high at reconnect." | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "When a critical alarm becomes visible again after its cause clears" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "For Force complete on a staged rollout, Thomas chose" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "The post-release device page offers the same authorized alarm rows" | agrees | Not touched |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/reactor` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | No wire encoding is touched |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/reactor` | "A condition-flip rebuild of a direct row" | agrees | No route replay is touched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp/reactor` | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | That row is about refused routes. A configuration refusal is not counted there, before or after |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/reactor` | "The RIB owes no order between different prefixes it sends together" | agrees | No RIB output is touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "answers a route refresh the way ExaBGP does" | agrees | No refresh behavior is touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No endpoint form is touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP peer." | agrees | No setting is added on a peer |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "ExaBGP wrapper endpoints request" | agrees | No event transport is touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer whose answer changed" | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "link scope is published by the watch fan-out, the configuration reload and the establishment" | agrees | Not touched |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/reactor` | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | No graceful-restart leaf is touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No answer and no renderer is touched. The two reworded refusals are operator errors, not command answers |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "BGP peer `capabilities` and `statistics` views are declared command-owned pipe operations" | agrees | No `show bgp` command or pipe operation is touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No command is added. The fix of the held-key refusal is a configuration `delete` typed in the editor, the declarative path the row names |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | No RIB, MPLS or label path is touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | No process grant and no bus profile is touched |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "Do not build the fleet interface in ze by default" | agrees | No build tag and no fleet surface is touched. The web editor this spec tests is the ordinary `ze_web` editor |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell command and no CLI command is added or removed. The one fix this spec writes as a command is the editor's configuration `delete` of the entry holding a key, followed by the operator's `commit`, the configuration-editing path the row names |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Each operational subject owns one rich, logically nested data tree." | agrees | No operational subject, `show` command, depth or lazy collection is touched. The refusals this spec rewords are operator errors of the configuration readers and the editor, not the answer of a command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | No pipe command is added, renamed or removed, and no subcommand is added for a view |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | No renderer is touched. A refusal is rendered by the operator error on its three lines, which neither `\| text` nor `\| table` lays out, and no structured format changes |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/bgp/config` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | No OTC Attribute and no egress path is touched. The BGP producers this spec changes print a dynamic group's label in a refusal of its configuration, and none reads or writes a route's attributes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Keep the raw IP address as the map key and inject" | agrees | No `show bgp` answer, map key or pipe decoration is touched. The refusals this spec rewords are configuration errors, not keyed answers a pipe decorates |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Carry both fields with distinct meanings on all five commands" | agrees | No peer row of any `show bgp` command is touched. The dynamic group's label of AC-9 is in a configuration refusal (`group <name>` in place of `peer <name>`), not in a field of a peer row |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Nest `show bgp rib` path attributes under `attributes`" | agrees | No route payload and no pipe lookup is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The settings a client gives feature X" | agrees | No YANG node is added, moved or removed: the change is in the parsers' admission, the merge's refusal words, the editor and the BGP producers' labels |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BFD leaf or augment is touched. A BGP check that refuses a dynamic group names it `group <name>` whatever setting it refuses, and moves no leaf |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Standardize all BFD clients on the BGP form" | agrees | No BFD client grammar is touched. A refusal of the pair that names a `bfd` block refuses the text it was given and changes no form a client takes |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/reactor` | "Preserve LLGR_STALE on every further advertisement" | agrees | No community handling, egress path or config refusal of `community-remove` is touched; the BGP producers this spec changes print a dynamic group's label in a configuration refusal |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/reactor` | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | No GR egress filter or `send-community` path is touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A configuration text in the hierarchical form is read: the daemon's start and every reload, `ze config validate`, `ze config fmt`, `ze config set`, `ze config deactivate` and `ze config activate` on a file, the editor opening a file, the editor's `load`, a configuration upload, and the content a web or API commit validates.
- A text in the set form is read: an editor session's working content, a session commit, a draft, a session's change file.
- An editor command changes the tree: `set`, `delete`, `rename`, `copy`, `activate`, `deactivate`, `discard`, typed on SSH, in `ze config edit`, on the console and in the web terminal, or sent by the web forms, a REST or gRPC configuration session, and a gNMI Set.

### Transformation Path
1. The hierarchical parser reads an entry and asks whether the list already holds one written under the same key. It admits the entry only when the list's own rule admits a repeat: a sequence, a keyless list with a display key, a list whose only child is its `content` leaf, or an inline list that is declared a sequence or whose two entries differ in `path-information` or in their route distinguisher. Whether either entry is deactivated plays no part, in any of them.
2. Otherwise the parser refuses the text. The refusal names the list, the key, the line of the entry it is reading, the line of the entry the list holds, which of the two is deactivated when either is, and the fix. Two active entries get the same refusal with no word on deactivation (AC-1). Every reader of the hierarchical form calls this parser, so each of them answers the same refusal in its own frame.
2a. The parser reads a named block of a flex container that is no sequence. When a block under that name is held and either of the two is deactivated, it refuses the text with the refusal of step 2. Two active blocks are stored as today. The answer is one admission function beside `allowsDuplicateParsedListEntries` and `allowsDuplicateInlineListEntry`: `parseFlexValue` asks it, and AC-16's merge asks it for a flex container's named blocks ("the answer `parseFlexValue` gives"), so the merge code reads no deactivation itself. It is the only admission whose answer depends on deactivation, because the flex rule (keep two active blocks, refuse a deactivated one beside its name) is defined by it.
2b. The parser closes a container the tree already holds and merges the two blocks. What the merge keeps and what it refuses is AC-16 of `spec-config-yang-accepted-input-correctness`: it asks the block parser's question of step 1 against every entry written under the key, and refuses a repeat the list's rule does not admit. With the clause on deactivation deleted by step 1, that question refuses the pair: `bgp { inactive: peer edge { } }` then `bgp { peer edge { } }`, a flex container's deactivated named block and a block of the same name in the other block, and `static { inactive: route 10.0.0.0/8 next-hop 192.0.2.1; }` then `static { route 10.0.0.0/8 next-hop 192.0.2.1; }`. This spec words that refusal: beside the container written twice, which AC-16 names, it says which entry is deactivated, and its fix is step 2's (AC-12). When the incoming entry repeats several held entries, the refusal names each (step 2c).
2c. A refusal of steps 2, 2a, 2b and 3 names every entry the list holds under the key that the entry being read is not told apart from, in the order they were written, each with its line where the reader holds it and the word on deactivation where it applies. With one such entry the fix offers both edits, the delete of the deactivated one or another key for one of the two; with several, the fix names the entry being read alone (delete it, write it under a key no entry of the list uses, or, for an inline route, give it a `path-information` or a route distinguisher that tells it apart from each held entry), because deleting one held entry would leave the others (AC-13). AC-16 gives a merge refusal of several active held entries the same fix in the same words, so one rule holds whether or not an entry is deactivated.
3. The set parser files the entry a record line declares, as today. When the text is read it judges each declared repeat by the same list rule. A repeat in a list that admits none is refused, deactivated or not, with the line of the record and the fix.
4. An editor `set` whose path names a key the list holds reaches the entry that holds it, deactivated or not. `rename` and `copy` onto a held key are refused by the tree; the refusal says whether the holder is deactivated, and its fix is the `delete` of the holder, written for the operator's position.
5. At `commit verify` and `commit`, the editor prunes a clone of the candidate and judges it, as today. It reports each issue with the keys of that clone. For a list that admits no repeat these are the candidate's keys, so no translation runs and none exists.
6. A BGP producer that reports on peer settings names them through the one label that tells a dynamic group from a peer.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| A text to the tree | the hierarchical parser and the set parser, the only two readers (`ai/doors/config-yang.md`, "Boundaries") | No |
| A session door to the tree | the editor each door holds: the SSH and console model, `EditorManager` on the web, `ConfigSessionManager` for REST and gRPC, and a gNMI Set through that manager (read 2026-12-05) | No |
| Engine to plugin | the lowered map, with its `!list-key` field for a by-design repeat, unchanged | No |

### Changed-Wire Census

No wire, file format or protocol field is added, removed or renamed.

**Search evidence:** 2026-12-05. `gopls references` on `Tree.AddListEntry`, `Tree.EnsureListRepeat`, `Tree.RestoreListEntry` and `Tree.recordListRepeat`, and `grep -rlE 'ListKeyField|ListKeyRecord|EntryKey\('` over the Go files of `internal`, `cmd` and `pkg`. Positive controls: the writer `writeListKeyRecord` and the reader `listKeyRecord` are both among the hits.

| Wire | Role (writer / reader) | Carrier (file + symbol, or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|------------------------------------------|-----------------|---------------------------------------|
| The `!list-key` record line of the set form | writer | `internal/component/config/list_repeat.go`, `writeListKeyRecord`, called by the set-form writers | read 2026-12-05 | preserved: a by-design repeat is written as today. No writer can hold the pair, so none writes its record |
| same | reader | `internal/component/config/list_repeat.go`, `listKeyRecord`, `inlineListKeyRecord`, `declaredRepeat.refusal` | read 2026-12-05 | preserved in shape. The reader refuses a record that files a second entry in a list that admits none, where it let a deactivated one through. A draft or a change file an older build wrote with such a record is refused when it is read, with the message; no conversion is written (`ai/META-DECISIONS.md`, "Ze is pre-release") |
| The `!list-key` field of a lowered map | writer and reader | `Tree.ToPluginMap`, `Tree.ToRunningMap`, `TreeFromPluginMap`, `configvalue.EntryKey` | seen by search 2026-12-05, not read | preserved: the active configuration never held a deactivated entry, so no delivered map changes |

### Integration Points
- `addParsedListEntry`, `addParsedInlineListEntry`: the one admission question, and the refusal.
- `parseFlexValue`: the refusal of a named block under a held name when either is deactivated.
- `Tree.mergeFrom`: the refusal AC-16 adds there, which this spec words where either entry is deactivated and where several held entries are repeated (A-10, AC-12, AC-13). Its callers already return its error: the parser at both calls, `ApplyRelocations`, and the ExaBGP migration. AC-13's two-block case needs AC-16's typed refusal to carry every entry written under the key that the incoming entry is not told apart from, in the order written, and AC-16's Data Flow (its step 2) states that it does. At HEAD the merge does not: the list branch of `mergeFrom` compares the incoming entry only with the entry stored under its own storage key (`t.lists[k][key]`, A-10). AC-16 widens that comparison to every entry written under the key, walking the list's `listOrder`, and builds the refusal that carries them; this spec adds no merge rule and no field of that value, only its words, written in the same commit.
- `declaredRepeat.refusal`: the same question for a record line.
- `listEntryTakenLocked`, and `listEntryMove`, the editor command behind `rename` and `copy` on every editor surface: the reworded refusal, and its fix framed there beside the value refusal it already frames (A-2).
- `ConfigValidator.activeTree` and its readers: the pruned clone is judged and reported with its own keys.
- `completion.data`: activates the enclosing blocks, prunes, and rewrites the path, without displacing siblings.
- The BGP producers that print peer settings: `peerOrGroupLabel`.

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Outside the two parsers, no writer stores a second entry under a key a list holds | `gopls references` on `AddListEntry`, `EnsureListRepeat`, `RestoreListEntry`, `recordListRepeat`, 2026-12-05, every site under `internal/component/config` and `internal/component/cli` read: the editor's callers, the creator `EnsureListEntry`, and the set parser's entry creators for a list, an inline list and a flex container, each of which adds only under a free key. The one exception there is the flex container of the ExaBGP migration schema ("Where a second entry under one key can be stored"). Outside those two directories the migration writes entries too: `overlayNeighbor` (read) stores a neighbor's entry under a key its template holds, and the other sites under `internal/exabgp/migration` were seen by search only. None can hold a deactivated entry on input ExaBGP accepts | That writer gains the same admission question and the refusal, in the same phase | the door tests of AC-5 and AC-6 | validated for `config` and `cli`; the migration's writers other than the overlay seen by search |
| A-2 | The web forms, the REST and gRPC configuration session and a gNMI Set change the tree through the editor they hold | read 2026-12-05: `EditorManager.CreateEntry`, `SetValue`, `RenameListEntry` and `CopyListEntry`, `ConfigSessionManager.Set`, `SetSegments` and `DeleteSegments`, the gNMI update, and the editor's own `RenameListEntry` and `CopyListEntry`. A web user reaches `rename` and `copy` by two doors, both read: the graphical action (`graphicalActionCommand` builds the words `rename <path> to <name>` or `copy ...`), and the web terminal and CLI bar verbs (`executeTerminalEditorCommand`). Both hand the line to `EditorManager.ConfigCommand`, which runs it as an editor command. `EditorManager.CopyListEntry` has no caller outside tests (the design judge's finding, 2026-12-05), so no test of this spec goes through it. The command line behind `ConfigCommand` was traced by the third design judge (2026-12-05): `Editor.ExecuteConfigCommand` hands `rename` and `copy` (`cmdRename`, `cmdCopy` in `editor_transport.go`) to `Model.dispatchCommandWords`, which reaches `listEntryMove`, which calls `Editor.RenameListEntry` or `Editor.CopyListEntry`; each ends at the tree's refusal of a held key, in both modes, the session mode through `writeThroughRename` and `writeThroughCopy` (`editor_draft.go`) on a clone of the unpruned working tree. `listEntryMove` was read by this revision: it frames only a value refusal (`valueRefusal`, then `FramedWordRefusal`) and wraps any other error as `<verb> failed: %w` with no fix, so the framed fix of AC-5 is added there | The door that builds an entry itself gains the admission question, and its test names it | that read, the judge's trace, and the door tests | validated |
| A-3 | The hierarchical parser can answer the line of the entry a list already holds | `addParsedListEntry` receives the incoming entry's line only; whether the tree or the parser keeps the line an entry opened on was not read | The parser records, for the list it is reading, the line each entry opened on | reading the parser's token and line handling | unvalidated |
| A-4 | No reference names an entry of `update` or of `nlri`, so the completion view loses nothing when `yieldRepeats` goes | the `update-block` grouping holds no `ze:reference` and no `leafref` (search in `ze-bgp-conf.yang`); a reference from another module into those lists was not searched, and how the editor spells the path of an `update` block at the prompt was not read: `activateLeafBlocks` reaches `yieldRepeats` only for a path that names the entry by a key | The view keeps displacing for the list such a reference names, and the spec says so before the code | `grep` of every `ze:reference` source and `leafref` path for the two lists, and the cases of `completer_reference_test.go` | unvalidated |
| A-5 | No refusal carries the key of a by-design entry in a path or a fix line | read 2026-12-05: the four callers of the path translation, and the route refusals of `bgp_routes.go` and of the watchdog ("Who can name an entry by a key the candidate does not hold") | That producer is reported to the main thread with its text before the translation is deleted: the decision row forbids keeping a translation | the read above. No test can pin a refusal that no producer makes | validated |
| A-6 | The ExaBGP migration writes no deactivated entry | `grep -rln 'SetInactive\|inactive: '` over the Go files of `internal/exabgp` outside tests prints nothing | Its output is a text the parser reads, so a pair in it is refused there | that search, 2026-12-05 | validated |
| A-7 | The editor test harness can assert that the editor refuses to open a file | not read; the `.et` files read set `option=file` and assert on a loaded editor | The open is proven by a Go test of the editor's constructor, and the `.et` covers the commands only | reading `docs/functional-tests.md` and the `.et` runner | unvalidated |
| A-8 | Every producer that prints `peer <name>` from peer settings can use `peerOrGroupLabel` where it stands | read 2026-12-05: each site holds the settings (`ps`) except `patchRoutes` and `patchStaticRoutes`, which take a name (`addr`), and the template parser, which is handed the group's name | The two route patches take the label from their caller, and the template parser's refusal drops its `peer <group>:` prefix | reading the callers of `patchRoutes` before the change | validated for the sites that hold the settings; the callers of `patchRoutes` not read |

| A-9 | A refusal made in the merge reaches only a reader of a text, and no caller merges trees that legitimately hold the pair | `gopls references` on `Tree.MergeContainer`, 2026-12-05: the hierarchical parser twice (read), a freeform and a flex block of the same parser (the flex call read), `ApplyRelocations` (read: it refuses an entry configured under both positions before it merges) and the ExaBGP migration, which sets no entry inactive (A-6) | That caller is read before the change, and the refusal moves to the parser's side of the merge if a caller must keep merging | the reads of 2026-12-05: the freeform block's call hands the merge a child that holds values only and no schema, so it holds no list and cannot meet the refusal; the migration's call is `overlayNeighbor`, described under "Behavior to preserve" | validated |
| A-10 | The merge can tell a list whose own rule admits a repeat from one that admits none | read 2026-12-05, and the design judges' readings of the same day: `mergeFrom` holds the container's schema, so the list's node by its name, the written key and both entries. A keyed, keyless or content-only list is answered by `allowsDuplicateParsedListEntries` from that node; the named blocks of a flex container reach the merge as a flex node, answered by its sequence declaration alone. An inline list reaches it as an `InlineListNode`: the schema builder makes one for `ze:syntax "inline-list"` (`yangToInlineListWithKey`), the ExaBGP migration schema declares `static { route }` and the `announce` families so (`exabgp.yang`), the parser stores each entry in the container's list through `AddListEntry`, and the parser merges `static` with that container's node as the schema, so `schema.Get("route")` answers the inline node. Re-read 2026-12-07 at HEAD, after commit 7327b0564c: `keepsRepeatedEntries` answers an inline list's sequence declaration too, and for an inline list that is no sequence the merge already calls `allowsDuplicateInlineListEntry` with the list's node, the entry held under the incoming entry's storage key and the incoming entry, and keeps both when the rule tells them apart (`tree.go`, lines 816 to 823). So the question is already asked in the merge, of one held entry. Since 2026-12-08 the widening of that call to every entry written under the key, and the refusal that replaces the replacement, are AC-16 of `spec-config-yang-accepted-input-correctness`, not this spec's. What this spec needs of the merge is narrower, and read 2026-12-08 at `tree.go` lines 797 to 833: at the point it meets an entry under a held key, the merge holds both trees (`replaced` and the incoming `v[key]`), so it can ask each whether it is deactivated, and it holds the list's order (`listOrder`), so it can name the held entries in the order written. The two-block cases of the reverse order and of an ADD-PATH twin stored under a generated key (the merge row of "Where a second entry under one key can be stored") are refused by AC-16's comparison against every entry under the key, and AC-12 tests them | The refusal can name the container and the key but not the deactivated entry, and AC-12 says so before the code | that read | validated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A fixture, an inline test configuration or a doc that writes the pair is missed by the search | a scoped suite goes red on a parse refusal | the search of AC-10 lists the known ones; a red after the parser change is the completeness check, and each one is converted, none deleted |
| R-2 | A test that used the pair only to make a repeat is turned into a refusal test, and what it proved about repeats is lost | the converted test no longer asserts the printed key, the record line or the lowered map | each such test is re-pointed at a by-design list and keeps its assertions; both kinds are listed for the test judge |
| R-3 | A saved configuration, or a session's draft or change file, written before the change holds the pair | the daemon, the editor or the session refuses to read it | the refusal names both entries and the fix; no conversion is written, by the pre-release rule, and the repository's own configurations are converted (AC-10) |
| R-4 | Files of the editor validator and of the BGP config package carry another session's uncommitted edits | `git status --short` on the file | re-read right before each edit; report a file mid-rewrite instead of fighting it |
| R-5 | The new label of a dynamic group reaches a pinned fixture | red in the BGP config or functional suites | each changed expectation is listed for the test judge |
| R-6 | A later producer names an `update` or `nlri` entry by its key, and pruning has re-keyed it | a fix line that reaches a deactivated `update` block | none in code today, because no such producer exists to test. "Who can name an entry by a key the candidate does not hold" records the mechanism, and the report of this design names it for the main thread |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate` on a file that holds the pair | → | `addParsedListEntry`, the refusal | `test/parse/validate-refuses-deactivated-twin.ci` |
| `ze config set <file> ...` on a file that holds the pair | → | the same parser, through the command's open of the file | `test/parse/config-set-refuses-deactivated-twin.ci` |
| `ze config validate` on a file that writes `bgp { inactive: peer edge { } }` then `bgp { peer edge { } }` | → | the parser's container block, `Tree.MergeContainer`, `Tree.mergeFrom` | `test/parse/validate-refuses-deactivated-twin-across-blocks.ci` |
| the migration schema's parser on an ExaBGP text with a deactivated named block beside a block of the same name | → | `parseFlexValue` | `TestFlexNamedBlockRefusesDeactivatedTwin`, beside the sequence tests of the config package |
| the migration schema's parser on an ExaBGP text that writes `static` twice, a deactivated `route 10.0.0.0/8` in one block and the same route in the other | → | the parser's container block, `Tree.MergeContainer`, `Tree.mergeFrom`, `allowsDuplicateInlineListEntry` | `TestMergeRefusesDeactivatedInlineTwinAcrossBlocks`, beside the sequence tests of the config package |
| `ze config fmt` on two `nlri` lines of one family | → | `allowsDuplicateParsedListEntries`, the printer of the written key | `test/parse/config-fmt-repeated-list-key.ci`, re-pointed |
| the editor's `load` of a text that holds the pair | → | the parser, the editor's load | `TestEditorLoadRefusesDeactivatedTwin`, beside the editor load tests |
| the editor opening a file that holds the pair | → | the parser, the editor's constructor | `TestEditorOpenRefusesDeactivatedTwin`, beside the editor tests (A-7) |
| a session reading a draft whose set text holds the record of a pair | → | `listKeyRecord`, `declaredRepeat.refusal` | `TestEditorSessionRefusesTwinRecord`, beside the session repeat tests |
| editor `rename` and `copy` onto the key of a deactivated entry | → | `listEntryTakenLocked`, `cli.FrameFix` | `test/editor/validation/rename-onto-deactivated-key.et` |
| editor `set` on the key of a deactivated entry | → | `EnsureListEntry` | `test/editor/validation/set-on-deactivated-key.et` |
| editor `commit verify` after a setting of an active peer is deleted, beside a deactivated peer of another name | → | `ConfigValidator.activeTree`, the peer pass, its fix line | `test/editor/validation/commit-verify-fix-names-written-key.et`, in place of `commit-verify-inactive-twin-peer.et` |
| a session commit and restart over two `update` blocks, one deactivated | → | the set-form record line, the session commit | `test/editor/session/repeated-update-blocks-commit.et`, in place of `inactive-twin-peer-commit.et` |
| the web add form on the key of a deactivated entry | → | the entry handler, `EditorManager.CreateEntry` and `SetValue`, the editor it holds | `TestWebAddFormOnDeactivatedKey`, beside the web editor tests |
| the web graphical action `rename` and `copy` onto the key of a deactivated entry | → | `HandleGraphicalAction`, `graphicalActionCommand`, `EditorManager.ConfigCommand`, the editor's command | `TestWebGraphicalActionOntoDeactivatedKey`, beside the graphical action tests |
| `rename` and `copy` typed in the web terminal or the CLI bar onto that key | → | `executeTerminalEditorCommand`, `EditorManager.ConfigCommand`, the editor's command | `TestWebTerminalRenameOntoDeactivatedKey`, beside the web terminal tests |
| a REST configuration session that sets a path through the key of a deactivated entry | → | `ConfigSessionManager`, the editor it holds | `TestAPISessionSetOnDeactivatedKey`, beside the configuration session tests |
| a gNMI Set on that path | → | the gNMI Set, the same session manager | `TestGNMISetOnDeactivatedKey`, beside the gNMI Set tests |
| Tab on a reference inside a deactivated block | → | `completion.data` | `test/editor/completion/value-leafref-inside-deactivated-block.et`, unchanged |
| editor `commit verify` on a dynamic group a BGP check refuses | → | the BGP producers, `peerOrGroupLabel` | `test/editor/validation/commit-verify-dynamic-group-label.et` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A hierarchical text that writes a deactivated entry and another entry under one key, in a list that admits no repeat: a standalone peer, a peer inside a group, a static next hop keyed by an address, an entry of a list keyed by several leaves. In each order: deactivated first, deactivated second, both deactivated. And the same lists with both entries active, the entry being read repeating one held entry; with them, under the ExaBGP migration schema, two active inline routes under one prefix that the list's rule does not tell apart (the same `path-information` or none, the same route distinguisher or none) | The text is refused by the parser, so by every reader of it: `ze config validate`, `ze config fmt`, `ze config set`, `ze config deactivate` and `ze config activate` on the file, the daemon's start and reload, the editor's open and `load`, an upload. The refusal names the list, the key, both lines, which entry is deactivated, why, and the fix on its last line. With both entries active it is reworded too, never left as `duplicate list key for <list>: <key>`: it carries no word on deactivation, and in substance reads `line 44: peer edge is already written at line 28`, then `A list holds one entry under a key.`, then `fix: delete one of the two, or write one of them under a key no entry of the list uses`; for two inline routes the fix reads `fix: delete one of the two, write one of them under a key no entry of the list uses, or give the two routes different path-information values, or different route distinguishers, each route carrying one`, which ends the refusal whether or not either route already carries a value: the list's rule (`allowsDuplicateInlineListEntry`) tells two routes apart only when both carry a `path-information` and the two differ, or both carry a route distinguisher and the two differ, so a value given to one of two plain routes alone would be refused again. These are the words AC-16 of `spec-config-yang-accepted-input-correctness` gives two active inline routes, one held, across two blocks. Two active entries that open a block keep AC-16's own fix across two blocks (write the entry once, in one block, holding the statements of both), which does not apply here, where both already sit in one block | The four by-design cases, which the list's own rule admits (AC-4), and two inline routes the list's rule tells apart, active or not |
| AC-2 | A hierarchical text, under the ExaBGP migration schema, with two entries of an inline list under one key that the list's rule does not tell apart, one of them deactivated: the same `path-information` or none, and the same route distinguisher or none. Also two entries of which only one carries `path-information`, or only one a route distinguisher | Refused as in AC-1 | Two entries that differ in `path-information`, or that both carry a route distinguisher and differ in it, deactivated or not: the list's rule makes them two routes ("Documents departed from", first item). Any two entries of an inline list declared a sequence, deactivated or not |
| AC-3 | A set-form text whose record line files a second entry under a key, in a list that admits no repeat, with either entry deactivated or neither | Refused when the text is read. The refusal names the line, the list, the generated key the line wrote and the key it repeats, why, and the fix. Its fix never proposes to deactivate an entry | A text whose later line deletes one of the two entries, as today |
| AC-4 | The by-design lists: two `update` blocks, two `nlri` lines of one family, the entries of a sequence, and, under the ExaBGP migration schema, two inline routes under one prefix that differ in `path-information` and two that differ in their route distinguisher. Each also with one entry deactivated, and the inline routes also written across two blocks of their container | Parse, the printed forms, the set form with its record line, the lowered map with its `!list-key` field, and pruning read as today. The tests that pin them stay green unchanged, `TestMigrateRepeatedStaticAddPathAndDistinctRD` and `TestMigrateTwoAnonymousAPIBlocksInOneNeighbor` of commit 7327b0564c included | None. The change deletes an admission these lists never used, since their own rule admits them, so any difference in how they parse, print, lower or prune is a defect of the change |
| AC-11 | A hierarchical text, under the ExaBGP migration schema, with a deactivated named block of a flex container and another named block of the same name, in either order, in a container that is no sequence | Refused as in AC-1 | Two active named blocks under one name, and the blocks of a container declared a sequence, are stored as today |
| AC-12 | A hierarchical text that writes one container in two blocks, where the two blocks hold an entry under one key in a list that admits no repeat and either entry is deactivated. Three lists: a keyed list, `bgp { inactive: peer edge { } }` then `bgp { peer edge { } }`; the named blocks of a flex container that is no sequence; and an inline list under the ExaBGP migration schema, `static { inactive: route 10.0.0.0/8 next-hop 192.0.2.1; }` then `static { route 10.0.0.0/8 next-hop 192.0.2.1; }`, where the list's rule does not tell the two entries apart: the same `path-information` or none, and the same route distinguisher or none. Each in both orders. For the inline list, also an earlier block that holds two ADD-PATH routes under the key and a later block with a deactivated route whose `path-information` equals the second of them; and the reverse, an earlier block with that deactivated route and a later block that holds the two ADD-PATH routes | Refused when the blocks are merged, by every reader of the text, through the merge refusal of AC-16 of `spec-config-yang-accepted-input-correctness`, which judges the incoming entry against every entry written under the key; this spec's deletion of the clause on deactivation is what makes that judgement refuse the pair. The refusal names the container written twice, the list, the key, which entry is deactivated, why, and the fix of AC-1 (delete the deactivated entry, or write one of the two under another key), in place of a fix that only moves the two entries into one block, where AC-1 refuses them again; where the parser holds the lines it opens on the later entry's line and names the earlier entry's line, as AC-16's refusal of two active entries does. AC-16's fourth Task case is such a pair: three `static` blocks holding a deactivated `route 10.0.0.0/8 next-hop 192.0.2.1 path-information 1`, then the same route with `path-information 2`, then an active one with `path-information 1`; the third is refused against the deactivated one although a repeat sits between them, in this AC's words. Its test is AC-16's `TestMergeRefusesTaskCaseFourInEditorRefusalWords`, written against this AC's words, and this spec writes no second one. This AC lands with AC-16, in the same commit (`Depends`) | None of this spec's own. What the merge does with entries that are not the pair (two active entries, a by-design list, two active inline entries the list's rule tells apart, a sequence) is AC-16's, and this AC asserts nothing about them, so no test of this spec pins a merge behaviour AC-16 owns |
| AC-13 | A refusal of AC-1, AC-2, AC-3, AC-11 or AC-12 where the entry being read is told apart from none of several entries the list holds under its key. In one block, under the ExaBGP migration schema: `route 10.0.0.0/8 next-hop 192.0.2.1 path-information 0.0.0.1;`, `inactive: route 10.0.0.0/8 next-hop 192.0.2.2 path-information 0.0.0.2;`, then `route 10.0.0.0/8 next-hop 192.0.2.3;`, which carries no `path-information` and so is told apart from neither. Across two blocks: an earlier `static` holding the first two routes, a later `static` holding the third (refused by AC-16's question, and worded here because one of the held entries it repeats is deactivated; lands with AC-16). The same with two route distinguishers in place of the two `path-information` values. And in one block with every entry active: `route 10.0.0.0/8 next-hop 192.0.2.1 path-information 0.0.0.1;`, `route 10.0.0.0/8 next-hop 192.0.2.2 path-information 0.0.0.2;`, then `route 10.0.0.0/8 next-hop 192.0.2.3;`, and the same with two route distinguishers; this one-block refusal is the one AC-16 of `spec-config-yang-accepted-input-correctness` refuses the same three routes across blocks "as one block refuses", so its words are pinned here | One refusal, which names the entry being read with its line and every held entry it is not told apart from, in the order they were written, each with its line where the reader holds it and the word on deactivation for the deactivated one. Its fix names the entry being read alone: delete it, write it under a key no entry of the list uses, or, for an inline route, give it a `path-information` or a route distinguisher that tells it apart from each held entry, because deleting one held entry would leave the others. This is one rule with AC-16 of `spec-config-yang-accepted-input-correctness`, which gives the same fix, in the same words, to a merge refusal that carries several held entries all active; with exactly one held entry, AC-1's fix (and AC-12's across two blocks) and AC-16's all-active fix stand as written. The one-block text with every entry active reads, in substance, `line 7: route 10.0.0.0/8 is already written at line 5, and at line 6`, then `A list holds one entry under a key.`, then `fix: delete the route at line 7, write it under a key no entry of the list uses, or give it a path-information or a route distinguisher that tells it apart from each held entry`: no word on deactivation, and the fix AC-16 gives the same three routes across blocks, word for word. The same text gets the same refusal on every run: the held entries are named in the order written, never in the order a Go map yields them, which is how the parser's loop runs today | A refusal whose entry being read repeats exactly one held entry names that one, and its fix offers both edits (AC-1). An entry the list's rule tells apart from every held entry is not refused, so no refusal names anything (AC-4). Across two blocks, an entry that repeats several held entries none of which, nor itself, is deactivated is refused by AC-16 in AC-16's words, whose fix for several held entries is this AC's fix; this AC words a merge refusal only when the entry being read or one of the held entries it repeats is deactivated, which is AC-16's own split ("when either entry of a refused pair is deactivated"), and asserts nothing about the all-active case across two blocks. In one block the all-active case is this AC's: the parser's refusal, which AC-16's merge matches |
| AC-5 | In the editor, `rename` or `copy` of an entry onto a key that a deactivated entry of the same list holds; the same `rename` and `copy` from the web's graphical action and from the web terminal or CLI bar | Refused. The message names the entry being moved, the entry that holds the key and that it is deactivated, and why. Its last line is the `delete` of the holder, written for the operator's position by `listEntryMove`, which today frames only a value refusal and passes the held-key refusal on as `<verb> failed: ...` with no fix (A-2). Run as printed, it removes the holder, and the same `rename` or `copy` then succeeds, in an editor with a session (the write-through) and without one | The same refusal for an active holder, without the word on deactivation |
| AC-6 | A `set` whose path names the key of a deactivated entry, from the SSH editor, the web add form, a REST or gRPC configuration session and a gNMI Set; and a `deactivate` followed by such a `set` | The value lands in the deactivated entry. The list holds one entry under the key, and no printed form of the candidate (hierarchical, set, change view) shows a generated key or a record line for it | None. A `set` on a held key reaches the entry that holds it and creates nothing, so a second entry, a generated key or a record line after it means a door built an entry itself, which is the defect A-1 rules out |
| AC-7 | `commit verify` over a configuration in which an active peer lacks a setting, with a deactivated peer of another name in the same list; and over a grouped peer the BGP engine refuses with a setting named | Each issue names its entry by the key the operator wrote, and the `fix:` line, run as printed, changes that entry. The editor holds no translation of keys: `candidateKeys`, `candidatePath`, `candidateRefusal` and `yieldRepeats` are gone, with no alias | `infra.BGPPeerRefusal` and the `set` fix built from it stay, because they are not a translation |
| AC-8 | Tab on a reference typed inside a deactivated block; and the completion view built for a path that names a deactivated `update` block by its generated key, with an active block written under the same key | The first offers the names of the block the cursor is in, as today. In the second the view holds both blocks active, since nothing marks the sibling inactive | None. The first case is today's behaviour and must not move. In the second, a sibling still marked inactive means the deleted displacement, or a copy of it, still runs |
| AC-9 | A dynamic group refused by the connection-mode, chain, route, filter-insertion or family check, or by the template parser | The message names `group <name>`, never `peer <name>`, and the template parser's refusal names the group once: `bgp/group <name>: <reason>` | A peer, standalone or grouped, keeps `peer <name>` |
| AC-10 | The repository after the change | No configuration, `.ci` or `.et` fixture, inline test configuration or doc writes the pair, except a test that asserts its refusal. A test about the pair asserts the refusal. A test that used the pair to make a repeat uses a by-design list and keeps its assertions. `docs/architecture/config/syntax.md`, `docs/guide/config-editor.md`, `docs/guide/config-deactivate.md` and `docs/architecture/config/yang-config-design.md` describe the rule and name no `edge#1` | A generated key in a by-design example (`ipv4/unicast#1`) stays |

**The search behind AC-10.** Each line is run from the repository root, and
its hits are read:
- `grep -rnE '^\s*inactive: ' --include='*.conf' --include='*.ci' --include='*.et' --include='*.md' test docs etc examples internal cmd`: every hierarchical text that deactivates a statement.
- `grep -rlE '!list-key|[A-Za-z0-9./:]#[0-9]+\b' --include='*.ci' --include='*.et' --include='*.conf' test`: every fixture that names a record line or a generated key.
- `grep -rlE 'inactive: |nop |!list-key|#1\b' --include='*_test.go' internal/component/config internal/component/cli internal/component/web internal/component/api internal/component/gnmi cmd/ze`: the Go tests with an inline configuration or a generated key.
- `grep -rnE 'edge#1|deactivated twin|beside a deactivated|under the same key|under one key|list-key' docs ai/digests ai/doors ai/patterns`: the pages.

A search cannot see that one key is written twice, so it is not the proof of
completeness. After the parser change, the scoped suites of the Checklist are
run, and every red on the new refusal is one more user to convert.

Known users (2026-12-05): about the pair,
`test/editor/validation/commit-verify-inactive-twin-peer.et`,
`test/editor/session/inactive-twin-peer-commit.et`, and the editor's tests of
its key translation and of the peer refusal's readdressing; using the pair to
make a repeat, `test/parse/config-fmt-repeated-list-key.ci` and the repeat
tests under `internal/component/config` and `internal/component/cli` that the
third search lists.

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestParserRefusesDeactivatedTwin`: each list and each order of AC-1; the message holds both lines, the word on deactivation and the fix line | AC-1 | |
| `TestParserRefusesActiveRepeatInOneBlock`: the lists of AC-1 with both entries active (two `hop 192.0.2.1 { }`, two `peer edge { }`), and, under the ExaBGP migration schema, two active `route 10.0.0.0/8` with the same `path-information`, with none, and with the same route distinguisher, in one block: refused, never as `duplicate list key for <list>: <key>`; the message holds both lines, no word on deactivation, and AC-1's fix for two active entries, the inline routes' fix word for word as AC-16 words it across two blocks (`delete one of the two, write one of them under a key no entry of the list uses, or give the two routes different path-information values, or different route distinguishers, each route carrying one`), asserted on the pair with no `path-information` and no route distinguisher, where a value given to one route alone would be refused again; two active routes that differ in `path-information` or in their route distinguisher are both kept. Lands with AC-1 and AC-2 | AC-1, AC-4 | |
| `TestParserRefusesDeactivatedInlineTwin`: the inline list of AC-2: the same `path-information`, none, the same route distinguisher, and a value only one entry carries are refused, in both orders; a differing `path-information` and a differing route distinguisher are admitted with one entry deactivated; an inline list node declared a sequence admits any two | AC-2, AC-4 | |
| `TestFlexNamedBlockRefusesDeactivatedTwin`: a deactivated named block before and after a block of the same name is refused; two active named blocks are both kept; a sequence keeps a deactivated block | AC-11 | |
| `TestMergeRefusesDeactivatedTwinAcrossBlocks`: the two orders of AC-12 are refused, for a container block and for a child written inline, a keyed list and a flex container's named blocks; the refusal names the container written twice, the deactivated entry and the lines of both entries, and its fix is the delete of the deactivated entry or another key. It asserts nothing about two active entries, which AC-16's own tests own, and leaves AC-16's fourth Task case to AC-16's `TestMergeRefusesTaskCaseFourInEditorRefusalWords`. Written with AC-16, in the commit that adds its refusal | AC-12 | |
| `TestMergeRefusesDeactivatedInlineTwinAcrossBlocks`: under the ExaBGP migration schema, `static` written twice with `route 10.0.0.0/8 next-hop 192.0.2.1` in each, one deactivated, in both orders, with no `path-information` and with the same one, is refused; an earlier block holding two ADD-PATH routes under the key and a later block with a deactivated route whose `path-information` equals the second is refused, and so is the reverse order; the same with one route distinguisher in both; two routes whose `path-information` differs, and two whose route distinguisher differs, one of them deactivated, are both kept. Written with AC-16, in the commit that adds its refusal, as `TestMergeRefusesDeactivatedTwinAcrossBlocks` is | AC-12, AC-4 | |
| `TestRefusalNamesEveryRepeatedEntryInWrittenOrder`: the one-block and the two-block texts of AC-13, with `path-information` and with route distinguishers, the one-block texts both with one held route deactivated and with every route active; the refusal names both held routes in the order written, the deactivated one as such, and a fix that names the route being read, which for the all-active one-block text is AC-16's fix for several held entries word for word and carries no word on deactivation; the same text parsed many times gives the same refusal byte for byte; a route that repeats one held route only gets AC-1's refusal. The one-block texts land with AC-1 and AC-2; the two-block texts land with AC-16, in the commit that adds its refusal | AC-13 | |
| `TestSetParserRefusesRepeatWhereNoneIsAdmitted`: the record line of AC-3 with the first entry deactivated, the second, both and neither; a later `delete` of one entry leaves the text accepted | AC-3 | |
| `TestByDesignRepeatsKeepADeactivatedEntry`: `update`, `nlri` and a sequence, through the hierarchical parser, the set parser, the two printers, the lowered map and `PruneInactive` | AC-4 | |
| `TestRenameOntoHeldKeyNamesHolder`, `TestCopyOntoHeldKeyNamesHolder`: the tree's refusal for a deactivated and for an active holder | AC-5 | |
| `TestEditorRenameOntoDeactivatedKeyRefused`: the framed fix at the root and inside an `edit` context; the fix, then the rename, succeed; each in an editor without a session and in one with a session, whose refusal comes from the write-through | AC-5 | |
| `TestEditorSetOnDeactivatedKeyEditsThatEntry`: the list holds one entry; the hierarchical, set and change forms show no generated key | AC-6 | |
| `TestEditorLoadRefusesDeactivatedTwin`, `TestEditorOpenRefusesDeactivatedTwin`, `TestEditorSessionRefusesTwinRecord` | AC-1, AC-3 at the editor's doors | |
| `TestWebAddFormOnDeactivatedKey`; `TestWebGraphicalActionOntoDeactivatedKey` and `TestWebTerminalRenameOntoDeactivatedKey`, each for `rename` and for `copy`, asserting the refusal and its fix from the root; `TestAPISessionSetOnDeactivatedKey`; `TestGNMISetOnDeactivatedKey` | AC-5, AC-6 at each session door (A-2) | |
| `TestCommitVerifyNamesEntryByWrittenKey`: a peer's missing setting beside a deactivated peer of another name; a grouped peer's engine refusal with its `set` fix | AC-7 | |
| `TestCompletionViewKeepsSiblingsOfADeactivatedBlock`: the view of `completion.data` for a path through a deactivated `update` block named by its generated key holds the active block too | AC-8 | |
| `TestDynamicGroupRefusalsNameTheGroup`: one case for each check of AC-9, with a peer case beside it that keeps `peer <name>`; `TestGroupTemplateRefusalNamesGroupOnce` | AC-9 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `validate-refuses-deactivated-twin` | `test/parse/` | An operator runs `ze config validate` on a file with `inactive: peer edge` beside `peer edge`; the command fails, and its output names both lines and the fix | |
| `validate-refuses-deactivated-twin-across-blocks` | `test/parse/` | An operator runs `ze config validate` on a file that writes `bgp` twice, a deactivated `peer edge` in one block and `peer edge` in the other; the command fails and names the peer, the block written twice and the fix | |
| `config-set-refuses-deactivated-twin` | `test/parse/` | An operator runs `ze config set` on that file; the command refuses and writes nothing | |
| `config-fmt-repeated-list-key` | `test/parse/` | Re-pointed: two `nlri` lines of one family format to two lines under the family, and no generated key is printed | |
| `rename-onto-deactivated-key` | `test/editor/validation/` | The operator renames a peer onto the key of a deactivated one, reads the refusal, types the printed `delete`, and renames again | |
| `set-on-deactivated-key` | `test/editor/validation/` | The operator sets a value under a deactivated peer's key; the file keeps one `inactive: peer` block with the value | |
| `commit-verify-fix-names-written-key` | `test/editor/validation/` | In place of the twin test: the warning for an active peer names it as written, and the typed fix clears it | |
| `repeated-update-blocks-commit` | `test/editor/session/` | In place of the twin session test: a session commit and a restart keep two `update` blocks, one deactivated, as two entries | |
| `commit-verify-dynamic-group-label` | `test/editor/validation/` | A dynamic group with a refused setting is reported as `group <name>` | |

Each editor test is modelled on the `.et` file it replaces or on
`test/editor/completion/value-leafref-inside-deactivated-block.et`, and each
parse test on `test/parse/inactive-peer.ci`.

## Subsystems changed
<!-- Filled at design: one bullet per directory, never a file. -->
- `internal/component/config` - the admission of a second entry under a key in both parsers, and their refusal; the refusal of a rename or copy onto a held key; the comments that give the pair as their example
- `internal/component/config/cli` - the tests of the commands that read a file, converted and added
- `internal/component/cli` - the editor's key translation and the completion view's displacement are deleted; the framed fix of the held-key refusal; the door tests
- `internal/component/web` - the door test of the entry forms, and the converted tests
- `internal/component/api` - the door test of the configuration session
- `internal/component/gnmi` - the door test of a Set
- `internal/component/bgp/config` - the producers that print peer settings name a dynamic group as a group
- `internal/component/bgp/reactor` - the group template parser's refusal names the group once
- `test/parse` - the parse tests
- `test/editor/validation` - the editor tests
- `test/editor/session` - the session test

### Integration Checklist
- [ ] YANG: N-A. No schema changes
- [ ] CLI grammar: N-A. No command changes; the fix line uses the editor's existing `delete`
- [ ] Plugin protocol: N-A. No field changes; the `!list-key` field of a delivered map keeps its shape
- [ ] Doctor: No new check, runtime dependency or log line

### Documentation Update Checklist (BLOCKING)
- [ ] Yes: `docs/architecture/config/syntax.md`, "Entries written under one key" - the first case leaves the table, the rule and its refusal are stated, and the rows on the set form, on a typed path and on the active configuration speak of the by-design lists only; the paragraph on a flex container's named blocks states the refusal of a deactivated named block beside one of the same name (AC-11), and the paragraph on a container written in two blocks, which AC-16 of `spec-config-yang-accepted-input-correctness` rewrites, gains only that its refusal names the deactivated entry (AC-12); the refusal's naming of every repeated entry in written order (AC-13); "Inactive prefix (deactivate / activate)" - a deactivated entry keeps its key; "Container (block)", the paragraph on how a view's path enters a list entry - its example of two entries written `peer edge` and the survivor `edge#1` becomes a by-design list
- [ ] Yes: `docs/guide/config-editor.md`, "Editor Commands" - the sentences on `peer edge#1` and on a plugin's refusal; the refusal of `rename` and `copy` onto a deactivated entry's key; "YANG Completion" - the bullet on an entry written beside a deactivated one
- [ ] Yes: `docs/guide/config-deactivate.md` - a deactivated entry keeps its key, what the refusal says, and how to reuse the key
- [ ] Yes: `docs/architecture/config/yang-config-design.md`, "Where a validator actually runs" and "Layer 4: The BGP peer pipeline" - the passages on the generated key and on `candidateKeys`
- [ ] Yes: `docs/architecture/api/process-protocol.md`, the paragraph on an entry written under a key its list already holds - its final sentence gives an active entry written beside a deactivated one as an example of an entry delivered under its written key, which now holds for by-design lists only
- [ ] No: `docs/features.md`, the Configuration row - "duplicate list-key rejection" stays true
- [ ] No: `ai/doors/config-yang.md`, `ai/doors/commands-cli.md`, `ai/doors/api-surfaces.md` - no boundary and no registration changes

## Design presentation

### What changes
- A list holds one entry under a key, deactivated or not. A deactivated entry keeps its key until it is deleted or renamed.
- The lists that keep several entries under one key by design are untouched: `update` blocks, `nlri` lines, a sequence, and the inline routes of an ExaBGP file that differ in `path-information` (ADD-PATH) or in their route distinguisher (VPN).
- A file, an upload or a session text that writes the pair is refused where it is read, with both entries named and the fix. That holds when the two entries sit in two blocks of one container, and for the named blocks of a flex container and the inline routes of an ExaBGP file.
- No editor or API command can make the pair. `rename` and `copy` onto a deactivated entry's key say so and give the `delete` that frees the key. A `set` on that key changes the deactivated entry.
- The editor no longer translates keys. Every message, fix line and typed path uses the key the operator wrote.
- A dynamic group is called `group <name>` in a refusal.

The refusal of the hierarchical parser, for a file whose line 28 opens
`inactive: peer edge` and whose line 44 opens `peer edge`:

| Line | Text |
|------|------|
| 1 | `line 44: peer edge is already written at line 28, where it is deactivated` |
| 2 | `A list holds one entry under a key, and a deactivated entry keeps its key.` |
| 3 | `fix: delete the deactivated peer edge block at line 28, or write the entry at line 44 under another key` |

The same refusal says `the deactivated peer edge is already written at line
28` when the entry being read is the deactivated one, and its fix then names
line 44 as the block to delete. With both deactivated, or both active, the fix
is `delete one of the two, or write one of them under a key no entry of the
list uses`, and with both active the first line carries no word on
deactivation and the second reads `A list holds one entry under a key.`
(AC-1). Two active inline routes the list's rule does not tell apart get
`delete one of the two, write one of them under a key no entry of the list
uses, or give the two routes different path-information values, or different
route distinguishers, each route carrying one`, the fix AC-16 gives them
across two blocks. It holds for two plain routes too: the list tells two
routes apart only when both carry the value and the two differ, so a value
given to one route alone would be refused again. A file has
no command, so the fix line names the edit, as the parser's other fixes name
the line to write.

The refusal of the set parser, for a record line at line 12:

| Line | Text |
|------|------|
| 1 | `line 12: peer edge#1 is a second entry written under the key edge` |
| 2 | `A list holds one entry under a key, deactivated or not.` |
| 3 | `fix: delete the lines of bgp peer edge#1, or write them under another key` |

The refusal of `rename bgp peer backup to edge` in the editor, where
`peer edge` is deactivated:

| Line | Text |
|------|------|
| 1 | `peer edge already exists and is deactivated, so peer backup cannot take its key` |
| 2 | `A list holds one entry under a key, and a deactivated entry keeps its key.` |
| 3 | `fix: delete bgp peer edge` |

The fix keeps the form the operator typed, which is what
`docs/architecture/cli/error-surface.md`, "A fix is framed for where the
operator types it", says of a refused `rename` or `copy`: its words are
relative to the position the refused command's words were relative to. Typed
inside `edit bgp` as `rename peer backup to edge`, the fix reads
`delete peer edge`. Typed at the root, it reads `delete bgp peer edge`. From
any other position it reads `top delete bgp peer edge`. A web form holds no
position, so its fix is the command from the root. That is how
`cli.FrameFix` writes every fix.

### Before and after
- **Before:** a file holds `inactive: peer edge { ... }` then `peer edge { ... }`. `ze config validate` answers `configuration valid`, and the editor stores the active peer as `edge#1`. **After:** `ze config validate` refuses the file with the three lines above.
- **Before:** in the editor, the active peer of that file loses its remote ASN. The warning names `edge#1` and its fix is `set bgp peer edge#1 session asn remote <value>`, a key the operator never wrote. A refusal from the BGP engine or from a plugin names `edge`, and its fix changes the deactivated peer. **After:** the file cannot be opened with the pair. A configuration holds one `peer edge`, and every message and fix line names it `edge`.
- **Before:** a file writes `bgp { inactive: peer edge { ... } }` and, further down, `bgp { peer edge { ... } }`. It loads, the second peer replaces the first, and the deactivated peer is gone from the next saved file. **After:** the file is refused, here with the first `peer edge` at line 2 and the second at line 9: `line 9: bgp is written again in a second block, and its peer edge is already written at line 2, where it is deactivated`, then `A list holds one entry under a key, and a deactivated entry keeps its key.`, then `fix: delete the deactivated peer edge, or write one of the two under another key`. The refusal is the one AC-16 of `spec-config-yang-accepted-input-correctness` adds to the merge; this spec gives it the word on deactivation and that fix. What two active `peer edge` in two blocks do is AC-16's: it refuses them too.
- **Before:** an ExaBGP file read for migration writes `static { inactive: route 10.0.0.0/8 next-hop 192.0.2.1; }` and, further down, `static { route 10.0.0.0/8 next-hop 192.0.2.1; }`. It loads and the deactivated route is dropped, while the same two routes in one `static` block are kept as two entries, the second under a generated key. **After:** both forms are refused, the two-block one naming `static` as the container written twice. Two routes that differ in `path-information`, or in their route distinguisher, are not refused, in one block or in two.
- **Before:** an ExaBGP file read for migration writes, in one `static` block, `route 10.0.0.0/8 next-hop 192.0.2.1 path-information 0.0.0.1;` at line 5, `inactive: route 10.0.0.0/8 next-hop 192.0.2.2 path-information 0.0.0.2;` at line 6 and `route 10.0.0.0/8 next-hop 192.0.2.3;` at line 7. It is refused as `duplicate list key for route: 10.0.0.0/8`: the third route's comparison with the deactivated one admits it, and its comparison with the active one at line 5 refuses it. The refusal names neither route it repeats, nor which is deactivated. **After:** the file is refused: `line 7: route 10.0.0.0/8 is already written at line 5, and at line 6, where it is deactivated`, then `A list holds one entry under a key, and a deactivated entry keeps its key.`, then `fix: delete the route at line 7, write it under a prefix no other route uses, or give it a path-information that tells it apart from both`. The two routes are named in the order written on every run (AC-13). The same three routes split across two `static` blocks get the same refusal, naming `static` as written twice.
- **Before:** an ExaBGP file read for migration holds `inactive: vpls site5 { ... }` and `vpls site5 { ... }`, and both blocks are kept, the second under a generated key. **After:** the file is refused with the parser's three lines. An ExaBGP file has no `inactive:` prefix of its own, so no file ExaBGP accepts reads otherwise.
- **Before:** a file holds `hop 192.0.2.1 { }` at line 7 and again at line 9 of one block, both active. It is refused as `duplicate list key for hop: 192.0.2.1`, naming neither line. **After:** `line 9: hop 192.0.2.1 is already written at line 7`, then `A list holds one entry under a key.`, then `fix: delete one of the two, or write one of them under a key no entry of the list uses` (AC-1). The three ExaBGP routes of the item above, all active, are refused naming lines 5 and 6 with no word on deactivation and the same fix that names the route at line 7 alone, word for word what AC-16 answers when the three are split across `static` blocks (AC-13).
- **Before:** `rename bgp peer backup to edge`, with `peer edge` deactivated, answers `edge already exists in peer: delete it first`. **After:** the three lines above.
- **Before:** a session draft holds `set bgp peer "edge#1" !list-key edge` beside a deactivated `peer edge`, and reads back as two peers. **After:** the draft is refused when it is read, with the set parser's three lines.
- **Before:** the set parser refuses two active entries under one key with the fix `inactive bgp peer edge#1`, which makes the pair. **After:** its fix is the one above.
- **Before:** the completion view built for a path that names a deactivated `update` block by its generated key marks the active block written under the same key inactive (`yieldRepeats`). **After:** the view keeps the active block. Whether the editor spells such a path by the generated key at the prompt was not read (A-4).
- **Before:** a dynamic group `ix` whose members neither connect nor accept is refused as `peer ix: connect and accept cannot both be false`, and a bad hold time in its template as `bgp/group ix: peer ix: invalid receive-hold-time ...`. **After:** `group ix: connect and accept cannot both be false`, and `bgp/group ix: invalid receive-hold-time ...`.
- **Unchanged:** two `ipv4/unicast add ...` lines in one `nlri` block are still two entries, the second delivered to a plugin as `ipv4/unicast#1` with its `!list-key` field. `inactive: update { ... }` beside `update { ... }` is still legal.

### Alternatives set aside
- The earlier design of this spec: keep the pair and readdress every refusal to the generated key, with an entry-refusal type carrying the path, a translation in the editor and in every reader of a text, a structured refusal on the plugin protocol's verify answer and on the verify-failed acknowledgment, a reordered BGP verify frame, and a census of every producer in and outside BGP. Set aside by the owner's ruling: the decision row forbids the pair and any translation, so nothing is left to readdress. Its three open choices (what `ze config validate` prints, the BGP reload frame, the producers outside BGP) existed only because of the pair and go with it.
- A bus requirement's fix written as an editor command, from the earlier design. Set aside: its reason was that a fix in bus-path words could not name the active entry of a pair. With no pair the words name the right entry. Whether that fix should be a command is a question of message form, which `./le arch error-inventory report` lists, and it is reported to the main thread.
- Keeping the editor's translation for the by-design lists. Set aside: the decision row forbids any translation, and no caller carries a by-design entry.
- Pruning that keeps every storage key, so that the active configuration and the candidate agree in the by-design lists too. Set aside: it changes the key an `update` block and an `nlri` line are delivered and compared under on a reload, which the ruling does not ask for, and no refusal names such an entry by key. The mechanism is reported to the main thread.
- Forbidding a deactivated entry in the by-design lists as well. Set aside: the decision row says those lists keep holding several entries under one key, and a keyless list has no other key to give.
- A check over the tree, run at every commit, for a pair some writer built. Set aside: every commit validates the candidate as a text, so both parsers already judge it, and a second judge would be a copy of their rule.
- Code that converts a file holding the pair. Set aside: no conversion of a format change is written before the first release; the refusal names the fix, and the repository's own users are converted (AC-10).
- Refusing two active named blocks of a flex container under one name in one block. Set aside: the decision row is about a deactivated entry, and it would change how an ExaBGP file is read; it is not asked for.
- A merge rule of this spec's own for two active entries across two blocks: the later block's entry replacing the one it repeats, as the revision of 2026-12-07 had it. Set aside: the main session decided on 2026-12-08 that a list entry repeated under a held key across two blocks is refused as one block refuses it, and that rule is AC-16 of `spec-config-yang-accepted-input-correctness`. A second rule here would be a second declaration of one fact.
- Naming only one of several held entries a refusal repeats, the first written or the first a map yields. Set aside: the first leaves the operator a second refusal after the fix, and the second gives one text a different message from run to run (AC-13).
- Leaving the flex container's named blocks and the two-block merge as they are, because the first is in the ExaBGP migration schema only and the second leaves no pair in the tree. Set aside: the decision row says the parser refuses a file that writes the pair, and in both places the file writes it.

### Documents departed from
The first item departs from the decision row this spec implements, in one
case. The other ten follow from that row. The page's sentence on a container
written in two blocks ("where any other list keeps the second block's entry
under a key both use", and the inline exception after it) is not departed
from here: this spec changes nothing the merge keeps, and AC-16 of
`spec-config-yang-accepted-input-correctness`, which owns the merge, rewrites
that sentence in its own work.
- `docs/architecture/config/syntax.md`, `## Design decisions`, the row of 2026-12-05 on a deactivated list entry. Its list of the lists that hold several entries under one key by design names "an inline list whose entries differ in `path-information`", and its "It forbids" cell covers a deactivated entry and another entry under one key "in any other list". Two inline routes that differ only in their route distinguisher are not in that list.
  - **What changed since the row.** Commit 7327b0564c (2026-12-06, "keep repeated ADD-PATH/RD routes and api blocks") made the inline list's own rule admit two entries that both carry a route distinguisher and differ in it, in one block and across two, so that an ExaBGP file with two VPN routes for one prefix migrates with both (`TestMigrateRepeatedStaticAddPathAndDistinctRD`). It also let an inline list be declared a sequence, which the row's first case already covers.
  - **Before (HEAD):** under the ExaBGP migration schema, `route 198.51.100.0/24 next-hop 10.0.0.30 rd 65001:1 label [ 100 ];` and `inactive: route 198.51.100.0/24 next-hop 10.0.0.40 rd 65001:2 label [ 200 ];` in one `static` block load as two entries. So do the same two lines with the same `rd`, because either entry being deactivated admits the second.
  - **After, as this design has it:** the two lines with `rd 65001:1` and `rd 65001:2` still load as two entries, one of them deactivated. The two lines with the same `rd` are refused, as `inactive: peer edge` beside `peer edge` is.
  - **After, as the row's words have it:** both texts are refused, and two active routes that differ in `rd` stay admitted. The parser would then read an entry's deactivation to answer for this one case.
  - **Why the design departs.** The row's own sentence is that the lists that hold several entries under one key by design keep doing so, and its four cases are the ones that existed on 2026-12-05. The route-distinguisher case is a fifth of the same kind, added the next day: the two routes are two entries by the list's rule, exactly as two ADD-PATH routes are. Admitting it keeps the one rule of this design, that no parser reads an entry's deactivation to decide an admission. Refusing it would leave one case where deactivating one of two legal entries makes a file illegal, and a second kind of answer in the parser, the set parser and the merge. The case is reachable only in an ExaBGP file edited by hand with Ze's `inactive:` prefix, because only the ExaBGP migration schema declares an inline list and ExaBGP has no such prefix. If Thomas approves this design, the row's list of by-design cases gains the route distinguisher when the page is rewritten; the row is his, and this spec does not change it.
- `docs/architecture/config/syntax.md`, "Entries written under one key", the set form's row of the table of places: "so a deactivated entry and an active one written under one key read back as two entries".
  - **Before:** a set text whose record line files `bgp peer "edge#1" !list-key edge` beside a deactivated `bgp peer edge` reads back as two peers.
  - **After:** that text is refused when it is read (AC-3). A record line still reads back as a second entry in a by-design list, such as a deactivated `update` block beside an active one.
- `docs/architecture/config/syntax.md`, "Entries written under one key", the paragraph after the table of places: "active entry written beside a deactivated one is its key's only entry there,".
  - **Before:** the page says the active configuration holds no deactivated entry, so an active entry written beside a deactivated one under the same key is that key's only entry there, under the key as written.
  - **After:** the first sentence stays. Its example holds only in a by-design list, an `update` block or an `nlri` line written beside a deactivated one, because in any other list the pair is refused before a configuration exists.
- `docs/architecture/config/syntax.md`, "Entries written under one key": "Its named blocks (`vpls site5 { }`) are always entries."
  - **Before:** `inactive: vpls site5 { }` then `vpls site5 { }` are two entries, the second under a generated key.
  - **After:** that text is refused, unless the container is declared a sequence. Two active `vpls site5` blocks are still two entries.
- `docs/architecture/config/syntax.md`, "Entries written under one key": "Either entry is deactivated, in any list, in either order".
  - **Before:** `inactive: hop 192.0.2.1 { }` then `hop 192.0.2.1 { }` parses, and the active hop is stored as `192.0.2.1#1`.
  - **After:** the text is refused, naming both lines. The other four cases of the table stay.
- `docs/architecture/config/syntax.md`, "Container (block)": "two entries written `peer edge` the candidate can hold the survivor as".
  - **Before:** the page explains that a view's path enters a list entry by its place, with a pair of `peer edge` as its example.
  - **After:** the rule is the same, and the example is an `update` block, since no two entries are written `peer edge`.
- `docs/guide/config-editor.md`, "Editor Commands": "the active `peer edge` written after `inactive: peer edge` is".
  - **Before:** a list entry written beside a deactivated one is judged under its key, and the editor's own messages name the active peer `edge#1`.
  - **After:** there is one `peer edge`, and every message names it `edge`. The sentence that a plugin's own refusal names the entry as written stays.
- `docs/guide/config-editor.md`, "YANG Completion": "deactivated entry under the same name is offered under that name".
  - **Before:** an active entry written beside a deactivated one under the same name is offered by Tab under that name.
  - **After:** no such entry exists. Tab offers a name an active entry holds, and never a deactivated entry's.
- `docs/architecture/config/yang-config-design.md`, "Layer 4: The BGP peer pipeline": "the peer by the key the candidate stores it under (`edge#1`), the one a typed".
  - **Before:** the SSH editor reads the engine's refusal of a peer and names the peer by the candidate's generated key.
  - **After:** the engine's key is the candidate's key. The editor still builds the `set` fix from the setting the refusal names.
- `docs/architecture/config/yang-config-design.md`, "Where a validator actually runs": "never the generated key".
  - **Before:** the editor records the candidate's keys before it prunes, and rewrites its issues to them.
  - **After:** the editor reports an issue with the keys of the configuration it judged, which are the candidate's.
- `docs/architecture/api/process-protocol.md`, "5-Stage Startup Protocol": "neither does the active configuration's copy of an entry written beside a deactivated one".
  - **Before:** the paragraph's final sentence says the active configuration's copy of an entry written beside a deactivated one never carries `!list-key` and is delivered under its written key.
  - **After:** the `!list-key` rule and its `update` and `nlri` examples stay; the final sentence's example holds only in a by-design list, because in any other list the pair is refused before a configuration exists.

### Choices for Thomas
None. The ruling decides the rule, and what follows from it is under
"Alternatives set aside". The one place where the design does not follow the
row's words, the route distinguisher, is decided by the design and shown with
both outcomes as the first item of "Documents departed from", so approving
the design approves it and refusing it names the other outcome.

## Implementation Steps

1. **The parsers.** The admission clause on deactivation is deleted in the hierarchical parser, for a list and for an inline list, and in the set parser's judgement. The named block of a flex container gains its refusal of the pair. The refusals are reworded, with their unit tests, and name every repeated entry in written order (AC-13). This step lands before AC-16 of `spec-config-yang-accepted-input-correctness` or with it, because AC-16's merge asks the questions it leaves (`Depends`). The words of AC-16's merge refusal for a pair with a deactivated entry (AC-12, and AC-13's two-block case) are written in the commit that adds that refusal, never before it and never after it, so no build refuses such a pair in AC-16's words. The repository's users of the pair are converted in the same step, because the suites go red with it: the fixtures, the inline test configurations and the pages of AC-10.
2. **The editor.** The key translation and the completion view's displacement are deleted, with the tests that pinned them; the peer pass, the required-field warnings and the section walk report with the keys of the configuration they judged. The comments that give the pair as their example are rewritten, in the editor and in the config package.
3. **The held key.** The refusal of `rename` and `copy` onto a held key names the holder's state, and `listEntryMove` frames its fix, where today it frames only a value refusal and wraps the rest as `<verb> failed: %w`.
4. **The doors.** The tests of AC-5 and AC-6 at the web forms, the API session and a gNMI Set.
5. **The dynamic group.** The BGP producers that print peer settings use the one label, and the template parser's refusal names the group once.
6. **The pages.** The Documentation Update Checklist, read against the code.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC has an implementation and a test |
| One rule | For a list, the hierarchical parser and the set parser ask the same admission question, and neither reads an entry's deactivation to answer it. The flex container's named blocks refuse only when one of the two blocks is deactivated, and keep two active blocks. The merge's rule is AC-16's alone: this spec adds no merge rule, only the words of AC-16's refusal (AC-12, AC-13). `allowsDuplicateInlineListEntry` reads no deactivation and is the one answer for an inline list in the parser and in the merge |
| Same refusal every run | Every refusal that names held entries ranges over them in the list's written order, never over the map (AC-13) |
| By design untouched | No test of `update`, `nlri`, a sequence, `path-information` or a route distinguisher changed its expectation |
| Nothing kept beside the rule | `candidateKeys`, `entryAddress`, `candidatePath`, `candidateRefusal`, `yieldRepeats` and the two clauses are gone, with no alias and no caller |
| Not deleted by inertia | `infra.BGPPeerRefusal` and its `set` fix, `promoteListRepeats`, `EnsureListRepeat`, `RestoreListEntry` and the `!list-key` record are still there and still tested |
| Proof kept | A test that used the pair to make a repeat still asserts what it asserted, on a by-design list |
| Fix lines run | Each printed editor fix is run by a test that then repeats the refused command |
| Every door | The web forms, the API session and gNMI each have a test through the function the hub wires |
| Comments | No comment gives a deactivated entry beside an active one as a case the tree holds |

### Deliverables Checklist
| Deliverable | Verification |
|-------------|--------------|
| The pair is refused by every reader of a text | the parser units and the two parse tests |
| No command makes the pair | the editor, web, API and gNMI door tests |
| The editor names the written key and translates nothing | the commit-verify unit and `.et`, and the absence of the deleted symbols |
| The by-design lists are unchanged | their existing tests, green and unedited |
| A dynamic group is named as a group | the BGP config and reactor units, and the `.et` |
| The repository holds no user of the pair | the searches of AC-10 and the scoped suites |
| Pages updated | the pages read against the code |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Refusal content | The refusal prints a list name, a key and line numbers, and no value of a leaf, so no secret reaches it |
| Text from outside | An uploaded text or a session draft that holds the pair is refused before any of it is applied |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `identity-default-hides-a-mapping.md` | 2026-12-05 | BGP config refusals at the editor prompt name the deactivated twin |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-13 all demonstrated
- [ ] The targeted tests for what changed pass, run by the main thread: `./le test unit pkg path` on `internal/component/config/`, `internal/component/config/cli/`, `internal/component/cli/`, `internal/component/web/`, `internal/component/api/`, `internal/component/gnmi/`, `internal/component/bgp/config/` and `internal/component/bgp/reactor/`, the parse suite `./le test functional parse`, the editor suite `./le test functional editor` and the UI suite `./le test functional ui`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | 75589eba57 |
| Verdict | CURRENT |
| Evidence | `internal/component/config/parser_list.go` `addParsedListEntry` still admits a second entry under a held key when the incoming or the held entry is deactivated |
| Evidence | `internal/component/config/list_repeat.go` `declaredRepeat.refusal` still lets a deactivated repeat stand, and its fix line is still the `inactive` line that makes a pair |
| Evidence | `internal/component/cli/validator_candidate_keys.go` `candidateKeys` and `internal/component/cli/completer.go` `yieldRepeats` still exist, so the translation this spec deletes is live |

The defect still occurs at HEAD. The design still fits `main`: the decision row
it implements is on `docs/architecture/config/syntax.md` as cited. Six decision
rows were added to the derived pages after the last revision
(`docs/architecture/api/commands.md`, `core-design.md`, `process-protocol.md`,
`fleet-interface.md`). None of them touches what this design changes, and each
now has an `agrees` row.

Corrected on 2026-12-07 after the design judge's refusal (digest 9270bfe9c470),
each point re-read at HEAD 75589eba57. An earlier pass of this disposition said
`pairedListKey` no longer exists: it does, as `readBackWalk.pairedListKey` in
`internal/component/cli/validated_span.go`, called by `readBackWalk.entry`.
Commit 7327b0564c (2026-12-06) changed two producers this spec describes: the
inline list's rule now admits a sequence and a differing route distinguisher,
and the two-block merge now keeps two inline entries the rule tells apart.
Current Behavior, the by-design set, A-10, AC-2, AC-4, AC-12 and the new AC-13
follow HEAD. The verdict stays CURRENT: the deactivation clause is still in
both parsers and in the set parser's judgement.

Re-checked on 2026-12-08 after the second refusal (digest 19dfbda830ee):
`addParsedListEntry` (`parser_list.go`, lines 386 to 398) and
`addParsedInlineListEntry` (`parser_freeform.go`, lines 442 to 453) still
admit a repeat when either entry is deactivated, range over the held entries
as a map, and refuse with the key alone; `Tree.mergeFrom` (`tree.go`, lines
797 to 833) still replaces a repeated entry outside an inline list's rule and
a sequence. The merge's change is now AC-16 of
`spec-config-yang-accepted-input-correctness`; the verdict stays CURRENT.
