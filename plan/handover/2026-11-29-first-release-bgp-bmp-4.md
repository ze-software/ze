# Handover: first-release BGP and BMP, session 4 (2026-11-29, Linux server)

Continues plan/handover/2026-11-29-first-release-bgp-bmp-3.md (the Mac session that stopped on its usage limit); items keep the numbers of plan/handover/2026-11-28-first-release-bgp-bmp-2.md. This session ran on the Linux server, so tests ran in the main checkout and the Mac's server worktree is no longer needed.

## Decisions waiting on Thomas

| # | Decision | Recommendation |
|---|----------|----------------|
| W3 | Add to ai/META-DECISIONS.md, after "no section is exempt, ...": "The one exception is a plain relocation: a spec moved between plan/ subfolders with nothing changed but its own path and the citations that point at it makes no new claim, so the gate stands aside for it." Put to him in session 4, unanswered | Accept as written |
| 5a | Hold history trees (plan/learned, journal, handover, records) back from citation rewrites? | Hold back |
| R | Reload after a boot drop starts the dropped plugin as required and is refused if it fails again | Keep |
| Q | Build the amd64 docker-host image on the server so the netns-only draft bgp-rib-next-hop-connected-implied can run (needs disk) | Needs disk first |
| D | Process-protocol Design decisions row for choice A (optional-only plugin dropped at boot), committed in 8fb182740c | As written |

W1 is settled: Thomas confirmed the route-selection row (f47a0f0c71).

## Landed this session

| Commit | What |
|--------|------|
| f47a0f0c71 | W1 confirmation on plan/records/ruling-bgp-rib-loads-connected.md |
| e753f5b5df | Item 1 review fixes' Linux reds: the server joins its post-startup deliveries on stop; a respawn-limit stop record is cleared atomically; RestoreStopped takes *HeldDown |
| 519cb7e04b | Item 1.2: a non-teardown ingress denial withdraws the routes the UPDATE names (RFC 4271 Section 9); dry run reports withdraw; two doctor codes; reactor test fixture dispatches operator CLI as the operator; judged test changes; RFC8212-3-1 and RFC4271-9.2-4 records re-taken |
| c242c49ffb | RFC4271-9-2, 9.2-4, RFC2918-4-3 re-audited; RFC4271-9-2 proof record for the new test |
| 72982f9b4a | test/plugin/denied-replacement-{loop,policy}-withdraws.ci: red under revert, 80/80 under load |
| 78933aa0dc | RFC 2918 Section 4 quoted exactly in TestRFC2918RefreshRunsCurrentExportPolicy; RFC2918-4-3 re-judged |

## Evidence (Linux)

- plugin/process green; plugin/server green except other sessions' reds (Dissemination* direction tag, TestDeclarationsConfigRefusedReadOnly, TestDeclarationChangesNamesEachDifference, TestJudgeDeclarationAgreesWithTheValidators, TestReloadRollbackOfLostRunningConfigReachesRestart).
- bgp/reactor: every new and changed test green. About 40 reds remain, none on the ingress path: bus phase-6 send-permission and filter reds (RFC9012*, RFC8212Import*, TestReceiveGrantAcceptsUpdateFilteredToken, TestRawSentBefore..., TestLearnedExportWarning..., TestRelayStoredRouteRail...), the four target reds of spec-rfc2545-readvertise-on-condition-flip (visible now the fixture no longer trips the bus gate), export/MRAI/ADD-PATH/LS reds, and TestIncomingPrivateOpenKeepsSelectedGeneration (likely a sampling window; owed -count=20 run, then a judged test fix).
- Interop bgp-addpath-best-path-pmacct: pass (7m52s; red before 519cb7e04b). Docker timings in that run: create <= 5.6 s, start <= 4.4 s (item 3 follow-up data).

## Open

1. Item 4: bgp-protocol feature run, then remove the server worktree .claude/worktrees/bgp-bmp-evidence; .claude/worktrees/item1 (Mac cross-machine worktree) can go too.
2. Item 5b remainder (hook-blocked spec paths; rfc7950 test comment and rfc correction citing a moved spec).
3. Item 5c design pass on spec-snapshot-builds-and-built-commits; items 6a to 6h (BMP to Supported).
4. Item 3 follow-up: re-size dockerCreateTimeout/dockerStartTimeout (2 min each) from logged timings.
5. Found, not fixed: TestHandleRefresh_PeerNotUp (bgp/plugins/rib) negative RFC2918 tag asserts only peerUp=false; install t.Errorf hooks, judge owed (RFC-tagged).
6. Found, not fixed: the reactor test fixture's operator dispatch skips authorization and accounting; no test asserts them there.
