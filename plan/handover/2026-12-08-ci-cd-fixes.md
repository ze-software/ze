# Handover: fix the bugs GitHub CI/CD raised (2026-12-08)

Thomas asked: "fix the bugs raised by the CI/CD on github", then went away.
No spec owns this work. CI logs analysed: push `verify` run 47918756516 on
ab1b1789 (6 shards) and the nightlies qemu-nightly 47865354337,
perf-nightly 47839511644, evidence-nightly 47834104561 (all on 11a7e14).
Re-download a job log with `gh api repos/ze-software/ze/actions/jobs/<id>/logs`.

## Landed

| Commit | What |
|--------|------|
| ebe9897699 | Ten unit tests converted to the pipe-limit and request-interface rulings; fleet device refusals now name `show fleet device \| limit name <name>` |
| 7e07134388 | fib/kernel owns a retained main route named as table 254; netlink IPv6 test asserts the real device |
| d7545b5fe8 | interoplab/pppoe removes Docker's default route before ze dials |
| 65de12228b | test/ui limit tests: EBGP peers get an RFC 8212 policy (config corpus green) |
| bc6831fb31 | journal row + spec-interop-suite-red owns the ADD-PATH origin election defect |
| 57e588d634 | workflowcheck: forwarding commands named by a workflow (`test container-seed fetch`) are accepted; TestEveryWorkflowNativeActionExists green |
| b975d73c8a | interoplab/bgp: ExaBGP profile digest re-pinned after the retired `show bgp peer list` respelling (judged); unlambda lint fix |
| 106156bd8a | interoplab/bgp: item 8 below except the local-pref piece; recorder answers VPN waits in FRR 10.7.1's shapes (judged twice); all judge trailers carried |

Spent approval rows from those commits were not cleaned (the cleanup needs a
compiling tree): rerun the `./le commit approval clean kind weakening session dd0fb11c ...`
lines the commit scripts printed once the tree builds.

## Uncommitted, written, with what each still owes

Judge approvals are recorded in `tmp/commit-weakening-approved-dd0fb11c.md` and
`tmp/commit-rfc-approved-dd0fb11c.md` (commit session namespace dd0fb11c).

1. **Reactor panic containment** (internal/component/bgp/reactor:
   session_panic_teardown.go and its test, session_connection.go,
   peer_initial_sync.go `endSessionAfterSyncPanic`, comments in forward_pool.go and
   session_write_interrupted.go; docs behavior/peer-lifecycle.md, behavior/fsm.md).
   Cause: a forward-worker panic's teardown wrote the Cease through the same
   panicking conn; the second panic escaped the recover and killed the process
   (CI crash in TestBoundCachedPanicStillJoinsEveryOtherFinalWriter, which also
   hid every later reactor test). Reviewed twice; targeted tests
   (`run 'Panic|ClosesBehindStuckWriter|WithoutConnection'`) green.
2. **Reactor initial-sync framing** (peer_queued_announce.go, peer_queued_withdraw.go
   and their tests, new; peer.go, peer_initial_sync.go drains, peer_rib_routes.go,
   reactor_api_batch.go, reactor_api_retired.go, test edits; docs update-building.md,
   api/architecture.md, api/process-protocol.md, rib-transition.md;
   standards/rfc/short/rfc8955.md).
   Cause: a multi-NLRI announce or withdraw command was framed one UPDATE per NLRI
   when it arrived during the initial sync, one UPDATE after it; ExaBGP-compat
   functional test api-attributes-path failed on CI. Now a command is queued
   under one lock hold with one batch number and drained as one run under the
   direct path's buffers and splitter. Two independent reviews applied.
   plan/release/fixes/spec-peer-leaves-the-peer-parser-never-reads.md is amended
   (uncommitted) to record the decision; it still owes a design judge.
   Owed after green: `./le test exabgp api api-attributes-path`.
3. **Stale reactor tests** (relay_recovery_test.go, rfc7606_forward_body_test.go,
   rfc7911_forward_body_test.go, rfc7911_forward_path_id_churn_test.go,
   rfc9072_optional_params_boundary_test.go, rfc4724_rapid_reconnect_test.go,
   reactor_api_retired_boundaries_test.go, rfc4271_incoming_listener_test.go):
   judged and applied. The last full package run still shows three reds:
   - `TestForwardPathIDKeptWhenOneUpdateWithdrawsAndAnnouncesIt`: the judge's
     condition `withdrawn[0] == announced[1]` picked the wrong index (got 0x11b,
     want 0x11c). Assert against the `gone` pair's identity directly.
   - `TestOriginRuntimeActualProviderExpiryAndRestartPreserveOnlySuccessor`
     (origin_runtime_api_test.go): "done" expected, "error" got. Not diagnosed;
     check whether item 2 (opQueue and peerOp changes) causes it.
   - `TestAcceptedDynamicCorrectionStartsWaitingMembers`: race detected
     (`planDynamicGroupsLocked` against `applyHotSwappableSettingsTracked` and
     `swapPeerJournaledWithGraphDiff`). Not diagnosed; likely committed code.
   The whole package also exceeds the 20-minute go test timeout at load ~20
   (not a hang: parallel tests waiting). Then re-take the discrimination
   records the commit gate prints (RFC7606-5.1-2, RFC7911-2-2, RFC4724-4-1, and
   the gr/rib units of item 4), run the reactor lint, and commit items 1 to 3.
