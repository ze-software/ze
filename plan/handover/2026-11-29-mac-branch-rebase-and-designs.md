# Handover: Mac Codex branch rebased onto main, four fix designs in judgment

Written 2026-11-29 by the session that rebased the Mac branch. Context limit reached; continue in a fresh session.

## Where the work is

- Worktree: `.claude/worktrees/yang-enum-agreement-b53463c3` (detached HEAD, tip `a636a1d787`).
- Thomas rebased the Mac branch (old tip `81da568070`, base `00c5565ad9`) onto main `95e8d3cc6e`. Old-to-new hash map: matched by subject, 115 commits; the YANG spec already cites the new hashes.
- The branch is NOT on main. Landing is Thomas's: from the main checkout, `git merge --ff-only <worktree HEAD>` (`git rebase` refuses on the dirty shared tree). It refuses while main's uncommitted files overlap branch files (15 at rebase time). If main moved, the branch needs another rebase first (Thomas runs it; conflicts resolved by agents in the worktree).
- Tests in the worktree: the auto-mode classifier refused `./le test unit pkg` there. Thomas has not yet granted it.

## Commits added on the branch after the rebase

| Commit | What |
|---|---|
| `689839b28f` | YANG enum spec bookkeeping (rebased hashes, procfs design row, two journal rows, Blocker text), six daemon features supported -> experimental, core-design ADD-PATH recovery limitation restored |
| `444d8a4259` | Route-refresh export spec: design approved by independent judge (digest 6beaa36afa85) |
| `49ab0f6a77` | Archive credentials design repairs + rfc7617 summary |
| (next) | Login identity design repairs + rfc7235 / openconfig-gnmi-authentication summaries + rfc8522 row |

## Uncommitted in the worktree at handoff

```
## HEAD (no branch)
 M docs/architecture/api/architecture.md
 M docs/architecture/bgp/interface-event-reactions.md
 M internal/component/plugin/server/startup.go
 M internal/component/plugin/server/startup_optional.go
 M internal/component/plugin/server/startup_optional_test.go
 M internal/component/plugin/server/startup_removal.go
 M plan/release/fixes/spec-bgp-link-local-only-next-hop.md
 M plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md
```

