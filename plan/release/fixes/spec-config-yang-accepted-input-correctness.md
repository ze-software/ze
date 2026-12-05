# Spec: config yang accepted input correctness

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Deferring full YANG coverage does not permit silently wrong accepted configuration; separate shipped reference/action correctness from full YANG expansion. |
| Scope | config |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-05 |

## Task

Complete review round 10 of a639bb22e9 for already accepted grouped actions and validate the traffic-control default-class reference path. Determine whether the 2026-10-21 action-without-input augment refusal and silently ignored uses augment are reachable through accepted release schema/config. Repair and prove reachable accepted-config failures; explicitly retain unsupported-form expansion with the post-release full-YANG parent. The journal reports are evidence leads, not proof every shipped module uses them.

This ownership split preserves the original obligations and evidence. Migration alone neither admits implementation nor closes any criterion; original owner pauses and dependency ordering still apply.

Also repair the already accepted operational transaction declarations entering
editable configuration through `schemaFromResolved` and `yangToNode`.
Commit `857da9e798c` added `config false` request containers to
`internal/plugins/cos/yang/ze-cos-conf.yang` and
`internal/component/l2tp/plugins/shaper/yang/ze-l2tp-shaper-conf.yang`.
Their registered modules reach `config.YANGSchema`, whose configuration
projection imports those containers; the web root navigation then includes
`/show/request/`. Main observed the resulting
`TestWebHandlerGoldenOutput/post-cli-mode` and
`TestWebHandlerGoldenOutput/get-show-finder` fixture failures. Configuration
mutation acceptance has not been executed and is not claimed by this finding.
RFC 7950 section 7.21.1 states, at `rfc/full/rfc7950.txt`: "Data nodes
representing state data are not part of configuration datastores."

This repair is confined to the accepted operational/configuration boundary,
not new YANG forms or full-YANG expansion. Preserve the hidden CoS and shaper
transaction routes registered by `commandDecls` and the AS112 synthetic
listener anchors consumed by `DiscoverListenerServices`. Blanket removal of
every read-only entry from `yangToNode` would remove those listener anchors;
refreshing the two web fixtures would approve the incorrect navigation.

Also distinguish literal numeric `#N` endings in accepted list keys from
generated duplicate-entry suffixes before serialization. Source inspection
found that `serialize_set.go` `serializeSetList` calls `list_key.go`
`setFormEntry` and `ListKeyTokens`, which remove a numeric suffix through
`serialize.go` `StripListKeySuffix`. Thus set output shortens a literal
single key `edge#3` or a final composite-key value `beta#3`, although
`Parser.addParsedListEntry` accepts those string values and `Tree.toMap`
retains their identities. `WritePositionalListEntry`, `WriteInlineListEntry`
and set inline-list writers also call that normalizer. Ordinary named
single-key brace output already retains the key. This finding is
source-traced, not runtime reproduced; the enum-refusal required-path tests
exercise required Path/SetHint and raw dispatch, not serializer round trips.

Also repair the silent loss of a list entry written in two blocks of a
container written twice. The design judge of
`plan/release/fixes/spec-editor-refusal-names-the-active-entry.md` found it on
2026-12-05, and Thomas ruled, in the words that approved that design
(voice-transcribed), that it is "fixed separately": that spec keeps its own
rule, and this one takes the loss. `Tree.mergeFrom`
(`internal/component/config/tree.go`, its list branch) stores the later
block's entry, whole, in place of the earlier one under a key both blocks
use, in every list that is not a sequence (`keepsRepeatedEntries`), and no
message says so. Read, not run, and confirmed by that judge at the code:

- `bgp { group g { peer a { } } }` then `bgp { group g { peer b { } } }`: the
  second `group g` entry replaces the first, and peer a is gone.
- `bgp { group g { inactive: peer a { } } }` then
  `bgp { group g { peer a { } } }`: the deactivated peer is gone.
- Under the ExaBGP migration schema, two active inline routes for one prefix
  that differ only in `path-information`, written in two `static { }` blocks:
  the later replaces the earlier, where one block keeps both.