4. **CI lint findings** (138 from verify shard 1): all fixed across ~40 packages.
   Behaviour changes: `ErrNoProcessServing` and `errNoFilterProcess` replace
   nil,nil in plugin/process and plugin/server (judged); `RunManagedClient` takes a
   pointer; `implicitSection` returns (node, kept, err); VPP startup feature
   registration goes through `register`. RFC-tagged gr/rib call-site edits (unparam)
   judged and approved, plus two applied lint edits in rib tests.
   Owed: `./le go lint run scope "<packages>"` and `./le test unit pkg` per touched
   package: bfd/cmd, bgp/config, bgp/rib, bgp/server,
   bgp/plugins/{rs,cmd/rib,cmd/peer,filter_path_asn,gr,rib}, cli/sshclient,
   command/grammar, config, config/{storage,cli,yang,yang/compiler}, doctor,
   firewall, host/trend, ike/cmd, lg, managed, iface,
   plugin/{all,doctor,registry,server,process}, vpp,
   core/{configtext,configupload,gptdisk,rib/locrib,shacrypt}, le/cli/grammar,
   le/doc/{wiring,yangcontract}, plugins/{connected,firewall/nft,redistribute},
   test/fixture, pkg/plugin/{rpc,sdk}, cmd/ze, cmd/ze/hub. Then `./le rfc record`
   for the stale gr/rib records the commit gate prints, then commit.
5. **qemu-nightly harness** (internal/le/test/qemu alltests files,
   functional/budget.go, .github/workflows/qemu-nightly.yml 5400s to 9600s,
   container-seed step, four suites moved to per-test namespaces, native-install
   tests skip-env ZE_QEMU, docs qemu-integration.md). Unit runs red only from
   another session's new untracked `smoke` suite ("a declared functional suite is
   neither run nor excluded: smoke"). The native-install skip-env still owes a
   ze-test-judge.
6. **evidence-nightly integration** (gates.go `KernelSuite`, guest per-package caps,
   evidence-nightly.yml iface step restored, PPPoE tests skip only on a vendor
   kernel lacking original-resource PPP: `OriginalPPPSupportAbsent` in
   l2tp/ppp/kernel, `skipWithoutOriginalPPPSupport` in iface; interop job budget
   9000s to 14400s, 300 minutes). Judged. Owed: `./le test unit pkg` for
   le/test/integration, le/test/qemu, l2tp/ppp/kernel (green), and
   `sudo -E env "PATH=$PATH" ./le test integration iface` on this Ze kernel host
   (ten PPPoE tests must run, not skip). The workflowcheck red landed fixed in
   57e588d634. docs/architecture/testing/ci-workflows.md does not yet name the
   container-seed step in the needs-linux job; add it with item 5's commit.
