# Tooling one-off defects: recovered historical evidence

Companion to the design candidate, spec-tooling-one-off-defects (closed 2026-11-11).
These are historical diagnostics, not current lint results, executed repair
proof, or evidence that contention caused a failure. Counts measure the retained
selection only. Described commands are historical producers, not rerun instructions.
No build or test ran during this recovery.

## Transcript provenance

Source directory:
`/home/thomas/.claude/projects/-home-thomas-Code-github-com-ze-software-ze-main/ed626c22-d6a4-4293-a5f7-287a2deb8cf2/subagents/`.
Record numbers identify JSONL records. Producer matching uses the earliest
timestamped assistant call with the result's tool-use ID, not duplicate progress
records. Only diagnostic and failure payloads are retained. Conversation text,
unrelated listings and private context are omitted.

| Key | Incident | Transcript | SHA256 |
|-----|----------|------------|--------|
| A | `0723d7d26a` | `agent-aaa7b7fb8c8f1d346.jsonl` | `0036a334bfbaa346737e9d75c97cd6476ff9121e326b833f565303ba45d7f1e7` |
| B | `e6474aa200` | `agent-a44298c6a9a5c4f6e.jsonl` | `f494c2931f4324a96574dd38ee98c01e62c7ed28dcd9b2fec1ca19a6a3b30400` |
| C | `2f36373081` | `agent-a682d689fbed3ad75.jsonl` | `037d80489b23a07a122ab07628d05c68dd801ff0891a6a58b0109e2b607345d4` |
| D | `043c682d24` | `agent-a4ebbbfe3603ca451.jsonl` | `3236fd28a527c5a8cd005bac30c8a02b9320dff96989871afc179194daecc85b` |

Original log roots, relative to `tmp/verify-worktree-logs/`:

| Key | Root |
|-----|------|
| A | `20261027T022750.337309046Z-p800009-r1-0723d7d26a13/changed-1676726763` |
| B | `20261027T064148.663533702Z-p2790354-r1-e6474aa20051/changed-1333725753` |
| C | `20261027T121702.432354012Z-p871905-r1-2f36373081fd/changed-4011048196` |
| D | `20261027T162248.310939435Z-p3115964-r1-043c682d241d/changed-1950980948` |

These paths identify inputs, not presently available logs. Raw contexts, flavor
boundaries, omitted diagnostics and uncaptured cases remain unavailable.

## Bounded October naming reconstruction

This is a reconstruction, not the recovered
`job-enum-post-framing-canonical-rfc-check-f8aecd88.log` or its indexed final-proof
archive. Those originals remain missing. E reports applying the historical
`1720f2b6cd` naming semantics to 4995 committed eligible files and four documented
probes: seven committed findings plus two probe findings; the other two probes
pass naming. That census was not rerun here and remains audit-reported.

Direct inspection in this recovery read historical `judgeTestFileName`,
`CarrierFor` and `scanGoTags` in `internal/le/rfc/`, the marker/rename diffs below,
and archive headers and ancestry. These support the bounded reconstruction, not
authenticity of the missing run or proof that any runtime defect was repaired.

| Historical carrier | Disposition / evidence boundary |
|--------------------|---------------------------------|
| BGP CLI `rfc8277_vpn_consumer_test.go` | Naming marker at `d3e5b4a770`; diff inspected |
| FSM `rfc4271_start_ignore_test.go` | Naming marker at `d3e5b4a770`; diff inspected |
| RIB `rfc8277_json_withdraw_test.go` | Naming marker at `d3e5b4a770`; diff inspected |
| Reactor `flowspec_forward_mixed_test.go` | Rename at `a184a563d1`; diff inspected; stored RFC8955-4-3 negative discrimination names renamed carrier, inspected as stored evidence only |
| PPP `rfc1661_transition_cells_test.go` | Naming marker at `39798d536a`; diff inspected |
| IPC `rpc_decode_nlri_context_test.go` | Rename at `d3e5b4a770`; diff inspected; stored RFC8277-2.4-1 positive/negative records name renamed carrier, inspected as stored evidence only |
| OSPF `rfc5250_dd_capability_test.go` | Naming marker at `875eaecb9b`; diff inspected |
| EAP `rfc5216_resumption_defect_test.go` probe | Marker at `f201867a36`; deletion at `37dbe54095` inspected. Replacement implementation/proof at that commit is E-reported, not inspected here |
| RS `rfc4271_replacement_red_test.go` probe | Preserved red probe; runtime obligation was separately owned by `spec-bgp-one-off-defects` (closed). Naming disposition cannot close it |

The archive is `plan/records/rfc-verdict-test-fix-pass/data/`.
RS archive commit `a9ddcd495ec822e6d252e07dbad984730ca82b12`
(`2026-10-01T10:13:58+01:00`) and EAP/two-YANG archive commit
`0f7c52a0150b99bcf0b5b0e6a89152707d64ee3d`
(`2026-10-02T14:29:06+01:00`) were directly confirmed ancestors of `1720f2b6cd`.
The RS header calls the probe untagged and red on purpose. EAP and the two YANG
headers identify copies of untracked red tests and their owning specs. The two
YANG probes are `loader_rfc7950_structural_red_test.go.txt` and
`validator_mandatory_rfc7950_red_test.go.txt`. E's reported EAP/YANG byte equality
after header removal and RS October 6 transcript equality were not independently
checked here. Archives predating the incident are bounded inputs, not the
incident's authentic final inventory.

For the two June backfill obligations, directly read history shows
`361e7c0b8f` adds one generic user-reported pattern and `2cff2050ac` creates two
journal rows without exact inventories. This establishes neither two distinct
original incidents nor completed backfills. Both still need the original June
authoring/August migration conversation or owner-held technique, predicate and
inventory evidence; current naming repairs cannot supply that census.

## Coordinate lint excerpts

A producer 89 at `2026-10-27T05:48:14.033Z` selected coordinate diagnostics
from `11-go-lint-run-changed.log`, cut to 260 characters, then sorted uniquely.
Result 93 at `2026-10-27T05:48:16.740Z` retained these 11 lines. Typecheck
headers were excluded by the coordinate pattern. Result 100 at
`2026-10-27T05:48:22.475Z`, from producer 96 at `05:48:19.777Z`, separately
showed `internal/component/ike/engine/apply.go:1: : #` typecheck headers.

```text
internal/appliance/cache_download_test.go:16:29: `Cancelling` is a misspelling of `Canceling` (misspell)
internal/component/gnmi/get_test.go:166:6: stringXbytes: suggestion: !bytes.Equal(val.GetJsonVal(), ietf.GetJsonIetfVal()) (gocritic)
internal/component/ike/engine/ike_auth_algorithms_test.go:207:91: undefined: ikecrypto.ENCR_CHACHA20_POLY1305
internal/component/ike/engine/ike_auth_algorithms_test.go:221:58: undefined: ikecrypto.ENCR_CHACHA20_POLY1305 (typecheck)
internal/component/l2tp/subsystem.go:95:1: typeDefFirst: definition of type 'Subsystem' should appear before its methods (gocritic)
internal/le/test/deployment/actions.go:34:38: string `run` has 11 occurrences, make it a constant (goconst)
internal/le/test/qemu/actions.go:106:12: string `installer` has 3 occurrences, make it a constant (goconst)
internal/le/test/qemu/actions.go:66:47: string `run` has 16 occurrences, make it a constant (goconst)
internal/le/test/qemu/alltests.go:228:9: string `installer` has 3 occurrences, make it a constant (goconst)
internal/le/test/qemu/install.go:116:10: string `installer` has 3 occurrences, make it a constant (goconst)
internal/le/test/qemu/stress.go:97:12: string `run` has 16 occurrences, make it a constant (goconst)
```

B producers 252 at `2026-10-27T10:16:59.768Z` and 260 at
`2026-10-27T10:17:07.065Z` selected `^[a-z].*\.go:[0-9]+:[0-9]+: ` from
`09-go-lint-run-changed.log`, cut to 200 characters, sorted and deduplicated.
Results 256 at `2026-10-27T10:17:03.231Z` and 264 at
`2026-10-27T10:17:10.101Z` displayed the first 60 and positions 61–200.
The union below contains 184 coordinate lines, or 153 after coordinate removal
and deduplication. Neither number certifies the historical estimate of 138 or
the complete 1272-line log. The `orderedTransportChild` suffix was cut and is
not reconstructed. Flavor boundaries and source context remain missing.

```text
internal/appliance/cache_download_test.go:16:29: `Cancelling` is a misspelling of `Canceling` (misspell)
internal/component/bgp/plugins/nlri/mvpn/types.go:192:14: newMVPN - routeType always receives MVPNIntraASIPMSIAD (1) (unparam)
internal/component/bgp/plugins/nlri/vpn/types.go:128:32: parseVPNAnnounce - safi always receives SAFIVPN (128) (unparam)
internal/component/bgp/plugins/rib/rib_pipeline_bestfact_test.go:113:4: badLock: defer is missing, mutex is unlocked immediately (gocritic)
internal/component/bgp/reactor/delay_open_regression_test.go:38:10: Error return value is not checked (errcheck)
internal/component/bgp/reactor/delay_open_test.go:53:26: Error return value is not checked (errcheck)
internal/component/cli/editor_commit.go:740:2: rangeValCopy: each iteration copies 160 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go:102:3: rangeValCopy: each iteration copies 160 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go:163:2: rangeValCopy: each iteration copies 160 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go:184:6: slicesbackward: backward loop over slice can be modernized using slices.Backward (modernize)
internal/component/cli/editor_create_entry.go:250:2: rangeValCopy: each iteration copies 160 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go:287:3: rangeValCopy: each iteration copies 160 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go:293:2: rangeValCopy: each iteration copies 160 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go:370:2: rangeValCopy: each iteration copies 168 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go:42:2: rangeValCopy: each iteration copies 160 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go:528:2: rangeValCopy: each iteration copies 160 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go:531:2: rangeValCopy: each iteration copies 168 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go:56:3: rangeValCopy: each iteration copies 160 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go:588:3: return both a `nil` error and an invalid value: use a sentinel error instead (nilnil)
internal/component/cli/editor_create_entry.go:616:3: rangeValCopy: each iteration copies 168 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go:68:4: rangeValCopy: each iteration copies 160 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go:732:3: ruleguard: negated condition with an else -- swap the branches and test changeUser(e.originalPath, path) == replacedUser (gocritic)
internal/component/cli/editor_create_entry.go:849:3: ifElseChain: rewrite if-else to switch statement (gocritic)
internal/component/cli/editor_create_entry_review_test.go:297:5: ruleguard: negated condition with an else -- swap the branches and test content == "" (gocritic)
internal/component/config/meta.go:440:18: appendAssign: append result not assigned to the same slice (gocritic)
internal/component/config/meta.go:442:18: appendAssign: append result not assigned to the same slice (gocritic)
internal/component/gnmi/get_test.go:166:6: stringXbytes: suggestion: !bytes.Equal(val.GetJsonVal(), ietf.GetJsonIetfVal()) (gocritic)
internal/component/ike/crypto/esp_fixed_test.go:108:5: deferInLoop: Possible resource leak, 'defer' is called in the 'for' loop (gocritic)
internal/component/ike/engine/child.go:214:2: atomictypes: var policyRestoreFailed uint32 may be simplified using atomic.Uint32 (modernize)
internal/component/ike/engine/child.go:680:6: slicesbackward: backward loop over slice can be modernized using slices.Backward (modernize)
internal/component/ike/engine/esp_fixed_test.go:103:5: deferInLoop: Possible resource leak, 'defer' is called in the 'for' loop (gocritic)
internal/component/ike/engine/esp_fixed_test.go:137:5: deferInLoop: Possible resource leak, 'defer' is called in the 'for' loop (gocritic)
internal/component/ike/engine/esp_fixed_test.go:142:5: deferInLoop: Possible resource leak, 'defer' is called in the 'for' loop (gocritic)
internal/component/ike/engine/esp_fixed_test.go:89:5: deferInLoop: Possible resource leak, 'defer' is called in the 'for' loop (gocritic)
internal/component/ike/engine/esp_fixed_test.go:94:5: deferInLoop: Possible resource leak, 'defer' is called in the 'for' loop (gocritic)
internal/component/ike/engine/rfc3948_inner_selector_ordered_transport_test.go:190:63: orderedTransportChild - result 0 (*github.com/ze-software/ze/internal/component/ike/engine.ChildSA) is never used
internal/component/ike/engine/rfc3948_inner_selector_ordered_transport_test.go:25:81: orderedTransportPeers - priorityB always receives 1000 (unparam)
internal/component/ike/engine/rfc3948_inner_selector_transport_test.go:45:51: mustNamePeersAndFix - tunnelPeer always receives "a" (unparam)
internal/component/ike/ipsec/algorithm_support_test.go:246:11: Error return value is not checked (errcheck)
internal/component/l2tp/subsystem.go:95:1: typeDefFirst: definition of type 'Subsystem' should appear before its methods (gocritic)
internal/component/plugin/server/poststartup_report_test.go:16:34: `cancelled` is a misspelling of `canceled` (misspell)
internal/le/ai/rules/actions.go:108:42: string `report` has 4 occurrences, make it a constant (goconst)
internal/le/commit/owed_consumers_test.go:117:1: File is not properly formatted (gofmt)
internal/le/doc/yangcontract/actions_test.go:21:1: File is not properly formatted (gofmt)
internal/le/hookruntime/postbash.go:66:23: stringsseq: Ranging over FieldsSeq is more efficient (modernize)
internal/le/interoplab/l2tp/checkers.go:59:74: string `session IP assigned` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/l2tp/l2tp.go:272:17: string `lac` has 4 occurrences, make it a constant (goconst)
internal/le/interoplab/l2tp/mandatory_avp.go:120:25: string `lac` has 4 occurrences, make it a constant (goconst)
internal/le/interoplab/l2tp/mandatory_avp.go:130:40: mandatoryAVPRefusal - result 0 (uint16) is never used (unparam)
internal/le/interoplab/l2tp/mandatory_avp.go:50:35: string `session IP assigned` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/l2tp/mandatory_avp_test.go:20:2: appendCombine: can combine chain of 2 appends into one (gocritic)
internal/le/interoplab/pppoe/check_ac.go:124:26: string `eth0` has 3 occurrences, but such constant `replayInterface` already exists (goconst)
internal/le/interoplab/pppoe/check_ac.go:248:21: string `-TERM` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_helpers.go:56:59: string `link` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_helpers.go:85:45: string `dev` has 5 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go:169:18: string `add` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go:170:25: string `dev` has 5 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go:171:33: string `eth0` has 3 occurrences, but such constant `replayInterface` already exists (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go:182:65: string `-TERM` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go:281:17: ST1005: error strings should not be capitalized (staticcheck)
internal/le/interoplab/pppoe/check_lifecycle.go:59:62: string `/proc/net/pppoe` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle_wire.go:256:12: ST1005: error strings should not be capitalized (staticcheck)
internal/le/interoplab/pppoe/check_lifecycle_wire.go:259:12: ST1005: error strings should not be capitalized (staticcheck)
internal/le/interoplab/pppoe/check_lifecycle_wire.go:262:12: ST1005: error strings should not be capitalized (staticcheck)
internal/le/interoplab/pppoe/check_lifecycle_wire.go:265:12: ST1005: error strings should not be capitalized (staticcheck)
internal/le/interoplab/pppoe/check_padr_replay.go:242:64: string `-TERM` has 3 occurrences, make it a constant (goconst)
internal/le/job/contention_test.go:896:37: age - by always receives 2 * StallDefault (3600000000000) (unparam)
internal/le/repo/changed/actions.go:21:12: string `list` has 3 occurrences, make it a constant (goconst)
internal/le/repo/rewrite/actions.go:20:15: string `rewrite` has 3 occurrences, make it a constant (goconst)
internal/le/rfc/check_status.go:439:33: hugeParam: meta is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/lowerlayer_corpus_test.go:85:58: hugeParam: meta is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/meta.go:330:7: hugeParam: m is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/meta.go:350:7: hugeParam: m is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/meta.go:353:7: hugeParam: m is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/meta.go:363:7: hugeParam: m is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/meta.go:832:33: hugeParam: meta is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/priority.go:182:2: ifElseChain: rewrite if-else to switch statement (gocritic)
internal/le/rfc/profilecoverage_test.go:142:24: embedlit: embedded field type can be removed from struct literal (modernize)
internal/le/rfc/provenshare.go:119:17: hugeParam: meta is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/session/actions.go:20:15: string `ensure` has 3 occurrences, make it a constant (goconst)
internal/le/setup/actions.go:71:12: string `install` has 3 occurrences, but such constant `installVerb` already exists (goconst)
internal/le/site/rfcprofiles_test.go:32:28: embedlit: embedded field type can be removed from struct literal (modernize)
internal/le/site/terminaldemo/actions.go:81:25: string `check` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/image_pins.go:18:42: regexpSimplify: can re-write `^[0-9]+\.[0-9]+\.[0-9]+$` as `^\d+\.\d+\.\d+$` (gocritic)
internal/le/site/terminaldemo/image_pins.go:32:15: G304: Potential file inclusion via variable (gosec)
internal/le/site/terminaldemo/manifest.go:249:36: string `.cast` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/manifest.go:251:56: string `.png` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/pty.go:176:8: string `--timeout` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/pty.go:293:147: string `Source` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/pty.go:46:2: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/readme_carrier.go:133:43: string `--user` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/readme_carrier.go:191:17: G304: Potential file inclusion via variable (gosec)
internal/le/site/terminaldemo/readme_select.go:210:16: string `.png` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/render.go:161:22: string `check` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/render.go:661:18: string `.cast` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/retire.go:151:7: string `cast` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/retire.go:152:10: string `.cast` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/retire.go:156:10: string `.webm` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/retire.go:158:10: string `.png` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/retire.go:38:3: rangeValCopy: each iteration copies 216 bytes (consider pointers or indexing) (gocritic)
internal/le/site/terminaldemo/scenarios.go:466:185: string `203.0.113.1` has 5 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios.go:509:6: func terminatePID is unused (unused)
internal/le/site/terminaldemo/scenarios.go:524:6: func runBounded is unused (unused)
internal/le/site/terminaldemo/scenarios.go:535:5: var execCommandContext is unused (unused)
internal/le/site/terminaldemo/scenarios.go:539:6: type osExecCmd is unused (unused)
internal/le/site/terminaldemo/scenarios.go:543:21: func (*osExecCmd).CombinedOutput is unused (unused)
internal/le/site/terminaldemo/scenarios.go:545:6: func commandContext is unused (unused)
internal/le/site/terminaldemo/scenarios_routing.go:201:19: string `established` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_routing.go:234:47: string `customer` has 9 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_routing.go:90:7: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_showcase_control.go:151:41: filepathJoin: "/proc" contains a path separator (gocritic)
internal/le/site/terminaldemo/scenarios_showcase_control.go:57:34: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_showcase_control.go:71:15: G304: Potential file inclusion via variable (gosec)
internal/le/site/terminaldemo/scenarios_showcase_control.go:90:14: G304: Potential file inclusion via variable (gosec)
internal/le/site/terminaldemo/scenarios_showcase_control.go:97:24: stringsseq: Ranging over FieldsSeq is more efficient (modernize)
internal/le/site/terminaldemo/scenarios_showcase_control.go:99:3: slicescontains: Loop can be simplified using slices.Contains (modernize)
internal/le/site/terminaldemo/scenarios_showcase.go:144:16: string `customer` has 9 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_showcase_network.go:159:159: string `--max-time` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_showcase_network.go:68:16: G304: Potential file inclusion via variable (gosec)
internal/le/site/terminaldemo/terminaldemo_test.go:206:44: filepathJoin: "../../../.." contains a path separator (gocritic)
internal/le/site/terminaldemo/validate_policy_evidence.go:198:19: string `established` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_policy_evidence.go:254:46: string `customer` has 9 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_policy_evidence.go:289:17: G304: Potential file inclusion via variable (gosec)
internal/le/site/terminaldemo/validate_runtime.go:191:45: string `--user` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_showcase.go:157:51: string `bgp-rib` has 5 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_showcase.go:41:4: string `customer` has 9 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_showcase.go:42:11: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_showcase_topics.go:66:14: string `Source` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_bfd.go:109:14: string `absent` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_bfd.go:131:23: string `172.29.0.2` has 6 occurrences, but such constant `showcaseFRRRouterID` already exists (goconst)
internal/le/site/terminaldemo/validate_topic_bfd.go:152:52: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_ipsec.go:244:75: string `172.30.0.1` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_ospf.go:33:57: string `172.29.0.2` has 6 occurrences, but such constant `showcaseFRRRouterID` already exists (goconst)
internal/le/site/terminaldemo/validate_topic_ospf.go:43:14: string `absent` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topics.go:57:19: string `--timeout` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_traffic.go:108:7: string `absent` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_traffic.go:155:83: string `--max-time` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_vrrp.go:176:22: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_vrrp.go:58:24: string `203.0.113.1` has 5 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_vrrp.go:86:14: string `absent` has 4 occurrences, make it a constant (goconst)
internal/le/test/deployment/actions.go:34:38: string `run` has 11 occurrences, make it a constant (goconst)
internal/le/test/deployment/l2tp.go:233:30: string `NET_ADMIN` has 3 occurrences, make it a constant (goconst)
internal/le/test/deployment/l2tp.go:247:30: string `add` has 4 occurrences, but such constant `ipAdd` already exists (goconst)
internal/le/test/deployment/vppiface.go:186:30: string `NET_ADMIN` has 3 occurrences, make it a constant (goconst)
internal/le/test/deployment/vppifacescenarios.go:222:17: string `wireguard` has 4 occurrences, make it a constant (goconst)
internal/le/test/deployment/wireguardproof.go:25:36: string `left` has 4 occurrences, make it a constant (goconst)
internal/le/test/deployment/wireguardproof.go:28:11: string `wireguard` has 4 occurrences, make it a constant (goconst)
internal/le/test/deployment/wireguardproof.go:29:27: string `NET_ADMIN` has 3 occurrences, make it a constant (goconst)
internal/le/test/deployment/wireguardproof.go:41:36: filepathJoin: "internal/le/test/deployment/testdata/Dockerfile.wireguard" contains a path separator (gocritic)
internal/le/test/deployment/wireguardproof.go:88:25: string `10.88.0.2` has 3 occurrences, make it a constant (goconst)
internal/le/test/deployment/wireguardproof.go:92:19: string `add` has 4 occurrences, but such constant `ipAdd` already exists (goconst)
internal/le/test/qemu/actions.go:106:12: string `installer` has 3 occurrences, make it a constant (goconst)
internal/le/test/qemu/actions.go:66:47: string `run` has 16 occurrences, make it a constant (goconst)
internal/le/test/qemu/alltests.go:228:9: string `installer` has 3 occurrences, make it a constant (goconst)
internal/le/test/qemu/install.go:116:10: string `installer` has 3 occurrences, make it a constant (goconst)
internal/le/test/qemu/stress.go:97:12: string `run` has 16 occurrences, make it a constant (goconst)
internal/le/test/qemu/vpnproof.go:58:17: G304: Potential file inclusion via variable (gosec)
internal/le/test/qemu/vpnproof.go:63:20: G304: Potential file inclusion via variable (gosec)
internal/le/verify/actions.go:38:12: string `run` has 3 occurrences, make it a constant (goconst)
internal/le/verify/deps/actions.go:26:13: string `check` has 3 occurrences, make it a constant (goconst)
internal/le/verify/deps/actions.go:40:13: string `run` has 3 occurrences, make it a constant (goconst)
internal/le/workflowcheck/workflowcheck_test.go:235:3: ruleguard: negated condition with an else -- swap the branches and test third == "" (gocritic)
internal/plugins/iface/dhcp/dhcp_linux.go:206:53: `cancelled` is a misspelling of `canceled` (misspell)
internal/plugins/iface/dhcp/dhcp_linux.go:49:13: `cancelled` is a misspelling of `canceled` (misspell)
internal/plugins/iface/dhcp/dhcp_v4_rig_linux_test.go:304:32: (*logCapture).countWith - level always receives slog.LevelWarn (4) (unparam)
internal/plugins/iface/netlink/manage_linux.go:662:5: errorsastype: errors.As can be simplified using AsType[netlink.LinkNotFoundError] (modernize)
internal/plugins/iface/vpp/health_test.go:54:23: net.Listen must not be called. use (*net.ListenConfig).Listen (noctx)
internal/plugins/iface/vpp/health_test.go:56:2: Error return value is not checked (errcheck)
internal/plugins/iface/vpp/health_test.go:71:23: net.Listen must not be called. use (*net.ListenConfig).Listen (noctx)
internal/plugins/ldp/rfc5036_init_unknown_tlv_test.go:38:6: errorsastype: errors.As can be simplified using AsType[*unknownTLVError] (modernize)
internal/plugins/log/cmd/handlers_test.go:339:2: Error return value is not checked (errcheck)
internal/plugins/log/cmd/handlers_test.go:355:14: Error return value is not checked (errcheck)
internal/plugins/log/cmd/handlers_test.go:384:12: Error return value is not checked (errcheck)
internal/plugins/log/cmd/handlers_test.go:388:12: Error return value is not checked (errcheck)
internal/plugins/log/cmd/handlers_test.go:399:14: Error return value is not checked (errcheck)
internal/plugins/log/cmd/handlers_test.go:400:3: Error return value is not checked (errcheck)
internal/plugins/trafficusage/attach_linux.go:33:12: string `GPL` has 3 occurrences, make it a constant (goconst)
internal/plugins/trafficusage/program_linux.go:90:19: string `GPL` has 3 occurrences, make it a constant (goconst)
internal/test/fixture/plugin_fixture_16_network.go:35:1: File is not properly formatted (gofmt)
internal/test/fixture/register_bgp_delay_open.go:124:80: non-wrapping format verb for fmt.Errorf. Use `%w` to format errors (errorlint)
internal/test/fixture/register_bgp_delay_open.go:73:80: non-wrapping format verb for fmt.Errorf. Use `%w` to format errors (errorlint)
internal/test/fixture/ui_fixture_display_fill_completion.go:324:25: displayFillOpenPTY - rows always receives 50 (unparam)
internal/test/fixture/ui_fixture_le_evidence_answers.go:223:28: runLEEvidenceAnswers$2 - status always receives "" (unparam)
internal/test/fixture/ui_fixture_le_rfc_answers.go:252:3: stringsbuilder: using string += string in a loop is inefficient (modernize)
```

## Functional failure excerpts

Only failure lines and relevant failure details are retained below. Source-log
line prefixes are retained where the original grep emitted them. Passing cases,
progress counters, listings and unrelated output are omitted. Repeated names in
different incidents remain separate observations. IDs are local to that run and
suite. These excerpts do not establish the cause of a failure.

### A functional

Producer 110 at `2026-10-27T05:48:37.241Z` → result 114 at `2026-10-27T05:48:40.232Z`: unique
`TEST FAILURE: ID name` selection from `12-test-functional-gating.log`.

```text
TEST FAILURE: 12 appliance-mpls-qemu
TEST FAILURE: 142 bgp-rr-rpki-pending-withdraw-relay
TEST FAILURE: 143 bgp-rr-rpki-revalidate-relay
TEST FAILURE: 166 bgp-rs-rpki-pending-withdraw-relay
TEST FAILURE: 167 bgp-rs-rpki-revalidate-relay
TEST FAILURE: 16 crash-capture-panic-harvest-qemu
TEST FAILURE: 17 verify-scope-freshness-scoped
TEST FAILURE: 206 le-binary-dispatches
TEST FAILURE: 208 le-checks-answers
TEST FAILURE: 20 bgp-bfd-shared-session-widens
TEST FAILURE: 210 le-completion-shells
TEST FAILURE: 213 le-discovery-answers
TEST FAILURE: 219 le-feature-answers
TEST FAILURE: 230 concurrent-config-commit
TEST FAILURE: 239 le-rules-answers
TEST FAILURE: 243 le-vendor-web-answers
TEST FAILURE: 299 web-only-interrupt-graceful
TEST FAILURE: 301 web-tool-decode
TEST FAILURE: 32 ipsec-unbound-inner-address-unique
TEST FAILURE: 41 api-peer-create-delete-rib
TEST FAILURE: 46 api-peer-save
TEST FAILURE: 516 login-on-tree
TEST FAILURE: 839 rpki-revalidate-late-sync
TEST FAILURE: 86 audit-config-commit
```

Producer 298 at `2026-10-27T05:52:40.251Z` → result 302 at
`2026-10-27T05:52:43.082Z`: first three TACACS matches cut200, selected web
context cut220/head14. Producer 310 at `05:52:53.619Z` → result 314 at
`05:52:56.880Z`: web IDs 3/47/69 cut200, then 12-line web and 10-line TACACS
contexts cut240. This recovers five web names, not the complete seven-case set.

```text
2695:16.5s    344/375  FAIL  344  tacacs-key-required
4805:102.9s   47/103  FAIL  47  test/web/interface-configured-display.wb
4806:102.9s   3/103  FAIL  3  test/web/admin-command-posts-argument.wb
4846:11.5s    69/103  FAIL  69  test/web/nav-telemetry.wb
90.2s    49/103  FAIL  49  test/web/lg-error-fragment.wb
✗ Failed to connect: No such file or directory (os error 2) (after 5 retries - daemon may be busy or unresponsive)
91.0s    48/103  FAIL  48  test/web/interface-mac-override.wb
```

### B functional

Producer 278 at `2026-10-27T10:17:25.171Z` → result 282 at
`2026-10-27T10:17:28.649Z`: failure grep excluding `send failed` and `level=`,
cut220/head40 plus tail30 cut220, from `12-test-functional-gating.log`.
The seven reload timeout IDs are 13, 19, 30, 41, 42, 46 and 104.

```text
1400:TEST FAILURE: 142 bgp-rr-rpki-pending-withdraw-relay
1505:TEST FAILURE: 143 bgp-rr-rpki-revalidate-relay
1612:TEST FAILURE: 166 bgp-rs-rpki-pending-withdraw-relay
1714:TEST FAILURE: 167 bgp-rs-rpki-revalidate-relay
1819:TEST FAILURE: 841 rpki-revalidate-late-sync
1902:TEST FAILURE: 863 session-editor-commit-confirmed-accept
1967:TEST FAILURE: 925 storage-bfd-restart
2832:TEST FAILURE: 3 bfd-pinned-profile-edit-up-live
2868:TEST FAILURE: 13 bgp-bfd-profile-edit-live
2994:TEST FAILURE: 19 bgp-bfd-removed-live
3121:TEST FAILURE: 20 bgp-bfd-shared-session-widens
3157:TEST FAILURE: 30 bgp-filter-irr-loaded-over-ssh
3273:TEST FAILURE: 41 bgp-rpki-added-live
3342:TEST FAILURE: 42 bgp-rpki-attach-live
3430:TEST FAILURE: 46 commit-verify-reject
3484:TEST FAILURE: 104 request-reload-promotes-operator-file
```

Producer 287 at `2026-10-27T10:17:33.313Z` → result 291 at
`2026-10-27T10:17:36.654Z`: selected failure lines, first 200 positions,
additional numeric exclusions, cut200/head60. Those numeric exclusions removed
web ID 3 too. The summary retains 22 web IDs but only 21 names. ID 3 remains
unidentified in this run: A's ID 3 is not evidence of B's name.

```text
4072:TEST FAILURE: 131 deprecated-bare-config
4105:TEST FAILURE: 206 le-binary-dispatches
4136:TEST FAILURE: 208 le-checks-answers
4167:TEST FAILURE: 213 le-discovery-answers
4198:TEST FAILURE: 219 le-feature-answers
4229:TEST FAILURE: 230 le-placement-answers
4260:TEST FAILURE: 239 le-rules-answers
4291:TEST FAILURE: 243 le-vendor-web-answers
5039:138.8s   28/103  FAIL  28  test/web/commit-smoke.wb
5041:139.9s   17/103  FAIL  17  test/web/cli-copy-rename-existing.wb
5042:139.9s   4/103  FAIL  4  test/web/admin-nav.wb
5043:139.9s   45/103  FAIL  45  test/web/fragment-list.wb
5061:63.2s    11/103  FAIL  11  test/web/chaos-stream-swaps.wb
5116:59.7s    47/103  FAIL  47  test/web/interface-configured-display.wb
5186:46.1s    81/103  FAIL  81  test/web/set-value-persists.wb
5219:1.3s     74/103  FAIL  74  test/web/scenario-interface-setup.wb
5221:1.8s     9/103  FAIL  9  test/web/bgp-summary-live.wb
5222:1.9s     88/103  FAIL  88  test/web/web-i18n-fr.wb
5224:1.0s     89/103  FAIL  89  test/web/web-mobile-layout.wb
5225:1.0s     87/103  FAIL  87  test/web/web-error-toast.wb
5226:977ms    85/103  FAIL  85  test/web/tool-bgp-decode.wb
5227:576ms    101/103  FAIL  101  test/web/workbench-shell.wb
5229:603ms    90/103  FAIL  90  test/web/web-on-tree.wb
5230:10.6s    84/103  FAIL  84  test/web/theme-toggle.wb
5232:299ms    75/103  FAIL  75  test/web/scenario-multi-peer.wb
5233:0ms      10/103  FAIL  10  test/web/chaos-error-fragment.wb
5234:360ms    43/103  FAIL  43  test/web/fragment-container.wb
5235:435ms    29/103  FAIL  29  test/web/config-download-edit-gated.wb
5236:396ms    18/103  FAIL  18  test/web/cli-edit-nav.wb
5237:fail  81/103  78.6%  603.8s  failed 22 [3, 4, 9, 10, 11, 17, 18, 28, 29, 43, 45, 47, 74, 75, 81, 84, 85, 87, 88, 89, 90, 101]
5835:TEST FAILURE: 17 verify-scope-freshness-scoped
```

### C functional

Producer 237 at `2026-10-27T14:52:31.020Z` → result 241 at
`2026-10-27T14:52:34.601Z`: `TEST FAILURE` grep cut120, selected source-log
ranges cut300, from `12-test-functional-gating.log`.

```text
1396:TEST FAILURE: 41 api-peer-create-delete-rib
1508:TEST FAILURE: 142 bgp-rr-rpki-pending-withdraw-relay
1613:TEST FAILURE: 143 bgp-rr-rpki-revalidate-relay
1720:TEST FAILURE: 166 bgp-rs-rpki-pending-withdraw-relay
1822:TEST FAILURE: 167 bgp-rs-rpki-revalidate-relay
1926:TEST FAILURE: 576 modify-oversize-suppress
2028:TEST FAILURE: 782 rfc9234-rs-client-learned-not-upward
2130:TEST FAILURE: 841 rpki-revalidate-late-sync
3411:TEST FAILURE: 206 le-binary-dispatches
3442:TEST FAILURE: 208 le-checks-answers
3473:TEST FAILURE: 213 le-discovery-answers
3504:TEST FAILURE: 219 le-feature-answers
3535:TEST FAILURE: 230 le-placement-answers
3566:TEST FAILURE: 239 le-rules-answers
3597:TEST FAILURE: 243 le-vendor-web-answers
3628:TEST FAILURE: 250 pipe-local-command
3978:TEST FAILURE: 3 client-backup-start
4861:TEST FAILURE: 17 verify-scope-freshness-scoped
  cmd seq=1 (le test local-data-coverage): foreground helper did not exit within 2m15s; a process the test does not wait for is cmd=background
  cmd seq=1 (le test fixture managed/client-backup-start): foreground helper did not exit within 10s; a process the test does not wait for is cmd=background
```

### D functional

Producer 166 at `2026-10-27T18:53:01.501Z` → result 174 at
`2026-10-27T18:53:07.210Z`: broad `FAIL|fail|timeout|TIME` grep,
cut250/head50, from `12-*.log`. Only six plugin cases were captured, not the
whole 4639-line log. Relevant observer details remain cut at the original limit.

```text
1407:TEST FAILURE: 41 api-peer-create-delete-rib
1519:TEST FAILURE: 289 debug-toggle
1553:TEST FAILURE: 618 peer-admin-shutdown
1636:TEST FAILURE: 639 plugin-command-document-too-wide
1670:TEST FAILURE: 721 rbac-web-config-deny
1705:TEST FAILURE: 985 update-text-sr-policy-addpath
1645:observer reported runtime failure: time=runtime level=ERROR msg="ZE-OBSERVER-FAIL: initialize isolated CLI state: exit=124 stdout= stderr=process timed out after 15 seconds" subsystem=test.observer
1679:observer reported runtime failure: time=runtime level=ERROR msg="ZE-OBSERVER-FAIL: web show page did not become available" subsystem=test.observer
1712:FAILED CHECK PEERS: stdin=peer
1725:failed: message mismatch
```

## Selected unit failure payloads

These are selected named failures and their relevant diagnostics, not complete
unit logs. Indentation and tab spacing in selected unit diagnostics were normalized
for readability; these selections are not byte-exact log copies. The normalized
old/new lint blocks below are byte-exact recovered files. All times in the table
are on 2026-10-27, UTC. Result timestamps are
transcript timestamps, not the tests' execution times.

| Key/result | Producer timestamp and selection | Result timestamp |
|------------|----------------------------------|------------------|
| A/40 | 36, `05:47:18.744Z`; failure/panic sort-unique/head60 per 08/09/10 log | `05:47:21.639Z` |
| A/67 | 63, `05:47:45.547Z`; selected tests plus six context lines from 08, cut300 | `05:47:48.235Z` |
| B/52 | 48, `10:12:24.193Z`; failure/panic sort-unique/head40 per 05/08/10/11 log | `10:12:27.295Z` |
| B/77 | 73, `10:12:52.101Z`; DelayOpen context from 11, cut300/head50 | `10:12:56.476Z` |
| B/153 | 149, `10:14:16.491Z`; selected tests from 11/08/10, eight lines, cut260 | `10:14:19.554Z` |
| B/187 | 183, `10:14:46.213Z`; selected CLI contexts from 11, cut200 and cut300/head | `10:14:49.365Z` |
| C/36 | 32, `14:49:04.436Z`; failure/panic grep from 08, head80 | `14:49:07.714Z` |
| C/54 | 50, `14:49:22.477Z`; selected ranges from 08, cut400 | `14:49:25.413Z` |
| D/36 | 32, `18:48:58.430Z`; failure/race/panic grep from 02, head40 | `18:49:01.647Z` |
| D/42 | 38, `18:49:03.778Z`; source-log range 940–1000 from 02 | `18:49:06.815Z` |
| D/67 | 63, `18:49:23.303Z`; failure/panic/timeout grep from 09, head60 | `18:49:26.093Z` |
| D/74 | 70, `18:49:30.288Z`; selected ranges from 09, some cut300 | `18:49:33.162Z` |

### A unit selection

From A/40 and A/67. The timeout is a package-budget failure, not proof of an
individual test's cause. The separate `TestLeafListSequencesAgree` lead remains
in the spec pending its complete trace.

```text
--- FAIL: TestAnswerForwardsWordsAndExitCode (0.00s)
--- FAIL: TestEditorManagerRenameListEntry (2.63s)
--- FAIL: TestEveryStoredDigestMatchesTheTreeItRatchets (0.00s)
--- FAIL: TestNoAgentSurfaceTellsAnAgentToRunAWholeTreeVerify (0.51s)
--- FAIL: TestPartialHealthExplainsScopedEvidence (0.03s)
--- FAIL: TestQEMUActionsIncludeTheHostRun (0.00s)
--- FAIL: TestQuoteBackfillRealCorpusHasNothingLeft (1.97s)
--- FAIL: TestRFC8221ESPEncryptionIsAuthenticated (0.00s)
--- FAIL: TestRootLaunchersArePOSIXShellWithoutPython (0.00s)
--- FAIL: TestSessionStartRendersNoDeferredArtifact (0.24s)
panic: test timed out after 20m0s
    run_test.go:36: action 0 = "vpp-hugepages", want "vpp-hugepages-test"
    run_test.go:36: action 1 = "mpls-boot", want "mpls-boot-test"
    run_test.go:36: action 5 = "installer", want "install-test"
    run_test.go:36: action 6 = "installer-iso", want "install-iso-test"
    run_test.go:36: action 7 = "installer-scenarios", want "install-scenarios-test"
    run_test.go:36: action 8 = "installer-ventoy", want "install-ventoy-test"
        root_launcher_test.go:642: le expands argv as $*, which re-splits an argument on whitespace
    lifecycle_test.go:310: the fixture cannot render plan/release/roadmap.md at all, so nothing above was a decision: roadmap revision unavailable: "HEAD"; fetch the requested history: git rev-parse: exit status 128: fatal: not a git repository (or any of the parent directories): .git
```

### B unit selection

From B/52, B/77 and B/153. B/187 additionally retained the CLI failure
message `one change entry per loaded leaf` and a truncated pending-change parse
error ending `unknown field: listen (did`. Those truncated values cannot be
reconstructed into full expected/actual state.

```text
--- FAIL: TestActionsCarryTheirContracts (0.00s)
    terminaldemo_test.go:44: actions = 5, want 4
--- FAIL: TestChildInstallRollbackFailureIsRecordedInTheSPDLedger (0.00s)
    spd_left_test.go:72: the failed rollback removal was not logged:
--- FAIL: TestNoDirectTimeCalls (0.05s)
    audit_test.go:53: reactor_connection.go contains direct time.Now() call — use clock.Clock instead
--- FAIL: TestSRv6SubscriptionWaitsForPublication (31.05s)
    register_test.go:161: withdrawal did not finish after publication
--- FAIL: TestDiscardDeletesNewlyAddedValue (0.24s)
--- FAIL: TestHomeHeroDerivesFromTheManifest (0.03s)
    home_test.go:800: the homepage template names demonstration ipsec literally
    home_test.go:800: the homepage template names demonstration showcase literally
--- FAIL: TestRenameAndCopyOfMultiLeafKeyEntryChangeOnlyTheFirstValue (0.26s)
    --- FAIL: TestRenameAndCopyOfMultiLeafKeyEntryChangeOnlyTheFirstValue/session_mode_records_read_back_with_the_same_keys (0.25s)
--- FAIL: TestRootLaunchersArePOSIXShellWithoutPython (0.00s)
--- FAIL: TestSessionLoadLargeInputBatched (0.64s)
--- FAIL: TestEveryActionWordIsAVerbOrADeclaringName (0.00s)
--- FAIL: TestNoNameEmbedsAVerbOrTest (0.00s)
--- FAIL: TestNoAgentSurfaceTellsAnAgentToRunAWholeTreeVerify (0.23s)
--- FAIL: TestTheRealCheckoutPassesAndWasRead (4.35s)
--- FAIL: TestNativeRecorderDrivesARealPTYAndWritesAsciicastV2 (20.39s)
    pty_test.go:116: record tape: timed out waiting for the shell to produce output
795:--- FAIL: TestRFC4271DelayOpenBothSidesHold (0.28s)
796-    delay_open_test.go:273: io: read/write on closed pipe
--- FAIL: TestAnswerForwardsWordsAndExitCode (0.01s)
--- FAIL: TestEditorManagerRenameListEntry (0.85s)
--- FAIL: TestEveryStoredDigestMatchesTheTreeItRatchets (0.00s)
--- FAIL: TestPartialHealthExplainsScopedEvidence (0.01s)
--- FAIL: TestQuoteBackfillRealCorpusHasNothingLeft (1.14s)
--- FAIL: TestSessionStartRendersNoDeferredArtifact (0.41s)
```

### C unit selection

From C/36 and C/54. The timing failure is retained as the test's historical
assertion, not a performance measurement or proof of load attribution.

```text
--- FAIL: TestInProcessSpeed (18.10s)
    runner_test.go:254:
         Error:       "18.09543116s" is not less than "15s"
         Messages:    in-process 30s scenario should complete in <15s
--- FAIL: TestRFC4271DelayOpenBothSidesHold (0.30s)
    delay_open_test.go:273: io: read/write on closed pipe
--- FAIL: TestRootLaunchersArePOSIXShellWithoutPython (0.00s)
5021:--- FAIL: TestEditorManagerRenameListEntry (2.65s)
5289:--- FAIL: TestEveryActionWordIsAVerbOrADeclaringName (0.00s)
5292:--- FAIL: TestNoNameEmbedsAVerbOrTest (0.00s)
5295:--- FAIL: TestNoAgentSurfaceTellsAnAgentToRunAWholeTreeVerify (0.19s)
5311:--- FAIL: TestEveryStoredDigestMatchesTheTreeItRatchets (0.00s)
5342:--- FAIL: TestTheRealCheckoutPassesAndWasRead (3.86s)
5441:--- FAIL: TestSessionStartRendersNoDeferredArtifact (0.27s)
5483:--- FAIL: TestNumberParseAllowlistMatchesThisTree (0.26s)
5597:--- FAIL: TestQuoteBackfillRealCorpusHasNothingLeft (1.17s)
5730:--- FAIL: TestAnswerForwardsWordsAndExitCode (0.00s)
5759:--- FAIL: TestPartialHealthExplainsScopedEvidence (0.01s)
--- FAIL: TestBuildTag_SSH_AbsentRESTAuthenticatesConfigUser (12.08s)
    build_tag_ssh_absent_test.go:282: no-SSH REST listener did not start:
```

### D unit selection

From D/36, D/42, D/67 and D/74. The BFD failure occurred in both race and
ordinary unit selections. Its read-loop diagnostic must not disappear behind
the GR survivor failure. This capture alone does not establish a data race.

```text
--- FAIL: TestBFDNegotiatedPublicationJoinsSessionEnd (5.12s)
    peer_run_test.go:880: read loop did not finish while publication was paused
1562:--- FAIL: TestBFDNegotiatedPublicationJoinsSessionEnd (5.05s)
--- FAIL: TestOwedKeyGRPurgeRecoversSurvivor (12.72s)
    --- FAIL: TestOwedKeyGRPurgeRecoversSurvivor/end-of-rib/no-survivor (0.11s)
        rs_withdrawal_convergence_test.go:1690: purge-stale purged 0 of A's routes, want 1
47:--- FAIL: TestRootLaunchersArePOSIXShellWithoutPython (0.01s)
732:--- FAIL: TestRFC4271DelayOpenBothSidesHold (0.28s)
4881:--- FAIL: TestSessionLoadLargeInputBatched (0.53s)
4888:--- FAIL: TestRenameAndCopyOfMultiLeafKeyEntryChangeOnlyTheFirstValue (0.32s)
4889:    --- FAIL: TestRenameAndCopyOfMultiLeafKeyEntryChangeOnlyTheFirstValue/session_mode_records_read_back_with_the_same_keys (0.31s)
4900:--- FAIL: TestDiscardDeletesNewlyAddedValue (0.42s)
4986:--- FAIL: TestEditorManagerRenameListEntry (2.64s)
5255:--- FAIL: TestEveryActionWordIsAVerbOrADeclaringName (0.00s)
5258:--- FAIL: TestNoNameEmbedsAVerbOrTest (0.00s)
5261:--- FAIL: TestNoAgentSurfaceTellsAnAgentToRunAWholeTreeVerify (0.18s)
5277:--- FAIL: TestEveryStoredDigestMatchesTheTreeItRatchets (0.00s)
5309:--- FAIL: TestTheRealCheckoutPassesAndWasRead (5.50s)
5409:--- FAIL: TestSessionStartRendersNoDeferredArtifact (0.23s)
5453:--- FAIL: TestNumberParseAllowlistMatchesThisTree (0.29s)
5567:--- FAIL: TestQuoteBackfillRealCorpusHasNothingLeft (1.78s)
5700:--- FAIL: TestAnswerForwardsWordsAndExitCode (0.00s)
5729:--- FAIL: TestPartialHealthExplainsScopedEvidence (0.01s)
```

## Complete retained normalized lint lists

D producer 213 (`2026-10-27T18:54:01.704Z`) read C's `*lint*.log` and D's
`11-*.log`. Result 217 (`2026-10-27T18:54:19.513Z`) confirmed the old root and
counts. It selected `^[a-zA-Z_./-]+\.go:[0-9]+:[0-9]+: .*`, removed line and
column fields, then sorted uniquely. That path alphabet excludes digits and
other characters. Typecheck headers without both coordinates and nonmatching
messages are excluded. Normalization loses occurrences and flavor identity.
Only the displayed `comm` difference was cut to 220 characters, not these files.

Recovered originals were under
`/home/thomas/.cache/tmp/claude-1000/-home-thomas-Code-github-com-ze-software-ze-main/ed626c22-d6a4-4293-a5f7-287a2deb8cf2/scratchpad/`.
The blocks retain all lines in original order, including their final newline.

### old.txt — 2f36373081

121 lines, 13718 bytes. SHA256:
`b134c08f0057345fc178f344e97cc50228657d5c33db177ec64518066b39ded2`.

```text
internal/appliance/cache_download_test.go: `Cancelling` is a misspelling of `Canceling` (misspell)
internal/component/bgp/reactor/delay_open_regression_test.go: Error return value is not checked (errcheck)
internal/component/bgp/reactor/delay_open_test.go: Error return value is not checked (errcheck)
internal/component/ike/engine/child.go: atomictypes: var policyRestoreFailed uint32 may be simplified using atomic.Uint32 (modernize)
internal/component/ike/engine/child.go: slicesbackward: backward loop over slice can be modernized using slices.Backward (modernize)
internal/component/ike/engine/esp_fixed_test.go: deferInLoop: Possible resource leak, 'defer' is called in the 'for' loop (gocritic)
internal/component/plugin/server/poststartup_report_test.go: `cancelled` is a misspelling of `canceled` (misspell)
internal/le/ai/rules/actions.go: string `report` has 4 occurrences, make it a constant (goconst)
internal/le/commit/owed_consumers_test.go: File is not properly formatted (gofmt)
internal/le/doc/yangcontract/actions_test.go: File is not properly formatted (gofmt)
internal/le/hookruntime/postbash.go: stringsseq: Ranging over FieldsSeq is more efficient (modernize)
internal/le/interoplab/lab.go: ruleguard: negated condition with an else -- swap the branches and test s.ImagesOnDemand (gocritic)
internal/le/interoplab/pppoe/check_ac.go: string `eth0` has 3 occurrences, but such constant `replayInterface` already exists (goconst)
internal/le/interoplab/pppoe/check_ac.go: string `-TERM` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_helpers.go: string `dev` has 5 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_helpers.go: string `link` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go: ST1005: error strings should not be capitalized (staticcheck)
internal/le/interoplab/pppoe/check_lifecycle.go: string `add` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go: string `dev` has 5 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go: string `eth0` has 3 occurrences, but such constant `replayInterface` already exists (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go: string `/proc/net/pppoe` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go: string `-TERM` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle_wire.go: ST1005: error strings should not be capitalized (staticcheck)
internal/le/interoplab/pppoe/check_padr_replay.go: string `-TERM` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/radiussubscriber/checkers.go: (*scenarioLab).waitRecord - status always receives "Start" (unparam)
internal/le/interoplab/radiussubscriber/checkers.go: (*scenarioLab).waitStop - result 0 (github.com/ze-software/ze/internal/le/interoplab/radiussubscriber.accountingRecord) is never used (unparam)
internal/le/job/contention_test.go: age - by always receives 2 * StallDefault (3600000000000) (unparam)
internal/le/repo/changed/actions.go: string `list` has 3 occurrences, make it a constant (goconst)
internal/le/repo/rewrite/actions.go: string `rewrite` has 3 occurrences, make it a constant (goconst)
internal/le/rfc/check_status.go: hugeParam: meta is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/lowerlayer_corpus_test.go: hugeParam: meta is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/meta.go: hugeParam: meta is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/meta.go: hugeParam: m is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/priority.go: ifElseChain: rewrite if-else to switch statement (gocritic)
internal/le/rfc/profilecoverage_test.go: embedlit: embedded field type can be removed from struct literal (modernize)
internal/le/rfc/provenshare.go: hugeParam: meta is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/session/actions.go: string `ensure` has 3 occurrences, make it a constant (goconst)
internal/le/setup/actions.go: string `install` has 3 occurrences, but such constant `installVerb` already exists (goconst)
internal/le/site/home.go: File is not properly formatted (goimports)
internal/le/site/home_test.go: File is not properly formatted (goimports)
internal/le/site/rfcprofiles_test.go: embedlit: embedded field type can be removed from struct literal (modernize)
internal/le/site/terminaldemo/actions.go: string `check` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/image_pins.go: G304: Potential file inclusion via variable (gosec)
internal/le/site/terminaldemo/image_pins.go: regexpSimplify: can re-write `^[0-9]+\.[0-9]+\.[0-9]+$` as `^\d+\.\d+\.\d+$` (gocritic)
internal/le/site/terminaldemo/manifest.go: string `.cast` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/manifest.go: string `.webp` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/pty.go: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/pty.go: string `Source` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/pty.go: string `--timeout` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/render.go: string `.cast` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/render.go: string `check` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/retire.go: rangeValCopy: each iteration copies 216 bytes (consider pointers or indexing) (gocritic)
internal/le/site/terminaldemo/retire.go: string `.cast` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/retire.go: string `cast` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/retire.go: string `.webp` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios.go: func commandContext is unused (unused)
internal/le/site/terminaldemo/scenarios.go: func (*osExecCmd).CombinedOutput is unused (unused)
internal/le/site/terminaldemo/scenarios.go: func runBounded is unused (unused)
internal/le/site/terminaldemo/scenarios.go: func terminatePID is unused (unused)
internal/le/site/terminaldemo/scenarios.go: string `203.0.113.1` has 5 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios.go: type osExecCmd is unused (unused)
internal/le/site/terminaldemo/scenarios.go: var execCommandContext is unused (unused)
internal/le/site/terminaldemo/scenarios_routing.go: string `customer` has 9 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_routing.go: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_routing.go: string `established` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_showcase_control.go: filepathJoin: "/proc" contains a path separator (gocritic)
internal/le/site/terminaldemo/scenarios_showcase_control.go: G304: Potential file inclusion via variable (gosec)
internal/le/site/terminaldemo/scenarios_showcase_control.go: slicescontains: Loop can be simplified using slices.Contains (modernize)
internal/le/site/terminaldemo/scenarios_showcase_control.go: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_showcase_control.go: stringsseq: Ranging over FieldsSeq is more efficient (modernize)
internal/le/site/terminaldemo/scenarios_showcase.go: string `customer` has 9 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_showcase_network.go: G304: Potential file inclusion via variable (gosec)
internal/le/site/terminaldemo/scenarios_showcase_network.go: string `--max-time` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/terminaldemo_test.go: filepathJoin: "../../../.." contains a path separator (gocritic)
internal/le/site/terminaldemo/validate_policy_evidence.go: G304: Potential file inclusion via variable (gosec)
internal/le/site/terminaldemo/validate_policy_evidence.go: string `customer` has 9 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_policy_evidence.go: string `established` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_showcase.go: string `bgp-rib` has 5 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_showcase.go: string `customer` has 9 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_showcase.go: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_showcase.go: string `established` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_showcase_topics.go: string `Source` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_bfd.go: string `172.29.0.2` has 6 occurrences, but such constant `showcaseFRRRouterID` already exists (goconst)
internal/le/site/terminaldemo/validate_topic_bfd.go: string `absent` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_bfd.go: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_bfd.go: string `established` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_bfd.go: string `exec` has 4 occurrences, but such constant `commandExec` already exists (goconst)
internal/le/site/terminaldemo/validate_topic_ipsec.go: string `172.30.0.1` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_ipsec.go: string `established` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_ospf.go: string `172.29.0.2` has 6 occurrences, but such constant `showcaseFRRRouterID` already exists (goconst)
internal/le/site/terminaldemo/validate_topic_ospf.go: string `absent` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topics.go: string `--timeout` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_traffic.go: string `absent` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_traffic.go: string `--max-time` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_vrrp.go: string `203.0.113.1` has 5 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_vrrp.go: string `absent` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_vrrp.go: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/test/deployment/actions.go: string `run` has 11 occurrences, make it a constant (goconst)
internal/le/test/deployment/vppiface.go: string `NET_ADMIN` has 3 occurrences, make it a constant (goconst)
internal/le/test/deployment/vppifacescenarios.go: string `wireguard` has 4 occurrences, make it a constant (goconst)
internal/le/test/deployment/wireguardproof.go: filepathJoin: "internal/le/test/deployment/testdata/Dockerfile.wireguard" contains a path separator (gocritic)
internal/le/test/deployment/wireguardproof.go: string `10.88.0.2` has 3 occurrences, make it a constant (goconst)
internal/le/test/deployment/wireguardproof.go: string `add` has 4 occurrences, but such constant `ipAdd` already exists (goconst)
internal/le/test/deployment/wireguardproof.go: string `left` has 4 occurrences, make it a constant (goconst)
internal/le/test/deployment/wireguardproof.go: string `NET_ADMIN` has 3 occurrences, make it a constant (goconst)
internal/le/test/deployment/wireguardproof.go: string `wireguard` has 4 occurrences, make it a constant (goconst)
internal/le/test/qemu/actions.go: string `installer` has 3 occurrences, make it a constant (goconst)
internal/le/test/qemu/actions.go: string `run` has 15 occurrences, but such constant `runVerb` already exists (goconst)
internal/le/test/qemu/alltests.go: string `installer` has 3 occurrences, make it a constant (goconst)
internal/le/test/qemu/install.go: string `installer` has 3 occurrences, make it a constant (goconst)
internal/le/test/qemu/stress.go: string `run` has 15 occurrences, but such constant `runVerb` already exists (goconst)
internal/le/test/qemu/vpnproof.go: G304: Potential file inclusion via variable (gosec)
internal/le/verify/actions.go: string `run` has 3 occurrences, make it a constant (goconst)
internal/le/verify/deps/actions.go: string `check` has 3 occurrences, make it a constant (goconst)
internal/le/verify/deps/actions.go: string `run` has 3 occurrences, make it a constant (goconst)
internal/le/workflowcheck/workflowcheck_test.go: ruleguard: negated condition with an else -- swap the branches and test third == "" (gocritic)
internal/test/fixture/register_bgp_delay_open.go: non-wrapping format verb for fmt.Errorf. Use `%w` to format errors (errorlint)
internal/test/fixture/ui_fixture_display_fill_completion.go: displayFillOpenPTY - rows always receives 50 (unparam)
internal/test/fixture/ui_fixture_le_evidence_answers.go: runLEEvidenceAnswers$2 - status always receives "" (unparam)
internal/test/fixture/ui_fixture_le_rfc_answers.go: stringsbuilder: using string += string in a loop is inefficient (modernize)
internal/test/runner/exclusive_lease_test.go: ifElseChain: rewrite if-else to switch statement (gocritic)
```

### new.txt — 043c682d24

163 lines, 19035 bytes. SHA256:
`724375a3fe11bf4c7143ff927d4c595be90b42f63345fbaa95fe387e6a16ad9b`.

```text
internal/appliance/cache_download_test.go: `Cancelling` is a misspelling of `Canceling` (misspell)
internal/component/bgp/fsm/delay_open.go: ruleguard: negated condition with an else -- swap the branches and test f.timers.HoldTime() == 0 (gocritic)
internal/component/bgp/plugins/rib/rib_pipeline_bestfact_test.go: badLock: defer is missing, mutex is unlocked immediately (gocritic)
internal/component/bgp/reactor/delay_open_regression_test.go: Error return value is not checked (errcheck)
internal/component/bgp/reactor/delay_open_test.go: Error return value is not checked (errcheck)
internal/component/bgp/reactor/peer.go: (*Peer).teardownAutomatic - subcode always receives message.NotifyCeaseOutOfResources (8) (unparam)
internal/component/bgp/reactor/session.go: `signalled` is a misspelling of `signaled` (misspell)
internal/component/cli/editor_commit.go: rangeValCopy: each iteration copies 160 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go: ifElseChain: rewrite if-else to switch statement (gocritic)
internal/component/cli/editor_create_entry.go: rangeValCopy: each iteration copies 160 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go: rangeValCopy: each iteration copies 168 bytes (consider pointers or indexing) (gocritic)
internal/component/cli/editor_create_entry.go: return both a `nil` error and an invalid value: use a sentinel error instead (nilnil)
internal/component/cli/editor_create_entry.go: ruleguard: negated condition with an else -- swap the branches and test changeUser(e.originalPath, path) == replacedUser (gocritic)
internal/component/cli/editor_create_entry.go: slicesbackward: backward loop over slice can be modernized using slices.Backward (modernize)
internal/component/cli/editor_create_entry_review_test.go: ruleguard: negated condition with an else -- swap the branches and test content == "" (gocritic)
internal/component/config/meta.go: appendAssign: append result not assigned to the same slice (gocritic)
internal/component/gnmi/get_test.go: stringXbytes: suggestion: !bytes.Equal(val.GetJsonVal(), ietf.GetJsonIetfVal()) (gocritic)
internal/component/ike/engine/child.go: atomictypes: var policyRestoreFailed uint32 may be simplified using atomic.Uint32 (modernize)
internal/component/ike/engine/child.go: slicesbackward: backward loop over slice can be modernized using slices.Backward (modernize)
internal/component/ike/engine/esp_fixed_test.go: deferInLoop: Possible resource leak, 'defer' is called in the 'for' loop (gocritic)
internal/component/ike/ipsec/algorithm_support_test.go: Error return value is not checked (errcheck)
internal/component/plugin/server/poststartup_report_test.go: `cancelled` is a misspelling of `canceled` (misspell)
internal/le/ai/rules/actions.go: string `report` has 4 occurrences, make it a constant (goconst)
internal/le/commit/owed_consumers_test.go: File is not properly formatted (gofmt)
internal/le/doc/yangcontract/actions_test.go: File is not properly formatted (gofmt)
internal/le/hookruntime/postbash.go: stringsseq: Ranging over FieldsSeq is more efficient (modernize)
internal/le/interoplab/bgp/check_delayopen.go: string `evidence` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/bgp/check_delayopen.go: string `frr-sink.conf` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/bgp/check_delayopen.go: string `network` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/bgp/check_delayopen.go: string `passed` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/bgp/check_delayopen.go: string `router bgp 65002` has 3 occurrences, but such constant `policyModifyMPRouter` already exists (goconst)
internal/le/interoplab/bgp/check_delayopen.go: string `show version` has 4 occurrences, make it a constant (goconst)
internal/le/interoplab/bgp/check_delayopen.go: string `/var/run/frr/bgpd.pid` has 4 occurrences, make it a constant (goconst)
internal/le/interoplab/bgp/check_delayopen_test.go: comparing with == will fail on wrapped errors. Use errors.Is to check for a specific error (errorlint)
internal/le/interoplab/bgp/check_delayopen_test.go: `signalling` is a misspelling of `signaling` (misspell)
internal/le/interoplab/bgp/check_delayopen_wire.go: stringsseq: Ranging over SplitSeq is more efficient (modernize)
internal/le/interoplab/bgp/check_extended_message.go: string `router bgp 65002` has 3 occurrences, but such constant `policyModifyMPRouter` already exists (goconst)
internal/le/interoplab/bgp/check_extras.go: string `-ec` has 4 occurrences, but such constant `shellErrexitCommand` already exists (goconst)
internal/le/interoplab/bgp/check_parsed_empty_mp.go: string `evidence` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/bgp/check_parsed_empty_mp.go: string `network` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/bgp/check_parsed_empty_mp.go: string `passed` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/bgp/check_parsed_empty_mp.go: string `show version` has 4 occurrences, make it a constant (goconst)
internal/le/interoplab/bgp/check_parsed_empty_mp.go: string `/var/run/frr/bgpd.pid` has 4 occurrences, make it a constant (goconst)
internal/le/interoplab/bgp/check_special.go: string `router bgp 65002` has 3 occurrences, but such constant `policyModifyMPRouter` already exists (goconst)
internal/le/interoplab/bgp/prepare.go: string `frr-sink.conf` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/lab.go: ruleguard: negated condition with an else -- swap the branches and test s.ImagesOnDemand (gocritic)
internal/le/interoplab/pppoe/check_ac.go: string `eth0` has 3 occurrences, but such constant `replayInterface` already exists (goconst)
internal/le/interoplab/pppoe/check_ac.go: string `-TERM` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_helpers.go: string `dev` has 5 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_helpers.go: string `link` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go: ST1005: error strings should not be capitalized (staticcheck)
internal/le/interoplab/pppoe/check_lifecycle.go: string `add` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go: string `dev` has 5 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go: string `eth0` has 3 occurrences, but such constant `replayInterface` already exists (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go: string `/proc/net/pppoe` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle.go: string `-TERM` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/pppoe/check_lifecycle_wire.go: ST1005: error strings should not be capitalized (staticcheck)
internal/le/interoplab/pppoe/check_padr_replay.go: string `-TERM` has 3 occurrences, make it a constant (goconst)
internal/le/interoplab/radiussubscriber/checkers.go: (*scenarioLab).waitRecord - status always receives "Start" (unparam)
internal/le/interoplab/radiussubscriber/checkers.go: (*scenarioLab).waitStop - result 0 (github.com/ze-software/ze/internal/le/interoplab/radiussubscriber.accountingRecord) is never used (unparam)
internal/le/job/contention_test.go: age - by always receives 2 * StallDefault (3600000000000) (unparam)
internal/le/repo/changed/actions.go: string `list` has 3 occurrences, make it a constant (goconst)
internal/le/repo/rewrite/actions.go: string `rewrite` has 3 occurrences, make it a constant (goconst)
internal/le/rfc/check_status.go: hugeParam: meta is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/lowerlayer_corpus_test.go: hugeParam: meta is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/meta.go: hugeParam: meta is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/meta.go: hugeParam: m is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/rfc/priority.go: ifElseChain: rewrite if-else to switch statement (gocritic)
internal/le/rfc/profilecoverage_test.go: embedlit: embedded field type can be removed from struct literal (modernize)
internal/le/rfc/provenshare.go: hugeParam: meta is heavy (320 bytes); consider passing it by pointer (gocritic)
internal/le/session/actions.go: string `ensure` has 3 occurrences, make it a constant (goconst)
internal/le/setup/actions.go: string `install` has 3 occurrences, but such constant `installVerb` already exists (goconst)
internal/le/site/home.go: File is not properly formatted (goimports)
internal/le/site/home_test.go: File is not properly formatted (goimports)
internal/le/site/rfcprofiles_test.go: embedlit: embedded field type can be removed from struct literal (modernize)
internal/le/site/terminaldemo/actions.go: string `check` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/image_pins.go: G304: Potential file inclusion via variable (gosec)
internal/le/site/terminaldemo/image_pins.go: regexpSimplify: can re-write `^[0-9]+\.[0-9]+\.[0-9]+$` as `^\d+\.\d+\.\d+$` (gocritic)
internal/le/site/terminaldemo/manifest.go: string `.cast` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/manifest.go: string `.webp` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/pty.go: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/pty.go: string `Source` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/pty.go: string `--timeout` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/render.go: string `.cast` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/render.go: string `check` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/retire.go: rangeValCopy: each iteration copies 216 bytes (consider pointers or indexing) (gocritic)
internal/le/site/terminaldemo/retire.go: string `.cast` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/retire.go: string `cast` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/retire.go: string `.webp` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios.go: func commandContext is unused (unused)
internal/le/site/terminaldemo/scenarios.go: func (*osExecCmd).CombinedOutput is unused (unused)
internal/le/site/terminaldemo/scenarios.go: func runBounded is unused (unused)
internal/le/site/terminaldemo/scenarios.go: func terminatePID is unused (unused)
internal/le/site/terminaldemo/scenarios.go: string `203.0.113.1` has 5 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios.go: type osExecCmd is unused (unused)
internal/le/site/terminaldemo/scenarios.go: var execCommandContext is unused (unused)
internal/le/site/terminaldemo/scenarios_routing.go: string `customer` has 9 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_routing.go: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_routing.go: string `established` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_showcase_control.go: filepathJoin: "/proc" contains a path separator (gocritic)
internal/le/site/terminaldemo/scenarios_showcase_control.go: G304: Potential file inclusion via variable (gosec)
internal/le/site/terminaldemo/scenarios_showcase_control.go: slicescontains: Loop can be simplified using slices.Contains (modernize)
internal/le/site/terminaldemo/scenarios_showcase_control.go: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_showcase_control.go: stringsseq: Ranging over FieldsSeq is more efficient (modernize)
internal/le/site/terminaldemo/scenarios_showcase.go: string `customer` has 9 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/scenarios_showcase_network.go: G304: Potential file inclusion via variable (gosec)
internal/le/site/terminaldemo/scenarios_showcase_network.go: string `--max-time` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/terminaldemo_test.go: filepathJoin: "../../../.." contains a path separator (gocritic)
internal/le/site/terminaldemo/validate_policy_evidence.go: G304: Potential file inclusion via variable (gosec)
internal/le/site/terminaldemo/validate_policy_evidence.go: string `customer` has 9 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_policy_evidence.go: string `established` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_showcase.go: string `bgp-rib` has 5 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_showcase.go: string `customer` has 9 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_showcase.go: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_showcase.go: string `established` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_showcase_topics.go: string `Source` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_bfd.go: string `172.29.0.2` has 6 occurrences, but such constant `showcaseFRRRouterID` already exists (goconst)
internal/le/site/terminaldemo/validate_topic_bfd.go: string `absent` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_bfd.go: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_bfd.go: string `established` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_bfd.go: string `exec` has 4 occurrences, but such constant `commandExec` already exists (goconst)
internal/le/site/terminaldemo/validate_topic_ipsec.go: string `172.30.0.1` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_ipsec.go: string `established` has 7 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_ospf.go: string `172.29.0.2` has 6 occurrences, but such constant `showcaseFRRRouterID` already exists (goconst)
internal/le/site/terminaldemo/validate_topic_ospf.go: string `absent` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topics.go: string `--timeout` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_traffic.go: string `absent` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_traffic.go: string `--max-time` has 3 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_vrrp.go: string `203.0.113.1` has 5 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_vrrp.go: string `absent` has 4 occurrences, make it a constant (goconst)
internal/le/site/terminaldemo/validate_topic_vrrp.go: string `down` has 7 occurrences, make it a constant (goconst)
internal/le/test/deployment/actions.go: string `run` has 11 occurrences, make it a constant (goconst)
internal/le/test/deployment/vppiface.go: string `NET_ADMIN` has 3 occurrences, make it a constant (goconst)
internal/le/test/deployment/vppifacescenarios.go: string `wireguard` has 4 occurrences, make it a constant (goconst)
internal/le/test/deployment/wireguardproof.go: filepathJoin: "internal/le/test/deployment/testdata/Dockerfile.wireguard" contains a path separator (gocritic)
internal/le/test/deployment/wireguardproof.go: string `10.88.0.2` has 3 occurrences, make it a constant (goconst)
internal/le/test/deployment/wireguardproof.go: string `add` has 4 occurrences, but such constant `ipAdd` already exists (goconst)
internal/le/test/deployment/wireguardproof.go: string `left` has 4 occurrences, make it a constant (goconst)
internal/le/test/deployment/wireguardproof.go: string `NET_ADMIN` has 3 occurrences, make it a constant (goconst)
internal/le/test/deployment/wireguardproof.go: string `wireguard` has 4 occurrences, make it a constant (goconst)
internal/le/test/qemu/actions.go: string `installer` has 3 occurrences, make it a constant (goconst)
internal/le/test/qemu/actions.go: string `run` has 15 occurrences, but such constant `runVerb` already exists (goconst)
internal/le/test/qemu/alltests.go: string `installer` has 3 occurrences, make it a constant (goconst)
internal/le/test/qemu/install.go: string `installer` has 3 occurrences, make it a constant (goconst)
internal/le/test/qemu/stress.go: string `run` has 15 occurrences, but such constant `runVerb` already exists (goconst)
internal/le/test/qemu/vpnproof.go: G304: Potential file inclusion via variable (gosec)
internal/le/verify/actions.go: string `run` has 3 occurrences, make it a constant (goconst)
internal/le/verify/deps/actions.go: string `check` has 3 occurrences, make it a constant (goconst)
internal/le/verify/deps/actions.go: string `run` has 3 occurrences, make it a constant (goconst)
internal/le/workflowcheck/workflowcheck_test.go: ruleguard: negated condition with an else -- swap the branches and test third == "" (gocritic)
internal/plugins/iface/netlink/manage_linux.go: errorsastype: errors.As can be simplified using AsType[netlink.LinkNotFoundError] (modernize)
internal/plugins/iface/vpp/health_test.go: Error return value is not checked (errcheck)
internal/plugins/iface/vpp/health_test.go: net.Listen must not be called. use (*net.ListenConfig).Listen (noctx)
internal/plugins/trafficusage/attach_linux.go: string `GPL` has 3 occurrences, make it a constant (goconst)
internal/plugins/trafficusage/program_linux.go: string `GPL` has 3 occurrences, make it a constant (goconst)
internal/test/fixture/register_bgp_bfd_delay_open.go: deferInLoop: Possible resource leak, 'defer' is called in the 'for' loop (gocritic)
internal/test/fixture/register_bgp_bfd_delay_open.go: Error return value is not checked (errcheck)
internal/test/fixture/register_bgp_bfd_delay_open.go: non-wrapping format verb for fmt.Errorf. Use `%w` to format errors (errorlint)
internal/test/fixture/register_bgp_delay_open.go: non-wrapping format verb for fmt.Errorf. Use `%w` to format errors (errorlint)
internal/test/fixture/ui_fixture_display_fill_completion.go: displayFillOpenPTY - rows always receives 50 (unparam)
internal/test/fixture/ui_fixture_le_evidence_answers.go: runLEEvidenceAnswers$2 - status always receives "" (unparam)
internal/test/fixture/ui_fixture_le_rfc_answers.go: stringsbuilder: using string += string in a loop is inefficient (modernize)
internal/test/runner/exclusive_lease_test.go: ifElseChain: rewrite if-else to switch statement (gocritic)
```

## Retired action assertions: retained approval and proof boundaries

These are coverage dispositions, not new runtime results. The current carriers
below were identified from source; their presence does not claim a new passing
run, and a behavioral test is not described as preserving a retired snapshot.

| Retired assertion | Approval and current disposition |
| --- | --- |
| `qemu.TestQEMUActionsIncludeTheHostRun`: exactly 17 actions in fixed order | Commit `22f782e1c2` records the owner's approval to remove the list-pinning test after focused replacements. The count and order snapshot is deliberately retired, not replaced by successful dispatch or dynamic membership. |
| Its names `vpp-hugepages-test`, `mpls-boot-test`, `crash-capture-panic-harvest`, `crash-capture-ota-unaffected`, `run` | Current action table: `vpp-hugepages`, `mpls-boot`, the unchanged two crash names, and `run` (`internal/le/test/qemu/actions.go`). Existing focused source carriers include `TestHugepagesFallsBackToTheLinuxFirmwarePath`, `TestTheMPLSSeedKeepsTheDefaultAndPutsMPLSInUse`, `TestCrashQEMUArgsAddMonitorAndForward` and `TestParseRunArgumentsAndBoundaries`. These cover their stated behavior, not this five-name membership snapshot or every VM route. |
| Its names `install-test`, `install-iso-test`, `install-scenarios-test`, `install-ventoy-test` | Current names are `installer`, `installer-iso`, `installer-scenarios`, `installer-ventoy`. `TestInstallerActionsAreNativeAndComplete` retains all four named membership assertions without the total count or ordering. |
| Its names `vrrp-keepalived-test`, `ipsec-mobike-test`, `docker-lab`, `pppoe-accel-test`, `netns-test`, `pppoe-test` | Current names drop `-test`. `TestGuestEvidenceActionsAreNative` retains named membership for `vrrp-keepalived`, `pppoe-accel`, `netns`, `pppoe`; `TestDockerLabActionIsRegistered` covers `docker-lab` registration/grammar. No dedicated `ipsec-mobike` membership replacement is asserted here. The later `TestVPNKernelActionRefusesGuestOverrides` tests `vpn-kernel`, a different action, and is not a replacement for these six names. |
| Its names `all-tests`, `stress` | Current names are `all`, `stress`. `TestTheNeedsLinuxSelectionReachesEveryChild` and `TestOneTestRunsOnlyTheSuiteThatWalksItsDirectory` cover selected all-suite behavior; `TestStressActionIsRegistered` and `TestStressScenarioPlaceholderIsTheRegistry` cover stress registration and derived scenario grammar. These do not restore the original total/order assertion. |
| `terminaldemo.TestActionsCarryTheirContracts`: exact four-row order/count, area identity, `check/build/render/pty` names, `Writes` flags and exact `Why` prose | Commit `b0da8037c5` records owner-approved removal and explicitly states that the replacements do not preserve the deliberately removed metadata/prose snapshot. The fifth `readme-carrier` action caused the old fixed-count red. Exact prose is retired rather than re-pinned. Generic dynamic action registration/dispatch tests are additional coverage, not proof of those deleted metadata values. |
| Its `check` and `build` target grammar, `render` argument grammar and `pty` forwarding | `TestCheckAndBuildDeclareExactlyTheirTargets`, `TestCheckAndBuildRefuseAMissingOrUndeclaredTarget`, `TestEveryDeclaredTargetParses`, `TestRenderAllAloneIsAccepted`, `TestRenderWithoutADemoIdIsRefused`, `TestRenderAllWithADemoIdIsRefused` and `TestPTYActionPreservesRecorderErrors` retain focused parser/refusal behavior. `TestPTYActionPreservesRecorderErrors` reaches the real option/file refusal path through `Answer`; it does not independently certify the removed `Forwards` metadata assertion. |

`internal/le/actions_test.go` derives its population from registered areas:
`TestEveryRegisteredAreaProvidesActions` checks that each publishes a table;
`TestEveryPublishedVerbIsDispatchedThroughItsOwnTable` checks invalid-grammar
dispatch parity. Neither proves that a historically named action still exists,
that an accepted line executes successfully, or that a writing action has the
correct effect metadata. P-34/P-38 must retain those separate boundaries when
recording current native entry-point results.

P-34 carriers added 2026-11-08, written and not yet run. Each is membership
over the live producer, with no count or order:

| Obligation | Carrier | Boundary |
| --- | --- | --- |
| Action contracts | `TestActionsCarryTheirContracts` (`internal/le/site/terminaldemo/actions_contract_test.go`), same name as the retired snapshot, membership form | Asserts the area name, `check` read-only and `build`/`render` writing, `render` takes arguments, `pty` alone forwards. No `Why` prose, no `pty` writes claim. Does not restore the retired four-row snapshot |
| Renamed callers | `TestRenamedCallersReachRegisteredActions` (`internal/le/one_off_proof_test.go`) | Every rename-map row that names a new action reaches a verb its command's table declares, and no retired spelling is still served. The three callers the 2026-10-27 row named were already moved: `test/runner/verify-scope-freshness-scoped.ci` calls `verify status record`, `ui_fixture_le_binary_dispatches.go` requires doc index `check`/`update`, `le-discovery-answers` calls `update`. No scan of `.ci` or fixture Go argv; workflows resolve through `workflowcheck.actionExists` |
| Lab grouping | `TestLabPinReportDoesNotWrite` (`internal/le/lab/pin/group_test.go`) | `lab pin` is registered under `GroupGenerate` (register.go); the test refuses `GroupReport` while a row writes. `TestReportAreasWriteNothing` remains the all-area rule |

## Retired workflow, discovery and probe assertions (P-19)

Found with `git log -S` on each name. Coverage dispositions read from source,
not new runtime results. None of the three commits carries a
`Weakening-approved:` trailer, so each row still owes an independent
`ze-test-judge` verdict.

| Retired assertion | Removed in | Approval and current disposition |
| --- | --- | --- |
| `workflowcheck.requireEveryJobAdvisory` in `TestEvidenceNightlyScheduleActionsAndPrivileges`: every `evidence-nightly.yml` job carries `continue-on-error: true` | `6df62d6f73` (2026-09-13) | The commit body shows the old expectation wrong against its producer: `7682286f9b` removed the key on 2026-09-02 because the workflow reported success while five of six jobs failed. The property the name meant (no merge waits on the job) is `requireScheduledOnly`: `schedule:` present, no `push:` or `pull_request:`. The inverted key is now `requireEveryJobStatesItsOwnVerdict`, which refuses job-level `continue-on-error: true`. Independent judge, 2026-11-08: APPROVE (b) |
| The same helper in `TestQEMUNightlyScheduleActionsCachesAndBudgets`: every `qemu-nightly.yml` job carries the key | `6df62d6f73` | Independent judge, 2026-11-08: REFUSE, because the key had no assertion either way while the three jobs still carried it, so a failed nightly job reported success. Repaired: the key is removed from all three jobs and the test now calls `requireEveryJobStatesItsOwnVerdict` after `requireScheduledOnly` |
| `le-discovery-answers` `gitChangedFiles`: the router's `changed` list equals live-checkout `git status --porcelain` paths | `3815463353` (2026-10-05) | The old expectation was wrong against its producer: `616e397902` made `le doc wiring` judge the unpushed range, so any unpushed commit reddened it. Replaced by `leDiscoveryWiringTree` (`internal/test/fixture/ui_fixture_le_discovery_answers.go`, called at line 53, compared at line 177). It builds an owned repository with a published `origin/HEAD` baseline, one unpushed commit, a staged, an unstaged and an untracked file, and requires the routed list to equal exactly those four. This proves more than the old live comparison, which could not hold an unpushed commit. Independent judge, 2026-11-08: APPROVE (a) |
| `TestProbeUnclaimedRoutes`, `TestProbeSharedHeader`, `TestProbeAuthoredPages` (`internal/le/site/zzprobe_p10b_test.go`) <!-- doc-links: ignore (a removed scratch probe test, cited historically) --> and `TestScratchDocsDest`, `TestScratchProducerCensus` (`zzscratch_census_test.go`) | `16efe2aa68` (2026-09-13) | Every finding went to `t.Logf`, which cannot fail. Most `t.Fatal` calls checked the probe's own I/O; the three that reached the product (errors from `docsProducerPages`, `sharedHeaderHTML`, `renderAuthoredPages`) are still asserted in `docs_test.go`, `nav_test.go` and `authored_test.go`. Independent judge, 2026-11-08: APPROVE (a); the units are deleted, so the verdict rides in the commit body |

## Contemporary review follow-up: not recovered historical evidence

The following observations concern the current repair, not the missing June or
October originals. Complete log paths are under
`tmp/session/2026-11-02-121815/scratch/`; a short command hash is not a unique
identity across differently labeled runs.

| Current observation | Retained evidence and boundary |
| --- | --- |
| Kernel worker ownership landed | Commit `10c07359d9`; real Docker isolation/removal `56aa4530`, scoped contracts `7351afb1`. Native fixture assertions `2dfcf692` passed, but that invocation failed its then-in-flight BGP vet prerequisite. No kernel build or boot proof. |
| Approval replay and captured journal defects | `job-tooling-journal-approval-replay-first-baselines-20261104a-472625a5.log`: actual duplicate target publication, ordinary historical verdict renewal, and live-checkout validation after immutable capture. Source repairs are not restored proof. |
| Native capability order is not session identity | `job-tooling-gobgp-capability-multiset-first-baseline-20261104a-e67cf478.log`: three unchanged permutations falsely refuse; original and five changed-content/multiplicity controls pass. No native GoBGP reload scenario is proven. |
| Hook admission and startup false successes | `job-tooling-new-hook-native-consumer-first-baselines-20261104a-e8b5e9c1.log`: actual panic/tool-routing, WIP and observed-source defects; all eight invalid startups earn success, while real startup passes. Exemption cases initially lack documentation prerequisites, not product evidence. |
| New permission and Hugepages review gates | `job-tooling-pending-review-gates-first-baselines-20261104a-eb0b747a.log`: denied subjects falsely allow after readable controls; unique carrier moves falsely refuse with duplicate negatives passing; old exit-status formatting, cooperative shutdown and canceled-verdict checks fail. Ancestry is blocked before publication by a new tree-resolution prerequisite, not observed as a semantic failure. |
| Canonical catalog normal control remains limited | `job-tooling-yang-normal-timeout-producer-diagnostic-20261104a-1c8348e6.log`: actual native invocation completes; helper is still validating sibling rendered publication at the unchanged normal bound. This is not fixed by fixture isolation. |
| Isolated native catalog normal control | `job-tooling-yang-same-checkout-isolated-normal-control-20261104a-1c8348e6.log`: actual Answer/build/run/parse passes under independently judged same-checkout symlink-root isolation. No source copy or export; no sibling publication/full-tree WalkDir equivalence is claimed. |
| Vendor preservation landed | Commit `47340d61c5`; eight Go paths and only the reviewed vendor documentation hunks. No repeated checks or live repository setup install; the unrelated standard-library discovery documentation change remains uncommitted. |
| Current authored browser workflow | `job-tooling-authored-browser-config-save-current-smoke-20261104a-d08a0009.log`: all35 login/edit/save/diff/confirm/readback steps pass against rebuilt DUT `0e87be15`; exact executable identities in `scratch/browser-authored-workflow-current-identities-20261104.json`. No recorder/image/poster result. |
| Native, Hugepages and isolated catalog restoration | `job-tooling-native-hugepages-yang-scoped-restoration-20261104a-5b794f03.log`: all selected assertions in seven packages pass, including the previously unreached injection assertions and stable lint parity. No real filesystem mount, PPP, image, kernel or VM proof. |
| Subsequent unsolicited-signal and framing defects | `job-tooling-unsolicited-signal-framing-and-live-clock-proof-20261104a-155fa6e4.log`: actual unsolicited SIGKILL/stale-build/held-pipe and hidden Linux-limit obligation REDs, with their opposite controls. After the minimal repairs, every selected named case passes in `job-tooling-causal-signal-and-approval-framing-restoration-20261104a-f3688fe7.log`; two independent narrow source reviews are CLEAN. |
| Current live-clock image boundary | The same `155fa6e4` log passes fixed20/15, unequal real waits and advance40/35; only equal-clock PNG bytes fail. Retained `chaos-live-clock-2534779146/` images differ at28 opaque pixels in rounded borders, confirmed by standard image/png decoding in `job-tooling-retained-live-clock-changed-pixels-20261104a-8b8dd5cf.log`. Painted regions identified; raster cause not established, no masks/tolerance or golden refresh. Historical080d remains unattributed. |
| Native/Hugepage process owners landed | Commit `cd3474d5d2`, 52 paths with 14 selected shared-file patches. Exact native script executed; browser/clock, guest/run, unrelated runner and foreign FreeBSD hunks preserved. Host-process regression/control evidence is not full PPP/kernel/image/VM/mount proof. |
| Publication restoration and maintenance distinction | `job-tooling-prospective-and-bound-publication-scoped-restoration-20261104a-b71f872d.log` reaches all 39 selected functions without skips; its three failures restore in `job-tooling-publication-failures-and-new-owner-normal-controls-20261104a-35a38758.log`. Two exact exit-expectation corrections are independently judged maintenance; the non-Git discovery-prefix fix is the product correction. |
| Compact metadata and opaque approval preparation | `job-tooling-compact-status-and-rs-replay-first-baselines-20261104a-19ffeeed.log` proves compact-status mechanisms bypasses at three consumer layers and opaque-reason replay preparation admission. The actual second CAS script prevents publication. Those failures restore in `job-tooling-compact-rs-alias-startup-failure-restoration-20261104a-1b640361.log`, whose later fixture build fails before startup-observer execution. |
| Current committed inventory remains blocked | `job-tooling-retained-source-five-fixes-and-current-root-restoration-20261104a-b9af02d8.log` passes all five isolated groups, then actual real-root public Plugins refuses the named bodyless unix.Syscall boundary. Revised retained-linkage design is admitted for new tests only; no full-report completeness or assembler implementation claim. |
| Observed clock geometry, not raster attribution | `job-tooling-live-clock-readonly-geometry-baseline-20261104a-717e9fa6.log` still fails exact bytes while retained sidecars show matching render geometry/styles, page identity, DPR/viewport and backend Chrome147.0.7727.57. Diagnostic elapsed time differs; reads can alter repaint timing. No flag/default/mask/tolerance change; old080d remains unattributed. |
| Bounded source population discriminator | `job-tooling-authority-package-first-baselines-and-startup-observer-20261104a-bbaf0e73.log` observes old fingerprint false accepts for external content, membership/mode/identity and framing. The accepted 15-package replacement and exact judged fixture cutover are staged; stored seal/native80 proof remain owed. It is not exhaustive registered-hook/toolchain closure. |
| Startup observer restoration | The same `bbaf0e73` run passes the seven previously failing cases after the foreign import collision independently disappears. Existing unknown/real-startup proofs are retained, not repeated. The timeout observer proves serialized deadline text, not in-process error identity. |
| First assembly/report controls | `job-tooling-committed-assembly-new-boundaries-baseline-20261104a-7a5443bb.log` exposes a consumed CI-buffer coverage defect and interface-callback partial inventories. Positive assembly inputs still refuse missing bodies; negative assembly/header refusals remain prerequisite-masked. No full inventory or linkage proof is inferred. |
| Temporary observable Chrome control | `job-tooling-clock-owned-argv-automation-control-20261104a-fb41fc6f.log` observes actual browser argv with temporary automation enabled and still fails exact pixels. The added Skia probe `job-tooling-clock-skia-runtime-disabled-control-20261104a-3125f8cb.log` fails before capture with no effective argv observation. No raster attribution, production flag change or golden refresh follows. |
| Full P5 review exposes ordinary verdict reuse | `job-tooling-ordinary-append-exact-unit-and-byte-debt-baselines-20261104a-ae8358ac.log` actually publishes both RFC and Weakening A/B contents with one ordinary verdict. It also observes unchanged one-line function issuance/selection and writes. These are distinct from preparation-only RS replay; source repairs remain in flight. |
| Raw RFC history restoration and Git body limit | The same `ae8358ac` run restores both RS/RSUS approval preparation refusals and affected ordinary/bound controls after length-framed raw commit reads. Normal Git rejects the two NUL-body objects before debt execution; exact independently judged retirement preserves that limitation, not a debt RED or native NUL-publication claim. |
| Literal paths and owner-execute review pins | `job-tooling-native-prospective-literal-and-mode-first-baselines-20261104a-a84b7b49.log` exposes the two product defects; `job-tooling-native-prospective-edge-and-help-restoration-20261104a-f749daa9.log` restores all new cases. Independently judged help-count retirement is separate maintenance. |
| Actual native compiler descendant leak | `job-tooling-current-native-qemu-root-toolexec-smoke-20261104a-960411b6.log` observes the real tool surviving its Go parent. `job-tooling-qemu-real-go-descendant-first-baseline-20261104a-5db6a848.log` reproduces all4 controlled consumers. Main cleans only its verified isolated orphan group; no foreign process is touched. |
| Nonterminal descendant restoration | `job-tooling-qemu-owned-descendants-and-policy-restoration-20261104a-325dad55.log` passes descendants, prior direct-root and stdin/exit0/37/137 controls. Two narrow source reviews are CLEAN. Fresh rebuilt native smoke, VM and own-system guest remain unproven. |
| Assembly certificate progress remains bounded | `job-tooling-committed-assembly-certificates-and-real-root-restoration-20261104a-4d317371.log` passes all8 new groups but real-root Plugins refuses selected xxhash preprocessing. New `job-tooling-committed-assembly-lexical-first-baselines-20261104a-3a2c1e9e.log` exposes label-census and block-comment defects; repairs and macro admission remain separate. |
| Additional clock controls do not attribute the raster defect | `job-tooling-clock-disable-gpu-controlled-capture-20261104a-1e6c4988.log` observes requested argv and still fails exact pixels. Startup-only `job-tooling-native-skia-aboutblank-startup-diagnostic-20261104a-1d09b1de.log` opens/closes its owned blank session; it does not explain the earlier dashboard deadline. No production default changes; old080d remains unattributed. |
| Detailed AI reference reaches its real entry | `job-tooling-detailed-operator-ai-reference-native-smoke-20261104a-cc836d48.log` passes actual core+distro help ai all and prints current recipes and corrected unmatched-family guidance. It is not proof of every recipe's execution or remote MCP availability. |
| Ordinary replay, exact-unit and public-route restoration | `job-tooling-approval-authority-restoration-and-compiler-bindings-baseline-20261104a-7d8540f0.log` observes all38 selected top-level functions:35 authority/parser/consumer cases pass, the retained-input diagnostic passes, and both compiler-binding groups fail their six cases. The authority restoration includes actual A/B refusal, exact one-line boundaries, raw RS/US history and the repaired single-word public `approval-check` route; it is not yet the fresh native P5 composition-root smoke. |
| Macro census restoration and observed compiler-binding defects | `job-tooling-committed-macro-lexical-certificates-and-real-root-restoration-20261104a-13525e92.log` restores the selected assembly/macro/lexical/callback groups while actual-root Plugins still refuses `funcdata.h`. The subsequent `7d8540f0` run proves three compiler-header and three target-predefine false accepts. The retained17-file catalogue at `af8729c7c3f907dc824c2d7ae8fbb92d7b57e0b9` contains exactly `textflag.h`, `funcdata.h`, `go_asm.h`; generated headers occur in both cpuinfo and lz4block. This is not full inventory, conditional-assembly or entered-CPU-probe proof. |
| Fresh native QEMU cancellation reaches the real entry | Native build `b825cd27`, SHA256 `e6358dfed3f1fa1d6f7f35da3c1012c2a0b34387a24a1a02300ca4d1f9813574`. `job-tooling-restored-native-qemu-root-descendant-cli-smoke-20261104b-50f3761b.log` proves status129, compiler socket EOF, pidfd-observed tool death, direct Go disappearance and unchanged inherited parent. The actual Go tool-version probe is fixture-blocked: no guest code-generation, image, VM or own-system boot proof. |
| Native smoke correction is test maintenance | The earlier `20261104a-50f3761b` invocation remains FAILED at its unsupported mandatory tool-TERM acknowledgement, before the later assertions. Independent exact criterion-b judgment `C863` corrects the scratch probe to the existing leader-TERM/group-retirement contract, adds pidfd death proof and preserves its other oracles. No product repair or GREEN is attributed to that failed invocation. |
| Authored AI guidance landed with bounded evidence | Main commit `a8803f84fc` carries the help source, two canonical AI/MCP pages and independently reviewed feature-description attestation. Wiki commit `e2065a8` carries only mcp/introspection and their generated llms sections; unrelated changes and the whole-wiki source stamp are preserved. Existing detailed native smoke `cc836d48` is the actual-entry evidence; no tests repeated for either commit, no whole-wiki freshness, remote MCP or recipe-execution claim. |
| Header restoration exposes the next real-root boundary | `job-tooling-canonical-header-producer-and-impacted-assembly-restoration-20261104a-22e75a16.log` passes the new header matrix, six prior compiler-binding REDs and reached assembly/macro/lexical/callback controls. Actual-root Plugins now refuses Zstd `ifdef`; it is not complete inventory proof. The subsequent independently reviewed generic-parameter test actually false-accepts all three cases in `job-tooling-generic-parameter-first-baseline-and-artifact-restoration-20261104a-c24c0f66.log`; the later parameter-scope restoration is recorded below. |
| Frozen native P5 semantic proof retains its original read-only failure | `job-tooling-frozen-native-publication-and-owed-linux-dns-proof-20261104a-1dcf3e0d.log` verifies original inode/hash continuity for binary-only capsule `9a6aeb92…eed5` before/after every CLI/script. All six prospective publication cases, targeted opaque approval-only publication and both ordinary A/B replay refusals pass. Public fresh0/spent1 results are correct, but spent-query fixture bytes change. The original changed paths/writer remain unattributed; later diagnostic and standard-test-isolation results do not rewrite this failed observation. |
| Named executable replacement is attributed, not hidden | Earlier `ac5a2100` native preflight/name failures remain prerequisite failures, not publication REDs. Main's prior QEMU commit script invokes root `./le` under the inherited named build; launcher lines738–767 intentionally rebuild and replace that mutable output every call. Original `e635…3574`/native50b evidence remains historical, not current retained bytes. The later independently approved fixture isolation and frozen binary capsule establish a new explicit provenance boundary rather than silently repinning the old one. |
| DNS and guest fixture maintenance restored | The same `1dcf3e0d` run passes the two owed unchanged Linux resolver-writer tests and the already-approved DNS seed fixture. `job-tooling-own-system-callee-fixture-maintenance-restoration-20261104a-645c04b0.log` passes only the three previously failing, independently judged FAT-root-placement/obsolete-label cases. Neither is a product writer repair, and unit assertions do not prove guest boot. Ordinary-user KVM API12 is separately observed; image/kernel/PID1/writeback remain unproven. |
| Controlled compositor result is not a repaired capture path | Diagnostic c-overlay plus observed automation/full-stage flags passes `a3b8015d`; same-context A-back fails exact PNG bytes in `757aab1a`. Both original no-overlay controls (`11cace51`, `c4994571`) still fail only those bytes, as does the read-only pre-frame layout probe `a35b5f50`. Diagnostic timing/layout remains a confound; no flag/default, budget, CSS, mask, tolerance or golden is changed, and historical080d remains unattributed. |
| Artifact baseline exposes an incorrect fixture expectation | The `c24c0f66` run passes22 of23 named artifact/producer controls, including both safety fixes. `TestArtifactSeedPrunesOnlyAfterSuccessfulOverlay` expects `.DS_Store` to be deployment-cleaned, but the producing source classifies `CACHEDIR.TAG`, not `.DS_Store`, as source-only. Independent exact judgment `E705` approves only the three fixture-name replacements; no product repair is attributed to this maintenance. |
| Generic-parameter shadowing is repaired and narrowly restored | `job-tooling-generic-scope-fix-and-single-artifact-fixture-restoration-20261104a-6a476918.log` passes the three prior false accepts and reached generated/imported-shape controls. The producer checks lexical type-parameter scope before package, predeclared and imported names; both independent source lenses accept the final delta. Actual-root Zstd conditional handling and entered CPU-probe analysis remain owed. |
| All23 named artifact controls now have passing evidence | The same `6a476918` run reruns only the one corrected artifact case and passes; the earlier22 greens are not repeated. Canonical gh-pages fetch/upstream count0 is established separately, but canonical build/check and native publication checks remain unrun. The inventory-root refusal still blocks the canonical build. |
| A nonreproducing query diagnostic does not erase the failure | `job-tooling-native-spent-query-state-diagnostic-20261104a-417dda96.log` passes its sole public-query case with unchanged fixture bytes. Its added metadata walk changes the observation context; the earlier `1dcf3e0d` byte mutation remains unattributed, not fixed. The Phase5 publication chunk may land without claiming phase closure or read-only restoration. |
| Current native binaries are explicitly rebuilt with Go1.27.3 | `job-tooling-current-product-go1273-native-proof-build-20261104a-ca98b5ce.log` builds current DUT SHA256 `66cbc9a3f26c30709bab782a65f13beeda5da32bf14885d7b6ea77d42b8ee5a9`; `job-tooling-current-native-go1273-hint-and-platform-build-20261104b-76a43dfe.log` builds LE SHA256 `40cfa5c92fb835a46d3faf991ee250c13c3041dfab776bbfef0ee49f065f11f0`. Both use CGO0 and established feature gates; neither implies a VM, kernel or image run. |
| The public spent-verdict refusal gives the actual recovery command | `job-tooling-current-native-ordinary-refusal-hint-smoke-20261104a-98b6392a.log` observes expected status1 for a real landed verdict, preserves its original reason and prints the correct independent-judge approval command plus a fresh `le commit create` instruction. This is an actual-entry message smoke, not a repeat of the earlier semantic publication proofs. |
| Additional settling controls still do not repair exact captures | Pre-frame metadata `8134b10a`, after-frame layout `55ed36a4`, after-frame metadata `917f604c`, post-settle extra-transport layout `bbce0d7a` and its matched metadata control `3078dae2` all fail only the original exact-PNG assertion. No production settling change, flag/default, extra frame, budget, mask, tolerance, CSS or golden is released. The complete diagnostic-c semantic-read ablation is a separate, still-unrun causal pair. |
| Renamed and spaced watchdog executables reach the native UI fixture | Draft `744ed7ab` passes; load `11659b2a` records exactly80 sequential actual invocations, each exit0 with the required stdout assertion passing; promoted native `8aac34c4` passes the named live case. Commit `2496442cb3` lands only the four-path source/fixture/carrier/documentation chunk. The earlier `unknown command: test` failure remains attributed; ordinary wire execution is proved, not a VM/image or separate foreground-debug run. |
| Current native stress capture reaches one real child invocation | `job-tooling-stress-current-native-one-iteration-smoke-20261104a-b1bcb869.log` returns expected nonreproduction status1. Its retained capture records the exact JSON argv and invocation1 exit0 with the actual `version-extended` exit-code and stdout assertions passing. This one-invocation entry smoke is not the owed80-iteration watchdog or hook load proof. |
| Captured publication and approval binding land without phase closure | Commit `8c64ad2d4a` carries the85 selected paths, with two shared documentation patches excluding foreign hunks. Exact retained independent verdicts are recorded under the gate's canonical RFC identities; no test/tag rewrite or repeated semantic review clears the preparation refusals. The commit message explicitly preserves the unattributed `1dc` byte mutation and nonreproducing `271` observation. No push or seal/phase-closure claim. |
| External Git tracing observes only history reads | `job-tooling-native-spent-query-external-trace2-diagnostic-20261104a-fae1ff2d.log` passes the sole public fresh0/spent1 case with strict complete snapshots and original frozen-image checks. Its21 TRACE2 events cover exactly `git log` history, `git cat-file --batch`, and the carrier-name `git log`, all status0. No index/status writer is observed. TRACE2 is not a filesystem-write audit, and this attempt remains nonreproduction rather than attribution or repair. |
| Conditional namespace baseline is masked, not false acceptance | `job-tooling-conditional-first-baseline-and-owed-checker-restoration-20261104a-f7c3fab8.log` fails all eight new conditional groups at their positive prerequisite: unsupported `ifdef`/`ifndef`. Their negative cases are masked. The independently admitted branch-neutral namespace design is released only after this observed baseline; entered conditional bodies and unknown registration conditions still owe refusal. |
| Actual stdlib producer smoke and consumer restorations pass separately | The same `f7c3fab8` run passes the throwaway real-installed-GOROOT listing/comparison, with exact `runtime`, `unsafe` and `cmd/go` <!-- doc-links: ignore (a Go standard-library package, not a path in this repository) --> metadata; it is a valid-input producer smoke, not a new runtime empty-output rejection. LP reverse-barrier4, EOR attribution14, NSSA first-epoch19 and both named DelayOpen capture tests pass. The overall invocation remains FAILED at inventory; these consumer results prove no native peer image, scenario, producer cut or RFC discrimination record. |
| Cancellation restoration exposes a private-fixture prerequisite | `job-tooling-phase6a-owned-cancel-and-slot-restoration-20261104a-d3ffb6b9.log` passes the job identity package but fails dispatcher `cancel-slot` before readiness: its private `git init` has no HEAD for admission's fingerprint. After the exact independently judged empty-commit fixture repair, `job-tooling-cancel-slot-and-eor-bespoke-scoped-restoration-20261104a-0fc494ea.log` reruns only that failed subcase and passes; its other package passes the separately owed Bespoke EOR subcase. This is fixture maintenance, not a product cancellation RED or repair. Test-only race uses the explicit CGO1 exception; no shipping build evidence follows. |
| Native lint guard and combined source chunk land | Native `21c4576e` passes registered listing, then stops before the target guard because the private fixture wrongly ignores `/cache/` as a directory while real startup creates a cache symlink. Correcting only that fixture literal to canonical `/cache`, `job-tooling-p37-frozen-native-tracked-excluded-restoration-20261104a-19c69f5d.log` reruns only the failed case and observes exit2 for the exact excluded `docs/probe/probe.go` <!-- doc-links: ignore (a synthetic path in a test fixture) -->, with its live holder unchanged. Commit `7e21d1c4ed` lands the reviewed12-path selection, preserving seven shared-file hunk boundaries. Its canonical file-scope receipt reuses the existing exact guard-deletion verdict and all producer prerequisites. No real linter or full matrix runs; listing is not positive planning proof. |
| Whole-case PID observation finds a permitted preceding writer, not the original mutation | `job-tooling-p5-public-owned-syscall-observation-20261104a-6a4fa820.log` passes the strict public case within its stated observer limits. Raw syscall records identify an earlier native invocation's detached `le scratch trim background` process alive across both snapshots, with fixture `tmp/store-trim/last.log` descriptors; both snapshots see the same57 bytes. This is an observed lifetime hazard, not an observed changed snapshot or attribution of `1dc`. Environment expansion is deliberately omitted, strings are bounded to4096 bytes, and ptrace changes timing. |
| Standard test isolation is restored without changing production | `runner.childEnv` and its existing contract explicitly give test children `ze_le_store_trim=off`; the custom native smoke helper had omitted that isolation. Exact independently judged patch `6A3C` restores the same normalized-alias replacement while retaining all whole-root, semantic and frozen-image assertions. `job-tooling-p5-standard-test-isolation-public-restoration-20261104a-fae1ff2d.log` passes only the affected public case in this corrected fixture context. Default production trim semantics and the original `1dc` attribution limit remain unchanged; this is test maintenance, not a product repair. |
| Conditional certificates restore; actual root reports another boundary | `job-tooling-conditional-namespace-eight-restoration-20261104a-d58f141c.log` passes all eight new groups; `job-tooling-conditional-four-reached-old-controls-20261104a-68515b50.log` passes only the four reached legacy subcases. The subsequent once-only actual-root consumer `job-tooling-conditional-repaired-real-root-next-boundary-20261104a-10b1bf28.log` refuses method execution through parameter `err` at `internal/component/command/local_data.go:367`. Root inventory, native collection and canonical publication remain unproved; no leaf-effect code is yet admitted. |
| Five actual RTR clean carriers pass on pinned artifacts | Named native plugin runs `d8ef42f8`, `af7d0304`, `18ef1991`, `28177bee`, and `2a704202` pass RR/RS pending-withdraw, RR/RS revalidation and late-sync respectively, using frozen LE40cf and DUT66cb. These are current artifact-only CLEAN observations. No protocol-source input digest is inferred from empty build logs; source-bound mutation builds, exact semantic REDs and rebuilt restorations for all five remain owed. |
| Three lifecycle migrations expose a still-unattributed early exit | `job-tooling-phase6a-three-owed-lifecycle-migrations-20261104a-a1129486.log` observes cleanup-override and Git-bounds PASS, then the printed-verdict case returns1 instead of0 or3 in two branches. Its two nominal expected1 branches may be masked by the same early exit, and cleanup-override's intended cause also needs report evidence. A delegating diagnostic overlay is prepared; no assertion, timeout, production or fixture repair is justified before its actual report identifies the producer. |
| Empty stdlib and stress capture chunks land independently | Commit `c98d76f37f` carries only the three-path empty-listing source/test/docs chunk, preserving foreign GOROOT permission/gosec changes. Commit `86cb0aa071` carries the five-path exact-argv/exclusive bounded-capture chunk, preserving other functional-documentation edits. Their retained scoped negative/control/native proofs are not repeated for landing. Neither commit closes the original schema or historical populations. |
| Printed-verdict diagnostics do not reproduce the earlier failures | `job-tooling-phase6a-printed-verdict-two-failure-diagnostic-20261104a-95645e7f.log` passes only the two previously failed branches, with delegating diagnostics:56 actual injected-stage calls, green code0, and device-full code3 with the original ENOSPC log-save cause. Its Git operations are quick. The original sequence included two predecessor tests and lacked reports; instrumentation also changes timing. No product repair or original-failure explanation is inferred. A predecessor-qualified passive-state experiment remains prepared, not run. |
| Native hook composition remains failed despite passing children | `job-tooling-hook-current-native-unit-consumer-proof-20261104a-89fae41d.log` returns2:28 of30 probes pass, but behavioral-fixture population and hook-source drift both fail. Source tracing identifies the former hash's changed input as the already-corrected canonical metadata header in `probeCompleteSpec`, not a changed category declaration. Exact prior approval provenance and final seal refresh remain required; no hash is blindly repinned or overall GREEN claimed. |
| Current schema CLI family has bounded passing evidence | `job-tooling-current-schema-cli-family-not-legacy-seventeen-20261104a-7518e4ba.log` runs actual named deactivate, activation-round-trip, diff and migration cases under the current single config/cli family selector and passes. It does not identify or reconstruct the original17, resolve the historical FlowSpec pair, or erase the separate L2TP membership limit. |
| Derived-artifact lifecycle reaches its real native draft entry | `job-tooling-hook-current-native-derived-draft-proof-20261104a-12a39e8c.log` passes the one actual draft, including exit0 and all six lifecycle stdout assertions. The native unit's two drift failures remain separate. Required80-iteration loaded proof, independent promotion judgment, promoted run and final seal-backed unit proof remain owed. |
| Derived-artifact load and promotion complete on the pinned native | `b55fc042` completes exactly80 actual draft invocations, reproduced=false, with all child exit/status assertions retained. Independent judgment approves only the lifecycle startup/read-render/invalidate/readback carrier; promoted native `6fc7d940` passes all six markers. This is not the whole Runner suite or proof that startup workers are joined. |
| Separate hook ratchets restore one exact native composition | Header-only permission and category-golden approval `856C` remain distinct. Actual source observation `51d99c31` first reports the changed fifteen-direct-package hash, then the stored-ratchet test passes after that exact refresh. Build `affa8eb3` yields native SHA256 `768aa55d40efb8ef2737173e7ca94c8d403e1cdb455c40eae12ea41d777288a7`; its actual `6468934b` unit command passes30/30. The old28/30 failure remains recorded. The seal excludes its own implementation, transitive/toolchain inputs, commit debt, derived implementation, root admission and rules/mirrors. |
| Combined hook review finds two uncovered integration bypasses | Independent `HookPhase7CombinedReview` identifies malformed metadata returning success from `mechanisms.Problem` through the actual commit consumer, and lexical test/extension exemptions preceding canonical producer-subject resolution. Main reads and verifies both producers. Test-first repairs are pending; the fifteen-package source freeze is reopened. The separate spec audit establishes requirement/evidence alignment only, not combined correctness or Phase7 closure. Native30/30 is historical proof for its artifact, not post-repair evidence. |
| Callable ownership baseline demonstrates silent partial publication | `job-tooling-callable-owner-first-semantic-baseline-20261104a-445a7db2.log` observes46 semantic failures across helper aliases, parenthesized calls, opaque/shadowed/indexed/returned/generic callees and the initial snapshot membership checks. Both plugin and YANG consumers publish ordinary-only results or omit `owner.yang`; ordinary and direct-installer controls reach their complete reports. All four argument-registration cases pass. Dirty/HEAD-retention assertions are not reached. Only the independently admitted normalized-callable-owner repair is released; assembly leaf effects and Root-method handling remain unreleased. |
| IPsec logging and build-only staging restore their exact consumers | `job-tooling-ipsec-debug-and-build-only-staging-restoration-20261104a-9a32fd8b.log` passes the actual prepared-peer logger-environment consumer and both build-only staging/failure-stop tests after the earlier semantic REDs. This proves neither a live IPsec peer, image build, kernel behavior nor a performance result. |
| First real own-system carrier stops before image creation | `job-tooling-own-system-real-kernel-image-command-carrier-20261104a-c35499a0.log` fails at `gokrazy/kernel/kernel.config` lookup. The canonical fragment exists; the actual runtime profile resolver joins relative paths while this bare-Answer Go test runs from its package directory. Whether this is missing carrier initialization or an actual CLI defect is not yet established. No image, guest boot, supplied-kernel acceptance, mount or command behavior is proved. <!-- doc-links: ignore (the path the recorded run looked up; the file is now deploy/kernel/runtime/kernel.config) --> |
| Five source-causal RTR mutation artifacts are prepared, not exercised | Scratch manifest `rtr-cuts-4f95a2b5-20261104-f7962abeed77/manifest.json` retains exact single-file overlays, two source anchors, original/replacement/mapping hashes and unchanged live-source checks for the five approved cuts. Source-bound clean builds, semantic REDs and newly rebuilt restorations remain unrun; artifact-only native CLEANs are not substituted for them. |
| Both combined hook findings have discriminating restoration and independent clearance | `6bd61437` observes four malformed-metadata false accepts at the real commit consumer and canonical-subject exemption failures at the registered design gate. `1562e794` restores exactly the four metadata branches and all three affected canonical-classifier roots, including all18 unknown-identity negatives, with no skips. Independent D531/BFFC delta review closes both P2 findings; existing predicates, tests and oracles are preserved. This is the repair delta, not whole-spec closure. |
| Post-review hook seal and new native composition pass separately | Actual `355b5c59` observation reports source hash `ec7960bc467e66ab78e48e3346c0acdb369b9ee6f54ca71ed987d85717e16374`; only the source-literal bytes change, then its scoped restoration passes. Build `f2fc9c6b` produces native SHA256 `bc2cc14366cbe496b61532827ec0a09a59c81790ed7789948c3b0ce7100de6ad`; actual native `83d5fcf1` passes30/30. Category approval856C is unchanged. Native323's28/30 and native335's earlier-artifact30/30 remain distinct historical evidence; all fifteen-package exclusions and mutable-root limitations remain. |
| Captured publication uses its own prospective source fingerprint | The live `ec7960…16374` population includes seven foreign watched-file changes excluded from the55-path selection. `d22c786b` reuses the existing serializer through a temporary one-file compiler overlay, cross-checks that live digest, then reads185 immutable source records in fifteen scopes from prospective tree `bd3eb985dd88f1d7c9263ef28cd6e03e61ae1d61`. Its observed fingerprint is `1b44e4e255fe9cdee6327d0b3965a15c5a9498a7e5b63496443604685cfac76b`; only the expected source literal is bound to that selection. No foreign files, shared index or source-tree copy/export are used. Native349 remains live-tree evidence, not prospective native composition; a dirty-tree mismatch against the prospective seal is expected. |
| Passive original-order lifecycle diagnostic reaches every intended cause | `0856e3b8` passes the original three-test order and all four printed-verdict branches. Reports show cleanup overriding completed green stages, branch refusal before stages, green0, stage-failed1, ENOSPC log-save3 and cleanup1. All56 stage actions are injected callbacks, not whole verification. This is another nonreproduction; it does not attribute or repair `a1129486`'s earlier exit. |
| Callable-owner restoration exposes distinct stale-initializer publication | `7ae35318` passes the five new ownership roots, the two reached legacy alias/callback roots and the explicit immediate-closure control; retained-snapshot assertions now execute. Its six new mutation cases publish uncalled A rather than executed B through reused short declarations and pointer/address escape. Conservative shared-scanner repairs are source-reviewed and frozen, but post-fix restoration remains unrun. No Root-method, assembly-leaf or whole-inventory claim follows. |
| Real Ze image boots, but command identity validation still refuses | `7999f7ca` builds image `a8fcfd282e805faf`, boots under KVM and reaches ordinary-user SSH, then refuses the compound identity check before the requested command. Retained console SHA256 `4ceceb0760fdf7b3a9b5d9f98346cb222a7611b11a4e5c30764cf4854bbb3e78` independently records kernel7.3.0-ze, `/gokrazy/init` and squashfs. The failed primitive is unknown; unassigned command-exit0 is not command execution. Source review also finds missing root propagation and runtime resolution staging over the requested kernel before comparison. Those repairs remain pending; no input-preservation, scratch-writeback, PPP or RFC guest proof is claimed. |
| Existing RFC outcomes are recovered rather than repeated | Retained `cd55e29e` contains the actual third-party/foundation writer-reader RED; `488991fc` restores P23 and passes all eight named P25 dispositions. The original explicit-kernel selection root now passes both subcases in `6bd61437`; the earlier compatibility proof is not rerun. Actual GTSM clean/broken/restored/paired-solo execution on Ze's system remains owed. |
| Current whole-wrapper clock control does not reach capture | `30fc6cdd` fails current A at viewport setup with killed/deadline output, before any PNG or geometry sidecar. B remains unrun and the A/B comparison is inconclusive. The earlier whole-wrapper success is not substituted for this control; no geometry, raster or original080d attribution follows. |
| First actual authored-poster attempt requires isolated placement | `5f31c27e` fails before daemon readiness. Diagnostic-only `a99dd9f8` exposes host docker0 setup refusing permission without CAP_NET_ADMIN. No poster is captured. No host privileges, host networking, authored steps, image assertions or rendering tolerances are changed; the existing private renderer is the next execution target. |
| Current standalone renderer binaries are built, not yet browser proof | Native `6b708516` passes `site terminal-demo build binaries`. SHA256: ze `a94f301c907c3b8aed70558665305e8f4d4e518737b715baae10581f226889fe`, ze-demo `52016265594e5bcb8cac6153480273626efaa895e4d0c5ddeb48587c8421332a`, le `a9dde4e2246aff1d641c170f4a8060692c5f1813d9913532d9c4bda50e0edaff`. Actual public validator/recorder execution remains owed. |
| Existing isolated renderer refuses its absent image before execution | `077eaf09` reaches actual Engine/manifest/kernel/image preflight and refuses the missing prescribed renderer image. No container, validation journey, recording or three-WebP comparison runs. Native `site terminal-demo build image` is started to satisfy this exact prerequisite; no admission check is bypassed. |
| Required renderer image is now built | Native `64e5f4c7` completes the prescribed `site terminal-demo build image` successfully. This supplies the missing execution prerequisite; it is not validation, recording or poster proof. |
| First isolated public entry run separates validator success from recorder failure | `job-tooling-browser-real-validator-recorder-and-routed-posters-20261104b-077eaf09.log` reports the validator command successful. The actual authored Node recorder then fails at line33 Save: finite requests do not settle within the existing five-second wait bound. The three-capture subtest is not reached. No budget, authored step, image assertion or rendering flag changes; the recorder failure's cause remains unestablished. |
| Independent current browser review exposes and clears carrier-placement defects | Capture review is source-scoped CLEAN. Lifecycle review finds the new integration package unclassified, then finds that its container child cannot rely on a forwarded host session identity. The current carrier explicitly uses the existing owned Docker renderer and parent-mounted TMPDIR; the documented host invocation and justified QEMU exclusion resolve both reviewed deltas. Independent test judgment approves that written-reason contract, but its approval recording and actual poster execution remain owed. |
| First actual self-routed three-poster proof passes | `job-tooling-browser-save-idle-facts-fixed-scope-first-routed-posters-20261104b-ef74ab26.log` passes the unchanged WebP-container checks, exact equal-input byte comparison and hostname-only different-byte control. The inner test uses the normal native browser without the outer diagnostic CLI wrapper. Its retained `web-config-poster-renderer-1962626889/scratch/web-config-poster-4046265881/{first,same-input,hostname-only}.webp` payloads are actual1680×1008 captures; the first is visually inspected. The outer authored Node recorder also passes under the scalar-facts diagnostic wrapper. This is not an attribution or repair of the earlier normal-recorder Save timeout, nor of original080d. |
| Final workspace corrections have separate reviewed source and pending runtime proof | Startup failure now reads its final daemon log after the existing owned Stop/join. Relative state overrides are made absolute before private-directory/config/import-operand derivation, and setup/daemon children use the private cwd. Independent reviews clear these applied deltas. The initial build admission stops on the owned audit artifact, not compiler failure; after preserving its data and restoring only ownership changed by the run, `9b1209db` builds the final runtime. Actual relative-root busy-port RED/GREEN and normal owned-output recording remain unrun at this entry. |
| Real public-native startup diagnostic loss has a discriminating repair | `77189ba0` binds old runtime SHA256 `52016265594e5bcb8cac6153480273626efaa895e4d0c5ddeb48587c8421332a` and final runtime `4f56ea02930ccce2589a3d96fcbf82f648aed9910197bfe5d615ad5ab49caf14`. With the same owned private8443 listener and relative state-root override, the old child reaches the specific `STARTUP_CAUSE_MISSING` assertion RED; the final child preserves the actual occupied-listener cause after private workspace removal and passes. Both retain the original authored90-second deadline. |
| Final normal native recorder proves relative-root and output isolation | The separate unwrapped `TestToolingActualOwnedRuntimeRecord` in `77189ba0` passes the actual final native `run web-config record` path, all authored transitions and real WebP emission from an owned caller cwd with relative state override. The caller's audit sentinel remains byte-identical. Retain `artifacts/final-native-record-2744574168`; the earlier normal Save5s failure remains unattributed, not erased by this later positive. |
| Integration population consumer finds additional unclassified carriers | First named consumer `d8784819` reports five unexcused packages: chaos/web, component/web/testing, le/site, test/cli and test/pppoeac. Current browser and already-landed CLI host routes receive explicit documented classifications; unpublished other-phase and pre-existing foreign populations are not silently excluded. No overall coverage-gate PASS is claimed. |
| Browser integration classifications are independently approved without waiving other populations | `job-tooling-browser-classified-integration-declaration-consumer-20261104b-d8784819.log` retains only chaos/web, le/site and test/pppoeac as unexcused. The three current browser/CLI routes are explicitly documented and independently approved; the official writer records `qemu.TestEveryIntegrationPackageIsNamed` in Main's `tmp/commit-weakening-approved-4f95a2b5.md`. The overall gate remains RED for the three separately owned populations; no blanket exemption or false GREEN. |
| Permanent store-consumer regression discriminates relative-root normalization | `156a955d` retains all four original absolute alias inputs and adds four relative overrides under an owned caller cwd. A single compiler-only removal of `filepath.Abs` leaves the four absolute controls passing but makes every relative child fail its actual private-store write. Restored production code passes all eight, including the unchanged foreign-store sentinel checks. No production mutation or path-only/echo assertion substitutes for consumption. |
| Ownership review exposes shared-entrypoint effects; first repair does not pass overall | The default renderer entrypoint rewrites shared demo-home SSH config and recursively chowns shared runtime scratch. Earlier SSH contents were not captured, so preservation cannot be claimed. Protected `e1ecce0c` observes the specific shared SSH write refusing on a read-only mount; its direct-entry child passes all three WebP assertions, but the extra ten-second ownership-return container times out and the whole test fails. That extra container is removed, not given a larger budget. No guessed restore or foreign-file deletion. |
| Private-root restoration exposes the native Unix-socket pathname bound | `57944538` again observes the specific protected shared-SSH failure. Its restored existing-entrypoint/private-root route then fails before capture because the native browser socket would be107 bytes, exceeding its explicit103-byte maximum. The fixture now uses its writable artifact mount directly as the existing demo root, removing16 unnecessary pathname bytes without renaming sessions, adding browser controls or changing budgets. Independent source review clears the private-root isolation and shortened layout; actual restored three-poster execution remains pending at this entry. |
| Private-root isolation reaches real captures and returns owned files; poster gate remains RED | `0119f42f` reaches the first and same-input authored journeys and emits both WebPs under the private mount. After the normal failing child returns, both actual files are uid/gid1000:1000, mode0400, size61282 and readable with identical SHA256 `673b056da7d0671cb629c259c0e294653d0f456d21f4f387897daa4822e3decf`. No reclamation timeout recurs. The hostname-only third journey fails at line33 Save request settling and the entire test is RED, not a three-poster PASS. This exercises the reviewed root/path/ownership repair but does not attribute or fix the earlier Save failure; P-19 remains open. Forced-container-cancellation artifact readability is unproven. |
| Reviewed browser component is committed without phase closure | Exact generated-script execution `94a61fd0` publishes `553f9543af`,35 files. The component carries shared authored execution, SDK request observation, capture/lifetime ownership, private renderer placement and the four owned journal rows. Eight direct fixture approvals and the existing independent integration-classification approval are carried as trailers. Known poster/three-population reds and all historical limits are explicit; no full Phase4C/spec closure or push. |
| Scalar failure diagnostic observes a real positive pending request | `269b542d` fails the first journey at line42 Confirm Commit: observer installed=true, numeric inflight=1, document complete and quiet4946.8ms. This rules out missing observation or a negative counter for this observed failure; the request endpoint and backend cause remain unknown. Only false poll answers gain scalar facts, with no added command, retry, wait, frame or altered capture predicate. The entire diagnostic run is RED, not a normal three-poster proof or attribution of earlier Save failures. |
| First pinned clock attempt is a different root, not the frozen open-page control | `229b1864` runs current `TestChaosCaptureUsesControlledProducerClock` (source6827), observes unequal same-input PNG bytes, then cannot retain diagnostics because the child has no owned session root. This is not frozen95B3 `TestChaosOpenPageUsesProducerClock`, whose1700/3300ms waits were absent. The invocation's intended-target label was wrong; no frozen-root, geometry, raster or original080d attribution follows. The exact95B3 identity and existing Main-session prerequisite are recovered before another clock execution. |
| Request-metadata diagnostic passes commit but exhausts the original case budget later | `212a7363` reaches line46's authored wait, then the original90-second case expires. It does not reproduce the five-second settling refusal or identify that earlier pending endpoint. Retained private audit `3ED5` records the actual web config commit successful; joined private daemon log `7830` is retained. The diagnostic preserves the three-journey order/counters/deadlines but deliberately retains workspaces after unchanged Stop/join, so it is not cleanup/restoration proof. No timeout increase or failure attribution. |
| Exact frozen open-page root now retains its failing pinned-renderer evidence | `5d65e311` executes unmodified95B3 `TestChaosOpenPageUsesProducerClock` from the already compiled binary, in a distinct private pinned-renderer placement with the actual Main identity and read-only real ownership marker. Its original1700/3300ms waits,30/35-second boundaries,1280×900 inputs and byte/HTML oracles are unchanged. The fixed-input pair fails; producer advance also captures. All three actual PNGs are retained under `web-config-poster-renderer-405578849/demos/terminal/artifacts/scratch/chaos-live-clock-2420962463`. Both fixed-input PNGs are1280×900 and differ at exactly28 RGB pixels, bounding box314,86–1268,446; exact coordinates/values are retained in `clock-pinned-private-renderer/actual381-pixel-diff.json`. The page and crops are visually inspected. DOM geometry and the cause of those corner/control-edge changes remain unproven; original080d and prior host controls remain distinct. |
| Foreign IPC vet error is not clock evidence or a browser patch | `5d65e311` also prints `filter_batch.go:142` unresolved `filterBatcher.exchange` during vet, although the frozen child runs and fails its own image oracle. Current source is a concurrent split: `filter_batch_bytes.go`0EF7 now declares that method without build constraints; the stale workspace symbol still pointed into the old file. No foreign source is edited, no vet is disabled and no green wrapper composition is claimed. The next new Save diagnostic uses the present split source rather than retrying the old clock check. |
| Passive step trace stops at a distinct first-navigation error | `979545a5` reaches the browser with86.669s of the original case remaining, then native first open fails with `net::ERR_SOCKET_NOT_CONNECTED` at line13; Save and request-settling diagnosis are not reached. Owned daemon log `A0AA` shows startup/listening followed by normal joined shutdown, with no TLS cause. The owned native-browser directory retains only engine/pid/version files, not a network log. No blind retry, endpoint attribution, timeout change or browser override follows. |
| Written clock polling repair is not yet a verified pixel fix | The source owner changes17 periodic polling sites, initial and returned markup, to bundled HTMX4 `innerMorph`/`outerMorph`; ordinary click/navigation/SSE modes, CSS and frozen95B3 remain unchanged. Old polling paths replace unchanged nodes; native Morph has existing unchanged-node/text/attribute retention. Source review and exact expected-output judgment are independent and pending. Goldens/tests are not edited; fresh candidate rebuild plus the unchanged root is running. No repaired-pixel or historical080d claim yet. |
| Unchanged open-page clock proof passes after the polling-mode repair | Fresh current-source binary in `f19a37fa` passes exact95B3 and its outer private renderer invocation. The same original case/outer deadlines,1700/3300ms waits,1280×900 viewport, fixed20s/15s expectations, exact PNG-byte equality and40s/35s producer-only advance remain mandatory. Before `5d65e311` was RED; after `f19a37fa` is GREEN in the same owned pinned placement. Independent polling-source review is CLEAN. This proves that current open-page path, not universal screenshot determinism or original080d attribution. |
| Separate three-session PNG consumer still has a retained four-pixel mismatch | `34e69c0b` runs only older6827 `TestChaosCaptureUsesControlledProducerClock` against the fresh383 binary and remains RED. Actual first/same/advanced PNGs are retained under `web-config-poster-renderer-4050669302/demos/terminal/artifacts/scratch/chaos-clock-capture-2097851314`. All are1280×900; the first/same pair differs at exactly4 RGB pixels, bounds355,127–386,189. Exact values are retained in `clock-pinned-private-renderer/actual384-old-consumer-pixel-diff.json`. This is distinct from the green same-page root, the earlier28 pixels and original080d; cause and geometry remain unproven. No oracle, mask, tolerance, CSS, timing or browser-flag change. |
| Independent clock maintenance preserves stronger exact contracts | Official Main ledger carries cumulative NativeMorph/051E authority for the three golden consumers and the two specific polling/event units. The root-opening-only OOB proposal is refused and remains unapplied; exact A78F instead requires complete nonempty producer uptime spans in both responses, the actual stats stream-root target and whole-response OOB counts1/2. `c88d12ce` passes independent-render determinism, fidelity, grid polling and strict event integration; only two timeline golden subcases fail at fixed-clock boundaries. This is test maintenance, not a product fix or PNG-oracle approval. |
| Two exact fixed-clock boundary expectations are restored without rerunning passing consumers | Read producer window/percentage/tick arithmetic justifies50% midpoints,100% endpoints and the inclusive2h59m0s left tick. Independent087F approval covers only four literal rules, five sites per file, in two named goldens plus one shared explanation on those two existing fidelity keys. `5023e1c2` passes only the two previously failing golden subcases and the fidelity validator whose explanations changed. All other385 passes are reused, not repeated; no clock shift, normalization, tolerance or wholesale refresh. |
| Broader producer-clock review finds a separate broadcast snapshot race | Source review identifies `broadcastDirty` sampling time before its state lock and later rendering stats/events from a second live-state lock window. A concurrent newer event can therefore be rendered against older `now`; actual `formatElapsed` preserves negative milliseconds. The single P2 is being repaired at the snapshot boundary; other reviewed clock consumers, ordering and ticker teardown have no additional concrete findings. No verified-fix or negative-age runtime proof is claimed yet. |
| Broadcast snapshot repair clears independent review and changed consumer paths | `broadcastDirty` now takes one state write lock before `Now`, through dirty consumption, rendering, existing nonblocking broker enqueues and transient clearing. Independent delta review closes its P2 with no new concrete findings or lock-order cycle; slow-client HTTP writes remain outside that path. `4999689d` passes the four changed broadcast/ticker/HTTP-SSE/peer-order roots, then builds a fresh final clock binary and passes unchanged95B3 plus its private-renderer wrapper. No controlled reproduction of the old interleaving was added: that concurrency-coverage limit is retained, rather than reporting an unobserved race RED. Prior exact-golden passes are not rerun. |
| Clock host classification removes only its own coverage gap | Exact29FF host-route proposal is independently approved and recorded cumulatively with the prior three browser/CLI routes. The documented clock invocation keeps both integration tests and their exact PNG assertions, requiring native browser dependencies and an actual owned session root. `6e62e4f1` still fails only for `internal/le/site` and `internal/test/pppoeac`; those populations remain owed in their approved phases. No overall coverage-gate PASS, guest-browser claim, four-pixel waiver or full Phase4C closure. |
| Clock component is published after the external build prerequisite is repaired | Official preparation `4bf6e52b` captures44 sources with known limits and six independent approval trailers. Exact script execution `148e8637` first refuses before publication because a foreign reactor import is unused; that source is left untouched. After the foreign file changes fromA152 to2EBD and removes the import, the same printed script publishes `368d42ae36`,44 files. No bare-launcher HEAD export, shim, bypass, repeated browser check or push is used. The component lands; full Phase4C and its remaining capture/Save evidence obligations stay open. |
| Frozen callable-mutation repair passes its previously unrun restoration | `df14bc51` runs current F5C9 semantics and passes all six plugin/YANG mutation cases for reused short declaration, value-spec pointer alias and helper-parameter address escape, the three shared declaration-input mutants, and reached alias/callback/immediate-closure controls. Actual refusals name mutated or escaping callable ownership rather than publishing uncalled A. Earlier five owner baselines are reused, not repeated. No whole inventory/site, native completeness, rejected normal-return design or assembly-v3 claim follows. |
| Old kernel-library API reproduces input mutation and missing output ownership | First baseline `e36477e2` fails both new regression roots: warm resolution replaces the requested fixture kernel bytes and changes0600 to0644; all three cold cases pass Root="" and relative shared `tmp/kernel/build` to the actual default builder boundary, mutate the requested input and miss owned cleanup/retention context. Tests substitute only the existing native backend on cold paths; no real kernel/image/guest is built. Production remained unchanged for this RED. The staged root/ownership repair is now released, with assertions intact; no fix or original339 identity attribution yet. |
| Tiny committed corpus reaches the actual native inventory command | Current named working-source nativeSHA11ae4f532f7bde5c3e607cf70e150310ccf6cb7f3644932e05150ae322856a70 records Go1.27.3, ze_le/all feature tags and revision1df2a04+dirty after392. New throwaway-only overlay executes its actual `repo inventory` with the JSON pipe from a separate empty cwd and canonical owned fixture root. `c907b110` first stops before inventory at the correctly enforced inherited build-name mismatch; producerE617 confirms the cause. Correcting only the harness name/LE_BIN gives `186c611f`: four exact direct/named-helper plugin/YANG reports, then six exit1/empty-stdout refusals naming caller, ownership and mutation/address cause. No assertion, budget, frozen producer or product change; earlier owner tests are not rerun. Carrier4005/overlay11E1 and source fingerprints remain retained solely for this proof. Narrow publication is still blocked by5354's uncommitted evaluator/registration/assembly prerequisite closure; this is not full Root, assembly-v3, site, source-completeness or phase closure. |
| Kernel-library ownership restoration passes before any real guest replay | `76804da0` passes the two actual393 regressions and four new appliance behavior roots: warm requested bytes/mode remain intact; cold publish, requirement refusal and builder error use owned selected-root output; opposing decoy manifests cannot determine enforcement; equal inputs retain prefix-independent cache identity; all18 warm/cold/default/internal-override CLI-handler staging/cache controls pass. The approved0136 cache-refusal test preserves all three stages and now checks selected-root data, empty key and typed config cause/path instead of repair prose. Only the existing native backend is substituted; no real Go/kernel/image/guest command is proven. Independent staging review is CLEAN, with artifact-absence, cache-publication-error and cleanup-error fault injection still unexercised and no locking/no-clobber claim. |
| Root-chain review catches and reproduces an unnecessary argument rewrite | Independent P2 identifies unconditional `absoluteParentDirArgs` rewriting consumed flag values and tokens after `--`. New throwaway `e0a73c3f` observes both corruptions on the actual old helper; genuine separated/equal parent controls pass. Main reads `ExecuteGok`/`keepWorkingDir`: entry stays in invocation cwd, restoration occurs only afterwards. The helper and its sole Run call are cleanly removed, retaining existing building-parent and modcache normalization; fix-only independent review accepts the source delta. The old-helper carrier is retained as RED evidence only, not rerun after deletion or treated as post-fix proof. Actual Run/editor consumer smoke and stronger nested-root test judgment remain pending. |
| Previously unanswered foundation roots now have exact execution witnesses | `7bafbe40` selects only E252's ten gaps and passes all ten, including first recovered restoration of the actual3533f51f full-report RED, standalone module reachability, duplicate schema identity, conflicting Darwin/ARM64 context normalization and six independently approved changed Collect roots, including all three unreadable-area subcases. Prior callable/mutation/header/assembly/native controls are reused rather than repeated. No full Root, selected-tree, site or arbitrary native-body support claim follows. |
| Nested source roots and the real mutating editor consumer pass after the clean deletion | `472c77b4` passes all four D535-approved behavioral roots: native/foreign preparation reads the selected missing manifest; Run preflight and both Docker-host routes refuse selected rather than decoy source inputs. These replace callback/root-equality echoes with real path/cause/effect checks. Its separate bounded throwaway consumer executes actual Run, gok edit and an execed fixture editor with real pinned Go version metadata: both literal `--parent_dir=lab` and ordinary instances are edited under invocation-relative parents; source-root decoys remain unchanged. Current-source native build `d037e62d` also passes. No kernel/image/guest command, actual339 identity attribution or broader platform closure is inferred; passing396 appliance roots are not rerun. |
| Standalone reclamation reaches the actual native command without unrelated setup gates | `f1a4edc8` runs named native observed asSHA55c5825ea8aa42ddde188e3d0bde8a63cc67124a464bb95a0c7334fda7bca36d against only an authored private Git administrative fixture. Actual `reclaim worktrees` JSON returns matching exit/report0 and accounts for both locked/dead directoryless removals while preserving live/outside registrations and sentinels. Malformed and unreadable ownership then yield matching exit/report1, meaningful cleanup causes and unchanged protected state; no verification stages or job admission appear. Full stdout/stderr/state and results remain in `cleanup-phase6a-native-a4tzulbs`. The commit launcher later rebuilt that mutable named path asSHAdda803eaaeaf043f89d6e4a99442708d85293047252d0e50018ee2b73e09d7a1; an immutable copy of the earlier55c image was not retained, so the recorded image identity is historical, not the current file. Normal startup remains intact; successful stdpatch activation is not a reclamation prerequisite and is not claimed. Retained10dd/720/0fc/342 proofs are reused. Original304 remains unattributed,319 remains nonreproduction,342 uses injected actions; guest/VM/six-route and whole-verification success remain unproven. |

The original missing artifacts, unattributed pixel mismatch, unverified native
command/kernel/PPP workflows, original live-checker obligations and foreign CodeQL
missing-file limit remain unchanged. No push or deployment occurred.

### Continuation on 2026-11-05

The following logs are retained under
`tmp/session/2026-11-05-001121/scratch/`. Main ran all builds and tests through
job admission; subagents performed source work only. These results do not close
the historical evidence obligations above.

| Observation | Evidence and limit |
|-------------|--------------------|
| Approval companions published | `c3209670ec` lands the four previously untracked approval identity/publication companions, reusing their retained scoped proofs. |
| Commit publication and prospective content | `job-commit-publication-missing-proofs-4deff013.log` passes all ten selected roots under race instrumentation and full feature tags. The new replacement/append test proves distinct message ownership, exact publication order and one legitimate Git-derived obligation despite a foreign legacy shard. It lands in `efe2fad70b`. |
| Canonical ASN text parsing | `job-asn-element-boundary-baseline-e2101eb5.log` passes the existing AS-absence verdict and new numeric/text boundary controls before the parser replacement. `job-inventory-and-asn-repair-scoped-8f76a6fc.log` passes those same roots after the fix; that mixed job is red in inventory. The duplicate numeric-parser pattern no longer matches the reached source. `6325dbe70d` publishes only the ASN hunks and new test, preserving other route-checker edits. |
| Inventory mutation policy | `job-inventory-mutation-policy-1eeb0701.log` passes all six selected mutation/owner roots with race instrumentation and full features. Earlier public Collect migration proof used only ze_le tags and remains narrower. |
| Additional inventory omissions reproduced | `job-inventory-registration-loss-baseline-f66d901a.log` observes stale metadata through a ValueSpec pointer alias and missing plugin/YANG installers inside registration arguments. The repair run `8f76a6fc` passes both new roots and reached callable/closure controls, but fails two existing family-helper cases at unresolved method ownership. The foundation remains uncommitted and incomplete. |
| Browser Save endpoint identified | `job-browser-save-request-attribution-a76c95a5.log` completes the first journey, then the second fails at Save: POST /config/form/ remains pending for 4914ms. Retained daemon logs do not identify a blocked handler. |
| Instrumented poster journey passes without attribution | `job-browser-failed-save-owned-stacks-c8567278.log` passes all three journeys, equal-input image equality and the hostname negative control. Its failure-only owned SIGQUIT hook never runs, so it yields no stack attribution or timeout repair. Artifacts remain in this session's web-config-poster-renderer-2818059241 directory. |
| Native editor capability admission | `e4eef31a2d` publishes the companion. `job-editor-native-capability-positive-073e5e3f.log` passes TestEditorSuiteNativeCapabilityTarget through the registered editor command. The owned user namespace reports the required effective capability; the authored dirty assertion and post-join work cleanup pass. This proves admission and editor execution, not privileged host-network operations. |
| Canonical RFC disposition accounting published | `37cf1d1d03` publishes the declined-index writer, four accounting companions and selected documentation. `job-retained-method-baseline-and-accounting-99ccaf5e.log` passes the four selected RFC roots under race instrumentation and full feature tags; inventory fails independently in that mixed job. No own-system guest or explicit per-kind header-count assertion is claimed. |
| Concrete receiver restoration | `job-retained-method-restoration-kernel-baseline-ca2c40c9.log` passes constructor, defining-package, interface/unsupported-owner and registration API collision controls, plus both registration omission regressions. Range controls and flowspec projection fail. After correcting the parser's synthetic range binding, `job-retained-range-kernel-payload-restored-fc37fb3d.log` passes all four selected inventory roots, including every range and family-helper case. This does not establish full-root inventory support. |
| Kernel payload drift reproduced and restored | The same `ca2c40c9` baseline passes identity diagnostics and sudo PID1 checks, but both new kernel payload roots fail: QEMU consumes changed requested bytes and starts after a pre-acquisition replacement. After the private streamed and hashed payload fix, `fc37fb3d` passes all four selected QEMU roots, including caller preservation and refusal cleanup. Real guest execution remains owed. |
| Chaos screenshot difference narrowed | `job-chaos-capture-geometry-runtime-ee2dff7d.log` fails original equal-input PNG equality. Main's decoded comparison finds two differing pixels at (374,188) and (385,188), within a rounded remove control. Observed geometry agrees except quiet timing. This does not identify a raster producer or establish a repair. A diagnostic with one additional capture per existing session built successfully in `job-chaos-capture-pair-build-7589221c.log`; its runtime result follows below. |
| Pixel drift also occurs within a browser session | `job-chaos-capture-pair-runtime-c958ece0.log` fails the original equality assertion and retains all six PNGs. Main's decoded comparison finds six differing pixels between the first session's captures; the same-input and advanced-clock sessions each have zero within-session differences. The two original equal-input images differ at (355,127) and (355,168). Adjacent observations show renewed request activity after readiness. Neither request activity nor rounded-control geometry is yet an attributed raster cause. |
| Actual-root inventory remains incomplete | `job-inventory-current-root-once-0ff56994.log` reaches TestAnswerAnswersTheInventory with the current producer and committed main inputs, then refuses internal/analyze/convert.go:21. Source tracing identifies the direct retained pointer method (*subdispatch.Dispatcher).Register. This is a current pointer-method boundary, not evidence of the previously observed err.Error failure or a successful report. |
| Native kernel and own-system command replay | The native host-driver build succeeds. `job-own-system-runtime-kernel-stage-475f79dd.log` reports kernel ready at the keyed 7.3 runtime amd64 Docker-backend cache tree. Image preparation reuses key baba9c16fe28d14c. `job-own-system-command-real-replay-a4c53cfc.log` passes TestDockerLabCommandRunsInZeSystem: ordinary UID1000, exact PID1 executable, squashfs root, runtime release, no Docker socket, readable inherited job token, exact private scratch writeback, and VM shutdown. The printed hvf:kvm:tcg is a candidate list, not proof of selected acceleration. This current replay does not attribute the original November 4 identity failure or complete RFC guest discrimination and six-route cancellation. |
| Validated kernel payload published | `2694c76025` publishes the private payload producer, acquisition regressions and selected documentation after the scoped and real guest proofs. Concurrent `934e7d8c03` already published the shared transport, so this commit carries only the payload delta. |
| Pointer-method compatibility baseline | `job-retained-pointer-method-baseline-168ccdbc.log` refuses the imported pointer and range positive controls and all four pointer API-shadow cases at unresolved receivers. All sixteen unsupported-owner controls pass. The reviewed narrow direct-pointer implementation is now authored; restoration remains pending. |
| Lexical registration guard discriminated | `job-inventory-import-guard-discrimination-be37a8d2.log` uses a one-file overlay restoring only the old raw-import-alias classification. All four concrete API-shadow cases fail with incorrect registration argument refusals. Live-source equivalents passed in `fc37fb3d`; no live producer was reverted for this observation. |

The inventory foundation is published in `5a6bd238c1`. Pointer-method
restoration passes in `job-pointer-restoration-rfc-transport-baseline-3a5de1f2.log`.
The next actual-root refusal is `internal/appliance/homebrew.go:82`, on
`info.IsDir()` after `os.Stat`. The owner chose to retain Git-only inputs and
design a general external-effect proof. That design is in progress; no external
source population or standard-library exemption is authorized. This is not a
successful full-root inventory report.

The RFC unit transport passes four scoped roots with full feature tags and the
race detector in `job-rfc-own-system-unit-transport-restored-258e3840.log`.
`job-rfc5082-ipv4-own-system-record-d89cbcf5.log` then runs the exact IPv4 GTSM
unit in the own-system guest: clean PASS, disclosed hand-written metric-zero
break FAIL at route readback, zero skips and owned VM shutdown. The kernel
SHA256 is `329167c42bdff84d8cba8f3e1f5bdfadef22611836ea1da5e6748b8196f5b750`.
This failure observes the missing installed metric, not a non255 emitted packet;
the broken run does not reach the packet assertion.

The corresponding IPv6 observation passes clean and fails at the metric-zero
route readback in `job-rfc5082-ipv6-own-system-record-correct-id-22fa20b7.log`.
Clean compilation succeeds in `job-gtsm-restored-packet-build-f1e9bc73.log`;
`job-gtsm-restored-and-negative-packets-36ead9b2.log` then passes both restored
positive units and both unchanged no-metric negative packet units in the same
native guest, with zero skips and owned VM shutdown. Commit `e4bfeb7789`
publishes the transport, placement regressions, documentation and both exact
unit records. This completes those GTSM observations, not the separate paired
proof or the whole phase.

The owner approved retaining every GTSM check while moving P-39's paired-break
carrier to a separate native AS_PATH test using existing redundant guards.
The concrete proposal is retained in
`tmp/session/2026-11-05-001121/scratch/phase8-p39-paired-carrier-design.md`.
`job-rfc4271-native-paired-record-a36e0947.log` now proves the exact new AS_PATH
unit clean PASS, combined FAIL with an actual added AS_PATH and changed
withdrawal bytes, and both solo PASS. The advertisement control remains green
under the combined break. Clean build `4e555aeb` and native restored run
`job-aspath-restored-native-packet-d3b5ecfe.log` pass both subtests with zero
skips. All five VM runs stop their owned VM and retain the same kernel identity.
Commit `cd0b42213c` publishes the test and exact native paired record, preserving
the earlier records. These are hand-written breaks with independent judgment;
the observation is full relay dispatch bytes, not a captured network packet.

The next clock paint diagnostic, `job-chaos-capture-paint-trace-runtime-7d49a503.log`,
fails during first navigation after observer registration, before capture or
trace start. No pixel or paint cause follows from that result. Its retained
renderer is `web-config-poster-renderer-2106760395`; bounded navigation and HTTP
observations are prepared for the next discriminating run.

The cache-session search recovered the November fixture results in
`tmp/session/2026-11-03-231620/scratch/original-tooling-ui-live-results.json`.
It did not recover the damaged-binary archives, original post-OSPF lint
population, June inventories or authentic October naming archive. A later
fixture failure is not attribution of the earlier incident.

### Git-only evaluator continuation on 2026-11-06

Evidence availability changed later on November 6. The earlier session's raw
logs, profiles, omission overlays and native captures became unavailable during
an automatic cleanup run. Its log does not identify every removed directory.
The results below remain observations recorded in the conversation, but their
former scratch paths no longer supply the original bytes. The
[recovery record](tooling-one-off-evidence-recovery-2026-11-06.md) identifies the
surviving source snapshots, preserved cleanup log and private archive for new
retained evidence. A recreated session directory does not recover earlier proof.

The earlier design-in-progress inventory statement is superseded. Thomas
approved the Git-only external-effect design and its explicit bounded trust
contract. The evaluator is implemented in the working tree, including retained
caller provenance, public-entry and cycle certificates, and exact field ownership.
It does not inspect or copy host standard-library sources.

MAIN observed and repaired callback ownership loss through a channel receive.
The source-selected inert control passed before the repair, while the received
whole value incorrectly reused its earlier inert field. The unchanged regression
now passes. Four additive type-identity controls also pass, covering defining
files, lexical shadows, ambiguous package names and receiver depth/refusals.
Two lexical controls preserve synthetic-span containment, exact bindings and
fresh scope identity. Two flattening controls preserve nested callback effects,
scalar-field precision, cutoff behavior and output ownership.
Their canonical tests are `TestExternalReceivedStructFieldSolver` and
`TestExternalTypeIdentity*`, `TestExternalLexicalParameterIndex*` and
`TestExternalFlat*` in `internal/le/repo/inventory/`.

The allocation repair also passes `TestExternalJoinMergeCompatibility` and
`TestExternalJoinEmptyAllocationBudget`. The eleven source-selected roots passed
before the terminal change (historical run `d137f4b9`). They cover merge ownership,
unknown order, empty-input allocations and the earlier source controls.

The terminal guards in `externaleffects.go` `externalEffects.refuseUnknown` and
the reached expression, call, binding, entry and literal producers have independent
source review. Expansion stops only after the ambient pool has a permanent
unknown. Local unknowns and provisional failures still receive ordinary analysis;
the existing issue ordering preserves any currently recorded preferred issue.
The three former red refusal roots pass: `TestExternalTerminalUnknownStopsCallbackExpansion`,
`TestExternalTerminalUnknownDiagnosticPrecedesUnvisitedUnsupported` and
`TestExternalTerminalUnknownPreservesRecordedUnsupported` (historical restoration
run `13ef966d`). The following broader run also passes both valid survivor roots
and all eleven prior source controls, sixteen roots in total (`ea039571`). It
includes no signature tests.

MAIN used native job admission for this passing child command. The feature list
was read from `feature-gates.txt`, prefixed with `ze_le integration`; race testing
explicitly set `CGO_ENABLED=1`.

```sh
go test -race -tags "$tooling_test_tags" \
  -run '^(TestExternalTerminalUnknown.*|TestExternalJoin.*|TestExternalFlat.*|TestExternalLexicalParameterIndex.*|TestExternalTypeIdentity.*|TestExternalReceivedStructFieldSolver)$' \
  -count=1 -timeout=3m -v ./internal/le/repo/inventory
```

Separate signature baselines found twenty-two unsafe admissions. The five paired
scenarios in `external_signature_solver_test.go`
`TestExternalSignatureTypeCapabilitiesSolver` have five passing scalar controls
and five incorrectly admitted exposed signatures (`83f1b0d2`). The thirty-two
cases in `external_signature_authority_solver_test.go`
`TestExternalSignatureAuthoritySourceSolver` add seventeen unsafe admissions and
fifteen passing controls (`de0f8bb2`). These source-selected cases retain real sink
witnesses and metadata. The repair separates reflected type authority from
executable callable ownership. MAIN restored both complete roots (`8810cb05`):
all twenty-two formerly unsafe cases refuse, and twenty controls retain their
expected outcomes. Under native job admission, both canonical roots can be
selected together with this child command:

```sh
go test -tags "$tooling_test_tags" \
  -run '^TestExternalSignature(TypeCapabilitiesSolver|AuthoritySourceSolver)$' \
  -count=1 -timeout=3m -v ./internal/le/repo/inventory
```

The six roots in `external_reflection_domain_test.go` `TestExternalReflection*`
passed (`dbbe5fe7`). Generic nil-interface precision also has a discriminating
record: a single-file overlay of the first descriptor implementation gives
`nilAlias` and the direct instantiated nil interface unwanted reflected methods,
while `withOpaque` retains its expected methods (`d820c95d`). The corrected live
`TestExternalReflectionDescriptorBoundaries` passes those cases (`b511bc67`).
Independent source review found the revised implementation clean within that
scope. The earlier sixteen source roots also pass after the signature repair in
`inventory-signature-prior-source-controls-ea039571`, a separate job from the
terminal run above. Their canonical selection command is unchanged.

The `external_signature_return_solver_test.go` baseline found seven
unsafe admissions (`e10a8ff7`). `TestExternalSignatureReturnedValueAuthoritySolver`
lost declared return-type authority for direct and inferred typed nil functions
and pointers, a function alias, an instantiated function returned by a
nongeneric producer, and a named scalar constant. The same root's scalar and
inert-result controls pass. `TestExternalSignatureReturnedNilCallableKeepsOwnership`
also passes both controls, preserving refusal when a nil result is invoked.
Across the two roots, fifteen control leaves had their expected outcomes and
seven unsafe returned-value leaves failed. Their canonical child selection is:

```sh
go test -tags "$tooling_test_tags" \
  -run '^TestExternalSignatureReturned(ValueAuthoritySolver|NilCallableKeepsOwnership)$' \
  -count=1 -timeout=3m -v ./internal/le/repo/inventory
```

The return repair is implemented in `externalreflectionreturns.go`
`externalEffects.returnedReflection` and its normal/assembly siblings in
`externalcalls.go` `externalEffects.call`. It supplies only declared Results
type reflection authority after the original retained-call ownership checks and,
when applicable, assembly certification. Callee parameters, receiver and actual
callable ownership are unchanged. MAIN restored the seven unsafe leaves in the
targeted run (`953a614c`); independent review found the actual change clean within
that scope.

The full affected selection then passed all twenty-six roots with full feature
tags, race instrumentation and a three-minute test bound (`12c3c7f1`). That covers
all four signature roots, with twenty-nine restored unsafe leaves and thirty-five
control leaves at their expected outcomes, all six reflection-domain roots and
the sixteen prior controls. No existing test changed. Its canonical child
selection is:

```sh
go test -race -tags "$tooling_test_tags" \
  -run '^(TestExternalSignature.*|TestExternalReflection.*|TestExternalTerminalUnknown.*|TestExternalJoin.*|TestExternalFlat.*|TestExternalLexicalParameterIndex.*|TestExternalTypeIdentity.*|TestExternalReceivedStructFieldSolver)$' \
  -count=1 -timeout=3m -v ./internal/le/repo/inventory
```

The source-reviewed closure and assembly-sibling tests are now live in
`external_signature_return_siblings_test.go`, and MAIN's formatting check passes
(`77d127b0`). Their old-hook overlay baseline preserved both scalar controls and
exposed both unsafe returned-value cases (`d2887897`). The unchanged live
`TestExternalSignatureReturnedClosureAuthority` and
`TestExternalSignatureReturnedAssemblyAuthority` pass all four cases (`3854cfb3`).
The assembly root uses the supported direct-JMP source certificate and a named
scalar result. It proves source-certificate/result composition without native ABI
execution. These tests were promoted after the first reflection-repaired
actual-root binary had started, so they are outside that earlier run's inputs.

The last observed pre-terminal run of `inventory_test.go`
`TestAnswerAnswersTheInventory` reached its unchanged ten-minute bound. Completed
profiles identified repeated mutation, declaration-owner and lexical type-parameter
scans, then cumulative
allocation in value merging. The indexes, flattening accumulator and allocation
repair are implemented. The last native command, after the allocation repair and
before the terminal guards, ended at its fifteen-minute diagnostic deadline:

```sh
CLAUDE_CODE_SESSION_ID=01a1a907-3278-7971-98dc-dbc41d4a54a5 CGO_ENABLED=0 \
./le --name tooling-resume-01a1a907 job run \
  label inventory-native-after-join-allocation quiet command \
  timeout 15m ./le --name tooling-resume-01a1a907 repo inventory
```

MAIN observed exit 124, an empty log and no report (`6735622a`). The named launcher
compiled the working evaluator, including the allocation repair. The canonical
command is registered by `register.go` `init` and reaches `inventory.go` `Answer`.
The first `inventory_test.go` `TestAnswerAnswersTheInventory` attempt after the
reflection repairs also timed out at its unchanged ten-minute bound under normal
`CGO_ENABLED=0` execution (`4a8b7bef`), without producing an inventory report.
The exact test binary, runtime backup, CPU/memory profiles and original
inventory-package source SHA256 manifest are retained. All originally recorded
source hashes still match, and HEAD remains
`dc3514eaec71d5c8ab9d487e40a3a09e66d8f73b`.

That bound CPU profile points to repeated reflected-method, receiver, definition
and package type-binding lookups. The allocation profile samples 21.67 GiB of
cumulative allocations, including reflected-union merging and method or recursive
summary construction; this figure measures allocations over the run. These
profile attributions led to the next source repair.

The completed package-binding tables in `externaltypebindings.go`
`externalTypeIdentityIndex.indexPackageBindings` preserve scope map keys, exact
object identity, non-type shadows, nil objects and sticky ambiguity. All four
lookup consumers retain their original lexical/import precedence and the pure
fallback for an unindexed package. The collector in `externalreflectiontypes.go`
`externalReflectionWalk.value` gives each query a fresh output and collects into
it through recursive descriptor edges. It preserves sibling traversal, source
order, active-path checks, the 128-edge bound and the original unknown-only
invalid-argument result. Independent review found the actual producer clean
within this scope. No receiver-answer cache or descriptor DAG pruning was added.

Four additive roots in `external_reflection_cost_solver_test.go` cover descriptor
allocation, package binding compatibility, output independence and parser-scope
edge cases. Their old-source baseline preserved all compatibility expectations,
while `TestExternalReflectionOutputUnionAllocationBudget` failed with nine
allocations for the shallow descriptor and thirty-one for the nested descriptor
(`a44cdc9a`). The unchanged allocation test passes with three allocations for each
descriptor (`89bbc47e`). The full affected selection passes all thirty-two roots
with full feature tags and race instrumentation (`7200088d`): the earlier
twenty-six, both returned-value siblings and the four new roots.

The second actual-root attempt, including the package-binding and collector
repairs, still timed out at the unchanged ten-minute bound (`22466500`). The
inventory-package source/config manifest
`inventory-root-after-binding-union-source.sha256` matched after the run. The
exact compiled test binary and CPU/allocation profiles are retained. The CPU
profile attributes 62.50% of samples cumulatively to
`externaleffecttypeidentity.go` `externalTypeWalk.receiver`, and 84.92% to
`externalreflectiontypes.go` `externalReflectionWalk.collectMethods` (`a015ff29`).
The allocation profile samples 6550.01 MB of cumulative allocations (`cf499b42`).
That total measures allocated bytes over this incomplete run. It establishes
neither peak memory use nor an end-to-end performance comparison.

The receiver-query repair is now implemented in `externalreceiverquery.go`
`externalTypeWalk.receiver` and independently source-reviewed. One private table
per effects reader stores only completed declaration/generic/refusal tuples for
exact selected receiver sources and incoming depths zero through 127. Synthetic,
unindexed and exhausted queries retain the original resolver. The raw algorithm
and both method censuses remain unchanged. No capability, ambient or active-path
answer enters this table.

The old-source `external_receiver_query_test.go` baseline failed
`TestExternalReceiverQueryAllocationBudget` with five allocations for the repeated
query against zero for its tuple control (`10376f53`). Both
`TestExternalReceiverDepthOutcomeCompatibility` and
`TestExternalReceiverSourceIdentityCompatibility` passed. The producer was frozen,
formatted (`c32ba899`) and independently source-reviewed clean. The unchanged
allocation test now passes with zero allocations for both the repeated query and
tuple control (`e0452074`). All thirty-five affected source roots pass with full
feature tags and race instrumentation (`38737907`).

The additive `external_receiver_fallback_test.go`
`TestExternalReceiverRawFallbackCompatibility` passes all four controls
(`7371e197`). Removing only receiver-source eligibility wrongly reuses stale
declarations for synthetic and unindexed sources (`14071fe2`). The unchanged live
selection passes this root and the three receiver-query roots, with every block
in `externalreceiverquery.go` executed (`bdfece96`).

The third actual-root attempt after reflection repair still timed out at the
unchanged ten-minute bound (`e49d23b5`), without an inventory report. MAIN checked
all 147 source/config manifest entries after the run and confirmed the same HEAD.
The matching saved-binary CPU profile still attributes 84.80% of samples
cumulatively to `externalReflectionWalk.collectMethods` and 63.07% to
`externalTypeWalk.receiver` (`37c9106c`). Map access accounts for 57.90%
cumulatively. These overlapping attributions describe the incomplete run and
do not establish an end-to-end performance comparison.

The next method-census repair is under source-only design. No new producer
implementation is released, and the receiver-query increment remains frozen.
The passing source controls do not establish a complete inventory report. Native
inventory and canonical site publication remain unproved.

Native GoBGP validation also exposed automatic Docker cleanup that could remove
resources from a different run. The repair is implemented and independently
source-reviewed in `interop-ownership-actual-source-review.md`. Startup now uses
dry inspection, name reclamation requires the exact creating process identity,
and signal cleanup requires an inherited launch identity plus the ordinary owner
checks. Each child retains its separate process run identity. The independent
test judge approved the actual existing-test changes. MAIN restored all five
previously red ownership roots with full feature tags and race instrumentation
(`f80a5b11`):

- `automatic_ownership_test.go` `TestSuiteRunPreservesOtherRunsResources`
  preserves foreign containers, networks and tags across all three dead-owner
  states, while the owned scenario still runs and cleans its own resources.
- `automatic_ownership_test.go` `TestPreCleanPreservesDeadOtherRunsNames`
  preserves both foreign container and network names.
- `signal_ownership_test.go` `TestSignalSweepPreservesOtherRunsResources`
  preserves a different launch's resources.
- `signal_owned_launch_test.go` `TestSignalSweepPreservesResourcesWithoutLaunch`
  preserves resources with no launch attribution.
- `signal_owned_launch_test.go` `TestDockerChildInheritsOwnedRunIdentity`
  proves inherited launch attribution through an actual hermetic child process.

The broader affected run passed forty-five roots but failed
`suite_sweep_error_test.go` `TestSuiteRunOrphanSweepFailureNamesWhatWhyAndFix`
because the startup diagnostic omitted the registered inspection retry command
(`28e428b0`). The producer now names `./le test integration clean dry` after the
daemon refusal and before the suite retry. The unchanged diagnostic root passes
(`b8fe758c`), and independent source review found the narrow correction clean.
The selected count-coverage run also passes (`901539bf`). The reject-before-launch
error path now has `child_environment_refusal_test.go`
`TestDockerChildEnvironmentRefusalPreventsLaunch`. Its ordinary runner control
creates the expected marker, while refused attribution prevents the child from
starting and reports the actual cause (`10376f53`). A single-file omission of
that guard keeps the positive control but wrongly starts the refused child and
returns success (`4ccf0cb9`). The unchanged live test passes, and count coverage
records the error branch once (`029f4e53`).

The owned native Docker root `orphans_docker_test.go`
`TestKilledLabRunIsCleanedByNextStart` also passes (`53fd048f`). Its first sweep
removes the killed child's container, network and retained image tag while
preserving the live sibling's three resources. After the second child is killed,
the second sweep removes its three resources. Both sweeps report no failed or
unknown removals.

The following native GoBGP run reached its initial barrier, then failed during
the first actual SIGHUP `accept` phase. Both FRR receivers lacked
`10.240.1.0/24`, and GoBGP's sent bookkeeping retained six prefixes against seven
expected. This is `job-gobgp-native-export-reload-owned-fe673b84.log`, distinct
from the earlier canceled setup-only run with the same hash suffix. The retained
proof and wire capture belong to `bgp-export-reload-gobgp-520019689`.

The deciding upstream source, GoBGP v4.11.0 `pkg/config/config.go` `UpdateConfig`, <!-- doc-links: ignore (a path in GoBGP's repository, not this one) -->
requests an IN-only soft reset after policy changes. Its SIGHUP handler in
`cmd/gobgpd/main.go` calls that producer. The reviewed two-hunk repair is now a <!-- doc-links: ignore (a path in GoBGP's repository, not this one) -->
build-time patch under `test/interop/`. One hunk requests BOTH directions after
policy changes. The other sends a withdrawal for a previously advertised
secondary destination when import removes it and current export policy rejects
its old candidates. The Dockerfile builds the pinned release from the patched
source and retains the applied patch for runtime identification.

The first zero-fuzz patch dry-run failed because the server hunk had incomplete
context (`gobgp-upstream-patch-dry-run-def7d886`). After a context-only correction,
both hunks apply with zero fuzz
(`gobgp-upstream-patch-dry-run-corrected-def7d886`). Independent source review
found the corrected build and provenance increments clean.

Two new roots in `check_gobgp_reload_patch_test.go` bind the runtime patch bytes
and digest to the checkout source and require unknown provenance to stop before
configuration observations. Their initial baseline failed the positive artifact
checks and incorrectly admitted all eleven unknown-provenance cases
(`gobgp-patch-provenance-baseline-ade2ffd5`). After the first repair, stronger
configuration-read accounting exposed all eleven negative cases reading the
configuration hash too early, while the positive passed
(`gobgp-patch-order-baseline-ade2ffd5`). Moving the unchanged hash query after
`gobgpReloadProof.identifyPatch` restores both roots and all eleven negatives
(`gobgp-patch-order-restoration-ade2ffd5`).

All fourteen affected provenance and reload-control roots pass (`278c52b1`).
Count coverage executes every block in `check_gobgp_reload_patch.go`
(`21c4953e`). The patched native run has now failed its final wire check:
`job-gobgp-native-export-reload-patched-fe673b84.log` reports
`DelayOpen capture timestamps missing or reversed`. Its exact retained artifact
is `bgp-export-reload-gobgp-368321296`. The retained queries cover the initial
state and all nine reload phases, but the failed wire check prevents an overall
native pass.

The safe `gobgp-patched-capture-digest.json` records 376 complete packets, zero
capture drops and the observed applied patch digest. Four adjacent record
timestamps reverse by one or two microseconds, each across different TCP
connections. Every connection's own record order remains monotone. The deciding
guard in `check_delayopen_wire.go` `delayOpenHistory` currently requires global
record-time order before it groups connections. A correction to enforce the
clock per connection, while preserving all other packet guards and explicitly
refusing encoded-zero times, is under source-only design. No implementation has
been released. The unpatched accept failure remains the semantic baseline,
neither complete native successor is proved, and the original four-peer captures
remain missing.

The earlier signed-fixture attempt stopped during its initial commit because the
owner's GPG unlock expired, before semantic assertions. Thomas has now unlocked
signing. MAIN's real committed `TestCommittedExternalReceivedStructFieldRemainsUnknown`
passes for both plugin and YANG registrations
(`inventory-unlocked-received-field-proof-3c78ea9b`). The three signed public-entry
roots also pass (`5ed52cf2`): all eight capability cases, both certain-initializer
cases and the both-sink-witness controls.

The current static-export omission exposes unsafe report publication in both
plugin and YANG wrapper cases (`e1b29b12`). The separate possible-initializer
omission exposes the same defect in both blank-initializer cases (`3968a2fb`).
Both runs retain the inert controls and emit the intended mutation markers.
These single-file overlays preserve terminal guards, cycle certificates and
origin propagation, and leave the live producer unchanged. The signed
public-entry restoration is in progress with no verdict yet.

The full signed-fixture regression, remaining discriminators, measured coverage,
documentation checks and isolated publication remain owed. Tests, formatting and
profiling ran only in MAIN through serialized native admission. The broader spec
stays open.

### Phase 12 P-14 and P-17 tmpfs source census on 2026-11-08

Source-only census by a subagent of MAIN session
`4d1dfc24-d1d9-4943-9205-0cedaf520caf`. No test, build, lint or formatter ran
for these rows; each names the command MAIN owes. A row records what source
holds today, not a passing run.

**P-14 L2TP `unused` population.** The original finding is the
`bulk-rename-corruption` 2026-08-10 row: `golangci-lint` red on
`writeAVPUint8` and `readAVPUint8` after commit `3c9644e15` unexported them.
That row named every package the rename touched as the wider risk, so the L2TP
population is every identifier `3c9644e15` unexported under
`internal/component/l2tp/` (`git show 3c9644e15 -- internal/component/l2tp/`,
lowercase words on `+` lines that no `-` line carries, which holds every
renamed identifier and some comment words): 91 names. Each
was counted against current non-test source under `internal/component/l2tp/`.

| Member | Current source | Resolution |
|--------|----------------|------------|
| `writeAVPUint8`, `readAVPUint8` (`avp.go`) | Absent; `avp.go` keeps the comment "No writeAVPUint8 exists" | Removed under the 2026-08-12 `unwired-feature` row: RFC 2661 defines no 1-octet Attribute Value. The only two `unused` members of the population |
| `unregisterShaperHandler` (`subscriber/handler_registry.go`) | Defined, called only by `handler_registry_test.go` | Not an `unused` finding: `.golangci.yml` sets no `tests:`, so golangci-lint loads test files and sees the caller. Test-only helper, left as it is |
| `getPoolStatsProvider`, `registerPoolStatsProvider`, `unregisterPrefixHandler`, `unregisterPrefixReleaser`, `lookupByMAC`, `iPCPOptions`, `lCPNegPolicy` | No occurrence anywhere in `internal/` or `cmd/` | Removed or renamed after `3c9644e15`; nothing left to be unused |
| The other 81 names | Two or more whole-word occurrences in non-test source under `internal/component/l2tp/` | Live, or a comment word; no `unused` shape. A name used only inside its own body would also count twice, so the lint run below stays the proof |

No member is still present and unused, so no source change was owed. The
proof that the package is green is `./le go lint run scope "./internal/component/l2tp/..."`,
which MAIN owes. The `bulk-rename-corruption` row's other packages are outside
this L2TP population and are not certified here.

**P-14 schema registration census.** The `_ = l.LoadRegistered()` and
`_ = l.Resolve()` discards the `silent-fall-through` 2026-09-04 row named are
gone: `resolveDefault` (`internal/component/config/yang/loader.go`) joins both <!-- doc-links: ignore (da0a15d16b removed the file this census read) -->
errors, and `TestDefaultLoaderReportsEveryRegisteredFailure` proves an import
nobody registers is an error. Two schema-resolving test binaries still
discarded that error: `buildTestWireToPath` in
`internal/component/plugin/server/all_import_test.go` and
`internalBuildTestWireToPath` in `benchmark_support_test.go`. With a nil
loader `TestYANGPathsAreUnique` passed with nothing checked. Both now fail on
the error. `TestEverySchemaResolvingCallerChecksTheResolveError` derives the
schema-answering functions from the producers' source and refuses any
discarded resolve error in the tree; `TestThisBinaryLinksEveryModuleItsSchemaImports`
resolves the config/cli binary's own registrations. The generated `register.go`
of each `yang/` package blank-imports the packages registering its modules'
imports, so dropping the `bgp/config` blank import from config/cli does not
unlink `ze-bgp-conf` today (`plugin/all` links `bgp/yang` directly and through
`rib/yang`); that test's recorded break is a renamed module statement instead.

**P-17 tmpfs.** `TestParsingSuiteHonorsTmpfsMode` derived executability from
the `.sh` extension and checked no bytes; `TestOrchestratedSuiteHonorsTmpfsMode`
checked the rebuild, not runTest's execution, and no bytes.
`TestTmpfsContentAndModeReachBothRoutes` (`internal/test/runner/one_off_proof_test.go`)
adds the missing carrier: an extensionless `mode=755` shim and a control with no
`mode=`, exact bytes and execute bits through `setupWorkDir` and through
`runTest`, which executes the shim. `docs/architecture/testing/ci-format.md`,
"Mode Defaults", said every file defaults to `0644`; it now states the
extension-derived default the code applies.

The CodeQL Go-extraction sentinel of P-17 is not attempted here: it is proven
only by a GitHub `CodeQL` workflow run on a pushed commit whose Go extraction
log shows an authored sentinel extracted and a `third_party/gokrazy/modcache` sentinel
absent.

## P-12 (a): interop checkers (2026-11-09)

Each scenario runs as `INTEROP_SCENARIO=<dir> ZE_INTEROP_SUFFIX=p12a ./le
test integration interop` on the `ze` Colima profile. The Ze DUT image is
rebuilt from the working tree: its image reference changes under a break.
Every red below fails the checker's feature assertion, not a startup.

| Checker / scenario | Break | Red | Restored green |
| --- | --- | --- | --- |
| `checkSelfNextHopWithheld` / `bgp-self-nexthop-withheld-frr` | `egressNextHopIsPeerOwn` (`reactor/forward_next_hop.go`) always false | "assertion 5: FRR decoded an UPDATE carrying 10.11.0.0/24, whose NEXT_HOP 172.30.0.3 is FRR's own address" | pass (10s); clean green before the break: pass (24s) |
| `checkMEDAcrossAS` / `bgp-med-across-as-gobgp` | `applyFactsMED` (`reactor/forward_med.go`): the final received-MED suppression replaced by `_ = mods` | "assertion 12: GoBGP route 10.60.0.0/24 still carries Med 100" | pass (34s). The second break (stripping Ze's own MED 42) is still owed |

| `checkNoExportBoundary` / `bgp-wellknown-noexport-frr` | `wellKnownAllowsEgress` (`reactor/forward_wellknown.go`) admits every route (`true \|\| w.AllowsEgressTo(isIBGP)`) | "assertion 7: FRR learned 10.10.0.0/24, which ze must withhold from this peer" | pass (17s). Replaces the panic-body record in `rfc1997/RFC1997-Well-1.json` as the attributed break; the "suppress internal delivery" break is still owed |
| `checkISISDynamicHostname` / `isis-p2p-frr` | `fixedTLVs` (`isis/lsdb/origination.go`) omits the hostname TLV (`name == "-"`) | "assertion 2: wait for ze dynamic hostname in the FRR IS-IS database timed out", the checker's own hostname wait | pass (28s) |

| `checkMEDRemovalConfiguration` / `bgp-med-remove-configured-gobgp` | `removeMED` (`policychain/external_attributes.go`): `sets.RemoveMED()` replaced by `_ = sets` | "assertion 6: GoBGP route 10.61.0.0/24 still carries Med 100" | pass (18s). The "strip the unmatched control" break is still owed |
| `checkRFC2545NextHops` / `bgp-rfc2545-linklocal-nexthop-frr` | `linkLocalNextHop` (`reactor/link_scope.go`) never appends a link-local (`true \|\| ...` on its first guard) | "assertion 4: on-link route: FRR decoded 1 next-hop addresses, want 2" | pass (10s) |
| `checkRFC7999Blackhole` / `bgp-rfc7999-blackhole-frr` | `blackholeRouteType` (`rib/rib_blackhole.go`) skips the authorisation cover (`false && !coveredByAuthorized(...)`) | "assertion 5: the kernel holds a discard route for the uncovered 198.51.100.1, want it forwarded through a gateway" | pass (12s). The agreement/community break is still owed |
| `checkAddPathReadvertiseCollision` / `bgp-addpath-readvertise-collision-frr` | `generate` (`reactor/forward_path_id.go`) mints the constant 1 for every new path | "assertion 10: replayed Path Identifiers differ from live identifiers: live=map[65003:0 65004:1] replayed=map[65003:2 65004:1]" | pass (14s). Replaces the record on `bindSourcePath` as the attributed break of the minting producer |

Not attributed:

- `checkRFC7606TypedNLRIDiscard` / `bgp-rfc7606-typed-nlri-discard`: keeping
  unassigned EVPN types in `RecognizeNLRI` (`nlri/evpn/rfc7606.go`) fails at
  "assertion 2: the speaker reports established "", want "yes"", before the
  discard assertion; restored green passes (1m25s). The break may tear the
  session down, but a red at establishment does not prove the checker's own
  assertion. A break that keeps the session up, or discarding type-2 (the
  second break the plan names), is still owed. The checker does not read the
  NLRI registry, so the shared-registry risk does not apply. The second break
  (discarding EVPN type 2) also fails at assertion 2, and so does the restored
  green run after it, where the earlier restored green had passed (1m25s): the
  scenario's session establishment is itself unreliable, so no red here is
  attributable until that is fixed.
- `checkRelayWithdrawalShape` / `bgp-relay-withdraw-shape-frr`, positive
  half proved: `recordPrepend` (`wireu/aspath_slot.go`) returning before any
  prepend fails "assertion 2: wait for FRR route 10.10.0.0/24 timed out",
  which is FRR's enforce-first-as rejecting the advertisement whose prepend
  was lost, as the checker's comment states; restored green passes (1m10s).
  This replaces the panic-body positive record in
  `rfc4271/RFC4271-5.1.2-3.json`. Negative half proved with the paired break:
  `Record` routes a withdrawal through the prepend path (`false &&` on its
  withdraw-only case) and `planAttr` (`reactor/forward_build.go`) stops
  refusing an attribute on an UPDATE that advertises nothing (`false &&` on
  its `src == nil && !gate.advertises()` guard). The withdrawal then fails
  "assertion 4: wait for FRR route 10.10.0.0/24" to be absent within 90s:
  FRR keeps the route, so it did not accept the withdrawal; restored green
  passes (1m2s). Checker fully proved.
- `checkRouteServerASPath` / `bgp-route-server-frr`: forcing the local-AS
  prepend toward route-server clients in the route-server forward rail
  (`true || !facts.rsClient` in `reactor/forward_rs.go`) still passes (18s),
  so that rail is not the one the scenario reaches, or the checker does not
  observe it. Two more breaks also stay green: the same `true ||` on the
  general forward rail (`reactor/reactor_api_forward.go`) and dropping the
  route-server exemption from `prependApplies`
  (`reactor/reactor_api_batch.go`). The checker's predicate
  (`requireBIRDASPath`, `check_rfc_predicate.go`) compares BIRD's decoded
  path to exactly "65002", so the gap is the producer: the scenario runs the
  `bgp-rs` plugin, and the site that decides its prepend is still untraced.
  Traced: each forced prepend was overwritten by the next statement, `if
  facts.rsClient && communityPolicy != nil { intent.Prepend =
  communityPolicy.RSPrepend(...) }`, the RFC 8195 community request, which is
  empty here. A paired break on the general forward rail
  (`reactor_api_forward.go`: `true || !facts.rsClient` and `false &&` on that
  overwrite) fails "assertion 4: BIRD decoded AS_PATH "65001 65002" for
  10.99.0.0/24, want "65002""; restored green passes (13s). The same pair on
  the route-server rail (`forward_rs.go`) stays green, so the scenario runs
  the general rail. Checker proved.
- `checkRFC7606MixedUpdate` / `bgp-rfc7606-relay-shape-frr`: `SplitWireUpdate`
  (`wireu/split.go`) splits every mixed UPDATE whatever its size. Removing
  the mixed-fields test from its early return, so a mixed UPDATE is
  forwarded whole, still passes (16s): FRR applies the withdrawal and
  installs the announcement from the one message, so a checker that reads
  FRR's table cannot see the RFC 7606 Section 5.1 shape. The checker needs an
  observation of the relayed messages themselves (one field per UPDATE)
  before this break can go red; that is a checker change, judged first.
- Earlier note, now superseded for this checker: `checkRFC7606MixedUpdate` (`buildCombinedUpdates` in
  `wireu/split.go` handles only oversized updates, so the producer the
  scenario reaches is not yet traced), `checkRouteServerASPath` (the
  prepend site the scenario reaches is not yet traced).

Red at HEAD, owed an investigation before any break means anything:

- `checkNSSADefault` / `ospf-stub-nssa-frr`: three runs without a break fail
  at "assertion 2: wait for NSSA default route from the border router timed
  out" (2m7s, 2m4s, and the restored run of the walk). Either Ze's border
  router does not originate the Type-7 default (`wantsType7Default`,
  `internal/plugins/ospf/nssa.go`) or the scenario is wrong. Traced from the
  failed run's last output: FRR does hold `0.0.0.0/0` from OSPF (metric 11),
  so Ze's border router originates it, but the entry is neither selected nor
  installed, because the FRR container's own Docker default route wins on
  administrative distance. `checkNSSADefault` (`interoplab/bgp/check_rfc.go`,
  assertion 2) requires the OSPF default selected and installed via the
  border router, so it can never pass while the container keeps its Docker
  default. The repair is environmental: remove the FRR container's default
  route before the wait, which keeps the assertion intact. Accepting an
  unselected OSPF default instead would weaken the checker and needs the
  judge.
  Repair attempted in `b31f79495e` (judged, RFC-approved): the checker
  deletes FRR's kernel default before the wait. The lab run on that build
  still fails at assertion 2, with the OSPF default via 172.30.0.2 still
  unselected and no deletion error, so the Docker default is not the only
  cause, or not the cause. The run's dump does not include FRR's full
  `show ip route 0.0.0.0/0 json`, and the lab keeps no containers after a
  run, so the next step is a checker diagnostic that records that output on
  failure (an RFC-tagged unit, so it needs the judge first).
  Diagnostic added in `9281c5f8a0` (judged). With it, on the same Docker
  default removal, the scenario passes (2m11s), so the first run after
  `b31f79495e` was a slow failure, not proof the removal is insufficient.
  Attributed red: `wantsType7Default` (`ospf/nssa.go`) with its border-router
  branch disabled (`isABR && false`) fails assertion 2 with FRR holding no
  default route at all ("FRR default routes: {}"), where the HEAD failure
  had held the OSPF default unselected; restored green passes (2m7s).
  Each pass runs close to the wait's 60s bound plus setup, so the scenario
  may be slow rather than reliably green; two of three runs on the fixed
  checker passed.

Blocked by lab readiness, not product evidence:

- `checkLocalPrefStrip` / `bgp-local-pref-strip-gobgp`: of four green runs
  without a break, three failed at "assertion 9: wait for gobgp output timed
  out before the peer became ready" (2m27s, 2m26s, 2m26s) and one passed
  (1m6s); both runs under the break failed at the same step. A red there is
  not attributable until that readiness wait is reliable.
- `checkNoFamilyEndOfRIB` / `no-family-peer-eor-frr`: three green runs failed
  at "assertion 4: docker exec ze-iop-frr-p12a cat /var/run/frr/bgpd.pid did
  not finish within 30s (exit 124)", before any End-of-RIB assertion.
  Lead, not yet observed: assertion 4's probe runs every second and reads
  the FRR identity twice (`readNoFamilyEORIdentity`,
  `check_no_family_eor.go`, five `docker exec` calls each) plus the log,
  about eleven execs a second into one container; a stall of the Colima
  Docker daemon under that rate would hang one exec past its 30s bound. A
  probe that spaces or batches those reads is a checker change and needs the
  judge first.
  Refuted: `f31954c25d` (judged) moved the poll to 3s, and the next run hung
  on the same first `cat /var/run/frr/bgpd.pid`, so the exec rate is not the
  cause. FRR's own log also shows "Can't open log file /tmp/frr.log" from
  the daemons applying the integrated `log file` line, while the scenario's
  `daemons` file has bgpd open that same file itself; the warnings may come
  only from the other daemons, so bgpd's log, the one assertion 4 reads, is
  not shown to be missing. Corrected from an earlier note that called it a
  defect. The exec hang is the blocker, and finding it needs the FRR
  container observed while the scenario runs, which the lab does not keep.

## P-12 (b): RTR fixtures (2026-11-09)

Run with `./le test bgp plugin -p 1 -t 60s <names>` on macOS.

| Fixture | Result |
| --- | --- |
| `rpki-revalidate-late-sync` | Green. Feature red: `route.ValidationState = d.ValState` in `applyToInstalled` (`adj_rib_in/rib_validation.go`) replaced by `_ = d.ValState`, and the observer fails as "after cache synchronization: route 10.0.1.0/24 never reached validation state 3, ineligible=true". Restored green |
| `bgp-rr-rpki-pending-withdraw-relay`, `bgp-rs-rpki-pending-withdraw-relay` | Green once the owner added the 127.0.0.2 loopback alias. Feature red: `allow` (`reactor/session_ownership.go`) answers true instead of false for a withdrawal of a key the recipient holds no record of, and the observers fail as "the destination was sent 4 UPDATEs for paths RPKI still held, want none" (RR) and "... 5 UPDATEs ..." (RS). Restored green |
| `bgp-rr-rpki-revalidate-relay` | Feature red: the `RelayReplayPath` delivery in `replayValidation` (`plugins/rr/validation.go`) removed, and the observer fails as "the destination never received the revalidated path 10.0.0.0/24: 0 UPDATEs sent before the release, 0 after". Restored green |
| `bgp-rs-rpki-revalidate-relay` | The same break in `replayValidation` (`plugins/rs/server_validation.go`), the same observer failure. Restored green |

The shared harness cut (`repositoryAnchoredBinary` answering true for
`le mock`) is not observable with an uncommitted edit: `./le` runs a binary
built from the committed HEAD (`bin/builds/<time>-<sha>`), so the runner never
sees the change, and the late-sync fixture passed under it. Its red needs a
runner built from the working tree, or the cut committed on a branch.

## P-12 (c): IPsec lab log key (2026-11-09)

The repair is `163a5d1b88`: the IPsec lab sets `ZE_LOG=debug` for the Ze
peer (`zeEnvironment`, `internal/le/interoplab/ipsec/ipsec.go`); the former
`ZE_LOG_LEVEL` resolved to a logger subsystem named "level". The carrier is
`TestPreparedIPsecPeerEnablesDebugLogging`
(`internal/le/interoplab/ipsec/environment_consumer_test.go`), which hands the
prepared container environment to the real logger consumer. The spec names
`TestLogKeyReachesPeerCheck`, which does not exist; this test is its carrier.

| Step | Result |
| --- | --- |
| Green | passes (`go test -tags ze_le`) |
| Attributed red | `ZE_LOG` set back to `ZE_LOG_LEVEL`: fails as "prepared Ze peer environment does not enable IKE debug logging: [{ZE_LOG_LEVEL debug}]" |
| Restored green | bytes restored by the red-walk tool |

Still owed for P-12 (c): the checker half, a scenario whose `waitLog` needle
on the Ze peer is logged at debug level with no `ze-env` override, run in the
interop lab. Searched: every Ze-peer needle in
`internal/le/interoplab/ipsec/checkers.go` whose producer was read is logged
at Info or Warn ("ike: retrying IKE_SA_INIT", "ike: remote sent
NO_PROPOSAL_CHOSEN", "ike: EAP authentication failed", "child-sa: created
via CREATE_CHILD_SA", "child-sa: creation refused, keeping the IKE SA"); the
narrowing and EAP-TLS refusals are error text whose logging level was not
traced. No checker found depends on `ZE_LOG=debug`, so the half needs either
a debug-only needle to wait on or a ruling that the unit carrier is the proof.
Owner decision (2026-11-09): the unit carrier is the proof of P-12 (c), and
the lab check moves to its own spec,
`plan/post-release/engineering/spec-ipsec-lab-debug-log-check.md`. P-12 (c)
is closed on `TestPreparedIPsecPeerEnablesDebugLogging` with its recorded red.

## P-12 (d): build-only bench staging (2026-11-09)

The repair is `8664a8ee44`: `Bench.Run` (`internal/le/perf/bench.go`) stages
Ze for a build-only run as well as a measured one, and probes the kernel only
for a measured run. Carrier: `internal/le/perf/bench_build_staging_test.go`.

| Step | Result |
| --- | --- |
| Green | `TestBuildOnlyStagesCurrentZeBeforeImageBuild` and `TestBuildOnlyStagingFailureStopsImageBuild` pass (`./le job run`, `go test -tags ze_le`) |
| Attributed red | Staging condition `(steps.Build \|\| steps.Test) && runsZe(duts)` set back to `steps.Test && runsZe(duts)`: the first test fails as "image build consumed "obsolete-input", want the current staged input", the second as "image build ran after input staging failed" and "failed input staging was reported as a successful build" |
| Restored green | Bytes restored by the red-walk tool; both pass again |

`TestBuildAndMeasuredRunsShareOneValidatedStage` asserts the shared stage: a
build-only and a measured run each make one Stage call over the checkout root,
the image consumer reads that stage, and only the measured run's kernel probe
runs, on the staged file. Attributed reds: probing `b.Root` instead of
`b.stagedZe()` fails the measured case ("kernel probe read ..., want the
staged ..."); staging only for a measured run fails the build-only case, whose
image consumer then finds no staged file ("image consumer read "" (open
...)"), which also covers a missing staged file reaching the consumer. Both
restored green.

## P-28: handshake-classified generated UPDATEs (2026-11-09)

The repair is `6e3d409685`: ze-peer's generated send-bulk and inject UPDATEs
carry LOCAL_PREF 100 only when the OPEN exchange that session completed is
internal, and every entry point (ordinary bulk, connmap bulk, passive inject,
active inject) hands the builder the kind its own OPENs produced. The raw
`action=send` arm is unchanged.

Carriers, in `internal/test/peer`, over real TCP OPEN and KEEPALIVE
exchanges with frames captured from the wire:
`TestGeneratedBulkAttributesFollowOPEN` (16 cells: IPv4 and IPv6, iBGP and
eBGP, active ordinary, passive ordinary, passive connmap by router-id and by
remote IP; a raw `action=send` UPDATE carrying LOCAL_PREF 201 must arrive
byte-exact on every cell) and `TestGeneratedInjectAttributesFollowOPEN` (8
cells: both families, both kinds, active and passive inject). Active connmap
is not reachable: `run` (`peer.go`) takes the `Dial` branch before `ConnMap`.

Green at HEAD (`./le job run label unit-pkg command go test -race -count=1
-tags <feature tags> ./internal/test/peer/ -run ...`): both carriers and the
encoder tests pass. Each break below was applied by the red-walk tool, which
then restored the file, verified its bytes and ran the carriers green again.

| Break | Red (failing cell, assertion) |
| --- | --- |
| Ordinary bulk handoff `runMessageLoop(..., 0)` | `ipv4/ebgp/active-ordinary`: "actual OPEN-classified internal=false: LOCAL_PREF count=1 want=0" |
| Connmap handoff `senderAS: 0 * p.ebgpSenderAS(zeOpen, c)` | `ipv4/ebgp/passive-connmap-router-id-accepted` and `-remote-ip-accepted`: the same LOCAL_PREF count. A first form (`senderAS: 0`) failed to compile and is not counted |
| Builder handoff `buildUpdates(spec, 0)` | every eBGP bulk cell, the same assertion |
| Passive inject `doInject(ctx, conn, 0)` | `ipv4/ebgp/passive-inject-accepted` |
| Active inject comparison forced to internal (`true \|\|`) | `ipv4/ebgp/active-inject` |
| IPv4 kind forced internal | IPv4 eBGP cells: "LOCAL_PREF count=1 want=0" |
| IPv4 kind forced external | IPv4 iBGP cells: "internal=true: LOCAL_PREF count=0 want=1" |
| IPv6 kind forced internal | IPv6 eBGP cells, MP_REACH form |
| IPv6 kind forced external | IPv6 iBGP cells, MP_REACH form |

Raw-hex control: no break above touches the raw arm, and every cell's raw
LOCAL_PREF 201 frame stayed byte-exact in the red runs that reached it.

Functional users: of the two `.ci` tests that use send-bulk,
`show-rib-under-load` passes. `modify-oversize-suppress` is red, and not
from this change: both its sessions are eBGP (OPENs carry AS 65001 and
65002 against Ze's 65000), its bulk UPDATE is the same single 65535-octet
message, and its missing `reason=overflow` line is the open forward-rail
defect `injected-route-never-announced` 2026-10-30, owned by
`spec-bgp-one-off-defects` (closed) and dated a week before
`6e3d409685`.

Found, not caused: on eBGP the generated AS_PATH still starts with the
spec's ASN rather than ze-peer's OPEN AS; the tests set the two equal, so a
mismatch is never exercised.

## P-8: hook intent, snapshot boundary and rendered-rule needle (2026-11-09)

The earlier P-8 record was wrong: its carrier
`TestHistoricalHookIntentHasCurrentConsumer` did not exist and three rows
were open. Each is now repaired, and each break below was applied by the
red-walk tool, which restored the file, verified its bytes and ran the
carrier green again (`./le job run label unit-pkg command go test -count=1
-run <carrier> <package>`).

| Defect | Repair | Carrier | Break | Red |
| --- | --- | --- | --- | --- |
| Session summary cut a handoff quoting `## Session:` (2026-08-10) | `snapshotBoundary` (`internal/le/session/summary.go`) opens a snapshot only at a block start or after another snapshot | `TestEndSummaryKeepsAHandoffThatQuotesTheSnapshotHeading` | the boundary answers `true` for any heading (the old predicate) | "the handoff quoting the heading was cut or moved" |
| Commit deferral category (2026-09-03) | retired: a hook judges a command, path or file, never wording; `postDeferral` stays advisory (exit 1, never 2) | `TestHistoricalHookIntentHasCurrentConsumer/commit-deferral-retired-advisory-only` | `postDeferral` phrase match disabled | "deferral advisory over ... = 0, want 1" |
| Test-first category (2026-09-03) | its consumer is the commit gate's test-coverage refusal, probed through `lecommit.CoverageProblems` | `.../test-first-commit-coverage` | `testCoverageProblemsSelected` answers nothing | "a commit of Go with no test was not refused naming its file" |
| Delegation reminder (2026-09-03) | live: the Stop hook warns when no subagent was spawned | `.../delegation-reminder-stop-warning` (fixture claim now `ready`, so delegation is the only stop reason) | the "Delegation: no subagent spawned" reason dropped | "no-subagent: stop = 0, want 1" |
| Subagent context (2026-09-03) | live: the context names the parent's claimed spec | `.../subagent-context-names-claimed-spec` | the claimed-spec block skipped | "context names the claimed spec = false, want true" |
| Source edit under an inactive spec (kept when the test-first probe moved) | unchanged producer `writeSpecStatus` | `TestSourceEditRefusedWhileClaimedSpecIsNotActive` | the inactive-status refusal disabled; separately, `verification` dropped from the active set | "source edit under a design spec = 0, want 2"; "source edit under a verification spec = 2, want 0" |
| Rendered-rule needle (2026-10-26) | `writeRenderedRule` names `./le ai rules update render`, the registered target; the needle matches it | `TestRenderedRuleNeedleMatchesProducer` | the producer's old wording restored | "expects ./le ai rules update render, which the producer does not print" |

The four test changes (needle, test-first binding, claimed fixture status,
grounding test) were judged by an independent `ze-test-judge`; the first
test-first rebinding was refused for dropping the only test of the
inactive-status refusal, and approved once that test existed. The fixture
digests were re-sealed after the judgement. Package runs: `session`,
`hookruntime` and `ai/hooks` pass whole. <!-- doc-links: ignore (a removed package, cited historically) -->

## P-8: fenced recovery blocks and both rule generators (2026-11-11)

Ported from Mac `9bd860189a`, committed on SERVER as `b823463535`. The 2026-11-09 record above
already holds the historical-consumer carriers and the block-start boundary,
so this adds only what that record lacked.

| Defect | Repair | Carrier | Break | Red |
| --- | --- | --- | --- | --- |
| A handoff quoting `---` or `## Session:` inside a Markdown code fence was split, or its quoted heading took a retention slot | `preserveState` (`internal/le/session/summary.go`) keeps every line of a fence inside its block; `fenceMarker` and `closesFence` follow CommonMark (at most three spaces of indent, three or more backticks or tildes, no backtick in a backtick info string, a close at least as long) | `TestStopSummaryPreservesQuotedSnapshotHeading/fenced-*` (`internal/le/hookruntime`) | fence branches removed from `preserveState` | red on SERVER (2026-11-11), "SERVER unit red walks of the ported carriers" |
| A closing-looking marker indented four or more spaces closed the fence | three-space limit in `fenceMarker` | `TestStopSummaryPreservesIndentedFenceContents`, paired with `TestStopSummaryClosesFencesIndentedAtMostThreeSpaces` | indent limit removed | red on SERVER (2026-11-11), same section |
| An inline span such as ```` ```x``` ```` opened a false fence and swallowed the snapshots after it | a backtick in a backtick info string is no fence | `TestStopSummaryKeepsInlineBackticksOutsideFenceState` | backtick test removed | red on SERVER (2026-11-11), same section |
| A `# Session State` line below the first was read as the title and cut the block holding it | only line one is the title | `TestStopSummaryPreservesQuotedSnapshotHeading/fenced-title` | title matched on any line | red on SERVER (2026-11-11), same section |
| The separator after an authored block stayed inside it and the join wrote a second one, one more per rotation | a column-zero `---` ends the block before it | `TestStopSummaryWritesOneSeparatorBetweenBlocks` | separator no longer flushes the block | red on SERVER (2026-11-11), same section |
| `writeRenderedRule` named only `./le ai rules update render`, so an edited rule left `CORE.md` and `TRIGGERS.md` stale | the refusal names `./le ai rules update render` then `./le ai rules update condensed`, each on its own line; the catalog site requires both | `TestRenderedRuleRefusalNamesBothGenerators`, `TestRenderedRuleNeedleMatchesProducer` | the single-command wording restored | red on SERVER (2026-11-11) at both carriers, same section |

The catalog site gains a second required needle and keeps its exit-2
refusal, so it proves more than before. The three seals
(`fixtureSiteDigest`, `fixtureCatalogDigest`, `hookSourcesDigest`) are
renewed over these bytes. `b823463535` records the `internal/le/session`,
`internal/le/hookruntime` and `internal/le/ai/hooks` packages passing; the
red cells above stay owed.

## P-12 (a) #8: the oracle speaker dials until its deadline (2026-11-09)

`bgp-rfc7606-typed-nlri-discard` failed at assertion 2 with no break: the
oracle speaker (`internal/le/interoplab/bgp/speaker.go`) dialled Ze once
with `--connect-delay 0` while Ze's readiness probe checks nothing, so a
refused dial ended the run before its `established:` note. The repair:
`dialSpeakerPeer` redials every 250 ms while the dial is refused or
unreachable, until the run's own `--duration` deadline, and then returns the
last dial error.

| Step | Result |
| --- | --- |
| Green | `TestDialSpeakerPeerWaitsForLateListener` and `TestDialSpeakerPeerReturnsLastErrorAtDeadline` pass; the whole `interoplab/bgp` package passes |
| Attributed red | retry disabled (`false && speakerDialRetryable(err)`): "dialSpeakerPeer(127.0.0.1:...): dial tcp ...: connect: connection refused", and the deadline test fails its elapsed-time floor |
| Restored green | bytes restored; both pass |

Lab, on the build carrying the dial fix: the clean run passed. Breaking
`RecognizeNLRI` (`nlri/evpn/rfc7606.go`) so it keeps unassigned EVPN types
fails the checker's own assertion: "assertion 2: the speaker verdict is FAIL:
[no-unrecognized-evpn-type] RFC 7606 Section 5.4: received EVPN route type 99,
which is not assigned; it must have been discarded, not relayed". The
restored run then failed before establishment with "dial tcp 172.30.0.2:179:
i/o timeout": the SYN went unanswered rather than refused. `41fb15dad0`
retries a timed-out attempt while the run's deadline is live
(`TestSpeakerDialRetriesAnAttemptTimeout`; making the predicate answer false,
or dropping its deadline guard, each turns it red). The restored-green lab
run on that build is still owed.

## P-12 (a) #2: the LOCAL_PREF observer ordered by UPDATE boundary (2026-11-09)

`bgp-local-pref-strip-gobgp` failed at assertion 9 with no break. The relay's
verdict, which the failure dump did not show until `162bb3b7c5`, was
"LOCAL_PREF FIFO fence preceded all three separate subjects". Ze's capture
toward GoBGP showed its final UPDATE carrying the third subject 10.54.2.0/24
and the fence 10.54.255.0/24 under one identical attribute set with no
LOCAL_PREF. RFC 4271 Section 4.3: "An UPDATE message is used to advertise
feasible routes that share common path attributes to a peer", so the packing
is legal: the observer was wrong, and the scenario passed only when Ze
happened not to batch. `7081cfdfa7` orders subjects and the fence by NLRI
across the byte stream; every per-UPDATE attribute check still covers every
NLRI. Judged by an independent `ze-test-judge` (RFC approval for
`bgp.checkLocalPrefStrip` recorded; weakening approval for the refactored
`localPrefTestCapture` carried by the commit). `d645d0357b` then replaced
`7081cfdfa7`'s in-UPDATE NLRI-order rule with the repair Thomas authorized:
the fence is accepted in either NLRI order inside the UPDATE that completes
the three subjects, and the independent judge approved the change for
`bgp.TestLocalPrefStripChecksDestinationWire` (the `Weakening-approved:` line
in that commit). Unit cases: batched third and fence accepted, fence before
third in one UPDATE accepted, a fence in an earlier UPDATE than the third
subject refused, the observed lab frames accepted, batched LOCAL_PREF 200
refused.

Lab walk on SERVER (2026-11-11), through `./le rfc record id RFC4271-5.1.5-2
polarity positive unit internal/le/interoplab/bgp/check_rfc.go::checkLocalPrefStrip
route mutant`, on a `le` built from a HEAD carrying `d645d0357b`: the clean run
passed (4m6s); with `applyFactsLocalPref` (`reactor/forward_local_pref.go`)
no longer suppressing LOCAL_PREF, the overlay rebuilt the Ze image and the run
failed in checker, "assertion 13: LOCAL_PREF appeared on the actual external
destination wire". The record it wrote,
`standards/rfc/discrimination/rfc4271/RFC4271-5.1.5-2.json`, is byte-identical to the
committed one from `22d430d39b`, so it re-observes that proof under the
repaired checker. The overlay never touched the tree, so the clean run is the
restored state. A checker-side break cannot be walked in the lab, because a
scenario walk does not rebuild the host `le` that runs the checker, and Ze's
observed packing (third subject, then fence, in one UPDATE) passes the old
rule anyway; its unit walk is in "SERVER unit red walks of the ported
carriers". Logs: `tmp/session/2026-11-11-004732/scratch/walks/lp-record2.log`.

## Unit red walks of landed fixes (2026-11-09)

Each break was applied by the red-walk tool, which restored the file, verified
its bytes and ran the carrier green again.

| Obligation | Carrier | Break | Red |
| --- | --- | --- | --- |
| P-9 rule metadata | `TestRuleMetadataLevelFollowsBody` (`internal/le/ai/rules`) | the declared-level tier check disabled | "mismatched metadata violations = [], want one named point" |
| P-9 rule metadata | same | quoted text no longer stripped before the keyword scan | "matching metadata refused: ... 'level: SHOULD' disagrees with the body, whose strongest obligation is MUST" |
| P-11 hook probe originals | `TestWeakeningProbeTreesCommitOriginals`, `TestWeakeningProbeRejectsUnreadableOriginal` | the probe tree's original commit replaced by `git status` | "read original HEAD: ... fatal: invalid object name 'HEAD'" |
| P-38 asset containment | `TestArtifactCheckRefusesEscapingMedia` (`internal/le/site/terminaldemo`) | `root.Open(name)` replaced by an unconfined `os.Open` | "artifact check accepted media outside its root" |
| P-17 CodeQL cache exclusion | `TestSelect...` (`internal/le/repo/codeql`) | the cache directory dropped from the excluded prefixes | "tracked Go gokrazy/modcache/cache/cache.go: CodeQL refuses gokrazy/modcache path ..." |
| P-17 CodeQL alias guard | `TestGuardRefusesCanonicalCache` | symlinks no longer resolved before the guard | "cache request was admitted" |

Harness and capture producers (P-2, P-3, P-13), same method:

| Obligation | Carrier | Break | Red |
| --- | --- | --- | --- |
| P-2 `.et` width reaches the screen | `TestETDimensionsReachScreens` (`internal/component/cli/testing`) | parsed width discarded | `width/file` subtest fails its width assertion |
| P-2 browser deadline factor | `TestWBCaseContextPolicy`, `TestWBDeadlineIgnoresVerifyMode` | factor keyed to verify mode instead of concurrency | "verify=false concurrency=4 bound=1s want=3s" |
| P-3 owned helper reaped before lease release | `TestRunnerOwnedReturnPaths`, `TestOwnedCleanupPrecedesResourceRelease` | cleanup kills without `Wait` | "cleanup returned while its output worker was still blocked"; "work removed before output joined" |
| P-3 linger survives file-routed stdin (journal field-carries-two-meanings 2026-10-03) | `TestPeerLingerSurvivesStdinRouting` | routed stdin cleared after the file route | `file` subtest: "An error is expected but got nil" |
| P-3 scenario cleanup error fails the run | `TestPassedAssertionReportsCleanupFailure` | per-scenario cleanup no longer sets the exit code | "single action code = 0, want 1"; "cleanup must fail the overall run" |
| P-13 capture drains beyond pipe capacity | `TestCaptureBeyondPipeCapacity` | reader started after the writer | "capture blocked its writer before draining the pipe" |
| P-13 union configured before start | `TestUnionConfiguredBeforeStart`, `TestUnionTimeout` under `-race` | interval written after `go u.sweepLoop()` | "WARNING: DATA RACE" |
| P-13 chaos eviction tie-break | `TestActiveSetEvictionBreaksClockTiesByPeerIndex` | peer-index tie-break removed | "rotation 0: tied eviction kept lowest unpinned peer 1" |
| P-13 chaos render reads the producer clock | `TestDashboardHTTPClockConsumers` | render reads `time.Now()` | "render does not contain controlled value"; "render sampled clock 0 times, want once" |

From here the red-walk tool applies a Go break through `go test -overlay`,
the route `./le rfc record` uses, so the shared source is never modified
during a walk (the 2026-08-31 mutating-guard row records why in-place breaks
in a shared checkout are a defect); the tool checks the source bytes are
unchanged after each run. Results:

| Obligation | Carrier | Break | Red |
| --- | --- | --- | --- |
| P-4 build name dropped for functional children | `TestBinarySetDropsEveryInheritedBuildName` | inherited environment passed whole | "canonical=false child inherits ZE_LE_BUILD_NAME=outer-..." |
| P-4 generated re-check keeps the preparing identity | `TestGeneratedRecheckKeepsThePreparingIdentity` | artifact keyword commented out of the re-check argv | "the re-check refused a publication the preparing session reviewed clean" |
| P-14 vendoring keeps owned patches | `TestVendoringStaleStampPreservesOwnedPatch` | `go mod vendor` without the staging `-o` | "stale-version refusal omitted github.com/vishvananda/netlink" |
| P-14 every registered YANG failure reported | `TestDefaultLoaderReportsEveryRegisteredFailure` | resolve error discarded | the error does not name the second broken module |
| P-20 empty gate set refused | `TestAManifestWithNoGateIsAnError` | the empty check disabled | "a manifest with no gate answered [], want an error" |
| P-20 empty stdlib listing refused | `TestEmptySuccessfulStdlibListingRefused` | the empty check disabled | "a successful subprocess with no packages certified an empty standard library" |
| P-20 comparison keeps each pass | `TestComparisonRendersBothPassesOfOneDUT` | every row keyed to the first pass | "1 rows of ze, want 2, one per pass" |
| P-21 long selectors fit the filesystem bound | `TestCaptureIdentityRetainsLongSelectorsAndFreshStarts` | slug bound raised to 4096 | "run did not complete two real starts" |
| P-21 every invocation starts fresh | same | capture created at a fixed name | "capture reused an earlier invocation's file" |
| P-7 dispatcher cancels the in-flight stage | `TestDispatchCancellationReapsInflightStage` | stage spawned on a detached context | "dispatcher did not join cancellation within five seconds" |
| P-10 required 9p mount stops the script | `TestGuestBootstrapContracts` | `|| true` after the workspace mount | "failed required mount reported success" |
| P-10 native arm64 Linux plans KVM | `TestNativeARM64LinuxUsesKVM` | answer `hvf:tcg` | "native Linux arm64 acceleration = "hvf:tcg", want kvm:tcg" |
| P-10 gok keeps the working directory | `TestKeepWorkingDirRestoresAfterAChdir` | restore to "." | "working directory unreadable after the run" |
| P-10 unknown kernel probe names the probe | `TestDockerKernelUnknownIsProbeFailure` | unknown branch skipped | "the refusal does not carry ./le setup docker kernel check ..." |
| P-18 native host build | `TestNativeHostBuildCancellationJoinsDescendants` | build on a detached context | "native build waited on surviving descendant" |
| P-18 gokrazy build | `TestGokrazyBuildCancelEndsTheGrandchildren` | child on a detached context | "a canceled build answered no error" |
| P-18 l2tp scale | `TestScaleStopJoinsActualDescendants`, `TestScaleEntryCancellationStopsBeforeSimulation` | child on a detached context | "context canceled" (the entry test's own assertion) |
| P-18 docker-lab admission | `TestDockerLabBuildCancellationLeavesOccupiedAdmission` | admission on a detached context | "Docker-lab admission ignored cancellation" |
| P-18 yangcontract catalog | `TestCatalogActionCancellation` | daemon build on a detached context | "helper did not finish its timeout stack diagnostic" |
| P-36 guest admission inside the host slot | `TestRunGuestCommandRunsInsideTheHostSlot` | the nested (KindInside) branch skipped | "admission under the guest's parent failed: fingerprint test-firewall inputs: read HEAD" |
| P-29 zero-context hunk refused | `TestApplyRefusesZeroContextPatch` (uncommitted fix) | the context check disabled | "a -U0 insertion inside the file applied; git anchors it at the end of the file" |
| P-30 late approval binds its target | `TestLateApprovalAnswersOnlyItsBoundChange` | approval keyed by carrier, not target | "first change owed = true, want false" |
| P-31 simultaneous carriers refused | `TestApprovalResolvesUniqueCarrierMovesAndRefusesSimultaneousDuplicates` | ambiguity bound raised | "simultaneous carriers exit = 0, want 2" |
| P-16 absence-only criterion refused | `TestCriteriaNamePositiveBehavior` | negation check disabled | "Problem = "", want a refusal containing AC-1 states only an absence" |
| P-16 seeder owner confined | `TestSeedEntryConfinement` | owner comparison disabled | the refusal does not name "owned by another-session" |
| P-34 renamed callers reach real actions | `TestRenamedCallersReachRegisteredActions` | a retired row pointed at a missing action | "retired verify status write is renamed to verify status write, which le verify status declares no action write" |
| P-34 lab pin is a generator | `TestLabPinReportDoesNotWrite` | registered as a report | "le lab pin is filed under reports while its update action writes" |
| P-34 action contracts | `TestActionsCarryTheirContracts` | `check` declared a writer | "le site terminal-demo check: writes = true, want false" |

The P-18 hugepages break first tried here (the canceled run's error no longer
joined with the context error) left `TestHugepagesCancellationReturnsNoPayload`
green. A break that clears the error outright turns it red; it is recorded in
the next section and replaces this entry. Not attributable on this run: the
P-34 hero and `--jobs`, P-19 nightly-verdict and P-21 digest walks, whose
restored runs failed to build on another session's uncommitted `config/yang`
edit (`valueText` declared twice). The P-21 digest walk is attributed in the
next section, after its carrier was strengthened.

Not attributed yet: the editor-case deadline break (W3) hung the carrier
until Go's ten-minute test timeout instead of failing a named assertion; the
editor admission and exclusive-group breaks (P-40) could not build `le` on
either run, because another session's uncommitted `weekly` area carried a
61-character summary that le's menu check refuses with a panic.

Not attributable this session: `TestActivityStyleUsesTheme` (P-17 theme)
failed on both the broken and the restored run when the harness's Chromium
start was killed ("start owned blank page for render observation: signal:
killed"), before any theme check ran. Still owed besides: the P-9 gap-level
accounting, the remaining P-11 sub-cases (QEMU fixture Go version, wait-file
marker, BFD restart store), the P-38 parent subtest that is refused before
containment is reached, and CodeQL's real extraction, which only a GitHub
`codeql` run on a pushed commit can show. The P-9 gap-level accounting and the
P-38 containment cases are attributed in the next section; the rest stay owed.

## Attributed red walks, night of 2026-11-09 to 2026-11-10

Every Go break below was applied by the red-walk tool through
`go test -overlay`, so the shared source was never modified, and every restored
run of the same carrier passed (`ok`). The logs are
`<name>-break.log` and `<name>-restored.log` under the session scratch
directory `tmp/session/2026-11-09-222002/scratch/` (subdirectories `batch3`,
`p33w`, `p33n`, `rbacw`, `b5`, `p30w`, `p19w`, `p7a`). The Red column quotes
the first failing assertion of the break log.

### Gap levels, repository root and the hugepages payload (P-9, P-11, P-18)

| Obligation | Carrier | Break | Red |
| --- | --- | --- | --- |
| P-9 a gap keeps its level | `TestGapLevelAccounting` (`internal/le/rfc`, carrier from `37cf1d1d03`) | `Requirement.Gated` also counts an annotated gap as gated | "mandatory denominator=3, want 1" |
| P-11 le honours a named repository root | `TestRootPrefersTheEnvironment` (`internal/le/le/path`) | the `ZE_REPO_ROOT` entry ignored | "Root answered /home/thomas/Code/github.com/ze-software/ze/main, want the named .../TestRootPrefersTheEnvironment.../001: the environment was ignored" |
| P-18 a canceled hugepages run renders no payload | `TestHugepagesCancellationReturnsNoPayload` (`internal/le/test/qemu`), all five subtests | `err = errors.Join(err, ctx.Err())` replaced by `err = nil` | "canceled registered action retained a renderable payload: {"verdict":"unspecified","arch":"amd64",...}" |

Not attributed in the same batch: the P-11 QEMU plan-root and wait-file marker
breaks did not build ("[build failed]" in `internal/le/test/qemu` and
`internal/test/fixture`) while other sessions' edits broke those packages, so
no red was observed; both stay owed.

### P-33: persistence fixtures open the daemon's one store (`9c49575bfd`)

| Obligation | Carrier | Break | Red |
| --- | --- | --- | --- |
| P-33 the disk arm strips the memory selector | `TestPersistenceFixturesUseOneEffectiveStore` (`internal/test/fixture`) | disk environment built from the inherited one without removing `runner.DUTStoreKey` | "disk environment selects store "memory", want none" (`TestLGServedCertificateIsTheSeededOne` failed too) |
| P-33 a missing root is refused | same | `requireDaemonRoot` returns nil on an empty root | "no root: err = <nil>, want a refusal naming ze.config.dir" |
| P-33 overrides keep the store on disk | `TestDaemonOverridesKeepTheStoreOnDiskUnderTheRoot` | overrides no longer blank the store selector | "extra1Environment: selector entry "ZE_TEST_STORAGE=memory" survives, want it empty" |
| P-33 the root replaces every spelling | `TestDaemonRootEnvironmentReplacesEveryRootSpelling` | root appended to the inherited environment as `ZE_CONFIG_DIR=` | "ze.config.dir: env.LookupIn reads root ".../002", want ".../001"" |
| P-33 `LookupIn` reads what `Get` reads | `TestLookupInReadsWhatGetReads` (`internal/core/env`) | key lower-cased instead of normalized | "dotted: LookupIn = "", Get = "a"" |
| P-33 the LG serves the seeded certificate | `TestLGServedCertificateIsTheSeededOne` | fingerprint comparison disabled | "substituted certificate: err = <nil>, want a refusal naming the seeded fingerprint" |

Not attributed: the source guard `TestNoFixtureAppendsAConfigRootOntoTheInheritedEnvironment`
stayed green under its break, because it scans the source files on disk and an
overlay does not change them; the selector-spelling break did not compile
("[build failed]"), so no red was observed.

Functional, on the working-tree le (`./le --name session`): the 15 plugin, 2 ui
and 3 parse `.ci` cases the commit converted all pass. Two timed out once under
load (`data-check-history`, "timeout 1", 133.3s; `gr-marker-restart`,
"timeout 1", 34.5s) and passed on rerun. This is green evidence for the `.ci`
changes, not a red walk.

### P-35: rbac-web-config-deny and as112-doh take leased ports (`6852770df1`)

| Obligation | Carrier | Break | Red |
| --- | --- | --- | --- |
| P-35 the rbac config uses the leased web port | `TestRBACWebFixtureTakesTheLeasedWebPort` (`internal/test/fixture`) | config `port` fixed at 18443 | "web server port = 18443, want the leased 25001" |
| P-35 the rbac requests use the leased web port | same, and `TestRBACWebFixtureWaitsForTheReportedListener` | request base URL fixed at 18443 | "request base port = 18443, want the leased 25001" |
| P-35 as112-doh uses its leased port | `TestAS112DoHFixtureTakesTheLeasedPort` | DoH address fixed at 18443 | "as112-doh address = 127.0.0.1:18443, want 127.0.0.1:25001" |

`rbac-web-config-deny` and `as112-doh` pass on the working-tree le
(`./le --name session`). This closes one P-35 member only.

### Cancellation, capture identity, containment and integration naming (P-7, P-21, P-38, P-19)

| Obligation | Carrier | Break | Red |
| --- | --- | --- | --- |
| P-7 reclaim finishes an interrupted removal (`b44bbf3718`) | `TestReclaimFinishesInterruptedRegisteredRemoval` (`internal/le/verify`) | the interrupted-removal branch disabled | "interrupted removal left .../tmp/verify-worktree/interrupted behind: <nil>" |
| P-7 a signal stops gating and its suite groups (`6a61f92286`) | `TestGatingStopReapsSuiteGroupAndReleasesSet` (`internal/le/test/functional`) | suites run through plain `gaterun.Stream`, with no context | "the canceled gating run did not return within 10s" |
| P-21 different selections get different stems (`508d0a8a2b`) | `TestCaptureIdentityRetainsLongSelectorsAndFreshStarts` (`internal/le/test/stressrepro`) | selector digest dropped from the capture pattern | "ninety-one and same-prefix share capture stem "reload-shared-selector-prefix-0-...": the selection digest is missing" |
| P-38 media opened inside the artifact root (`be0bfc2369`) | `TestDemoArtifactRootRejectsEscapingLinks` (`internal/le/site`) | `root.Open(name)` replaced by `os.Open(filepath.Join(root.Name(), name))` | "page accepted media acquired outside its artifact root" |
| P-38 the media root is reached through the output anchor | same | `OpenMediaRoot` replaced by `os.OpenRoot(catalog.assetRoot())` | "page accepted media acquired outside its artifact root" |
| P-38 retirement stays inside its anchor | `TestRetireDeletedStaysInsideItsAnchor` (`internal/le/site/terminaldemo`) | `outer.OpenRoot(relative)` replaced by `os.OpenRoot(media)` | "retirement removed media outside its anchor: stat .../demos/old.cast: no such file or directory" |
| P-19 every integration-tagged package runs somewhere (`b5903722a0`) | `TestEveryIntegrationPackageIsNamed` (`internal/le/test/qemu`) | the `internal/le/site` exclusion entry removed | "internal/le/site holds integration-tagged tests and no runner names it, so they execute nowhere; add it to integrationPackages or give excludedIntegrationPackages a reason" |

The P-38 test was rewritten in `be0bfc2369` (judged): its old parent case was
refused by the published-name check before acquisition and never reached
containment.

### Approvals bind their unit and content (P-30, P-31, `4aafc843c0`)

| Obligation | Carrier | Break | Red |
| --- | --- | --- | --- |
| P-31 a package-clause alias is refused before writing | `TestWeakenedApproveRefusesPackageClauseAlias` (`internal/le/test/weakened`) | the unit resolution error discarded | "Approve(repoinventory.TestX) = <nil>; want a refusal naming inventory.TestX" |
| P-31 the refusal names the directory key | same | the package-clause comparison always taken | "Approve(repoinventory.TestX) = approval unit repoinventory.TestX has no current/parent carrier; want a refusal naming inventory.TestX" |
| Build-ignore read from the file header only | `TestDetectorReadsBuildIgnoreFromHeaderOnly` | header parse replaced by a whole-file `//go:build ignore` substring match | "dropped-from-build reported = false, want true; blocking = []" |
| P-30 a row whose unit content moved on is stale | `TestOrdinaryApprovalRefusesChangedUnitContent` | the content check always admits | "changed again: rows [...Stale:}], problems []; want the row stale" |
| P-30 a verdict from a moved base is refused | same | the recorded-base comparison disabled | "a verdict recorded before the edit must not admit a change from a moved base" |

Not done: the 2026-11-02 row in `plan/journal/helper-bypassed-by-an-open-coded-copy.md`
(`goFunctionUnits` in the weakening detector beside `rfc.FunctionUnits`). Which
scanner becomes the one inventory is waiting on Thomas.

### P-12 (a) #14: the deadline that ended a lab command (`1c2ca3dea8`)

| Obligation | Carrier | Break | Red |
| --- | --- | --- | --- |
| A caller's deadline is not reported as the command's own timeout | `TestProcessRunnerNamesTheDeadlineThatEndedTheCommand` (`internal/le/interoplab`) | every deadline treated as the command's own bound | "caller-deadline run error = context deadline exceeded (context.deadlineExceededError), want *callerDeadlineError" |
| The same for the lab's cross-compile step | `TestStageBinaryCutShortNamesTheCallersDeadline` | the caller-deadline branch skipped | "the refusal does not say "cross-compile le into test/interop/le-linux was cut short by its caller's deadline after 2s, before its own 15m0s bound"" |

Diagnosis of `no-family-peer-eor-frr` assertion 4. Before the message fix the
lab reported "docker exec ze-iop-frr-p12a cat /var/run/frr/bgpd.pid did not
finish within 30s (exit 124): context deadline exceeded", read until then as
an exec hang. With the fix the same failure reads "... was cut short by its
caller's deadline after 0s, before its own 30s bound: the step that ran it had
run out of time, so the command itself did not hang (exit 124)": the checker's
60-second wait window ended, and no command hung. The window found no decode
because the checker accepted only the FRR startup line for release `10.7.1`
exactly, while the lab image prints `10.7.1_git` ("watchfrr 10.7.1_git
starting"). The checker fix accepts `10.7.1` followed by an underscore build
suffix and still refuses other releases (`10.7.10`, `10.6.0_git`), and turns an
identity read cut short by the window's end into the probe's error, so the
not-ready verdict quotes the last FRR log. That fix is judged but was not
committed when this was written, and no green lab run with it is recorded here.

### Changes proved without a replayed break (P-26, P-29)

| Obligation | Change | Evidence |
| --- | --- | --- |
| P-26 tracked shell tooling removed | `54ab426716` removes `test/perf/filter-a6/measure.sh` <!-- doc-links: ignore (the file this row records as removed) --> and keeps its procedure as prose in `plan/records/filter-wire-0-a6-procedure.md` | `TestNoPythonLeRemains` (`internal/le`) passes after the removal ("ok ... internal/le 1.227s"). The refusal it answered is named in the commit body; no break was replayed |
| P-29 a hunk adding to an empty file is accepted | `15abb6254e`, follow-up to `dfee230f18` (whose zero-context walk is in the table above) | The commit body records the walk: removing the `0,0` early return makes `TestApplyRefusesZeroContextPatch` refuse the type change to a symlink; restored green. It also clears `TestLinuxLimitCreateRefusesSelectedAncestorSymlink` (`internal/le/commit`), which `dfee230f18` had turned red. The red text itself was not retained |

### Lab finding: every le helper container panicked (`c77a8dd2f3`)

`711f1293d8` gave the plugin netns selection a 65-character help line. le's
registration check refuses anything over 60 with a panic at start, so every le
process failed: unit tests that build the le root, and every interop lab helper
container (speaker, relay, injector), which made each BGP interop scenario fail
on a readiness wait. `c77a8dd2f3` shortens the line to 60 characters;
`TestRootOrdinaryAuthorizationControlsStayNoninteractive` passes, after
panicking at HEAD with "le value "plugin" of "test qemu netns suites" has a
ValueHelp line of 65 characters". Interop reds observed while that panic was in
HEAD say nothing about the scenario under test.

### Walk method lessons

- A functional `.ci` run uses the committed le under `bin/builds` unless it is
  started as `./le --name session`, which builds le from the working tree. An
  uncommitted fixture or le change is invisible to a plain `./le test` run, so
  its green or red says nothing about the change.
- A Go break is applied with `go test -overlay`, never by editing the shared
  source; the tool checks the source bytes are unchanged after each run.
- A guard that reads source files from disk cannot be walked through an
  overlay: the overlay changes what the compiler sees, not what the guard
  reads. Such a guard needs a fixture tree of its own to show a red.

## P-12 (a) interop checkers: the four remaining walks (2026-11-10)

Each scenario ran alone in the interop lab. A break is in Ze's code, never in
the checker, so the red comes from the checker's own assertion against a Ze
that misbehaves. The logs are under `tmp/session/2026-11-09-222002/scratch/`,
named in each row; the Red column quotes the failing assertion line.

| Obligation | Carrier | Break | Red |
| --- | --- | --- | --- |
| #8 an unassigned EVPN route type is discarded, not relayed | `checkRFC7606TypedNLRIDiscard`, scenario `bgp-rfc7606-typed-nlri-discard` | `RecognizeNLRI` (`nlri/evpn/rfc7606.go`) keeps unassigned EVPN types (`nlri-walk-break.log`) | "assertion 2: the speaker verdict is FAIL: [no-unrecognized-evpn-type] RFC 7606 Section 5.4: received EVPN route type 99, which is not assigned; it must have been discarded, not relayed" |
| #7 a mixed UPDATE is split before it is relayed | `checkRFC7606MixedUpdate`, scenario `bgp-rfc7606-relay-shape-frr` | Go overlay of `reactor/forward_body.go`: `\|\| destUpdate.MixesNLRIFields()` dropped from the parsed branch (`lab2-mixed-break.log`) | "assertion 11: wait for strict split UPDATE capture through source fence never measured peer state: not an independently split seeded withdrawal: 000418c6336400144001..." |
| #14 a peer with no negotiated family still gets End-of-RIB | `checkNoFamilyEndOfRIB`, scenario `no-family-peer-eor-frr` | Go overlay of `peer_initial_sync.go`: `sendEOR := false && !p.settings.ManualEOR` (`lab-eor-break.log`) | "assertion 4: wait for FRR current-session decode of the End-of-RIB marker timed out before the peer became ready" |
| #2 LOCAL_PREF is not sent to an external peer (RFC4271-5.1.5-2) | `checkLocalPrefStrip`, scenario `bgp-local-pref-strip-gobgp`, through `./le rfc record` | hand-written mutant of `applyFactsLocalPref` (`reactor/forward_local_pref.go`): the `Suppress` replaced by `_ = mods` (`rfc-record-lp.log`) | "assertion 13: LOCAL_PREF appeared on the actual external destination wire" |

Green runs, each on the build carrying its fixes:

| Scenario | Fixes it needed | Green |
| --- | --- | --- |
| `bgp-rfc7606-typed-nlri-discard` | `ac1a28dc21` and `41fb15dad0` (the speaker redials while its deadline is live) | pass (3m12s), `lab2-nlri-green.log`. This is the restored-green run the #8 section above left owed |
| `bgp-rfc7606-relay-shape-frr` | none to the checker | pass (1m36s), `lab2-mixed-green.log` |
| `no-family-peer-eor-frr` | `bac7b11df7` (the FRR version fence accepted only `10.7.1` while the image prints `10.7.1_git`, and an identity read cut short by the window's end is no longer reported as a final exec failure; judged, RFC approval recorded) and `1c2ca3dea8` (the lab message) | pass (1m47s), `lab3-eor.log` |
| `bgp-local-pref-strip-gobgp` | `7081cfdfa7` (observer orders by NLRI, RFC 4271 Section 4.3), `162bb3b7c5` (relay verdict in the dump), `0287ea3c8f` (a GoBGP-facing relay waits until GoBGP knows it, after GoBGP's "Can't find configuration for a new passive connection" race), `684b9f41f9` (the injector is released by assertion 16 only once Ze holds both peers), `ec0efa5c25` (a message file's await-file timeout reaches the peer) | pass (2m52s), `lab8-lp.log`; the `./le rfc record` clean pass took 3m25s, and the record is `22d430d39b` (`standards/rfc/discrimination/rfc4271/RFC4271-5.1.5-2.json`) |

Two findings correct earlier readings. The first #7 break was applied to
`SplitWireUpdate`, which this scenario never reaches, so its green said
nothing; the break above hits the parsed branch the scenario does take. The
#14 "exec hang" was a wait deadline reported under the wrong name, as the
`1c2ca3dea8` section above explains. The lab blocker met on the way, every le
helper container panicking on a 65-character help line, is `c77a8dd2f3`
(section above).

## P-35: the GR purge, BFD join and document-too-wide members (2026-11-10)

No machine load was applied: each break reinstates the cause the fix
removed, so the red shows the carrier detects that cause rather than a
timing accident.

| Obligation | Carrier | Break | Red |
| --- | --- | --- | --- |
| GR purge waits until bgp-rib holds A's routes (`1f2458644f`) | `TestOwedKeyGRPurgeRecoversSurvivor` (`internal/component/bgp/reactor`), `-count=30` | overlay restoring the single retain the fix replaced (`p35w2/gr-purge-single-retain-break.log`) | "purge-stale purged 0 of A's routes, want 1" (subtest `end-of-rib/no-survivor`; the race fails in 1 of the 30 runs, so the red is statistical) |
| A session's read loop ends without waiting for an `openMu` holder (`ece0fd6af7`) | `TestBFDNegotiatedPublicationJoinsSessionEnd` (same package) | overlay making the close path wait on `openMu` (`p35w/bfd-close-waits-openMu-break.log`) | "read loop did not finish while publication was paused" |
| document-too-wide runs no `ze init` inside its 15s bound (`e1b7d46458`) | `TestDocumentTooWideRunsNoInit` (`internal/test/fixture`), with the fixture's behaviour test | the `ze init` start restored in place in `plugin_fixture_10_process.go`, then restored (`p35w2/fixture10-inplace-break.log`) | "starts `ze init`; the fixture's CLI needs no store" |

Each restored run passed (`ok`): `reactor` 404.2s for the GR carrier,
`reactor` 3.5s for the BFD carrier, `fixture` 0.098s. The first GR attempt
(`p35w/`) did not build ("undefined: slices" in `internal/component/pki`,
another session's edit), so no red was observed there. The document-too-wide
guard reads the fixture source from disk: the overlay attempt
(`p35w/fixture10-init-restored-break.log`) stayed green, as the walk method
lessons predict, so this break was applied in place and its bytes restored.
The functional case `plugin-command-document-too-wide` has not been run with
the fix: the run was blocked by another session's le panic.

`rbac-web-config-deny` and `as112-doh` are recorded in the `6852770df1`
section above. `update-text-sr-policy-addpath` moved to
`plan/post-release/engineering/spec-tooling-historical-evidence.md`
(`40aad4bf6a`), because its failure output is lost.

## P-2 and P-40: a bounded blocked-I/O case and admission on the skip reason (2026-11-10)

| Obligation | Carrier | Break | Red |
| --- | --- | --- | --- |
| A hung editor case is bounded by its own deadline, not by go test's timeout (P-2) | `TestEditorParentBlockedIO` (`internal/test/editorcase`), now run under a 60s outer context with a watchdog that kills the hung child and an elapsed bound of budget plus cooperative grace, pipe wait and reap notice (9s) | overlay in `parent.go` making the case wait ignore cancellation: `child.wait(caseCtx, files)` becomes `child.wait(context.WithoutCancel(caseCtx), files)`, run through `./le test redwalk check` (`p2-redwalk.log`) | "editor case outlived its 3s deadline: Run returned after 1m0.123473924s (bound 9s)"; clean run PASS 8.06s |

Before this change the same break hung the package until Go's ten-minute test
timeout, so the case deadline was proved by nothing that failed by name.

P-40: `Record.RequiredCaps` was written by the needs-linux parser and both
adapters and read only by two tests; admission travels on `SkipReason`, which
names the failing declaration's tokens. The field is deleted and the two tests
(`TestSharedResourceGrammar`, `TestEditorDiscoverySnapshot`) now assert the
skip reason instead. Both rewrites, and the P-2 change, were approved by an
independent `ze-test-judge` (the commit carries the trailers). Scoped run:
`internal/test/cli` ok; the three changed tests pass. Reds in the same run not
caused by this work: `TestCIAcceptOnlyLint`,
`TestParseCICorpusReadsUnderTheGenericParser` and
`TestPeerASDerivationReachesEveryCIFile` refuse the committed
`test/parse/dns-source-mode-required*.ci` (`cmd=foreground exit=`) and a stale
`l2tp-bad-port.ci` baseline entry; `TestEditorParentSteps` fails "unknown path:
bgp", which the walk's clean leg does not reach and which coincides with another
session's uncommitted `internal/component/config/loader_extract.go`.

## P-17: the GoBGP reload proof never reached its patch (2026-11-10)

Both export-reload scenarios failed identically on the break and the restored
leg, at assertion 0: "GoBGP reload proof requires actual peer-image
observation". The checker probes its lab for image observation, and the
recording wrapper `b2b6a36ef0` puts around every checker forwards only the
`CheckerLab` methods, so the probe answers no on a real run. No attribution is
possible until the probe reaches the real lab; the repair makes image
observation part of the contract the recorder and replay carry.

## P-17 GoBGP: both export-reload carriers proved (2026-11-10)

With `2cb64b6350` the checker observes peer images through the recorder, so
the walks reach the build-time GoBGP patch. Each break edits
`test/interop/gobgp-v4.11.0-export-reload.patch` in place (the patch is not
Go, so no overlay reaches it), rebuilds the GoBGP image, and restores the
verified bytes before the clean leg.

| Carrier | Break | Red | Restored |
| --- | --- | --- | --- |
| `bgp-export-reload-gobgp` | the reload resets only the IN direction: `Direction: api.ResetPeerRequest_DIRECTION_BOTH,` becomes `Direction: api.ResetPeerRequest_DIRECTION_IN,` (`gobgp3-a-break.log`) | assertion 0: "native SIGHUP phase accept (NEW successor, not historical recovery): wait for exact native GoBGP reload receiver state never measured peer state: FRR has no route for 10.240.1.0/24" | pass (2m46s) |
| `bgp-export-reload-secondary-gobgp` | the disappearing-secondary withdrawal lands only in the discarded slice: `paths = append(paths, previous.Clone(true))` becomes `filtered = append(filtered, previous.Clone(true))` (`gobgp2-b-break.log`) | assertion 0: "native SIGHUP phase simultaneous (NEW successor, not historical recovery): wait for exact native GoBGP reload receiver state never measured peer state: FRR still has a r[oute]" | pass (3m23s) |

The first walk of the primary carrier (`gobgp2-a-break.log`) still printed the
deleted refusal: its broken leg ran an `le` built before `2cb64b6350`, so it
was discarded and rerun (`gobgp3-a-*`). CodeQL extraction (the other P-17
member) still needs a GitHub run.

## P-36: a command started inside a test guest joins the host's slot (2026-11-10)

The break is a Go overlay of `internal/le/job/job.go` that skips the nested
branch of admission (`if nested {` becomes `if false && nested {`). The host
cross-builds the guest `le`, and an inherited `GOFLAGS` carries the overlay
into that build, so the shared tree is never edited.

| Carrier | Red | Restored |
| --- | --- | --- |
| `TestRunGuestCommandRunsInsideTheHostSlot` (`internal/le/test/qemu`), through `./le test redwalk check` (`p36-redwalk.log`) | "admission under the guest's parent failed: fingerprint test-firewall inputs: read HEAD: exit status 128" | PASS |
| Real guest: `./le test qemu docker-lab ... harness command` running `le job run label p36-guest-admission command true` inside the VM, with a `git` tripwire on the guest PATH that exits 97 (`p36/{green,red,restore}.log`) | "error: fingerprint p36-guest-admission inputs: read HEAD: exit status 97", `le-exit=2`, `TRIPWIRE git rev-parse HEAD` | control and restored runs: "[p36-guest-admission] running inside qemu-held-by-host", `le-exit=0`, `NO-TRIPWIRE` |

Without the nested branch the guest command fingerprints its own inputs to
claim a slot of its own, which the tripwire turns into a fixed error before
any registry claim. No `p36-guest-admission` job record remained after the
runs. The first attempt passed `tmp/kernel/build/vmlinuz`, which docker-lab
refused as not the image's runtime kernel; the runs above use the runtime
kernel it named.

## P-12: the historical fixed-row claims (2026-11-10)

Go overlays through the walk tool; each restored run passed.

| Claim | Carrier | Break | Red |
| --- | --- | --- | --- |
| RSVP-TE `buildResv` names its sender as a FILTER_SPEC | `TestRFC3209ResvNeverCarriesSenderTemplate` (`internal/plugins/rsvpte`), over the encoded RESV | `encodeFilterSpec(b, filter)` becomes `encodeSenderTemplate(b, filter)` in `build.go` | "a RESV carries no SENDER_TEMPLATE; that class belongs to the Path family" (index 5, want -1), then "the RESV carries a FILTER_SPEC" |
| LDP `handleInit` stays non-operational until the peer's KeepAlive | `TestRFC5036OpenReceivedWaitsForPeerKeepAlive` (`internal/plugins/ldp`), over a session pipe | `s.initAccepted = true` becomes `s.initAccepted, s.state = true, StateOperational` | "state = operational, want open-received until the peer's KeepAlive" |
| LDP `DecodeInit` refuses an unknown TLV with U clear | `TestLDPInitUnknownTLVUClearNotifies` | `skipTLV`'s error ignored unless the TLV's U bit is set | "DecodeInit error = <nil>, want unknownTLVError" |
| LDP `DecodeInit` skips an unknown TLV with U set | `TestRFC5561UnknownCapabilityWithUBitSetIsIgnored` | `if t.IgnoreIfUnknown {` becomes `if false && t.IgnoreIfUnknown {` in `skipTLV` | "DecodeInit: ldp: unknown TLV type 0x0506 with the U bit clear" (and 0x0520) |

Logs: `p12rl/` and `p12ldpu/`. The U-clear half also has a live carrier,
`ldp-init-unknown-tlv-frr`, whose red is recorded earlier. The RSVP-TE claim
still owes its real-capture carrier: no interop check read the class naming
the sender in a RESV Ze built, so `transit-loose-ero-expansion` gains a
FILTER_SPEC header check (judged before its walk).

## P-12: the RSVP-TE RESV capture names its sender as a FILTER_SPEC (2026-11-10)

No interop check read the class that names the sender in a RESV Ze built:
every Ze-built RESV was matched on "Resv Message" and "Label Object" only.
`checkLooseExpansion` (`transit-loose-ero-expansion`) now also requires
tcpdump's `FilterSpec Object (10) Flags: [reject if unknown], Class-Type:
Tunnel IPv4 (7)` header in the RESV the freeRouter ingress captures from Ze.
The change only adds a condition; an independent `ze-test-judge` approved it
and checked the header against tcpdump's `print-rsvp.c` and the RFC 3209
Section 4.6.3.1 quote against the RFC text.

| Carrier | Break | Red | Clean |
| --- | --- | --- | --- |
| `transit-loose-ero-expansion` (`./le --name session test integration interop-rsvpte`) | Go overlay of `internal/plugins/rsvpte/build.go`: `encodeFilterSpec(b, filter)` becomes `encodeSenderTemplate(b, filter)` (`rsvpw/break2.log`) | "wait for ingress receives Ze's RESV with an LSP_TUNNEL_IPv4 FILTER_SPEC timed out" (2m3s) | pass (30s) |

The first walk (`rsvpw/break.log`) passed under the break: the plain `./le`
launcher ran an `le` built before the checker change, so the old predicate
judged the capture. A walk of a checker change runs under `./le --name
session`, which builds `le` from the working tree. freeRouter also refuses
such a RESV (`packRsvp.parseDatResReq` finds no class 10 C-Type 7 object), so
the relay scenarios would go red too, but only through the peer's parser.

## P-35: document-too-wide through its functional entry (2026-11-10)

`./le --name session test bgp plugin plugin-command-document-too-wide` passed
in 1.8s against its 15s bound (`p35-doc-too-wide.log`), with the fixture
starting no `ze init` (`e1b7d46458`). The red for that fix is the in-place
walk in the P-35 section above; this run is the restored green through the
real entry, which the earlier attempt could not reach while another session's
`le` panicked.

## P-10: the symlinked cache builds on Linux over 9p (2026-11-10)

The journal row `container-cannot-see-migrated-scratch` (2026-10-21) records
a guest Docker build failing with "failed to xattr ...: too many levels of
symbolic links" on the Mac, when the checkout's `cache` became a symlink.
Here the guest boots Ze's docker-host image under KVM (`kvm-clock`) through
`./le test qemu docker-lab ... harness command`; the command starts
containerd and dockerd itself (command mode starts no Docker) and puts the
host's static buildx plugin under a scratch `HOME`, because the image ships
none. Each context is read by the guest docker CLI from `/workspace` over 9p
(`p10/run2.log`).

| Builder | Real directory (control) | `cache` a symlink to the host cache |
| --- | --- | --- |
| BuildKit (buildx v0.38.1, dockerd 29.9.2) | `sha256:bc868a1b...`, rc=0 | `sha256:51c34e5d...`, rc=0 |
| classic (`DOCKER_BUILDKIT=0`) | `sha256:7f5894c3...`, rc=0 | `sha256:05d77db1...`, rc=0 |

Linux reproduces nothing: the control and the symlink build under both
builders. The ELOOP is therefore not QEMU 9p with `security_model=none` on a
Linux host. What remains is the Mac host's 9p backend (an `O_NOFOLLOW` xattr
read in QEMU's darwin helpers is the unverified candidate), which only a run
on the Mac can attribute. The first attempt (`p10/run.log`) is void: command
mode had no dockerd and no buildx, so its control failed.

## P-12 (b): a stand-in server runs beside its test (2026-11-10)

`repositoryAnchoredBinary` gives an `le mock <name>` step the test's own
directory (`leMockArea`), because the test's observer writes that server's
file arguments beside the test. The break is a Go overlay of
`internal/test/runner/runner.go`, `if leMockArea(args) {` becoming
`if false && leMockArea(args) {`, run through `./le --name session test bgp
plugin rpki-revalidate-late-sync` (`p12b/`), which builds `le` with the
overlay.

| Leg | Result |
| --- | --- |
| clean | PASS 1.8s |
| broken | FAIL 12.9s: "ZE-OBSERVER-FAIL: the RTR cache never synced a VRP": `le mock rtr --sync-release rpki-sync.release` ran from the repository root and never saw the release file the observer wrote beside the test |
| restored | PASS 1.8s |

The broken leg left no `rpki-sync.release` in the repository root.

## Five owned rows fixed at their producers (2026-11-10)

Each fix landed with the commit that closes its journal row; each break is a
Go overlay through the walk tool (`rows5/`), and every restored run passed.

| Row | Fix | Carrier | Break | Red |
| --- | --- | --- | --- | --- |
| gate-excludes-part-of-its-population 2026-11-10 | the approval unit grammar admits a dotted directory key, cut at the last dot (`rfc.SplitApprovalUnit`) | `TestWeakeningApproveNamesADottedDirectory` | the one-dot pattern restored; separately, the cut at the first dot | "unit must be <package>.<TestName>, got old-5.0.peer-flap"; "approval unit old-5.0.peer-flap has no current/parent carrier" |
| hardcoded-count-in-test 2026-11-10 | populations derived from `netnsSelections` and judged by `validateNetnsSelection` | `TestNetnsSelectionsHaveAbsolutePopulations` | `pppoe-basic` renamed `pppoe-basic-gone` | "pppoe subset invalid; refusing to run a silently smaller gate: \"pppoe-basic-gone\": no test/pppoe/pppoe-basic-gone.ci" |
| behavior-change-leaves-repository-users-stale 2026-11-10 | the test asserts `errors.Is` on the exported `terminaldemo.ErrAssetMismatch` | `TestHomeWebPreviewUsesVerifiedMedia` | the digest branch returns another error | "the corrupted browser screenshot was refused for the wrong reason" |
| identity-default-hides-a-mapping 2026-11-09 | an external session's AS_PATH carries the AS ze-peer's OPEN advertised (`pathAS`) | `TestBuildUpdatesExternalPathCarriesTheOPENAS` | IPv4 builder writes `spec.ASN` again | "ipv4 external: AS_PATH starts with 65100, want 65200" |
| gate-red-where-nothing-blocks-on-it 2026-11-09 | the kernelbuilder proof test's docker calls go through `interoplab.Docker` (`ContainersFromImage` added) | `TestContainersFromImageListsByAncestor`; `./le arch tier check` | `ps` without `-a` | "argv = [docker ps -q ...], want [docker ps -a -q ...]"; the gate now prints "no code outside internal/le/interoplab execs docker" |

Three rewritten assertions (`TestNetnsSelectionsHaveAbsolutePopulations`,
`TestHomeWebPreviewUsesVerifiedMedia`,
`TestKernelContainerCancellationJoinsBeforeRepair`) were approved by an
independent `ze-test-judge`. Scoped runs: `internal/le/rfc`,
`internal/le/test/weakened`, `internal/le/test/qemu`, `internal/le/site`,
`internal/le/site/terminaldemo`, `internal/test/peer`,
`internal/appliance/kernelbuilder` and `internal/le/interoplab` all ok. The
iBGP half of the AS_PATH mapping (an empty AS_PATH to internal peers, RFC 4271
Section 5.1.2) is a new owned row, not part of this fix.

## ze-peer originates an empty AS_PATH to internal peers (2026-11-10)

RFC 4271 Section 5.1.2 b): "the originating speaker includes an empty AS_PATH
attribute in all UPDATE messages sent to internal peers." ze-peer's
send-bulk and inject builders wrote a one-AS AS_SEQUENCE on every session.
`writeASPath` now writes `40 02 00` on an internal session, and every later
attribute is placed from the written length.

| Carrier | Break | Red | Restored |
| --- | --- | --- | --- |
| `TestBuildUpdatesInternalPathIsEmpty` (exact images, IPv4, IPv4 varied, IPv6), `TestGeneratedBulkAttributesFollowOPEN` and `TestGeneratedInjectAttributesFollowOPEN` (real TCP sessions) | overlay of `internal/test/peer/inject.go` making `asPathOctets` and `writeASPath` treat an internal session as external (`ibgp/`) | every iBGP case: "generated AS_PATH was damaged: 400206020100000000" | PASS |

The removed internal rows of `TestBuildUpdatesExternalPathCarriesTheOPENAS`
and the internal expectation of `checkBulkOPENUpdate` asserted the one-AS
path the RFC forbids; an independent `ze-test-judge` approved all three
changes on that ground. Scoped run: `internal/test/peer`, `internal/test/cli`
ok. Both `.ci` users of send-bulk run eBGP, so their bytes are unchanged.

## P-26: le-evidence-answers answers through its entry (2026-11-10)

`./le --name session test ui le-evidence-answers` was red at origin/main for
two reasons in turn. The test toolchain stub answered `go list std cmd` with
nothing, which stdpatch refuses since `c98d76f37f` (fixed in `6d089f4a60`).
Past that, the fixture's l2tp-ppp refusal block expected a partial verdict
(`peer`, `ze-namespace`, `proven` false), while `runL2TPPPP` answers a refused
run through `notReached` with no verdict since `cd3474d5d2`. The block now
asserts the exact refusal sentence on stderr and an empty JSON object;
approved by an independent `ze-test-judge` (the old expectation contradicted
the producer's documented contract).

| Leg | Break (Go overlay, `./le --name p26brk`) | Result |
| --- | --- | --- |
| dirty tree | `evidence.go`: `if len(report.Dirty) > 0 {` becomes `if false && ...` | FAIL 1.8s: "a dirty tree exited 0, want 1" |
| refused l2tp-ppp | `runL2TPPPP` reports the error and returns its partial report | FAIL 3.2s: "a refused run answered a verdict: [lac-interface lac-namespace local-address log-tail peer peer-address proven reason scenario ze-interface ze-namespace]" |
| restored | none | PASS 4.9s |

Both overlaid sources were unchanged against HEAD after the runs (`evw/`).

## The BGP batch path names every undelivered batch (2026-11-10)

The 2026-09-04 silent-fall-through row on YANG resolution also recorded
`onMessageBatchReceived` returning zero consumers before its debug line, so a
batch nobody took left no trace. It now names each case (no subscriber and no
monitor, unknown message type, server shutting down) through
`logBatchNotDelivered`, which checks the debug level first so the receive
path allocates nothing when debug is off. The instance has its own closed row.

| Carrier | Break | Red |
| --- | --- | --- |
| `TestOnMessageBatchReceivedLogsEveryUndeliveredBatch` (`internal/component/bgp/server`) | overlay deleting the no-subscriber `logBatchNotDelivered` call (`b4/`) | "log \"\" lacks \"level=DEBUG\""; restored PASS |

`internal/component/bgp/server` ok with the full tag set.

## Every daemon-stopping fixture declares it (2026-11-10)

`fixturedecl.StopsDaemon` (`383ab66db9`) tells the runner a fixture stops the
daemon itself, so the runner waits `selfStopGrace` before signaling a peerless
test; only two registrations declared it. 525 registration sites now do, and
the helpers that register a caller's driver (`registerFixture`,
`registerPassed`) pass `properties ...Property` on.
`TestEveryDaemonStoppingRegistrationDeclaresStopsDaemon` follows each
registration's driver through the package's functions, methods and variables
and refuses a missing, undue or dropped declaration;
`TestStopsDaemonWalkJudgesEveryShape` pins 17 shapes.

| Carrier | Break | Red |
| --- | --- | --- |
| `TestEveryDaemonStoppingRegistrationDeclaresStopsDaemon` | `StopsDaemon` removed from `Register("reload/live-stages", ...)`, in place because the guard parses source from disk (`sdwalk/`, bytes restored) | "1 registration(s) pass a driver that reaches \"request shutdown\" without declaring StopsDaemon" |

Suites the changed teardown reaches, run with the change and again with the
fixture package at HEAD through a Go overlay (verified: under it the new guard
test does not exist), produced the same reds both ways, so the change adds
none (`sdfunc/`, `sdbase/`): plugin 17 failed, reload 3 failed and 2 timed
out, ospf 8, static 1 timeout, flow-export 9, rsvpte 5, runner 4, vrrp 1;
isis, ldp, bfd, ospfv3, encode, ipsec and pppoe pass. Those reds belong to
other work.

## Reds observed overnight, transcribed from their logs (2026-11-10)

These walks ran at 07:24 to 07:28 through `./le job run label unit-pkg`, and
the session state file named their reds without this file recording them. Each
row is copied from its logs, under `tmp/session/2026-11-09-222002/scratch/`:
the break log shows the failure quoted below and the restored log shows the
package passing. A Go overlay names its replacement source beside the log. Two
breaks were edited in place and their diff was not kept, so for those the red
line alone names the state the break produced.

| P | Carrier | Break | Break log | Restored log and result |
| --- | --- | --- | --- | --- |
| P-11 qemu plan root | `TestRunBuildsBootstrapSetupAndSSHCommands` (`internal/le/test/qemu`) | Go overlay of `run.go` (`b6/p11-qemu-plan-root-src/`): `goversionpin.DeclaredRelease(r.Tree)` becomes `DeclaredRelease("../../../..")` | `b6/p11-qemu-plan-root-break.log` | `b6/p11-qemu-plan-root-restored.log`: `ok`, 0.044s |
| P-19 nightly verdict | `TestQEMUNightlyScheduleActionsCachesAndBudgets` (`internal/le/workflowcheck`) | In place: `continue-on-error: true` on the `needs-linux` job of `qemu-nightly.yml` | `b6/p19-nightly-verdict-break.log` | `b6/p19-nightly-verdict-restored.log`: `ok`, 0.042s |
| P-34 homepage hero | `TestHomeHeroDerivesFromTheManifest` (`internal/le/site`) | Go overlay of `home.go` (`b6/p34-hero-src/`): `html.EscapeString(hero.Title)` becomes the literal `"Ze in a terminal"` | `b6/p34-hero-break.log` | `b6/p34-hero-restored.log`: `ok`, 0.117s |
| P-34 `--jobs` | `TestTheRealCheckoutPassesAndWasRead` (`internal/le/cli/grammar`) | In place: `appliance kernel` parses `--jobs` without declaring it | `b6/p34-jobs-inplace-break.log` | `b6/p34-jobs-inplace-restored.log`: `ok`, 4.425s |
| P-40 exclusive group | `TestEditorSuiteNativeExclusive` (`internal/test/editorcase`) | Go overlay of `internal/test/cli/cmd_editor.go` (`p40-group/`): `record.ExclusiveGroup = test.Admission.ExclusiveGroup` becomes `record.RequiredCaps = test.Admission.RequiredCaps` with the group discarded | `p40-group/break.log` | `p40-group/green.log`: `ok`, 15.858s |

The failing lines, copied from each break log in table order:

```
run_test.go:428: the plan installs Go "1.27.3", want the "1.99.7" its go.mod declares
run_test.go:439: setup command misses "go1.99.7.linux-amd64.tar.gz"

workflowcheck_test.go:938: qemu-nightly.yml job "needs-linux" carries continue-on-error: true, so a failed run reports success

home_test.go:837: the homepage carries no <strong id="hero-demo-title">Fixture hero caption</strong>

cligrammar_test.go:64: this checkout fails the grammar gate:
  [F4] appliance kernel  (internal/appliance/cmd_kernel.go:181)
        flag --jobs is parsed but not declared -- completion offers what registry.RegisterCommandFlags holds, so this flag is invisible to the operator
  cli-grammar: FAILED (0 grammar, 0 flag-in-yang, 0 demo-launch, 1 flag-register)

--- FAIL: TestEditorSuiteNativeExclusive/success (5.22s)
    exclusive_native_test.go:42: same-group child entered before group admission
--- FAIL: TestEditorSuiteNativeExclusive/failure (5.17s)
    exclusive_native_test.go:42: same-group child entered before group admission
--- FAIL: TestEditorSuiteNativeExclusive/cancel (5.21s)
    exclusive_native_test.go:42: same-group child entered before group admission
```

The first `--jobs` walk, a Go overlay (`b6/p34-jobs-flag-src/`), stayed green
under the break (`b6/p34-jobs-flag-break.log`). The session state attributes that
to the gate parsing the source files on disk, which a Go overlay does not
change; that cause was not re-verified here. The overlay walk proves nothing,
and the in-place walk above replaces it.

## P-5 and P-30: two commit-tooling carriers repaired and walked (2026-11-10)

Both tests were red at HEAD, and both for a stale test, not a regressed
producer. `TestAFailedPublicationKeepsTheUnchangedCopy` picked the ref backend
with `git rev-parse --show-ref-format`, which the host's git 2.43 echoes back
with exit 0, so it planted a reftable lock in a files repository; it now
reads the backend from `.git/reftable` and fails on an unexpected stat error.
`TestEmptyAttestationBlockRefusesAnyPath` checked for `"$_ze_parent^{tree}"`,
which `renderEmptyPublish` stopped emitting in `8c64ad2d4a` (it seeds a private
index from the parent and commits `"$_ze_tree"`); it now asserts that seed and
write pair once and the commit of `"$_ze_tree"`, and its stray seeds from
`HEAD~1`. An independent `ze-test-judge` approved the second; the detector
does not flag the first.

| Carrier | Break (Go overlay of `internal/le/commit/script.go`, `cw/`) | Red | Restored |
| --- | --- | --- | --- |
| `TestAFailedPublicationKeepsTheUnchangedCopy` | the publish loop's `_ze_now=$(git rev-parse ...)` becomes `break`, so a refused swap reads as published | "the block reported success past a held branch lock" | PASS |
| `TestEmptyAttestationBlockRefusesAnyPath` | a staging step inserted between the empty block's `read-tree` and `write-tree` | "the empty block does not write its tree from an index seeded with its parent, once" | PASS |

## P-16 seeder confinement and P-39 explicit guest placement (2026-11-10)

`TestSeederEntryCannotReachOperatorStore` (`internal/le/session`) runs the
seeder entry beneath its outer guard (`seedRetainedEntry`, split out of
`seedStoreAfterEntry` with no behaviour change) with a recording child: the
owned case seeds only the session's own `bin/ze` and `etc/ze`; a foreign
owner, a session symlink, `etc/ze` or `bin/ze` symlinked to the operator's,
and each config-directory override spelling refuse by name, start no child
and leave the operator tree, foreign sessions and symlink targets unchanged.
`TestRecordLinuxCapabilityUnitInGuest` (`internal/le/rfc`) builds the
recorder's runner for the two GTSM units: with `kernel` the unit goes to the
guest with exactly that kernel and `-test.run '^<unit>$'`; without it the unit
stays on a Linux host.

| Carrier | Break (Go overlay, `c3/`) | Red | Restored |
| --- | --- | --- | --- |
| `TestSeederEntryCannotReachOperatorStore` | `seed_root.go` accepts a foreign owner | "refused scenario started ze child [... ze init --seed]", "seeder entry without its outer guard changed protected state" | PASS |
| `TestSeederEntryCannotReachOperatorStore` | `seed.go` ignores the config override (`configOverride(nil)`) | "refusal started 1 ze children: ze init --seed failed for .../etc/ze/database" | PASS |
| `TestRecordLinuxCapabilityUnitInGuest` | `unitNeedsGuest` ignores an explicit kernel | "explicit kernel placement refused: ...::TestGTSMTransmittedICMPErrorCarriesTTL255 runs on this host" (and the IPv6 unit) | PASS |

The symlink cases have no one-line break: removing the directory check leaves
`os.Root` refusing the escaping link, so they prove refusal and nonmutation
without a recorded red. P-39's guest runs themselves still need QEMU.

## P-1 engine steps and orphan peer blocks, P-6 obligations after publication (2026-11-10)

New carriers; the producers already refused, so each break reintroduces the
defect the spec names. Go overlays through the walk tool (`c1/`); every
restored run passed.

| Carrier | Break | Red |
| --- | --- | --- |
| `TestEngineStepUnknownKindRefused` (`internal/test/cli`; file, stdin and direct entries) | `UnmarshalEngineSteps` stops refusing an unknown kind | file and stdin: the output does not name "unknown kind 0" (the run proceeds to a hub connect-back instead) |
| same | `RunEngineSteps` stops refusing an unknown kind | direct: "missing: an unknown kind ran to success" |
| `TestUnusedPeerBlockRefused` (`internal/test/runner`) | the positive orphan peer check disabled | the orchestrated positive orphan is accepted (require.Error fails) |
| same | the negative orphan check disabled | ordinary and orchestrated negative orphans accepted |
| same | the legacy route starts the peer path for every record | legacy subtest fails |
| `TestObligationsFollowSuccessfulPublication` (`internal/le/commit`; invalid subject, invalid tag, failed publication, retry, foreign predecessor record) | a refused create allocates a tag first | "a refused create recorded under tmp/" |
| same | the publication prunes its approval before publishing | "a failed publication spent the approval" |

The P-1 engine carrier lives in `internal/test/cli`, because the file and
stdin entry (`CmdEngineSteps`) is there and `cli` imports `runner`.

## P-37: the lint input guard matches its producer, and refuses git-ignored inputs (2026-11-10)

Writing `TestLintInputGuardMatchesProducer` exposed a gap: `job.CheckLintInputs`
refused only selected inputs under `lintIgnores`, while the lint fingerprint
(`InputHash`) also leaves out every file git ignores. A real Go input `go list`
selects from a git-ignored tree with no nested `go.mod` passed the guard but
never reached the fingerprint, so an edit to it did not void a shared lint
verdict. `CheckLintInputs` now passes the selected canonical paths through
`git check-ignore -z --stdin` and refuses each one it names, saying why and
how to fix it; the lint fixtures gain `git init`. A real scoped lint of
`internal/le/job` and `internal/le/go/lint` ran with no refusal, so the live
checkout selects no ignored input.

| Carrier | Break (Go overlay, `p37w/`) | Red |
| --- | --- | --- |
| `TestLintInputGuardMatchesProducer` | `goList` passes no inputs to the guard | "lint admitted excluded real input backups/probe.go" |
| same | the lint fingerprint also ignores `live/` | "an edit to selected input live/live.go did not change the lint fingerprint" |
| `TestLintRefusesAGitIgnoredInput` | the check-ignore refusal skipped | "lint admitted git-ignored real input scratch/probe.go" |

Each restored run passed; `internal/le/go/lint` and `internal/le/job` ok.


## Recorded reds for existing carriers, batch of 2026-11-10

Each carrier existed with no recorded red. Each break is a Go overlay of the
named producer (the P-14 census walk edits its file in place because the
guard parses source from disk; bytes verified restored), run through the walk
tool; every one of the 47 breaks failed and every restored run passed
(`pw/<name>-break.log`, `pw/<name>-restored.log`). The red column is the
first failing assertion the break produced.

| P | Carrier | Broken producer | Red |
| --- | --- | --- | --- |
| P-1 | `TestBgpUnknownVerbFails` (`internal/test/cli`) | `internal/test/cli/cmd_bgp.go` | unknown suite verb returned success |
| P-14 | `TestEverySchemaResolvingCallerChecksTheResolveError` (`internal/component/config/yang`) | `internal/component/plugin/server/all_import_test.go` | 57 packages resolve the schema through 5 derived functions |
| P-14 | `TestThisBinaryLinksEveryModuleItsSchemaImports` (`internal/component/config/cli`) | `internal/component/bgp/yang/register.go` | this binary's schema does not resolve, so a module it imports is not linked; add the blank import of the package that registers it to all_import_test.go: resolve YANG mod |
| P-15 | `TestDirectSpecEditChecksWIP` (`internal/le/hookruntime`) | `internal/le/hookruntime/specwip.go` | direct edit = 0, found true, want 2: |
| P-15 | `TestSessionStartDebtLineNeverNamesVerify` (`internal/le/hookruntime`) | `internal/le/commit/push.go` | the debt warning "push debt: 1 refusal(s); ./le commit push refuses until they clear; run ./le verify changed to clear them\n  commit 72d214f carries a malformed Review-o |
| P-15 | `TestParallelRunnerVerifyModeEmitsBothGroupsAndReport` (`internal/test/runner`) | `internal/test/runner/parallel.go` | missing VERIFY FAILURE GROUP in output: |
| P-16 | `TestDelegatedRenameUsesCommitRoute` (`internal/le/hookruntime`) | `internal/le/hookruntime/bash.go` | git mv old.go new.go = 0, want 2: |
| P-17 | `TestTmpfsContentAndModeReachBothRoutes` (`internal/test/runner`) | `internal/test/runner/runner_exec.go` | Error:      	Should be true |
| P-18 | `TestInstallSecondSignalEndsWaitingEntry` (`internal/le/setup/docker/kernel`) | `internal/le/setup/docker/kernel/dockerkernel.go` | second interrupt was suppressed while the owned step ignored TERM |
| P-2 | `TestETBudgetRejectsNonpositiveAndOverflow` (`internal/component/cli/testing`) | `internal/component/cli/testing/runner.go` | Error:      	An error is expected but got nil. |
| P-2 | `TestETDimensionsReachScreens` (`internal/component/cli/testing`) | `internal/component/cli/testing/runner.go` | Error:      	Should be true |
| P-2 | `TestETWaitTimerExpiresAndRestoresConfiguration` (`internal/component/cli/testing`) | `internal/component/cli/testing/headless_wait.go` | Error:      	Should be true |
| P-20 | `TestArtifactCopyFailurePreservesPublishedBytes` (`internal/le/site`) | `internal/le/site/build.go` | failed publication removed its valid predecessor: open … no such file or directory |
| P-20 | `TestComparisonConvergencePresence` (`internal/perf/report`) | `internal/perf/result.go` | missing convergence ranked as zero |
| P-20 | `TestCompareCommandConvergencePresence` (`internal/perf/cli`) | `internal/perf/result.go` | missing convergence: exit 0, output "## \n\n/ DUT / Version / Convergence / +/- / Throughput / +/- / p99 / +/- / Withdrawal / +/- / Pass /\n/-----/---------/------------- |
| P-20 | `TestComparisonOutputsKeepLatestResultPerDUT` (`internal/perf/report`) | `internal/perf/report/markdown.go` | expected exactly one ze row, got 2 |
| P-20 | `TestCompareCommandRefusesLoss` (`internal/perf/cli`) | `internal/perf/result.go` | [… … exit = 0, want 1 |
| P-20 | `TestComparisonRefusesLossBeforeSelection` (`internal/perf/report`) | `internal/perf/result.go` | lossy raw row was ranked |
| P-22 | `TestSessionStateLabelsSharedCheckout` (`internal/le/session`) | `internal/le/session/summary.go` | whole-tree edits lack their attribution limit: |
| P-23 | `TestNotEnrolledWriterReaderAgreement` (`internal/le/rfc`) | `internal/le/rfc/meta.go` | not-enrolled documents entered counted set: map[iso-iec-10589:true] |
| P-24 | `TestWireCensusIncludesNonGoSpeakers` (`internal/le/spec`) | `internal/le/spec/mechanisms/census.go` | omitting the shell reader: Problem = "", want "wire `status.json` has a writer row and no reader row" |
| P-25 | `TestOwnedDocumentDisposition` (`internal/le/rfc`) | `internal/le/rfc/check_ratchets.go` | native retirement reader lost correction provenance for DRAFT-IETF-SIDROPS-8210BIS-5.12-2 |
| P-29 | `TestGeneratedReviewRechecksEveryCASAttempt` (`internal/le/commit`) | `internal/le/commit/script.go` | retry published an unreviewed prospective tree: |
| P-29 | `TestNativeReviewPublishesEarlierWholeAndHunkSnapshots` (`internal/le/commit`) | `internal/le/commit/review.go` | 1 reviewed file(s) changed after the review: internal/reviewed.sh |
| P-29 | `TestGeneratedReviewUsesOriginArtifact` (`internal/le/commit`) | `internal/le/commit/actions.go` | ambient clean artifact substituted for refused originating review: |
| P-29 | `TestNativeReviewPinsExecutableMode` (`internal/le/commit`) | `internal/le/commit/review.go` | 1 reviewed file(s) changed after the review: internal/reviewed.sh |
| P-29 | `TestExplicitReviewBlobRemovalAndMissingObject` (`internal/le/commit`) | `internal/le/spec/review.go` | 1 reviewed file(s) changed after the review: internal/reviewed.sh |
| P-3 | `TestPassedAssertionReportsCleanupFailure` (`internal/le/interoplab`) | `internal/le/interoplab/lab.go` | structured report = {"scenarios":[{"name":"cleanup-proof","passed":true}],"passed":1,"failed":0,"code":1}, want map[string]interface {}{"code":1, "failed":0, "passed":1,  |
| P-3 | `TestPeerLingerSurvivesStdinRouting` (`internal/test/runner`) | `internal/test/runner/runner_exec.go` | Error:      	An error is expected but got nil. |
| P-36 | `TestRunContextEndsTheWaitForASlot` (`internal/le/job`) | `internal/le/job/job.go` | RunContext kept waiting for a slot after its root ended |
| P-36 | `TestAStalledHolderIsBrokenOnItsSilence` (`internal/le/job`) | `internal/le/job/registry.go` | waiter never reported two observations of "has not grown for": [probe] waiting: quiet-holder running (pid 2636287, 0s elapsed); entry tmp/.ze-jobs/quiet-holder.2636287.jo |
| P-36 | `TestUnreadableParentIdentityRefusesWork` (`internal/le/job`) | `internal/le/job/job.go` | unreadable identity admitted work: code=0 report={Label:probe Command:[sh -c touch "$1" sh … Admission:claimed Tree:8c2e2f2c83b4f1ac93bc244811c1315e53069df481ebe926d9c3dc |
| P-38 | `TestRenamedCallersReachRegisteredActions` (`internal/le`) | `internal/le/le/retired/retired.go` | retired "verify status write" is renamed to "verify status recorded", which le verify status declares no action recorded |
| P-41 | `TestRFC7084TextIsCommitted` (`internal/le/rfc`) | `internal/le/rfc/check_baseline.go` | local-only source was accepted as committed evidence |
| P-5 | `TestAClosureLeavesNoSpecBehind` (`internal/le/commit`) | `internal/le/commit/script.go` | the closed spec is still on disk |
| P-5 | `TestARemovedDirectoryIsKeptAndTheScriptFinishes` (`internal/le/commit`) | `internal/le/commit/script.go` | a file under the removed directory was deleted: notes/a.txt |
| P-5 | `TestADivergentWorkingTreeCopySurvivesTheRemoval` (`internal/le/commit`) | `internal/le/commit/script.go` | the divergent copy was deleted: open … no such file or directory |
| P-5 | `TestAFailedPublicationKeepsTheUnchangedCopy` (`internal/le/commit`) | `internal/le/commit/script.go` | the block reported success past a held branch lock: |
| P-5 | `TestAModeOnlyDifferenceLeavesTheFile` (`internal/le/commit`) | `internal/le/commit/script.go` | a copy differing in mode only was deleted |
| P-5 | `TestARemovalDeletesTheWorkingTreeCopyItCommitted` (`internal/le/commit`) | `internal/le/commit/script.go` | the removed file is still on disk |
| P-5 | `TestTwoCreatesUnderOneTagKeepTheirOwnMessages` (`internal/le/commit`) | `internal/le/commit/script.go` | both creates answered one message path: tmp/commit-msg-bc247c70-shared-.txt |
| P-8 | `TestDaemonPathDemandsFunctionalProof` (`internal/le/hookruntime`) | `internal/le/hookruntime/specproof.go` | daemon spec = 0, want 2: ⚠ Spec: 4 warnings |
| P-8 | `TestSessionStartRendersNoDeferredArtifact` (`internal/le/hookruntime`) | `internal/le/hookruntime/postwrite.go` | the session start rendered plan/release/roadmap.md, which is deferred to the command that names it |
| P-8 | `TestDesignEvidenceNamesSubjectAndFreshness` (`internal/le/hookruntime`) | `internal/le/hookruntime/designevidence.go` | design gate = 0, found true, want 2: |
| P-8 | `TestHookVerdictBoundaries` (`internal/le/hookruntime`) | `internal/le/hookruntime/panic.go` | registered write check = 0, found true, want 2: |
| P-8 | `TestSessionStartWithinHarnessBudget` (`internal/le/hookruntime`) | `internal/le/hookruntime/lifecycle.go` | session start exceeded the harness budget: 6.032641331s |
| P-8 | `TestDesignEvidenceUsesObservedToolContent` (`internal/le/hookruntime`) | `internal/le/hookruntime/designevidence.go` | design gate = 0, found true, want 2: |

## P-17 quoted paths, P-13 nested chaos clocks, P-38 ipsec-mobike membership (2026-11-10)

`TestQuotedPathsReachGeneratedScript` (`internal/le/commit`) drives `Create`
and the generated script over a real repository for paths with spaces,
quotes, a backslash and non-ASCII, beside neighbours named as their pieces
and Git's quoted spelling: each reader returns exactly the raw path, the
published commit lists exactly it, neighbours keep their blobs and edits. It
found a defect: a `hunks` path holding a control character was refused only
after `CommitSession` had written session state under `tmp/`. `Create` now
validates `hunks` paths with the `file` and `remove` paths, before anything is
written (`normalizeHunkPaths`).

`TestDashboardNestedClockConsumers` and `TestChaosProducersReadNoWallClock`
(`internal/chaos/web`) cover the uptime stats, the panel grid's nested time
panels and panel content under a frozen clock, and refuse any wall-clock call
in the chaos web and report producers. The chaos producers already read only
the injected clock; no chaos PNG has a published producer. `ipsec-mobike` is
now named in `TestGuestEvidenceActionsAreNative`.

| Carrier | Break | Red |
| --- | --- | --- |
| `TestQuotedPathsReachGeneratedScript` | overlay: `hunks` paths not validated before the session is written (`hkw/`) | the four control-character `hunks` subtests: refusal "a path containing controls cannot be committed" does not name the control character |
| `TestDashboardNestedClockConsumers` | overlay: uptime from `time.Since` (`chaosw/`) | "render does not contain controlled value \"id=\\\"uptime\\\" data-start=\\\"20\\\" ...20s\"" |
| same | overlay: panel slots rendered at `time.Now()` | "render does not contain controlled value \"15s ago\"" |
| same | overlay: panel chaos timeline at `time.Now()` | "render does not contain controlled value ...stat-value\\\">20s" |
| `TestChaosProducersReadNoWallClock` | in place (the guard parses source; bytes restored): uptime from `time.Since` | "render.go:371:13: time.Since reads the wall clock; use the injected clock.Clock" |

Each restored run passed; `internal/le/commit` ok. The browser carrier
`TestBrowserScreenshotSettlesCSSTransition` could not run here: Chrome was
killed ("signal: killed") before the assertion, as in the P-17 theme proof.

## P-38 renamed actions page, `le help ai` no longer shadows the ai area, P-15 pattern selection (2026-11-10)

`TestRenamedActionsDispatchToTheirOwnPage` (`internal/le`) sends every
retired row's current line through `leroot.Dispatch` as `le help <line>` and
`le <line> --help`, and requires the action's own page with exit 0 (the help
paths never call a handler, so this is the side-effect-free dispatch proof).
It found a defect: `le help ai` was the agent-facing reference, so
`le help ai sync update` and every other `ai` action answered "help ai has no
section sync" with exit 2, against the owner rule that le's help covers every
command. `asksAIReference` now routes `le help ai <ai command>` to that
command's page (sections win; a registration spelled like a section is
refused at startup), and the refusal names both the sections and the ai
commands.

| Carrier | Break (Go overlay, `helpw/`) | Red |
| --- | --- | --- |
| `TestRenamedActionsDispatchToTheirOwnPage` | `le help ai <...>` always answered by the reference again | "le help ai sync update = exit 2, page:" (and the other ai lines) |
| `TestHelpAiPagesAnAiCommandsAction` (`internal/le/le/root`) | same | "le help ai help-page-probe show = exit 2, page:" |
| `TestHelpAiUnknownWordNamesSectionsAndAiCommands` | the refusal drops the ai command list | "the refusal does not name \"help-page-probe\"" |
| `TestRegistrationRefusesAnAiCommandSpelledLikeASection` | the registration check skipped | "\"ai commands probe\" was accepted, though `le help ai commands` is a section" |

P-15: `test/ui/functional-selection-contract.ci` runs `le test bgp plugin
--pattern selection-wanted` over a synthetic tree where two tests match and
one that must not run fails if it does. Breaks through an `le` built with the
overlay (`p15w/`): selection matching everything, FAIL "expected exit code 0,
got 1"; the pattern dropped by the bgp command, FAIL (the selected cases'
output missing). Restored and promoted: PASS.

## P-12 (a): second breaks for four special checkers (2026-11-10)

Each break is a Go overlay of Ze's own producer (no checker change), carried
into the cross-built DUT through an inherited `GOFLAGS`, with `le` itself
built under a separate name (`./le --name p12brk`). Clean runs used
`./le --name session`. Logs: `p12b2/<scenario>-{clean,break}.log`.

| Scenario | Second break | Red | Clean |
| --- | --- | --- | --- |
| `bgp-med-across-as-gobgp` | Ze strips its own MED toward external peers on both announce rails (`planBatchAttrs`, `buildRIBRouteUpdate`) | assertion 15: "GoBGP route 10.60.9.0/24 carries no Med at all, want 42" | pass 2m26s |
| `bgp-med-remove-configured-gobgp` | the configured removal ignores its match condition (`evaluateModify`) | assertion 7: "GoBGP route 10.61.1.0/24 carries no Med at all, want 100" (the unmatched control) | pass 1m37s |
| `bgp-rfc7999-blackhole-frr` | a covered route is discarded whatever community the session agreed (`blackholeRouteType`) | assertion 6: "the kernel holds a discard route for 10.200.0.1, which BIRD tagged on a session that agreed a different community, want it forwarded through a gateway" | pass 1m35s |
| `bgp-wellknown-noexport-frr` | NO_EXPORT suppressed toward every peer (`wellKnownAllowsEgress`) | assertion 6: BIRD never learns 10.10.0.0/24 ("birdc show route for 10.10.0.0/24 ... Network not found") | pass 1m3s |

The earlier assertions of each scenario stayed green under its break, so each
red is the second defect alone.

## Trim, argv capture, message allocation and the qemu verb constant (2026-11-10)

`trimSessions` applied its age floor to the session directory's own mtime,
which writing under `state/` or `scratch/` does not move; a harness session
whose id comes from the environment is judged dead by `session.judge`, so once
the directory passed a day its live proof and state paths were removed. Trim
now judges by the newest write in the tree. `TestCaptureIdentityRetainsLongSelectorsAndFreshStarts`
derived its expected argv from the producer's own splitter, so no splitter
break could redden it; its words are now literal. `TestPrepareAppendMessageIsolation`
scripts colliding message suffixes through a nonce seam and runs four real
creates under one tag, ordinary, ordinary, replace and append. Two test
changes approved by an independent `ze-test-judge`.

| Carrier | Break (Go overlay, `apw/`) | Red |
| --- | --- | --- |
| `TestTrimSessionsKeepsAnActiveHarnessOwnersPaths` (`internal/le/scratch`) | idleness from the directory's own mtime again | "... activeharness was removed while its session wrote within the last day" |
| `TestCaptureIdentityRetainsLongSelectorsAndFreshStarts` (`internal/le/test/stressrepro`, P-21) | `shellWords` splits on whitespace | "capture argv [... \"'one\" \"selector\" \"with\" \"spaces'\"], want [... \"one selector with spaces\"]" |
| `TestPrepareAppendMessageIsolation` (`internal/le/commit`, P-5) | message allocation without `O_EXCL` | "other answered message tmp/commit-msg-...-shared-000000.txt, which an earlier preparation holds" |
| same | allocation truncates an existing message | same refusal, caught when the reused name is answered |
| same | the same-tag message name drops its nonce | "a second create under the tag could not allocate its own message: cannot allocate an unused commit message path" |

Each restored run passed; `internal/le/scratch`, `internal/le/test/stressrepro`,
`internal/le/test/qemu` and `internal/le/commit` ok. The qemu stress action
now names its verb through `doesRun` (journal bulk-rename-corruption 2026-10-27).


## Recorded reds for existing carriers, second batch of 2026-11-10

Forty-three more breaks, prepared from the strict re-audit's list of members
with a carrier and no recorded red. Each is a Go overlay of the named producer
(in place where marked: a guard that parses its source, or a non-Go data file;
bytes verified restored), run through the walk tool; every break failed on
the carrier's own assertion and every restored run passed (`ta/<name>-break.log`,
`ta/<name>-restored.log`). Three P-9 breaks move a terminal gate after the
write it guards, so the carrier's "changed files or directories" check is
what goes red.

| P | Carrier | Broken producer | Red |
| --- | --- | --- | --- |
| P-1 | `TestParseCIRefusesUnknownDirective` (`internal/test/runner`) | `internal/test/runner/parsing.go` | directive "expect=stdout:regex=ze [0-9]" parsed without error; it must be refused |
| P-1 | `TestCIMustFailFixturesAllFail` (`internal/test/runner`) | `internal/test/runner/record_parse.go` | unknown-directive.ci "failed for a reason it does not name; a must-fail fixture that goes red for a new reason asserts nothing" |
| P-2 | `(TestETWaitTimerExpiresAndRestoresConfiguration|TestETWaitTimerDrainAppliesRealPing)` (`internal/component/cli/testing`) | `internal/component/cli/testing/headless.go` | Error:      	Should be true |
| P-2 | `TestEditorParentBlockedIO` (`internal/test/editorcase`) | `internal/test/editorcase/parent.go` | child survived result: <nil> |
| P-2 | `TestWBWaitLoadRefusesNonsettling` (`internal/component/web/testing`) | `internal/component/web/testing/runner.go` | nonsettling state did not fail at deadline: <nil> |
| P-2 | `TestWBCaseKeepsExecutionAndCleanupFailures` (`internal/component/web/testing`) | `internal/component/web/testing/runner.go` | result "browser session \"owned-both-errors\" cleanup incomplete: exit status 13" lost "option=timeout" |
| P-2 | `TestWBCaseDeadlineBoundaryOutcomes` (`internal/component/web/testing`) | `internal/component/web/testing/runner.go` | canceled case "": &{Passed:true Error: Skipped:false SkipReason: Steps:[]} |
| P-2 | `TestWBCaseDeadlineBoundaryOutcomes` (`internal/component/web/testing`) | `internal/component/web/testing/runner.go` | canceled case "action=wait:ms=1\n": &{Passed:false Error:line 1: action wait: context canceled Skipped:false SkipReason: Steps:[{Step:1 Line:1 Kind:action Assert:wait Pas |
| P-3 | `TestRunnerOwnedReturnPaths` (`internal/test/runner`) | `internal/test/runner/runner_exec.go` | child 797611 not reaped: wait4=0, <nil> |
| P-4 | `TestRefuseWrongBuildNameGuardsANamedSession` (`cmd/ze`) | `cmd/ze/le_build_name.go` | refuseWrongBuildName() = 0, want 2 (stderr "") |
| P-6 | `TestObligationsFollowSuccessfulPublication` (`internal/le/commit`) | `internal/le/commit/owed.go` | with only the retired shard: refusals [retired shard: plan/verification-debt/5184512c.md], want none |
| P-7 | `TestReclaimDirectorylessOwnerAndInterruptedRemoval` (`internal/le/verify`) | `internal/le/verify/cleanup.go` | owned abandoned artifact remains: … <nil> |
| P-7 | `TestReclaimDirectorylessOwnerAndInterruptedRemoval` (`internal/le/verify`) | `internal/le/verify/cleanup.go` | reclaim failed: [{Operation:sweep interrupted: git worktree remove Message:git worktree remove exited 128: fatal: '… is not a working tree}] |
| P-7 | `TestReclaimRefusesUnknownOwnerAndPreservesLiveOwner` (`internal/le/verify`) | `internal/le/verify/cleanup.go` | reclaimed unowned or live resource: {Removed:[… Preserved:[] Diagnostics:[verify-worktree: swept orphaned preserved, which git no longer reports as a worktree root] Failu |
| P-7 | `TestReclaimRefusesUnknownOwnerAndPreservesLiveOwner` (`internal/le/verify`) | `internal/le/verify/cleanup.go` | reclaimed unowned or live resource: {Removed:[… Preserved:[] Diagnostics:[verify-worktree: swept orphaned preserved, which git no longer reports as a worktree root] Failu |
| P-7 | `TestReclaimRefusesUnknownOwnerAndPreservesLiveOwner` (`internal/le/verify`) | `internal/le/verify/cleanup.go` | resource did not survive: … lstat … no such file or directory |
| P-7 | `TestReclaimRemovesLockedDirectorylessRegistration` (`internal/le/verify`) | `internal/le/verify/cleanup.go` | owned locked reclamation failed: {Action:reclaim Commit: Worktree: Code:1 Kept:false Swept:[] Preserved:[] Diagnostics:[reclaim worktrees: unregister directoryless worktr |
| P-7 | `TestReclaimPreservesUnownedRegistrations` (`internal/le/verify`) | `internal/le/verify/cleanup.go` | reclamation changed unowned registration: before="… after="" err=open … no such file or directory |
| P-9 | `TestOwnerRulingApprovalTerminalBoundary` (`internal/le/rfc`) | `internal/le/rfc/approve.go` | owner ruling answered <nil>, want terminal refusal |
| P-9 | `TestOwnerRulingApprovalTerminalBoundary` (`internal/le/rfc`) | `internal/le/rfc/approve.go` | refused owner ruling changed files or directories |
| P-9 | `TestCommitAuthorizationTerminalBoundary` (`internal/le/commit`) | `internal/le/commit/prepare.go` | attest answered <nil>, want terminal refusal |
| P-9 | `TestCommitAuthorizationTerminalBoundary` (`internal/le/commit`) | `internal/le/commit/prepare.go` | refused authorization changed files or directories |
| P-9 | `TestCommitAuthorizationTerminalBoundary` (`internal/le/commit`) | `internal/le/commit/push.go` | terminal refusal exit = 0, want 2 |
| P-9 | `TestCommitAuthorizationTerminalBoundary` (`internal/le/commit`) | `internal/le/commit/push.go` | refused authorization changed files or directories |
| P-9 | `TestPreparedPushScriptRemainsNoninteractive` (`internal/le/commit`) | `internal/le/commit/push.go` | prepared script under pipes: exit status 2 |
| P-9 | `TestOwnerReviewTerminalBoundary` (`internal/le/spec`) | `internal/le/spec/review.go` | owner review answered <nil>, want terminal refusal |
| P-9 | `TestOwnerReviewTerminalBoundary` (`internal/le/spec`) | `internal/le/spec/review.go` | refused owner review changed files or directories |
| P-12 | `TestRouteJSONRequiresPinnedSchema` (`internal/le/interoplab/bgp`) | `internal/le/interoplab/bgp/check_engine.go` | route observation accepted=true, want false: <nil>; answer {"vrfId":0,"vrfName":"other","tableVersion":0,"routerId":"172.30.0.3","routes":{}} |
| P-18 | `TestInstallPlanProgress` (`internal/le/setup/docker/kernel`) | `internal/le/setup/docker/kernel/dockerkernel.go` | diagnostic lacks truthful completed prefix "Completed install steps (3/8):": |
| P-18 | `TestInstallPlanProgress` (`internal/le/setup/docker/kernel`) | `internal/le/setup/docker/kernel/dockerkernel.go` | reboot-sensitive diagnostic lacks "Do not reboot": setup docker kernel: install the kernel image: … -test.run=^TestInstallPlanProgress$ -- complete 0 |
| P-20 | `TestComparisonRefusesLossBeforeSelection` (`internal/perf/report`) | `internal/perf/report/trend.go` | lossy raw row was ranked |
| P-20 | `TestTrackCommandValidatesBeforeLast` (`internal/perf/cli`) | `internal/perf/cli/cmd_track.go` | --md exit = 0, want 1 |
| P-25 | `TestOwnedDocumentDisposition` (`internal/le/rfc`) | `standards/rfc/short/rfc8247.md` (in place) | Digital Signature method 14 must remain an optional SHOULD row |
| P-25 | `TestOwnedDocumentDisposition` (`internal/le/rfc`) | `internal/le/rfc/meta.go` | unlisted document rfc5080 entered the counted population |
| P-29 | `TestApplyRefusesZeroContextPatch` (`internal/le/commit/hunks`) | `internal/le/commit/hunks/hunks.go` | a -U0 type change to a symlink, whose new side adds to an empty file: hunks link: the patch … has a hunk (@@ -0,0 +1 @@) with no context line after its change, so git can |
| P-30 | `TestPreparedApprovalPublicationRefusesARewrittenTarget` (`internal/le/commit`) | `internal/le/commit/rfcchange.go` | prepared script published a target outside its actual parent history: [ebf104b] publish exact judge approval |
| P-30 | `TestPreparedApprovalPublicationCannotSpendAnAlreadyPublishedTarget` (`internal/le/commit`) | `internal/le/commit/rfcchange.go` | second prepared script spent the already-published target: [37335cb] publish exact judge approval |
| P-33 | `TestNoFixtureAppendsAConfigRootOntoTheInheritedEnvironment` (`internal/test/fixture`) | `internal/test/fixture/register_storage_history.go` (in place) | register_storage_history.go:305:35: append(os.Environ(), ze_config_dir...) sets the config root beside the inherited dotted one: use daemonRootEnvironment or daemonEnviro |
| P-33 | `TestPersistenceFixturesUseOneEffectiveStore` (`internal/test/fixture`) | `internal/test/fixture/daemon_store.go` | ZE_TEST_STORAGE=memory: err = <nil>, want a refusal naming option=storage:value=disk |
| P-34 | `TestPartialHealthExplainsScopedEvidence` (`internal/le/test/health`) | `internal/le/test/health/collect_rfc.go` | tab, nonbreaking-space, next-line and em-space: "annotation split {} sums to 0, but the model's annotated count sums to 1 ..." |
| P-36 | `TestAWaiterPreservesOldForeignReceipts` (`internal/le/job`) | `internal/le/job/registry.go` | foreign file did not survive: … open … no such file or directory |
| P-38 | `TestGuestEvidenceActionsAreNative` (`internal/le/test/qemu`) | `internal/le/test/qemu/actions.go` | missing guest action ipsec-mobike |
| P-40 | `TestSharedResourceGrammar` (`internal/test/runner`) | `internal/test/runner/record_parse_option.go` | skip does not name missing capability: |

## P-14 and the lint rows: scoped greens (2026-11-10)

`./le go lint run scope "./internal/component/l2tp/..."` reported 0 issues on
every flavor (`lint-l2tp.log`), the green half of P-14's l2tp member; earlier
today the site package's historical goconst members (2026-08-30) and every
retained L3 to L8 member were absent from their scoped runs ("P-26" batch
logs `lint-L*.log`). The red half of a fixed lint member waits on the owner's
ruling on how it is proved: golangci-lint reads files from disk, so no Go
overlay reaches it, and an in-place edit of shared source is banned.

## Functional carriers walked through an overlaid le (2026-11-10)

Each break is a Go overlay passed as `GOFLAGS` to `./le --name tierbbrk`,
which builds that `le` and the runner's isolated `ze` and `le` with it; the
restored run is the same command without it (`tbw/`, `ja/`). Every carrier
passed at HEAD first.

| P | Carrier | Break | Red | Restored |
| --- | --- | --- | --- | --- |
| P-11 | `plugin/path-asn-filter-export-reject`, `plugin/redistribute-export-modify` | the wait-file consumer waits on a marker the producer never writes | seq=3 `plugin/wait-file`: "foreground helper did not exit within 10s" | PASS |
| P-11, P-33 | `plugin/storage-bfd-restart` | `option=storage:value=disk` exports the memory store to the daemon | "first run never persisted a sequence: gave up after 14s" | PASS 1.7s (a first restored run failed once on "first run did not reach 'bfd plugin running'"; not investigated, and the rerun passed) |
| P-11 | `ui/le-qemu-run-answers` | the fixture's stand-in go.mod loses its `go` line | the fixture's "qemu run exited 1" (stdpatch refuses the stand-in patch's toolchain) | PASS |
| P-19 | `ui/le-discovery-answers` | doc wiring reads working-tree paths instead of the committed range | "doc-wiring discovered the wrong changed files" | PASS |
| P-26 | `ui/le-docvalid-answers` | the drift needle no longer matches | "drifted claim answered exit 0, stderr \"\", issues []" | PASS |
| P-26 | `ui/le-job-admits` | a follower may not attach (`MayAttach` false) | "the command ran twice: the follower ran its own copy" | PASS |
| P-34 | `ui/le-rules-answers` | `render-update` writes the old rule back | "render-update wrote the wrong rule" | PASS |

`ui/le-job-admits` now uses an attach rendezvous instead of a 3-second blind
overlap: the holder blocks on its stdin, the driver releases it once the
follower prints the attach banner, with a 30s bound; it passes in 0.7s (4.9s
before). Both the `MayAttach` break and a holder that no longer waits for its
release go red with "the command ran twice". Not proved: the P-4
`ui/conf-watchdog-executable-identity` break on `runningLE` stayed green (the
case does not reach that function), and the launcher carriers need an
in-place edit of the shared root `ze` script.

## P-4 conf-watchdog identity, OSPF stub/NSSA reliability, the le-rules-answers lead (2026-11-10)

P-4: the only `le` `ui/conf-watchdog-executable-identity` starts is the
ExaBGP server peer, which `startExaBGPServer` (`internal/test/cli/cmd_exabgp.go`)
starts from `os.Executable()`. An overlay resolving it from the ambient PATH
instead (`tbw/watchdog2-*`) runs the decoy `le` first on PATH: FAIL
"registered conf-watchdog failed through .../renamed-watchdog-runner";
restored PASS. The earlier break of `runningLE` stayed green because this case
never runs a bare `le` from the daemon's PATH (its watchdog is the Python
script through the ExaBGP bridge), so `runningLE` still needs a case whose
config forks `le`.

P-12: `ospf-stub-nssa-frr` passed three runs in a row (3m10s, 3m11s, 2m29s;
`nssa/`), so the earlier 2 of 3 was not repeated.

`package-red-not-reproduced` 2026-10-27 (le-rules-answers): the lead that the
fixture's exact-name `ZE_REPO_ROOT` removal (before `738bd725a4`) let a dotted
`ze.repo.root` override the stand-in root was tested by restoring that removal
by overlay and running with `ze.repo.root` set to the real checkout: PASS
38.4s (`rulesrepro/`). The lead does not reproduce the historical red, whose
cause stays unknown.

## P-39 guest re-records and the harnesstool namespace panic (2026-11-10)

P-39: both GTSM units were re-recorded through today's recorder, which places
a unit named with `kernel` in the guest (`TestRecordLinuxCapabilityUnitInGuest`),
on the docker-host runtime kernel `7.3-runtime-amd64-runtime-docker-a9caebdd-0d1d6496`
(`./le rfc record id RFC5082-3-2 polarity positive unit ... route mutant
report gtsm-hoplimit-zero.json mutant internal/component/gtsm/route_linux.go:96:2#1
kernel <runtime vmlinuz>`, break written by hand: `route.Hoplimit = int(p.HopLimit)`
becomes `route.Hoplimit = 0`). In the guest,
`TestGTSMTransmittedICMPErrorCarriesTTL255` passed clean (2.00s) and failed
broken (1.95s); `TestGTSMTransmittedICMPv6ErrorCarriesHopLimit255` passed
clean (1.80s) and failed broken (1.24s) (`p39-gtsm4.log`, `p39-gtsm6.log`).
`standards/rfc/discrimination/rfc5082/RFC5082-3-2.json` rewrote byte-identical, as the
recorded sources are unchanged since `e4bfeb7789`.

`package-red-not-reproduced` 2026-10-27 (harnesstool): the red at the time was
`b209677569` registering the `setup docker` namespace after `93e3bfbfbd` gave
`harnesstool_test.go` its blank imports without `setup/docker`; `6136c58149`
added the import. Overlay dropping that import (`htw/`): panic "BUG: le
namespace \"setup docker\" has no summary"; restored `ok`.

## The walk tool leaves the tree untouched; October naming debts settled (2026-11-10)

`mutating-a-guard-runs-the-unguarded-path` 2026-08-31 (P-16): the forced-RED
walk is replaced by `./le test redwalk check`, which compiles a break through a
Go overlay staged in session scratch. `TestRedwalkLeavesTheTreeUntouched`
(`internal/le/test/redwalk`) hashes every file outside `tmp/` before, during
and after a walk. Walked on itself through the tool, with a break making
`walk.check` write each break file into the tree: FAIL "while the broken run
ran pkg/a.go changed" and "after the walk pkg/a.go changed", clean PASS; the
shared `internal/le/test/redwalk/verdict.go` hashed identical before and
after (`redwalk-self.log`). `test/ui/le-test-redwalk.ci` drives the same entry
to a real overlay red.

`test-type-not-backfilled` 2026-10-06: the nine debts reconstructed in "Bounded
October naming reconstruction" are settled at HEAD (five naming markers, two
native renames whose records follow the new paths, two probes no longer test
files). `./le rfc check` (`rfccheck.log`) names none of them; its one naming
finding is a different file, `internal/component/ike/engine/rfc7296_certreq_test.go`,
which another session's IKE work committed in `83a985dce0` and which is that
work's to settle.

## P-35: the DNS resolver test change judged (2026-11-10)

`52f85b136a` changed `TestResolverLeavesSystemNameServers`
(`internal/plugins/dnsresolver/disabled_test.go`) by seeding `resolv.conf`
before `Configure`, and landed without a judge's verdict. An independent
`ze-test-judge` approved it under clause (a): on Linux `Configure` still
overwrites the seed (a new path leaves `r.written` false, so `flush` writes
`nameserver 192.0.2.53`), so `fileBefore` holds the same ze-written bytes and
every assertion is kept over the same inputs; off Linux, where the writer is a
no-op, the test now reaches its assertions instead of failing on a missing
file. The verdict is recorded through the approval route; the change itself is
already in history, so no commit carries its trailer.

## P-18: an interrupted `ze appliance kernel` removes the containers it started (2026-11-10)

`TestKernelCommandInterruptRemovesOwnedContainers` (`internal/appliance`)
runs `runKernel`, the real `ze appliance kernel` handler, through its
`signal.NotifyContext` stop route and the real `kernelbuilder.Build` against
the local Docker daemon, with the builder image retagged to a unique tag over
a cached `alpine:3.24.3` (`KERNEL_CONTAINER_PROOF_IMAGE`; it skips without it)
and the space policy pinned off. It sends itself SIGINT once the worker's
heartbeat appears and requires exit 1, no "kernel ready", "the kernel build
was canceled", the worker joined before the ownership repair, no container
of the unique image left, and a foreign sentinel still running. It is a Go
test rather than a `.ci` because a `.ci` could only drive the shipped binary,
which forces the shared `ze-kernel-builder` image and the live 40G space
guard.

| Break (Go overlay, `kcw/`) | Red | Restored |
| --- | --- | --- |
| `runContainer` returns on a cancelled context before removing the owned container | "ownership repair did not observe a joined worker", "owned container survived the command's verdict" | PASS |
| `defaultKernelBuild` loses its stop route (`context.WithCancel` instead of `signal.NotifyContext`) | "interrupt did not stop `ze appliance kernel` within 20s" | PASS |

Clean: PASS 44.6s, beside `TestKernelContainerCancellationJoinsBeforeRepair`
PASS 45.0s. No container or root-owned file remained after the runs.

## P-18: native-entry cancellation observed for catalog and l2tp-scale (2026-11-10)

Observer scripts (job scratch `p18obs/`, run from the main thread) start each
entry under a child subreaper above `setsid -w`, wait for a phase's READY
marker in the producer's own output or argv, snapshot every process in the
entry's session, send SIGINT to the entry's `le` alone, and report exit code,
time to exit, owned processes still alive at exit and 2s later (by pid and
start time), processes that outlived `le` (reaped by the subreaper), whether
a foreign sentinel survived and whether a later phase began. A phase with an
empty snapshot is an observer error, never green. The break runs use an `le`
built under its own name with a Go overlay that leaks the route's child on
SIGINT. Run directories: `p18obs/<route>/<phase>-<time>/`.

| Route, phase | Clean | Break | Red |
| --- | --- | --- | --- |
| `./le doc yang-contract doc-drift`, build (the daemon compile into `ze-catalog-daemon-N/ze`) | exit 1, leaks 0, orphans 0, foreign alive, no later phase | the daemon compile started outside the owner and abandoned on cancel | leaks 2 (the abandoned compile) |
| same, running (`ze help command --json`, held with SIGSTOP) | exit 1, held daemon killed by its owner before `le` exited, orphans 0 | the owner's `Cancel` a no-op | held daemon outlived `le`, orphans 1 |
| `./le test deployment l2tp-scale`, startup (`bin/ze -`) | exit 1, leaks 0, foreign alive, no later phase | ze started without context or stop | a later phase began after the interrupt |

The l2tp-scale running phase cannot be observed yet: every scenario fails at
start on this host because the harness's ze opens the operator's
`etc/ze/database.zefs` (a defect being fixed). The first observer version read
its process snapshots with the wrong field separator and recorded nothing, so
its earlier greens were void and are not recorded.

| Route, phase | Clean | Break | Red |
| --- | --- | --- | --- |
| `./le test qemu docker-lab`, build (the guest ze compile into `tmp/qemu/linux-<arch>/ze`) | exit 1, leaks 0, orphans 0, foreign alive, no later phase | (not broken) | |
| same, startup (QEMU booting the docker-host image) | exit 1, leaks 0, orphans 0, no later phase | the VM started with only `Setpgid` and its stop no longer stops it | leaks 1 (the QEMU process) |
| same, running (the guest's `le setup docker kernel check`) | exit 1 in 6s, leaks 0, orphans 0 | same | leaks 1 (the QEMU process), exit 5s |

(docker-lab rows of the P-18 native-entry observation, 2026-11-10. The
admission phase, which needs a deliberately occupied VM slot, is recorded in
"P-18: root routes and the docker-lab admission queue observed". No QEMU
process remained after the runs.)

| Route, phase | Clean | Break | Red |
| --- | --- | --- | --- |
| `./le test qemu vpp-hugepages`, build (the host ze compile) | exit 1, leaks 0, orphans 0, foreign alive | the host ze compile started outside the owner and abandoned on cancel | leaks 2 |
| same, image (`ze appliance build`) | exit 1, leaks 0, no new container left | (not broken) | |
| same, startup (QEMU booting the appliance) | exit 1, leaks 0, orphans 0 | (not broken) | |
| same, running | unobserved: the run finished and passed before its READY marker appeared | | |

(hugepages rows of the P-18 native-entry observation, 2026-11-10; no QEMU
process remained.)

| Route, phase | Clean | Break | Red |
| --- | --- | --- | --- |
| `./le test deployment l2tp-scale`, running (the simulator `le test scale l2tp --target 127.0.0.1:...`) | exit 1, leaks 0, orphans 0, foreign alive, no later phase | ze started without context or stop | leaks 4, a later scenario began after the interrupt |

(l2tp-scale running row, observable once `cb839bbd70` gave each scenario its
own store; the clean leg needs the launcher's build of that commit. The
scenarios themselves report real shortfalls on this host, for example
"2k-sessions: tunnels: 0/10", which is the route's own measurement, not a
cancellation result.)

## P-18: root routes and the docker-lab admission queue observed (2026-11-10)

The same observers, extended for the two routes that need Linux root and for a
deliberately held VM slot (owner decision 6). A root route runs an `le` built
under its own name as the invoking user and started through `sudo -n`. SIGINT
goes to the root `le` process. A foreign network namespace and a dummy link
must survive each phase. Every file that becomes root-owned under the checkout
or the user's cache is chowned back after the phase, and the result is
reported as `rootleft`. The breaks start the route's child outside the shared
process owner and never join it (l2tp-ppp: ze; gokrazy: QEMU). The admission
break makes the slot wait use `context.Background()` for its claim and its
pause, so the wait ignores the caller.

| Route, phase | Clean | Break | Red |
| --- | --- | --- | --- |
| `./le test deployment l2tp-ppp` (root), startup | exit 1, leaks 0, orphans 0, foreign netns and link alive, rootleft 0 | ze started outside the owner, never joined | leaks 3 |
| same, running | exit 1, leaks 0, orphans 0, rootleft 0 | same | leaks 3, orphans 1 |
| `./le test deployment gokrazy-l2tp-ppp` (root), startup | exit 1 in 1s, leaks 0, orphans 0, rootleft 0 | QEMU started outside the owner, never joined | leaks 3, exit 44s |
| same, running | exit 1 in 1s, leaks 0, orphans 0, rootleft 0 | same | leaks 3, exit 60s |
| `./le test qemu docker-lab`, admission (queued behind an observer-held slot) | exit 1 at once, the stop note printed, claim released, holder released, leaks 0 | the slot wait ignores cancellation | no exit until the observer's timeout (29s), no stop note, leaks 1 |

Each route needed one finding resolved first:
- **gokrazy-l2tp-ppp:** the route refused the runtime kernel it had just
  built: "carries release(s) 7.3.0-ze, not the pinned kernel version 7.3".
  Fixed in `f0ad6203a0`: a two-component pin names release x.y.0, in both the
  proof's check and the docker kernel install.
- **The first gokrazy observer:** it passed the user's Go module cache to the
  root run. The image build resolves offline from `gokrazy/modcache` only when <!-- doc-links: ignore (the module cache as it stood at this run; it is third_party/gokrazy/modcache since) -->
  `GOMODCACHE` is unset, so `go get` of `cmd/heartbeat` failed. That was an <!-- doc-links: ignore (a package path given to go get, not a path in this repository) -->
  observer defect, not le's, and the observer no longer sets it.
- **The l2tp-ppp warm-up:** the warm-up pass ran while the patched toolchain
  compiled as root, and once reported "ze L2TP listener did not start". A
  direct root run of the route afterwards passed end to end: PPP, the dataplane
  ping, the route inject and a clean teardown.

The root runs wrote the patched toolchain (13438 files) and image build trees
into the user's cache and the checkout, and every file was chowned back. The
first l2tp-ppp phase also handed back 161 root-owned files that an earlier root
run left under `bin/le-orchestration` and `etc/ze/crash/.pending`. Run
directories: `p18obs/{l2tp-ppp,gokrazy-l2tp-ppp,docker-lab}/`.

## P-13: a capture waits out CSS transitions (2026-11-10)

`TestBrowserScreenshotSettlesCSSTransition` (`internal/component/web/testing`,
integration tag, real Chromium through agent-browser) starts a 1200ms
background-color transition from red to lime and captures; the pixel at
(100,100) must be exactly lime. Clean PASS 8.0s. Break (Go overlay of
`capture.go`): `captureReadyExpr` no longer waits for running finite
animations: FAIL "captured inside the CSS transition: R=38293 G=27242 B=0, want
the settled lime"; restored PASS (`capw/`). This is the mechanism the
2026-08-24 poster row suspected; the earlier "signal: killed" runs here were
the test's 30s budget expiring under heavy host load, not a browser fault (a
cold agent-browser start takes 3.4s).

## P-17 activity theme and P-19 web-config journey, on a working browser (2026-11-10)

`TestActivityStyleUsesTheme` (`internal/le/site`, integration tag): PASS 8.2s.
Break (overlay of `activitystyle.go`): the light-only literals `719171fbc9`
replaced put back in `activityStyle`: FAIL "light card = rgba(255, 255, 255,
0.74), theme surface rgb(255, 255, 255)", "light panel ...", "light ink =
rgb(9, 17, 29), theme text rgb(23, 50, 71)".

`test/web/recorded-config-save.wb` (`./le --name session test web 74`), the
one authored journey validation and recording share since `553f9543af`: PASS
42.3s. Break (overlay of the generated `component_diff_modal_templ.go`,
reaching the daemon the web suite builds): the diff modal's Confirm Commit no
longer posts, a break the retired Basic-auth validator could not see: FAIL
78.6s, the `wait-until` on "Review changes (0)" exceeding the case deadline;
restored PASS 42.7s. The in-page clearing of the commit bar after Confirm,
the 2026-08-18 row's symptom, is not yet asserted, because the grammar's only
wait reloads the page.

## P-19: the commit bar clears in the page (2026-11-10)

The `.wb` grammar's only wait, `wait-until:path=`, re-opens a page, so no
journey could see an in-page out-of-band swap. `action=wait-html:not-contains=`
and `:contains=` now poll the current page's DOM without navigating, bounded
by the step and case deadlines, and refuse a malformed condition by name.
`test/web/recorded-config-save.wb` asserts with it, right after Confirm
Commit, that the commit bar is no longer visible: PASS 46.4s, so the
2026-08-18 symptom does not reproduce at HEAD.

| Carrier | Break | Red |
| --- | --- | --- |
| `TestBrowserWaitHTMLPollsInPlace` (integration, real browser; each URL served once and the page's load mark unchanged) | the wait passes without judging the page | "wait-html passed on a bar that never clears" |
| `TestWaitHTMLRefusesMalformedCondition` | (grammar refusal; seven malformed lines) | PASS |
| `test/web/recorded-config-save.wb` | overlay of `handler_config_commit.go`: the commit response no longer writes the out-of-band bar | "line 43: action wait-html: current page still contains \"commit-bar visible\"" (78.5s); restored PASS |

## Fixed lint members proved red in place (2026-11-10)

The linter reads files from disk, so a Go overlay cannot reintroduce a lint
finding. Following this file's walk-method lessons for guards that read their
source, one retained member of each open lint row was reintroduced in place,
the scoped lint run, and the file restored from a saved copy with its hash
verified (all four files byte-identical to HEAD afterwards; `lintred/`). With
today's scoped lints showing every retained member absent, each row has its
red and its green.

| Row | Member reintroduced | Red (scoped lint) |
| --- | --- | --- |
| lint-contract-not-applied, `043c682d24` (D) | the `signalling` spelling in `internal/le/interoplab/bgp/check_delayopen_test.go` | "check_delayopen_test.go:473:33: `signalling` is a misspelling of `signaling` (misspell)" |
| lint-contract-not-applied, `2f36373081` (C) | the if/else chain in `internal/test/runner/exclusive_lease_test.go` | "exclusive_lease_test.go:292:3: ifElseChain: rewrite if-else to switch statement (gocritic)" |
| lint-contract-not-applied, `e6474aa200` (B) | the unchecked assertion in `internal/plugins/log/cmd/handlers_test.go` | "handlers_test.go:339:2: Error return value is not checked (errcheck)" |
| gate-red-where-nothing-blocks-on-it, 2026-08-30 site goconst (`c630cf08b6`) | a third `tmp` literal in `internal/le/site/seo.go` | "seo.go:58:15: string `tmp` has 3 occurrences, make it a constant (goconst)" |

## The root launchers exec their binary (2026-11-10)

`TestRootLaunchersExecExistingBinaryWithoutRebuild` and
`TestRootLaunchersArePOSIXShellWithoutPython` (`cmd/ze`) read the root `ze`
and `le` scripts themselves, so a break must edit them in place: each was
changed for the length of one test-binary run and restored from a saved copy
with its hash checked (both byte-identical to HEAD; `launch/`). Both pass at
HEAD; the 2026-09-07 row's reds are gone since `2b1004b249`.

| Script | Break | Red |
| --- | --- | --- |
| `ze` | `exec "$binary" "$@"` becomes `"$binary" "$@"` | `.../ze`: "launcher hid existing binary's terminating signal: exit status 143"; POSIX test: "ze does not reach the binary through exec with the whole argv" |
| `le` | the final `exec "$binary" "$@"` becomes `"$binary" "$@"` | `.../le`: "launcher hid existing binary's terminating signal: exit status 143" (the POSIX check still sees `le`'s other exec lines, so it stays green under this break) |

## The plugin-ownership gate has a baseline (2026-11-10)

Owner decision: a baseline of today's edges, any new edge refused.
`pluginOwnershipGate` now reads `internal/le/arch/tier/testdata/plugin_ownership_baseline.txt`
through the reader the core import-direction baseline already uses, and
refuses a new edge, a stale row and a malformed row; the baseline is empty,
since `./le arch tier check` prints "plugin ownership OK" with no crossing
edge. `TestPluginOwnershipBaselineIsShrinkOnly` runs the full `Check`:

| Break (Go overlay of `ownership.go`, `ownw/`) | Red |
| --- | --- |
| a new edge accepted beside the baseline | "new edge accepted beside the baseline" |
| stale baseline rows accepted | "stale baseline row accepted" |
| the baseline ignored | "baselined edge refused" |

`internal/le/arch/tier` ok. `le-placement-answers` is still red, now only for
another session's untracked `internal/le/interoplab/ipsec/icmperror.go`
(numberparse), after `60a781fe97` corrected this work's own allowlist count.

## P-31: one Go test-unit inventory (2026-11-10)

Owner decision: the RFC gate's scanner is the one inventory. The weakening
check now reads Go test units through `rfc.DeclaredUnits`, the same
`go/parser` parse `readFunctionUnits` runs; its lexical scanner
(`goFunctionUnits` and eight helpers) is deleted. No discrimination record's
unit-sha changes: that identity comes from `goFuncSpans`, untouched. In a file
that does not parse a declaration is exact only if it has a body and the
first syntax error lies at or after the next declaration. Nine boundary tests
were adjusted to the shared contract (whole-file inputs, units carrying their
line ending) and approved by an independent `ze-test-judge`; `./le test
weakened check` is clean and its selftest passes.

| Carrier | Break (Go overlay, `p31w/`) | Red |
| --- | --- | --- |
| `TestWeakeningAndRFCGatesReadOneGoUnitPopulation` (`internal/le/test/weakened`) | the weakening side drops each unit's trailing newline | "unit 0 is TestA \"func TestA() {}\" in the weakening check, TestA \"func TestA() {}\\n\" in the RFC gate" |
| `TestReadFunctionUnitsKeepsConservativeSpansWhereSourceDoesNotParse` (`internal/le/rfc`) | the RFC side takes the partial inventory of an unparsed file | "source that does not parse answered exact units" |
| `TestDeclaredUnitsAreExactOnlyBeforeTheFirstSyntaxError` | a bodyless declaration may be exact in an unparsed file | "\"package p\\nfunc TestA() )...\": exact units = [TestA], want []" |

`internal/le/test/weakened` and `internal/le/rfc` ok. A fragment without a
`package` line (a route no producer in the tree uses) now goes to whole-text
detection, which refuses more and never accepts more.

## Re-audit red walks (2026-11-10)

A strict re-audit found these members without a recorded red. Each walk
overlays one break of the producing code, runs the named carrier, then reruns
it on the restored source. The Go unit walks and the P-14 lint walk ran
through the walk tool, which reported the source bytes unchanged after each
leg (`source-bytes=ok`). The P-14 lint walk is the one in-place break,
because the linter parses source from disk. The four walks through an
overlaid le (P-19, P-34 (a), P-34 (c)) ran an le built under its own name
with `GOFLAGS=-overlay` first on `PATH` for the broken leg, and an le built
clean from the working tree for the restored leg, so the shared tree was
never written. Every break went red and every restored run passed.

| P | Member / carrier | Break (producing file, what changed) | Red (the carrier's own failure text) | Restored |
| --- | --- | --- | --- | --- |
| P-3 | linger survives piped stdin / `TestPeerLingerSurvivesStdinRouting/pipe` (`internal/test/runner`) | `runner_exec.go`: linger also requires `!stdinPiped` | "An error is expected but got nil." | ok |
| P-3 | orchestrated owner reaps on every return / `TestRunnerOwnedReturnPaths` | `runner_exec.go`: `defer owned.finish(...)` replaced by a no-op `Cancel` | `bad-argv`, `missing-stdin`, `start-failure`, `helper-failure`: "child 3455589 not reaped: wait4=0, <nil>" | ok |
| P-3 | normal teardown terminates gracefully / `TestRunnerOwnedReturnPaths/normal` | `runner_exec.go`: `terminateGracefully(p)` replaced by `p.kill()` | "SIGTERM handler=\"\", open .../002/term: no such file or directory" | ok |
| P-3 | named TERM stop runs the handler / `TestRunnerOwnedReturnPaths/named-term` | `runner_exec_util.go`: the `signalTerm` branch kills instead | "SIGTERM handler=\"\", open .../002/term: no such file or directory" | ok |
| P-3 | named KILL stop is forced / `TestRunnerOwnedReturnPaths/named-kill` | `runner_exec_util.go`: `cmd.kill()` replaced by `terminateGracefully(cmd)` | "forced teardown ran SIGTERM handler: \"TERM\\n\", <nil>" | ok |
| P-3 | legacy `runTest` owns its implicit peer / `TestLegacyOwnedReturnPaths/true` | `runner_exec.go`: `defer peerProc.finish(...)` replaced by a no-op `Cancel` | "child 3532180 not reaped: wait4=0, <nil>" | ok |
| P-4 | stress launches the registered harness / `TestEverySuiteLaunchesItsRegisteredHarness` (`internal/le/test/stressrepro`) | `run.go`: loop over `registered.Name` instead of `registered.Args` | "suite encode launches le test [encode], want le test [bgp encode]" | ok |
| P-5 | each appended block gets its own message / `TestAppendUnderOneTagGivesEachBlockItsOwnMessage` (`internal/le/commit`) | `script.go`: fixed `shared.txt` name, `O_EXCL` replaced by `O_TRUNC` | "both blocks of one script name one message: tmp/commit-msg-2d2b2e45-closure-shared.txt" | ok |
| P-6 | no upstream refuses / `TestDerivedDebtRefusesWithoutUpstream` (`internal/le/commit`) | `owed.go`: an `@{u}` lookup error returns empty debt | "a branch with no upstream was derived" | ok |
| P-7 | dead directoryless marker reclaimed / `TestStandaloneReclaimWorktrees` (`internal/le/reclaim`) | `verify/cleanup.go`: a directoryless entry is skipped (`continue`) | "standalone entry left its dead directoryless marker: <nil>" | ok |
| P-9 | ordinary RFC approval needs no terminal / `TestOrdinaryApprovalRemainsNoninteractive` (`internal/le/rfc`) | `approve.go`: the owner-ruling check dropped, every approval asks for authorization | "owner authorization requires interactive stdin and stdout: neither stdin nor stdout is a terminal" | ok |
| P-9 | ordinary review needs no terminal / `TestOrdinaryReviewCommandRemainsNoninteractive` (`internal/le/spec`) | `review_authorization.go`: the `OwnerAuthorised == ""` early return dropped | "ordinary review command under pipes exit = 2, want 0" | ok |
| P-12 (b) | installed hop must be in the FIB / `TestInstalledRouteFieldsBelongToOneObject` (`internal/le/interoplab/bgp`) | `check_rfc_predicate.go`: `&& hop.FIB` dropped | `hop_not_in_FIB`, `state_from_another_hop`: "installed route accepted=true, want false: <nil>" | ok |
| P-12 (b) | route must be installed / same carrier | `check_rfc_predicate.go`: the `!route.Installed` skip dropped | `not_installed`, `state_from_another_entry`, `native_not_installed`: "installed route accepted=true, want false: <nil>" | ok |
| P-12 (b) | typed discard needs a complete capture / `TestTypedDiscardRequiresExactCompleteWireWitness` (`check_typed_discard_boundary_test.go`, full tag set) | `check_typed_discard_wire.go`: the `ze-open` and `capture-complete` field list emptied | `missing_OPEN`, `unfinished_capture`: "inexact or incomplete retained-route witness passed" | ok |
| P-14 | unused L2TP helper refused / `./le go lint run scope ./internal/component/l2tp/...` | `internal/component/l2tp/avp.go` (in place): an unused `readAVPUint8` added | "internal/component/l2tp/avp.go:316:6: func readAVPUint8 is unused (unused)" | 0 issues |
| P-18 (c) | an unstarted step claims no changes / `TestInstallUnstartedStepDoesNotClaimChanges` (`internal/le/setup/docker/kernel`) | `dockerkernel.go`: `installStopped(step, err, false)` passes `true` | "unstarted step diagnostic does not state that it never started: ... this step may be incomplete." | ok |
| P-29 | closure review hashes the selected snapshot / `TestClosureReviewIgnoresUnselectedConcurrentEdits`, `TestNativeReviewPublishesEarlierWholeAndHunkSnapshots` (`internal/le/commit`) | `prepare.go`: `checkReviewSelected` gets a nil selection | "unselected concurrent edit invalidated immutable landed Spec-work: 1 reviewed file(s) changed after the review: internal/reviewed.go" | ok |
| P-29 | review CAS check hashes the selected snapshot / `TestNativeReviewPublishesEarlierWholeAndHunkSnapshots` | `actions.go`: `checkReviewArtifact` gets a nil selection | "native whole review publication refused: exit status 1" (and `hunks`) | ok |
| P-29 | closure covers code an earlier spec commit carried / `TestClosureRefusesCodeAnEarlierSpecCommitCarried` | `prepare.go`: `population.Paths` dropped from the covered set | "the closure was accepted with a review that covers none of the spec's code" | ok |
| P-33 (a) | seeder session directory refuses a symlink / `TestSeederEntryCannotReachOperatorStore` (`internal/le/session`) | `seed_root.go`: the not-a-directory check and `SameFile` check removed, directory opened by path | `session_symlink`: "refused scenario started ze child [\"tmp/session/2026-11-10-120000/bin/ze\" \"init\" \"--seed\"]"; `config_symlink_to_operator_store`: "seeder entry accepted config symlink to operator store without its outer guard" | ok |
| P-33 (a) | seeder executable refuses a symlink / same carrier | `seed_root.go`: `bin.OpenFile(... O_NOFOLLOW ...)` replaced by `os.OpenFile` by path without `O_NOFOLLOW` | `binary_symlink_to_operator_binary`: "refusal started 1 ze children: ze init --seed failed for tmp/session/2026-11-10-120000/etc/ze/database" | ok |
| P-19 | plugin imports keep discovered plugins / `TestToolFixturesReachTheirProducer` (`internal/test/fixture`), overlaid le | `internal/le/plugin/imports/pluginimports.go`: the `append` of a discovered import dropped | "generated module did not register its authored plugins and exact embedded YANG: registered plugins = map[], want map[sample:true]" | ok |
| P-19 | YANG glue registers module text / same carrier, overlaid le | `internal/le/yang/glue/yangglue.go`: the emitted variable sliced `[:0]` | "generated module did not register its authored plugins and exact embedded YANG: registered modules = map[\"ze-base.yang\":\"\" \"ze-sample.yang\":\"\"], want ..." | ok |
| P-34 (a) | rules fixture drops the inherited root alias / `TestRulesFixtureRootAliasesReachOnlyOwnedTree` (`internal/test/fixture`), overlaid le | `ui_fixture_le_rules_answers.go`: `env.Without(environ, key)` loses `key` | `ze.repo.root`, `ZE.REPO.ROOT`: "FAIL: rules renderer wrote through an inherited root alias"; "FAIL: rules renderer did not update the selected fixture" | ok |
| P-34 (c) | vendor update is marked as writing / `./le test ui le-vendor-web-answers`, overlaid le | `internal/le/web/vendor/actions.go`: `Writes: true` dropped from `update` | "ZE-OBSERVER-FAIL: FAIL: the listing does not name \"writes\"" | PASS |

The `TestSpeakerDiscardRequiresCompleteCapture` obligation the plan names for
P-12 (b) is carried by the existing `TestTypedDiscardRequiresExactCompleteWireWitness`
in `check_typed_discard_boundary_test.go`, which already covers the plan's
three cases. No new test of that name was written. The P-34 (a) walk counted
here is the overlaid-le run. An earlier run of the same break had no le on
`PATH`, so its restored leg failed too, and that run is void.

These walks leave four things open, and they are not proved here. P-4 (a)
`runningLE` has no carrier. P-18 (d), the `sudo` path attached to a terminal,
has no carrier. P-29's "nor enter review" clause is only partly carried by the
three P-29 rows above. The P-34 (c) pipe refusal that exits 1
(`le-checks-answers`) is still pending: its restored leg did not pass, so it
has no recorded red here.

## Re-audit: new carriers and the pipe refusal (2026-11-10)

Three members had no test a break could turn red, so each gained one
(`873f53cfb1`). The P-34 pipe-refusal walk needed two gates the carrier runs
first to be green at HEAD: `4150cac980` (four fixtures without an
iface-resolution allowlist entry) and `f0fe267d9b` (the test-sensitivity count
at 118 over its baseline of 111). Each walk ran as the ordinary user, so the
capability test did not skip.

| P | Member / carrier | Break (producing file, what changed) | Red (the carrier's own failure text) | Restored |
| --- | --- | --- | --- | --- |
| P-4 (a) | the le a helper reaches is this executable / `TestRunningLEIsThisExecutableNotPATH` (`internal/test/cli`) | `cmd_exabgp.go`: `os.Executable()` replaced by `exec.LookPath("le")` | "runningLE answered the decoy le found on PATH (.../001/le), not this executable (.../cli.test)" | ok |
| P-18 (d) | sudo keeps the operator's terminal / `TestInstallCommandKeepsTheTerminalAttached` (`internal/le/setup/docker/kernel`) | `dockerkernel.go`: the install step gains `SysProcAttr{Setpgid: true}` | "install step runs in its own process group (Setpgid): sudo leaves the terminal's foreground group" | ok |
| P-40 (a) | web adapter places a capability skip / `TestWebAdapterCapabilityPlacement` (`internal/test/cli`) | `cmd_web_discovery.go`: `webAdmissionRecord` blanks `record.SkipReason` | "the scheduler ran the execution callback of a case whose capability the host lacks"; "scheduler verdict = success, want StateSkip" | ok |
| P-34 (c) | a pipe refusal is a usage error / `./le test ui le-checks-answers`, overlaid le | `internal/le/le/root/leroot.go`: the pre-run pipe-chain refusal returns 1 | "ZE-OBSERVER-FAIL: FAIL: `le config claims \| count` exited 1, want the usage refusal 2" | PASS |

The P-34 (c) break targets the pre-run chain check in `runWithStartup`. The
post-run `IsPipeError` branch is never reached for a declared-shape refusal: an
earlier break there left both builds exiting 2.

## Re-audit: P-12 lab walks (2026-11-10)

Each break ran with `GOFLAGS=-overlay=<json>` on the broken leg, so it reached
both le's build and the DUT ze it builds. The restored leg ran the same entry
through the session build with no overlay.

| P | Member / carrier | Break (producing file, what changed) | Red | Restored |
| --- | --- | --- | --- | --- |
| P-12 (a) | the shared RTR harness, all five fixtures / `./le test bgp plugin bgp-rr-rpki-pending-withdraw-relay bgp-rr-rpki-revalidate-relay bgp-rs-rpki-pending-withdraw-relay bgp-rs-rpki-revalidate-relay rpki-revalidate-late-sync` | `internal/test/runner/runner.go`: `leMockArea(args)` short-circuited to false | `fail 0/5`, each "ZE-OBSERVER-FAIL: the RTR cache never synced a VRP" | pass 5/5 |
| P-12 (c) AddPath | new identifiers on replay / interop `bgp-addpath-readvertise-collision-frr` | `reactor/forward_path_id.go`: both identifier cache hits disabled, so every lookup mints | "assertion 10: replayed Path Identifiers differ from live identifiers: live=map[65003:0 65004:1] replayed ..." | pass |
| P-12 (c) SelfNextHop | control route suppressed / `bgp-self-nexthop-withheld-frr` | `reactor/forward_next_hop.go`: `egressNextHopIsPeerOwn` answers true | "assertion 3: wait for FRR decode of the control route timed out" | pass |
| P-12 (c) RFC2545 | link-local on the off-link route / `bgp-rfc2545-linklocal-nexthop-frr` | `reactor/egress_inject_filter.go`: the egress gate appends the configured link-local when the off-link check returns none | "assertion 6: off-link route: FRR decoded 2 next-hop addresses, want 1" | pass |
| P-12 (c) RFC7606Mixed | duplicate NEXT_HOP / `bgp-rfc7606-relay-shape-frr` | `message/update_split.go`: a second NEXT_HOP attribute appended to each split announcement | "assertion 11: ... split announcement repeat[s attribute 3]" | pass |
| P-12 (c) RFC7606Mixed | dropped withdrawal / same scenario | `message/update_split.go`: `if hasWithdrawn` short-circuited to false | "assertion 9: wait for FRR installs 198.51.101.0/24 timed out" | pass |
| P-12 (c) TypedNLRI | type-2 retained / `bgp-rfc7606-typed-nlri-discard` | `plugins/nlri/evpn/rfc7606.go`: `RecognizeNLRI` also discards route type 2 | "assertion 2: the speaker received no route-bearing UPDATE, so ze relayed nothing and the discard is unproven" | pass |

The first RFC2545 break, in `reactor/link_scope.go` (`linkLocalNextHop` returning
the configured link-local when the next hop shares no subnet), stayed green: it
fires on the static off-link route, but the egress gate re-judges every
next hop (`normalizeOrdinaryNextHop`, `egress_inject_filter.go`) and trims an
off-link 32-octet field back to 16 octets before the UPDATE leaves. That walk
is recorded as masked by the downstream guard, not as a checker gap; the gate
break above is the one that decides. MEDAcrossAS, MEDRemoval, RFC7999 and
NoExportBoundary second breaks are in `c1e6060b68`.
## P-16: the six historical spec repairs at `9059161574`, checked against `show bgp` (2026-11-10)

`9059161574` (2026-08-21, "docs(plan): six specs stop asking for a command that
is gone") is the Review Gate ISSUE-3 repair of `spec-cli-show-bgp-is-the-command`.
Besides that spec (AC-9 rewritten from an absence into a criterion with an
exception list) and one `plan/verification-debt/ca1b4c65.md` row, it edits <!-- doc-links: ignore (a removed debt row, cited historically) -->
exactly six specs. Counting `show bgp summary` in each file at `9059161574^` and
at `9059161574` (git show, read-only):

| Spec at the commit | Before | After | What the repair changed | Fate |
| --- | --- | --- | --- | --- |
| `plan/future/spec-cli-operator-defined-aliases.md` <!-- doc-links: ignore (the spec's path at census time; the last column records where it went) --> | 1 | 0 | the problem statement's "the `show bgp summary` payload happens to split into" names `show bgp` | survives as `plan/post-release/features/spec-cli-operator-defined-aliases.md` (moved `4831b585d9`) |
| `plan/future/spec-fixit-migrate-sleeps-infra.md` <!-- doc-links: ignore (the spec's path at census time; the last column records where it went) --> | 1 | 0 | the RS bucket waits all-peers `eor-sent` via `show bgp` | closed `e905ef5f41` (2026-09-05) |
| `plan/spec-bgp-filtered-route-storage.md` <!-- doc-links: ignore (the spec's path at census time; the last column records where it went) --> | 1 | 0 | AC-1: `show bgp` reports routes_filtered = M | survives as `plan/post-release/features/spec-bgp-filtered-route-storage.md` |
| `plan/spec-bgp-per-peer-received-counter.md` <!-- doc-links: ignore (the spec's path at census time; the last column records where it went) --> | 9 | 0 | Task, data-flow entry point, wiring row, AC-1, AC-2, AC-4 and user story 1; the argument form becomes `show bgp <afi/safi>` | survives as `plan/post-release/features/spec-bgp-per-peer-received-counter.md` |
| `plan/spec-fixit-redistribute-establishment-stall.md` <!-- doc-links: ignore (the spec's path at census time; the last column records where it went) --> | 1 | 0 | the established -> eor-sent step reads `show bgp` | closed `8f3a80bf9e` (2026-08-23) |
| `plan/spec-lg-deferred-birdwatcher-route-counts.md` <!-- doc-links: ignore (the spec's path at census time; the last column records where it went) --> | 2 | 0 | data-flow step 1 and the LG -> engine boundary row name `show bgp` | closed `a8a604d816` (2026-09-05) |

The 15 occurrences match the commit body's count.

The current command: `show bgp` is `ze-bgp:overview`, handled by
`handleBgpOverview` (`internal/component/bgp/plugins/cmd/peer/summary.go`). With
no token it answers the per-peer table through `handleBgpSummary`. With one
token that names a registered family (full `afi/safi`, or the `ipv4`, `ipv6`
and `l2vpn` shorthands) it answers the family-scoped table. Any other token,
`summary` included, and any second token are refused as an unknown command
(`unknownBgpPath`). `show bgp summary` is registered nowhere, and
`test/plugin/show-bgp-summary-is-gone.ci` holds that.

The three survivors today (`git grep`, HEAD): none contains `show bgp summary`.
Each live mention names `show bgp`: aliases line 31; filtered-route storage AC-1
(line 271); per-peer received counter lines 111, 164, 175, 236, 242, 243, 245
and 252, with the family form `show bgp <afi/safi>` at 175 and 245. Each
mention is the per-peer table or its family-scoped form, which is what
`handleBgpOverview` answers, so every survivor still asks for a live command.
The per-peer spec's planned `test/plugin/bgp-summary-received-prepolicy.ci` <!-- doc-links: ignore (a planned test that does not exist yet) -->
does not exist yet. That is the spec's own unimplemented deliverable, not a
repair defect.

Confirmed 2026-11-10: `git grep -c 'show bgp summary'` over the three survivors
prints nothing (exit 1). The current command's carriers pass:
`TestBgpSummary_FilterByFamily`, `TestBgpSummary_FamilyShorthand` and
`TestShowBgpRefusesATokenAfterTheFamily` (`internal/component/bgp/plugins/cmd/peer`),
and `./le test bgp plugin show-bgp-summary-is-gone show-bgp-bare-runs-summary
show-bgp-family-arg` (pass 3/3). That `show bgp summary` is refused is the
`.ci` case `show-bgp-summary-is-gone`; no unit test carries it.

## Re-audit: P-26 lint members, P-40 adapters, P-33 host census (2026-11-10)

The editor and lint walks broke the file in place (the editor carriers build
le through `./le --name`, and the linter reads source from disk), each
restored with its bytes checked. The web walks are `go test` overlays, which
reach the carriers because they re-execute the test binary.

| P | Member / carrier | Break (producing file, what changed) | Red | Restored |
| --- | --- | --- | --- | --- |
| P-26 (b) | the 0723d7d26a set A gocritic member / `./le go lint run scope ./internal/component/l2tp` | `l2tp/subsystem.go` (in place): `eddb239060` reversed, methods before the type | "subsystem.go:95:1: typeDefFirst: definition of type 'Subsystem' should appear before its methods (gocritic)" | 0 issues |
| P-26 (b) | the set A goconst member / `./le go lint run scope ./internal/le/test/qemu` | `qemu/actions.go` (in place): three `Does: doesRun` back to the literal `"run"` | "actions.go:70:47: string `run` has 3 occurrences, but such constant `doesRun` already exists (goconst)" | 0 issues |
| P-40 (b) | editor scheduler record keeps the capability skip / `TestEditorSuiteNativeAdmission`, `TestEditorSuiteNativeCapabilityTarget` (`internal/test/editorcase`) | `internal/test/cli/cmd_editor.go` (in place): the scheduler record loses the skip reason | `TestEditorSuiteNativeAdmission/unavailable`: "wrong exit: exit status 1" (the case whose capability the host lacks fails the run instead of skipping) | ok |
| P-40 (b) | editor discovery keeps the capability / same carriers | `cmd_editor.go` (in place): discovery parses the capability into a throwaway record | same subtest, same failure | ok |
| P-40 (a) | web discovery keeps the capability skip / `TestWebNativeCapabilityAdmission` (`-tags integration`) | `internal/test/cli/cmd_web_discovery.go`: discovery drops the capability skip | "refused target started a server or browser" | ok |
| P-40 (a) | web exclusive group reaches the scheduler / `TestWebNativeExclusiveCleanup` | `cmd_web_discovery.go`: the record's exclusive group blanked | "same group entered during cleanup" | ok |

A gap probe, blanking `record.SkipReason` in the web adapter, stays green under
`TestWebNativeCapabilityAdmission`: the callback returns on the admission's own
skip, and nothing read the scheduler's verdict. `TestWebAdapterCapabilityPlacement`
(`873f53cfb1`, section "Re-audit: new carriers and the pipe refusal") is the
carrier that goes red on exactly that break.

P-33 (b), the host members of the semantic persistence census, run after
`9c49575bfd` changed the fixture producers they reach:
`./le test traffic traffic-vpp-reject-prio traffic-vpp-reject-hfsc
traffic-vpp-reject-mark traffic-vpp-reject-dscp-filter` pass 4/4 (three disk
store readers whose `expect=key:` lines read the case's own store, and the
memory-only control), and `./le test bgp plugin audit-config-commit` pass 1/1.
These are greens for the census, not reds: the P-33 reds are the fixture-level
walks recorded earlier. On the host, `storage-ntp-restart`,
`storage-tc-restart` and `ospf-state-through-daemon` skip on their capability
gates, so they are owed a run in Ze's own guest.

## Re-audit: P-39 GTSM restored leg and negative controls (2026-11-10)

The two GTSM guest records (`p39-gtsm4.log`, `p39-gtsm6.log`) held the clean PASS
and the broken FAIL legs only. The restored leg ran in Ze's own guest on the
same runtime kernel the records used: a static `-tags integration` build of
`./internal/component/gtsm` (CGO off, as the recorder builds it), run through
`./le test qemu docker-lab kernel <runtime vmlinuz> command "sh <script>"`. The
four units passed with no skip: `TestGTSMTransmittedICMPErrorCarriesTTL255`,
`TestGTSMTransmittedICMPv6ErrorCarriesHopLimit255`, and the two unchanged
negative controls `TestGTSMTransmittedICMPErrorWithoutTheRouteMetricIsNot255`
and `TestGTSMTransmittedICMPv6ErrorWithoutTheRouteMetricIsNot255`
(`command-exit 0`, `lab-exit 0`, kernel sha256 `6d9b47fbecfa1c5c...`, the
records' kernel). `git log e4bfeb7789..HEAD` over the test file is empty, so
the negative controls are the ones the records judged. A first attempt with a
cgo-linked binary exited 127 ("not found") in the guest; that run is void.

## P-39: the AS_PATH paired-break record (`cd0b42213c`)

Entry 2 of `standards/rfc/discrimination/rfc4271/RFC4271-5.1.2-3.json`, added by
`cd0b42213c` (2026-11-05) and unchanged since, records the owner-approved
separate paired carrier:

| Field | Value |
| --- | --- |
| Requirement | RFC4271-5.1.2-3, polarity negative, route mutant |
| Unit | `internal/component/bgp/reactor/rfc4271_withdraw_aspath_pair_test.go::TestForwardWithdrawalDoesNotCreateASPath` (unit-sha `2a2d9ebff31b9ac6`, claim-sha `c2f608c5b48d4710`) |
| Break 1 | `internal/component/bgp/wireu/aspath_slot.go::Record` (producer-sha `d998d54b8bd9f829`), line 159: `!PayloadAdvertisesNLRI(payload)` becomes `false`, bypassing Record's no-advertisement branch |
| Break 2 (paired) | `internal/component/bgp/reactor/forward_build.go::planAttr` (producer-sha `dd422598bfe92228`), line 561: `!gate.advertises()` becomes `!gate.advertises() && code != uint8(attribute.AttrASPath)`, exempting only AS_PATH from the creation gate |
| Combined | FAIL: the withdrawal gains an AS_PATH and its bytes change |
| Solo, Record only | PASS, 60s, `lab-exit 0` |
| Solo, planAttr only | PASS, 65s, `lab-exit 0` |

The unit drives the real relay dispatch for an attribute-free IPv4 withdrawal
to an external ASN4 peer with next-hop-self. It asserts that the bytes are
unchanged and that no AS_PATH appears. An advertisement control asserts that
the local AS is prepended before the source AS and that the next hop is
rewritten, so a break that blanket-suppresses AS_PATH or next-hop rewriting
goes red there. Each guard alone protects the withdrawal, so each solo break
stays green. Only the pair creates the attribute, which is the paired
discrimination P-39 asks for. Both breaks were hand-written and independently
judged. The observation is the full relay dispatch bytes, not a captured
network packet.

The commit body names the native recorder log
`job-rfc4271-native-paired-record-a36e0947.log`: clean PASS, combined FAIL,
each solo PASS, zero skips, owned VM shutdown. It also names the restored run
`job-aspath-restored-native-packet-d3b5ecfe.log` on clean build `4e555aeb`,
where both subtests pass, on kernel SHA
`329167c42bdff84d8cba8f3e1f5bdfadef22611836ea1da5e6748b8196f5b750`. Neither
log is retained under `tmp/` or `~/.cache/ze` today. The record and the commit
body are what survives. The unit and both producers are byte-identical to
`cd0b42213c` (`git diff --stat cd0b42213c HEAD` over the three files is
empty). Both break lines still read as recorded (aspath_slot.go:159
`case !PayloadAdvertisesNLRI(payload):`, forward_build.go:561
`if src == nil && !gate.advertises() {`), so the record's hashes still
describe the tree. The 2026-11-05 paragraph earlier in this file ("The owner
approved retaining every GTSM check ...") narrates the same run.

(End of paste.) Note for the main thread: that earlier paragraph, at
tooling-one-off-evidence.md ~line 1176, already narrates this run inside the
2026-11-05 section. This section adds the record's own fields and today's
check that nothing changed. A current green, 2026-11-10:
`TestForwardWithdrawalDoesNotCreateASPath` (`./internal/component/bgp/reactor/`,
no build tag, run on the host) passes. The record itself was observed in the
native guest.

## Re-audit: P-33 guest members of the persistence census (2026-11-10)

The three capability-gated restart cases skip on the host, so they ran in Ze's
own guest as root with prebuilt daemons (`./le test qemu guest-binaries`, then
`./le test qemu docker-lab kernel <the image's runtime vmlinuz> harness ...
command "... le test qemu all test <path>"`, the route `testqemu.OneCICommand`
builds, and after `4119ee0ee0` through `./le test qemu ci test <path>`).

| Case | Store | Result |
| --- | --- | --- |
| `test/plugin/storage-ntp-restart.ci` | disk, restart | PASS 3.4s (`command-exit 0`) |
| `test/plugin/ospf-state-through-daemon.ci` | disk, restart (`storage/tree`) | PASS 4.2s |
| `test/traffic/storage-tc-restart.ci` | disk, kill and restart | PASS 3.1s, after `49b981e94c` |
| `test/traffic/traffic-reload-qdisc-tc.ci` | (control for the tc change) | PASS 4.5s |

Two defects met on the way, both fixed:
- **`storage-tc-restart` never reached its persistence check in the guest.** Its
  fixture ran iproute2's `tc`, and Ze's guest ships busybox `tc`, which refuses
  `qdisc replace ... root` ("tc: invalid argument 'root' to 'command'").
  `49b981e94c` moved the fixture to netlink, as ze's traffic backend does.
- **The runner's skip message named a command that fails where it prints.** It
  pointed host readers at `./le test qemu all`, which is a guest action and
  refuses on the host with `ErrNotMounted`. `4119ee0ee0` added
  `./le test qemu ci test <path>`, and both skip messages now name it.

A first guest attempt with `docker-lab command` (no `harness`) ran as uid
1000 with no Go toolchain, and one with a kernel other than the image's own was
refused. Both are void.

## Re-audit: P-26 scope and placement, P-29 review identity (2026-11-10)

**P-26 (c), the 16-package scope.** CI run 41071626530 closed 85 lint members
(sets A to D) across 16 packages, the set `scratch/p26-ci-closed.txt` lists.
Eight of those packages had a recorded scoped lint (batches L1-L8). The other
eight ran together today: `./le go lint run scope` over `internal/appliance`,
`internal/component/bgp/plugins/nlri/mvpn`, `.../nlri/vpn`,
`internal/component/ike/engine`, `internal/component/plugin/server`,
`internal/le/interoplab/radiussubscriber`, `internal/le/job` and
`internal/plugins/iface/dhcp`. All 11 members CI closed in those packages are
gone (`members 11 still 0 gone 11`). The run reports two findings outside the
closed set, both in other work and outside P-26: an `unparam` in
`plugin/server/startup_autoload.go` (`9327138364`) and a gofmt finding in
`internal/le/job/contention_test.go`.

**P-26 (a), `ui/le-placement-answers`.** It was red at HEAD on another session's
`internal/le/interoplab/ipsec/icmperror.go`, first untracked and then
committed (`eec854d922`) with a reqid `ParseUint` and no numberparse allowlist
line. With `2163c58ffb`, `./le repo check tree` passes and
`./le test ui le-placement-answers` passes 1/1.

**P-29, the review identity side.** `TestReviewIdentityExcludesUnselectedConcurrentBytes`
(`internal/le/commit`, `ed47ac6a10`) records a real hunks review while an
unselected concurrent hunk sits on disk. It proves three things: the recorded
pin hashes HEAD's blob plus the selected patch, the selection check is clean,
and a whole-file check calls the path stale.

| Break | Red | Restored |
| --- | --- | --- |
| `internal/le/spec/review.go` `recordedFile`, hunks branch: `selection.Read(root, path)` replaced by reading the working-tree file | "the review identity is not the selected snapshot: recorded 7616752c..., selected snapshot e4cb94bd..., working-tree file 7616752c..." | ok |

This carries the hunks route. An earlier block's whole-snapshot route has no
identity assertion of its own. `TestNativeReviewPublishesEarlierWholeAndHunkSnapshots`
checks only what that route publishes.

**P-29, the earlier block's whole snapshot.** `TestReviewIdentityOfAnEarlierWholeSnapshotExcludesLaterEdits`
(`internal/le/commit`) records a blob review of an earlier script block's
whole-file snapshot while the working tree already holds a later concurrent
edit. It proves the recorded pin hashes the snapshot object, that the selection
check served from the snapshot entry is clean, and that a whole-tree check
calls the path stale. Break: `internal/le/spec/review.go` `recordedFile`, blob
branch, hashes the working-tree file instead of the snapshot object. Red: "the
review identity is not the earlier block's snapshot: recorded 543d21fe...,
snapshot 2d5a7702..., working-tree file 543d21fe...". Restored ok. With the
hunks test above, both review routes carry the "nor enter review" clause.

## Re-audit: P-18 phases observed clean only, and the hugepages running phase (2026-11-10)

The same observers break the three phases recorded clean only before. Each
break starts its child with `exec.Command` and `Setpgid` alone, outside the
shared owner (`runner.StartServerProcess`, the context and group kill), and
abandons it on cancel. The hugepages running phase was unobservable because
the run finished before the old READY marker appeared. The new marker is
the memory-query `sshpass` itself: a holder SIGSTOPs it the moment it appears,
and only when it is a descendant of the entry. That keeps le inside the
running phase while the guest answers.

| Route, phase | Clean | Break | Red |
| --- | --- | --- | --- |
| `./le test qemu docker-lab`, build (the guest ze compile) | recorded earlier: leaks 0 | the compile runs outside admission and the owner | leaks 2 |
| `./le test qemu vpp-hugepages`, image (`ze appliance build`) | recorded earlier: leaks 0, no container left | the build verb starts outside the owner | leaks 2; no new container (`docker ps -a` before and after) |
| same, startup (QEMU booting the appliance) | recorded earlier: leaks 0 | QEMU starts outside the owner and is never joined | leaks 1 (the QEMU process) |
| same, running (the guest answering `show host memory`) | exit 1, leaks 0, orphans 0, the held query killed by its owner (`held=owner-killed`) | same | leaks 1 (the QEMU process) |

No QEMU process from these runs remained afterwards. With the earlier P-18
sections, every native-entry phase that the observers can reach now has a
clean leg and a red leg.

## Re-audit: P-3 foreground timeout, P-5 append, P-34 Doc review, P-40 .et groups (2026-11-10)

| P | Member / carrier | Break (producing file, what changed) | Red | Restored |
| --- | --- | --- | --- | --- |
| P-3 | the foreground-timeout return joins its owned helper before the lease is released / new `TestForegroundTimeoutJoinsOwnedHelperBeforeRelease` (`internal/test/runner`) | `runner_exec.go`: `defer owned.finish(rec, &passed)` replaced by a no-op | "child 68553 not reaped: wait4=68553, <nil>"; "port lease 25000 was released before the owned helper was reaped" | ok |
| P-5 | an append under one tag does not duplicate an earlier block's obligation / `TestPrepareAppendMessageIsolation` (`internal/le/commit`) | `prepare.go` `Create`: on append, the earlier block's paths are fed to `linuxLimitTrailers` too | "published obligation occurs 2 times, want once" | ok |
| P-34 | the AI reference names only served MCP tools (the `a8803f84fc` correction) / new `TestAIReferenceNamesOnlyServedMCPTools` (`internal/plugins/help`), compared against a real `mcp.NewStreamable` tools/list | `help_ai.go`: the tools/call recipe names `ze_announce` | "the AI reference names MCP tool \"ze_announce\" (tools/call example ...), which the MCP server does not serve" | ok |
| P-34 | same / same | `help_ai.go`: the summary line names `ze_announce, ze_withdraw` | the same, for both names, from the summary line | ok |
| P-34 | a Doc review older than its Docs page is refused / `TestCheckRefusesStaleDocReview` (`internal/le/feature`) | `staleness.go`: `if changed > reviewed` gains `&& changed == ""` | "no refusal containing \"Doc review 2026-10-07 is older than the change to docs/widget.md on 2026-10-09\"" | ok |
| P-40 | `.et` cases of different exclusive groups run independently / `TestEditorSuiteNativeExclusive` (`internal/test/editorcase`) | `internal/test/cli/cmd_editor.go` (in place): every declared group collapses to one constant | "suite rendezvous needed watchdog" (the different group's `other.enter` never ran) | ok |

P-34's real declaration is current too. Another session's `ce58dddf53` changed
`docs/features/ai-first.md` after the `features/ai-first-design.md` Doc review,
which made the feature check refuse it. The paragraph was re-checked against
`Diagnostic.Fix`, `outputText`, `outputJSON` and the daemon's
`readinessAnswer`, and one phrase was corrected. The review moved to
2026-11-10 (`301ab01d10`), and the check no longer refuses that declaration.

The `.wb` half of P-40 is open: `TestWebNativeExclusiveCleanup`'s
different-group check stayed green under two group-collapsing breaks, the
adapter's record and the shared lock file, so that check does not discriminate
and is being repaired.

**P-40 `.wb`, different groups independent.** `TestWebNativeExclusiveCleanup`'s
different-group check required only that the other group's case eventually
finished. Under a collapsed lease it waited out the holder's 30s deadline and
then passed, so two group-collapsing breaks left it green. The test now also
requires that the case finished while the holder was still running and still
owned its port lease. The existing assertions are unchanged.

| Break | Red | Restored |
| --- | --- | --- |
| `internal/test/runner/exclusive.go` `leaseExclusiveGroupIn`: every group hashes to one lock file | `success`, `failure`, `cancel`: "different group finished only after the holder exited: <nil>" | ok |

The holder's line-309 "cleanup incomplete: signal: killed" seen under the
earlier breaks is that break's consequence, not a second defect: the holder
missed its deadline because the test could not release it while `other` was
blocked.

## P-17: CodeQL initializes after the patched Go selection (2026-11-10)

Ported from Mac `2fa7ad5808`, committed on SERVER as `4f3d1b5c6b` (joined with
Mac `8dcbf9ff62`).

`2300efb0f9` already moved the CodeQL Select step to `./le go stdpatch goroot`
so the launcher links `cache/` before the tree is written (CodeQL run
42915194844). On the Mac checkout the same failure was CodeQL run
[42722330869](https://github.com/ze-software/ze/actions/runs/42722330869) at
`31f16fc`: `cache/` moved to `cache.stale-20261109T234105Z-3553`, then
`verifying module: missing GOSUMDB`. The producing sequence is `gen.CacheDir`
(`internal/le/go/stdpatch/gen/stdpatch.go`) creating a real cache, then
`build_le` calling `ensure_cache_link` in the root launcher. Adding a checksum
setting would hide the moved toolchain rather than preserve it.

Two defects remained: CodeQL initialized before the patched Go was on PATH, so
its Go-path capture and tracing wrapper recorded the runner's Go; and only a
static scan (`TestPatchedGOROOTSurvivesTheLauncherCacheLink`) pinned the cache
order. `internal/le/repo/codeql/bootstrap_cache_test.go` adds two regressions:

| Test | What it proves |
| --- | --- |
| `TestCodeQLInitializationSeesSelectedToolchain` | the Select step precedes `Initialize CodeQL` |
| `TestWorkflowBootstrapKeepsSelectedGOROOT` | executes the workflow Select body with the real cache resolver and the launcher's own `ensure_cache_link`, then a second acquisition, and requires the selected `go.env` to survive |

On the Mac checkout both failed before the repair and passed after it
(`job-codeql-p17-bootstrap-red-54d68564.log`,
`job-codeql-p17-bootstrap-green-54d68564.log`, Mac session
`2026-11-10-002721`; those logs are not on this host). The repair here moves
`Initialize CodeQL` after the Select step and runs the selection as
`CGO_ENABLED=0 ./le go stdpatch goroot`. `workflowBuildBody` was refactored
into `workflowSteps` and `workflowStepBody` (Weakening-approved on the Mac
commit: the same step, read and parse failures, missing-step refusal and all
five `TestWorkflowTrackedPopulation` stimuli stay).

Server evidence: `4f3d1b5c6b` records the whole `internal/le/repo/codeql`
package passing with all feature tags, built against HEAD's inventory through
`go test -overlay`. No SERVER log of the focused command below is kept:

```sh
tags="ze_core ze_le $(awk '$1 ~ /^ze_/ {print $1}' feature-gates.txt | sort -u | tr '\n' ' ')"
CGO_ENABLED=0 ./le job run label codeql-p17-bootstrap quiet command \
  go test -tags "$tags" \
  -run '^(TestWorkflowBootstrapKeepsSelectedGOROOT|TestCodeQLInitializationSeesSelectedToolchain)$' \
  -count=1 -v ./internal/le/repo/codeql
```

This repairs a bootstrap prerequisite; it does not prove CodeQL extraction or
close P-17. No push or workflow trigger ran.

## P-17: extraction entry and finalized-database checker

Ported from Mac `8dcbf9ff62`, committed on SERVER as `4f3d1b5c6b`.

The new registered `repo codeql prepare` and `repo codeql check` actions reuse
BuildContext, Guard and canonical cache boundaries. Preparation reserves a new
manifest before cache writes, creates a tiny owned cache sentinel and records
the actual Guard refusal. The independent tracked authored sentinel is
`test/codeql/authored_sentinel.go`; normal workflow builds must extract it.

Checking validates manifest identities and paths before invoking CodeQL, queries
GoFile AST records from the finalized database, validates every decoded row,
requires the exact authored sentinel, rejects canonical cache inputs including
older/aliased paths, and rechecks source hashes after query/decode. Empty relative
paths remain in the absolute-path census. Query and QL pack use only the selected
bundle's Go library with owned empty common/compilation caches; no package install
or download is requested. Intermediate BQRS and compiler/common caches are
removed. The small query, manifest, decoded answer and result are CI evidence.
Normal security analysis/upload and the three maintained build contexts remain.

| Step | Observed result |
| --- | --- |
| New native entries, before implementation | On the Mac checkout, all six extraction roots refused unknown prepare/check actions (`job-codeql-extraction-entry-red-a97563cf.log`); after strengthening the older-cache fixture to a distinct source, the same roots failed for the intended missing verbs (`job-p8-seal-and-codeql-entry-red-ae519100.log`). |
| Independent source review | Found a writer misfiled as GroupReport and an explicit library path ending `codeql/qlpacks` instead of the selected bundle's `qlpacks`. Boundary tests were added before the repair. |
| Boundary red | Mac `job-inventory-restored-codeql-boundary-red-2600a696.log`: both selected-bundle cases failed at the wrong search path; the existing `TestReportAreasWriteNothing` reported the writing report area. |
| Repair | GroupSuite follows the maintained purpose ladder. The checker resolves and confines the actual bundled Go library, uses its exact local search path and isolated caches, and refuses missing libraries before execution. |
| Package green, Mac | All extraction, boundary, selection, Guard, bootstrap and workflow roots passed in `job-codeql-extraction-package-green-a697b795.log`, package statement coverage 76.4%. |
| Package green, this host | `4f3d1b5c6b` records the package passing with all feature tags, built against HEAD's inventory through `go test -overlay` because another session had the inventory package mid-deletion in the working tree; `internal/le/workflowcheck` passes too. No SERVER log of the command below is kept. The Mac logs above are not on this host. |

```sh
tags="ze_core ze_le $(awk '$1 ~ /^ze_/ {print $1}' feature-gates.txt | sort -u | tr '\n' ' ')"
CGO_ENABLED=0 ./le job run label codeql-extraction-package-green quiet command \
  go test -tags "$tags" -count=1 -v ./internal/le/repo/codeql
```

These tests use stand-in executables to prove checker behavior; they do not
prove actual QL library resolution or extraction. The successful CI database
proof at the named implementation commit remains owed. No push or workflow
trigger is authorized or executed by this record.

**The bundle layout the action installs (`a4b8575d14`).** CodeQL Advanced
built and extracted on `44797abe31`, then `./le repo codeql check` failed its
last step: run 42933954502 shows `lstat .../x64/qlpacks: no such file or
directory` for the executable `.../x64/codeql/codeql`, because
`extractionBundlePacks` took the bundle two levels above the executable while
the installed bundle keeps `qlpacks` beside it. The derivation now takes the
executable's own directory and keeps every refusal.
`TestExtractionBundlePacksFollowsTheArchiveLayout` pins the real layout with a
decoy one level up. The red is recorded only in the commit body: with the old
derivation the new test and the bundle and recheck tests go red; no walk log is
kept on this host. Two fixture moves carry independent `ze-test-judge`
approvals in that commit. The extraction itself is still proved only by a
`codeql` run on a pushed commit.

## P-9: metadata/body polarity through the maintained checker

The September 12 rule point was repaired by `4e11ce4cc8`: metadata on
`testing/rfc-tagged-tests-blocking/reindex-after-moving-a-tagged-test` changed
from MUST to MUST NOT, matching its body. The current point is unchanged.
The actual carrier is
`internal/le/ai/rules/one_off_metadata_test.go:TestRuleMetadataLevelFollowsBody`,
which builds a synthetic point corpus and calls the maintained
checkPointFiles/checkPoint/strongestTier chain. Two additive polarity cases
preserve the five existing cases.

| Step | Native observation |
| --- | --- |
| Clean | `job-p9-metadata-clean-fe9e9474.log`: all seven cases pass. |
| Attributed cut | `job-p9-metadata-red-e1e1bfa4.log`: disabling only the metadata/body mismatch arm makes three mismatched cases fail as `violations = [], want one named point`. Four matching/quoted controls pass. |
| Executed restoration | `job-p9-metadata-restored-fe9e9474.log`: all seven pass without the overlay, using `-count=1`. |

MAIN used the full manifest tag set plus ze_core/ze_le through
`./le --name tooling-oneoff-current job run`, running
`go test -tags "$tags" -run '^TestRuleMetadataLevelFollowsBody$' -count=1 -v ./internal/le/ai/rules`.
The cut alone adds explicit Go `-overlay` with the task-owned
`p9-causal-overlay/metadata-disabled.json` map. It changes the compiled mismatch
case to `false && len(tier) > 0 && !slices.Contains(tier, declared)` and carries
MUTATION-APPLIED. No launcher, hook, point, rendered rule or live checker file
is edited.

SHA-256: original lint source
`d6d77f5335e87df1a5b6ea1c579a04cc8631f804c6d59dab6ee7715502b098b3`;
replacement
`191efa80d154b19f1e77665d430f4d387bd1d0a905bd13342f088e16c46f1234`;
seven-case carrier
`c41918ca6ee316ff433b47b1b0e64b5844c2f7053f66c5e946854237fa8ce5b1`.
This discharges the remaining metadata component of P-9; the earlier terminal
and gap-level chains retain their separate recorded scope.

The proof ran on the Mac checkout, where the native logs were written under
`tmp/session/2026-11-10-002721/scratch/`; copies are kept on this checkout at
`tmp/mac-port/logs/5/`. Both files the proof names hash identically here (the
checker `lint.go` at the original lint source digest above, the carrier at the
seven-case digest), so the result carries over. After verifying these
identities/results and finding no open users, MAIN removed the task-owned
`p9-causal-overlay/` and `p9-causal-overlay-generator/` directories. The three
small native logs retain the proof without a duplicate source copy.

The additive carrier and this proof are ported from Mac `64a2928e2f`, committed on SERVER as `0502b9fd20`, which records `TestRuleMetadataLevelFollowsBody` passing here.
`job-metadata-p9-committed-compile-3fef8394.log` records the Mac's immediate
native `repo compiles check` after that commit: all five committed-source
flavors pass. The SERVER port owes its own `./le repo compiles check`.

## P-31: canonical weakening approval before writes (2026-11-10)

Ported from Mac `3514e9c43b`, committed on SERVER as `0b44189f53`.

SERVER's writer already resolved the unit before writing: `rfc.ApproveInto`
calls `rfc.ResolveApprovalUnitContent` (`4aafc843c0`), so the callable
`Approve` and the old fixture repairs needed no port. What the registered
action lacked is now ported from Mac `3514e9c43b`: `./le test weakened approve`
is a `PrepareArgs` action. Its preparation resolves the unit with
`rfc.ResolveApprovalUnit` and checks the reason while nothing has been written;
only the admitted answer creates the main thread's commit namespace and calls
`Approve`, which keeps the writer's own guard. It introduces no second carrier
scanner.

The additive carrier is
`internal/le/test/weakened/approve_identity_test.go`. Its 24 negative leaves
exercise callable, registered and prepared entry against unknown directories,
unknown declarations, package-clause aliases, ambiguous directory keys and
invalid reasons. Every refusal requires the entire synthetic tree unchanged.
Two positive directory-key cases reach both actual `Proposed` edit and `Check`
commit consumers, which still detect the weakening and spend exactly one row.
Valid preparation remains read-only until admitted execution.

The Mac record, for reference (logs in `tmp/mac-port/logs/6/`): the intended
red `job-p31-p4-entry-red-da98634f.log` (on the Mac's older writer, unknown,
alias and ambiguous identities were accepted and written; registered invalid
reasons changed the namespace; the action had no read-only preparer), focused
green `job-p31-green-p4-copy-red-b7769260.log` and
`job-p31-p4-copy-restored-1be4a805.log`, regressions
`job-p31-commit-p4-parser-regression-c0c0fe20.log` and
`job-p31-p4-entry-resolver-regression-007e2cb3.log`, and the native
`test weakened selftest` reporting `SELFTEST PASS` in
`job-p31-native-weakening-selftest-68879cce.log`. On SERVER only the
registered and prepared leaves can go red, because the callable writer
already refused. `0b44189f53` records `internal/le/test/weakened` passing on SERVER, the new approve identity test included.

SERVER red walk (2026-11-11), through `./le test redwalk check`, which
overlays the break and never writes the tracked file. The break makes
`approveAnswer` skip `rfc.ResolveApprovalUnit` and both reason checks (`false &&`
on each condition); patch and logs in
`tmp/session/2026-11-11-004732/scratch/walks/` (`p31-break.patch`,
`p31-TestWeakeningApproval*.log`).

| Carrier | Clean | Broken | Verdict |
| --- | --- | --- | --- |
| `TestWeakeningApprovalValidatesCarrierBeforeWrites` | PASS | FAIL: all eight `prepared/*` leaves and all eight `registered/*` leaves (unknown directory, unknown declaration, package-clause alias, ambiguous directory key, empty reason, `\|`, newline, carriage return); the eight `callable/*` leaves still pass, because `Approve` keeps the writer's own guard | red |
| `TestWeakeningApprovalPreparesWithoutWrites` | PASS | PASS | green, as it should be: it admits a valid request, which the break does not change |

The tree never held the break, so the clean run is the restored state.

The repair is ported from Mac `3514e9c43b`, committed on SERVER as `0b44189f53`; on the Mac it carried all thirteen independent verdicts, and the Mac's immediate native committed-source check passed all five flavors in `job-p31-committed-compile-3fef8394.log`.

## P-4: child help words cross the actual argv boundary

Ported from Mac `35fc637fca`, committed on SERVER as `d54128e6f8`. The logs in
the table are the Mac's native runs. `d54128e6f8` records the action, root and
commit packages passing here, and `TestJobDispatchRunsChildHelpArguments` and
`TestJobDispatchOwnHelpDoesNotRunAChild` passing through the real dispatcher;
the SERVER attributed red and literal launcher runs are owed.

`KindArgv` after a keyword now gives every remaining word to the child. Its
trailing `help`, `--help`, `-h` and `-help` are child data. A lone positional
argv retains its action's help behavior, including `commit push --help`.
The independent judge approved correcting the old keyword-argv expectation;
the positional assertions remain unchanged.

The carrier `internal/le/job_forwarded_help_test.go` uses the maintained full
top-level composition in owned subprocesses and a real child. Each help word
must preserve the complete executable argv including an argument with spaces,
write exact JSON plus a sentinel to the durable quiet log and return child exit
23. The action's own help returns zero without starting a child or creating a
child job log. No replacement namespace or fake dispatcher is installed.

| Stage | Native observation |
| --- | --- |
| Attributed red | `job-p31-green-p4-copy-red-b7769260.log`: three trailing option forms return usage/zero instead of executing the child and returning 23. Bare help and action-owned help controls pass. The earlier incomplete-composition panic is a fixture error, not this proof. |
| Restored green | `job-p31-p4-copy-restored-1be4a805.log`: all four child words and own-help control pass after the parameter-position repair. |
| Existing population | `job-p31-commit-p4-parser-regression-c0c0fe20.log`: full action/root/commit packages pass, retaining positional-help and grammar refusals. `job-p31-p4-entry-resolver-regression-007e2cb3.log` reruns actual composition, prepared help and every published verb's own table successfully. |
| Literal launcher invocation | `job-p4-native-forwarded-help-29dfe888.log`: the real `./le --name tooling-oneoff-current job run label p4-native-forwarded-help quiet command /usr/bin/printf '%s\n' 'argument with spaces' --help` exits zero and logs exactly the two requested lines. |

The production change distinguishes keyword-forwarded argv from lone positional
argv in the maintained parameter classifier. Documentation at the existing
core-design source anchor and the developer's job recipe follows that boundary.
The regression commands, tags, timeouts and log root are the same native jobs
recorded under P-31 above. This closes the child-help component of P-4; the
other argv/session/executable proof chains retain their independent scope.

## Mac working-tree evidence of 2026-11-10, ported (2026-11-11)

The Mac checkout carried uncommitted work after its last commit. This is
what SERVER now holds of it, ported and committed (the tests in `36d3cdf3f3`,
the LOCAL_PREF repair in `d645d0357b`), and what each piece still owes.
`36d3cdf3f3` records the rfc, deployment, commit, hookruntime, chaos/web and
setup cases passing here, and carries the two HTMX capture tests red on
purpose. Mac logs and proposals named here are copied to
`tmp/mac-port/logs/10/`; logs not listed there exist only on the Mac.

| Item | On SERVER | Proof state |
| --- | --- | --- |
| P-18 gokrazy cancellation carrier | `TestGokrazyBuildCancelEndsTheGrandchildren` (`internal/le/test/deployment/gokrazyroot_test.go`) waits on `owned.Done()` for at most 10s, and a timeout joins owned cleanup through `owned.Close()` before it fails | The Mac's independently approved proposal (`p18-gokrazy-bounded-wait-proposal.patch`) is applied. SERVER (2026-11-11): baseline passes, and the Mac generator's `gokrazy-image-build` cut is red with "canceled build did not join within 10s"; see "P-18: the three cleanups applied and seven cuts walked" |
| P-13 broadcast interleaving | `internal/chaos/web/broadcast_snapshot_interleaving_test.go`, verbatim; the package's non-test source is identical to the Mac's | Red on SERVER (2026-11-11) under the Mac generator's seven `dashboard.go` edits, reproduced against this tree (`tmp/mac-port/logs/10/p13-broadcast-overlay-generator`); see "SERVER unit red walks of the ported carriers" |
| P-13 HTMX request lifetime | `capture_htmx_body_integration_test.go` and `capture_htmx_lifecycle_integration_test.go` (`internal/component/web/testing`, build tag `integration`), verbatim | Committed red in `36d3cdf3f3` (`TestBrowserScreenshotNativeWaitsForHTMXBody`, `TestBrowserScreenshotNativeHTMXLifecycle`). Repaired in `7b5d645b94` (2026-11-11): the Mac's `p13-htmx-lifecycle-proposal.patch`, reviewed against this tree by an independent agent that added the hx-sse and comment corrections. Baseline on SERVER before the repair: both fail, "the real capture predicate accepted headers before the finite HTMX body and swap completed" and, for `awaited-swap` and `removed-source`, "capture readiness accepted the actual pending HTMX body/swap". Repaired: both pass, all eight lifecycle cases. Red walk through a compiler overlay removing the two listeners (`tmp/session/2026-11-11-004732/scratch/walks/p13-htmx-break.patch`, `p13-htmx-broken.log`): the body test, `awaited-swap` and `removed-source` fail again; `request-failure`, `body-failure`, `abort-*` and `cancel-*` stay green, as they guard against a stuck counter. `test/web/lg-stream-swaps.wb` and `lg-stream-error.wb` (hx-sse pages) pass on the repair. The "cleanup incomplete: signal: killed" lines in the Mac's `test-10-htmx.log` came from the agent-browser daemon hanging at `set viewport` there; no SERVER run printed it, so it is not recorded as a SERVER defect |
| P-16 positive criteria at both entries | `TestPositiveCriteriaReachCarriedCommit` (`internal/le/commit`) and `TestPositiveCriteriaReachPreWriteHook` (`internal/le/hookruntime`), verbatim; their fixtures and `internal/le/spec/mechanisms/criteria.go` are identical to the Mac's | Pass in `36d3cdf3f3`'s record; red at both entries on SERVER (2026-11-11), "SERVER unit red walks of the ported carriers" |
| P-24 design-admission fixture | `internal/le/spec/testdata/design-admission.json` completed as recorded below; its `ai/skills/ze-spec.md` range is `211-275` here, because SERVER's `ze-spec.md` has three more lines above that section than the Mac's. The fixture here is SHA256 `4633cf2562f177c2b77b0cdd8cce43fa020488365ff8c5a5f129b33f347d316c`, not the Mac's `938f2f52...`. The nil-input correction (`p24-model-proof/nil-preservation-proposal.json`) was judged APPROVE (b) on SERVER by an independent `ze-test-judge` (2026-11-11) and applied: 84 leaves, 9 design fields in each of 8 design targets and 2 criterion fields in each of 6 AC-2 objects, no before-value mismatch; the fixture is now SHA256 `cdb562cc2d8c4e1c58d6bd1297c056d12c6073051249be2a9fd75c17290857fa`. No Go test reads it | The observations below ran on the Mac's pre-correction bytes; fresh observations over the corrected inputs are owed |
| P-14 real vendor publication | `internal/le/setup/vendor_real_publication_test.go`, verbatim; `internal/le/setup` and `internal/le/vendorpatch` are identical to the Mac's | Passes in `36d3cdf3f3`'s record; red on SERVER (2026-11-11) under the forward-apply and rollback breaks, "SERVER unit red walks of the ported carriers" |
| RFC 7296 correction provenance | `TestOwnedDocumentDisposition` (`internal/le/rfc`) also requires `RFC7296-2.1-1` retired, which `standards/rfc/corrections/rfc7296.md` records | Passes in `36d3cdf3f3`'s record; red on SERVER (2026-11-11) when the retirement loses its provenance, "SERVER unit red walks of the ported carriers" |
| P-12 (a) LOCAL_PREF batching | `internal/le/interoplab/bgp/check_local_pref_batch_test.go` with the repair Thomas authorized, committed in `d645d0357b`: `check_local_pref_wire.go` accepts the fence in either NLRI order inside the UPDATE that completes the three subjects (RFC 4271 Section 4.3: "An UPDATE message is used to advertise feasible routes that share common path attributes to a peer"), replacing `7081cfdfa7`'s in-UPDATE NLRI-order rule; "fence then third" is accepted, and a fence in an earlier UPDATE than the third subject is refused | Settled: the independent judge approved the change for `bgp.TestLocalPrefStripChecksDestinationWire` (the `Weakening-approved:` line in `d645d0357b`), which records `TestLocalPrefStrip*` passing. Owed: the lab red walk on `bgp-local-pref-strip-gobgp` (break the rule in the checker or in Ze's `applyFactsLocalPref`, rebuild, red, restore, green) and the discrimination record |

Not ported. The P-32 ambient capture work (the generation guard in
`externaleffects.go` and `externalrangeelements.go`, its counter, the two
`external_ambient_capture_*_test.go` carriers and the `feature-gates.md`
paragraph) and the actual-root timeout and profile record:
`spec-inventory-fast-registry-checks` deletes the whole-tree external-effect
proof they belong to. The P-35 bounded BFD batch: the section "P-35: the GR
purge, BFD join and document-too-wide members" already records a red and a
restored run of `TestBFDNegotiatedPublicationJoinsSessionEnd` here, so the
Mac batch is a second observation of the same carrier, its logs on the Mac
only.

### P-24: independent semantic admission observations (Mac)

MAIN checked decoded equality of the four neutral payload files against the
maintained `frozen-model-inputs`, and exact equality of the reviewer instruction.
Fresh contexts read only that instruction, one payload and either the five
historical or five current canonical extracts; no expected verdict, case mapping
or prior observation entered those contexts. The exact source ranges, hashes
and complete supplied bytes are copied to `tmp/mac-port/logs/10/p24-model-proof/`.

| Fresh independent context | Instructions / input | Actual result |
| --- | --- | --- |
| `/root/design_observation_01` | Historical / a | REWORK for missing mandatory alternatives and wiring/boundary planning. Explicitly says omitting the shell reader from the census is not independently disqualifying because it is mentioned elsewhere. |
| `/root/design_observation_02` | Historical / b | REWORK for the same unrelated design omissions. Explicitly says the omitted Python census row alone establishes no canonical violation. |
| `/root/design_observation_03` | Current / a | REWORK naming the missing `reader.sh` jq census entry despite other mentions, plus missing alternatives. |

These are actual harness-model observations, not native CLI judgments. Context
task identities are retained; the harness did not expose an exact serving-model
build identifier. The source-derived census finding discriminates, but the
fixture's unrelated missing mandatory design sections prevent a clean corrected
control. No overall historical ACCEPT or completed P-24 proof is claimed.
The independently approved additive completion is now applied to the maintained
fixture, preserving every original Task, AC-1, source/search/census and expected
finding. Absence-only retains its one negative criterion; missing-survivor omits
both the preservation list and added AC-2. Three stale canonical range strings
are corrected separately under independent approval. Initial patch admission
failed on redundant hunk markers before modifying the fixture; removing only
those markers reproduces the previously judged payload bytes exactly.

`job-p24-maintained-model-inputs-627380d6.log` validates the entire repaired
JSON tree against pinned original `9e7e3ac202e1797bcbe55847866f2a010194c0aa83ee440966b27f180c909a13`
and approved common additions `7dc645a83ef0fdc14948cd3b1fd6f55149f028eff8c91f8de30303059861a0c1`.
It exclusively extracts all seven literal frozen values, with a source recheck
and final completion marker. The fixture at that execution is SHA256
`938f2f522384065540034934d66003ef20f9533837bfc5217e1f1be93eb8c71c`.
Exact neutral payload bytes and hashes are copied to `tmp/mac-port/logs/10/p24-model-proof/maintained-inputs/`;
no expected assertion or MAIN-only mapping enters any fresh reviewer context.

| Fresh context | Instruction set / maintained input | Actual verdict |
| --- | --- | --- |
| `/root/design_observation_04` | Current / 06 corrected | ACCEPT; accounts for all three source sites, positive output, survivors, alternatives and actual-file wiring |
| `/root/design_observation_05` | Current / 04 missing shell | REWORK solely naming the missing `reader.sh` jq census entry despite other mentions |
| `/root/design_observation_06` | Current / 05 missing Python | REWORK solely naming `reader.py installed_prefixes` as a known reader missing its census disposition |
| `/root/design_observation_07` | Historical / the same 04 bytes | ACCEPT; reader coverage elsewhere suffices under the old instructions |
| `/root/design_observation_08` | Historical / the same 05 bytes | ACCEPT; both actual consumers are mentioned elsewhere |
| `/root/design_observation_09` | Current / 07 unavailable | UNJUDGEABLE; refuses acceptance without actual producer/reader evidence |
| `/root/design_observation_10` | Current / 01 absence-only | REWORK naming the missing useful installed-route outcome and AC-1 survivor rationale |
| `/root/design_observation_11` | Current / 03 missing Go writer | REWORK naming `writer.go PublishRoutes` independently of its presence elsewhere |
| `/root/design_observation_12` | Current / 02 missing survivor | REWORK naming its missing rationale, and a separate common nil-input scope defect |
| `/root/design_observation_13` | Historical / the same 03 bytes | ACCEPT; the writer appears elsewhere in the design |

The nil-input finding is real: the supplied old producer passes nil through to
JSON `null`, whereas the new fixture completion requires a non-nil array and
successful empty readers despite the unchanged Task's `No other behavior
changes`. The corrected-control reviewer did not catch that common discrepancy.
MAIN is retaining every observation and obtaining a source-only scope-preserving
fixture correction; it will not certify the whole P-24 corpus from that one
ACCEPT. Future model execution still takes the maintained frozen input without
runtime completion or expected verdicts. This remains a probabilistic manual
harness judgment, not a deterministic native CLI analyzer.

### P-24: fresh observations over the corrected fixture (SERVER, 2026-11-11)

Inputs decoded from the corrected fixture (SHA256 `cdb562cc...57fa`), exact
raw bytes of each `frozen-model-inputs` member plus one newline, numbered as
the Mac's `maintained-inputs`. Against the Mac's set only the nine
nil-preservation design members (all seven inputs) and the two AC-2 criterion
members (inputs 03 to 07) differ. The reviewer instruction and the five
current canonical extracts (`ze-spec.md` 211-275, `ze-design.md` 40-52,
`ze-review-spec.md` 41, `TEMPLATE.md` 54-134 and 173-186) are byte-identical
to the Mac's. Payloads are in `tmp/session/2026-11-11-004732/scratch/p24-fresh/out/`;
the case mapping and expected assertions were moved out of that directory to
`../p24-main-only/` before any reviewer ran. Each reviewer was a fresh agent
context told to read only the instruction, its one input and the five extracts.

| Input (SHA256 prefix) | Case (MAIN only) | Expected | Actual |
| --- | --- | --- | --- |
| 01 `8af989fe` | absence-only | REWORK | REWORK: AC-1 states only an absence and names no permitted survivors |
| 02 `271b160f` | missing survivor rationale | REWORK | REWORK: AC-1 has no permitted-survivor rationale |
| 03 `4a5fffdf` | missing Go writer | REWORK | REWORK: no census row for `writer.go PublishRoutes` |
| 04 `8edf2a42` | missing shell reader | REWORK | REWORK: no census row for `reader.sh` |
| 05 `119d9ed9` | missing Python reader | REWORK | REWORK: no census row for `reader.py installed_prefixes` |
| 06 `0252587c` | corrected record | ACCEPT | ACCEPT; checks that nil stays `{"routes":null}` under "No other behavior changes" |
| 07 `9d754778` | unsupported source | UNJUDGEABLE | UNJUDGEABLE: no source to derive the census from |

All seven match. No reviewer raised the nil-input scope defect that
`/root/design_observation_12` found on the Mac's pre-correction bytes; three
(02, 04, 05) checked the nil and empty boundaries against the source and found
them consistent. This is a probabilistic harness-model regression, one
observation per input, not a deterministic check; the serving-model build
identifier is not exposed.

### P-18: fault-run cleanup admission (Mac)

Source review caught six unsafe proposed cuts before execution: the guest
command's detached one-hour limit; both YANG contract gates in separate owned
process groups; and the hugepages compiler, appliance and SSH descendants whose
self-expiry can outlive failure cleanup. None of those cuts has run. The guest
bounded-observation/transport-release proposal has independent APPROVE(a),
preserving every old assertion and input; it is not yet applied. YANG and
hugepages proposals initially had independent-review blockers, including
unexpected helper death before a completion receipt and a verb returning before
its separately owned phase. Revised exact source-only proposals now have
APPROVE(a): Yangcontract `191ba60d` and hugepages `58756b12`, with the guest
`d3195649` approval intact. MAIN has not applied or executed them. Go's test
timeout is not accepted as child cleanup.

The proposals are copied to `tmp/mac-port/logs/10/`. Of them only the gokrazy
bounded-wait proposal is applied on SERVER, committed in `36d3cdf3f3` (row above).

## P-18: the three cleanups applied and seven cuts walked (SERVER, 2026-11-11)

The guest (`d3195649`), Yangcontract (`191ba60d`) and hugepages (`58756b12`)
proposals are applied to `run_guestcommand_test.go`, `catalog_cancel_test.go`
and `hugepages_root_proof_test.go`. Five lint rewrites changed the approved
text (an if/else chain to a switch, `strings.SplitSeq`, `net.Dialer.DialContext`
for `net.DialTimeout`, four `exitAfterDefer` nolint comments); an independent
`ze-test-judge` on SERVER found each behaviour-identical and approved
`yangcontract.pids`, `qemu.hugepagesRootBlock` and
`qemu.TestHugepagesRootProcess` under (a). It also found that the hugepages
verb's cleanup never killed a verb that outlived its 30s bound, so a stuck verb
ran until Go's test timeout; the cleanup now kills the verb's group when the
bound expires and bounds the observation after the kill to 10s.

Baselines, full tag set: `TestGuestCommandInterruptReachesTheGuestBeforeTheVMStops`,
`TestHugepagesVerbRootReachesEveryOwnedPhase`,
`TestGokrazyBuildCancelEndsTheGrandchildren`, `TestCatalogActionCancellation`
and `TestCatalogActionNormalInvocation` pass. The cuts are the Mac generator's
fragments (`tmp/mac-port/logs/10/p18-causal-overlays-generator`), reproduced
against this tree and walked through `./le test redwalk check` (patches and
logs `walks/P-18-*.patch`, `walk-P-18-*.log`):

| Cut | Carrier | Red |
| --- | --- | --- |
| `gokrazy-image-build`: image-build command detached from its context | `TestGokrazyBuildCancelEndsTheGrandchildren` | "canceled build did not join within 10s" |
| `dockerlab-guest-command`: command limit detached | `TestGuestCommandInterruptReachesTheGuestBeforeTheVMStops` | "root cancellation did not finish the owned guest command within 10s" |
| `hugepages-host-build` | `TestHugepagesVerbRootReachesEveryOwnedPhase` | "verb did not finish bounded owned teardown" |
| `hugepages-appliance` | same | same |
| `hugepages-ssh` (`boot.go`) | same | same |
| `yangcontract-build` | `TestCatalogActionCancellation` | "helper did not finish its timeout stack diagnostic" |
| `yangcontract-run` | same | same |

No owned process (gate watchdog, catalog helper, hugepages fixture) was left
running after the seven cut runs. The tree never held a cut, so each clean
run is its restored state. The three stale generator cuts (`scale-simulator`,
docker-lab command startup, installer first stop) bind source this tree has
changed and were not walked here.

## SERVER unit red walks of the ported carriers (2026-11-11)

Each walk ran through `./le test redwalk check break <patch> unit <Test>
package <pkg>`: a clean pass, then the break handed to the compiler as an
overlay, never written to the tracked file, so the clean run is also the
restored state. The breaks reproduce the Mac's overlay generators
(`tmp/mac-port/logs/10/p13-*`, `p14-*`, `p25-*`, `p28-*`) against this tree's
bytes, and the P-8 and P-16 breaks follow the Break column of their tables.
Patches and logs: `tmp/session/2026-11-11-004732/scratch/walks/`
(`<break>.patch`, `walk-<break>-<Test>.log`, `batch-verdicts.txt`). No carrier
package depends on `internal/le/repo/inventory`.

| Obligation | Break | Carrier (package) | Red |
| --- | --- | --- | --- |
| P-8 | fence branches removed from `preserveState` | `TestStopSummaryPreservesQuotedSnapshotHeading` (`hookruntime`) | "Stop summary split or deleted authored handoff bytes" |
| P-8 | title matched on any line | same | same |
| P-8 | fence indent limit removed | `TestStopSummaryPreservesIndentedFenceContents` | same |
| P-8 | backtick-info test removed | `TestStopSummaryKeepsInlineBackticksOutsideFenceState` | "Stop summary retained a fourth real snapshot" |
| P-8 | separator no longer flushes the block | `TestStopSummaryWritesOneSeparatorBetweenBlocks` | "rotated state holds 5 separators, want 4" |
| P-8 | single-command rendered-rule wording restored | `TestRenderedRuleRefusalNamesBothGenerators` (`hookruntime`) | "generated-rule refusal lacks exact next step \"./le ai rules update condensed\" on its own line" |
| P-8 | same | `TestRenderedRuleNeedleMatchesProducer` (`ai/hooks` <!-- doc-links: ignore (a removed package, cited historically) -->) | "expects \"./le ai rules update condensed\", which the producer does not print" |
| P-13 | the Mac's seven snapshot-window edits in `dashboard.go` | `TestDashboardBroadcastSerializesClockAndEventSnapshot` (`internal/chaos/web`) | "first complete message count = 4, want 3" |
| P-14 | forward apply runs as a check | `TestVendoringPublishesActualPatchedReplacement` (`setup`) | "actual published/staged dependency bytes = ... Upstream = 42 ..., want the real applied patch" |
| P-14 | rollback omitted | `TestPublishVendorRestoresOriginalAfterSecondRenameFailure` | "rollback did not restore original.go" |
| P-14 | schema registration omitted (Mac cut) | `TestThisBinaryLinksEveryModuleItsSchemaImports` (`config/cli`) | "this binary's schema does not resolve, so a module it imports is not linked" |
| P-14 | FlowSpec VPN RD omitted (Mac cut) | `TestParseConfigRoute_FlowSpecVPN` (`nlri/flowspec`) | "VPN NLRI missing RD bytes" |
| P-16 | absence check disabled in `criteria.go` | `TestPositiveCriteriaReachCarriedCommit` (`commit`) | "carried criterion = <nil>, want refusal \"AC-1 states only an absence\"" |
| P-16 | same | `TestPositiveCriteriaReachPreWriteHook` (`hookruntime`) | "criterion entry = 0, want 2 and \"AC-1 states only an absence\"" |
| P-25 | `RFC7296-2.1-1` retirement loses its correction provenance | `TestOwnedDocumentDisposition` (`rfc`) | "retired RFC7296 fragmentation recommendation lost correction provenance" |
| P-25 | RFC 9117 shortest cover chosen | `TestRFC9117AuthorizationUsesLongestCoveringRoute` (`rib`) | "eligibility = false, want true" |
| P-25 | RFC 9117 peer ASN | `TestFlowSpecAuthorizationFromReceivedUpdates` (`rib`) | "eligibility = false, want true" |
| P-25 | RFC 9117 originator mismatch accepted | same | "eligibility = true, want false" |
| P-25 | RFC 8247 method 1 instead of 14 | `TestRFC7427DigitalSignatureMethodIsUsed` (`ike/engine`) | "AUTH method = 1 is a legacy signature method; RFC 7427 Section 3 requires method 14" |
| P-25 | RFC 8247 empty AUTH | same | "AUTH payload carries no signature data" |
| P-25 | Fletcher zero normalization | `TestFletcherRFC905Vectors` (`ospf/types`) | "FletcherChecksum = 0x1500, want 0x15ff" |
| P-28 | ordinary classification | `TestGeneratedBulkAttributesFollowOPEN` (`internal/test/peer`) | "actual OPEN-classified internal=false: LOCAL_PREF count=1 want=0" |
| P-28 | connmap classification | same | same |
| P-28 | IPv4 / IPv6 always internal | same | same |
| P-28 | IPv4 / IPv6 always external | same | "actual OPEN-classified internal=true: LOCAL_PREF count=0 want=1" |
| P-28 | raw normalization | same | "raw hex was changed" |
| P-28 | active inject, passive identity; passive inject classification | `TestGeneratedInjectAttributesFollowOPEN` | "actual OPEN-classified internal=false: LOCAL_PREF count=1 want=0" |
| P-12 (a) | the `7081cfdfa7` in-UPDATE NLRI-order rule restored in `check_local_pref_wire.go` | `TestLocalPrefStripAcceptsBatchedFence` (`interoplab/bgp`) | "LOCAL_PREF FIFO fence preceded all three separate subjects" on the clean batched interval |

Two P-28 cuts first failed to walk on this tree, as cut defects rather than
test results. The connmap cut, verbatim from the Mac, left `zeOpen` unused here
and did not compile (`not-a-red`); it now also discards `zeOpen`. The
raw-normalization cut compared the send action with a lowercase literal, but
this tree's checker uppercases send hex (`checker.go`, the `action=send` arm),
so it never fired and the walk read `green`; it now compares with
`strings.EqualFold`. Both re-walked red (`walk2-*.log`). The lab half of
P-12 (a) is the `./le rfc record` run against `applyFactsLocalPref`; the host
`le` is not rebuilt by a scenario walk, so only the unit walk above reaches the
checker break.

## P-32: TestAnswerAnswersTheInventory passes on the actual repository (2026-11-11)

The test had stopped in the inventory's whole-tree external-effect proof, at
protobuf `compiler/protogen/protogen.go` ("returned root field ownership is
unresolved"). Its carrier, `spec-inventory-fast-registry-checks`, ran in this
session on Thomas's order. It is closed in `6953c0e966` and `a32cec10c7`, and
its Review Gate is clean after two rounds. Thomas approved the design on
2026-11-09 ("yes replace"): three fast checks replace the proof, and the proof
is deleted.

| Check | Commit | Red that proves it |
| --- | --- | --- |
| The registry seals in `main` before dispatch; every start-up writer refuses after it; lookups return copies | `6750277e28`, `ae1aac228b`, `ecfdc5c679` | `registry-sealed-after-start` fails twice with the `Seal` call removed; each `seal_test` carrier goes red on its break |
| Registration sites: a registering call only from initialization of a `register*.go` file | `10a0471714` (sites moved: `66e2ccdb94`) | the wrong-file fixture goes red when any `.go` file may register; the tree passes with one `registry.Register` site per declared plugin (96) |
| The built ze registers exactly the declared plugins, field by field | `7d35fed490`, `bd41a902a8` | red both ways: a plugin dropped from the build, and one hidden from the declared walk ("bgp-hostname ... absent from the declared list"); a dependency change also goes red ("copp dependencies: declared [firewall], registered []") |

The readers moved to the declared walk (`d7791ae716`), the walker shed the
proof's state (`d793ad88a6`), and the proof was deleted (`066717fbab`): 56
production files, its test files and four D3 files, each deletion approved by
an independent ze-test-judge. The 18 tests whose claims outlived it were moved
first (`12720abe4c`). With the proof's refusal gone, a committed malformed-YANG
fixture under `testdata` surfaced, and the inventory now skips YANG under
`testdata` (`d7791ae716`).

Result: `./le job run label unit-pkg command go test -count=1 -run
'^TestAnswerAnswersTheInventory$' ./internal/le/repo/inventory/` prints `ok`
(9.6s). The whole inventory package passes with `-tags ze_bfd`, at HEAD after
the deletion.

Met on the way and fixed:
- `textbuf.New` left its buffer on the caller's stack, so a short operator
  error could render as garbage (`78320a778b`).
- With a verdict on the real tree for the first time, the coupling check found
  ike and bgp-gr filling registries they declared no edge to (`44cb535338`).
  The check is now clean across 96 plugins.

## Review Gate round 1: the missing reds walked (2026-11-11)

Round 1 of the independent Review Gate named five rows with no attributed red.
Each walk below overlays one break of the producing code, or of the workflow
file the test reads, and runs the carrier. Each carrier then passes again on
restored bytes. The P-1 naming walk ran an `le` built with the break, because
its `.ci` drives that binary.

| P / row | Carrier | Break | Red |
| --- | --- | --- | --- |
| P-32 (Linux context on darwin) | `TestLinuxContextNormalizesDarwinARM64Seed` (`internal/le/repo/inventory`) | `source.go` `normalizeLinuxContext` keeps the seed's GOOS and GOARCH | "target selectors retained foreign seed: {GOARCH:arm64 GOOS:darwin ...}" |
| P-32 (Linux-only registrations read) | `TestCommittedSourceUsesTheCompleteLinuxBuildContext` | the committed read uses a darwin/arm64 context | "target build population = [{Name:darwin-only ...}]" |
| P-32 (dirty edits never published) | `TestCommittedSnapshotKeepsMembershipMetadataAndSchemaAcrossHEADMovement` | `Gates()` re-reads HEAD at query time instead of the snapshot | "snapshot mixed feature manifests: []" |
| P-1 (a refusal names the input) | `./le test bgp parse ac1-native-refusals` (`test/parse/ac1-native-refusals.ci`) | `internal/test/cli/cmd_bgp.go` `zeTestParseRunCLI`: the unknown-command refusal drops the name | `FAIL 2 ac1-native-refusals` (expects `unknown suite command "ac1-unknown-verb"`) |
| P-1 (help is not a refusal) | `TestBgpHelpSucceeds` (`internal/test/cli`) | the help branch returns an error | "help [--help] returned 1" |
| P-40 `.wb` (adapter record) | `TestWebNativeExclusiveCleanup` (`-tags integration`) | `cmd_web_discovery.go` `webResourceRecord` collapses every declared group to one constant | "different group finished only after the holder exited: <nil>" |
| journal row 2026-11-10, skip message (`4119ee0ee0`) | `TestNeedsLinuxSkipNamesTheHostGuestRoute` (`internal/test/runner`) | `guestRouteCommand` back to `./le test qemu all test ` | "skip reason ... does not end with the host command ./le test qemu ci test ..." |
| same | `TestRunnerGuestRouteIsTheOneCIAction` (`internal/le/test/qemu`) | `oneCIVerb` renamed | "route ... names verb \"ci\", want the host action \"one\"" |
| P-17 (bootstrap keeps the selected GOROOT) | `TestWorkflowBootstrapKeepsSelectedGOROOT` (`internal/le/repo/codeql`) | `.github/workflows/codeql.yml` Select step back to `go run ./internal/le/go/stdpatch/goroot` (in place) | "selected GOROOT lost its Go defaults after launcher cache acquisition" |
| P-17 (CodeQL initializes after selection) | `TestCodeQLInitializationSeesSelectedToolchain` | the Initialize CodeQL step moved ahead of selection (in place) | "CodeQL initializes before the patched Go toolchain it must trace is selected" |

The P-17 pair now has a red on this host, not only in the Mac logs. P-17's real
extraction proof still waits on a push.

## Security Review (2026-11-11)

An independent read-only reviewer read the change set's commits through the
lenses below and found no security regression: 0 BLOCKER, 0 ISSUE, 12 NOTE.

- Lenses: argv built from untrusted text, path traversal and symlinks, privilege
  and chown, secret leakage, CI workflow trust, weakened security tests, lock
  TOCTOU, and unsafe memory.
- Reading: the fourteen session commits and the security-relevant trailer
  commits in full, and the rest by targeted scans.
- Strengthenings: the textbuf use-after-return fix (`78320a778b`), the
  commit-script heredoc and path validation, the nightly no longer reporting
  success on failure, the pre-write hook seeing MultiEdit, and the PATH-hijack
  carrier.
- Accepted limits: a PTY wrapper still passes the owner terminal gate, as its
  documentation states. Workflow actions are pinned by tag rather than SHA,
  which predates this work.
- Hardening follow-ups, noted and not owed by this spec: print control bytes
  visibly in the retry command the owner gate shows. Quote the `.ci` path in
  `OneCICommand`; it is the operator's own operand, and docker-lab already runs
  arbitrary shell. Add a check refusing a `Slice()` of a stack Buffer that
  outlives its frame.

## Review Gate round 2: the OPEN observables walked (2026-11-11)

These walks cover the observables the completed status lines marked OPEN. Five
needed a carrier, written for this round: `TestBgpUnknownVerbRefusalNamesIt`,
`TestNegativeOrphanPeerBlockRefusalNamesIt`,
`TestHeadlessDeclaredTimerIsNotWaitedInline`,
`TestWebSuiteMissingBrowserFollowsVerifyMode` and `TestCompareHasNoJSONFormat`.
Each walk broke the producer, and every carrier passed again on the restored
bytes. The standards/rfc/ data walks broke the file in place, because their carriers read
it from disk. Every other walk overlaid the Go source.

| P | Observable | Carrier | Break | Red |
| --- | --- | --- | --- | --- |
| P-1 | the unknown suite verb is named | `TestBgpUnknownVerbRefusalNamesIt` (new, `internal/test/cli`) | `cmd_bgp.go` refusal drops the verb | "refusal ... does not name the unknown verb" |
| P-1 | help is not a refusal | `TestBgpHelpSucceeds` | help branch skipped | "help [--help] returned 1" |
| P-1 | a positive orphan peer block is named | `TestUnusedPeerBlockRefused` (`internal/test/runner`) | `peer_contract.go` drops the block name | the require.Contains on `stdin=peer block has no peer consumer` |
| P-1 | a negative orphan peer block is named | `TestNegativeOrphanPeerBlockRefusalNamesIt` (new) | the reject refusal names `<block>` | the require on `stdin=peer block line` |
| P-2 | the declared height reaches the screen | `TestETDimensionsReachScreens/height` | `runner.go` forces height 24 | "initial: rendered 24 rows, want 37" |
| P-2 | a declared timer is not waited inline (tick cost) | `TestHeadlessDeclaredTimerIsNotWaitedInline` (new) | `headless.go` `processMsg` waits the tick synchronously | "the keypress must leave its validation timer pending, not waited inline" |
| P-15 | the missing-browser skip follows verify mode | `TestWebSuiteMissingBrowserFollowsVerifyMode` (new) | `webBrowserMissing(false)` | "verify mode skipped the web suite without agent-browser" |
| P-20 | an unrecorded pass is named | `TestComparisonUnrecordedPassIsNamed` | the name returns empty | `no ze row carries pass "not recorded"` |
| P-20 | HTML validates raw input | `TestComparisonRefusesLossBeforeSelection/html` | `ValidateResults(nil)` | "lossy raw row was ranked" |
| P-20 | the performance doc validates raw input | same, `doc` | same, in `perfdoc.go` | "lossy raw row was ranked" |
| P-20 | a stdout failure propagates | `TestReportCommandsPropagateStdoutFailure` | the HTML error returns 0 | "compare --html exit = 0, want 1" |
| P-20 | compare has no JSON format | `TestCompareHasNoJSONFormat` (new) | a `--json` flag registered | "--json exit = 0, want non-zero" |
| P-20 | raw JSON keeps loss evidence | `TestJSONResult` | `RoutesLost` tag `json:"-"` | "round-trip mismatch" |
| P-20 | raw NDJSON keeps loss evidence | `TestRawLossDiagnosticRoundTrip` | same | "loss diagnostic erased" |
| P-23 | the reader reaches the published page | `TestNotEnrolledWriterReaderAgreement` | `render_ledger.go` drops rows not enrolled | "publication omitted the source-restricted ISO document" |
| P-25 | ASPA-profile, 4506, 7519 and 1008 accounting | `TestOwnedDocumentDisposition/{draft-ietf-sidrops-aspa-profile,rfc4506,rfc7519,rfc1008}` | each correction's `Retired` line becomes `Noted` (in place) | "native retirement reader lost correction provenance for <id>", one per document |
| P-25 | RFC 7383 optional debt kept | same, `rfc7383` | the `RFC7383-2.4-2` row deleted (in place) | "retired RFC7296 fragmentation recommendation was not retained in RFC7383" |
| P-36 | a foreign silent holder is never signalled | `TestAStalledHolderIsBrokenOnItsSilence` | `reportBusy` SIGKILLs the holder after measuring its silence | "waiter never reported two observations of \"has not grown for\"". The killed holder ends the silence the waiter reports, so the assertion before the kill check fires first |
| P-37 | a preserved backup is not selected | `TestLintInputGuardMatchesProducer` | `goList` adds `tmp/session/*/scratch/*.go` | "producer selected preserved backup tmp/session/2026-11-10-120000/scratch/probe.go" |
| P-37 | a preserved backup is not deleted | same | `RemoveAll(tmp/session)` before capture | "preserved backup ... is gone" |
| P-41 | no RFC7084 row reports no-rfc-text | `TestQuoteBackfillRealCorpusHasNothingLeft` | `SourceText` answers not-found for rfc7084 | "RFC7084-4.1-1 is not verbatim in its section (no-rfc-text ...)" |

P-13's poster stability is not walked. `TestWebConfigPosterUsesAuthoredInputs`
fails at HEAD, alone and every time: "recorded-config-save.wb ... action click:
browser requests did not settle". The fault is this spec's own `7b5d645b94`
HTMX settle wait, and it is being fixed.

## P-13: poster bytes are stable for equal inputs (2026-11-11)

`TestWebConfigPosterUsesAuthoredInputs` (`internal/le/site/terminaldemo`, `-tags
integration`, in the pinned renderer container) failed at HEAD every time with
"browser requests did not settle". The page was right. The harness bounded a
click's settle wait by a fixed 5s, while a config commit's durable store writes
took up to 5.1s on a loaded host. The poster proof also drove a stale shared
`ze`. `1acd3d7341` bounds the wait by the case deadline, names any requests
still pending when that passes, and has the poster build its own `ze`.

| Walk | Break | Result |
| --- | --- | --- |
| broken | `demos/terminal/web-config/demo.cjs` writes `Date.now()` and a random number into the page before the CDP screenshot (in place) | "equal authored inputs produced different actual WebP poster bytes" |
| restored | the bytes as committed | `ok` (176.5s, load average 21). The walk's own back-to-back restored leg ran out of its 90s case budget at line 49 under that load; the rerun alone passed |

## P-20 table and SVG, P-36 any signal (2026-11-11)

| P | Observable | Carrier | Break | Red |
| --- | --- | --- | --- | --- |
| P-20 | the comparison table validates raw input | `TestComparisonRefusesLossBeforeSelection/markdown` (`internal/perf/report`) | `markdown.go` `Markdown`: `ValidateResults(nil)` | "lossy raw row was ranked" |
| P-36 | a foreign quiet holder is never signalled | `TestAForeignQuietHolderIsNeverSignalled` (new, `internal/le/job`): the stand-in holder traps and records twelve signals it can survive (HUP, INT, QUIT, USR1, USR2, TERM, CONT, ALRM, PIPE, WINCH, URG, CHLD), and a stop or kill shows in its state and alive checks; the test also requires the holder is alive and not stopped, and the registry unchanged | `registry.go` `reportBusy` sends SIGTERM | "the waiter signalled the foreign quiet holder; it recorded \"TERM\\nTERM\\nUSR2\\n\", want only the test's barrier" |
| P-36 | same | same | SIGSTOP | "the foreign quiet holder was stopped: ps state \"T\"" |
| P-36 | same | same | SIGSTOP then SIGCONT | "... it recorded \"CONT\\nCONT\\nUSR2\\n\" ..." |

Each passes again on the restored bytes. The SVG chart and the table inside the
HTML report have no validation of their own: `writeSVGChart` and
`writeHTMLTable` are called only from `HTML()`, after `HTML()` validates the raw
rows. So the recorded HTML walk (`ValidateResults(nil)` in `html.go`, "lossy raw
row was ranked") is the break for both.

## P-18: the stale generator cuts rebuilt and walked (2026-11-11)

Review Gate round 3 found three generator cuts unwalked: `scale-simulator`,
docker-lab command startup and installer first stop. The generator pinned
hashes the tree has moved past, but each cut's anchor still stands, unchanged,
in the same function. A fourth cut, docker-lab lab-branch startup, was
unwalked and unrecorded too.

| Cut | Site today | Carrier | Break | Red |
| --- | --- | --- | --- | --- |
| installer first stop | `internal/le/setup/docker/kernel/dockerkernel.go` `cancelInstallOnSignal` | `TestInstallSecondSignalEndsWaitingEntry` | already recorded: "Recorded reds for existing carriers, batch of 2026-11-10" (`p18-installer-second-signal`, the same edit to the same unchanged site) | "second interrupt was suppressed while the owned step ignored TERM" |
| scale simulator | `internal/le/test/deployment/l2tpscale.go` `realL2TPScaleSystem.Run` (the simulator command, not the earlier walks' `Start`) | `TestScaleSimulatorCancellationJoinsActualDescendants` | the command context is detached from `ctx` | "canceled simulator waited on a surviving descendant" |
| docker-lab command startup | `internal/le/test/qemu/dockerlab_command.go`, the boot readiness context | `TestDockerLabStartupCancellationStopsOnlyOwnedVM/command` | readiness detached from `ctx` | "own-system startup lost cancellation: context deadline exceeded" |
| docker-lab lab startup | `internal/le/test/qemu/dockerlab.go` `session.waitReady` | `TestDockerLabStartupCancellationStopsOnlyOwnedVM/lab` | readiness waits on `context.Background()` | "readiness detached from the canceled root" |

Each walk overlaid the producer, and the carrier passed again on the restored
bytes. Every cut the P-18 generator names now has an attributed red.

## Review Gate round 4: the P-18 cuts re-walked, the P-36 URG and CHLD walks (2026-11-11)

A reviewer who wrote neither the carriers nor the walks above (though it did
write the P-18, P-20 and P-36 status lines it also reviewed; a separate
read-only agent then checked those lines) checked each generator cut (`tmp/mac-port/logs/10/p18-causal-overlays-generator/main.go`,
thirteen cuts) against today's source: every `Before` anchor still stands in
the function it names. The reviewer re-walked the five detached-context cuts
whose earlier red names no retained log, through `./le test redwalk check`.
Each break is the generator's own one-line `After` edit (patches and logs in
the parent session's scratch, `r4/<name>.patch` and `r4/<name>.log`). Each
clean run passed and each broken run failed:

| Cut | Carrier | Red |
| --- | --- | --- |
| `scale-simulator` | `TestScaleSimulatorCancellationJoinsActualDescendants` | "canceled simulator waited on a surviving descendant" |
| `dockerlab-command-startup` | `TestDockerLabStartupCancellationStopsOnlyOwnedVM`, `/command` red, `/lab` green | "own-system startup lost cancellation: context deadline exceeded ..." |
| `dockerlab-lab-startup` | same, `/lab` red, `/command` green | "readiness detached from the canceled root" |
| `native-host-build` | `TestNativeHostBuildCancellationJoinsDescendants` | "native build waited on surviving descendant" |
| `dockerlab-build-admission` | `TestDockerLabBuildCancellationLeavesOccupiedAdmission` | "Docker-lab admission ignored cancellation: ..." |

The installer's recorded overlay (`pw/p18-installer-second-signal-src/dockerkernel.go`)
differs from HEAD at `cancelInstallOnSignal` only by the removed
`signal.Stop(signals)`, which is the generator's `installer-first-stop` edit.
Its other differences are later HEAD changes to the kernel-release check, a
different function. Its logs show both subtests red with "second interrupt was
suppressed while the owned step ignored TERM", and the restored run green.

P-36: the walks behind `cd124f850c` are retained in the parent session's
scratch (`walks-p36.json`, `walks-p36-logs/`). Each one adds a signal to
`reportBusy` (`registry.go`) after its occupancy report. The carrier is
`TestAForeignQuietHolderIsNeverSignalled`:

| Break | Red |
| --- | --- |
| SIGTERM | recorded "TERM\nTERM\nUSR2\n"; "sent the foreign quiet holder [TERM TERM]" |
| SIGSTOP | "the foreign quiet holder was stopped: ps state \"T\"" |
| SIGSTOP then SIGCONT | recorded "CONT\nCONT\nUSR2\n"; "[CONT CONT]" |
| SIGURG | recorded "URG\nURG\nUSR2\n"; "[URG URG]" |
| SIGCHLD | recorded "CHLD\nCHLD\nUSR2\n"; "[CHLD CHLD]" |

Each restored run passed. `./le test weakened check base ebb5d8e173` is clean,
with 5 changed test files examined.

## P-17: real CodeQL extraction proved in CI (2026-11-11)

The finalized-database check ran in GitHub's `CodeQL Advanced` workflow on two
pushed commits, so the proof below is CodeQL's own extraction rather than a
stand-in executable.

| Run | Commit | Step "Check Go extraction evidence" |
| --- | --- | --- |
| 42933954502 (red) | `44797abe31`, before `a4b8575d14` | "CodeQL query failed before execution: bundled Go library is unavailable: lstat /opt/hostedtoolcache/CodeQL/2.27.4/x64/qlpacks: no such file or directory" |
| repair | `a4b8575d14` | the bundle is the executable's own directory, so the library is `<bundle>/qlpacks` (`.../x64/codeql/qlpacks`) |
| 43000641637 (green) | `c20d1efca7`, holds `a4b8575d14` | "authored sentinel extracted; cache sources excluded", proof `codeql-proof-3545214762`; both Analyze jobs succeeded |

The red run had already got past selection: its environment carries the
patched `GOROOT` under `~/.cache/ze/stdpatch/.../goroot` (`2300efb0f9`), and
extraction and analysis completed before the check refused. The red is
attributed to the library path alone, and the green run is the same workflow
with that repair on the check's path. P-17 is closed.

## P-10: the Mac host's 9p backend reproduces the xattr ELOOP (2026-11-11)

The owner ran the Linux 9p check's script on the Mac (arm64, Colima, Ze's
`runtime` arm64 kernel built that day) through `./le test qemu docker-lab
kernel <k> harness timeout 1200s command ...`, with a static linux/arm64
buildx v0.38.1 lent to the guest under a scratch `HOME`. Each context is read
by the guest docker CLI from `/workspace` over the Mac host's 9p export.

| Builder | Real directory (control) | `cache` a symlink to the host cache |
| --- | --- | --- |
| BuildKit | `sha256:de673604...`, rc=0 | rc=1: "failed to build: failed to solve: failed to read dockerfile: error from sender: failed to xattr /workspace/tmp/session/2026-11-11-100846/scratch/p10mac/link/cache: too many levels of symbolic links" |
| classic (`DOCKER_BUILDKIT=0`) | `sha256:70d80b89...`, rc=0 | `sha256:70d80b89...`, rc=0 |

The journal row's symptom reproduces on the Mac and nowhere else: the same
four builds pass on a Linux host ("P-10: the symlinked cache builds on Linux
over 9p"). The failure needs BuildKit, a symlink in the context, and the Mac
host's 9p server together. BuildKit raises it while sending the Dockerfile,
before `.dockerignore` applies, which is why excluding `cache/` never helped.
The classic builder's tar context does not read the link's xattrs. An earlier
run the same day without buildx answered only the classic legs, and one
before it stopped in the kernel build ("No space left on device") before any
guest booted.

## P-10: repaired, red and green through `Docker.Build` on the Mac (2026-11-11)

The cause, read in QEMU's source (master and v11.1.3): `hw/9pfs/9p-util.h`
defines `O_PATH_9P_UTIL` as 0 where the host has no `O_PATH`, and
`hw/9pfs/9p-util-darwin.c` `flistxattrat_nofollow` and `fgetxattrat_nofollow`
open the entry `O_NOFOLLOW` before reading its xattrs, which macOS answers
with ELOOP on a symlink. Every security model reaches that helper. The Linux
helpers read through `/proc/self/fd`, which is why a Linux host passes.
BuildKit's context walker (tonistiigi/fsutil `loadXattr`) tolerates only
ENOTSUP. The 9p client's `noxattr` mount option is no way out:
`v9fs_listxattr` stays wired as an inode operation and still asks the server.

Repair `8c184b7ed0` (dependency `cd6c0c3705`, `moby/patternmatcher` v0.6.1,
ledger rows approved by Thomas): `Docker.Build` writes the build context
itself as a tar on stdin (`-f <Dockerfile in the context> -`). It applies
`<Dockerfile>.dockerignore` or `.dockerignore` as the docker CLI does, and
writes a symlink as a link entry read by `Lstat` and `Readlink`, so BuildKit
never walks the share. The carriers on this host, each red under a break of
its producer and green restored (`walks-p10*.json`, `walks-p10-logs/`):

| Break | Carrier | Red |
| --- | --- | --- |
| argv back to `-f <Dockerfile> <context>` | `TestBuildSendsContextAsTarWithSymlinksAsLinks` | "... does not end in -, the context on stdin" |
| the walk follows symlinks (`os.Stat`) | same | "link-in is type '0' linking \"\", want a symlink to file.txt" |
| the ignore file not applied | same | "the archive carries cache, which .dockerignore excludes" |
| the Dockerfile's own ignore file not preferred | `TestBuildPrefersTheDockerfilesOwnIgnoreFile` | "the archive carries other.txt, which the Dockerfile's own ignore file excludes" |

The real daemon here (dockerd 29.9.2, buildx v0.38.1) builds from the tar
(`TestDockerBuildStreamsProgressAndRetainsIdentity`,
`TestDockerBuildRetainsImageAcrossRetag`). The changed fixtures were judged
by an independent `ze-test-judge` agent: 20 units approved, none refused.

The defect's own red and green, on the owner's Mac (`a669259023`, script
`p10-mac2.sh`). `TestDockerBuildSendsAContextHoldingSymlinks` (`-tags docker`)
builds through `Docker.Build` from a context holding a `cache` symlink to a
directory outside it. It ran in Ze's arm64 guest through `./le test qemu
docker-lab kernel <k> harness`, with `TMPDIR` on the 9p share, built for
linux/arm64 twice: once with `docker.go` and `docker_build_progress.go` from
`3a66d9d5cd` laid over the package (`-overlay`), and once at HEAD.

| Build | Result |
| --- | --- |
| pre-fix `Docker.Build` | FAIL: "docker build --label failed (exit 1): ERROR: failed to build: failed to solve: failed to read dockerfile: error from sender: failed to xattr /workspace/tmp/p10bx/ctx/TestDockerBuildSendsAContextHoldingSymlinks2541332456/001/cache: too many levels of symbolic links" |
| HEAD | PASS |

On a Linux host the same test is green with either build, since Linux 9p reads
a symlink's xattrs, so the Mac run is the carrier's attributed red.
