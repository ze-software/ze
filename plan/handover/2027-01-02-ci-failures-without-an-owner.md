# Handover: CI failures that no session owns

**Spec:** none
**Branch:** main
**Goal:** find the failures on GitHub CI, report each one to the session that works on
that area, and fix the others once Thomas approves.

## The role, and its limit

Thomas opened a session on 1 January 2027 with this role. His words, in that first
message: "You are not to take on some work or fix things without getting authorization
explicitly from me before doing the work." So:

- Reading CI, diagnosing, and reporting to an owner need no approval.
- Each fix needs his approval. Approval of one fix does not cover the next.
- On 2 January he was asked to approve edits 1 and 2 below and the VPP report. He
  ordered the VPP report, which is sent. He has **not** approved edit 1 or edit 2.
- Push only when he orders it.

## Status

Done:

- Shared route without a gateway: fixed in 44da512e63, pushed.
- `l3vpn-pe-vpp-frr`: reported on 2 January to the session "vpp image in", which owns it.
  It is point 9 of `plan/handover/2027-01-02-ipsec-after-the-restart.md`.
- Config tests without an interface backend (from 142da5c3ea): the session "Spec iface
  apply on device appear" owns them and committed ef3dc3f6b5. One test was still red on
  the Mac before that commit, `TestRedistributeInstanceDestinationNeedsItsBlock`. It was
  reported to them, and its present state is not checked.

In progress: nothing. No uncommitted change belongs to this work.

Not done, and the spec that owns it: the three BGP and OSPF interop failures, in
`plan/release/validation/spec-interop-suite-red.md`, "1 January 2027".

## Remaining 1: the RADIUS interop nightly, 0 of 9 pass

It passed on 24 December (736ba2b0a4) and has failed each night since 25 December
(75a538bbec). Read from logs and code. **Not confirmed by a run.**

1. Each scenario opens with a login as `localop`. FreeRADIUS ignores that user on
   purpose (`test/interop-radius/site-default`), to prove that the local login works.
2. Since 26ec6679fc, a server that leaves a request unanswered is marked down, and Ze
   checks it at once (`ServerMonitor.watch`).
3. The next login is `radiusop`. While the only server is down, Ze asks the local users.
   `radiusop` is one of them with another password, so the login is refused.
4. FreeRADIUS did answer the check, with a reject, which counts as an answer. In the one
   scenario read in detail, `radius-admin-chap-hashed`, no `radiusop` request from Ze
   reached FreeRADIUS.

Open question: the check should bring the server back after one round trip, so find out
why that is too late. A delayed reject from FreeRADIUS is one candidate, not checked.
Other commits in the range, if the cause is different: 2140d2b7f8, be76d27791.

The product behaviour is Thomas's design (`docs/architecture/aaa-tacacs.md`, "Server
order while a server is silent"), so the proposal changes only the lab. Its effect on an
operator: if a RADIUS server ignores one user name, the logins of everybody go to local
passwords until the check is answered.

Steps:

1. Run `radius-admin-pap-freeradius` unchanged and read `show aaa servers` between the
   two logins.
2. If the cause holds, make edit 2.
3. Run all nine scenarios.

`assertFilterIDProfile` also logs in as `localop`, so a RADIUS login after it needs the
same wait.

## Remaining 2: unit tests that fail on each push

Newest finished run read: 53222437974, 2 January 00:23. Run 53274103829 was still going
at 09:00. **Read its result first**: some rows may be fixed.

