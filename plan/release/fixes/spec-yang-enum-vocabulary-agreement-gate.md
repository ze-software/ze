# Spec: yang-enum-vocabulary-agreement-gate

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Shipped YANG enumerations and the Go vocabularies that parse them disagree in both directions (`environment/log/backend` omits `kmsg`, `add-path/direction` has dead arm `receive/send`, `diag` capture raw `protocol` omits `bfd`), and the existing enumeration gate misses extra Go values and all 2-value enums. These are defects in shipped config/command surfaces, so they belong before the first release. |
| RFC gaps | - |
| Depends | Split on 2026-11-26 from `plan/release/fixes/spec-yang-single-source-of-truth.md` per owner decision T-1 (2026-11-24: Piece F lands independently of Piece E). Siblings: Piece D `plan/release/fixes/spec-yang-command-arguments-by-leaf-name.md`, Piece E `plan/release/fixes/spec-yang-single-source-of-truth.md`. `software-version/mode` runtime enforcement is owned by `plan/release/fixes/spec-software-version-mode-implements-two-of-four.md`. |
| Phase | 4/4, closure review complete (Thomas approved closure 2026-12-03). |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-03 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Blocker

**Cleared (2026-12-03):** Thomas approved closing this spec now and homing the two remaining open 2026-11-29 defects from the wider verification pass in their own skeleton specs: `plan/release/fixes/spec-origin-admission-multicast-family.md` (IPv4 multicast redistribution admission) and `plan/release/fixes/spec-bgp-requested-eor-behind-retained-route.md` (requested End-of-RIB ordering and choice C-2). The other wider items recorded below (RFC 2545, route-refresh export, archive credentials, Looking Glass/gNMI login identity, and MRAI pacing) already have closed or active specs.

On 2026-11-28 Thomas chose “Expand the work to repair the wider failures before closing”. The results below are the starting point for those repairs. Keep the implementation on branch `yang-enum-agreement-b53463c3` and test its commits on the Linux development server.

Every result in this section was taken before the branch was rebased onto main `95e8d3cc6eb06419d0c05355963cfbf83e677a02`. Each branch hash cited is the rebased equivalent of the commit that was tested, matched by commit subject. `00c5565ad9`, `2165ba43d1` and `2b3833fa5f` are main commits and keep their hashes. A result on the base `00c5565ad9` compares against the branch's original base, before the rebase. Three Linux evidence commits that carried receipts back from Linux are held by no ref, so each is cited by the in-tree receipt it delivered.

| Linux verification | Result and remaining evidence |
|--------------------|-------------------------------|
| Focused product checks at `19d148ab84` | All five focused packages passed, covering enum declaration shapes, drift in the live schema, logging startup and descriptor sharing, ADD-PATH and capture. Full diagnostics command, BGP YANG and hub YANG packages also passed. |
| Full BGP reactor and config packages | 57 top-level reactor tests and three config tests failed. Every failing name reproduced on the unchanged base `00c5565ad9`. Representative failures involve undeclared BGP RIB read and CLI messages on the bus, config tests for retired attach/process syntax, and an expected plugin CA diagnostic where Ze now names the bus. |
| Functional validation | The live `log-backend-kmsg` case passed 80 of 80 iterations. The parser child-binary regression, `bus-implied-offline` and the live `diag-capture` plugin case passed. The full parse run had 528 passes, two skips and one failure. `test/parse/redistribute-tag-filter.ci:135` expects `invalid uint32`. The actual diagnostic identified the policy path and the allowed range 0..4294967295. The same case failed on the same missing text at base `00c5565ad9`. Adding the kmsg case moved redistribution from case 419 to case 420. |
| Enumeration and CLI grammar | At `8903dfe0dd` the shipped-tree check included every explicit mapping and returned `enumeration: OK`. CLI grammar and the `core-diagnostics` feature report passed. |
| Feature declarations | At `447851fb7b`, the global feature gate refused 118 declarations. All 118 appeared among the 122 refusals at base `00c5565ad9`. The gate accepted `core-diagnostics`, `packet-capture-and-decode`, `system-readiness` and `tech-support-bundle`, the four declarations reviewed with this change. |
| Documentation | The documentation check reported a 100-character summary for `ze-policy-conf`'s `next-hop/auto` and unrelated stale source anchors. The link check reported broken references in 18 files outside the spec's original file list. |

The full enumeration package passed at `447851fb7b`. The scoped linter reported 51 distinct findings in enumeration, reactor, config and slogutil across its Linux configurations. At `6a8f14b6ca` the entire config package passed, as did the repaired redistribution parser case and the YANG help contract. On Linux, `95b5c645ac` cleared 37 of the 42 previously failing reactor cases in its rerun. All three controls passed. Four remaining failures exercised RFC 2545 re-advertisement after a next-hop condition changes. The fifth exposed an LLGR fixture that had not published its destination owner. The subsequent Linux run at `667a87bba7` selected the repaired LLGR, PATHS-LIMIT election and dynamic group/BFD tests. Those selected tests passed. The two independent BGP repair specs cover RFC 2545 and route-refresh export policy. Thomas confirmed the existing zero default for eBGP advertisement pacing. Three draft cases assume a nonzero timer and remain open with the pacing proposal `plan/proposals/spec-bgp-mrai-pacing.md`. The full enumeration package passed again at `4096c3c490` with the tagged-switch change (649.7 seconds). The complete config and slogutil packages passed at `667a87bba7`.

The 118 feature declarations were reviewed against their sources. Linux ran all four Chaos MCP cases on `95b5c645ac`. The receipt was returned through Git and recorded at `667a87bba7`. The feature runner now selects the required daemon variant for each case (`2c01732987`). On `91c9324916`, all nine backend capability cases and all 19 backup-and-restore cases passed, including the live device and managed-client operations. The two native receipts are `features/runs/backup-and-restore.json` and `features/runs/commit-time-backend-capability-check.json`, byte-identical to what the Linux evidence commit carried (that commit is not retained). The Linux path MTU run and its interoperability results are recorded below. At `49bef71080` the full Linux feature check accepted 141 of 142 declarations. The first-release ruling recorded below settles the Supported rating of Backup and Restore: it is Experimental. The full documentation gate passed at `7dd2a74186`. Final review remains open.

The Linux enumeration package passed at `4096c3c490`. Six RFC discrimination checks passed with the four corrected tests. The eight recorded files, four reactor tests and their four `standards/rfc/discrimination/` records, were byte-identical between the Linux evidence commit (not retained) and the branch commit now at `ed67f76bb3`, which carries them in the tree. The source-anchor check resolved 6,224 paths across 925 packages, and the link check passed after `694d84db41`. The interface restrictions guide was regenerated from the Linux schema at `91c9324916`. After regenerating the local discovery indexes at `c7ddaad9da`, the full documentation gate passed. The full native runner package and both config refusal controls passed on that commit. The full parse suite passed on `48194a5ffc` with 529 successes and two skips. On `6b6f8fe050`, both reactor writer-cancellation tests passed. The scoped linter reported zero issues across all three configurations for enumeration, reactor, config and slogutil. The full reactor package ran for 971 seconds and reported eight top-level failures. Four cover IPv6 next-hop re-advertisement, one covers the local AS being prepended twice on ordinary refresh, and three are candidates for a nonzero advertisement timer. The RFC 2545 design passed independent review at `2b6da302efd0`. The export-policy design now covers replay to other destinations and recovery of a configured route after a policy withdrawal. The design at `79202bcd61` puts retryable route data in the RIB and bounds the writer's receipt to one transaction per destination session. Claude Code approved digest `f1d2796765cc` before the rebase. That verdict does not stand for the rebased tree: the design owes the Design documents rows and the fresh judge verdict named in the owner-decision section below.

Thomas also requested delivery of the archive credentials and Looking Glass/gNMI login identity P0 fixes. Archive Pruning and Graceful Listener Migration are Experimental while their P0 fixes are open. Commit `6a8f14b6ca` records the maturity changes. The two P0 specs own their designs and acceptance criteria. Before the rebase, Claude Code approved the archive design at review digest `ec145598ff97`. Ze found no earlier owner approval to carry. The login review at digest `030cf09b9076` approved the revised transport, doctor and real-client tests. The corrected dependency table passed independent review at digest `ad0ddf750b1f`. Those verdicts predate main's 2026-11-28 decisions, so neither P0 design is ready for Thomas's terminal approval yet (owner-decision section below). Neither P0 has reached implementation.

The feature gate on `48194a5ffc` refused two of 142 declarations. Backup and Restore has its 19 green cases. The feature gate also capped its Supported rating at Experimental while the open CLI selector spec names its storage CLI component. The IPsec path MTU declaration lacked a green receipt for `show-mtu-non-ipsec-tunnels`. The first guest run stopped when both peers’ diagnostic Echo Requests hit the default discard policy. Two corrected fixtures permit the required ICMP traffic and retain the tunnel protection. Each passed all 80 Linux stress iterations before promotion at `7fe30cfc45`.

The guest tests also exposed a directional sizing defect. An un-NATed tunnel can accept inbound ESP in UDP and still send bare ESP. `d09904735e` computes outbound overhead from the installed send path and ties each successful IKE probe to the path it measured. At `7fe30cfc45`, six native Go checks passed. The combined Linux feature run then passed all seven `show mtu` cases and all three strongSwan scenarios covering tunnel sizing, negotiated ESP transforms and the installed NAT endpoint. The native receipt is `features/runs/path-mtu-diagnostic-for-ipsec-tunnels.json`, Git blob `1455f8fe8f2f87b415195d096004661cd8a10d4d` in the tree. The Linux evidence commit that carried it back is not retained. The separate padded-IKE strongSwan guest scenario passed in 83 seconds, including rekey and recovery after a failed SA. Scoped lint reported zero findings in all three configurations.

Linux ran all 1,432 plugin cases on the branch at `7dd2a74186` and its original base at `00c5565ad9`. The branch had 1,247 passes, 147 skips, 34 failures and four timeouts. The base had 1,243 passes, 147 skips, 38 failures and four timeouts. Thirty-one cases failed or timed out on both. All seven cases that failed only in the branch run passed in a serial rerun at `a95dc6752a`. The four live checks for partial SSH replies, AS112 health and the SSH exit-code control passed on that revision. A serial pass leaves the full-suite failures open.

On `981d419c22` the first whole-tree enumeration report found six unused markers. Two were legacy test-backed directives: the RIB’s scope keywords come from registered pipe operations, and the firewall’s TCP flags come from a patterned string. Each site now points directly to its existing parity test. The Linux report on `b547ca4bcc` found zero dead test-backed directives. The four remaining unused markers are explicit exemptions. Both the RIB scope-keyword and firewall TCP-flag parity tests passed on that revision.

### Linux verification and owner decisions, 2026-11-29

All seven route-server controls passed at upstream `2165ba43d1`. Three filter cases and the two external BMP refusal cases still failed with their original assertions. Both positive BMP controls passed at branch commit `b0046c0009`. At `5202a23a46`, the live editor cases `cli-commit-reject`, `cli-commit-transactional` and `login-on-tree` all passed. Both queued-command editor modes passed on Linux at `5294ccc699` with a valid staged hostname. Each retained the reload refusal across a history read, then cleared it after a successful commit. The unchanged `reconnect-backoff-stable-reset` case and the selected backoff and deadline unit tests passed with the ordinary backoff base restored in `delay` and the scheduled duration reported in `wait`.

Thomas's 2026-11-28 ruling (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning") makes the first release support two protocols, BGP and BMP: release work brings their features to Supported, and every other capability ships Experimental and is never claimed as supported. The Backup and Restore declaration is Experimental at `b4274cfd40`, with 19 passes in its 19-case Linux receipt. The same ruling sets six more declarations to Experimental: `commit-time-backend-capability-check`, `config-dependency-graph`, `config-schema-stamp`, `password-weakness-warning`, `plugin-setup-results` and `policy-routing`. Thomas is deciding `chaos-mcp` and `path-mtu-diagnostic-for-ipsec-tunnels` himself.

Before the rebase, independent design review approved the two P0 designs for archive credentials and Looking Glass/gNMI login identity, and the two BGP designs for RFC 2545 re-advertisement and route-refresh export policy. Those verdicts predate two decisions main recorded on 2026-11-28. In `docs/architecture/api/process-protocol.md`, "Design decisions", a plugin that only an optional dependency edge loads is dropped at boot when it fails, and ze starts without it under `doctor-plugin-stopped`. In `docs/architecture/route-selection.md`, "Design decisions", the BGP RIB loads the connected routes source itself as a declared dependency, with no `connected { }` block written. Each of the four designs owes Design documents rows giving its verdict on both decisions, then a fresh `ze-design-judge` verdict on this machine. Only then is it ready for Thomas's approval in his own terminal.

