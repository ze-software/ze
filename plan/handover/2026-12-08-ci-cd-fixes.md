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
| 40cb68e238 | docker-host guest image carries Python 3.12 (static), ExaBGP at the bgpls-vpn-exabgp-single oracle commit, and GNU env (Thomas decided A); image built, key 5b6d1626f26c2f83 |
| 7c4bd89c82 | items 5 and 6: guest harness runs again (smoke suite excluded with its reason; crash that hid later tests fixed; four unnamed integration packages placed; config-push fixture uses the product schema; hugepages fixtures set GORACE atexit_sleep_ms=0); plugin suite per-test netns with netns-conntrack and daemon=root options |
| 5443d9c57f | test/runner: every child of a dropped netns test runs as the test user (helpers got root and were refused by the dropped daemon's store); bus-dynamic-peer and bgpls-vpn-exabgp-single PASS in the guest |
| a483197c59 | test/plugin: the five tests that needed the guest root declare netns-conntrack or daemon=root; each PASS in the guest |
| 14612e1cde | test/runner: noctx lint fix in the netns credential tests |
| 6ecb6f7e10 | items 1 to 3 below: reactor panic containment, initial-sync framing, the three reds, and the ADD-PATH forward path-id fix (ze rewrites received Path IDs to its own outbound ids; outbound id 0 is reserved, so the first forwarded id is 1); the ADD-PATH origin rail decision; the judged addpath-departure .ci updates |
| 64cfbe2ee4 | lint: CI shard 1 findings fixed (item 4); 59 RFC proof records re-taken, 9 of them as hand-written mutant re-takes of the recorded breaks and 7 moved to the function that now holds the logic (onSessionDownPlan, gatherKeyCandidatesForLocked); rfc9494_omitted_gr_family_test.go committed whole with another session's stale-level edit |
| b48496748a | fixture: the declaration-query test dispatches its child from TestMain (the last shard 1 tparallel finding); the LDP neighbor and sFlow agent-address fixtures answer the declaration query before live work (four .ci pass in the guest) |
| 96a103f815 | journal: bgp-md5-auth-frr row marked fixed (passes 2026-12-09) |
| e62dc05d73 | item 7 done: kernel-lab drafts promoted over test/firewall/firewall-legacy-table-removed-with-no-config.ci, test/plugin/sysrib-feed-restart-forked.ci, sysrib-forked-producer-kernel.ci and sysrib-slow-reader-reset.ci (each passes in the guest); the sysrib restart fixture expects doctor-plugin-stopped (judge approved); the rib import fixture walks the policy statement path (static-import-filter-distance and its -forked twin pass in the guest) |
| 1e632b5ae9 | kernelcap/loader integration test links the kernel interface backend (the kernel-module row was red: the traffic backend brings the interface selector with no backend) |
| 1a136fc89e | `./le test integration` kernel rows build with the feature tags, from one derivation shared with the guest (testintegration.IntegrationTags) |
| 34f2e8e1c8 | test/reload/ipsec-added-live.ci: a ready= barrier on the responder (a start-order race on the work dir store in the guest) |

Spent approval rows from those commits were not cleaned (the cleanup needs a
compiling tree): rerun the `./le commit approval clean kind weakening session dd0fb11c ...`
lines the commit scripts printed once the tree builds.

## Uncommitted, written, with what each still owes

Judge approvals are recorded in `tmp/commit-weakening-approved-dd0fb11c.md` and
`tmp/commit-rfc-approved-dd0fb11c.md` (commit session namespace dd0fb11c).

1. **Reactor panic containment**: done, landed in 6ecb6f7e10. A forward-worker
   panic's teardown no longer writes the Cease through the panicking conn.
2. **Reactor initial-sync framing**: done, landed in 6ecb6f7e10. A multi-NLRI
   command arriving during the initial sync is queued under one lock hold and
   drained as one run. plan/release/fixes/spec-peer-leaves-the-peer-parser-never-reads.md
   still owes its design judge for the recorded decision.
   Still owed: `./le test exabgp api api-attributes-path`.
3. **Stale reactor tests and the three reds**: done, landed in 6ecb6f7e10,
   together with the ADD-PATH forward path-id fix. Ze rewrites each received
   Path ID to its own outbound id, outbound id 0 is reserved, and the first
   forwarded id is 1. The judged addpath-departure .ci updates landed with it.
   Held back, uncommitted: test/plugin/adj-rib-in-replay-addpath-source.ci
   (judge-approved new ids 00000002180A0000 and 00000003...) and its fixture
   comment in internal/test/fixture/plugin_fixture_01_adj_rib.go. They owe three
   `./le rfc record` re-takes once the functional test can run (it is blocked by
   the rename, see "Blocked by the CLI command and pipe rename"):
   RFC7911-2-2 positive, RFC7911-3-1 positive and negative, with the route
   revert producer internal/component/bgp/reactor/session_write.go::Session.writeUpdateBody.
   Then commit the .ci and its fixture comment.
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
   test/fixture, pkg/plugin/{rpc,sdk}, cmd/ze, cmd/ze/hub.
   Status on 2026-12-09: landed in 64cfbe2ee4 with the 59 re-taken proof
   records, and the last tparallel finding in b48496748a. The re-lint of the 41
   packages shows further findings CI never listed (see "Not fixed, found on
   the way").
5. **qemu-nightly harness**: landed in 7c4bd89c82, 5443d9c57f, a483197c59 (the
   five root-guest plugin tests, each PASS in the guest, promoted;
   `TestThePluginTestsThatNeededTheGuestRootDeclareWhatTheirNamespaceNeeds`
   green) and 14612e1cde (noctx lint in the netns credential tests; the scoped
   lint of internal/test/runner and internal/le/test/qemu reports 0 issues).
   The guest plugin suite is done: test/reload/bus-list-reload.ci,
   test/static/static-rollback-keeps-committed.ci and
   test/ui/ze-stripped-optional-provider.ci pass in the guest, and
   test/reload/ipsec-added-live.ci passes after 34f2e8e1c8.
   `filter-wire-batch`: cause found and fixed in b0c679782b (every session
   reaching Established compiled the whole bus delivery graph; 70 at once held
   each first route 15 to 20 s on 8 vCPUs; now one shared compile per
   generation, first route 0.6 s after Established in the guest, every check of
   the test green in a traced copy). The live test is red again for another
   reason: it polls `show bgp peer | extensive`, which another session's
   in-progress command rename refuses ("unknown pipe operator: extensive"); that
   rename owes the test's conversion (`show bgp | peers` returns a list of rows).
   Rerun `./le --name session test qemu ci test test/plugin/filter-wire-batch.ci`
   once it is converted. The traced copy
   test/draft/plugin/filter-wire-batch-trace.ci (gitignored) and tmp/fwb-trace/
   are diagnostics, removed once that rerun is green. Step 2 (compile over peer
   classes) is plan/post-release/engineering/spec-bus-graph-peer-classes.md,
   status design, awaiting its design judge and Thomas's approval.
6. **evidence-nightly integration**: landed in 7c4bd89c82. On 2026-12-09
   geodns passes, kernel-module passes after 1e632b5ae9, and imagestore and cos
   pass in the guest (run through the docker-lab harness with the patched Go
   copied into tmp/qemu/_guest-go, since removed). Thomas ran
   `sudo -E env "PATH=$PATH" ./le test integration iface` on this Ze kernel host
   on 2026-12-09: all four iface packages pass as root (the PPPoE tests' only
   skip is a kernel without Ze's PPP support, which this host's 7.3.0-ze has).
   That run's argv still showed `-tags integration` alone, so the le it used
   predates 1a136fc89e; nothing else is owed.
7. **kernel-labs fixes**: done, landed in e62dc05d73. Each promoted draft passes
   in the guest.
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
   scenario still blocked (one at a time, Docker on the Ze kernel: both SRv6
   next-hop scenarios, bgp-local-pref-strip-gobgp), refresh the local-pref
   recording (needs its own judge), re-take the RFC record, then commit the
   local-pref piece.
   Rerun on 2026-12-09, each PASS: as112-redistribute-origin-custom-frr,
   isis-lan-dis-frr, isis-max-metric-frr (it passed; its exit code 1 came only
   from `docker rm` cleanup timeouts), frr-software-version,
   bgp-as-migration-local-as, bgp-md5-auth-frr, bgp-prefix-sid-duplicate-tlv-frr,
   bgp-prefix-sid-malformed-frr. Earlier, bgp-addpath-frr and addpath-zero-id-frr
   passed. bgp-4byte-asn-frr passed on 2026-12-09 too. The md5 journal row is
   marked fixed in 96a103f815. Blocked by the rename (next section): both
   SRv6 next-hop scenarios and bgp-local-pref-strip-gobgp.

## Blocked by the CLI command and pipe rename

Another session's command and pipe rename is in progress: the old
`show bgp peer` command is retired and the `limit peer` pipe operator is
unknown, while internal/le/interoplab still holds 53 uncommitted files of its
conversion. Rerun each of these once the rename lands:

- Interop scenarios bgp-paths-limit-frr, bgp-srv6-next-hop-identity-frr,
  bgp-srv6-next-hop-identity-unchanged-frr and bgp-local-pref-strip-gobgp. Their
  readiness probe fails with `"show bgp peer" is retired`.
- Functional tests addpath-departure-rr-addpath-receiver,
  addpath-departure-rr-addpath-receiver-vpn, addpath-identifier-zero-forwarded
  and adj-rib-in-replay-addpath-source (its three record re-takes wait on this,
  item 3).
- filter-wire-batch (item 5).
- The LLGR stale-level reactor test (TestLLGRActualDownKeepsWriterOwner). The
  6ecb6f7e10 body names its cause: another session's uncommitted RIB row change
  nests stale-level under attributes, and the test still reads the top level.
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
| Decided B (narrowed) on 2026-12-08; recorded in docs/architecture/api/architecture.md Design decisions and in spec-interop-suite-red.md, which owns the work. Implemented in the reactor (origin_intake.go, origin_path_rail.go, reactor_api_batch.go, tests origin_path_rail_test.go) and landed in 6ecb6f7e10 | spec-interop-suite-red.md | bgp-addpath-frr and addpath-zero-id-frr pass; bgp-paths-limit-frr is blocked by the rename and owed once it lands |
| Decided A on 2026-12-08. Thomas was asked "may the nightly QEMU test guest carry Python and ExaBGP?", with A (add Python and ExaBGP's latest stable release to the guest image as test-only contents pinned by checksum; nothing shipped changes), B (skip those tests in the guest), C (rewrite the Python helpers in Go), and typed: "A". The decision row is in docs/architecture/appliance/docker-host.md, "Design decisions" | qemu-nightly needs-linux: bus-dynamic-peer, filter-wire-batch, filter-wire-intents, bgpls-vpn-exabgp-single (the four live needs-linux tests that run python3) | Landed in 40cb68e238, image built, bus-dynamic-peer and bgpls-vpn-exabgp-single PASS in the guest (after 5443d9c57f); filter-wire-batch's guest red was a ze defect, fixed in b0c679782b (item 5). The docker-host image carries a static Python 3.12.16 (python-build-standalone), ExaBGP's package in its site-packages with an `exabgp` command, and GNU `env` in place of busybox's, which has no `-S` (deploy/appliance/docker-host/binaries.json, internal/le/setup/docker/host testtools.go, static.go, pins.go; internal/appliance/dockerhost shippedLinks). On 2026-12-09 the image is built, the two packages' unit tests and lint are clean, and the python3 tests pass in the guest; nothing is owed. One point for Thomas: the ExaBGP carried is `main` at the commit bgpls-vpn-exabgp-single names as its oracle (2d6190a2f5, the unreleased 6.0 line), not the latest stable release 5.0.15, which is on a branch that diverged from it; under the name `exabgp` any other version would falsify that test's statement. Python is the 3.12 series that test runs ExaBGP on, not the latest stable 3.15 |
| Decided, not an owner decision: a defect fix. The plugin suite moved to per-test namespaces; its ddos tests declare `option=netns-conntrack` and its root-started ze tests declare `daemon=root` | internal/le/test/qemu `vmSuites`, internal/test/runner | Landed in 7c4bd89c82, 5443d9c57f and a483197c59; nothing waits for Thomas |
| perf-nightly fails until test/perf/history/ze.ndjson is recorded on the Mac and committed | perf-nightly | Thomas's action |
| Approve the step-2 design (compile the bus graph over peer classes) after its fifth design judge, then answer Q-1 | plan/post-release/engineering/spec-bus-graph-peer-classes.md | Thomas's action |
| Note the ExaBGP version the guest image carries (`main` at 2d6190a2f5, not 5.0.15; see the row above) | deploy/appliance/docker-host/binaries.json | Thomas's action |
| Whether to run `chmod go-w ~/.cache/zt` | this host | Thomas's action |

## Remaining after the lint commit, in order

The lint commit landed in 64cfbe2ee4. Status on 2026-12-09:

1. Refresh the local-pref lab recording: done, uncommitted. The rename landed
   in 2cb19200b4. bgp-local-pref-strip-gobgp passed on 2026-12-09 (11m20s,
   `./le --name session`, because plain `./le` runs HEAD's checker, which still
   expects next hop 172.30.0.9). The new recording
   bgp-local-pref-strip-gobgp-W3O6ETOY4K26EEVSXQWOSW4QXI.jsonl is in the
   testdata folder; the old ...UIYSVYU5KP45REAV3CAV7EZJQQ.jsonl goes through the
   commit's `remove`, and the test file's pre-migration projection helpers are
   deleted. Judged APPROVE in commit namespace 0a9b1343 (weakening ledger: the
   replay test and both projection helpers; RFC ledger: checkLocalPrefStrip).
   Commit body trailer: `Test-judge: internal/le/interoplab/bgp/testdata/bgp-local-pref-strip-gobgp/bgp-local-pref-strip-gobgp-W3O6ETOY4K26EEVSXQWOSW4QXI.jsonl: APPROVE (b): the old recording carries NEXT_HOP 172.30.0.9, which the checker refuses; the new one is a passing run with 172.30.0.2 on all three GoBGP routes and all four wire UPDATEs, and the old batched frames stay in localPrefTestObservedCapture.`
2. Re-take the RFC4271-5.1.5-2 record. Blocked: the shared tree does not
   compile (other sessions' in-flight edits in internal/component/cmd/show,
   l2tp/ppp and the bgp/filter tests), and the record builds the working tree.
   The hand-written break report is
   tmp/session/2026-12-09-090553/scratch/localpref-gomu.json, the same
   LOCAL_PREF suppress break in applyFactsLocalPref the old record used. The
   commit body says the break was written by hand. The command:

   ```
   ./le rfc record id RFC4271-5.1.5-2 polarity positive unit internal/le/interoplab/bgp/check_rfc.go::checkLocalPrefStrip route mutant report tmp/session/2026-12-09-090553/scratch/localpref-gomu.json mutant internal/component/bgp/reactor/forward_local_pref.go:120:2#1 citation 13
   ```
3. Commit the local-pref piece (item 8): check_rfc.go,
   check_local_pref_wire_test.go, the new recording, the scenario's ze.conf,
   `remove` the old recording, plus the re-taken record. The dry run passes
   every gate but the stale record.
4. Python and ExaBGP in the test guest image: done. The image is built, the
   two packages' unit tests and lint are clean, and the python3 tests passed in
   the guest.
5. The kernel lab drafts (item 7): done in e62dc05d73.
6. The integration suites (item 6): geodns passes, kernel-module passes after
   1e632b5ae9, imagestore and cos pass in the guest, and iface passes as root
   (Thomas's run, 2026-12-09). Done.
7. The guest plugin suite (item 5): done. bus-list-reload,
   static-rollback-keeps-committed and ze-stripped-optional-provider pass in
   the guest; ipsec-added-live passes after 34f2e8e1c8.
8. Rerun filter-wire-batch, then remove its trace draft
   test/draft/plugin/filter-wire-batch-trace.ci and tmp/fwb-trace/ (item 5).
   The rename converted the test. It is blocked now only by the uncompilable
   tree, as are paths-limit, both SRv6 scenarios and the ADD-PATH functional
   tests.

## Not fixed, found on the way

- geodns integration tests need BIND `dig`, which the guest image does not
  carry; they run in evidence-nightly instead. Carrying dig in the guest would
  need its own owner ruling (the docker-host decision covers Python and ExaBGP).
- Three scratch links under tmp/ (qemu, kernel, go-cache) pointed into cache
  folders that had been emptied; the QEMU build failed with "file exists" on the
  dangling qemu link, which is a poor message for that state. qemu and kernel
  targets were recreated; tmp/go-cache is still dangling.
- The Bash hook refuses `/tmp` inside a command string meant for the guest, and
  refused a `mkdir` beside an `ls tmp/*/` glob as writing tmp/spec-design/.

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
- The re-lint of the 41 packages after 64cfbe2ee4 shows 206 further findings
  that CI shard 1 never listed (goconst 100, gocritic 41, errcheck 20,
  staticcheck 20, nilnil 12, others); 122 of them are in files holding other
  sessions' uncommitted edits. They are left for the next CI run to name, as
  the rule on fixing CI failures says.
- Bash hook false refusals: (a) a `go test` inside the quoted guest command of
  `./le test qemu docker-lab ... command "..."` is refused as a raw host go test
  (it passed with the hook's ZE_ADMIT_RAW reason); (b) a python3 heredoc that
  edited a Go test file, and a scratch-file script, were refused as naming
  tmp/spec-design/ when neither did.
- `./le test qemu docker-lab ... harness command` has no Go on PATH. Ze's image
  carries none, so a guest go test needs the documented copy of the patched
  GOROOT into tmp/qemu/_guest-go. The guest's busybox env has no -C.
- Remaining nightly singles not root-caused: about 20 qemu needs-linux tests,
  evidence interop bgp-graceful-restart-frr, the bgp-holdtime-deadpeer-frr
  checker race, ospf-lfa-frr lab topology, and two PPPoE IPv6CP gaps owned by
  spec-l2tp-ipv6-subscriber.