7. **kernel-labs fixes**: internal/test/fixture/rib_import_daemon_fixture.go
   (policy statement path), drafts under test/draft/plugin/*-bus-endpoint.ci and
   test/draft/firewall/firewall-legacy-table-removed-with-no-config.ci, docs
   plugin-overview.md and system-architecture.md. Owed: `./le test qemu ci test <path>`
   for each (QEMU runtime-kernel guest), then move each draft over its live file
   (dropping the `-bus-endpoint` suffix), then commit.
8. **Interop scenarios**: landed in 106156bd8a except the local-pref piece.
   Still uncommitted: bgp-local-pref-strip-gobgp re-pinned to the bgp-rib relay
   with next-hop self (internal/le/interoplab/bgp check_rfc.go,
   check_local_pref_wire.go and its test, the scenario's ze.conf; RFC-tagged
   checkLocalPrefStrip, judged, RFC approval in the dd0fb11c ledger). The commit
   gate refuses it until the RFC4271-5.1.5-2 mutant record is re-taken; the
   gate prints the `./le rfc discriminate` and `./le rfc record` lines, and the
   record's break is the LOCAL_PREF suppress in applyFactsLocalPref. Red until a
   lab recording is refreshed: `TestLocalPrefStripReplaysTheLabRecording`.
   Owed: `INTEROP_SCENARIO=<name> ./le test integration interop` for each changed
   scenario (one at a time, Docker on the Ze kernel: bgp-4byte-asn-frr,
   as112-redistribute-origin-custom-frr, isis-lan-dis-frr, isis-max-metric-frr,
   frr-software-version, bgp-as-migration-local-as, bgp-md5-auth-frr,
   bgp-prefix-sid-duplicate-tlv-frr, bgp-prefix-sid-malformed-frr, both SRv6
   next-hop scenarios, bgp-local-pref-strip-gobgp), refresh the local-pref
   recording (needs its own judge), re-take the RFC record, commit the
   local-pref piece, then mark the md5 journal row in
   plan/journal/session-never-establishes-with-the-peer.md fixed.
   A VPN absence wait can only pass once FRR holds an RD table in that family
   (FRR prints bare `{}` for an empty VPN RIB), so a new scenario needing VPN
   absence must first prove a control route there, as prefix-sid-malformed does.

Test-judge trailers already carried by 106156bd8a (kept for reference):

- Test-judge: internal/le/interoplab/bgp/check_extras.go (bgp-4byte-asn-frr): the old needle 4200000000 is no ASN either config sets; FRR 10.7.1 bgp_show_peer prints remoteAs/localAs via asn_asn2json and 4byteAs advertisedAndReceived, so the new needles plus Established prove more.
- Test-judge: internal/le/interoplab/bgp/check_extras.go (as112-redistribute-origin-custom-frr): the old needle 112 contradicts the scenario (origin 65001 replaces 112 over iBGP); "string":"65001" pins the whole AS path.
- Test-judge: internal/le/interoplab/bgp/check_extras.go (isis-lan-dis-frr): .00-01 is fragment 1 of a non-pseudonode LSP; ze-lan.03-00 to .06-00 can only be a pseudonode LSP Ze originated as DIS (FRR lspid_print, Ze nonZeroCircuitPseudonode).
- Test-judge: internal/le/interoplab/bgp/check_isis.go (isis-max-metric-frr assertion 3): 0000.0000.0000.0003 is no valid LSP ID; "lsp-id": "0000.0000.0003.00-00" is FRR's router LSP as Ze prints it.
- Test-judge: internal/le/interoplab/bgp/check_softver.go (frr-software-version): FRR 10.7.1 bgp_capability_software_version accepts both forms, so the NOTIFICATION 2/0 expectation is wrong against the pinned peer; Established plus the stored "Ze/0.1.0" matches the source.

## Decisions waiting for Thomas

| Decision | Where | Recommendation |
|----------|-------|----------------|
| ADD-PATH: two API-originated paths of one prefix reach a bgp-rib-fed peer as one path. Fix by a path dimension on the selected rail (touches pkg/plugin/rpc), by keeping path-id origins on the direct rail, or by declaring it unsupported | plan/release/validation/spec-interop-suite-red.md, "Open question: ADD-PATH origination on a RIB-fed peer" | A (path dimension) is closest to RFC 7911 Section 5; B is smallest and restores the 2026-10-17 behaviour |
| Add Python and a pinned ExaBGP to the docker-host guest image (new third-party build input), or gate the 41 python3 .ci tests | qemu-nightly needs-linux: bus-dynamic-peer, filter-wire-*, bgpls-vpn-exabgp-single | Add to the image: the ExaBGP test's contract forbids a skip |
| The plugin suite in the QEMU guest still shares the root namespace (three tests need it: ddos conntrack ring, privilege-drop), so its leaked veths still break later plugin tests | internal/le/test/qemu `vmSuites` | Per-test conntrack setup in the runner, so the suite can move to per-test namespaces |
| perf-nightly fails until test/perf/history/ze.ndjson is recorded on the Mac and committed | perf-nightly | Thomas's action |

## Not fixed, found on the way

- Security review flags (not this session's files): unsigned device-specific
  update handlers in the vendored gokrazy update.go, and `"NoPassword": true` on
  the new untracked deploy/appliance/docker-host/config.json update endpoint.
- softver.go and the ze-softver.yang encoding description still say FRR refuses
  the draft form (FRR 10.7.1 accepts both).
- Post-edit hook: goimports (go1.26 x/tools) rewrites a multi-line
  `return &A{...}, &B{...}` into a form gofmt (go1.27.2) rejects
  (internal/le/hookruntime/postwrite.go `postFormatGo`).
- A lint agent's python heredoc edits were refused as writing tmp/spec-design/
  (a probable hook false positive).
- Remaining nightly singles not root-caused: about 20 qemu needs-linux tests,
  evidence interop bgp-graceful-restart-frr, the bgp-holdtime-deadpeer-frr
  checker race, ospf-lfa-frr lab topology, and two PPPoE IPv6CP gaps owned by
  spec-l2tp-ipv6-subscriber.