At `5294ccc699` all 142 feature declarations passed and the documentation gate resolved all 3,177 anchors. At `5d47134fda` the live `pending-refusal-write-failure` case passed in 9.8 seconds. The peer on the original connection remained established and its exact received prefix appeared in the native route query. The wire and query controls also passed, including fragmented messages and fourteen malformed or incorrect query replies.

The complete CLI package passed at `c78a1ba2f7` in 498.3 seconds. The earlier 81 failures included tests missing the shipped backend registrations and completion tests using retired configuration paths. Two remained after those corrections. The blocked-history test now follows the actual 100 ms confirmation retry while the write is still held. The status test checks both the implied-items notice at the root and the blank feedback line after a scoped `show`.

The unchanged `bus-tag-filter` case again failed at `5d47134fda` when the receiver registered first. Ze said `bgp:route-change` declared no tags, although it had already read the connected sender’s `source` declaration. At `dbe60e12cb` that case passed in 2.7 seconds and all 12 repetitions under load passed. The process and server unit checks covered both startup orders, a replaced connection and refusals for unknown tags, invalid values and incomplete grants. All six live alias and recursive FIB controls passed on the same commit. Its full feature check accepted all 142 declarations and the documentation check resolved all 3,177 digest anchors.

The existing `forward-mpreach-nexthop-self-two-peer` case exposed an IPv4 multicast redistribution failure. When its L2TP source offers `224.1.1.0/24`, neither BGP peer receives the route. The wire checks require MP_REACH with next hop `127.0.0.4` on the first session and `127.0.0.5` on the second. The accepted-source check now refuses multicast before dispatch. The callback’s YANG family leaf allows exactly 12 characters matching `ipv[46]/unicast`, and its Go validator and the reactor’s prefix decoder also restrict admission to unicast. IPv4 multicast already has its own registered SAFI 2 and the accepted-record key carries the family. A repair should prove that an identical prefix admitted under unicast and multicast keeps distinct records, including when either is withdrawn, alongside the original two-peer wire check. The defect is the 2026-11-29 row of `plan/journal/schema-omits-a-leaf-the-backend-supports.md`, owned by this spec.

`api-eor-during-initial-sync` passed once at upstream `2165ba43d1` in 1.1 seconds. On the first repeat at both `2165ba43d1` and branch commit `d9a98daaf7`, the peer received the 23-byte requested IPv4 End-of-RIB, then the 48-byte UPDATE for `1.1.0.0/24` via `101.1.101.1`, then Administrative Shutdown. The process had announced the route before requesting the marker. The RIB can acknowledge the retained route before its peer-UP callback admits the destination to the selected-output worker. The marker enters the peer’s separate forward queue and can reach the socket first.

The defect is the 2026-11-29 row of `plan/journal/marker-overtakes-the-queue-it-brackets.md`, owned by this spec. The ordering choice it needs is C-2 under "Choices for Thomas".

The separate documentation wiring scan at `dbe60e12cb` identified 34 page and symbol pairs for review. Commits `e9d3e7a0ce` and `9ad83610c0` update the harness, IPsec and editor guides and record the claims that still match the source. The scan also reported 61 references to moved or closed specs, four historical review entries without matching anchors, and one Python sleep in `diag-correlation-and-watchdog`. Each reference, missing anchor and counted sleep already occurred at `00c5565ad9`. The full documentation check passes independently of this wiring scan.

The complete Linux plugin suite at `dbe60e12cb` ran all 1,432 cases in 1,089.8 seconds. There were 1,267 passes, 147 skips, 16 failures and two timeouts. Twenty-two cases that were red on `7dd2a74186` passed. The route-server case `modify-accumulator-per-peer-isolation` had also failed on the original base. The peers received all three expected next hops before quiesce reported a retired destination as an unknown write. Upstream commit `2b3833fa5f` corrects that classification. The one case newly red against both previous full runs was `l2tp-tunnels-show`. Its observer rejected a `wait-ctl-conn` snapshot for the correct tunnel. The daemon logged its authenticated transition to `established` for the same local and remote IDs. Both cases passed the next focused run at `9ad83610c0`.

The fixture lint fixes at `cfa80b7f80` clear all eight findings on the branch’s changed lines. Comparing the remaining lint locations to its diff from `00c5565ad9` found three distinct diagnostics elsewhere in CLI, 82 in the fixture scopes and 73 in the plugin process and server scopes. The package-wide lint commands therefore still report findings.

The route-server classification tests and both live controls, `modify-accumulator-per-peer-isolation` and `role-incoming-open-isolation-forked`, passed at upstream `2165ba43d1`. At `1a7e72cb8b` the L2TP observer waits for the same authenticated tunnel. The Linux unit cases cover expiry, cancellation and replacement. The unchanged live check passed in 1.4 seconds and all 80 stress runs passed. At `9ad83610c0` all 34 branch documentation findings cleared. The full documentation and feature checks passed. The four designs' Design documents rows for main's 2026-11-28 decisions, their fresh judge verdicts and Thomas's terminal approvals are outstanding, as is Linux proof for 17 local drafts. These include the two BGP wire cases whose original fixtures could send an UPDATE before the destination was ready. Both promoted IPsec MTU cases already have their guest proofs.

## Task

**Problem.** Today, `./le arch enumeration check` (`internal/le/arch/enumeration/`)
collects YANG enumerations into a closed corpus (`yangEnumerations` in `corpus.go`),
but has three blind spots that allow Go vocabularies and YANG enums to drift:

1. **One-way detection only:** `Corpus.bestGroup` (`enumeration.go:921`) matches a
   Go syntactic unit only when it contains every value of a YANG enum. It never
   flags an extra string constant in the Go unit that the YANG enum lacks (such
   as `"receive/send"` in `parseAddPathDirection`, `"kmsg"` in `validBackends`,
   or `"bfd"` in `capture_raw.go`).
2. **Minimum size of 3:** `closedGroupKeysMin = 3` (`enumeration.go:885`) makes
   every 2-value YANG enumeration invisible to the gate, so `diag` capture's
   2-value `protocol` enum (`l2tp`, `bgp`) drifted from its Go dispatcher
   (`l2tp`, `bgp`, `bfd`) with zero gate findings.
3. **Unverified `gated by TestX` boilerplate:** `// enumeration: gated by TestX`
   checks only that a function named `func TestX(` exists in a `_test.go` file;
   it cannot verify that `TestX` checks both directions. For example,
   `TestAddPathDirectionsMatchTheYANGModel` checked `YANG -> Go` only and never
   caught the dead `"receive/send"` arm, while `TestLogBackendLeafMatchesSlogutil`
   had to hand-exclude `kmsg`.

**Goal.** Extend `./le arch enumeration check` with bidirectional Go-to-YANG
enumeration agreement (`// enumeration: yang <module>/<leaf-path>`), judge every
mapped Go vocabulary in both directions regardless of enum size (including
2-value enums), migrate the five BGP reactor enum vocabularies onto
`// enumeration: yang` so `internal/component/bgp/reactor/yang_enum_agreement_test.go`
retires its per-package YANG value-set boilerplate (retaining only behavioral
parse/round-trip assertions), and repair the three shipped enum mismatches:

1. `environment/log/backend`: add `enum kmsg` (and document `kmsg`'s `/dev/kmsg`
   fallback to `stderr` in `leaf backend`'s description) in `ze-hub-conf.yang`,
   split the backend constants out of the mixed log-level `const` block in
   `slogutil.go` and replace the line-136 `gated by` marker with
   `// enumeration: yang` on both the backend `const` block and `validBackends`
   (`slogutil.go:58` already derives `ze.log.backend`'s env description
   dynamically via `BackendNames()`), and remove the `logBackendEnvOnly`
   exclusion in `log_backend_yang_test.go` (keeping the test as runtime proof
   that `slogutil.BackendNames()` matches `configyang.EnumValues`).
2. `add-path/direction`: delete the dead `"receive/send"` case arm in
   `parseAddPathDirection` (`internal/component/bgp/reactor/config_capabilities.go`),
   extract a shared `typedef add-path-direction` in
   `internal/component/bgp/yang/ze-bgp-conf.yang` so `add-path/direction` and
   `add-path/family/direction` share one declaration (matching `typedef
   capability-mode`), and migrate all five reactor enum tables
   (`peer_forward_facts.go`, `peer_settings.go`, `config.go`, `config_as_set.go`,
   `config_capabilities.go`) onto `// enumeration: yang` with zero dead
   `gated by` markers remaining.
3. `show capture` `protocol` and `action`: add `enum bfd` to
   `show/capture/raw/protocol` and include `bfd` in `container raw`'s
   description in `internal/plugins/diag/yang/ze-diag-cmd.yang`, move protocol
   recognition out of the mixed command-token switches in `capture_raw.go` and
   `capture.go` onto dedicated `// enumeration: yang`-annotated protocol lookup
   maps in `capture_common.go`, keep `show capture` `protocol` aligned with
   `HandleShowCapture` (`l2tp`, `bgp`), migrate `capture_raw.go:21`
   (`captureRawActionStart..Dump`) from `gated by` onto `// enumeration: yang`
   (retaining `capture_raw_yang_test.go`'s dispatch assertions while retiring
   its duplicate enum-set comparison), and clear the resolved BFD scope gap in
   `features/core-diagnostics.md` (which renders `docs/features.md`).

Note: `software-version/mode` runtime enforcement (`require` and `refuse`) is
owned solely by `plan/release/fixes/spec-software-version-mode-implements-two-of-four.md`;
once it lands, `softver.go` can annotate its mode switch under this gate as well.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/config/yang-config-design.md` - YANG schema authority and validation
  → Decision: YANG is the single source of truth for config and command enumerations
  → Constraint: Go parsing tables carrying metadata (RFC numbers, handlers, writers) must agree bidirectionally with their YANG enum leaf
- [ ] `docs/architecture/config/environment-block.md` - `environment/log/backend` and `slogutil.ApplyLogConfig`
  → Constraint: config leaves under `environment/log/` map directly to `slogutil` settings; adding `kmsg` to YANG makes config and `ze.log.backend` agree
- [ ] `docs/architecture/core-design.md`, "Command engine and composition roots"
  → Constraint: `internal/le` may link `internal/component/plugin/all` to introspect the full registered YANG model; product code never imports `internal/le`
- [ ] `ai/doors/system.md`, `ai/doors/le-tooling.md`, `ai/doors/config-yang.md`, `ai/doors/bgp-engine.md`, `ai/doors/hub-engine.md`, `ai/doors/core.md`, `ai/doors/system-plugins.md`
  → Constraint: `internal/core/slogutil` stays under the model and never imports `internal/component/config/yang` (`./le arch tier check`)

**Key insights:**
- `internal/le/arch/enumeration/corpus.go` already links `internal/component/plugin/all` and walks `yang.DefaultLoader()` with `collectEnums`, so resolving `<module>/<leaf-path>` to its enum value set requires no new loader or upward core import.
- A Go table carrying values mapped to handlers or RFC numbers keeps its Go mapping; only the string value set is compared bidirectionally against the YANG enum.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/arch/enumeration/corpus.go` - `yangEnumerations` groups YANG enums by value set with no leaf-path index; `collectEnums` skips nothing with `len(names) > 1`, but `enumeration.go` ignores sets smaller than `closedGroupKeysMin = 3`
- [ ] `internal/le/arch/enumeration/enumeration.go` - `bestGroup` checks only `len(matched) == len(group.Keys)` and `len(group.Keys) >= 3`; `stringConstants` inspects raw `*ast.BasicLit` strings only and does not resolve same-package string `const` identifiers; `// enumeration: gated by TestX` verifies only that `func TestX(` exists in `_test.go`
- [ ] `internal/component/bgp/reactor/config_capabilities.go` - `parseAddPathDirection` (line 498; marker on line 499) carries `// enumeration: gated by TestAddPathDirectionsMatchTheYANGModel` and accepts `"send"`, `"receive"`, `"send/receive"`, and `"receive/send"` (line 505), while `ze-bgp-conf.yang` declares only `send`, `receive`, `send/receive` (in two separate inline `enumeration` blocks at lines 1173 and 1204)
- [ ] `internal/component/bgp/reactor/peer_forward_facts.go` - `sendCommunitySuppression` (line 715) carries `// enumeration: gated by TestSendCommunityKeywordsMatchTheYANGModel` on a 5-case switch matching `ze-bgp-conf` `session/community/send` (`all`, `none`, `standard`, `large`, `extended`)
- [ ] `internal/component/bgp/reactor/peer_settings.go` - `prefixReconnectNames` (marker on line 839, `var` on line 840) carries `// enumeration: gated by TestPrefixReconnectNamesMatchTheYANGModel`; index 0 holds non-YANG sentinel `PrefixReconnectUnset: "unset"` beside YANG modes `never`, `backoff`, `timer`
- [ ] `internal/component/bgp/reactor/config.go` - marker on line 62 and `const` block on lines 63-71 mix `valTrue`, `valFalse`, `valAuto` in the same `const` block as the four `add-path/family/mode` constants (`valEnable`, `valDisable`, `valRequire`, `valRefuse`) under `// enumeration: gated by TestAddPathModeKeywordsMatchTheYANGModel`
- [ ] `internal/component/bgp/reactor/config_as_set.go` - lines 10-13 declare the 2-value `const` block (`asSetPolicyWithdraw`, `asSetPolicyAccept`) for `session/as-set`, unannotated because `closedGroupKeysMin = 3` skipped it
- [ ] `internal/component/bgp/reactor/yang_enum_agreement_test.go` - five hand-written per-package tests with private `yangModel`/`yangEnumValues` helpers; `TestAddPathDirectionsMatchTheYANGModel` tests `YANG -> Go` only and never catches `"receive/send"`
- [ ] `internal/component/bgp/yang/ze-bgp-conf.yang` - declares `add-path/direction` (line 1173) and `add-path/family/direction` (line 1204) as two duplicate inline `type enumeration` blocks instead of a shared typedef like `capability-mode` (line 27)
- [ ] `internal/component/hub/yang/ze-hub-conf.yang` - `environment/log/backend` (lines 96-106) declares `stderr`, `stdout`, `syslog` and omits `kmsg` from both the enum and its description
- [ ] `internal/core/slogutil/slogutil.go` - line 58 already derives `ze.log.backend`'s env description dynamically via `BackendNames()`; lines 136-147 mix log-level constants (`levelDisabled`..`levelError`) and backend constants (`backendStdout`..`backendKmsg`) under `// enumeration: gated by internal/component/config:TestLogBackendLeafMatchesSlogutil`; `validBackends` (line 362) uses those `const` identifiers as map keys; `writerForBackend` handles `kmsg` via `openKmsg`
- [ ] `internal/component/config/log_backend_yang_test.go` - `TestLogBackendLeafMatchesSlogutil` explicitly deletes `logBackendEnvOnly = "kmsg"` before comparing sets
- [ ] `internal/plugins/diag/yang/ze-diag-cmd.yang` - both `show/capture/protocol` (line 60) and `show/capture/raw/protocol` (line 108) declare only `l2tp` and `bgp`, and `container raw` description (lines 95-96) reads `"Protocols: l2tp, bgp."`
- [ ] `internal/plugins/diag/cmd/capture_common.go`, `capture_raw.go`, `capture_raw_yang_test.go`, and `capture.go` - `capture_common.go` declares `capL2TP`, `capBGP`, `capBFD` beside `argCount`, `msgSubsystemNotRunning`, `fmtPcap` under `// enumeration: exempt (...)`; `capture_raw.go:21` carries `// enumeration: gated by TestCaptureRawActionsMatchTheModel` on `captureRawActionStart..Dump`; `capture_raw.go:44` switches on `capL2TP`, `capBGP`, `capBFD` inside a mixed command-token switch (`start`/`stop`/`dump`, `pcap`/`json`, `count`); `capture.go:20` switches on `capL2TP`, `capBGP` inside a mixed token switch (`tunnel-id`, `peer`, `count`)
- [ ] `features/core-diagnostics.md` - lines 9-10, 15-16, and 21 record `Scope: partial` and `Scope gaps: BFD raw capture cannot be selected alone` because `ze-diag-cmd.yang` `protocol` omits `bfd`

**Behavior to preserve:**
- Existing flat-registry enumeration checks (plugin names, family names, CLI verbs, diagnostic codes) and existing `// enumeration: exempt (...)` / `// enumeration: gated by TestX` annotations continue working without breaking unrelated packages.
- All valid existing configs using `stderr`, `stdout`, `syslog`, `send`, `receive`, `send/receive`, `l2tp`, and `bgp` continue loading identically.

**Behavior to change:**
- `./le arch enumeration check` evaluates every `// enumeration: yang <module>/<leaf-path>` unit in both directions regardless of enum size (2-value enums included), refusing extra Go strings, missing YANG values, and phantom/non-enum leaf paths.
- `environment/log/backend` accepts `kmsg` in config files as well as env vars.
- `parseAddPathDirection` no longer carries the unreachable `"receive/send"` arm, and `ze-bgp-conf.yang` defines `typedef add-path-direction` once for both `add-path/direction` and `add-path/family/direction`.
- `show capture raw` accepts `protocol bfd` in the YANG schema and CLI validator/completer, matching `capture_raw.go`, and `features/core-diagnostics.md` clears the resolved BFD scope gap.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Enumeration corpus and check | `internal/le/arch/enumeration/corpus.go` `yangEnumerations`; `enumeration.go` `Check`, `bestGroup` | Detects unannotated Go copies of closed YANG enums with >= 3 values and checks `gated by TestX` existence | Extends: adds `// enumeration: yang <module>/<leaf-path>` bidirectional exact-set checking for any enum size, same-package string `const` resolution on mapped units, and phantom-path refusal |
| Per-package reactor enum tables and agreement tests | `internal/component/bgp/reactor/yang_enum_agreement_test.go`; `peer_forward_facts.go` `sendCommunitySuppression`; `peer_settings.go` `prefixReconnectNames`; `config.go` `valEnable..valRefuse`; `config_as_set.go` `asSetPolicy*`; `config_capabilities.go` `parseAddPathDirection` | Five hand-written per-package YANG tests plus four `// enumeration: gated by` markers (and one unannotated 2-value const block) | Replaces (value-set assertions): moves all five reactor enum tables onto `// enumeration: yang <path>` (separating non-YANG sentinel `"unset"` in `peer_settings.go` and non-mode tokens in `config.go`), removes all four reactor `gated by` markers, and retires the five YANG value-set tests while keeping behavioral parse/round-trip assertions |
| Log backend declaration and agreement test | `internal/core/slogutil/slogutil.go` `validBackends`, `BackendNames`, lines 136-147; `internal/component/config/log_backend_yang_test.go` `TestLogBackendLeafMatchesSlogutil` | `slogutil.go:136` gates a mixed level+backend `const` block via `TestLogBackendLeafMatchesSlogutil`, which hand-excludes `kmsg`; `slogutil.go:58` derives `ze.log.backend` help from `BackendNames()` | Extends: splits the backend `const` block from the level constants, replaces the line-136 `gated by` marker with `// enumeration: yang` on the backend `const` block and `validBackends`, and deletes the `kmsg` exclusion in `log_backend_yang_test.go` |
| Diag capture protocol and action dispatch | `internal/plugins/diag/cmd/capture_common.go`, `capture_raw.go` `handleCaptureRaw` and `captureRawAction*`, `capture_raw_yang_test.go`, `capture.go` `HandleShowCapture`; `internal/plugins/diag/yang/ze-diag-cmd.yang` | Mixed token switches match `capL2TP`/`capBGP`/`capBFD` beside `action`/`format`/`count`/`tunnel-id`/`peer`; `capture_raw.go:21` gates `captureRawActionStart..Dump` via `TestCaptureRawActionsMatchTheModel`; `ze-diag-cmd.yang` omits `bfd` from `show/capture/raw/protocol` and `container raw` description | Extends: adds `enum bfd` and updates `container raw` description in `ze-diag-cmd.yang`; extracts dedicated `// enumeration: yang`-annotated protocol lookup maps in `capture_common.go` called by `capture_raw.go` and `capture.go`; migrates `capture_raw.go:21` onto `// enumeration: yang ze-diag-cmd/show/capture/raw/action` (keeping `capture_raw_yang_test.go`'s dispatch assertions) |
| YANG schema loader | `internal/component/config/yang` `DefaultLoader`, `EnumValues` | Loads all registered YANG modules and resolves enumeration value sets | Does not apply: already provides the authoritative resolved enum sets read by `corpus.go` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "Config is YANG-modeled, and `ConfigProvider` is its single authority" | agrees | Bidirectional enum agreement enforces that Go parsers and YANG enum leaves stay identical in both directions |
| `docs/architecture/core-design.md` | Command engine and composition roots | the // Design: page of `internal/le/arch/enumeration/{corpus,enumeration,report}.go` and `internal/component/bgp/reactor/{config,config_capabilities,peer_forward_facts,peer_settings}.go` | "`le` MAY link the product composition root `internal/component/plugin/all` when a command inventory, CLI-grammar check or YANG-leaf check reads the compiled registry." | agrees | `internal/le/arch/enumeration` already blank-imports `internal/component/plugin/all` to read `yang.DefaultLoader()` for YANG-leaf checks, reports bidirectional findings through the shared renderer in `report.go` (matching the section's shared-renderer rule), and adds no `internal/le` import to product code |
| `ai/doors/le-tooling.md` | Where it sits | the door covering `internal/le/arch/enumeration/` and `test/parse/log-backend-kmsg.ci` | "`le` is allowed to link the product root `internal/component/plugin/all`" | agrees | `corpus.go` reads the live `yang.DefaultLoader()` behind `plugin/all` to resolve every `<module>/<leaf-path>` enum without importing `internal/le` into product code |
| `docs/architecture/config/syntax.md` | TL;DR (Read This First) | anchored to `internal/component/bgp/reactor/config_capabilities.go` and `config.go` | - | silent | Covers config file grammar; ADD-PATH `direction` already spells `send/receive` in YANG, never `receive/send`, and splitting `valEnable`..`valRefuse` changes no config syntax |
| `ai/doors/bgp-engine.md` | Traps | the door covering `internal/component/bgp/reactor/` | "ADD-PATH is per family and per direction, never one bool." | agrees | Deleting the unreachable `"receive/send"` arm in `parseAddPathDirection` keeps all three YANG directions (`send`, `receive`, `send/receive`) intact |
| `docs/architecture/bgp/structural-forwarding.md` | Four costs, and what replaced them | anchored to `internal/component/bgp/reactor/peer_forward_facts.go` | - | silent | Covers route-server forwarding structure and body reuse; annotating `sendCommunitySuppression` with `// enumeration: yang` leaves forwarding behavior and ordering unchanged |
| `docs/architecture/update-building.md` | TL;DR (Read This First) | anchored to `internal/component/bgp/reactor/peer_forward_facts.go` and `peer_settings.go` | - | silent | Covers UPDATE receive, forward, and build paths; annotating `sendCommunitySuppression` and `prefixReconnectNames` leaves UPDATE building unchanged |
| `docs/architecture/api/architecture.md` | Implementation Status | anchored to `internal/component/bgp/reactor/peer_settings.go` | - | silent | Covers plugin process management and bus delivery; separating `PrefixReconnectUnset` from `prefixReconnectNames` leaves `ProcessBinding` and API architecture unchanged |
| `docs/architecture/api/commands.md` | Overview | anchored to `internal/component/bgp/reactor/config.go` | - | silent | Covers API command verbs and transport metadata; splitting `valEnable`..`valRefuse` into their own `const` block in `config.go` leaves command dispatch untouched |
| `docs/architecture/meta/role.md` | Keys Set | anchored to `internal/component/bgp/reactor/config.go` | - | silent | Covers RFC 9234 role metadata keys; splitting the four add-path mode constants in `config.go` leaves peer `remote-ip` and role handling unchanged |
| `docs/architecture/rfc-may-decisions.md` | RFC 4760 Section 7 - Non-Negotiated AFI/SAFI Handling | anchored to `internal/component/bgp/reactor/config.go` | - | silent | Documents optional RFC MAY policy choices; splitting add-path mode constants in `config.go` does not touch `IgnoreFamilyMismatch` or RFC MAY behavior |
| `docs/architecture/wire/capabilities.md` | TL;DR (Read This First) | anchored to `internal/component/bgp/reactor/config.go` | "`enable`/`disable`/`require`/`refuse` — enforcement after negotiation" | agrees | Splitting `valEnable`, `valDisable`, `valRequire`, and `valRefuse` into their own `const` block annotated with `// enumeration: yang` binds Go to those exact four YANG modes |
| `docs/architecture/wire/attributes.md` | Segment Types | the // Design: page of `internal/component/bgp/reactor/config_as_set.go`; anchored to `config_as_set.go` | "The leaf is that operator configuration: an operator may set it on any peer, and `ze exabgp migrate` writes it for an ExaBGP neighbor configured with `as-set accept`." | agrees | Annotating `asSetPolicyWithdraw`/`asSetPolicyAccept` in `config_as_set.go` with `// enumeration: yang` binds Go to the exact two-value `session/as-set` YANG enum without altering RFC 9774 AS_SET behavior |
| `docs/architecture/api/update-syntax.md` | Overview | anchored to `internal/component/bgp/yang/ze-bgp-conf.yang` | - | silent | Covers BGP UPDATE text/wire syntax; extracting `typedef add-path-direction` in `ze-bgp-conf.yang` keeps the exact three ADD-PATH direction values (`send`, `receive`, `send/receive`) and leaves UPDATE syntax untouched |
| `docs/architecture/bgp/filter-path-asn.md` | The config | anchored to `internal/component/bgp/yang/ze-bgp-conf.yang` | - | silent | Covers `reject-asn` policy filter configuration; extracting `typedef add-path-direction` in `ze-bgp-conf.yang` does not touch `policy` or AS-path filtering |
| `docs/architecture/rib-transition.md` | Executive Summary | anchored to `internal/component/bgp/yang/ze-bgp-conf.yang` | - | silent | Covers moving RIB ownership into plugins; extracting `typedef add-path-direction` in `ze-bgp-conf.yang` leaves RIB architecture untouched |
| `docs/architecture/config/yang-config-design.md` | Claim Completeness Gate | the // Design: page of `yang_enum_agreement_test.go`; anchored to `ze-hub-conf.yang`; a page this spec modifies | "Validation says a config value is well formed." | agrees | Extends this page to document `./le arch enumeration check`'s bidirectional Go-vs-YANG enum agreement beside the schema claim gate |
| `docs/architecture/config/environment-block.md` | TL;DR | anchored to `ze-hub-conf.yang`, `slogutil.go`; the // Design: page of `log_backend_yang_test.go`; a page this spec modifies | "The config loader maps `environment/log/*` to env vars via `slogutil.ApplyLogConfig`" | agrees | Adding `enum kmsg` to `environment/log/backend` makes the config block agree with `slogutil.ApplyLogConfig` and updates this page's `log` section notes |
| `ai/doors/hub-engine.md` | Where it sits | the door covering `internal/component/hub/yang/ze-hub-conf.yang` | "That directory now holds only the `ze-hub-conf.yang` schema" | agrees | Edits `ze-hub-conf.yang` alone to add `enum kmsg` without re-introducing hub orchestration code |
| `docs/architecture/config/environment.md` | Overview | the // Design: page of `internal/core/slogutil/slogutil.go`; anchored to `slogutil.go` | "Each YANG `environment/<section>/<option>` leaf also has a matching env var so the operator can override it at runtime." | agrees | Keeps `ze.log.backend` registered and aligns its description and YANG leaf (`environment/log/backend`) on the same four backend values |
| `docs/architecture/testing/interop.md` | The suites, one per protocol area | anchored to `internal/core/slogutil/slogutil.go` | - | silent | Covers Docker interop suites; untouched by log backend enum alignment |
| `ai/doors/core.md` | Boundaries | the door covering `internal/core/slogutil/slogutil.go` | "Never import upward." | agrees | `internal/core/slogutil` keeps zero imports of `internal/component/config/yang`; the `// enumeration: yang` comment is read from `internal/le/arch/enumeration` |
| `ai/doors/config-yang.md` | Where it sits | the door covering `internal/component/config/log_backend_yang_test.go` | "Each component embeds its `.yang` files and registers them from `init()`" | agrees | `TestLogBackendLeafMatchesSlogutil` reads the live registered `ze-hub-conf` enum via `configyang.EnumValues` with zero hand-coded exclusions |
| `ai/doors/system-plugins.md` | Boundaries | the door covering `internal/plugins/diag/` | "A plugin owns its whole surface." | agrees | `diag` owns both `ze-diag-cmd.yang` and `capture_raw.go`/`capture.go`, and aligns its enum and dispatch switches inside its own package |
| `docs/architecture/diagnostics/packet-capture.md` | Two tiers | the // Design: page of `internal/plugins/diag/cmd/{capture_common,capture_raw,capture}.go`; anchored to all three | "`show capture raw start` with a protocol named (`bgp` or `bfd`) is an error when that capture did not start" | agrees | Adding `enum bfd` and updating `container raw`'s description in `ze-diag-cmd.yang` brings the YANG model into agreement with this page and `capture_raw.go`, while `capture_common.go` holds the dedicated protocol lookup maps |
| `docs/architecture/diagnostics/procfs-diagnostics.md` | The decisions | anchored to `internal/plugins/diag/cmd/capture_raw.go` (`captureRawStart`, `captureRawStartRefusal`, `captureRawDump`) | "When the provider is absent, `show capture raw action start protocol bfd` returns an error directing the operator to configure a `bfd` block and check its sessions with `ze show bfd session`." | agrees | Adding `enum bfd` to `show/capture/raw/protocol` makes that documented request pass `ValidateArgs`. `captureRawStart` still reads the provider through `bfdapi.RawCaptureProvider()` and answers `captureRawStartRefusal`'s error when it is absent, so neither plugin imports the other and the documented refusal is unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now." | agrees | Does not touch kernel/VPP feature gating |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Does not touch data-plane mismatch refusal |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP. The `ze:backend` annotation of `flow-offload` is deleted with theirs; `flow-offload` stays refused on VPP because VPP has no flowtable and the `flowtable` list keeps its `ze:backend "kernel"` annotation." | agrees | Unrelated to VPP firewall verification |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`, and each defaults to `kernel`; the `fib` blocks already name `kernel` and `vpp`. The plane a registration declares and the value a `ze:backend` annotation names are the same word. A second implementation on the same plane, such as eBPF, takes a value of its own when it exists. In Thomas's words (voice-transcribed): "should tc and netfilter be renamed to kernel? so we have vpp and kernel?", then "please do it"." | agrees | Does not touch data-plane selector enums |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`). Ze automatically appends `next-hop auto` at the end of the export chain when no earlier export filter has already set a next-hop outcome (`self`, `unchanged`, or an explicit address), so ordinary eBGP rewrites to self while iBGP and route-server clients preserve the received next hop. In Thomas's words (voice-transcribed): "I would think that all the rewrite should be in the prefix export and not under configuration. I believe we should automatically add to the export prefix list the auto at the end of the list if not defined with something else. So if no one, for example, used a self or unchanged, we should automatically change it on eBGP. Because otherwise we have two ways to modify packets on the way out to the peer.", then "Unify into the export chain it is the way I want it."" | agrees | Does not touch egress next-hop policy |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms: `policy { modify <name> { set { next-hop self \| unchanged \| auto \| <ip>; } } }` for matched/conditional rules, and built-in chain references `next-hop:self`, `next-hop:unchanged`, and `next-hop:auto` for peer-wide policy without a wrapper `modify` block. Selected by Thomas on 2026-11-23 ("Option A: Extend policy modify (self\|unchanged\|auto\|<ip>) AND provide built-in next-hop:self / next-hop:unchanged / next-hop:auto chain refs")." | agrees | Does not touch export chain next-hop configuration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs or a `pkg/plugin/rpc.FilterInsertion` tail extension. Config loading appends `next-hop:auto` at the tail of every export chain unless an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto` is already present, leaving `Policy.Configured()` false for unconfigured chains; operators override via `next-hop:unchanged`, and `inactive:next-hop:auto` is refused. Selected by Thomas on 2026-11-23 ("Option A: Built-in BGP engine step appended at config compile time (like loop-detection; zero RPC; override via next-hop:unchanged, no inactive:next-hop:auto)")." | agrees | Does not touch `policychain.Chain` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset. For a whole-UPDATE raw override (`wireOverride`), Ze compares each emitted next-hop field against the received UPDATE (matching `forward_med.go` provenance): trailing `auto` is skipped only when the raw override changed the next-hop bytes or an earlier chain member already selected `unchanged`/`self`/explicit. Selected by Thomas on 2026-11-23 ("Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the raw override changed the next-hop bytes or an earlier member set unchanged/self")." | agrees | Does not touch export chain folding |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Explicit next-hop addresses in `policy { modify <name> { set { next-hop <ip>; } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains. Egress-only next-hop modes (`self`, `unchanged`, `auto`), whether written as built-in `next-hop:*` refs or inside `policy { modify }`, are refused on import chains at config load. Selected by Thomas on 2026-11-23 ("Option A: Support IPv4 + IPv6/MP_REACH for explicit next-hop on both export and import; refuse self/unchanged/auto on import at config load")." | agrees | Does not touch `policychain.Sets.NextHop` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `modify { set { next-hop ... } }`) apply uniformly to both forwarded and locally originated routes. Selected by Thomas on 2026-11-23 ("Option A: Trailing next-hop:auto applies to forwarded routes only (preserves static/ExaBGP/API explicit next-hop); explicit next-hop:self / modify next-hop applies to both forwarded and originated routes")." | agrees | Does not touch route origination next-hop handling |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason so `\| implied` displays every extra chain member alongside the operator's written filter list. In Thomas's words (2026-11-23): "Can you make sure that \| implied show the extra chain members when it displays the filter ?"." | agrees | Does not touch implied filter publication |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | agrees | Enum agreement is a build-time `./le arch enumeration check` gate; daemon startup availability is unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch." | agrees | Does not modify kernel/VPP startup mismatch behavior |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in (`session { flowspec-redirect-next-hop true; }`, default `false`), written automatically by `ze exabgp migrate` when a migrated neighbor uses Simpson actions or serves an API process on a FlowSpec family" | agrees | Does not modify FlowSpec redirect next-hop opt-in or emission |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line after the statement naming what was added and why, rather than placing a comment only above the line or splitting the list across multiple lines. In Thomas's words (2026-11-23): "No, it should be on the same line and say what was added"." | agrees | Does not touch `\| implied` config formatting |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives, events and commands alike, and with nothing written that registration is what runs" | agrees | Does not touch bus participant registration or routing |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them. Present and empty means nobody" | agrees | Does not touch bus `send > to` destination filtering |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | Does not touch bus `receive > from` filtering |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant: absent means everything declared, empty means nothing. The bus enforces them when it receives the message" | agrees | Does not touch bus message allow-lists |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what is written in the `bus` section compile into one filter per participant. A disagreement between the two places, or between an allow-list and a destination on one participant, is refused at commit naming both lines" | agrees | Does not touch bus filter compilation |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner. A plugin that must not duplicate another limits itself" | agrees | Does not touch bus participant arbitration |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | Does not touch bus default/override display |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | Does not touch command pipe grammar or selector positioning |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-20 | "A command may override any generic pipe operation that acts on its data, as long as the answer keeps the generic's data format: every data operator of the catalog is overridable, each held to its generic's answer shape; a format, paging, `save` and `log` are the data format or its display, and stay the generic's. In Thomas's words: "I believe it should be possible to overwrite more command as long as their data format is not changed."" | agrees | Does not touch generic pipe operation overrides |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-23 | "A pipe operation works on the answer of the command before it. It may narrow the answer, extend it, transform it, or deliver it somewhere, such as saving it to a file. It never changes what the command does" | agrees | Does not touch pipe operation semantics |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires (`Suite.KernelCapabilities` unioned with selected `ScenarioPlan.KernelCapabilities`); suites whose selected scenarios require none run without unrelated kernel features (such as SRv6 or IPsec)" | agrees | Does not modify Docker interop suite capability declarations |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Build/CI gate: `./le arch enumeration check` (and unit tests in `internal/le/arch/enumeration/`).
- Operator config: `environment { log { backend kmsg; } }`.
- Operator CLI: `show capture raw action start protocol bfd` / `stop` / `dump` (or shorthand `show capture raw start protocol bfd`).

### Transformation Path
1. `corpus.go` resolves the full YANG schema via `yang.DefaultLoader()` and indexes every `gyang.Yenum` leaf by canonical `<module>/<path>` for every enum of size >= 1 (lifting `collectEnums`'s `len(names) > 1` filter for the path index while keeping legacy closed-corpus grouping unchanged).
2. `enumeration.go` builds a per-package string-constant table from `const` declarations across each scanned package's non-test `.go` files, parses `// enumeration: yang <module>/<leaf-path>` directives during `readMarkers`, and binds each `yang` directive directly during the AST walk (independent of legacy candidate discovery, so 2-value enums, missing-value units, and constant-keyed maps are always evaluated). A `yang` directive binds to its target syntactic unit (`*ast.SwitchStmt`, `*ast.CompositeLit`, or `const` `*ast.GenDecl`): either the immediately following unit starting on the directive's line or the line after the comment group (including a `var` `*ast.GenDecl` whose `*ast.ValueSpec` initializes a single `*ast.CompositeLit`, binding to that outermost composite literal rather than inner nested literals), or a unit enclosing the directive line. A `yang` directive that attaches to no supported unit is reported as a `KindMarker` finding naming the dead directive and fix.
3. For each bound unit, `enumeration.go` resolves `<module>/<leaf-path>` against the path index (emitting a `KindMarker` finding on an unknown or non-enum path), extracts the Go unit's string values according to its AST shape — `CaseClause.List` expressions for `*ast.SwitchStmt`, `KeyValueExpr.Key` for `*ast.MapType` composite literals, element expressions or `KeyValueExpr.Value` for `*ast.ArrayType` composite literals (including `[...]string` index-keyed arrays like `prefixReconnectNames`), and `ValueSpec.Values` RHS expressions for `const` `*ast.GenDecl` — resolving both string `*ast.BasicLit` literals and same-package string `const` `*ast.Ident` references (ignoring `""` empty sentinels). It suppresses any legacy unmapped closed-corpus finding on that unit and compares the two sets bidirectionally: a clean exact match produces zero findings (silent in both `check` and `report`, because the gate itself proves agreement), while any value in YANG missing from Go or in Go missing from YANG emits a `KindLiteral` finding under corpus `"YANG enumerations"` naming the leaf path, every missing value, and every extra value through the shared renderer in `report.go`. Legacy unmapped scans keep their existing literal matching unchanged so unrelated packages do not regress.
4. On the product side: `ze-hub-conf.yang` adds `enum kmsg` (and documents its `/dev/kmsg` -> `stderr` fallback in `leaf backend`'s description) so `ValidateLeafValue` and `ApplyLogConfig` -> `slogutil` accept `kmsg` (where `slogutil.go` splits the backend constants from the level constants and annotates both the backend `const` block and `validBackends`, while `slogutil.go:58` already derives `ze.log.backend`'s env description dynamically via `BackendNames()`); `ze-diag-cmd.yang` adds `enum bfd` to `show/capture/raw/protocol` and updates `container raw`'s description, `capture_common.go` holds dedicated `// enumeration: yang`-annotated protocol lookup maps checked by `capture_raw.go` and `capture.go` outside their mixed command-token switches, `capture_raw.go:21` migrates `captureRawActionStart..Dump` onto `// enumeration: yang ze-diag-cmd/show/capture/raw/action`, and `features/core-diagnostics.md` clears the resolved BFD scope gap; `ze-bgp-conf.yang` extracts `typedef add-path-direction` shared by `add-path/direction` and `add-path/family/direction`, and all five BGP reactor enum vocabularies (`peer_forward_facts.go`, `peer_settings.go`, `config.go`, `config_as_set.go`, `config_capabilities.go`) carry `// enumeration: yang` (with dead `"receive/send"` deleted from `parseAddPathDirection`, index-0 `"unset"` handled explicitly in `PrefixReconnectMode.String()` outside `prefixReconnectNames`, and `valEnable`..`valRefuse` split into their own `const` block in `config.go`).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `internal/le` → product YANG schema | Blank import `_ "github.com/ze-software/ze/internal/component/plugin/all"` + `yang.DefaultLoader()` (allowed directional le -> ze dependency) | No |
| YANG schema → CLI / config validator | `ValidateLeafValue` (`environment/log/backend`) and `ValidateArgs` (`show capture raw` `protocol`) | No |

### Changed-Wire Census

**Search evidence:** scope `internal/`, `pkg/`, `cmd/`, `test/`; terms `backendKmsg`, `receive/send`, `capBFD`, `ze-diag:show-capture-raw`, `enumeration:`; positive controls: `slogutil.go:332` (`backendKmsg`), `config_capabilities.go:505` (`receive/send`), `capture_raw.go:103` (`capBFD`), `ze-diag-cmd.yang:94` (`ze-diag:show-capture-raw`), `enumeration.go:87` (`enumeration:`). No network, plugin IPC, or persistent storage wire format changes: this spec changes only the development lint gate (`internal/le/arch/enumeration`), YANG enum declarations for existing Go handlers (`kmsg`, `bfd`), dedicated Go protocol/const tables and `// enumeration: yang` annotations, and deletion of an unreachable Go switch arm (`receive/send`).

### Integration Points
- `internal/le/arch/enumeration` (`./le arch enumeration check` and `./le arch enumeration report`) - enforces bidirectional Go-vs-YANG enum agreement across the tree.
- `internal/component/config/yang` `DefaultLoader()` - provides authoritative enum leaf sets.
- `internal/core/slogutil` and `internal/plugins/diag/cmd` - aligned consumers.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | Gate reads `yang.DefaultLoader()` directly; config and CLI validation read YANG directly |
| No unintended coupling (components stay isolated) | No | `internal/core/slogutil` still imports no config/YANG package; `internal/le` introspects product registries in the allowed direction |
| No duplicated functionality (extends existing, does not recreate) | No | Extends `internal/le/arch/enumeration` rather than building a second enum check; retires per-package value-set tests in `yang_enum_agreement_test.go` |
| Zero-copy preserved where applicable (refs, not copies) | No | No hot-path wire code touched |
| Registration over hardcoding, outbound | No | Gate discovers all YANG enums from `yang.DefaultLoader()` dynamically |
| Registration over hardcoding, inbound | No | Searched `yang_enum_agreement_test.go`, `log_backend_yang_test.go`, `enumeration.go`; hand-written `kmsg` exclusion and per-table value-set boilerplate removed |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Every YANG enum leaf path in `yang.DefaultLoader()` has a deterministic `<module>/<path>` key | `corpus.go:319-327` already walks sorted modules and sorted `entry.Dir` children | Duplicate or unstable paths across augments | `TestEveryYANGEnumMappingAgrees` and `TestShippedYANGMappingsDetectSchemaDrift` over the loaded model | confirmed |
| A-2 | `show capture` (structured) handles only `l2tp` and `bgp`, while `show capture raw` handles `l2tp`, `bgp`, and `bfd` | `captureProtocols` and `captureRawProtocols` in `internal/plugins/diag/cmd/capture_common.go` | Adding `bfd` to structured `capture` would accept a value with no handler | `TestDiagCaptureRawProtocolAcceptsBFD` and `TestDiagCapturePeerCannotSelectProtocol` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Switch statements that also have string literals inside case bodies (e.g. error messages or log strings) could look like extra enum values if the AST extractor walks the entire switch body | False-positive "extra in Go" findings on mapped switches | For `*ast.SwitchStmt`, extract string constants from `case` clause expressions (`CaseClause.List`) only, never from case bodies; for `*ast.CompositeLit` maps, extract map keys (`KeyValueExpr.Key`) only |
| R-2 | Existing `// enumeration: gated by TestX` rows across 82 sites at planning time (76 then outside this spec) could break if removed all at once | Massive unrelated diff across 30+ packages | Keep existing `gated by TestX` accepted while adding `// enumeration: yang <module>/<leaf-path>`, migrating the owned reactor/`slogutil`/`diag` sites now, and tracking the remaining sites in `plan/post-release/engineering/spec-yang-enum-gated-marker-migration.md` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | `./le arch enumeration check` reports false positives or misses drift; `environment { log { backend kmsg; } }` or `show capture raw action start protocol bfd` fails validation |
| How is it reverted? | Single commit revert |
| Who else touches this path? | `spec-software-version-mode-implements-two-of-four.md` (`softver.go` mode parsing) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A Go switch, map, array, or const block annotated with `// enumeration: yang <path>` that holds an extra value or omits a YANG enum value (including a 2-value enum) | → | `archenumeration.Check` bidirectional enum agreement check | `TestEveryYANGEnumMappingAgrees` |
| Config file setting `environment { log { backend kmsg; } }` | → | YANG validator (`ze-hub-conf.yang`) → `slogutil.ApplyLogConfig` | `test/parse/log-backend-kmsg.ci` |
| CLI command `show capture raw action start protocol bfd` | → | `command.ValidateArgs` (`ze-diag-cmd.yang`) → `handleCaptureRaw` (`captureRawProtocols`) | `TestDiagCaptureRawProtocolAcceptsBFD` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A Go const block, composite literal, or switch carrying `// enumeration: yang <module>/<leaf-path>` omits a YANG enum value or includes an extra string constant the YANG enum lacks, for any enum size (including 2-value enums), whether values are written as string literals or same-package string `const` identifiers | `./le arch enumeration check` binds the directive directly to its AST unit (including a `var` doc comment on a single composite literal), resolves same-package string `const` identifiers (e.g., `backendStderr`..`backendKmsg` in `slogutil.go`, `capL2TP`/`capBGP`/`capBFD` in `capture_common.go`) across the package's non-test `.go` files, emits a `KindLiteral` finding under corpus `"YANG enumerations"` naming the file, line, `<module>/<leaf-path>`, every value missing from Go, and every extra value absent from YANG, and emits zero findings on a clean exact match | String literals inside switch case bodies (log messages, errors) and map values (handlers, RFC numbers, booleans) are not compared; only `CaseClause.List` expressions (switches), `KeyValueExpr.Key` (`*ast.MapType` literals), element expressions or `KeyValueExpr.Value` (`*ast.ArrayType` slice/array literals, including `[...]string` index-keyed arrays), or `ValueSpec.Values` RHS (`const` blocks) are compared; legacy unmapped scans keep existing literal matching unchanged |
| AC-2 | A `// enumeration: yang <module>/<leaf-path>` directive names a path absent from `yang.DefaultLoader()` or pointing to a non-enum node, or sits on no supported Go unit | `./le arch enumeration check` fails with a `KindMarker` finding naming the phantom or dead directive and the fix | None |
| AC-3 | `environment { log { backend kmsg; } }` in a config file and `slogutil.go` backend declarations | Config validation and startup accept `kmsg` (with `leaf backend`'s YANG description noting `/dev/kmsg` and its `stderr` fallback); `slogutil.go:58` already derives `ze.log.backend`'s description dynamically via `BackendNames()`; `slogutil.go` splits the four backend constants (`backendStdout`..`backendKmsg`) out of the mixed log-level `const` block (lines 136-147), replaces the line-136 `// enumeration: gated by` marker with `// enumeration: yang ze-hub-conf/environment/log/backend` on the backend `const` block, and annotates `validBackends` (line 362) with `// enumeration: yang ze-hub-conf/environment/log/backend`; `log_backend_yang_test.go` deletes `logBackendEnvOnly` and keeps `TestLogBackendLeafMatchesSlogutil` as runtime proof that `slogutil.BackendNames()` matches `configyang.EnumValues` | Comma-separated multi-backend env overrides (`ze.log.backend=kmsg,stderr`) remain supported on the env-var path as today |
| AC-4 | `parseAddPathDirection` (`internal/component/bgp/reactor/config_capabilities.go`) against `ze-bgp-conf` `add-path/direction` and `add-path/family/direction` | The dead `"receive/send"` arm is removed; `ze-bgp-conf.yang` defines a shared `typedef add-path-direction` (`send`, `receive`, `send/receive`) used by both `add-path/direction` and `add-path/family/direction` so the two leaves cannot drift apart; the switch replaces its `gated by` marker with `// enumeration: yang ze-bgp-conf/bgp/group/peer/session/capability/add-path/direction` and agrees bidirectionally (`send`, `receive`, `send/receive`) | None |
| AC-5 | `show capture raw action start protocol bfd`, `show capture raw` `action`, and `show capture` `protocol` against `ze-diag-cmd.yang` | `ze-diag-cmd.yang` `show/capture/raw/protocol` declares `l2tp`, `bgp`, `bfd` and `container raw` description reads `"Protocols: l2tp, bgp, bfd."`; `show/capture/protocol` declares `l2tp`, `bgp`; `capture_common.go` defines dedicated `captureRawProtocols` (`capL2TP`, `capBGP`, `capBFD`) and `captureProtocols` (`capL2TP`, `capBGP`) lookup maps annotated with `// enumeration: yang`, checked by `capture_raw.go` and `capture.go` outside their mixed command-token switches; `capture_raw.go:21` replaces `gated by TestCaptureRawActionsMatchTheModel` with `// enumeration: yang ze-diag-cmd/show/capture/raw/action` (retaining `capture_raw_yang_test.go`'s dispatch assertions); `features/core-diagnostics.md` clears the resolved BFD scope gap and passes `./le feature check` | Structured `show capture` keeps `l2tp` and `bgp` only because BFD has raw capture only (`capture_raw.go`), not structured capture (`capture.go`); `capture_common.go`'s `const` block keeps its `// enumeration: exempt (...)` for the flat plugin-names corpus |
| AC-6 | Shipped tree under `./le arch enumeration check`, all five reactor enum tables, and `yang_enum_agreement_test.go` retirement | `./le arch enumeration check` exits 0 with zero dead `// enumeration: gated by` markers; all five reactor enum vocabularies carry `// enumeration: yang`: `peer_forward_facts.go` (`sendCommunitySuppression` -> `session/community/send`), `peer_settings.go` (`prefixReconnectNames` omitting index-0 `PrefixReconnectUnset` while `String()` returns `"unset"` for `PrefixReconnectUnset` -> `session/family/prefix/reconnect`), `config.go` (dedicated 4-const block `valEnable`..`valRefuse` split from `valTrue`/`valFalse`/`valAuto` -> `session/capability/add-path/family/mode`), `config_as_set.go` (`asSetPolicyWithdraw`/`asSetPolicyAccept` -> `session/as-set`), and `config_capabilities.go` (`parseAddPathDirection` -> `session/capability/add-path/direction`); `yang_enum_agreement_test.go` retires all five per-package YANG value-set tests and its private `yangModel`/`yangEnumValues` helpers while retaining behavioral parse/round-trip assertions | Existing `// enumeration: gated by TestX` directives in unrelated packages (76 remaining sites, homed in `plan/post-release/engineering/spec-yang-enum-gated-marker-migration.md`) stay valid until migrated |
| AC-7 | Concurrent subsystem loggers open the kernel log after selecting `backend kmsg` | They reuse one successful open. If opening the device fails, the logger uses standard error and a later logger can retry. | The test exercises successful opening and retries with a temporary file. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures `environment { log { backend kmsg; } }` | Config parser -> YANG enum validator (`ze-hub-conf.yang`) -> `ApplyLogConfig` -> `slogutil.writerForBackend` | `test/parse/log-backend-kmsg.ci` |
| 2 | Runs `show capture raw action start protocol bfd` | CLI -> `ValidateArgs` (`ze-diag-cmd.yang`) -> `handleCaptureRaw` (`captureRawProtocols`) -> `captureRawStart` (`capture_raw.go`) | `TestDiagCaptureRawProtocolAcceptsBFD` (`internal/plugins/diag/cmd/capture_raw_test.go`) + `./le arch enumeration check` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestEveryYANGEnumMappingAgrees` | `internal/le/arch/enumeration/yang_mapping_test.go` | AC-1, AC-2 (missing value, extra value, 2-value enum, same-package string `const` resolution, `var` doc-comment binding, index-keyed `[...]string` array literals, switch-body strings and map values ignored, phantom/non-enum path, unattached directive, clean silent match) | |
| `TestLogBackendLeafMatchesSlogutil` | `internal/component/config/log_backend_yang_test.go` | AC-3 (exact runtime equality between `configyang.EnumValues` and `slogutil.BackendNames()` including `kmsg`, no exclusion) | |
| `TestAddPathDirectionRejectsReceiveSend` | `internal/component/bgp/reactor/yang_enum_agreement_test.go` | AC-4, AC-6 (`receive/send` and unknown strings return `AddPathNone`; all three valid directions return non-None) | |
| `TestPrefixReconnectModeRoundTripAndRejectsUnset` | `internal/component/bgp/reactor/yang_enum_agreement_test.go` | AC-6 (`PrefixReconnectUnset.String() == "unset"`, `parsePrefixReconnectMode("unset")` returns `false`, every configured mode round-trips) | |
| `TestSendCommunitySuppressionBehavior` | `internal/component/bgp/reactor/yang_enum_agreement_test.go` | AC-6 (`"none"` and unknown keywords fail closed suppressing all three types; `"all"`, `"standard"`, `"large"`, `"extended"` leave the expected types unsuppressed) | |
| `TestDiagCaptureRawProtocolAcceptsBFD` | `internal/plugins/diag/cmd/capture_raw_test.go` | AC-5 (validating `show capture raw` tokens with `protocol bfd` through `command.ValidateArgs` against the loaded `ze-diag-cmd.yang` schema — never `commandtest.Args` — and dispatching the resulting `ValidatedArgs` into `handleCaptureRaw` through `captureRawProtocols`) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N-A | No numeric inputs added | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `log-backend-kmsg` | `test/parse/log-backend-kmsg.ci` | Config with `environment { log { backend kmsg; } }` passes `ze config validate` | |

### Interop Tests (Scope: protocol)
N-A: Scope is config and development lint gate; no protocol wire change.

## Files to Modify
- `internal/le/arch/enumeration/corpus.go` - index YANG enum value sets by `<module>/<leaf-path>` for all enum sizes (>= 1)
- `internal/le/arch/enumeration/enumeration.go` - build per-package string-const table, parse `// enumeration: yang <module>/<leaf-path>`, bind directly to target AST unit (including `var` doc-comment literals), extract case/map-key/array-element/const value sets (resolving same-package string `const` idents), suppress legacy closed-corpus finding on mapped units, compare bidirectionally (`KindLiteral` on mismatch, silent on clean match), refuse phantom/non-enum/unattached directives (`KindMarker`)
- `internal/le/arch/enumeration/report.go` - report missing, extra, and phantom enum mapping findings with fixes through the shared renderer
- `internal/component/bgp/yang/ze-bgp-conf.yang` - extract shared `typedef add-path-direction` (`send`, `receive`, `send/receive`) used by both `add-path/direction` and `add-path/family/direction`
- `internal/component/bgp/reactor/config_capabilities.go` - remove `"receive/send"` (line 505) from `parseAddPathDirection` and replace `gated by` (line 499) with `// enumeration: yang ze-bgp-conf/bgp/group/peer/session/capability/add-path/direction`
- `internal/component/bgp/reactor/peer_forward_facts.go` - replace `gated by` on `sendCommunitySuppression` switch (line 715) with `// enumeration: yang ze-bgp-conf/bgp/group/peer/session/community/send` and update doc comment
- `internal/component/bgp/reactor/peer_settings.go` - omit index-0 `PrefixReconnectUnset` from `prefixReconnectNames` (line 840; handle `PrefixReconnectUnset` returning `"unset"` in `String()`), replace `gated by` on line 839 with `// enumeration: yang ze-bgp-conf/bgp/group/peer/session/family/prefix/reconnect`, and update doc comment
- `internal/component/bgp/reactor/config.go` - split `valEnable`, `valDisable`, `valRequire`, `valRefuse` out of lines 63-71 into a dedicated `const` block separate from `valTrue`, `valFalse`, `valAuto`, replacing `gated by` (line 62) with `// enumeration: yang ze-bgp-conf/bgp/group/peer/session/capability/add-path/family/mode`
- `internal/component/bgp/reactor/config_as_set.go` - annotate `asSetPolicyWithdraw`/`asSetPolicyAccept` `const` block (line 10) with `// enumeration: yang ze-bgp-conf/bgp/group/peer/session/as-set`
- `internal/component/bgp/reactor/yang_enum_agreement_test.go` - retire all five YANG value-set boilerplate tests and private `yangModel`/`yangEnumValues` helpers; keep behavioral parse/round-trip assertions
- `internal/component/hub/yang/ze-hub-conf.yang` - add `enum kmsg` to `environment/log/backend` and document `/dev/kmsg` with `stderr` fallback in `leaf backend`'s description
- `internal/core/slogutil/slogutil.go` - split backend constants (`backendStdout`..`backendKmsg`) out of the mixed log-level `const` block (lines 136-147), replace the line-136 `gated by` marker with `// enumeration: yang ze-hub-conf/environment/log/backend` on the backend `const` block and annotate `validBackends` (line 362) with `// enumeration: yang ze-hub-conf/environment/log/backend`
- `internal/component/config/log_backend_yang_test.go` - delete `logBackendEnvOnly = "kmsg"` exclusion (keep runtime equality test between `configyang.EnumValues` and `slogutil.BackendNames()`)
- `internal/plugins/diag/yang/ze-diag-cmd.yang` - add `enum bfd` to `show/capture/raw/protocol` and update `container raw` description (lines 95-96) to `"Protocols: l2tp, bgp, bfd."`
- `internal/plugins/diag/cmd/capture_common.go` - define dedicated `captureRawProtocols` (`capL2TP`, `capBGP`, `capBFD`) and `captureProtocols` (`capL2TP`, `capBGP`) lookup maps annotated with `// enumeration: yang`
- `internal/plugins/diag/cmd/capture_raw.go` - check `captureRawProtocols[a]` outside the mixed token switch in `handleCaptureRaw`, and replace `gated by` on line 21 (`captureRawActionStart..Dump`) with `// enumeration: yang ze-diag-cmd/show/capture/raw/action`
- `internal/plugins/diag/cmd/capture_raw_test.go` - add `TestDiagCaptureRawProtocolAcceptsBFD` validating `protocol bfd` through `command.ValidateArgs` against `ze-diag-cmd.yang` before calling `handleCaptureRaw`
- `internal/plugins/diag/cmd/capture_raw_yang_test.go` - keep `handleCaptureRaw` action dispatch assertions while retiring the duplicate `configyang.EnumValues` comparison superseded by `capture_raw.go:21`'s `// enumeration: yang` directive
- `internal/plugins/diag/cmd/capture.go` - check `captureProtocols[a]` outside the mixed token switch in `HandleShowCapture`
- `features/core-diagnostics.md` - clear the resolved BFD scope gap (`Scope: full`, `Scope gaps: -`, update `Doc review`, `Defect review`, and description) so rendered `docs/features.md` stays accurate
- `docs/architecture/config/environment-block.md` - document `kmsg` in `environment/log/backend`
- `docs/architecture/config/yang-config-design.md` - document bidirectional Go-vs-YANG enum agreement in `./le arch enumeration check`

## Files to Create
- `internal/le/arch/enumeration/yang_mapping_test.go` - unit tests for bidirectional enum mapping checks
- `test/parse/log-backend-kmsg.ci` - functional parse test for `environment { log { backend kmsg; } }`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `ze-hub-conf.yang` (`kmsg`), `ze-diag-cmd.yang` (`bfd`), `ze-bgp-conf.yang` (`typedef add-path-direction`) |
| YANG validation constraints | Yes | Enumerations in `ze-hub-conf.yang`, `ze-diag-cmd.yang`, and `ze-bgp-conf.yang` |
| YANG custom validators | No | None |
| CLI commands/flags | No | Existing `show capture raw` gains `bfd` enum value only |
| CLI grammar (keyword before value) | Yes | `./le cli grammar` verifies `ze-diag-cmd.yang` |
| Editor autocomplete | Yes | Automatically offers `kmsg` and `bfd` from YANG enums |
| Functional test for new RPC/API | Yes | `test/parse/log-backend-kmsg.ci` |
| Pipe completeness | No | No command answer shape changes |
| Env var registration | No | `slogutil.go:58` already derives `ze.log.backend`'s env description dynamically via `BackendNames()`, which already includes `kmsg` |
| Doctor check for runtime dependencies | No | No new runtime dependency |
| Doctor code per problem class | No | No new runtime problem class |
| Prometheus counters/metrics | No | None |
| BGP family surface | No | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/core-diagnostics.md` (clears `Scope gaps: BFD raw capture cannot be selected alone`, renders `docs/features.md`) |
| 2 | Config syntax changed? | Yes | `docs/architecture/config/environment-block.md` (`environment/log/backend` adds `kmsg`) |
| 3 | CLI command added/changed? | No | `show capture raw` already accepts `protocol`; `bfd` is an enum value |
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | No | None |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/config/yang-config-design.md` (bidirectional enum agreement gate) |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/config/yang-config-design.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived with `./le spec citation anchors spec plan/release/fixes/spec-yang-enum-vocabulary-agreement-gate.md`. Declared by changed files: `docs/architecture/config/yang-config-design.md` (updated for bidirectional enum gate), `docs/architecture/config/environment-block.md` (updated for `kmsg`), `docs/architecture/config/environment.md` (unaffected: `ze.log.backend` env key already registered and documented), `docs/architecture/diagnostics/packet-capture.md` (unaffected: already documents `show capture raw start` for `bgp` and `bfd`), `docs/architecture/core-design.md` (unaffected: le-to-ze direction and shared renderer unchanged), `docs/architecture/wire/attributes.md` (unaffected: annotating `asSetPolicyWithdraw`/`asSetPolicyAccept` in `config_as_set.go` leaves RFC 9774 AS_SET behavior unchanged) |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/architecture/config/environment-block.md` updated for `kmsg` |

## Design presentation

### What changes

`./le arch enumeration check` gains bidirectional Go-vs-YANG enum agreement via
`// enumeration: yang <module>/<leaf-path>`, refusing both missing YANG values
and extra dead Go arms regardless of enum size (including 2-value enums). Three
shipped enum mismatches are fixed at the same time: `environment/log/backend`
adds `kmsg`, `parseAddPathDirection` drops the dead `receive/send` arm (while
`add-path/direction` and `add-path/family/direction` share a single typedef),
and `show capture raw` `protocol` adds `bfd`.

### Before and after

1. **Configuring `environment { log { backend kmsg; } }`.**
   Before: Refused by YANG validation (`invalid enum: "kmsg"`), even though `slogutil` implements `kmsg` via `ze.log.backend=kmsg`.
   After: Accepted by YANG validation, offered by editor autocomplete, and wired to `slogutil`'s `/dev/kmsg` handler.
2. **Running `show capture raw action start protocol bfd`.**
   Before: Refused by `ValidateArgs` because `ze-diag-cmd.yang` lists only `l2tp` and `bgp`, even though `capture_raw.go` implements and tests `bfd` (and `features/core-diagnostics.md` records the scope gap).
   After: Accepted by `ValidateArgs` and tab-completed in the CLI, and `features/core-diagnostics.md` clears the BFD scope gap.
3. **Adding a dead arm (`"receive/send"`) or an extra value to a Go parser mapped to a YANG enum (including 2-value enums).**
   Before: `./le arch enumeration check` exits 0 because it checks only one direction and skips enums with fewer than 3 values.
   After: `./le arch enumeration check` fails naming the leaf path, the extra Go value, and the fix.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep adding one per-package `yang_enum_agreement_test.go` test per enum | Manual hand-list of tests; switches cannot be enumerated from outside the switch, so `TestAddPathDirectionsMatchTheYANGModel` missed `"receive/send"` |
| Lower `closedGroupKeysMin` from 3 to 2 for unmapped scans | Would cause massive false positives across the codebase on common two-word pairs (`true`/`false`, `in`/`out`, `ipv4`/`ipv6`); explicit `// enumeration: yang <path>` checks 2-value enums with zero noise |
| Drop `kmsg` from `slogutil.go` or drop `bfd` from `capture_raw.go` | Both backends are real, tested shipped capabilities (`docs/guide/appliance.md` uses `kmsg`, `capture_raw_test.go` proves `bfd` capture) |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Remaining `// enumeration: gated by TestX` annotations (82 in tree today; 76 outside this spec after migrating `capture_raw.go:21`) | (a) (Recommended) Keep `gated by TestX` accepted during transition, migrate `capture_raw.go:21` now since this spec edits `capture_raw.go`, and home the remaining 76 sites in `plan/post-release/engineering/spec-yang-enum-gated-marker-migration.md`; (b) Leave `capture_raw.go:21` on `gated by` too (77 remaining); (c) Expand this spec to migrate all 82 sites and remove `gated by TestX` now | Option (a) (Thomas, 2026-11-28) |
| C-2 | How a requested End-of-RIB keeps behind the route its process announced first (`api-eor-during-initial-sync`; journal row 2026-11-29 in `plan/journal/marker-overtakes-the-queue-it-brackets.md`). Evidence: on the first repeat at `2165ba43d1` and at `d9a98daaf7` the peer received the 23-byte IPv4 End-of-RIB, then the 48-byte UPDATE for `1.1.0.0/24` via `101.1.101.1`, then Administrative Shutdown, although the process announced the route before requesting the marker. The RIB can acknowledge the retained route before its peer-UP callback admits the destination to the selected-output worker, and the marker goes through the peer's separate forward queue, so it can reach the socket first | (a) Admit the authenticated output owner for that exact session before UP delivery. UP callbacks run in reverse dependency order, and reordering them breaks that order. (b) Settle the requesting producer's earlier output before writing its marker. Waiting inside one UP callback for a later callback blocks the same delivery round, so the wait cannot sit in a callback | Moved to `plan/release/fixes/spec-bgp-requested-eor-behind-retained-route.md` (Thomas approved closure, 2026-12-03) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add `TestEveryYANGEnumMappingAgrees` (failing), `test/parse/log-backend-kmsg.ci` (failing), and `TestDiagCaptureRawProtocolAcceptsBFD` running `command.ValidateArgs` against `ze-diag-cmd.yang` (failing).
2. **Phase: Gate** -- add `<module>/<leaf-path>` index (size >= 1) in `corpus.go`, per-package string-const table, `// enumeration: yang <path>` parsing and direct AST unit binding (including `var` doc-comment literals), shape-specific AST extraction (switches, map keys, array/slice elements/values including `[...]string`, const blocks), legacy closed-corpus suppression, and bidirectional comparison (`KindLiteral` on mismatch, `KindMarker` on phantom/unattached, silent on clean match) in `enumeration.go`, and shared-renderer diagnostics in `report.go` (AC-1, AC-2).
3. **Phase: Shipped Mismatches & Reactor Migration** -- fix `ze-hub-conf.yang` (`enum kmsg` + description) / `slogutil.go` (split backend const block + annotate const block and `validBackends`) / `log_backend_yang_test.go` (`kmsg`); extract `typedef add-path-direction` in `ze-bgp-conf.yang`, migrate all five reactor tables (`config_capabilities.go` dropping `"receive/send"`, `peer_forward_facts.go`, `peer_settings.go` handling `"unset"` in `String()`, `config.go` splitting `valEnable`..`valRefuse`, `config_as_set.go`) and retire superseded YANG value-set tests in `yang_enum_agreement_test.go`; update `ze-diag-cmd.yang` (`enum bfd` + `container raw` description), extract dedicated annotated protocol maps in `capture_common.go` called from `capture_raw.go` and `capture.go`, and migrate `capture_raw.go:21` (`captureRawActionStart..Dump`) onto `// enumeration: yang` while keeping `capture_raw_yang_test.go`'s dispatch assertions (AC-3..AC-6).
4. **Phase: Docs** -- update `features/core-diagnostics.md` (clearing the BFD scope gap), `docs/architecture/config/environment-block.md`, and `docs/architecture/config/yang-config-design.md`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-7 has an implementation and a regression check. The five reactor vocabularies, both log backend declarations and the raw capture actions have live YANG mappings. |
| Correctness | Switch extraction reads `CaseClause.List` only (never body strings); map extraction reads `KeyValueExpr.Key` only; array/slice extraction reads elements or index-keyed `KeyValueExpr.Value`; same-package string `const` idents resolve on mapped units; `TestDiagCaptureRawProtocolAcceptsBFD` validates through `ValidateArgs` (not `commandtest.Args`) |
| Data flow | `internal/core/slogutil` adds zero upward imports |
| Rule: no-layering | Dead `"receive/send"` arm, hand-coded `logBackendEnvOnly` exclusion, duplicate inline `add-path` direction enum, and private `yangModel`/`yangEnumValues` boilerplate deleted |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Bidirectional enum gate | `./le test unit pkg path ./internal/le/arch/enumeration/ && ./le arch enumeration check` |
| Log backend `kmsg` | `./le test unit pkg path ./internal/component/config/ && ./le test functional parse` |
| ADD-PATH and diag fixes | `./le test unit pkg path ./internal/component/bgp/reactor/ && ./le test unit pkg path ./internal/plugins/diag/cmd/ && ./le cli grammar && ./le feature check` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | `ValidateLeafValue` checks config enum membership before the loader publishes the setting. `ValidateArgs` calls `ValidateArgString` on a named protocol before dispatch. `TestDiagCaptureRawProtocolAcceptsBFD` also requires an unknown named protocol to fail validation. |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Gate reports a false positive on a switch body string | Narrow AST extraction to `CaseClause.List` expressions |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows

Moved here on 2026-11-26 from `plan/release/fixes/spec-yang-single-source-of-truth.md` per owner T-1 split (2026-11-24).

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `schema-omits-a-leaf-the-backend-supports.md` | 2026-09-14 | `environment/log/backend` enum omits `kmsg` |
| `schema-omits-a-leaf-the-backend-supports.md` | 2026-09-11 | ADD-PATH `direction` enum omits `receive/send` |
| `schema-omits-a-leaf-the-backend-supports.md` | 2026-09-14 | `diag` capture `protocol` enum omits `bfd` |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Explicit `// enumeration: yang <module>/<leaf-path>` directive for bidirectional checking of any enum size | Lower global unmapped threshold to 2; keep hand-written `yang_enum_agreement_test.go` tests | Eliminates 2-value blind spot and one-way switch blind spot with zero false positives on unrelated code |
| Add `kmsg` to `ze-hub-conf.yang` and `bfd` to `ze-diag-cmd.yang`, delete `"receive/send"` from `config_capabilities.go` | Remove `kmsg` and `bfd` from Go; add `"receive/send"` alias to YANG | `kmsg` and `bfd` are active shipped capabilities; `"receive/send"` is a redundant dead spelling for `"send/receive"` |

## Known Limitations
- Migrating the remaining 76 `// enumeration: gated by TestX` annotations in unrelated packages to `// enumeration: yang <path>` and retiring `gated by TestX` is homed in `plan/post-release/engineering/spec-yang-enum-gated-marker-migration.md`; this spec migrates the owned reactor, `slogutil`, and `diag` (`capture_raw.go:21`) sites and keeps `gated by TestX` accepted during transition.
- `software-version/mode` runtime enforcement (`require`/`refuse`) is owned by `plan/release/fixes/spec-software-version-mode-implements-two-of-four.md`.

## Implementation Summary

### What Was Implemented

The enumeration check now compares each marked Go declaration with the values of its named YANG leaf. It reports the missing and extra values separately. A change confined to YANG can produce a finding in an unchanged Go file. Ten declarations in the BGP reactor, logging and diagnostics packages use the check.

The logging schema now offers `kmsg`. Both ADD-PATH direction leaves use the same three-value type. Raw capture accepts a BFD selector and reports a missing BFD provider on start. Structured capture still offers BGP and L2TP.

### Bugs Found/Fixed

| Problem | Repair and regression |
|---------|-----------------------|
| The gate missed a missing and an extra value in the same two-value vocabulary. | `checkMappings` compares both sets. `TestEveryYANGEnumMappingAgrees` requires both differences at the mapped switch. |
| An inherited initializer in a local const block could resolve an earlier spelling in the wrong scope. | `enumConstants.evaluate` uses the declarations in scope at the inheriting spec. `TestYANGVocabularyShapes` requires both `ab` and `abb` in the local fixture. |
| A peer named `bgp` could override an explicit L2TP capture request. | `HandleShowCapture` reads named arguments separately from positional protocol selectors. `TestDiagCapturePeerCannotSelectProtocol` exercises both forms and a peer-only request. |
| Concurrent logger initialization could open the kernel log more than once. | `openKmsg` shares the first successful open. `TestOpenKmsgRetriesAndSharesFile` checks a failed open, recovery, and 16 simultaneous callers using the same file. |
| The offline bus parse fixture used a timeout its runner refused. A child fixture could also fail to find the selected Ze binary. | `39af201322` preserves the fixture's assertions and sets deadlines on the commands. `8903dfe0dd` gives both parse paths the selected executables and records setup errors on the affected cases. The child-binary regression and the live bus fixture both passed on Linux. |

### Documentation Updates

`22835647cf` updates the logging guide and the environment block reference. `064f900a7a` updates the schema design page, packet capture architecture, production diagnostics guide, feature declaration and release note. The source anchors and remaining documentation checks appear under Documentation Verified below.

### Deviations from Plan

The feature declaration uses the accepted scope value `complete` and retains its Experimental level. The gate's constant evaluator and mapped-declaration scanner live in separate files beside the existing enumeration scanner. The loader and gate keep their existing package boundaries. Linux acceptance also reached the offline bus fixture and its runner.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|-----------------------|----------------|--------|
| approach | Reusing an earlier initializer also reused its identifier bindings. | A local declaration can enter scope between two const specifications. | Source review traced the missing second value. | Resolve each inherited initializer at its own declaration and exercise it in the gate fixture. |
| approach | The decoded capture handler classified every word as a possible protocol. | A named peer can spell a protocol. | Source review traced a named L2TP request with peer `bgp`. | Read the bound leaf and retain shorthand through positional tokens. |

## Implementation Audit

### Requirements from Task

| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Compare mapped vocabularies in both directions for every enum size | Implemented | `yang_mapping.go:41`, `checkMappings` | Focused Linux enumeration cases passed. The shipped-tree gate returned `enumeration: OK`. |
| Permit kernel logging through the config file | Implemented | `ze-hub-conf.yang:96`, `slogutil.go:326` | Startup publishes `kmsg`. CLI validation and readback passed 80 of 80 iterations. |
| Remove the unused ADD-PATH spelling and the reactor's duplicate set tests | Implemented | `config_capabilities.go:498`, `parseAddPathDirection` | Both direction leaves use the same typedef. Behavioral assertions remain in the reactor. |
| Expose BFD raw capture and retain the structured protocol set | Implemented | `capture_raw.go:32`, `capture.go:13` | The two protocol maps name different schema leaves. |

### Acceptance Criteria

| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Focused Linux checks passed | `TestEveryYANGEnumMappingAgrees`, `TestYANGVocabularyShapes`, `TestSchemaOnlyChangeChecksEveryExplicitMapping` | Positive, missing, extra, unresolved and schema-only cases. |
| AC-2 | Focused Linux checks passed | `TestYANGVocabularyShapes`, `TestYANGVocabularyIndexIncludesSingletonLeaf` | Missing or non-enum paths and an unattached directive produce findings. |
| AC-3 | Passed on Linux | `TestStartupAppliesKmsgLogBackend`, `TestLogBackendLeafMatchesSlogutil`, `log-backend-kmsg` | The CLI fixture passed 80 of 80 iterations. |
| AC-4 | Focused Linux checks passed | `TestAddPathDirectionRejectsReceiveSend` | The three accepted directions produce the expected modes. `receive/send` produces `AddPathNone`. |
| AC-5 | Capture behavior, grammar and the diagnostics feature report passed | `TestDiagCaptureRawProtocolAcceptsBFD`, `TestCaptureRawActionsMatchTheModel`, `TestDiagCapturePeerCannotSelectProtocol`, live `diag-capture` | All four affected feature declarations cleared the gate. The wider gate accepted 140 of 142 declarations on `48194a5ffc`. |
| AC-6 | Shipped-site drift test and gate passed on Linux | `TestShippedYANGMappingsDetectSchemaDrift`, `./le arch enumeration check` | Injected drift reached the ten mapped declarations. The shipped-tree gate passed at `8903dfe0dd`. The full-tree report at `b547ca4bcc` confirmed zero dead test-backed directives. |
| AC-7 | Focused Linux kmsg checks passed | `TestOpenKmsgRetriesAndSharesFile` | A temporary file exercises the concurrent success path and permits a write/read check. |

### Tests from TDD Plan

| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestEveryYANGEnumMappingAgrees` | Implemented | `internal/le/arch/enumeration/yang_mapping_test.go:12` | Uses the real model and a mapped two-value switch. Shape and marker cases live in `yang_vocabulary_test.go`. |
| `TestLogBackendLeafMatchesSlogutil` | Implemented | `internal/component/config/log_backend_yang_test.go:55` | Compares the entire runtime set with the model. |
| `TestAddPathDirectionRejectsReceiveSend`, `TestPrefixReconnectModeRoundTripAndRejectsUnset`, `TestSendCommunitySuppressionBehavior` | Implemented | `internal/component/bgp/reactor/yang_enum_agreement_test.go` | Each reads the live model and checks the behavior for each word. |
| `TestDiagCaptureRawProtocolAcceptsBFD` | Implemented | `internal/plugins/diag/cmd/capture_raw_test.go:26` | Uses modeled argument validation and observes provider activation. |
| `log-backend-kmsg` | Passed 80 of 80 iterations on Linux | `test/parse/log-backend-kmsg.ci` | Checks the CLI validator's exit and the configured backend in the dump. |

### Files from Plan

| File | Status | Notes |
|------|--------|-------|
| `corpus.go`, `enumeration.go`, `report.go`, `yang_mapping_test.go` in `internal/le/arch/enumeration/` | Present | `19d148ab84` also carries `actions.go`, `yang_constants.go`, `yang_mapping.go`, the fixture matrix and the shipped-site regression. |
| `internal/component/bgp/yang/ze-bgp-conf.yang` and reactor `config.go`, `config_as_set.go`, `config_capabilities.go`, `peer_forward_facts.go`, `peer_settings.go`, `yang_enum_agreement_test.go` | Present | `19d148ab84` binds five Go declarations and gives both direction leaves one typedef. |
| `internal/component/hub/yang/ze-hub-conf.yang`, `internal/core/slogutil/slogutil.go`, `internal/component/config/log_backend_yang_test.go`, `test/parse/log-backend-kmsg.ci` | Present | `22835647cf` carries the schema, logging implementation and CLI regression. `19d148ab84` carries the model and startup assertions. |
| `internal/plugins/diag/yang/ze-diag-cmd.yang` and diagnostic command files `capture_common.go`, `capture.go`, `capture_raw.go`, `capture_raw_test.go`, `capture_raw_yang_test.go` | Present | `19d148ab84` also adds the structured selector regression in `capture_test.go`. |
| `features/core-diagnostics.md`, `docs/architecture/config/environment-block.md`, `docs/architecture/config/yang-config-design.md` | Present | The environment changes are in `22835647cf`, the diagnostics and gate documentation in `064f900a7a`. |

### Audit Summary

All 22 planned modifications and both planned new files exist on the branch. The five-package focused Linux acceptance run and the shipped-tree enumeration gate passed. The Blocker section records the broader results and the checks still open.

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Detect Go and YANG vocabulary drift in either direction | Gate through its normal scanner | The transcript fixture expects both `disabled` missing and `stale-mode` extra. The shipped test introduces one model value at each of nine leaves and identifies all ten affected Go declarations by file, symbol and line. |
| Configure `kmsg` from a file | Startup and CLI | `TestStartupAppliesKmsgLogBackend` reads the backend published by `LoadConfigForStart`. The live parse fixture validated the file and read back `kmsg` on all 80 iterations. |
| Accept exactly the supported ADD-PATH directions | Reactor behavior | `TestAddPathDirectionRejectsReceiveSend` checks every model word against its negotiated direction and rejects the obsolete spelling. |
| Select BFD raw capture alone | Model validation into handler dispatch | With no BFD provider the named start returns an actionable error. With a provider the same validated call starts BFD and returns only `bfd` in the started list. |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Migrate the remaining production `// enumeration: gated by TestX` sites across other packages onto `// enumeration: yang <module>/<leaf-path>` and retire `gated by TestX` | Owner decision C-1 (2026-11-28) keeps `gated by TestX` during transition and scopes this spec to reactor, `slogutil`, and `diag` | `plan/post-release/engineering/spec-yang-enum-gated-marker-migration.md` |
| Enforce `require` and `refuse` on `software-version/mode` and annotate `softver.go` | Runtime enforcement is owned separately | `plan/release/fixes/spec-software-version-mode-implements-two-of-four.md` |
| Admit registered IP multicast families in accepted-redistribution admission (`forward-mpreach-nexthop-self-two-peer`, journal row 2026-11-29 in `schema-omits-a-leaf-the-backend-supports.md`) | Surfaced during wider Linux verification; Thomas approved homing it in its own spec on 2026-12-03 | `plan/release/fixes/spec-origin-admission-multicast-family.md` |
| Keep requested End-of-RIB behind retained routes during initial sync (`api-eor-during-initial-sync`, journal row 2026-11-29 in `marker-overtakes-the-queue-it-brackets.md`, choice C-2) | Surfaced during wider Linux verification and needs C-2 design decision; Thomas approved homing it in its own spec on 2026-12-03 | `plan/release/fixes/spec-bgp-requested-eor-behind-retained-route.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/yang-enum-vocabulary-agreement-gate-16fa8237-1882-4375-96e2-6359b7e33384.md` |
| `./le spec review check` | `OK (225 code files, clean, hashes match)` |
| Rounds | 1 (0 BLOCKER, 0 ISSUE; `./le go style check` OK across 11 Go files; `./le repo check` and `./le test weakened check` 0 findings in spec files) |
| Reviewer lenses used | `logic+wiring, security+edge-cases, go-style, design-documents, spec-completeness` |

### Findings fixed

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | BLOCKER | Textual substitution in a local const group could resolve an inherited name against the outer scope. | `internal/le/arch/enumeration/yang_constants.go`, `enumConstants.evaluate` | `19d148ab84`, with the repeated local initializer in `TestYANGVocabularyShapes`. |
| 2 | ISSUE | A named peer could change the selected protocol in structured capture. | `internal/plugins/diag/cmd/capture.go`, `HandleShowCapture` | `19d148ab84`, with named, shorthand and peer-only calls in `TestDiagCapturePeerCannotSelectProtocol`. |

## Pre-Commit Verification

### Files Exist (ls)

| File | Exists | Evidence |
|------|--------|----------|
| `internal/le/arch/enumeration/yang_mapping_test.go` | Yes | `ls -l` found the 930-byte tracked test. It calls `fixtureFindings` on the transcript fixture. |
| `test/parse/log-backend-kmsg.ci` | Yes | `ls -l` found the 673-byte live fixture. Commit `22835647cf` added it. |

### AC Verified (grep/test)

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Compare only the vocabulary expressions in each marked unit. | `vocabularyExpressions` at `yang_mapping.go:200` selects case labels, map keys, list elements and const declarations. `checkMappings` publishes both set differences. |
| AC-2 | A bad path or unattached marker names its fault and how to correct it. | `target` at `yang_mapping.go:106` resolves the AST unit. `checkMappings` emits `KindMarker` for a missing unit or a path absent from the enum index. |
| AC-3 | The schema, setting and writer agree on `kmsg`. | `ze-hub-conf.yang:96` declares the backend. `ApplyLogConfig` publishes it and `writerForBackend` selects `openKmsg`. The two logging markers are on the backend constants and `validBackends`. |
| AC-4 | Both ADD-PATH leaves take the same three directions. | `ze-bgp-conf.yang` defines `typedef add-path-direction` used by both `add-path/direction` and `add-path/family/direction`. `parseAddPathDirection` in `config_capabilities.go` reads the same three words and drops `receive/send`. |
| AC-5 | BFD is selectable independently for raw capture. | `captureRawProtocols` includes BFD and `captureProtocols` contains BGP and L2TP (`capture_common.go`). `captureRawStart` checks the BFD provider. `features/core-diagnostics.md` uses scope `complete` and level `experimental`. |
| AC-6 | All five reactor vocabularies use model mappings and retain behavioral coverage. | `TestShippedYANGMappingsDetectSchemaDrift` in `yang_shipped_test.go` identifies all ten shipped declarations. The reactor tests check masks, direction modes and reconnect round trips. The shipped-tree gate passed at `8903dfe0dd`. |
| AC-7 | A failed device open permits a later retry, and successful callers share the open file. | `openKmsg` in `slogutil.go` checks and updates the cached file under one mutex (`kmsgDevice.mu`). `TestOpenKmsgRetriesAndSharesFile` compares pointers and reads a payload back through a temporary file. |

### Wiring Verified (end-to-end)

| Entry Point | .ci File or wiring test | Verified |
|-------------|--------------------------|----------|
| `archenumeration.Check` | `TestEveryYANGEnumMappingAgrees` | The real registered transcript leaf is compared with an intentionally changed Go switch. The test requires the file, leaf and both differing words. |
| File containing `backend kmsg` | `test/parse/log-backend-kmsg.ci` | The fixture invokes `ze config validate` and `ze cli` and checks JSON readback. All 80 iterations passed. |
| `show capture raw action start protocol bfd` | `TestDiagCaptureRawProtocolAcceptsBFD` | `PathToArgDefs` supplies the registered model. `ValidateArgs` rejects an unknown selector and passes the BFD request into the handler. |

### Assumptions Resolved

| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `yangEnumerations` sorts modules and `collectEnums` walks sorted children using the full path from each module root. `TestShippedYANGMappingsDetectSchemaDrift` looks up nine distinct live leaves by those paths. |
| A-2 | confirmed | Both protocol leaves and lookup maps distinguish raw BFD from decoded BGP and L2TP. The focused Linux run covered validation and named dispatch. |

### Documentation Verified

| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Config and logging guide | `docs/architecture/config/environment-block.md` and `docs/guide/logging.md` reference `ze-hub-conf.yang` and `openKmsg`. The fallback occurs specifically when the device open fails. | Source checked |
| CLI and production diagnostics | `docs/architecture/diagnostics/packet-capture.md`, `docs/guide/production-diagnostics.md` and `features/core-diagnostics.md` describe the protocol sets and the raw BFD start and dump behavior implemented in `capture_common.go` and `capture_raw.go`. | CLI grammar and the diagnostics feature report passed. At `447851fb7b` the feature gate accepted all four reviewed declarations associated with the guide. |
| Development gate | `docs/architecture/config/yang-config-design.md` anchors the mapped declaration contract to `yangEnumerations`, `vocabularyExpressions` and `checkMappings`. | Source checked |
| Wire, SDK, runtime inventory, metrics and comparison | The implementation changes schema values, Go parsing, logging initialization and development checks. The registered commands and protocols, their return types and their metrics stay the same. | Source and changed-file inventory checked |
| Documentation checks | `./le doc check all`, `./le doc check links`, `./le spec citation`, `./le spec journal check`, news fragment | News fragment `website/changes/fragments/yang-enum-vocabulary-agreement-gate.md` landed in `9d5146b46a` (`Spec-work: yang-enum-vocabulary-agreement-gate`). On 2026-12-03 `./le spec citation` passed (`675 specs`), all 597 YANG commands and 3,178 digest anchors resolved, and both updated journal shards passed `./le spec journal check`. |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] AC-1..AC-7 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/le/arch/enumeration/`, `./le test unit pkg path ./internal/component/config/`, `./le test unit pkg path ./internal/component/bgp/reactor/`, `./le test unit pkg path ./internal/plugins/diag/cmd/`, `./le test functional parse`, `./le arch enumeration check`, `./le cli grammar`, and the suites `./le repo changed scope print both` reaches. No `./le verify` command
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] **Commit A:** code + tests + docs + edited spec + journal rows marked `fixed:`
- [ ] **Commit B:** `remove plan/release/fixes/spec-yang-enum-vocabulary-agreement-gate.md` only