- `internal/component/plugin/server/startup*.go`: "is this the boot start" decided once (`configureConfig.initialBoot`); test change approved by ze-test-judge (row in the worktree's `tmp/commit-weakening-approved-94f3d2a7.md`). Owed before commit: `./le test unit pkg path ./internal/component/plugin/server/` and `path ./internal/component/bgp/reactor/`, lint scope `./internal/component/plugin/server/...`. Commit carries one `Weakening-approved:` line for `server.TestOptionalOnlyStartupsIsBootOnly`.
- RFC 2545 spec and `docs/architecture/bgp/interface-event-reactions.md` (FRR 10.7.1 Facts) and `spec-bgp-link-local-only-next-hop.md` (two one-line fixes): a fifth repair agent was running at handoff; its result is not known to this file. Read the spec's state and run `./le spec design check` on it.

## Design state per spec (all in plan/release/fixes/)

| Spec | State | Open for Thomas |
|---|---|---|
| spec-bgp-refresh-reapplies-export-policy | Judge approved, "ready to present" | Terminal approval |
| spec-config-archive-location-credentials | Refused 3x; paused | C-4: where a bare token from a legacy URL goes ((a) password with empty username, recommended; (b) path-aware sensitivity; (c) username documented as clear). Also C-1 was shown to him with a false VyOS fact (VyOS nests credentials under authentication); correction note beside C-1. Repair still owed after C-4: refusal fix for `http://user:pass@host` must move to https; `file://` userinfo fix is the location alone; text true under the chosen C-4 only. Then widen to the container registry client (`internal/plugins/container/registry` Credentials.basic accepts colon/control chars: RFC7617-2-4/2-5). |
| spec-login-identity-for-looking-glass-and-gnmi | Refused 3x; fourth judge was running at handoff (digest 8920674c67be) | C-1 browser answer (303 / 401+Basic / 200 overlay; overlay unused today), C-2 token vs bearer, C-3 credential-mode statuses, C-4 gNMI unset auth-mode (user vs none), C-5 Basic vs Bearer header, C-6 the unconfirmed 2026-10-31 quote, C-7 approve departs rows |
| spec-rfc2545-readvertise-on-condition-flip | Refused 4x; fifth repair running | S-1 AC-1 survivor-clause scope change; C-6 hidden refresh-selected command + markers vs public flag. Proposed split into child specs expected from the repair agent (needs Thomas). |
| spec-yang-enum-vocabulary-agreement-gate | in-progress | C-2: End-of-RIB overtaking retained route (journal row 2026-11-29 in marker-overtakes-the-queue-it-brackets.md) |

## Owner questions asked and unanswered

1. Archive C-4 (above).
2. IPsec in the first release: recommended Experimental (146/549 vpn-endpoint MUSTs unproven, 12/13 IPsec declarations without runs, ~53 journal rows). If Experimental, `features/path-mtu-diagnostic-for-ipsec-tunnels.md` goes to experimental; then the `rfc/profiles/vpn-endpoint.md` "Release | yes" vs Experimental conflict is the next question.
3. Did Thomas say the 2026-10-31 login quote?
4. Permission to run scoped tests in the worktree.
- Proposed (not asked): keep `features/chaos-mcp.md` Supported (dev tool, complete, not shipped).

## Owed work found, not yet done

- RFC-tagged tests for met-but-untested MUST rows in rfc7617, rfc7235, openconfig-gnmi-authentication (`./le rfc check` names 14); existing tests that could carry tags are listed in the summary agent's notes: gnmi tls_test.go TestServeTLSWithValidMaterial / TestServeRefusesUnloadableTLSMaterial, security_test.go TestServeNonLoopbackRequiresAuthAndTLS, telemetry exporter TestServer_BasicAuth.
- `TestRFC8522JSendEnvelopeAndTiming` positive tag claims "client errors return HTTP 400" but checks one invalid ping host: claim correction needs ze-test-judge + `./le rfc record`. `writeRFC8522Error` doc comment omits 429/401.
- The rebase restamped commit dates, so Doc reviews dated 2026-11-28 on branch-touched feature declarations read as older than the change (`./le feature check` will refuse them); reviews must be redone, not redated.
- Spec-edit hook defect: agents satisfy the producing-source read gate by reading the first lines of 60-80 files; the gate accepts any range, so it proves nothing about what was read. Needs a journal row (hook class) owned by a tooling spec.
- `./le rfc check` also reports many pre-existing stale audit verdicts tree-wide (not caused by this work).
- Scratch: the session scratchpad holds `gnmic-src/` (verified gnmic v0.49.1 sources), `rebase-hash-map.txt`, `rfc-check.txt`; disposable.

## Added after the handover was first written

- **Thomas ruled: do not split spec-rfc2545-readvertise-on-condition-flip.** The proposed child specs (link-scope publication order; refresh bracket carries the whole family) stay inside the one spec. Write this into that spec's scope (not a design-page decision) once the branch rebase is done. Commit `b4a91387f6` on the branch carries the fifth repair whose report proposed the split; remove the split proposal text if the spec carries it.
- **Branch rebase onto main is stopped at commit 12 of 122** (branch commit `95b5c645ac` "Exercise BGP routing proofs through declared bus and session paths"), conflicting with main's `519cb7e04b` ("bgp: an ingress denial withdraws the route it replaced") in six reactor tests: llgr_down_writer_test.go (7 hunks), llgr_lifecycle_writer_test.go (7), low_live_validation_cleanup_test.go, rfc2545_neighbor_late_discovery_test.go, rfc2545_neighbor_transition_test.go, rfc7947_filtered_received_test.go (1 each). Several are RFC-tagged: the merge must keep what both sides prove; ze-test-judge where an assertion changes; fresh `./le rfc record` and scoped test runs afterwards. Thomas runs `git add` / `rebase --continue` (agents may not stage).
- **RFC 2545 design** owes a fifth independent judge on the text at `b4a91387f6`.
- **Login design** fourth judge refused on wording only: C-4 row of Choices has a missing cell separator; C-5 (Basic) still attributed to D-rows in eight places; C-1 untagged in the lg/auth.go and web-interface.md Files to Modify entries; the rfc7235 row already names this spec as owner (two statements say it does not); AC-23 says "(a)" where the rest says "(a) and (b)". Then a fifth judge.
- **Branch commits since:** `e6bcb732f2` plugin/server initialBoot (tests still owed), `0015807b50` RFC 2545 + gnmic and FRR facts prose, `b4a91387f6` RFC 2545 fifth repair. These hashes change again when the rebase completes.