| Test | Cause | Next step |
|------|-------|-----------|
| `TestWriteUpdateBodySendsBridgeOriginatedSet` | 8089646c1f publishes the counter at 0; the test expects no counter | Edit 1. RFC 9774 test: `ze-test-judge` must approve it |
| `TestStandaloneRefreshAnswerPrecedesItsEvents`, `TestStandaloneHeldEventsAreNeverLost` | The test event has `peer.address`; Ze reads `peer.remote.address` | Edit 3 |
| `TestEveryFindingTextFieldIsClassified` | 233558f568 added `exposedsurface.Finding` with `Func` and `Problem`, which the error inventory does not classify | Read how the report prints both, then classify them in `internal/le/arch/errorinventory` |
| `TestScriptReadsRefreshAnswerBeforeItsEvents` | Likely an ordering race in the test, not proven | Diagnose |
| `TestPolicySetSyntaxRefusals` | The refusal text lacks "write:" | Decide whether the message or the test is right |
| `TestGatedPluginTableMatchesManifest` | `gated_plugins_gen.go` is stale | `./le plugin gated-table update`, if no session has done it |
| `TestTheErrorInventoryCheckIsListedInTheGateMap` | `internal/le/arch/metricform/register.go` has no `// ze point:` binding | Find the session that wrote it |
| `TestTheRealCheckoutPassesTheRatchet` | 246 unexplained sleeps, limit 244 | See `plan/handover/2026-12-30-test-sleeps-and-pool-shards.md` |
| `TestCompletionCallbackAnswersWithinBudget` | Median 102 ms, limit 100 ms, on the CI runner | Diagnose |
| `TestIntegrationNeighbourWatchSeesPreexistingEntry` | An unrelated neighbour change came before the delete | Diagnose; likely timing |
| `TestAPublishedNarrowScopeJudgesOnlyThatPackage`, `TestAPublishedWidenedScopeStillFallsBackToTheWorkingTree`, `TestReportAnswersTheWholeTreeAtExitZero` | Not diagnosed | Diagnose, in `internal/le/arch/enumeration` |
| Home page browser tests: `TestFrontPageReachesAllOfTheHomePage`, `TestHomeOpeningShowsOverviewAndRecording`, `TestHomepageRouterLabStartsOnClick`, `TestRouterLabResumeFollowsTheLabBuild` | Probably older than the new slides, not proven | Ask who changes the website |

This table lists failed Go tests only. Checks that are not Go tests can be red too, the
documentation checks among them. They were not read for this run.

## Remaining 3: other findings, none approved

- Race tests parts 1 and 3 ran out of time (about 142 minutes) in the runs read on
  1 January, so CI never judged them.
- `TestFIBECMPMemberLabelsOnWire` fails on Ze's 7.4 kernel where the test itself deletes
  the route ("no such process"). Suspected fault of the test, not proven.
- On a kernel without next-table support the operator sees only "invalid argument": the
  kernel answers EINVAL, and Ze explains only EOPNOTSUPP (`internal/plugins/fib/kernel`).
- Nightlies of 1 January, seen in the logs and not diagnosed: no `git` in the guest,
  `TestLibraryAnswersEachCall`, `TestTacPlusNGInteropSourceAddress`,
  `TestHeldRoutesComeBack`, `TestVPPStartupRuntimeGatesReadinessAndStats` (nil pointer),
  a MAC restore test that picks `ip6tnl0`, and a perf check that cannot detect a
  regression yet.
- `lg-simulated-network` (intermittent), and `TestWebConfigJourneyOwnsStartup` (web not
  ready within 3 seconds).

## Files already handled

- `internal/le/interoplab/radius/checkers.go`: the login sequence of each scenario
- `test/interop-radius/site-default`: which users FreeRADIUS ignores
- `internal/component/aaa/server_monitor.go`: marking a server down, and its check
- `tmp/ci-triage/`, on the Mac only and not in git: the CI logs, among them
  `53222437974.log` and `n53131353538.txt`

## Edits, each one after Thomas approves it

EDIT 1: `internal/component/bgp/reactor/rfc9774_as_set_bridge_test.go`, in
`TestWriteUpdateBodySendsBridgeOriginatedSet`. Replace

```go
		assert.Nil(t, vec.get("default"), "exempted bridge route must not increment withdrawn counter")
```

with

```go
		withdrawn := vec.get("default")
		require.NotNil(t, withdrawn, "the counter of an instance is published at zero")
		assert.Zero(t, withdrawn.Value(), "exempted bridge route must not increment withdrawn counter")
```

The test has an RFC tag, so check whether it needs a new discrimination record
(`ai/rules/rfc-compliance.md`).

EDIT 2: `internal/le/interoplab/radius/checkers.go`, at the end of `assertLocalControl`,
before its last `return nil`. Wait, with a limit, until `show aaa servers` lists the
server as up, and fail with the last answer when it does not. The code is not written:
step 1 of "Remaining 1" decides if this is the right fix.

EDIT 3: `internal/exabgp/bridge/bridge_event_hold_test.go`, in `holdTestBatch`. Replace

```go
"peer":{"address":"`+peer+`"}
```

with

```go
"peer":{"remote":{"address":"`+peer+`"}}
```

## Then

```
./le test unit pkg path ./internal/component/bgp/reactor/ run TestWriteUpdateBodySendsBridgeOriginatedSet
./le test unit pkg path ./internal/exabgp/bridge/ run TestStandalone
RADIUS_INTEROP_SCENARIO=radius-admin-pap-freeradius ./le test integration interop-radius
```

Give each unit test command 10 minutes. The RADIUS lab needs Docker. Remove this file
when each item has landed or has an owner.
