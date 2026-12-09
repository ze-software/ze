# Handover: fix what the 2026-12-09 reachability audit found

Started 2026-12-09. Thomas asked what Ze could learn from how the Zed language
project is developed. Zed had marked most of its plan done while the features
were tested libraries that no production path called. He then asked for the same
measurement on Ze, and approved the fixes and the deletion of the leftovers
(voice-transcribed: "yes", in answer to "delete the old code paths as well as
fixing the defects?").

No spec owns this work. It is ordered fix work, done directly (ai/META-DECISIONS.md:
"A fix or follow-up Thomas has ordered done is done directly"). An item that turns
out to need a design of its own gets a spec and leaves this file.

## How the audit was run (re-run it to refresh the lists)

Once `./le arch reachability report` is built
(`plan/post-release/engineering/spec-reachability-from-ze-main.md`, AC-7 and
AC-17), it replaces this recipe and this section shrinks to that one command.
Until then, the recipe below is the way to refresh the lists.

The Go `deadcode` tool computes whole-program reachability (RTA) from `main`.

```
GOBIN=<scratch>/bin GOFLAGS=-mod=mod go install golang.org/x/tools/cmd/deadcode@v0.52.0
. ./feature-tags; T=ze_core,ze_distro,$(feature_tags feature-gates.txt ",")
G=$(./le go stdpatch goroot)
env GOROOT=$G PATH=$G/bin:$PATH deadcode -tags "$T" -filter github.com/ze-software/ze/ ./cmd/ze > A.txt
go list -tags "$T" -deps ./cmd/ze | grep '^github.com/ze-software/ze/' > deps.txt
env GOROOT=$G PATH=$G/bin:$PATH deadcode -test -tags "$T" -filter github.com/ze-software/ze/ ./cmd/ze $(cat deps.txt) > B.txt
```

A.txt minus B.txt is "reached only by tests" (about 1,520 functions). B.txt is
"reached by nothing" (75 functions plus test-file helpers). The second run takes
about 5 minutes and 20 GB of memory: one heavy job, scheduled through
`./le job report`. Known false positive: functions called only inside
templ-generated component closures (`web/view_config.go`).

Each item below was found by reading the code and grepping for callers. Items
marked "verified" were checked against the source by the main session. A fix
re-reads the producer before acting, because code may have moved.

## 1. Product defects (fix, with a test through the real entry point)

| # | Defect | Where | Status |
|---|--------|-------|--------|
| 1 | IS-IS and OSPFv3 transport loggers are never set, so every transport warning (including the panic guard's "circuit stopped receiving") is discarded. OSPFv2 and VRRP call `transport.SetLogger` from their register.go | `plugins/isis/register.go`, `plugins/ospf/v3` | committed ("isis, ospf: wire the IS-IS and OSPFv3 transport loggers") |
| 2 | BMP receiver ignores the per-peer A flag (2-byte AS), so AS_PATH from such a router is decoded as 4-byte. The L and O flags are not in the RIB key, so pre-policy, post-policy and Adj-RIB-Out feeds of one peer overwrite each other (RFC 7854 Section 4.2) | `bgp/plugins/bmp` (`header.go`, `processRouteMonitoring`, `bmpCompositeKey`) | fixed in tree, testing |
| 3 | Built-in `admin` and `read-only` authz profiles are promised by `docs/guide/authorization.md` ("Built-in profiles") and do not exist: the leafref refuses an undefined profile name. Existing journal row 2026-09-05 in `plan/journal/unwired-feature.md` says the repair is a choice: install them as defaults or move them to the tests and correct the page | `component/authz`, `config/infra/authz.go` | fixed in tree, testing |
| 4 | Event attribute and family selection (`ContentConfig.Attributes`, `.NLRI`) documented in `docs/architecture/api/architecture.md` and `api/commands.md` is never set: `parseAttributeFilter` has no caller. Wire it or correct both pages | `bgp/filter`, `bgp/server/events.go` | dead parser deleted, pages corrected; selection feature needs a post-release spec only if Thomas wants it |
| 5 | L2TP: `ReleasePrefix` is never set, so a DHCPv6 Release does not return a delegated prefix to the pool until the session ends. The pool's registered releaser (`GetPrefixReleaser`) is never read | `l2tp/ppp/ipv6_service.go`, `l2tp/pool` | fixed in tree, testing |
| 6 | Adj-RIB-Out withheld, suppressed and held-for-RIB counters are counted and never exported; `docs/architecture/update-building.md` says an operator sees them | `bgp/reactor/adj_rib_out.go` | fixed in tree, testing |
| 7 | Container doctor codes `doctor-container-kernel-quota-unavailable`, `-unknown`, `-storage-full` describe enforcement that does not exist; nothing emits them | `plugins/container/doctor_store.go` | three quota codes deleted; `doctor-container-store-full` still registered and never emitted: owed (connect it to the store reserve) |
| 8 | `TxCoordinator.SetConfigWriter` is never called, so the `commit-save-failed` report can never fire | `config/transaction/orchestrator.go` | verified: wrong design, not a missing call. The save is the hub's candidate promotion after the whole reload (`promoteReloadCandidate`), whose failure restores the runtime and refuses the commit. Setter, writer, `commit-save-failed` raise and the always-true `saved` flag deleted; the promotion refusal is now an operator error (`promotionRefusal`). Committed, with the judged test deletions and the matching `spec-doctor-coverage-9-config-yang.md` edit |
| 9 | Plugin SDK `OnDecodeCapability` is documented and never invoked (`sendDecodeCapability` has no caller); decode goes through the text request instead | `plugin/ipc/rpc.go`, `pkg/plugin/sdk` | typed callback deleted, text route is the one way |
| 10 | Reversible source-grant transaction (`source_receipt_transaction.go`) is unwired; `process-protocol.md` and `memory/lifetime-contracts.md` describe its rollback | `bgp/reactor` | verified: never integrated, and not wireable alone (needs a journal commit hook for finalize and a plugin-side abort settlement). Transaction, grants map and record pins deleted; pages now describe the live barrier (`revokeRemovedSourceGrants` -> `revokePeerOwner`, permanent). Three tests retargeted at `revokePeerOwner`, six restore/pin tests deleted: owe ze-test-judge. Residual defect to home: a rolled-back grant removal leaves a source already DOWN with no retained authority for that process |
| 11 | PKI `ExportPEM`, `CleanupPEM`, `CAPool` documented in `pki-store.md`, unused; IKE uses `GetCA` | `component/pki/store.go` | deleted with `IntermediatePool` (no consumer; every trust pool is built from the one CA a consumer names), in tree |
| 12 | PPPoE `RefuseAccess` recovery contract documented in `l2tp/bng-5-pppoe.md`; no provider calls it | `l2tp/pppoe/dataplane` | deleted (VPP-era contract no provider calls), in tree |
| 13 | Web Workbench BGP peer detail panel (`buildBGPPeerDetailData`) unreachable; the interfaces sibling is wired | `component/web/page_bgp_peers.go` | deleted (wiring needs a new URL scheme); the table's broken Detail/Teardown buttons fixed instead, in tree |
| 14 | RFC-tagged test RFC8247-2.1-2 proves AES-CBC through `encryptAESCBC`, a helper the product never runs. Re-point it at the production CBC path; the change goes to `ze-test-judge` | `ike/crypto` | re-pointed test written in `ike/engine`; deletions wait on the judge (see the table below) |
| 15 | `web.RegisterCLIRoutes` wires `/cli` with plain auth instead of `mutationWrap`. Not called, but a trap: delete it | `component/web/handler.go` | deleted (`/cli` is served through `mutationWrap` in `cmd/ze/hub/service_web.go`), in tree |

### Defects found on the way

| # | Defect | Where | Status |
|---|--------|-------|--------|
| 16 | RADIUS Filter-Id failed open: a filter the box could not apply let the session through | RADIUS subscriber sessions | fixed in tree |
| 17 | RIB inject did not treat a malformed attribute as a withdraw (treat-as-withdraw) | `bgp/plugins/rib` | fixed in tree |
| 18 | RIB inject attribute-discard and duplicate-attribute handling | `bgp/plugins/rib` | fixed in tree |
| 19 | DHCPv6-PD prefix allocation was never wired to the pool | `l2tp/ppp`, `l2tp/plugins/pool` | fixed in tree |
| 20 | DHCPv6 Renew and Rebind did not follow RFC 9915 | `l2tp/ppp` | fixed in tree |
| 21 | DHCPv6-PD binding ignores multiple IA_PDs and the client DUID | `l2tp/ppp` | fixed in tree |
| 22 | Panic guards in 11 plugins logged without following the plugin's log level | 11 plugins | fixed in tree |
| 23 | The `ppp` package logger re-registers its level on every cleanup warning | `internal/component/l2tp/ppp/start_session.go` | open |
| 24 | No interop test covers DHCPv6-PD over L2TP | L2TP interop suite | open |
| 25 | PPPoE has no prefix delegation | `l2tp/pppoe` | open |

## 2. Superseded leftovers (delete; Thomas approved)

Each is an old path beside the mechanism that replaced it. Delete the old code
and its tests that prove nothing about the product, keep tests that cover the
live path, and correct the pages that cite the dead code.

- Old handler and block config pipeline: `config/reader.go`, `plugin/server/hub.go` (`NewHub`, `RouteCommand`).
- `web/decorator_asn.go` TXT decorator (replaced by the Cymru resolver).
- `bgp/route/route.go` old update and announce parser.
- `ike/crypto/cipher.go` GCM and CBC helpers (after item 14).
- Reactor `sendUpdateWithSplit`, `sendWithdraw`, `sendRawUpdateBody`, read pause pair.
- IS-IS typed TLV writers in `isis/packet/tlv_core.go`.
- In-process NLRI JSON writers and NLRI interface methods for VPN, labeled, MUP, MVPN, SR-Policy, FlowSpec, FlowSpec-VPN, RTC, VPLS (the registry hex route serves them).
- `config.RegisterPluginExtractor`, `MarkInternalPlugin` and their `Section == "bgp"` branches.
- `exabgp/bridge.NeedsBytes`; `hostname.DecodableCapabilities`.
- `sshclient.StreamCommand`, `LoadCredentials`, and the orphan package `cmd/ze/internal/ssh/client`.
- Packages `internal/iter` and `internal/component/config/env`.
- `bgp/config/variables.go` resolvers (resolved again in `reactor_dynamic.go`); `IPGlobMatch` in `bgp_util.go`.
- Fleet health in `plugin/server/fleet_report.go` (served by `managed/cmd_reports.go`).
- YANG `PathToDescription`, `PathToHelp`, `validateCommandTree`, the `ze:edit-shortcut` extension.
- RS map-keyed departure path; `cli/completer_plugin.go`; cli client `buildRuntimeTree`, `fetchPeerSelectors`.
- Fully dead helpers listed as class C in the audit (for example `NewNLRIFilterNone`, `HostMetrics.Stop`, `ValidateLabel`): re-run the audit and delete what B.txt still lists, one package at a time.

## 3. Pages that name dead code as the live producer

Correct each with the item it belongs to: `hub-architecture.md`,
`config/yang-config-design.md`, `api/architecture.md`, `api/commands.md`,
`pki/pki-store.md`, `edge-cases/extended-message.md`, `update-building.md`,
`core-design.md`, `ai/doors/bgp-engine.md`, `api/json-format.md`,
`wire/qualifiers.md`, `ike/ipsec-6-ikev2-crypto.md`, `plugin/plugin-system.md`,
`exabgp-bridge.md`, `docs/exabgp/exabgp-code-map.md`, `api/process-protocol.md`,
`fleet-config.md`, `docs/features/fleet-management.md`, `docs/guide/fleet-config.md`,
`docs/plugin-development/protocol.md`, `docs/guide/authorization.md`.

## 4. The check that keeps it from coming back

Owned by `plan/post-release/engineering/spec-reachability-from-ze-main.md` since 2026-12-09.

## Order

Items 1, 2 and 4 first (verified, operator-visible), then the rest of section 1,
then section 2 package by package, each with its pages. Test-only helpers kept in
product files (about 105 files) are not in scope.

## Session state at handoff (2026-12-09, second session)

The status column of the tables in section 1 is superseded by this section.

Committed on local main, not pushed, by the second session (one commit each):
items 2 (BMP A flag, per-stream keys; an AS4 attribute the reconciliation
discards now raises the BMP malformed-message code), 4, 5 with 19-21 (plus a new
doctor code `doctor-l2tp-prefix-not-delegated`, rate limited per subscriber, and
the six RFC 9915 records), 6 (plus a test that peer removal deletes the series),
7's remainder (`doctor-container-store-full` now reported by `container-store`),
9, 10 (its residual defect is row 2026-12-09 of
`plan/journal/rollback-forgets-partial-apply.md`, owned by
`spec-single-owner-reload-reconcile`, which has no child for the BGP engine yet),
11 (no `decision-change` needed: pki-store.md has no Design decisions table),
12, 13 and 15, 14 (records re-taken on the engine unit), 17 and 18 (plus a new
event code `doctor-bgp-injected-update-malformed`, the three records, and the
three RFC 7606 audit verdicts re-judged), and the PPPoE VPP spec wording. Every
item shared files with the unfinished Stage 4 CLI work
(`spec-cli-command-rationalization-families`), so most commits took hunks; the
patches are under `tmp/session/2026-12-09-183535/scratch/hunks/` (delete the
folder once item 3 lands).

Still uncommitted: item 3 with 16 (built-in authz profiles, RADIUS Filter-Id).
authz, compiler, tacacs, radius and yang are green. Two `config/infra` tests are
red only on the refusal wording the change produces, and owe an edit plus a
ze-test-judge verdict before the commit: `TestValidateAuthzConfig_UndefinedProfileReference`
(expects `no name "nonexistent" exists` and `name one of "restricted"`; the
refusal now says `no profile "nonexistent" is configured: name one of "admin read-only restricted"`)
and `TestValidateAuthzConfigRejectsUndefinedTacacsProfile` (same, `admin read-only`).
Then: the hub tests (`./le test unit pkg path ./cmd/ze/hub/ run 'PolicyFree|AAA|Authoriz|LocalScope|FleetScope|RFC8907'`),
the draft functional runs (`./le --name session test bgp parse --draft ...` and
`plugin --draft ...`, the list is in the partition notes), promote the nine drafts
with `mv` (paths: `test/draft/{parse,plugin,editor/completion}/` to the same
place under `test/`), then commit. The commit carries
`plan/release/fixes/spec-config-yang-one-definer-per-node.md` (its line ~234 row
was corrected for the new reference) and uses `hunks` for
`internal/component/authz/authz_test.go` (patch `item3-authz_test.go.patch`).
Judge rows for its tests are in `tmp/commit-weakening-approved-e3592644.md`.

Known reds met, not this work's: reactor `TestLLGRActualDownKeepsWriterOwner`,
`TestOriginRuntimeActualProviderExpiryAndRestartPreserveOnlySuccessor`,
`TestPendingRefusalFixResolvesPeerList`, `TestPolicyFinalRecoveryWithdrawsAfterDeniedSurvivor`,
`TestRFC2545SelectedRefreshOnFlip`, `TestUnknownTransitivePartialSurvivesOrdinarySessionWire`;
rpc `TestMuxCancellableRefusesInvalidSettlement` (2 of 10 runs, EOF);
web `TestGenerateWebCert` (P-384 against P-256). The BMP functional tests were
not run: the working-tree fixtures speak the Stage 4 syntax.

Hook defects met: the test-deletion hook refused `rm` of
`internal/component/bgp/reactor/source_receipt_transaction_test.go`, an untracked
one-line stub (`package reactor`) left after its commit removed the tracked file;
it is still on disk. The approval tool wrote some judges' rows into this
session's namespace (`b51545de`) instead of `e3592644`; eight rows were moved
verbatim. The approval cleanup after a commit fails while the working tree
does not build (`le --name` rebuild).

## Session state at handoff (2026-12-09, first session, superseded)

Uncommitted, written; every changed or deleted test has an independent
ze-test-judge approval row in `tmp/commit-weakening-approved-e3592644.md`
(session e3592644). Before committing each, run its tests in the main checkout:

| Work | Where | State |
|---|---|---|
| Item 2 BMP A flag and per-feed keys, BMP guard, dump test wait | `bgp/plugins/bmp`, `lg/handler_api.go`, fixture `plugin_fixture_04_bmp.go`, `test/plugin/bmp-lg-ingest.ci`, docs | unit green before the guard change; `TestDoctorBMPCollectorDown` was a race in the committed test (it read the log before the sender wrote it), fixed by also waiting for the log line (`doctor_runtime_test.go`); rerun with `-count=20`; daemon test blocked |
| RIB inject treat-as-withdraw | `bgp/plugins/rib/rib_inject.go`, `rfc7606_rib_inject_test.go` | treat-as-withdraw part green; a later edit adds attribute-discard (bad attribute replaced by ATTR_TOMBSTONE in a pooled copy, caller's buffer untouched, RFC 7606 Section 2) and duplicate-attribute stripping (Section 3.g), deletes the unreachable bgp purge block, and adds a copy row in `buffer-architecture.md`: type-checks, not run; tags RFC7606-2-1, 2-2 and 3.g-2 owe `./le rfc discriminate stem rfc7606` and `./le rfc record` |
| Item 3 built-in authz profiles and the RADIUS Filter-Id fail-open | `authz`, `config/infra`, `config/yang` reference source, three YANG modules, `cmd/ze/hub/aaa_lifecycle.go`, fixtures, drafts under `test/draft/`, docs, `plan/records/ruling-authz-builtin-profiles.md`, journal row, news fragment | authz, compiler, tacacs, radius green; infra, yang, hub blocked; promote the drafts after green |
| Item 4 dead event-selection parser | `bgp/filter`, `bgp/types/contentconfig.go`, `bgp/format`, api pages | not run; commit carries `remove internal/component/bgp/filter/filter_parse_test.go` |
| Item 5 DHCPv6-PD: allocation and release wired, Renew/Rebind/Release per IA (RFC 9915), DUID+IAID binding made at Request | `l2tp/ppp`, `l2tp/handler_registry.go`, `reactor_kernel.go`, pool and pppoe tests, l2tp docs, `standards/rfc/short/rfc9915.md` | not run; six new RFC tags owe records; 61 server-role extraction sites still to walk |
| Item 6 Adj-RIB-Out counters on `/metrics` | `bgp/reactor` adj_rib_out and metrics files, `update-building.md`, `monitoring.md` | reactor blocked |
| Item 9 typed capability decode deleted | `plugin/ipc`, `pkg/plugin/sdk`, `pkg/plugin/rpc/types.go`, ipc YANG, plugin docs | ipc green; the sdk (`TestSourceLeaseSDKCancellationAwaitsSettlement`) and rpc (`TestCachedWriteBoundaryRefusesPartialTupleAndMissingCompletion`) reds predate this work (same failures in a log from 00:19 that day); name them as known reds in the commit |
| Item 10 source-grant transaction deleted | `bgp/reactor/source_receipt*.go`; commit removes the two stubbed transaction files | reactor blocked; residual defect (grant removed then rolled back for a DOWN source loses its retained authority) needs a journal row and an owning spec |
| Item 11 PKI exports deleted | `component/pki`, `pki-store.md` | green; the page's Design decisions row changed, so the commit needs Thomas's `decision-change` from his terminal |
| Item 12 PPPoE settlement contract deleted | `l2tp/pppoe/dataplane`; commit removes four stubbed files | not run; `spec-pppoe-vpp-dataplane.md` lines ~111-112 and ~130 still name it |
| Items 13 and 15 web: dead peer panel and `RegisterCLIRoutes` deleted, Detail/Teardown buttons fixed (they posted no `tool_id` and were refused 400) | `component/web`; commit removes the emptied peer-detail templ pair and three goldens, and drops the temporary `component_peer_detail.templ` entry in `golden_test.go` | judged; run templ generate and golden update (`-update-golden`) first, then the web package; regenerate `ai/DOCS-TO-CODE.md` after removal |
| Item 14 IKE CBC test re-point and `cipher.go` helpers | new `ike/engine/rfc8247_aes_cbc_sk_test.go` (`engine.TestRFC8247AESCBCKeysTheIKESA`, live seal and open with a stdlib oracle), `establishPSKGroup` split in `rfc7296_responder_test.go`, page `ipsec-6-ikev2-crypto.md` corrected | not run. Next: ze-test-judge on removing `crypto.TestRFC8247AESCBCKeysTheIKESA` (RFC-tagged: `rfc approve` and `test weakened approve`) and seven `cipher_test.go` tests of the dead GCM/CBC helpers; then delete them, the `rfc8247Encr3DES` const, and in `cipher.go` `encryptAESGCM`, `decryptAESGCM`, `encryptAESCBC`, `decryptAESCBC`, `pkcs7Pad`, `errBadPadding`, `pkcs7Unpad` and the `crypto/rand` import; take the two RFC8247-2.1-2 records (positive: revert `buildSKMessageCBCWithMsgID`; negative: `acceptEncryption` accepting 3DES) |

Blockers from other sessions' work: `internal/component/cmd/show` does not compile
(`pipeOpSummary` redeclared, undefined pipe helpers), so the `ze` binary, the hub,
`config/infra`, `config/yang` and every functional test cannot build; a local
command `doctor` declares daemon path `show doctor` with no YANG node, so the BGP
reactor test harness refuses to start; `TestPluginFixture09WaitsForEstablishedTunnel`
is red in fixture files another session edits.

Not started (still true after the second session, except the container code,
now done): section 2 (re-run the audit's second half once the tree compiles);
the RFC 9915 extraction walk of the 61 server-role sites; the `ppp` package
logger re-registered on every cleanup warning (`start_session.go` and
`network_counters.go` each call `slogutil.Logger("ppp")`, and each call resets
the subsystem's level; fix: one package-level logger); an interop
scenario for DHCPv6-PD over L2TP; PPPoE prefix delegation; repoint the
`spec-fixit-unexport-package-private-symbols.md` citation (the spec gate refuses a
citation repoint after a relocation for a missing Existing Mechanisms section: a
hook defect).