- Against the row of 2026-12-05 in the Design decisions of
  `docs/architecture/config/syntax.md` (a deactivated entry never shares its
  key with another entry): `static { inactive: route 10.0.0.0/8 next-hop
  192.0.2.1 path-information 1; }`, then `static { route 10.0.0.0/8 next-hop
  192.0.2.1 path-information 2; }`, then `static { route 10.0.0.0/8 next-hop
  192.0.2.1 path-information 1; }` loads although its text writes the
  forbidden pair, because the second block replaces the deactivated route
  before the third is judged.

Whether the fix merges the two entries or refuses the file is a design of its
own, not made here. Two facts bind it. `docs/architecture/config/syntax.md`,
"Entries written under one key", documents that a container written in two
blocks keeps the second block's entry under a key both use, so the fix owes
that page its change. The approved
`plan/release/fixes/spec-editor-refusal-names-the-active-entry.md` plans
`TestMergeRefusesDeactivatedTwinAcrossBlocks`, which asserts that two active
entries keep the later block's, so that test is a user of the behaviour this
fix changes and is converted with it.

## Acceptance Criteria

- AC-8: traffic-control `default-class` is a leafref to `../class/name`; `ze config validate` refuses a config naming an absent class with the path and the fix, and accepts one naming a present class (functional test).

- AC-10: the remaining review of the landed grouped-action fix records current producers and evidence for accepted forms.
- AC-11: each remaining goyang observation is classified against a concrete release input; a reachable accepted construct is enforced rather than silently ignored.
- AC-12: the existing accepted reference forms retain the checks described by historical AC-1..7; no full-YANG support or RFC enrollment is claimed from this limited repair.
- AC-13: the accepted CoS and shaper operational transaction declarations do not become editable configuration nodes or `/show/request/` navigation. Prove rejection of their configuration mutation paths and retention of ordinary configuration roots, hidden transaction dispatch and AS112 listener-conflict detection. Resolve the two observed root-navigation handler golden failures at the producing boundary without refreshing fixtures to accept the operational root; retain their rendering assertions.
- AC-14: serialization and replay preserve accepted literal single-key `edge#3` and composite-key final value `beta#3` identities through set and set-meta output, and preserve literal suffixes in affected brace/inline writers. Distinguish literal key data from generated duplicate identity before writing; retain anonymous entries and existing generated `#N` duplicate controls. Prove each affected writer with native round-trip tests and unchanged ordinary named brace output; blanket removal of suffix stripping does not satisfy this criterion. The finding is currently source-traced, with no serializer runtime proof.

- AC-15: a word after a presence container that the container's type does not accept (`graceful-restart disable`) is refused at parse, file and editor alike, naming the container and the fix; a presence container written with no word, or with a value its YANG declares, still loads. Moved 2026-11-14 from `plan/release/fixes/spec-yang-single-source-of-truth.md` with its two journal rows: accepted configuration that is silently wrong, this spec's release reason.

- AC-16: a container written in two blocks loses no list entry without a message. In a list that is not a sequence, an entry of the later block under a key the earlier block holds is either merged with the earlier entry or refused with a message naming the container written twice, both entries and the fix, as this criterion's design decides, on every path that merges two blocks (the hierarchical parser, `ApplyRelocations`, the ExaBGP migration). Each of the four cases in the Task is proven by a test, and `docs/architecture/config/syntax.md` states the rule chosen. Added 2026-12-05 with its journal row: accepted configuration that is silently wrong, this spec's release reason.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `operational-schema-enters-configuration.md` | 2026-11-12 | CoS/shaper operational request roots enter editable schema |
| `format-cannot-hold-a-state-the-tree-holds.md` | 2026-11-13 | literal numeric suffix in serialized list keys |
| `parser-refuses-a-form-its-producer-emits.md` | 2026-10-21 | goyang `ToEntry` refuses an augment of an action's absent `input` (the action-without-input row AC-11 classifies; moved 2026-11-14 from `spec-yang-single-source-of-truth`) |
| `unwired-feature.md` | 2026-09-20 | a bare word after any presence container is stored as its value (`parseContainer` value mode); AC-15 |
| `unwired-feature.md` | 2026-10-10 | the same `parseContainer` value mode seen from the SSH editor; AC-15 |
| `silent-fall-through.md` | 2026-12-05 | `Tree.mergeFrom` replaces a list entry written in two blocks of a container written twice, with no message; AC-16 |

