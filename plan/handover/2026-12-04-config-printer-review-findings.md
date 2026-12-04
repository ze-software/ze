# Handover: review findings on the config-printer and duplicate-key work

Session of 2026-12-04. Thomas's words below are voice-transcribed.

Thomas ordered the config printer to drop braces at the edge of the tree
("we should always remove the {} if there is only one choice .. so next { hop
-> next hop", "at the edge"), a one-entry group to print on its parent's line
("why not: next interface ppp0 2"), the duplicate-entry suffix leak fixed ("fix
the duplicate entry") and then "do everything". All of that landed. He then
asked for an independent review of the three fixes that had none. Three
read-only reviewers reported; their findings are below, unverified at the
producer by the main thread. Every item is owed work: verify it at the
producing code, fix it with a test that fails before the fix, and land it.
No spec owns these; they are defects in the commits named.

## Landed (committed, not pushed)

| Commit | What |
|--------|------|
| 2898fa7aeb | Edge fold: key-only entry prints `hop 192.0.2.1`, container with one such entry prints `next hop 192.0.2.1` |
| 82c1007d15 | Recorded grouped lists keeping braces (superseded by 2e10cbb439) |
| 502ca26aac | Written key of a repeated list entry kept out of band (`Tree.ListEntryKey`), `StripListKeySuffix` deleted, `!list-key` in plugin maps |
| 2e10cbb439 | One-entry grouped list prints on its parent's line (`next interface ppp0 2`) |
| f65fb80b12 | `show config running` documents `@<list>` and `!list-key`; hook false refusals journaled |
| b7cb35b1df | AC-14 round-trip tests for `edge#3` and composite `beta#3`; AC-14 met, journal row fixed |
| b3a9fec80f | Change view shows removed rows under the entry that held them |
| c086158e47 | Editor completes and validates against the active configuration |

Push: Thomas must run `./le commit push "<authorisation>"` from his terminal;
main was 67 commits ahead (other sessions' included).

## Thomas's ruling after the review: folding is for the screen only

Thomas (voice-transcribed): "Show compare never collapse, Save document in the
yang format don't collapse neither, The collapse is to help the operator when
you read the screen", then, asked whether `ze config fmt` collapses, "1"
(never). The reading he confirmed:

| Where the config appears | Short form? |
|---|---|
| Editor `show`, `show config`, the web config view: an operator reading the screen | Yes (`next hop 192.0.2.1`, `next interface ppp0 2`) |
| `show \| compare` and the editor's change view | Never: full blocks |
| Every saved or file form: commit, backups, archives, `ze config migrate`, `ze config fmt` (with or without `-w`) | Never: full YANG block form |
| Input | Both forms stay accepted |

Work this owes (item 0, do it first, it changes items 13-17):

- Make the edge fold (2898fa7aeb) and the one-row fold (2e10cbb439) a display
  mode of the printer, used only by the screen paths above; `config.Serialize`
  and every file writer print full blocks again. Find every caller of the fold
  and decide by surface, from the table, not by file.
- Remove the change view's fold handling: `diffContainerInline`'s fold,
  `diffRemovedBeneath`, `diffListEntryBeneath`, `emitEnclosedRemoved`, the
  `beneath` flag and the one-line arms (2898fa7aeb, b3a9fec80f, 2e10cbb439
  parts). `show | compare` walks full blocks (no-layering: delete, do not keep
  both). Items 13-17 become moot once this lands; check each is really gone.
- Keep the bug fix inside 2e10cbb439: a deactivated entry or value in a
  grouped list keeps its own block so `inactive:` survives formatting.
- Keep the parser accepting the short forms.
- Rewrite the two Design decisions rows in `docs/architecture/config/syntax.md`
  (the edge-fold row and the one-row row) to say the short form is a screen
  display only, never compare and never a saved or formatted file, quoting the
  words above; the commit needs Thomas's `decision-change "<his words>"` from
  his terminal. Rewrite the prose sections that describe the fold, the
  change-view paragraph, `docs/guide/static-routes.md` (examples are input and
  may stay short, but say what `fmt` and the saved file print) and
  `docs/guide/config-editor.md`.
- Tests: `test/parse/config-fmt-edge-fold.ci` asserts `ze config fmt` folds;
  it must now assert full blocks (expectation change, to the test judge), and
  a screen-path test (editor `show` `.et` or unit) must prove the fold there.
  Unit goldens in `serialize_edge_fold_test.go`, `serialize_one_row_test.go`,
  `serialize_list_order_test.go`, `diff_tree_edge_fold_test.go`,
  `diff_tree_one_row_test.go`, `model_key_refusal_test.go`
  (`TestKeyLeafFormJudgesTheKey` asserts the folded `ospf redistribute
  connected` in `WorkingContent`, which is the saved form) follow the surface
  they test; every changed expectation goes to the judge.

## Outstanding, every item

### From the review of 502ca26aac (duplicate key out of band)

| # | Finding | Failing input | Fix direction |
|---|---------|---------------|---------------|
| 1 | ISSUE: discarding one deleted repeat restores it under the wrong storage key (`internal/component/cli/editor_discard_path.go` `restoreListEntry` calls `AddListEntry` with the written key) | Committed `inactive: hop x { }` + `hop x { weight 9 }` (stored `x`, `x#1`); delete both; discard `x#1` then `x`: the weight-9 hop is gone. Also repeats `x`,`x#1`,`x#2`: delete `x#1`,`x#2`, discard `x#2`: lands at `x#1` | Restore at the original storage key and copy the written-key record (an internal put-at-key) |
| 2 | ISSUE: rename/copy of a repeat in a multi-leaf-key list carries `#N` into a key leaf (`list_key.go` `ListEntryDestination`, `keyLeafMoveRefusal` split the storage key) | `fe80::b interface zbl1` written deactivated and active; `rename ... fe80::b interface zbl1#1 to fe80::c` gives `interface zbl1#1`; `to fe80::c interface zbl1` is refused | Split the written key (`target.ListEntryKey`) for pair values; keep the storage key for identity (caller `editor_commands.go` ~973) |
| 3 | ISSUE: `show | compare` (`diff_tree.go` `diffListEntries`) pairs entries by storage key, contradicting `docs/architecture/config/syntax.md` (~505) | Committed `hop x { }` + `hop "x#1" { weight 7 }`; loaded `inactive: hop x { }` + `hop x { weight 7 }`: no change shown | Compare written keys too; a mismatch is remove plus add, as `pruneListsEqual` does |
| 4 | ISSUE: syntax.md (~514) says a typed path or change file reaches a repeat by its generated key; for typed keys (IP) the set parser refuses `hop 192.0.2.1#1`, and the completer (~857) still offers such keys | `set ... hop 192.0.2.1#1 weight 1` through `SetParser.ParseWithMeta` is refused; a session cannot edit a repeat on a typed-key list | Decide the address form for a repeat on a typed-key list, or narrow the doc and stop offering the key; test either way |
| 5 | ISSUE: `TreeFromPluginMap` (`config/plugin_map.go` ~41, ~89) turns a malformed `!list-key` into a leaf or leaf-list, while `configvalue.EntryKey` refuses it | `"!list-key": "x"` or `["a","b"]` in a plugin map | Return an error, as `!inactive-members` does |
| 6 | NIT: `promoteListRepeats` (`tree.go` ~928) runs one pass; with reordered entries a repeat can stay under its generated key | Order [P: `x#1#1` written `x#1`], [Q: `x#1` written `x`], `x` removed | Loop until no promotion |
| 7 | NIT: `setListEntryKeyLocked` from `TreeFromPluginMap` and `other.listEntryKeyLocked` in `mergeFrom` run without the lock their contract names | - | Take the lock or rename the contract |
| 8 | NIT: rename/copy onto a generated storage key says "x#1 already exists" when nothing is written `x#1` | - | Message names the written key |
| 9 | NIT: `required.go` (62, 88) and `doctor/checks_as112_coordination.go` (92) put storage keys (`update default#1`, `hop 192.0.2.1#1`) into fix lines | - | Use the written key, and an address the parser accepts (item 4) |
| 10 | NIT: `process-protocol.md` points plugin authors at `internal/core/configvalue`, which an external module cannot import (`configorder` has the same gap) | - | Expose the reader under `pkg/` or document the JSON rule alone |
| 11 | Still reading storage keys on unpruned trees: `internal/component/bgp/config/plugins.go` ~73 (`validatePeerProcessRefs`), `internal/exabgp/migration/migrate.go` ~1043 | `process foo` repeated reads `foo#1` | Use `ListEntryKey` |
| 12 | Untested: record through Clone/mergeFrom/Rename/Copy; `promoteListRepeats` with several survivors and `PruneActive`; JSON round trip through `TreeFromPluginMap`; `restoreListEntry` with repeats; `ListEntryDestination` on a composite repeat; `diff_tree` literal against repeat | - | Tests with the fixes above |

### From the review of b3a9fec80f (change view context rows)

| # | Finding | Failing input | Fix direction |
|---|---------|---------------|---------------|
| 13 | ISSUE, owner decision: an entry that only lost a block prints the same removed rows as a deleted entry, so `- hop 192.0.2.1 {` / `- weight 5` / `- }` reads the same whether the hop lost its weight or was replaced; the `diffListEntryBeneath` comment and syntax.md (~242-252) claim the opposite | Original `hop 192.0.2.1 { weight 5 }`; modified (a) `hop 192.0.2.1 { }` vs (b) `hop 192.0.2.2 { }`: identical removed rows | Ask Thomas: a context marker distinct from removal for the enclosing lines (mapping to no working line), or accept and correct the comment and doc. Recommendation: a context marker |
| 14 | ISSUE: the `!opens` branch (`diff_tree.go` ~673) prints a removed entry on its one-line form, which reads as a removed entry; its comment says such entries have no block form, which is false (`WriteListEntry` writes one) | `box { item k [ a b ] }` to `box { item k { } }` gives `~ box item k`, `- item k [ a b ]` | Use the block form, as for grouped entries; test it |
| 15 | ISSUE: the `beneath` arm of `diffContainerInline` (and its forwarding through `diffContainer`, `diffPresenceContainer`, `diffFlex`, `diffListEntry`) is unreachable while `maxInlineDepth` is 1, but its comments describe it as live | - | Drop it (ai/rules/simplicity.md), keep the flag on the list walkers |
| 16 | ISSUE: `emitEnclosedRemoved`'s comment says rows sit between the opening and closing lines "as the original printed them"; for a grouped list neither form is the original's, and the two removed rows differ in form; untested | Original `next { interface { ppp0 2; eth0 3 } }`, modified `next { interface { ppp0 } }` | Correct the comment, add the test, consider a consistent form |
| 17 | NIT: the unreachable `panic` (~662) and silent `ok` checks (~630, ~642): prove the walker interface by type; 8-parameter signatures and a threaded bool suggest a small walk struct; `diff_tree.go` is at 999 lines (split the fold helpers) | - | - |

### From the review of c086158e47 (editor on the active configuration)

| # | Finding | Failing input | Fix direction |
|---|---------|---------------|---------------|
| 18 | ISSUE: messages and fix lines from the peer pass, plugin verifiers and section checks name the written key, which in the editor addresses the deactivated twin (`cli/validator.go` ~420, ~615-651) | `repeatedBGPPeer` with `session asn remote` removed from the active `peer edge`: warning says `fix: set bgp peer edge session asn remote <value>`, which writes into the inactive twin; line number lands in `inactive: peer edge {` | `activeTree` returns a promoted-key to candidate-storage-key translation; apply it to `peerAddr` and fix paths |
| 19 | ISSUE: no test pins that secret checks read the whole candidate (`validator.go` ~426, ~436) | A `ze:sensitive` leaf set to the display placeholder inside an `inactive:` block | Test through `Validate` and `ValidateTransition`, with an active-block control |
| 20 | ISSUE: no test through the editor session path (`ValidateTransition(OriginalContent(), WorkingContent())`, set+meta via `ParseWithMeta`); unconfirmed whether set+meta even carries an inactive list-entry twin | - | `.et` tests: Tab on a reference inside a deactivated block; `commit verify` over an inactive twin peer or hop |
| 21 | NIT: stale clone comment in `bgpPeerErrors` (~360-367); "built once" wrong for `ValidateTransition` (comment ~156-166 and yang-config-design.md ~1244-1250); commit message overclaims "#N never offered" for lists that allow duplicates; nested repeats and the `c.data` schema-failure branches untested | - | - |

## Notes for the next session

- Run tests through `./le test unit pkg path <dir>/ [run <regex>]` (the tags matter) and `./le test bgp parse ...`; raw `go test` misses feature tags.
- Known reds not from this work: `TestBackendWalkIfaceVppMirrorAndWireguard` (Linux only); bgp/config `TestPolicyFinal*`, web `TestWebTerminalChangesDisplaysInactiveCandidateUntilCommit`, `TestGraphicalLeafListReplacementUsesCandidate` (other sessions' policy/web work); parse `iface-missing-backend-host-verdict`, `dataplane-kernel-defaults-accepted`, `sysctl-mpls-ttl-propagate-refused`; 17 ExaBGP api tests, identical on 2026-12-03.
- A changed test expectation goes to the `ze-test-judge` skill; a change to a Design decisions row needs Thomas's `decision-change` from his terminal.