## Implementation Ownership

| Scope | Current owner |
|---|---|
| Full YANG coverage, new unsupported forms, whole-RFC judgment/enrollment; historical AC-1..7,9 beyond the accepted release surface. | `plan/post-release/features/spec-config-yang-reference-types.md` |
| Accepted reference/action correctness under AC-8, operational/configuration projection under AC-13, literal-key serialization under AC-14, remaining landed-fix review and applicability/repair of the two goyang journal rows. | `plan/release/fixes/spec-config-yang-accepted-input-correctness.md` |

## Files to Modify

- `internal/component/config/yang/loader_grammar.go`, `internal/component/config/yang/loader_structure.go`, `internal/component/config/yang/loader.go`, `internal/component/config/yang/loader_reference.go` - accepted schema/action loading and reachable augment handling only.
- `internal/component/config/yang/reference_path.go`, `internal/component/config/yang/validator_reference.go`, `internal/component/config/yang/validator.go`, `internal/component/config/yang/validator_lexical.go` - preserve enforcement of already accepted reference forms.
- `internal/component/config/validate_sections.go`, `internal/component/config/yang_schema.go`, `internal/component/config/yang/module_default.go` - accepted-config validation and schema integration where the applicability review identifies a repair.
- `internal/component/traffic/yang/ze-traffic-control-conf.yang` - AC-8 default-class reference.
- `internal/component/config/list_key.go`, `internal/component/config/serialize.go`, `internal/component/config/serialize_set.go` - distinguish literal numeric key suffixes from generated duplicate identities in affected writers under AC-14; preserve existing anonymous and duplicate forms.

These paths bound the accepted-input repair and review, not a claim that every
file needs an edit. Unsupported-form expansion and full-YANG coverage stay
with the feature sibling.

## Work Not Done

| Scope | Current owner |
|---|---|
| Full YANG coverage, new unsupported forms, whole-RFC judgment/enrollment; historical AC-1..7,9 beyond the accepted release surface. | `plan/post-release/features/spec-config-yang-reference-types.md` |

## Provenance and retained evidence

AC-14 evidence, 2026-12-04: implemented and run green, so AC-14 is met.
The tree/writer half is implemented, under Thomas's order "fix the duplicate
entry" (voice-transcribed). The tree records the key each repeat was written
under beside the list (`Tree.ListEntryKey`). A repeat keeps its generated
`#N` storage key. `StripListKeySuffix` is deleted, and every printer writes
the key as written, so a literal `edge#3` stays `edge#3` in set and brace
output. The lowered maps carry a repeat's written key as `!list-key`, which
plugins read with `configvalue.EntryKey`; the watchdog's own `#N` stripper is
replaced by it. The tests are in
`internal/component/config/list_written_key_test.go`:
`TestListRepeatIsWrittenUnderItsKey`,
`TestListRepeatRoundTripsThroughTheFileForm`,
`TestListKeyEndingInHashDigitsIsKeyData`,
`TestGeneratedKeyNeverTakesAWrittenKey`,
`TestKeylessRepeatsKeepTheirOrder`,
`TestPruneInactiveLeavesTheActiveRepeatUnderItsKey` and
`TestLoweredMapKeepsWrittenKeys`. The functional test is
`test/parse/config-fmt-repeated-list-key.ci`, already promoted out of
`test/draft/parse/`. It goes red when the file printer is given the storage
key instead of the written key (observed). The round-trip proofs of literal
suffixes are in
`internal/component/config/list_key_hash_suffix_test.go`.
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

Split from `plan/post-release/features/spec-config-yang-reference-types.md` during the approved release-organization migration. The complete original planning record, requirements, decisions, risks, implementation narrative and evidence are retained under Historical planning record in `plan/post-release/features/spec-config-yang-reference-types.md`. This child claims no new test result or completion.
