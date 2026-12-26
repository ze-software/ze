# Spec: VPP SRv6 service policies and local binding SIDs

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Post-release by owner ruling of 2026-11-28 (voice-transcribed: "VPP is for post-release"; "we do not have the time to complete VPP before the release"; `ai/META-DECISIONS.md`, Goal and scope): the first release ships the kernel dataplane and does not present VPP as supported, so this VPP work no longer holds it. It stays owed before VPP is announced as supported. Earlier release reason: Required correctness of shipped configuration, routing or forwarding behavior; existing partial implementations and remaining proof are retained. |
| RFC gaps | RFC9252-5-3 |
| Depends | - |
| Phase | 4/4 |
| Handoff | - |
| Updated | 2026-12-26 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions (2026-11-24)

| Topic | Decision |
|-------|----------|
| SRv6 locator configuration | Define a shared top-level `segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }` configuration surface, and fail closed with a clear diagnostic when unset. |

## Task

Complete VPP SRv6 service-policy ownership, local binding SID (BSID) allocation, functional and real-VPP dataplane proof, and `RFC9252-5-3` conformance.

The earlier `fib-vpp` work implemented encapsulating VPP SR policies, policy sharing, make-before-break replacement, per-table steering, and durable ownership under `meta/fib-vpp/srv6/`, but four obligations remain open:

1. `acquirePolicy` still draws random `fd00::/8` ULA binding SIDs instead of allocating deterministically from an operator-configured top-level `segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }` block and failing closed with an operator diagnostic when unset, ambiguous, or exhausted (AC-2, owner decision 2026-11-24).
2. The real-VPP deployment proofs (`TestVPPSRv6ServiceRoute` external/managed phases and `bgp-srv6-change` against FRR) do not yet configure a local SRv6 locator or assert that every installed VPP policy and steering entry uses a local BSID inside the configured locator prefix (AC-6).
3. The VPP functional stub (`internal/test/cli/cmd_vpp_stub.go`) lacks stateful SRv6 API handlers (`sr_policy_add`, `sr_policy_del`, `sr_policies_dump`, `sr_steering_add_del`, `sr_steering_pol_dump`, `ip_table_dump`), leaving `test/vpp/` with no end-to-end SRv6 service-policy `.ci` test and `test/parse/` with no locator schema test.
4. `RFC9252-5-3` remains audited as `weak`: `fib-vpp` carries zero `RFC9252-5-3` tags, and the existing kernel negative test (`TestRouteWithoutServiceSIDKeepsMPLSEncapsulation`) exercises a non-SID MPLS route rather than a Section 5 encapsulation failure condition (AC-7).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide registration, process boundary, compile-tag, and shared-machinery contracts.
  → Constraint: `ze-segment-routing-conf.yang` and its candidate verifier are always-on (not `ze_vpp`-gated), while `fib-vpp` stays behind `ze_vpp` and reads `segment-routing/srv6` via `ConfigReads` rather than central lists or direct cross-package calls.
- [ ] `internal/plugins/fib/README.md`, `docs/architecture/fib/README.md`, `docs/architecture/fib/fib-depth-4-srv6.md` - SRv6 ingress encapsulation programming in kernel and VPP FIB writers.
  → Constraint: retain the Prefix-SID-to-FIB input path, durable ownership keys under `meta/fib-vpp/srv6/`, `rpc.StateListMax` (4096) total key admission, per-table steering, and make-before-break replacement; replace interim random `fd00::/8` BSID generation outright with no fallback (`ai/rules/no-layering.md`).
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md` - VPP FIB source priority (`0x10`), lock-free atomic reload (`table-id`, `batch-size`, `batch-interval-ms`), and stale-route sweeping.
  → Constraint: store resolved SRv6 locator configuration in an `atomic.Pointer` outside `fibMu` so live config commits and rollbacks never block on VPP reconnects or route batches.
- [ ] `internal/component/config/README.md`, `docs/architecture/config/yang-config-design.md`, `ai/patterns/config-option.md`, `ai/rules/config.md` - YANG schema authoring, leafref references, candidate verifiers, and claims audit.
  → Constraint: every config node carries distinct `ze:help` (<=96 chars, <=25 words) and `description`; `fib vpp srv6 locator` uses standard YANG `leafref` (`require-instance true`) instead of a hand-written Go existence check; locator parsing uses `configvalue.ListEntries` rather than bare slice assertions; `config/claims` sees `segment-routing/srv6` via `fib-vpp`'s `ConfigReads` with zero allowlist entry.
- [ ] `internal/component/plugin/README.md`, `docs/architecture/plugin/plugin-system.md` - `ConfigReads` delivery and Stage 1 `joinConfigReads`.
  → Constraint: declare `ConfigReads: []string{"segment-routing/srv6"}` once on `fib-vpp`'s `registry.Registration` (do not repeat it in SDK `WantsConfig`); `joinConfigReads` joins it for startup, commit, and SIGHUP without auto-loading `fib-vpp` on kernel routers.
- [ ] `internal/test/README.md`, `docs/architecture/testing/runner-architecture.md`, `docs/architecture/testing/ci-format.md`, `docs/functional-tests.md` - VPP stub handlers, `.ci` format, disk store fixtures, and draft-first workflow.
  → Constraint: a VPP SRv6 functional fixture that requires durable daemon state MUST create/open a disk store via `daemonEnvironment(..., daemonStoreDisk)` and `ze init`; `test/vpp/` cases declare `option=needs-linux`.
- [ ] `internal/le/README.md`, `docs/architecture/le-tooling.md`, `docs/architecture/testing/interop.md` - composition root generation (`pluginimports.go`) and real-VPP SRv6 proof contract.
  → Constraint: `internal/le/plugin/imports/pluginimports.go` must discover `config.RegisterCandidateVerifier` callers alongside `RegisterServiceBlock`/`RegisterServiceChildren` so `./le repo update` blank-imports `internal/component/config/segmentrouting` into the generated composition root with no hardcoded list; AC-6 requires real VPP packet forwarding (`TestVPPSRv6ServiceRoute` and `bgp-srv6-change`), never a mock dataplane.
- [ ] `docs/features/srv6.md` and `plan/post-release/features/spec-srv6-static-segments.md` - user-facing SRv6 documentation and sibling scope boundary.
  → Constraint: `spec-srv6-static-segments` owns configured multi-segment static routes and a global encapsulation source-address setting; this spec owns the top-level SRv6 locator block, VPP single-Service-SID policy BSID allocation, live reload/doctor diagnostics, VPP stub/functional tests, real-VPP proof assertions, and `RFC9252-5-3` closure.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc9252.md` and `standards/rfc/full/rfc9252.txt` (Section 5) - BGP-based L3 service over SRv6.
  → Constraint: RFC 9252 Section 5 requires the ingress PE receiving an SRv6 L3 Service TLV to encapsulate customer IPv4/IPv6 packets in an outer IPv6 header whose destination is the received Service SID (and insert an SRH when required); the local VPP binding SID is local steering identity only and MUST NOT reuse the remote Service SID.
  → Constraint: skipping host offset `0` reserves the locator prefix network address (`prefix.Addr()`), and make-before-break SID replacement (`addSRv6Steer` in `internal/plugins/fib/vpp/srv6.go`) holds both the old and replacement BSIDs simultaneously before releasing the old policy, so even a single prefix needs at least 2 distinct non-zero BSIDs; `/128` (0 non-zero hosts) and `/127` (only 1 non-zero host, `::1`) cannot perform make-before-break replacement, making `/126` (`::1..::3`) the longest valid locator prefix and `/16`..`/126` the local validator bounds alongside reserved-range exclusions (`::/96`, `fe80::/10`, `ff00::/8`, `!Is4In6()`).

**Key insights:**
- `srv6.go`, `srv6_state.go`, `srv6_fallback.go`, `tables.go`, and `doctor_srv6.go` already implement AC-3, AC-4, AC-5, and the policy-before-steering half of AC-1; the remaining product code gap is replacing random `fd00::/8` BSID generation with the shared top-level locator surface, deterministic allocator, lock-free live reload, migration-safe restore, and doctor diagnostics.
- `internal/le/plugin/imports/pluginimports.go` currently discovers `RegisterServiceBlock` and `RegisterServiceChildren` in `serviceBlockRegistrars` but not `RegisterCandidateVerifier`; adding `RegisterCandidateVerifier` ensures `internal/component/config/segmentrouting` initializes in every binary, including builds without `ze_vpp`.
- `internal/component/config/claims/claims.go` (`FromConfigRoots(registry.ConfigSectionRootsMap())`) counts both `ConfigRoots` and `ConfigReads`, so `fib-vpp` declaring `ConfigReads: []string{"segment-routing/srv6"}` satisfies the schema-claims audit with zero allowlist entry and without auto-loading `fib-vpp` on kernel routers.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/fib/vpp/srv6.go` - `processSRv6Change`, `addSRv6Steer`, `delSRv6Steer`, `acquirePolicy`, `releasePolicy`, `checkSteeringOwner`, `requireTable`. Already creates encapsulating `SrPolicyAdd` before `SrSteeringAddDel`, shares policies by `b.bySID[sid]`, performs make-before-break replacement, checks table existence via `listIPTables`, and cleans up unused policies on `refs == 0`. Still allocates BSIDs in `acquirePolicy` using `crypto/rand.Read` forced into `fd00::/8`, with no locator config check and no fail-closed refusal when unset.
- [ ] `internal/plugins/fib/vpp/srv6_state.go` - `restore`, `loadState`, `sameSRv6Policy`, `dumpPolicies`, `dumpRoutes`. Persists policy, steering, and fallback JSON records under `meta/fib-vpp/srv6/{kind}/{identity}`, validates confirmed live ownership on reconnect/restart, refuses ambiguous unconfirmed live policies, and indexes confirmed policies with `policy.Table == b.tableID` into `b.bySID[policy.SID]` (failing with `"multiple owned SRv6 policies for SID"` if two live policies share one SID in `b.tableID`).
- [ ] `internal/plugins/fib/vpp/srv6_fallback.go` - `reserveState`, `checkpointSRv6Fallback`, `beginSRv6Fallback`, `finishSRv6Fallback`. Reserves all temporary keys against `rpc.StateListMax` (4096) before the first mutation and preserves IP/MPLS fallback cleanup ownership across restarts.
- [ ] `internal/plugins/fib/vpp/tables.go` - `vppChangeOf`, `routeTableOf`, `recordedRouteTable`, `removeFormerMain`, `finishReplayWindow`, `formerSteeringLocked`. Maps route table `254` to `fib vpp table-id` and `1000..1999` to their own VPP table numbers, and tracks main-table steering left in former VPP tables.
- [ ] `internal/plugins/fib/vpp/doctor_srv6.go` and `internal/plugins/fib/vpp/register_doctor.go` - registers runtime doctor check `fib-vpp-srv6` with codes `doctor-fib-vpp-srv6-refused` and `doctor-fib-vpp-srv6-former-table`. `srv6RefusalFix` currently distinguishes only store-unavailable (`ze init`) and `*missingTableError` (`vppctl ip[6] table add`); it has no `*srv6LocatorError` fix handling and no `doctor-fib-vpp-srv6-former-locator` warning.
- [ ] `internal/plugins/fib/vpp/register.go`, `fibvpp.go`, `yang/ze-fib-vpp-conf.yang` - registers `fib-vpp` with `ConfigRoots: []string{"fib/vpp"}` and no `ConfigReads`. `ze-fib-vpp-conf.yang` defines `table-id`, `batch-size`, and `batch-interval-ms` (no `srv6` container). `runFibVPPWithOpener` stores `tableID` and `batchCfg` atomically outside `fibMu`.
- [ ] `internal/plugins/fib/vpp/rfc9252_srv6_encap_red_test.go` - `srModelChannel` and `TestRFC9252VPPServiceRouteEncapsulatesTowardTheSID` plus lifecycle/failure/restart/collision/transition unit tests. Currently carries `// RFC naming: untagged` and zero `RFC9252-5-3` tags.
- [ ] `internal/plugins/fib/kernel/rfc9252_nexthop_srv6_linux_test.go` and `standards/rfc/discrimination/rfc9252/RFC9252-5-3.json` - `TestSRv6ServiceSIDSelectsIPv6Encapsulation` (`RFC9252-5-3 positive`) and `TestRouteWithoutServiceSIDKeepsMPLSEncapsulation` (`RFC9252-5-3 negative`). Audit verdict is `weak` because VPP is untagged and the kernel negative test only asserts MPLS retention without a SID rather than a Section 5 violation.
- [ ] `internal/test/cli/cmd_vpp_stub.go` - handles IP route, FIB source, MPLS, classify, ACL, and interface binapi messages, but does not blank-import `binapi/sr` or handle `sr_policy_add`, `sr_policy_del`, `sr_policies_dump`, `sr_steering_add_del`, `sr_steering_pol_dump`, or `ip_table_dump`.
- [ ] `internal/le/test/deployment/vpp_srv6_integration_test.go`, `vpp_srv6_managed_integration_test.go`, `vpp_srv6_probe_integration_linux_test.go`, `vpp_srv6_managed_probe_integration_linux_test.go`, `vppifacebgpsrv6.go` - prove real-VPP SRv6 encapsulation (external VPP, managed VPP restart with tenant tables, and live FRR egress decapsulation under traffic), but configure no `segment-routing srv6 locator` and do not assert `locatorPrefix.Contains(bsid)`.
- [ ] `internal/component/config/claims/claims.go`, `internal/component/config/plugin_verify.go`, `internal/le/plugin/imports/pluginimports.go` - `claims.Audit` reads `ConfigRoots` and `ConfigReads`; `config.RegisterCandidateVerifier` runs whole-tree pure validators at validate and reload; `pluginimports.go` walks `serviceBlockRegistrars` to generate the composition root.

**Behavior to preserve:**
- Ordinary IP, ECMP, blackhole/discard, and MPLS route programming in `fib-vpp` and `fib-kernel`, including plain-IP/MPLS operation without any `segment-routing` block or persistent daemon store.
- Existing `fib-vpp` SRv6 policy sharing across prefixes and tables, make-before-break replacement, per-table steering ownership (`254` -> `fib vpp table-id`, `1000..1999` -> matching VPP table), durable ownership keys under `meta/fib-vpp/srv6/`, `rpc.StateListMax` (4096) admission check, IP/MPLS fallback checkpointing and restoration, `requireTable` missing-table refusal, and `doctor-fib-vpp-srv6-former-table` reporting.
- Existing `fib-kernel` SEG6 encapsulation and `TestSRv6ServiceSIDSelectsIPv6Encapsulation` positive proof.
- Zero auto-loading of `fib-vpp` when an operator configures `segment-routing { srv6 { locator ... } }` on a kernel-dataplane router.
- Withdrawals (`delSRv6Steer`) and SRv6-to-IP replacements continue to succeed even if the operator removes or has not configured an SRv6 locator.

**Behavior to change:**
- Add shared always-on top-level YANG `segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }` with whole-tree candidate verification and optional `fib { vpp { srv6 { locator <name>; } } }` leafref selector.
- Replace random `fd00::/8` BSID generation in `fib-vpp` (`acquirePolicy`) with deterministic sequential allocation from the active configured locator prefix (skipping host `0`, `sid`, owned policies, and live VPP policies), failing closed with `*srv6LocatorError` before any durable state write or VPP RPC when no locator is configured, when multiple locators are configured without a selector, or when the locator prefix is exhausted.
- Support lock-free live reload of `segment-routing/srv6` and `fib/vpp` locator selection, migration-safe restore for confirmed policies on a former locator prefix (omitting them from `b.bySID` so mid-migration restarts never fail with `"multiple owned SRv6 policies for SID"`), and `doctor-fib-vpp-srv6-former-locator` warnings plus exact `set ...` fixes in `fib-vpp-srv6`.
- Add stateful SRv6 handlers to `le test vpp stub`, parse and VPP functional `.ci` tests, locator configuration and `locatorPrefix.Contains(bsid)` assertions in real-VPP proofs (`TestVPPSRv6ServiceRoute`, `bgp-srv6-change`), and complete `RFC9252-5-3` coverage, native discrimination records, and independent rejudgment to `enforced`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `fib-vpp` SRv6 policy & steering lifecycle | `internal/plugins/fib/vpp/srv6.go` (`addSRv6Steer`, `delSRv6Steer`, `acquirePolicy`, `releasePolicy`, `checkSteeringOwner`), `srv6_state.go` (`restore`, `loadState`) | Installs encapsulating SR policy before steering, shares policies by SID, performs make-before-break replacement, and reconciles durable ownership under `meta/fib-vpp/srv6/`; generates random `fd00::/8` BSIDs in `acquirePolicy` | Extends lifecycle/restore for locator-aware `b.bySID` indexing and migration; replaces random `fd00::/8` BSID generation outright with deterministic locator allocation and fail-closed `*srv6LocatorError` |
| `fib-vpp` lock-free atomic config reload | `internal/plugins/fib/vpp/register.go` (`runFibVPPWithOpener`), `fibvpp.go` (`newFibVPPConfigTx`, `parseFibVPPSections`) | Applies `table-id`, `batch-size`, and `batch-interval-ms` atomically outside `fibMu` so commits never block behind VPP reconnects or route batches | Extends with `atomic.Pointer[srv6LocatorConfig]` and parsing of `segment-routing/srv6` plus `fib/vpp/srv6/locator` |
| Plugin `ConfigReads` delivery & claims audit | `internal/component/plugin/server/startup.go` (`joinConfigReads`), `internal/component/config/claims/claims.go` (`FromConfigRoots`) | Delivers read-only config roots to a plugin at validate, startup, commit, and SIGHUP without auto-loading it, and counts them as claimed in `claims.Audit` | Extends `fib-vpp`'s `registry.Registration` with `ConfigReads: []string{"segment-routing/srv6"}` so kernel routers never auto-load `fib-vpp` and `claims/allowlist.json` stays untouched |
| Whole-tree config candidate verifier registry | `internal/component/config/plugin_verify.go` (`RegisterCandidateVerifier`, `RunCandidateVerifiers`), `internal/le/plugin/imports/pluginimports.go` (`serviceBlockRegistrars`) | Runs pure whole-tree validators during `ze config validate`, commit verify, and daemon reload | Extends by registering `segment-routing-srv6-locators` from `internal/component/config/segmentrouting/register.go` and adding `RegisterCandidateVerifier` to `serviceBlockRegistrars` so `./le repo update` links it in every binary |
| YANG `leafref` reference validation & completion | `internal/component/config/yang/reference_instances.go` (`ReferenceInstances`), `internal/component/config/yang/validator_instance.go` (`ValidateReferences`) | Drives CLI editor completion and commit refusal of dangling references from a single YANG `leafref` declaration | Extends `ze-fib-vpp-conf.yang` with `leafref` path `/sr:segment-routing/sr:srv6/sr:locator/sr:name` (`require-instance true`) instead of writing a duplicate Go existence check |
| `fib-vpp-srv6` runtime doctor check | `internal/plugins/fib/vpp/doctor_srv6.go` (`srv6CheckDecl`, `srv6DoctorFindings`, `srv6RefusalFix`), `register_doctor.go` | Reports SRv6 restore failures, refused routes (`doctor-fib-vpp-srv6-refused`), and former-table steering (`doctor-fib-vpp-srv6-former-table`) with exact fix commands | Extends `srv6RefusalFix` for `*srv6LocatorError` (`set ...` commands) and adds `doctor-fib-vpp-srv6-former-locator` warnings for confirmed policies outside the active locator |
| GoVPP socket test stub | `internal/test/cli/cmd_vpp_stub.go` (`vppStubState`, `serveVPPClient`, `handle`), `cmd_vpp_stub_acl.go`, `cmd_vpp_stub_interfaces.go` | Emulates VPP binapi over a Unix socket and writes JSONL request logs for `test/vpp/*.ci` | Extends with `cmd_vpp_stub_srv6.go` handling `sr_policy_add`, `sr_policy_del`, `sr_policies_dump`, `sr_steering_add_del`, `sr_steering_pol_dump`, and `ip_table_dump` |
| Real-VPP SRv6 deployment proofs | `internal/le/test/deployment/vpp_srv6_integration_test.go` (`TestVPPSRv6ServiceRoute`), `vpp_srv6_managed_integration_test.go`, `vppifacebgpsrv6.go` (`bgp-srv6-change`) | Drives real VPP (external, managed restart with tenant tables, and FRR egress peer under traffic) with BGP UPDATEs and wire packet capture | Extends configs with `segment-routing { srv6 { locator ... } }` and strengthens live dump assertions to verify `locatorPrefix.Contains(bsid)` on every policy and steering entry |
| IS-IS SRv6 locator originator publisher | `internal/plugins/isis/locator_origin.go` (`tlvSRv6Locator`) | Reads received IS-IS TLV 27 locators from the LSDB for BGP MUP DSD/ISD verification | Does not apply: reads remote IGP-learned locators from the LSDB and defines no local router SRv6 locator configuration |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | system door | "Always-on code MUST NOT import a gated package." | agrees | `internal/component/config/segmentrouting` and its YANG are always-on and import nothing from `ze_vpp`; `fib-vpp` (under `ze_vpp`) imports `segmentrouting` one-way. |
| `ai/doors/system.md` | A plugin can run in another process | system door | "Reach another unit through the boundary that survives a process split" | agrees | `fib-vpp` receives `segment-routing/srv6` via the standard `ConfigReads` config-section delivery RPC and persists ownership via `p.StateKeys(ctx)`, working identically internal or forked. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/le/plugin/imports` | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | Unchanged: `ze_exabgp` and `ze_bgp` gating in `feature-gates.txt` are not touched. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/le/plugin/imports` | "Every shipped optional feature is default-on and compile-out-able" | agrees | `fib-vpp` stays compile-out-able under `ze_vpp` in `feature-gates.txt`; always-on `internal/component/config/segmentrouting` holds only shared core config schema and validation like `config/service`. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/le/plugin/imports` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | `segment-routing-srv6-locators` and `verifyFibVPPConfig` are pure in-process verifiers that validate offline and live identically without spawning external run loops. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/le/plugin/imports` | "runs as one VRF-aware process serving all network instances (Option B2)" | agrees | Unchanged: `fib-vpp` remains one process serving main and per-VRF tables (`1000..1999`), sharing one SR policy per SID across tables. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "we should use/store the hash of the yang we pre-compiled" | agrees | New `ze-segment-routing-conf.yang` and updated `ze-fib-vpp-conf.yang` regenerate compiled Go and `compiled-sources.json` via `./le yang glue update`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "A fresh download generates the built-in YANG cache on its first build." | agrees | Only `.yang` source files and generator logic are tracked; compiled YANG cache remains ignored and generated by `./le yang glue update`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "The interactive CLI and config editor follow shell key conventions" | agrees | Unchanged: no CLI or config editor key handling is modified. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "The settings a client gives feature X" | agrees | `fib vpp srv6 locator` lives in `ze-fib-vpp-conf.yang` (`ze_vpp`-gated) while the shared top-level `segment-routing srv6 locator` surface is owned by always-on `ze-segment-routing-conf.yang` per Thomas's 2026-11-24 owner ruling. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | Unchanged: BGP and BFD YANG augments are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | Unchanged: BFD client grammar is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Unchanged: config editor session adoption is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "The adoption offer is by identity (account and origin)." | agrees | Unchanged: config editor session adoption identity rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Adopting requires the `config set` permission" | agrees | Unchanged: config editor adoption permissions are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Unchanged: config editor adoption scoping is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "The config editor's session verbs are verb first" | agrees | Unchanged: config editor session verbs are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "The allow and deny source lists of a service are checked by the service itself" | agrees | Unchanged: service socket source-list checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | Unchanged: WireGuard firewall source lists are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | `segment-routing srv6 locator` defines local router SRv6 locator prefixes, not an address-matching ACL group. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Unchanged: empty address-group commit validation is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | Unchanged: address-list `none` keyword semantics are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "A deny, drop or reject rule whose own address list is the literal `[ none ]`" | agrees | Unchanged: literal `[ none ]` blocking rule handling is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | Unchanged: blocking rules referencing `none` groups are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Every named definition a config references by `@name` lives under `policy`" | agrees | SRv6 locators are referenced by YANG `leafref` (not `@name` policy groups) and live at top-level `segment-routing { srv6 { locator } }` per Thomas's 2026-11-24 ruling. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "An address group names each source of its members by the form of its entries" | agrees | Unchanged: `policy address-group` member-source leaf names are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "A list may name a defined empty group alongside other members." | agrees | Unchanged: mixed empty-group list validation is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`" | agrees | Unchanged: policy group names and leaves are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups." | agrees | Unchanged: family-incompatible address-group validation is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Unchanged: service ACL prefix precedence is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Equal-length matches on both service lists deny access." | agrees | Unchanged: equal-length service ACL tie-breaking is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | Unchanged: management lockout confirmed-commit guard is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Unchanged: `policy` root boot-hold protection is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec" | agrees | Unchanged: IPsec policy expansion is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Unchanged: address-group membership source exclusivity is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | Unchanged: URL address-group scheme handling is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Unchanged: address-group `invert` modifier is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Unchanged: `invert yes` source coverage is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic`" | agrees | Unchanged: `dynamic` address-group `invert yes` refusal is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Correlated `(source, destination)` 2-tuples stay separate from unary `address-group`" | agrees | Unchanged: policy group schemas are untouched (and superseded by the 2026-12-20 row). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Add `external` as a 6th mutually exclusive firewall-augmented membership source" | agrees | Unchanged: firewall `external` address-group source is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`" | agrees | Unchanged: unary `policy address-group` rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "When the same YANG structure or type is needed in two places" | agrees | `ze-fib-vpp-conf.yang` imports `ze-segment-routing-conf` (`prefix sr`) and references `/sr:segment-routing/sr:srv6/sr:locator/sr:name` via `leafref` rather than duplicating locator definitions. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Use `tcp-mss` for the fixed MSS in firewall and policy routing rules" | agrees | Unchanged: `tcp-mss` and `key-chain` naming are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Every service that contacts a configured server states the source address of its packets" | agrees | Unchanged: no outbound server connection is added; SRv6 locator config defines local BSID prefixes only. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "The source address of the row above is set on each server, not once for the service" | agrees | Unchanged: no per-server outbound client is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Ze has no built-in server. It contacts no outside service" | agrees | Unchanged: Ze contacts no external service and has no built-in default locator (fails closed when unset). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | Unchanged: IPsec peer configuration is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "Completion lists the well-known public DNS servers (Google, Cloudflare and others)" | agrees | Unchanged: DNS/whois completion catalogs are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "On a service that binds its own listeners (`service dns-resolver`, `environment mcp`, `l2tp auth radius`), outbound `source-address` also accepts `listener`" | agrees | Unchanged: listener-bound outbound source-address handling is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/plugin/imports` | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path" | agrees | Unchanged: startup rescue configuration behavior for `policy` is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel`, `internal/le/plugin/imports` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | `segment-routing srv6 locator` is dataplane-neutral and `fib vpp srv6 locator` stays inside `fib vpp`, introducing no kernel-only/VPP data-plane mismatch. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel`, `internal/le/plugin/imports` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | Unchanged: data-plane mismatch validation runs through the existing shared verifier pipeline. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel`, `internal/le/plugin/imports` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Unchanged: VPP firewall verifier rules are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel`, `internal/le/plugin/imports` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | `fib vpp srv6 locator` stays inside `fib { vpp }` and `segment-routing { srv6 { locator } }` is dataplane-neutral, introducing no non-plane selector spelling. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Unchanged: BGP egress next-hop rewriting is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Unchanged: BGP export policy next-hop intent is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Unchanged: BGP built-in next-hop chain steps are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Unchanged: BGP export chain folding is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Unchanged: policy statement next-hop validation is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Unchanged: BGP forwarded vs originated next-hop handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps" | agrees | Unchanged: implied filter-chain reporting is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Unchanged: an unset SRv6 locator never prevents `ze start`; `fib-vpp` fails closed per SRv6 route and reports via `fib-vpp-srv6`. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Unchanged: start-time data-plane mismatch handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services" | agrees | Unchanged: essential-service boot-hold rules are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Unchanged: superseded by the 2026-12-14 row below; no new mandatory declarations added. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Unchanged: superseded by the 2026-12-14 row below; no management-only recovery mode added. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Keep existing plugin failure handling." | agrees | `fib-vpp` retains existing plugin startup and reload failure handling; locator refusals stay route-level under `fib-vpp-srv6` rather than altering daemon boot recovery. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Unchanged: BGP reactor lock-free peer list is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu`" | agrees | Unchanged: BGP reactor command locking is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group" | agrees | Unchanged: BGP peer configuration failure reporting is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Unchanged: BGP neighbor reload retry is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Unchanged: firewall term address leaf-lists are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Unchanged: SRv6 service routes and MPLS pushes continue flowing through `locrib` and `sysrib` into `fib-vpp` and `fib-kernel`. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Unchanged: built-in authorization profiles are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "A BGP prefix-list entry may name an address group (`policy address-group`)" | agrees | Unchanged: BGP prefix-list address-group expansion is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | Unchanged: shared router-id handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | Unchanged: policy-route startup rescue is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Unchanged: startup rescue configuration behavior is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "The pipe wins: a command path names the subject and stops" | agrees | No new CLI command or subcommand is added; existing `show fib vpp` and `show doctor` retain pipe-based shaping. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "A pipe operation works on the answer of the command before it." | agrees | Unchanged: pipe operation semantics and protocol-provider dispatch are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | Unchanged: BGP graceful-restart marker storage is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Unchanged: CLI table rendering layout is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Unchanged: `show bgp` command hierarchy is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | Unchanged: no imperative `request` mutation command is added; locator config is declarative through YANG and `commit`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Unchanged: shell interface commands are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "Each operational subject owns one rich, logically nested data tree." | agrees | Unchanged: no operational subject is split into subcommands. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "are standard pipe commands across subjects. Server-side indexed narrowing uses" | agrees | Unchanged: standard pipe commands are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "fits the terminal horizontally. Ze uses horizontal columns when they fit" | agrees | Unchanged: human auto-fit rendering is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | Unchanged: `show fib vpp` and `show doctor` already return row arrays with explicit identity fields. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | Unchanged: BGP peer-row fields are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "Uniform route payload shape and pipe lookup: every BGP route row" | agrees | Unchanged: BGP route row shape is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "declares one default selector: one of its" | agrees | Unchanged: command default selector declarations are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "When the one word typed after a command names a view that command registers" | agrees | Unchanged: view-word dispatch is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "A word left over after a command's declared grammar" | agrees | Unchanged: leftover-word refusal in dispatcher is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "Every command declares, for each of its" | agrees | Unchanged: typed limit key declarations are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "has the BGP address family as its type (the `address-family` value kind)" | agrees | Unchanged: BGP family limit validation is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Consistent: no compatibility fallback is kept for random `fd00::/8` BSIDs or deprecated spellings. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | Unchanged: no command view or child command is added. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "A configured object whose name is the word of a child command" | agrees | Unchanged: child-command shadowing warnings are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | Unchanged: `show bgp rib` and `show rib` selectors are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "is pre-processing: it narrows the command's own data, in the daemon or the plugin, before the command answers." | agrees | Unchanged: `limit` vs `where` pipe ordering is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Unchanged: `show bgp peer` subject is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | Unchanged: `show bgp peer` list payload is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | Unchanged: BGP summary view is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "the state cell of each peer of" | agrees | Unchanged: BGP summary state-cell rendering is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | Unchanged: BGP peer history row keys are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected" | agrees | No new CLI command is added; `show fib vpp`, `show doctor`, and the new `segment-routing` YANG/JSON keys use lowercase kebab-case. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "On `show bgp peer`, the default key is `name`. `show bgp peer Check`" | agrees | Unchanged: `show bgp peer` default key is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "we also want to be able to filter per the destination ip (ip)" | agrees | Unchanged: `show bgp peer` destination IP filter is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "selects peers in remote AS 65001." | agrees | Unchanged: `show bgp peer` ASN filter is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "On `show bgp peer`, `name` selects a configured name only." | agrees | Unchanged: `show bgp peer` `name` vs `ip` separation is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/plugins/fib/kernel` | "A named commit holds announcements through its own action" | agrees | Unchanged: `request commit announce` is untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/fib/kernel` | "Every engine operation names the message it carries or `none` with a reason" | agrees | No new engine operation is introduced; `fib-vpp` uses existing `ConfigReads` section delivery and `StateKeys`. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/fib/kernel` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Unchanged: `fib-vpp` retains lossless `(system-rib, best-change)` delivery. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/fib/kernel` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | Unchanged: `fib-vpp` is loaded via `fib vpp` or `interface backend vpp`, and optional-dependency boot handling is untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/fib/kernel` | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant" | agrees | Unchanged: ExaBGP `AS_SET` grant is untouched. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/plugins/fib/kernel` | "The RIB owes no order between different prefixes it sends together" | agrees | `fib-vpp` locator allocation and policy sharing are order-independent across unrelated prefixes; per-prefix replacement and withdrawal order is preserved. |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/plugins/fib/kernel` | "The RIB code the reactor code are based on the same commit compile" | agrees | Unchanged: no new address family or RIB decoder is introduced; SRv6 Service SIDs continue arriving on existing `BestChangeEntry.SRv6SID`. |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib/kernel` | "When a primary link fails, fib-kernel itself rewrites each protected kernel route to its precomputed LFA or TI-LFA backup" | agrees | Unchanged: `fib-kernel` LFA/TI-LFA takeover is untouched; this spec edits only `internal/plugins/fib/kernel/rfc9252_nexthop_srv6_linux_test.go`. |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib/kernel` | "Fast-reroute metrics are split by layer: OSPF reports the backups SPF computed" | agrees | Unchanged: OSPF and `fib-kernel` fast-reroute metrics are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/test/cli` | "The proposed alarm defaults apply together." | agrees | Unchanged: fleet alarm defaults are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/test/cli` | "Thomas chose the following rule for Resource high at reconnect." | agrees | Unchanged: fleet alarm reconnect handling is untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/test/cli` | "When a critical alarm becomes visible again after its cause clears" | agrees | Unchanged: fleet critical alarm toasts are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/test/cli` | "For Force complete on a staged rollout" | agrees | Unchanged: fleet staged rollout behavior is untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/test/cli` | "Add the device Alarms tab" | agrees | Unchanged: fleet UI tabs are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/test/cli` | "Do not build the fleet interface in ze by default; build it in zem (and zem-demo)" | agrees | Unchanged: `cmd_vpp_stub_srv6.go` adds only VPP stub binapi handlers in `internal/test/cli` and does not touch `ze_fleet_ui` or `feature-gates.txt`. |
| `docs/architecture/fib/fib-depth-4-srv6.md` | VPP backend | `internal/plugins/fib/vpp` | "The received Service SID is the policy's **only segment**, never its local binding SID." | agrees | Deterministic locator allocation assigns a distinct local BSID inside the configured locator prefix, skipping `sid`, and keeps the received Service SID as the sole segment in `SrPolicyAdd`. |
| `docs/architecture/fib/fib-depth-4-srv6.md` | VPP backend | `internal/plugins/fib/vpp` | "`acquirePolicy` allocates a random IPv6 ULA binding SID and sends `sr_policy_add` with encapsulation enabled." | departs | Per Thomas's 2026-11-24 owner ruling, `acquirePolicy` replaces random `fd00::/8` ULA BSID allocation with deterministic sequential allocation inside the active configured `segment-routing srv6 locator` prefix and fails closed when unset, ambiguous, or exhausted; Phase 2 updates `docs/architecture/fib/fib-depth-4-srv6.md` in the same diff. |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | `internal/plugins/fib/vpp` | "VPP v26.06 looks an encapsulated packet up in the IPv6 table its SRv6 policy names (`fib_table`), whatever table the steered prefix is in, and refuses with -13 a policy whose table it does not hold." | agrees | Policies continue to set `FibTable` to `fib vpp table-id` while steering sets `TableID` per route table (`254` -> `table-id`, `1000..1999` -> instance table). |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | A committed table-id waits for the next writer | `internal/plugins/fib/vpp` | "The value is an atomic, outside the lifecycle lock." | agrees | Resolved SRv6 locator state is stored in `atomic.Pointer[srv6LocatorConfig]` outside `fibMu`, preserving non-blocking 1-second commit apply during VPP reconnects. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/plugin/imports`, `internal/le/test/deployment` | "Publish development documentation under `release/master/` and reserve `release/YY.WW.XX/`" | agrees | Unchanged: documentation publication paths are untouched. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/plugin/imports`, `internal/le/test/deployment` | "Use the feature catalogue for discovery, a primary operator guide for instructions" | agrees | Setup instructions live in `docs/guide/vpp.md` and `docs/guide/configuration.md`; `docs/features/srv6.md` explains behavior and `features/route-installation.md` records evidence. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/plugin/imports`, `internal/le/test/deployment` | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles." | agrees | Every `segment-routing { srv6 { locator ... } }` example added to docs and guides validates against the checkout's YANG schema and `ze config validate`. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/plugin/imports`, `internal/le/test/deployment` | "For Codex CLI, use the in-process adapter and verified reads." | agrees | Unchanged: Codex CLI hook adapter is untouched. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | `TestVPPSRv6ServiceRoute` and `bgp-srv6-change` remain userspace VPP proofs (`KernelCapabilitiesNone`) and require no Linux SRv6 kernel capabilities. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment` | "End the historical 4.2 api-flow comparison when the first route has been added back" | agrees | Unchanged: ExaBGP 4.2 historical comparison is untouched. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Unchanged: ExaBGP VPN helper startup is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Ze refuses to run VPP unmanaged. When VPP is external, the operator accepts that Ze may terminate and restart it" | agrees | Unchanged: VPP lifecycle supervision rules are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly" | agrees | Unchanged: VPP restart mechanism is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects" | agrees | `fib-vpp` continues reusing confirmed live SRv6 ownership on reconnect without killing or dropping forwarding. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model" | agrees | Unchanged: VPP loss reflection in Ze's model is owned by the `vpp` component, untouched here. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "One timer: the alive test and the loss declaration use the same time" | agrees | Unchanged: VPP liveness timer (superseded by the two-limits row below) is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "As soon as a loss is declared, Ze makes sure the process is terminal (kill through the retained pidfd" | agrees | Unchanged: VPP process termination via pidfd is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "has exactly two forms. (1) Inside the single timer Ze reconnects to the same pidfd-proven process" | agrees | Unchanged: `fib-vpp` reconnect reconciliation supports both adoption on live VPP and replay after forced restart. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Blackholing during the restart is accepted. Routes are withdrawn" | agrees | Unchanged: VPP restart withdrawal threshold is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings" | agrees | Unchanged: systemd unit inspection is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Two limits. The alive test and the loss declaration use the same time" | agrees | Unchanged: VPP two-limit recovery timers are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Form (1) adopts on the presence of data" | agrees | `fib-vpp` background replay and durable SRv6 restore preserve live forwarding without blocking adoption. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery." | agrees | Unchanged: VPP crash-loop bounds are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "After a withdrawal Ze keeps retrying recovery with a growing backoff." | agrees | Unchanged: VPP backoff recovery loop is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "The VPP loss itself triggers no withdrawal: no VPP-backed interface goes down" | agrees | Unchanged: protocol timers continue running across VPP recovery. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported" | agrees | Unchanged: systemd unit mismatch reporting is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Ze's own VPP build is always installed with Ze: no installation of Ze is without it." | agrees | Unchanged: VPP packaging is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Ze starts only its own VPP, the one installed with Ze." | agrees | Unchanged: VPP binary discovery is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Every Ze patch is ported to VPP version 26, and that one version is used everywhere." | agrees | Real-VPP SRv6 proofs (`TestVPPSRv6ServiceRoute`, `bgp-srv6-change`) run against pinned VPP v26.06. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Every appliance image carries Ze's VPP, test images included" | agrees | Unchanged: appliance image packing is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "nFPM stays the tool that assembles the package" | agrees | Unchanged: nFPM DEB/RPM packaging is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP" | agrees | This spec stays under `plan/post-release/features/`, `fib-vpp` stays behind `ze_vpp`, and all docs preserve the post-release status of VPP. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Ze starts VPP only in a way that it controls: it spawns the process itself" | agrees | Unchanged: VPP startup control is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Who starts VPP and which VPP runs are two questions." | agrees | Unchanged: VPP binary identity vs systemd start delegation is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files" | agrees | Unchanged: VPP embedded extraction is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | Unchanged: VPP backend refusal without Ze's VPP is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "A DEB, an RPM and every other package carry the same single `ze` program" | agrees | Unchanged: single-binary package layout is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Ze does not work with a VPP that is not its own: it reports it and does not use it." | agrees | Unchanged: non-Ze VPP rejection is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "The time between two tries to start VPP doubles, up to a maximum that is not long." | agrees | Unchanged: VPP start-retry backoff cap is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up in Ze's model only when VPP has stayed up for a wait." | agrees | Unchanged: VPP post-crash stability wait is untouched. |
| `standards/rfc/short/rfc9252.md` | Compliance Checklist | RFC 9252 Section 5 | "[RFC9252-5-3] [MUST] it indicates that the egress PE supports SRv6 overlay, and the BGP ingress PE receiving this route MUST perform IPv6 encapsulation and insert an SRH [RFC8754] when required (§5)" | agrees | Kernel SEG6 and VPP SR policy + steering both encapsulate toward the received Service SID; both backends receive positive and negative tagged tests, native discrimination records, and independent rejudgment. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **Configuration input:** Operator writes `segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }` and optionally `fib { vpp { srv6 { locator <name>; } } }` via config file, CLI `set`, SSH/web editor, or gNMI/API commit.
- **Route event input:** `(system-rib, best-change)` batch (`sysribevents.BestChangeBatch`) carrying `Prefix`, `TableID`, `Action`, and valid IPv6 `SRv6SID` extracted from BGP Prefix-SID attribute (code 40) L3 Service TLV (type 5).

### Transformation Path
1. **Schema parse & leafref check (`internal/component/config/yang`):** Parses `segment-routing/srv6/locator` (`zt:node-name`, `zt:prefix-ipv6`, mandatory `prefix`) and verifies `fib/vpp/srv6/locator` leafref against `/sr:segment-routing/sr:srv6/sr:locator/sr:name`.
2. **Whole-tree candidate verification (`internal/component/config/segmentrouting`):** Registered `CandidateVerifier` (`segment-routing-srv6-locators`) parses every locator via `configvalue.ListEntries`, enforces canonical masked IPv6 CIDR, `/16`..`/126` length bounds, non-reserved ranges (`::/96`, `fe80::/10`, `ff00::/8`, `!Is4In6()`), and pairwise non-overlap.
3. **Config delivery (`internal/component/plugin/server` -> `fib-vpp`):** `fib-vpp` declares `ConfigRoots: ["fib/vpp"]` and `ConfigReads: ["segment-routing/srv6"]`. `joinConfigReads` delivers both subtrees at `ze config validate`, startup, commit, and SIGHUP. `parseFibVPPSections` builds an immutable `srv6LocatorConfig` (configured locator map + optional explicit selector) and stores it into `atomic.Pointer[srv6LocatorConfig]` outside `fibMu`.
4. **BSID resolution & allocation (`internal/plugins/fib/vpp/srv6.go`):** When `addSRv6Steer` needs a policy for `(sid, b.tableID)` and no confirmed policy for `sid` exists inside the active locator prefix, `resolveActiveLocator` selects the active locator (0 -> `*srv6LocatorError`; 1 & unset -> sole locator; >1 & unset -> `*srv6LocatorError` naming candidates; explicit -> named locator) and `allocateBSID` scans host offsets starting at `prefix.Addr().Next()` while `prefix.Contains(candidate)` deterministically, skipping `sid`, `b.policies`, and live `dumpPolicies()` entries. Exhaustion returns `*srv6LocatorError` before any durable write or VPP RPC.
5. **Durable intent, VPP programming & confirmation (`internal/plugins/fib/vpp/srv6.go`, `srv6_state.go`):** Persists planned policy under `meta/fib-vpp/srv6/policy/<bsid>`, sends `SrPolicyAdd` (`IsEncap: true`, `FibTable: b.tableID`, `Sids: [sid]`), confirms policy durably, persists pending steering under `meta/fib-vpp/srv6/route/<sha256>`, sends `SrSteeringAddDel` (`BsidAddr: bsid`, `TableID: key.table`), confirms steering, and releases replaced policies when `refs == 0`.
6. **Migration & doctor visibility (`internal/plugins/fib/vpp/srv6_state.go`, `doctor_srv6.go`):** On restore or live reload after a locator change, confirmed live policies outside the active locator stay owned in `b.policies` (never rejected on restore, never indexed in `b.bySID`), trigger make-before-break migration on the next announcement for each prefix, and surface under `doctor-fib-vpp-srv6-former-locator` until all references migrate or withdraw.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Operator config <-> Config validator | YANG schema (`ze-segment-routing-conf`, `ze-fib-vpp-conf`) + `config.RegisterCandidateVerifier` (`segment-routing-srv6-locators`) + `verifyFibVPPConfig` | No |
| Plugin server <-> `fib-vpp` | `ConfigSection` delivery over DirectBridge or TLS/RPC for `fib/vpp` and `segment-routing/srv6` (`ConfigReads`) | No |
| `fib-vpp` <-> Daemon `statestore` | `sdk.Plugin.StateKeys(ctx)` over `meta/fib-vpp/srv6/{kind}/{identity}` (no schema change to persisted JSON) | No |
| `fib-vpp` <-> VPP dataplane | GoVPP binary API (`sr_policy_add`, `sr_policy_del`, `sr_policies_dump`, `sr_steering_add_del`, `sr_steering_pol_dump`, `ip_table_dump`) | No |
| `fib-vpp` <-> `ze show doctor` | Stage 1 runtime check `fib-vpp-srv6` (`OnDoctorCheck`) returning `doctor-fib-vpp-srv6-refused`, `doctor-fib-vpp-srv6-former-table`, and `doctor-fib-vpp-srv6-former-locator` | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/`, `pkg/`, `cmd/`, and `test/` for `meta/fib-vpp/srv6`, `srv6Policy`, `srv6Route`, `srv6Fallback`, `SrPolicyAdd`, `SrSteeringAddDel`, `SrPoliciesDump`, `SrSteeringPolDump`, and `segment-routing` (positive controls: `internal/plugins/fib/vpp/srv6.go` for VPP SRv6 API calls, `internal/plugins/fib/vpp/srv6_state.go` for `meta/fib-vpp/srv6/` JSON state, `internal/plugins/fib/vpp/fibvpp.go` for `fib/vpp` config JSON decoding, and `internal/test/cli/cmd_vpp_stub.go` for VPP stub socket decoding). No BGP wire format, plugin IPC envelope, or `meta/fib-vpp/srv6/` persisted JSON schema changes: the only changed wire payloads are the new config sections (`segment-routing/srv6` and optional `fib/vpp.srv6.locator`) delivered over the existing `ConfigSection` JSON RPC and the VPP stub's decoding/encoding of existing GoVPP `binapi/sr` messages.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `ConfigSection` JSON (`segment-routing/srv6`, `fib/vpp`) | writer | `internal/component/config/plugin_verify.go` (`BuildEndpointSections`, `BuildReloadSections`) and `internal/component/plugin/server/startup.go` (`DeliverConfig`, `joinConfigReads`) | Existing generic `Tree.ToPluginMap` JSON marshaler serializes every declared `ConfigRoots` and `ConfigReads` subtree | Preserve unchanged: generic serializer automatically emits `segment-routing/srv6` and `fib/vpp.srv6.locator` |
| `ConfigSection` JSON (`segment-routing/srv6`, `fib/vpp`) | reader | `internal/plugins/fib/vpp/fibvpp.go` (`parseFibVPPSections`, `parseFibVPPConfig`) and `internal/component/config/segmentrouting/locator.go` (`ParseLocators`) | `parseFibVPPConfig` currently rejects any key outside `table-id`, `batch-size`, `batch-interval-ms`; `parseFibVPPSections` currently ignores roots other than `fib/vpp` | Change: add `srv6` key parsing in `parseFibVPPConfig`, parse `segment-routing/srv6` via shared `segmentrouting.ParseSRv6Section` in `parseFibVPPSections`, and validate whole tree in `segmentrouting` candidate verifier |
| GoVPP `binapi/sr` (`sr_policy_add`, `sr_policy_del`, `sr_policies_dump`, `sr_steering_add_del`, `sr_steering_pol_dump`) | writer | `internal/plugins/fib/vpp/srv6.go` (`acquirePolicy`, `releasePolicy`, `steer`) and `srv6_state.go` (`dumpPolicies`, `dumpRoutes`) | Existing GoVPP calls encode `SrPolicyAdd`, `SrPolicyDel`, `SrSteeringAddDel`, `SrPoliciesDump`, `SrSteeringPolDump`; `BsidAddr` previously came from `crypto/rand` `fd00::/8` | Change BSID value source only: `BsidAddr` now comes from the active configured locator prefix; GoVPP wire message layout is unchanged |
| GoVPP `binapi/sr` (`sr_policy_add`, `sr_policy_del`, `sr_policies_dump`, `sr_steering_add_del`, `sr_steering_pol_dump`) | reader | Real VPP daemon (`vpp v26.06` outside repository, `src/vnet/srv6/sr_api.c`), `internal/plugins/fib/vpp/rfc9252_srv6_encap_red_test.go` (`srModelChannel`), and `internal/test/cli/cmd_vpp_stub_srv6.go` (new) | Real VPP already decodes `binapi/sr`; `srModelChannel` models it in unit tests; `cmd_vpp_stub.go` currently returns `errVPPStubUnhandled` for all `sr_*` messages | Preserve real VPP & `srModelChannel`; add stateful `binapi/sr` and `ip_table_dump` handlers in `cmd_vpp_stub_srv6.go` so functional tests exercise the full socket path |
| `meta/fib-vpp/srv6/{kind}/{identity}` JSON | writer | `internal/plugins/fib/vpp/srv6_state.go` (`savePolicy`, `saveRoute`) and `srv6_fallback.go` (`saveFallback`) | Serializes `srv6Policy`, `srv6Route`, `srv6Fallback` structs unchanged | Preserve unchanged: existing persisted records (including former-locator BSIDs) deserialize cleanly without migration |
| `meta/fib-vpp/srv6/{kind}/{identity}` JSON | reader | `internal/plugins/fib/vpp/srv6_state.go` (`loadState`, `restore`) | Deserializes `srv6Policy`, `srv6Route`, `srv6Fallback` and reconciles against live VPP dumps | Change restore indexing only: confirmed policies outside the active locator stay in `b.policies` and are excluded from `b.bySID` |

### Integration Points
- `internal/component/config/segmentrouting` - new always-on package holding `yang/ze-segment-routing-conf.yang`, pure locator parser/validator (`ParseLocators`, `ParseSRv6Section`), and `config.RegisterCandidateVerifier` registration.
- `internal/le/plugin/imports/pluginimports.go` - adds `"RegisterCandidateVerifier"` to `serviceBlockRegistrars["internal/component/config"]` so `./le repo update` blank-imports `internal/component/config/segmentrouting` into the generated composition root.
- `internal/plugins/fib/vpp` - imports `internal/component/config/segmentrouting` for shared parsing, adds `fib/vpp/srv6/locator` leafref in `ze-fib-vpp-conf.yang`, adds `ConfigReads: []string{"segment-routing/srv6"}`, replaces random ULA allocation in `acquirePolicy` with deterministic locator allocation, updates `restore` and `doctor_srv6.go`.
- `internal/plugins/fib/kernel` - updates `RFC9252-5-3` negative unit proof (under `ze-test-judge` approval).
- `internal/test/cli` and compiled functional fixture (`internal/test/fixture`) - adds stateful VPP stub SRv6 handlers and compiled functional fixture `vpp/vpp-srv6-service-policy`.
- `internal/le/test/deployment` - updates `TestVPPSRv6ServiceRoute` (external + managed) and `bgp-srv6-change` configs and live dump assertions.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Config flows through YANG -> `CandidateVerifier` -> `ConfigSection` delivery (`ConfigReads`) -> `fib-vpp` atomic locator state; routes flow BGP -> RIB -> `sysrib` -> `fib-vpp` -> GoVPP `sr` API. |
| No unintended coupling (components stay isolated) | Yes | Always-on `internal/component/config/segmentrouting` imports zero `ze_vpp` or plugin packages; `fib-vpp` (under `ze_vpp`) imports `segmentrouting` one-way and reads `segment-routing/srv6` via `ConfigReads`. |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `config.RegisterCandidateVerifier`, YANG `leafref`, `ConfigReads`/`joinConfigReads`, `fib-vpp`'s atomic reload pattern, `meta/fib-vpp/srv6/` durable ownership, `fib-vpp-srv6` doctor check, and existing VPP stub/deployment harnesses; deletes random ULA allocation completely. |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Hot-path BGP `WireUpdate` and `sysrib` event pipelines are untouched; locator config lookup on control-plane SRv6 route install is a single `atomic.Pointer.Load()` with zero per-packet allocation. |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | `ze-segment-routing-conf` registers via generated `configyang.RegisterCompiledModule`; validator registers via `config.RegisterCandidateVerifier`; doctor code registers via `diagnostic.Register`; `fib-vpp` declares `ConfigReads` in its `registry.Registration`. |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/component/config/claims/allowlist.json` (derives from `registry.ConfigSectionRootsMap`, zero allowlist entry needed), `internal/component/config/validators_register.go` (not edited; uses `CandidateVerifier` + YANG `leafref`), and `internal/le/plugin/imports/pluginimports.go` (`serviceBlockRegistrars` derives verifier packages from AST calls to `RegisterCandidateVerifier`, never naming `segmentrouting`). |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No existing shipped YANG module defines top-level `container segment-routing` | Grepped `container segment-routing` across `internal/`; only nested `ospf` container (`ze-ospf-conf.yang`, `grouping ospf-segment-routing`) and `show ospf segment-routing` (`ze-ospf-cmd.yang`) exist | Top-level name collision at `./le yang glue update` / `DefaultLoader` | `./le yang glue update` and `./le test unit pkg path ./internal/component/plugin/all/` | confirmed |
| A-2 | `claims.Audit` counts `fib-vpp`'s `ConfigReads: []string{"segment-routing/srv6"}` as covering `segment-routing/srv6` and descends through parent `segment-routing` without an allowlist entry | Read `internal/component/config/claims/claims.go` (`FromConfigRoots`, `walkUnclaimed`, `hasClaimBelow`) and `internal/component/plugin/all/config_claims_test.go` (`liveInventory`) | `TestConfigSchemaRootsClaimed` fails with `unclaimed-subtree: segment-routing` | `TestConfigSchemaRootsClaimed` and `TestClaimAllowlistReasons` in `internal/component/plugin/all` | confirmed |
| A-3 | Adding `"RegisterCandidateVerifier"` to `serviceBlockRegistrars` in `internal/le/plugin/imports/pluginimports.go` produces a cycle-free generated `plugin/all` composition root across all feature-tag combinations (`all_features` and `core_only`) | Read `internal/le/plugin/imports/pluginimports.go` (`compositionRootImporters`, `serviceBlockRegistrars`) and verified all existing callers (`addressgroup`, `bgp/config`, `vpp`, plus new `config/segmentrouting`) | Import cycle or feature-gate violation in `./le arch tier check` / `./le repo compiles` | `./le repo update`, `./le arch tier check`, `./le repo compiles`, `./le test unit pkg path ./internal/le/plugin/imports/` | confirmed |
| A-4 | `ze-fib-vpp-conf.yang` (under `ze_vpp`) can import always-on `ze-segment-routing-conf.yang` and declare a `leafref` to `/sr:segment-routing/sr:srv6/sr:locator/sr:name` without violating `ze_vpp` compile-out | `ai/doors/system.md` permits gated packages to depend on always-on packages (one-way) and `yang-config-design.md` documents cross-module absolute leafref paths | YANG linker rejects leafref or `core_only` build fails | `./le yang glue update`, `./le test unit pkg path ./internal/component/config/yang/`, `./le repo compiles` | confirmed |
| A-5 | VPP v26.06 accepts deterministic local BSIDs allocated from a global unicast documentation prefix (e.g. `2001:db8:96::1`) in `sr_policy_add` and `sr_steering_add_del` identically to random `fd00::/8` ULA BSIDs | Read `internal/plugins/fib/vpp/srv6.go` and `docs/architecture/fib/fib-depth-4-srv6.md`; VPP treats any IPv6 address as a valid BSID | Real-VPP deployment tests fail on `sr_policy_add` | `TestVPPSRv6ServiceRoute` (53.83s, PASS) and `ZE_VPP_IFACE_SCENARIO=bgp-srv6-change ./le test deployment vpp-iface` (2m0s, PASS, 0 packet loss) on live VPP v26.06 container | confirmed |
| A-6 | Tightening `TestRouteWithoutServiceSIDKeepsMPLSEncapsulation` (or adding a dedicated negative Section 5 test alongside it) in `internal/plugins/fib/kernel/rfc9252_nexthop_srv6_linux_test.go` passes `ze-test-judge` and satisfies `/ze-rfc-audit` | Read `internal/plugins/fib/kernel/rfc9252_nexthop_srv6_linux_test.go` and `standards/rfc/requirements/rfc9252.md` | `ze-test-judge` refuses edit or `/ze-rfc-audit` keeps `RFC9252-5-3` at `weak` | Added `validateSRv6SID` (`internal/plugins/fib/kernel/nexthop_linux.go`) + `TestSRv6KernelRejectsInvalidServiceSID` alongside retained `TestRouteWithoutServiceSIDKeepsMPLSEncapsulation`, recorded 5/5 native discrimination records (`standards/rfc/discrimination/rfc9252/RFC9252-5-3.json`), and promoted `RFC9252-5-3` to `enforced` via independent `/ze-rfc-audit` (`7c3d180e`, `standards/rfc/audit/rfc9252/RFC9252-5-3.json`) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Mid-migration restart after changing `segment-routing srv6 locator` leaves one policy on the old locator and a second policy for the same SID on the new locator, causing `restore()` to fail with `"multiple owned SRv6 policies for SID"` and blocking all VPP routes | Unit test restarting `govppSRv6Backend` with two live policies for the same SID (one on former locator, one on active locator) | In `restore()`, index into `b.bySID` ONLY confirmed policies where `policy.Table == b.tableID` AND `activeLocator.Contains(policy.BSID)`; retain former-locator policies in `b.policies` for ownership/refcount/cleanup and report them under `doctor-fib-vpp-srv6-former-locator`. |
| R-2 | Removing or unsetting the locator while SRv6 routes are already installed breaks withdrawals or SRv6-to-IP replacements | Unit test removing locator config then withdrawing or replacing an active SRv6 route | `delSRv6Steer` and `replaceSRv6WithIP` never invoke locator resolution or BSID allocation; only `acquirePolicy` (new policy creation) requires an active locator. |
| R-3 | Exhausting a small locator prefix (e.g., `/126`, 3 usable addresses) leaves a stray planned policy record in `statestore` or calls `SrPolicyAdd` with a zero/colliding BSID | Boundary test installing 4 distinct SIDs against a `/126` locator | `allocateBSID` completes exhaustion detection and returns `*srv6LocatorError` BEFORE `savePolicy` or `SrPolicyAdd`; verify zero VPP requests and zero extra durable keys on the 4th install. |
| R-4 | A live reload changes `segment-routing/srv6` without changing `fib/vpp` (or vice versa), causing `parseFibVPPSections` to clobber the other subtree's parsed value | Reload unit test updating only `segment-routing/srv6` while `fib/vpp` has non-default `table-id` and `srv6 locator` | `server/reload.go` delivers all `ConfigRoots` + `ConfigReads` whole on any root change, and `parseFibVPPSections` parses both `fib/vpp` and `segment-routing/srv6` together into a single `fibVPPConfig` snapshot; verify both partial-section and full-section cases in unit tests. |
| R-5 | A foreign VPP policy already occupies `locatorBase + 1` in VPP when `fib-vpp` starts allocating | Unit test pre-seeding `srModelChannel.policies` with `locatorBase + 1` | `allocateBSID` checks `livePolicies := b.dumpPolicies()` (in addition to `b.policies` and `sid`) and skips occupied addresses to allocate `locatorBase + 2`. |
| R-6 | Existing VPP functional or deployment tests that configure `fib { vpp {} }` with SRv6 routes break once locator config becomes mandatory (fail closed) | `TestVPPSRv6ServiceRoute`, `bgp-srv6-change`, or `internal/plugins/fib/vpp/*_test.go` fail with `*srv6LocatorError` | Update all existing VPP SRv6 unit test fixtures and real-VPP deployment configs (`vppSRv6Config`, `vppSRv6ManagedConfig`, `vppifacebgpsrv6.go`) in the same work, and keep explicit unset-locator refusal tests. |
| R-7 | `go.fd.io/govpp/binapi/sr` message marshaling in `cmd_vpp_stub_srv6.go` diverges from real VPP binapi framing (e.g. `control_ping_reply` dump termination or fixed-size `Srv6SidList` array) | `test/vpp/vpp-srv6-service-policy.ci` or `cmd_vpp_stub_srv6_test.go` fails to decode replies in GoVPP client | Use generated `sr.SrPolicyAdd`, `sr.SrPolicyDel`, `sr.SrPoliciesDetails`, `sr.SrSteeringAddDel`, `sr.SrSteeringPolDetails`, and `ip.IPTableDetails` `.Unmarshal`/`.Marshal` methods directly (mirroring `cmd_vpp_stub_acl.go`) and test via real GoVPP channel framing. |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | VPP SRv6 service routes fail to install (refused with `*srv6LocatorError`), or invalid `segment-routing` configs pass/fail validation incorrectly, or `plugin/all` fails `TestConfigSchemaRootsClaimed` / `core_only` build. Kernel dataplane forwarding and non-SRv6 VPP IP/MPLS routes are unaffected. |
| How is it reverted? | Single clean commit revert (pre-release, no persisted `meta/fib-vpp/srv6/` schema change; persisted BSIDs remain valid IPv6 addresses). |
| Who else touches this path? | Future `spec-srv6-static-segments` will extend `segment-routing { srv6 { ... } }` with encapsulation source-address and static segment lists; `internal/le/plugin/imports/pluginimports.go` is shared by all plugin/component composition root updates. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate` with `segment-routing { srv6 { locator ... } }` and `fib { vpp { srv6 { locator ... } } }` | → | `segmentrouting.verifyLocators` (`config.RegisterCandidateVerifier`) + YANG `leafref` + `fibvpp.verifyFibVPPConfig` | `test/parse/segment-routing-srv6-locator.ci` |
| BGP UPDATE with RFC 9252 L3 Service TLV on VPP daemon with configured locator | → | `sysrib` -> `fib-vpp` (`processSRv6Change` -> `acquirePolicy` -> `allocateBSID` -> `SrPolicyAdd` -> `SrSteeringAddDel`) | `test/vpp/vpp-srv6-service-policy.ci` |
| BGP UPDATE with RFC 9252 L3 Service TLV on VPP daemon WITHOUT configured locator | → | `fib-vpp` (`resolveActiveLocator` -> `*srv6LocatorError`) -> `fib-vpp-srv6` (`srv6DoctorFindings` -> `doctor-fib-vpp-srv6-refused` with `set segment-routing srv6 locator` fix) | `test/vpp/vpp-srv6-service-policy.ci` |
| Live BGP UPDATE -> real VPP v26.06 packet forwarding (external VPP, managed VPP restart, and FRR egress decapsulation) | → | `fib-vpp` locator BSID policy + VPP H.Encaps forwarding to received Service SID | `TestVPPSRv6ServiceRoute` and `bgp-srv6-change` (`internal/le/test/deployment`) |
| `internal/component/plugin/all` schema claims & verifier registration across all feature tags | → | `claims.Audit` (`ConfigReads: ["segment-routing/srv6"]`) + `config.RunCandidateVerifiers` | `TestConfigSchemaRootsClaimed` (`internal/component/plugin/all`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | First IPv4 or IPv6 service route to a received valid Service SID on `fib-vpp` with a configured active SRv6 locator | An encapsulating VPP SR policy (`IsEncap: true`, `FibTable: b.tableID`, `Sids: [received SID]`, `NumSids: 1`, `Weight: 1`) is installed via `SrPolicyAdd` before `SrSteeringAddDel`; steering references the policy's distinct local BSID (`bsid != sid`) with matching IPv4/IPv6 traffic type and VPP table. | Existing non-SRv6 IP, ECMP, blackhole, and MPLS routes in `fib-vpp` and all `fib-kernel` routes remain unchanged because they carry no Service SID or run on another dataplane. |
| AC-2 | BSID allocation across 0 locators, 1 locator, >1 locators with/without `fib vpp srv6 locator`, live VPP collisions, and prefix exhaustion (`/126`) | Every newly allocated BSID lies strictly inside the active configured locator prefix (`locatorPrefix.Contains(bsid)`), is assigned deterministically starting at host offset `1` (skipping host `0`, `sid`, owned policies, and live VPP policies), and never falls back to random `fd00::/8` or the remote Service SID. Zero locators, >1 locators without an explicit selector, or an exhausted prefix fail closed with `*srv6LocatorError` naming the cause and exact `set ...` fix BEFORE any durable state write or VPP RPC, and surface in `ze show doctor` under `doctor-fib-vpp-srv6-refused`. Invalid locator configs (non-canonical host bits, `/0`..`/15`, `/127`..`/128`, `::/96`, `fe80::/10`, `ff00::/8`, IPv4-mapped, overlapping prefixes, dangling leafref) are refused at validate and commit. | Confirmed live policies created under a former locator before a live locator reload or restart remain owned in `b.policies` (excluded from `b.bySID`) and keep forwarding until each prefix is re-announced (make-before-break migration) or withdrawn, while `doctor-fib-vpp-srv6-former-locator` warns about them; withdrawals and SRv6-to-IP replacements always succeed even with no locator configured so operators can clean up without a locator. |
| AC-3 | Two prefixes (same or different VPP tables) sharing one received Service SID, then withdrawal of one prefix | Both prefixes share a single encapsulating SR policy; withdrawing the first removes only its steering entry and retains the shared policy so the remaining prefix continues forwarding uninterrupted. | The remaining steered prefix and its shared policy survive because `policy.refs > 0`. |
| AC-4 | Last withdrawal, Service SID replacement, or table-specific removal across main (`254` -> `table-id`) and instance (`1000..1999`) tables | Replacing a prefix installs the new policy and overwrites steering make-before-break before releasing an unused old policy; withdrawing the final reference removes steering then deletes the policy and its `meta/fib-vpp/srv6/` records cleanly; removing a prefix in one VPP table leaves identical prefixes in other tables intact. | Routes and policies belonging to other prefixes or other VPP tables survive because ownership is keyed by `(prefix, vppTable)` and policy deletion requires `refs == 0`. |
| AC-5 | VPP API refusal/timeout (`sr_policy_add`, `sr_steering_add_del`, `sr_policy_del`), durable store unavailable/corrupt/write failure, or conflicting/unconfirmed live VPP state on restore | Failed creation/replacement/cleanup reports an explicit error, records no false installed state, retains prior forwarding and cleanup ownership, refuses ambiguous unconfirmed live policies naming their BSID, and surfaces refusals in `fib-vpp-srv6`. | Previously confirmed working forwarding entries and unrelated foreign VPP policies/steering entries survive untouched because Ze never adopts, overwrites, or deletes foreign or ambiguous state. |
| AC-6 | Real BGP-to-FIB service route and live customer packet destined to its prefix on real VPP v26.06 (`TestVPPSRv6ServiceRoute` external + managed restart phases and `bgp-srv6-change` against FRR) with configured `segment-routing { srv6 { locator ... } }` | Live VPP `sr_policies_dump` and `sr_steering_pol_dump` show every installed policy BSID inside the configured locator prefix (`locatorPrefix.Contains(bsid)`, `bsid != sid`), and real packets cross VPP with outer IPv6 destination equal to the received Service SID and reach the egress peer / decapsulator without drop. | Underlay prerequisites provisioned by the lab harness (interface addresses, encapsulation source, static underlay route, VPP tables) remain test-environment prerequisites documented in `docs/architecture/testing/interop.md`; no mock dataplane substitutes for this AC. |
| AC-7 | `RFC9252-5-3` conformance across both implemented FIB backends (`fib-kernel` and `fib-vpp`) | Tagged positive and negative proofs cover both `fib-kernel` (positive SEG6 encap + tightened negative Section 5 refusal) and `fib-vpp` (unit + functional `.ci` positive encapsulating policy + negative invalid/unset refusal); every new or modified tagged carrier has a native discrimination record from `./le rfc record`, existing kernel positive evidence is retained, and an independent `/ze-rfc-audit` rejudgment promotes `RFC9252-5-3` from `weak` to `enforced`. | None: `RFC9252-5-3` MUST leave `weak` and hold zero untagged or unrecorded implemented FIB backends. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures `segment-routing { srv6 { locator local { prefix 2001:db8:96::/64; } } }` and optionally selects it under `fib { vpp { srv6 { locator local; } } }` | Config file / CLI `set` -> YANG (`ze-segment-routing-conf`, `ze-fib-vpp-conf`) -> `segment-routing-srv6-locators` candidate verifier + `leafref` -> `verifyFibVPPConfig` | `test/parse/segment-routing-srv6-locator.ci` |
| 2 | Receives a BGP IPv4/IPv6 UPDATE with an RFC 9252 L3 Service TLV on a VPP router with a configured locator | BGP -> RIB -> `sysrib` -> `fib-vpp` (`acquirePolicy` -> `allocateBSID` -> `SrPolicyAdd` -> `SrSteeringAddDel`) -> VPP stub / real VPP v26.06 | `test/vpp/vpp-srv6-service-policy.ci`, `TestVPPSRv6ServiceRoute`, `bgp-srv6-change` |
| 3 | Runs a VPP router without configuring any SRv6 locator and receives an SRv6 service route | BGP -> RIB -> `sysrib` -> `fib-vpp` (`resolveActiveLocator` -> `*srv6LocatorError`) -> `ze show doctor` (`doctor-fib-vpp-srv6-refused` with `set segment-routing srv6 locator` fix) | `test/vpp/vpp-srv6-service-policy.ci`, `TestSRv6DoctorReportsLocatorRefusal` |
| 4 | Changes the active SRv6 locator live (or across restart) while SRv6 service routes are active, then refreshes or withdraws routes | Config commit -> `fib-vpp` atomic `srv6LocatorConfig` reload -> `doctor-fib-vpp-srv6-former-locator` warning -> next announcement migrates make-before-break onto new locator and deletes old policy on `refs == 0` | `TestSRv6LocatorLiveReloadAndMigration`, `TestSRv6RestoreMidMigrationTwoPoliciesForSameSID` |
| 5 | Configures `segment-routing { srv6 { locator ... } }` on a Linux kernel router (without `fib { vpp }` or `interface { backend vpp }`) | Config load -> `ConfigReads` does NOT auto-load `fib-vpp` -> `fib-kernel` runs normally | `TestSegmentRoutingConfigDoesNotAutoLoadFibVPP` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestParseLocatorsValidAndCanonical` (`internal/component/config/segmentrouting`) | Valid single/multi locators, canonical CIDR acceptance, sorted lookup | |
| `TestParseLocatorsRejectsInvalidAndOverlapping` (`internal/component/config/segmentrouting`) | Non-canonical host bits, IPv4/IPv4-mapped, reserved ranges (`::/96`, `fe80::/10`, `ff00::/8`), `/0`..`/15` and `/127`..`/128`, overlapping prefixes | |
| `TestCandidateVerifierRunsThroughConfigVerify` (`internal/component/config/segmentrouting`) | Wiring of `config.RegisterCandidateVerifier` through `config.VerifyPluginConfigContent` | |
| `TestPluginImportsDiscoversCandidateVerifier` (`internal/le/plugin/imports`) | `serviceBlockRegistrars` discovers `config.RegisterCandidateVerifier` callers automatically | |
| `TestConfigSchemaRootsClaimed` (`internal/component/plugin/all`) | `segment-routing/srv6` cleanly claimed by `fib-vpp` `ConfigReads` with zero allowlist entry | |
| `TestSegmentRoutingConfigDoesNotAutoLoadFibVPP` (`internal/component/plugin/all`) | Configuring `segment-routing srv6 locator` on a kernel router never auto-loads `fib-vpp` | |
| `TestRFC9252VPPServiceRouteEncapsulatesTowardTheSID` (`internal/plugins/fib/vpp`, `RFC9252-5-3 positive`) | First service route creates encapsulating SR policy before steering with deterministic BSID inside configured locator (`locatorBase+1`), `bsid != sid`, `Sids == [sid]` | |
| `TestRFC9252VPPServiceRouteRefusesUnsetOrInvalidEncap` (`internal/plugins/fib/vpp`, `RFC9252-5-3 negative`) | Missing locator, ambiguous multi-locator, invalid SID, or exhausted locator fails closed with zero VPP mutations and zero stray durable keys | |
| `TestSRv6AllocatorDeterministicSkipsReservedOwnedLiveAndSID` (`internal/plugins/fib/vpp`) | Sequential allocation starting at offset `1` (never `0`), skipping `sid`, owned policies, and live VPP policies | |
| `TestSRv6AllocatorExhaustionFailsBeforeMutation` (`internal/plugins/fib/vpp`) | `/126` locator allocates offsets `1`, `2`, `3`; 4th distinct SID returns `*srv6LocatorError` before `savePolicy` or `SrPolicyAdd` | |
| `TestSRv6LocatorResolutionSingleMultiExplicit` (`internal/plugins/fib/vpp`) | 0 locators refuses; 1 locator auto-selected; >1 without selector refuses naming sorted locators; explicit selector picks named locator | |
| `TestSRv6WithdrawAndIPReplaceSucceedWithoutLocator` (`internal/plugins/fib/vpp`) | Removing locator config still allows `delSRv6Steer` and `replaceSRv6WithIP` to succeed cleanly | |
| `TestSRv6LocatorLiveReloadAndMigration` (`internal/plugins/fib/vpp`) | Lock-free atomic locator reload does not block on `fibMu`; new route uses new locator; re-announcing old route migrates make-before-break and deletes old policy on `refs == 0`; `doctor-fib-vpp-srv6-former-locator` appears and clears | |
| `TestSRv6RestoreMidMigrationTwoPoliciesForSameSID` (`internal/plugins/fib/vpp`) | Restart while one route is on former locator and another for the same SID is on current locator succeeds without `"multiple owned SRv6 policies for SID"` | |
| `TestSRv6DoctorReportsLocatorRefusal` (`internal/plugins/fib/vpp`) | `fib-vpp-srv6` reports `*srv6LocatorError` under `doctor-fib-vpp-srv6-refused` with exact `set segment-routing srv6 locator` / `set fib vpp srv6 locator` fix | |
| `TestSRv6KernelRejectsInvalidServiceSID` (`internal/plugins/fib/kernel`, `RFC9252-5-3 negative`, subject to `ze-test-judge`) | Tightened kernel negative Section 5 proof verifying invalid/non-IPv6/IPv4-mapped SID does not install a bogus SEG6 encap alongside MPLS preservation | |
| `TestVPPStubSRv6PolicySteeringAndDump` (`internal/test/cli`) | Unit proof of `cmd_vpp_stub_srv6.go` (`sr_policy_add`, duplicate `-12`, `sr_steering_add_del` missing policy `-2`, `sr_policies_dump`, `sr_steering_pol_dump`, `sr_policy_del` ref check, `ip_table_dump`, JSONL log) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `segment-routing srv6 locator <name> prefix` length | `/16`..`/126` | `/16` and `/126` (3 usable non-zero BSIDs: offsets `1`, `2`, `3`) | `/15` (and `/0`) | `/127` (only 1 non-zero host `::1`, insufficient for make-before-break replacement) and `/128` (0 non-zero hosts) |
| Locator host offset (for `/126`) | `1`..`3` | `3` (third distinct SID succeeds) | `0` (reserved locator prefix network address `prefix.Addr()`) | `4` (4th distinct SID fails closed with `*srv6LocatorError` exhaustion) |
| Configured locator count when `fib vpp srv6 locator` is unset | `1` | `1` (auto-selected) | `0` (refused: no locator configured) | `2` (refused: ambiguous, names both locators) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `segment-routing-srv6-locator` | `test/parse/segment-routing-srv6-locator.ci` | Valid single/multi locators and `fib vpp srv6 locator` leafref pass `ze config validate`; invalid prefix lengths (`/15`, `/127`, `/128`), host bits set, reserved prefixes (`::/96`, `fe80::/10`, `ff00::/8`), overlapping locators, and dangling leafref are refused with exact diagnostics | |
| `vpp-srv6-service-policy` | `test/vpp/vpp-srv6-service-policy.ci` | `option=needs-linux`; compiled fixture (`internal/test/fixture`, `vpp/vpp-srv6-service-policy`) drives BGP UPDATE with RFC 9252 L3 Service TLV -> `fib-vpp` -> VPP stub, verifying `sr_policy_add` precedes `sr_steering_add_del` with `is_encap=true`, `sid == received SID`, `locatorPrefix.Contains(bsid)`, `bsid != sid`, plus unset-locator fail-closed check via `ze show doctor` (`doctor-fib-vpp-srv6-refused`) | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `TestVPPSRv6ServiceRoute` (external VPP + managed VPP restart with tenant tables) | `internal/le/test/deployment` | Real VPP v26.06 (`ze-vpp-deployment`) + compiled BGP wire peer | Live BGP UPDATE -> `fib-vpp` -> real VPP SR policy (`locatorPrefix.Contains(bsid)`, `bsid != sid`) + steering + captured encapsulated Ethernet frames with outer IPv6 dst == Service SID across Ze restart, managed VPP restart, sharing, replacement, and withdrawal | |
| `bgp-srv6-change` (`./le test deployment vpp-iface scenario bgp-srv6-change`) | `internal/le/test/deployment` (`vppifacebgpsrv6.go`) | Real VPP v26.06 + real FRR egress decapsulator | Live IP <-> SRv6 transitions under 2 ms ping traffic with zero packet loss, VPP policy BSID inside configured `segment-routing srv6 locator`, outer IPv6 encapsulation toward FRR Service SID, and FRR decapsulation + reply | |

## Subsystems changed
- `internal/component/config/segmentrouting` - new always-on top-level `segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }` YANG module, pure Go locator parser, and `config.RegisterCandidateVerifier` validating canonical CIDR, `/16`..`/126` bounds, reserved ranges, and pairwise non-overlap.
- `internal/le/plugin/imports` - extend `serviceBlockRegistrars` to include `config.RegisterCandidateVerifier` so `./le repo update` blank-imports candidate-verifier packages into the generated composition root automatically.
- `internal/plugins/fib/vpp` - optional `fib { vpp { srv6 { locator <leafref>; } } }` YANG leaf, `ConfigReads: []string{"segment-routing/srv6"}`, deterministic sequential locator BSID allocator replacing random `fd00::/8` ULA allocation, lock-free atomic locator reload, migration-safe restore for former-locator policies, `fib-vpp-srv6` doctor check updates (`doctor-fib-vpp-srv6-former-locator` + locator fixes), and `RFC9252-5-3` unit proof tags.
- `internal/plugins/fib/kernel` - tighten the existing `RFC9252-5-3` negative unit test under `ze-test-judge` approval to verify a Section 5 encapsulation refusal invariant.
- `internal/test/cli` - add stateful SRv6 and `ip_table_dump` handlers (`cmd_vpp_stub_srv6.go`) and unit tests to `le test vpp stub`.
- `internal/le/test/deployment` - configure `segment-routing { srv6 { locator ... } }` and assert `locatorPrefix.Contains(bsid)` on live VPP dumps in `TestVPPSRv6ServiceRoute` (external + managed) and `bgp-srv6-change`.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/config/segmentrouting/yang/ze-segment-routing-conf.yang` (new top-level `segment-routing/srv6/locator`), `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang` (new `fib/vpp/srv6/locator`). Both follow `ai/rules/config.md` (YANG config, distinct `ze:help` + `description`, kebab-case). |
| YANG validation constraints | Yes | `zt:node-name` on `locator/name`, `zt:prefix-ipv6` with `mandatory true` on `locator/prefix`, `leafref` with `require-instance true` on `fib/vpp/srv6/locator`. |
| YANG custom validators | Yes | Whole-tree `config.RegisterCandidateVerifier` (`segment-routing-srv6-locators`) in `internal/component/config/segmentrouting/register.go` for canonical CIDR, `/16`..`/126`, reserved ranges, and pairwise overlap (native YANG `pattern` cannot express CIDR overlap or masked-bit checks). |
| CLI commands/flags | N-A | No new CLI verb or subcommand; operators configure locators with existing `set`/`delete`/`show configuration` and inspect refusals via existing `show doctor` and `show fib vpp`. |
| CLI grammar (keyword before value) | N-A | No new CLI verb; config syntax follows YANG container/list/leaf grammar (`segment-routing srv6 locator <name> prefix <ipv6-prefix>` and `fib vpp srv6 locator <name>`). |
| Editor autocomplete | Yes | Automatic from YANG schema (`segment-routing`, `srv6`, `locator`, `prefix`) and `leafref` completion on `fib vpp srv6 locator`. |
| Functional test for new RPC/API | Yes | `test/parse/segment-routing-srv6-locator.ci` (schema/validation) and `test/vpp/vpp-srv6-service-policy.ci` (end-to-end BGP -> `fib-vpp` -> VPP stub + doctor refusal). |
| Pipe completeness | N-A | No new `show` command added; existing `show fib vpp` and `show doctor` already route through pipe operators. |
| Env var registration | N-A | No new `environment/` leaf or `ze.*` env var; locator configuration belongs in YANG config so it participates in commit/rollback/diff/backup (`ai/patterns/config-option.md`). |
| Doctor check for runtime dependencies | Yes | Extends existing runtime check `fib-vpp-srv6` (`internal/plugins/fib/vpp/doctor_srv6.go`, `register_doctor.go`) with locator refusal fixes and `doctor-fib-vpp-srv6-former-locator`. |
| Doctor code per problem class | Yes | (1) Unset/ambiguous/exhausted locator refusal -> `fib-vpp-srv6` runtime check, `doctor-fib-vpp-srv6-refused` (Error) with exact `set segment-routing srv6 locator ...` / `set fib vpp srv6 locator ...` fix; (2) Confirmed live policy outside current active locator after reload/restart -> `fib-vpp-srv6` runtime check, `doctor-fib-vpp-srv6-former-locator` (Warning) registered in `register_doctor.go`. |
| Prometheus counters/metrics | N-A | Existing `ze_fibvpp_route_installs_total`, `ze_fibvpp_route_removals_total`, and `ze_fibvpp_reply_timeouts_total` already track VPP FIB activity; no new counter is needed. |
| BGP family surface (new SAFI / capability / attribute) | N-A | Reuses existing BGP Prefix-SID attribute (code 40) L3 Service TLV (type 5) extraction; no new SAFI, capability, or attribute. |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/route-installation.md` (verify VPP SRv6 locator description and `Real-path tests` list in Phase 4). |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md` (document top-level `segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }` and `fib { vpp { srv6 { locator <name>; } } }` in Phase 1/2). `docs/architecture/config/syntax.md` unaffected (no grammar change). |
| 3 | CLI command added/changed? | No | No CLI command added or changed; `docs/guide/command-reference.md` unaffected. |
| 4 | API/RPC added/changed? | No | No new RPC or wire method; `docs/architecture/api/commands.md` unaffected. |
| 5 | Plugin added/changed? | Yes | `docs/guide/vpp.md` (update `fib-vpp` `ConfigReads`, `fib.vpp.srv6.locator`, deterministic locator BSID allocation, and `doctor-fib-vpp-srv6-former-locator` in Phase 2). `docs/guide/plugins.md` unaffected (no new plugin). |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md` and `docs/features/srv6.md` (replace stale "picks at random from `fd00::/8`" prose with configured locator BSID allocation and fail-closed behavior in Phase 2). |
| 7 | Wire format changed? | No | BGP wire format unchanged; `docs/architecture/wire/*.md` unaffected. |
| 8 | Plugin SDK/protocol changed? | No | Reuses existing `ConfigReads` and `StateKeys`; `ai/rules/plugins.md` and `docs/architecture/api/process-protocol.md` unaffected. |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc9252.md`, `standards/rfc/discrimination/rfc9252/RFC9252-5-3.json`, and `docs/features/rfc-status.md` (regenerated after `./le rfc record` and `/ze-rfc-audit` in Phase 4). |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` (note VPP stub SRv6 handlers and `vpp-srv6-service-policy.ci` in Phase 3) and `docs/architecture/testing/interop.md` (update real-VPP SRv6 proof section with configured locator and `locatorPrefix.Contains(bsid)` assertion in Phase 4). |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Checked `docs/comparison.md`, `website/compare/bgp.md`, and `website/compare/nos.md`: none make a claim about VPP SRv6 BSID allocation; VPP remains post-release/unsupported in the first release. |
| 12 | Internal architecture changed? | Yes | `docs/architecture/fib/fib-depth-4-srv6.md` (replace random ULA BSID text with deterministic locator allocation, migration-safe restore, and `doctor-fib-vpp-srv6-former-locator` in Phase 2). |
| 13 | Route metadata keys added/changed? | No | `meta/fib-vpp/srv6/{kind}/{identity}` key pattern and JSON fields are unchanged; `docs/architecture/meta/README.md` unaffected. |
| 14 | Prometheus counters added/changed? | No | No new Prometheus metrics; `docs/plugin-development/metrics.md` unaffected. |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No new plugin, event type, send type, command, or capability; `docs/plugin-overview.md`, `docs/features/plugins.md`, `docs/guide/status.md` unaffected. |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived via `./le spec citation anchors spec plan/post-release/features/spec-vpp-srv6-service-policy.md`: `docs/architecture/fib/fib-depth-4-srv6.md`, `docs/features/srv6.md`, `docs/guide/vpp.md`, `docs/architecture/testing/interop.md`, `docs/functional-tests.md`, `features/route-installation.md` (updated in Phases 2–4); `docs/architecture/fib/fib-vpp-route-ownership.md`, `docs/guide/command-reference.md`, `docs/guide/environment-variables.md`, `docs/research/vpp-deployment-reference.md`, and `website/labs/vpp-dataplane/index.html` reviewed and confirmed unaffected where their anchored symbols (`showInstalled`, `vppReplyTimeout`, `addRoute`, stale sweep) do not change. |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/features/srv6.md` (`FIB Backends > VPP` still says "picks at random from `fd00::/8`"), `docs/guide/vpp.md` (`SRv6 service routes`), and `docs/guide/configuration.md` — all updated in Phase 2 with validated `segment-routing { srv6 { locator ... } }` and `fib { vpp { srv6 { locator ... } } }` examples. |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/route-installation.md` | Needs `test/vpp/vpp-srv6-service-policy.ci` reference and confirmation that VPP SRv6 uses configured locator BSIDs (still marked post-release) | Phase 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/features/srv6.md`, `docs/guide/vpp.md`, `docs/guide/configuration.md`, `docs/features/rfc-status.md` | `docs/features/srv6.md` currently claims random `fd00::/8` BSIDs; `docs/guide/vpp.md` and `docs/guide/configuration.md` omit `segment-routing { srv6 { locator ... } }`, `fib { vpp { srv6 { locator ... } } }`, fail-closed refusal, and `doctor-fib-vpp-srv6-former-locator`; `docs/features/rfc-status.md` updates after `RFC9252-5-3` rejudgment | Phase 2, Phase 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/labs/vpp-dataplane/index.html` | Review against updated VPP SRv6 proof description (keep post-release status; update if SRv6 lab wording is stale) | Phase 4 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: grep -rn -i "srv6\|vpp" docs/comparison.md website/compare/` | No comparison page states VPP SRv6 BSID allocation behavior; VPP remains post-release in `website/compare/nos.md` | N-A |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `none: ../wiki checkout is outside workspace sandbox; wiki sync follows docs/features/srv6.md, docs/guide/vpp.md, docs/guide/configuration.md` | Wiki pages adapted from `docs/features/srv6.md`, `docs/guide/vpp.md`, and `docs/guide/configuration.md` follow on next wiki sync | wiki sync |

## Design presentation

### What changes

An operator configuring VPP SRv6 service routes declares one or more local SRv6 locator prefixes under a new shared top-level `segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }` configuration block, and optionally picks which locator `fib-vpp` uses via `fib { vpp { srv6 { locator <name>; } } }` when several locators are defined. `fib-vpp` removes its interim random `fd00::/8` ULA binding SID generator completely and allocates local binding SIDs deterministically inside the active configured locator prefix starting at host offset `1` (skipping host `0`, the received Service SID, owned policies, and live VPP policies). If no locator is configured, if multiple locators exist without a selector, or if the locator prefix is exhausted, `fib-vpp` fails closed before writing durable state or calling VPP and reports the exact `set ...` remediation command in `ze show doctor` under `doctor-fib-vpp-srv6-refused`. Changing the locator live applies without restarting VPP or blocking commits, keeps existing policies owned until their routes refresh or withdraw, migrates routes make-before-break on re-announcement, and warns about remaining former-locator policies under `doctor-fib-vpp-srv6-former-locator`. The VPP test stub gains stateful SRv6 API handlers for functional `.ci` testing, the real-VPP deployment proofs (`TestVPPSRv6ServiceRoute` and `bgp-srv6-change`) configure a locator and verify `locatorPrefix.Contains(bsid)` on live VPP dumps, and `RFC9252-5-3` gains tagged positive/negative proofs across both kernel and VPP backends with native discrimination records and an independent rejudgment to `enforced`.

### Before and after

1. **Configuring a local SRv6 locator and receiving a BGP SRv6 service route on VPP**
   - **Before:** No `segment-routing` configuration block exists. Receiving a BGP route for `192.0.2.0/24` with Service SID `2001:db8:95::a` causes `fib-vpp` to generate an arbitrary random `fd00::/8` BSID (for example `fd8a:3b11:...:7c42`) with no operator control and no diagnostic when unconfigured.
   - **After:** The operator configures `segment-routing { srv6 { locator local { prefix 2001:db8:96::/64; } } }` and (when multiple locators exist) `fib { vpp { srv6 { locator local; } } }`. Receiving `192.0.2.0/24` with Service SID `2001:db8:95::a` deterministically allocates BSID `2001:db8:96::1`, installs `sr_policy_add` (`bsid=2001:db8:96::1`, `is_encap=true`, `segments=[2001:db8:95::a]`), and steers `192.0.2.0/24` to `2001:db8:96::1`.

2. **Receiving an SRv6 service route on VPP with no locator configured (or multiple locators without a selector)**
   - **Before:** `fib-vpp` silently invents a random `fd00::/8` BSID and programs VPP.
   - **After:** `fib-vpp` refuses the route before touching durable state or VPP. `ze show doctor` reports an `ERROR` under `doctor-fib-vpp-srv6-refused`:
     - Zero locators: names the refused prefix and table, explains that VPP SRv6 service policies require a configured local locator prefix, and gives the fix `set segment-routing srv6 locator <name> prefix <ipv6-prefix>`.
     - Multiple locators (`alpha`, `beta`) with no selector: names both locators and gives the fix `set fib vpp srv6 locator <name>`.

3. **Changing the SRv6 locator live while service routes are installed**
   - **Before:** Not applicable (BSIDs were random `fd00::/8`).
   - **After:** Committing a new locator prefix applies atomically without blocking on VPP. Existing policies from the former locator stay intact and forwarding (never rejected on restart), `ze show doctor` warns under `doctor-fib-vpp-srv6-former-locator` naming each remaining former-locator BSID, and the next route announcement for each prefix installs a new-locator policy and updates steering make-before-break before deleting the former policy once its last reference leaves.

4. **`RFC9252-5-3` conformance status**
   - **Before:** `standards/rfc/requirements/rfc9252.md` lists `RFC9252-5-3` as `audit: weak` with only kernel unit tests (negative test checks non-SID MPLS) and zero VPP tags.
   - **After:** Both `fib-kernel` and `fib-vpp` carry positive and negative `RFC9252-5-3` tagged proofs with fresh native discrimination records, real-VPP packet proofs verify `locatorPrefix.Contains(bsid)` and outer IPv6 destination == Service SID, and an independent `/ze-rfc-audit` promotes `RFC9252-5-3` to `enforced`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Put locator configuration inside `fib { vpp { locator ... } }` instead of top-level `segment-routing { srv6 { locator ... } }` | Contradicts Thomas's 2026-11-24 owner ruling and would force future SRv6 consumers (`spec-srv6-static-segments`, IGP locator origination, BGP egress SID allocation) to duplicate or relocate locator config. |
| Keep random `fd00::/8` ULA allocation as a fallback when no locator is configured | Violates Thomas's 2026-11-24 fail-closed ruling, `ai/rules/no-layering.md` (no fallback to old behavior), and `ai/rules/principles.md` (never invent silent defaults when operator config is absent). |
| Hash the Service SID into the locator prefix instead of deterministic sequential host allocation | Hash collisions force probe-and-retry loops anyway, obscure exhaustion bounds on small prefixes (`/126`), and are harder for operators to inspect in `vppctl show sr policies` than sequential `::1`, `::2`, `::3`. |
| Reject confirmed policies outside the current locator during `restore()` | Would brick forwarding and wedge `fib-vpp` on any restart occurring after a locator prefix change while routes are still migrating; retaining them in `b.policies` (outside `b.bySID`) preserves forwarding and enables clean make-before-break migration. |
| Put `segment-routing/srv6` in `internal/component/config/claims/allowlist.json` instead of `fib-vpp` `ConfigReads` | Violates `claims/allowlist.json` discipline (allowlist is only for non-plugin hub consumers) and would leave `fib-vpp` unable to receive live `segment-routing/srv6` reloads. |

### Documents departed from

| Document | Section | Current statement | After this work |
|----------|---------|-------------------|-----------------|
| `docs/architecture/fib/fib-depth-4-srv6.md` | `VPP backend` | "`acquirePolicy` allocates a random IPv6 ULA binding SID and sends `sr_policy_add` with encapsulation enabled." | Following Thomas's 2026-11-24 owner ruling ("Define a shared top-level `segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }` configuration surface, and fail closed with a clear diagnostic when unset"), `acquirePolicy` allocates BSIDs deterministically inside the active configured `segment-routing srv6 locator` prefix (starting at `prefix.Addr().Next()`, skipping `sid`, owned policies, and live VPP policies) and fails closed with `*srv6LocatorError` when unset, ambiguous, or exhausted. Phase 2 updates `docs/architecture/fib/fib-depth-4-srv6.md` in the same diff as `srv6.go` (and Phase 4 re-verifies all SRv6 docs and proofs). |

### Choices for Thomas

none (all design choices are settled by Thomas's 2026-11-24 owner ruling, RFC 9252 Section 5, make-before-break BSID cardinality in `addSRv6Steer`, and existing Ze architecture contracts)

## Implementation Steps

1. **Phase 1: Wiring & Shared Top-Level Locator Schema (`internal/component/config/segmentrouting`, `internal/le/plugin/imports`, regenerated `internal/component/plugin/all`)**
   - Create `internal/component/config/segmentrouting/yang/ze-segment-routing-conf.yang` (`segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }` with `zt:node-name`, mandatory `zt:prefix-ipv6`, distinct `ze:help` and `description`), `locator.go` (pure parser/validator using `configvalue.ListEntries`, canonical CIDR, `/16`..`/126`, reserved exclusions `::/96`, `fe80::/10`, `ff00::/8`, `!Is4In6()`, pairwise non-overlap, `opererr.New` fixes), and `register.go` (`config.RegisterCandidateVerifier`).
   - Add `"RegisterCandidateVerifier"` to `serviceBlockRegistrars` in `internal/le/plugin/imports/pluginimports.go`, add `ConfigReads: []string{"segment-routing/srv6"}` and optional `fib { vpp { srv6 { locator <leafref>; } } }` to `internal/plugins/fib/vpp`, and regenerate YANG glue and composition root (`./le yang glue update`, `./le repo update`).
   - Tests: `TestParseLocatorsValidAndCanonical`, `TestParseLocatorsRejectsInvalidAndOverlapping`, `TestCandidateVerifierRunsThroughConfigVerify`, `TestPluginImportsDiscoversCandidateVerifier`, `TestConfigSchemaRootsClaimed`, `TestSegmentRoutingConfigDoesNotAutoLoadFibVPP`, `test/parse/segment-routing-srv6-locator.ci`.
   - Verify: wiring tests fail before registration and pass after; `core_only` and full builds compile cleanly; `docs/guide/configuration.md` updated in the same phase.

2. **Phase 2: Deterministic Locator BSID Allocator, Live Reload, Migration & Doctor (`internal/plugins/fib/vpp`)**
   - Delete random `fd00::/8` ULA generation in `srv6.go` completely (`ai/rules/no-layering.md`).
   - Implement `srv6LocatorConfig`, atomic storage outside `fibMu`, `parseFibVPPSections` parsing of both `fib/vpp` and `segment-routing/srv6`, `resolveActiveLocator` (0 / 1 / >1 / explicit), and deterministic sequential `allocateBSID` (`prefix.Addr().Next()` while `prefix.Contains(candidate)`, skipping `sid`, `b.policies`, live `dumpPolicies()`, exact exhaustion `*srv6LocatorError` before durable write or VPP RPC).
   - Update `restore()`, `addSRv6Steer`, and `acquirePolicy` so confirmed policies outside the active locator stay in `b.policies` (excluded from `b.bySID`), trigger make-before-break migration on re-announcement, and never fail with `"multiple owned SRv6 policies for SID"` on mid-migration restart; keep `delSRv6Steer` and `replaceSRv6WithIP` independent of locator availability.
   - Update `doctor_srv6.go` and `register_doctor.go` for `*srv6LocatorError` fixes (`set ...`) and `codeSRv6FormerLocator` (`doctor-fib-vpp-srv6-former-locator`).
   - Update `docs/architecture/fib/fib-depth-4-srv6.md`, `docs/features/srv6.md`, and `docs/guide/vpp.md` in the same diff.
   - Tests: `TestRFC9252VPPServiceRouteEncapsulatesTowardTheSID`, `TestRFC9252VPPServiceRouteRefusesUnsetOrInvalidEncap`, `TestSRv6AllocatorDeterministicSkipsReservedOwnedLiveAndSID`, `TestSRv6AllocatorExhaustionFailsBeforeMutation`, `TestSRv6LocatorResolutionSingleMultiExplicit`, `TestSRv6WithdrawAndIPReplaceSucceedWithoutLocator`, `TestSRv6LocatorLiveReloadAndMigration`, `TestSRv6RestoreMidMigrationTwoPoliciesForSameSID`, `TestSRv6DoctorReportsLocatorRefusal`, plus all existing `internal/plugins/fib/vpp` tests updated with a test locator.

3. **Phase 3: VPP Stub SRv6 Handlers & Functional `.ci` Proof (`internal/test/cli`, compiled fixture under `internal/test/fixture`, `test/vpp/`)**
   - Add `internal/test/cli/cmd_vpp_stub_srv6.go` (and `cmd_vpp_stub_srv6_test.go`) implementing stateful `sr_policy_add`, `sr_policy_del`, `sr_policies_dump`, `sr_steering_add_del`, `sr_steering_pol_dump`, and `ip_table_dump` with JSONL logging; wire into `cmd_vpp_stub.go`.
   - Add compiled fixture `vpp/vpp-srv6-service-policy` (`internal/test/fixture/`) and draft-then-promote `test/vpp/vpp-srv6-service-policy.ci` (`option=needs-linux`, disk store via `daemonEnvironment(..., daemonStoreDisk)` + `ze init`), proving BGP UPDATE -> `fib-vpp` -> local locator BSID -> SR policy before steering, plus unset-locator fail-closed refusal and `ze show doctor` (`doctor-fib-vpp-srv6-refused`).
   - Update `docs/functional-tests.md` in the same diff.
   - Tests: `TestVPPStubSRv6PolicySteeringAndDump`, `./le test functional vpp` (`vpp-srv6-service-policy.ci`).

4. **Phase 4: Real-VPP AC-6 Proofs, `RFC9252-5-3` AC-7 Closure & Public Pages (`internal/le/test/deployment`, `internal/plugins/fib/kernel`, `standards/rfc/`)**
   - Update `vpp_srv6_integration_test.go` (`vppSRv6Config`), `vpp_srv6_managed_integration_test.go` (`vppSRv6ManagedConfig`), `vpp_srv6_probe_integration_linux_test.go`, `vpp_srv6_managed_probe_integration_linux_test.go`, `vpp_srv6_oracle_integration_linux_test.go`, and `vppifacebgpsrv6.go` (`bgp-srv6-change`) to configure `segment-routing { srv6 { locator local { prefix 2001:db8:96::/64; } } }` and assert `locatorPrefix.Contains(bsid)` on VPP's live `sr_policies_dump` and `sr_steering_pol_dump`.
   - Run `TestVPPSRv6ServiceRoute` and `bgp-srv6-change` against live VPP v26.06 container (main thread).
   - Request independent `ze-test-judge` approval before tightening `internal/plugins/fib/kernel/rfc9252_nexthop_srv6_linux_test.go`; tag `RFC9252-5-3` positive and negative carriers in `internal/plugins/fib/vpp/` (and `test/vpp/vpp-srv6-service-policy.ci`); have main thread record native discrimination records via `./le rfc record`, update `standards/rfc/short/rfc9252.md` and `docs/features/rfc-status.md`, and run independent `/ze-rfc-audit` rejudgment to `enforced`.
   - Update `docs/architecture/testing/interop.md`, `features/route-installation.md`, and review `website/labs/vpp-dataplane/index.html` in the same diff.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-7 has an implementation and passing proof at file and symbol |
| Feature completeness | Every user story 1..5 has a working end-to-end path with no broken links |
| Correctness | Zero fallback to random `fd00::/8` ULA BSIDs; host `0` never allocated; exhaustion fails BEFORE `savePolicy`/`SrPolicyAdd`; withdrawals and SRv6-to-IP replacements succeed without a locator; mid-migration restarts never fail with `"multiple owned SRv6 policies for SID"` |
| Naming | YANG leaves are kebab-case (`segment-routing`, `srv6`, `locator`, `prefix`), Go struct fields PascalCase, JSON keys kebab-case, doctor code `doctor-fib-vpp-srv6-former-locator` matches sibling `doctor-fib-vpp-srv6-former-table` |
| Data flow | Locator parsing/validation lives once in `internal/component/config/segmentrouting`; `fib-vpp` reads via `ConfigReads` into atomic state outside `fibMu`; reactor and `sysrib` stay unaware of VPP BSID allocation |
| Operator errors and doctor codes | Every refusal (`*srv6LocatorError`, invalid locator config) is an `opererr` error with exact `set ...` fix on the last line; every `Warn`/`Error` log line carries `codeSRv6Refused` or `codeSRv6FormerLocator`; `fib-vpp-srv6` runtime check carries `Fix` and is registered in `register_doctor.go` |
| Rule: `ai/rules/no-layering.md` | Random `crypto/rand` `fd00::/8` BSID generation is deleted completely, not kept behind a fallback flag |
| Rule: `ai/rules/config.md` | `configvalue.ListEntries` used for `locator` list coercion; every YANG node carries distinct `ze:help` (<=96 chars, <=25 words) and `description`; checked by `./le doc yang-contract help-shape` and `./le config coercion check` |
| Rule: `ai/rules/rfc-compliance.md` | Fresh native discrimination records via `./le rfc record` for every new/changed `RFC9252-5-3` tag; independent `ze-test-judge` before editing kernel RFC test; independent `/ze-rfc-audit` to `enforced` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Always-on `ze-segment-routing-conf.yang` + pure validator + `CandidateVerifier` | `./le yang glue update`, `./le doc yang-contract help-shape`, `./le test unit pkg path ./internal/component/config/segmentrouting/` |
| `plugin/all` composition root + zero-allowlist claims audit + no kernel auto-load | `./le repo update`, `./le arch tier check`, `./le test unit pkg path ./internal/component/plugin/all/ run 'Test(ConfigSchemaRootsClaimed|ClaimAllowlistReasons|SegmentRoutingConfigDoesNotAutoLoadFibVPP)'` |
| Deterministic locator allocator, live reload, migration-safe restore, and `fib-vpp-srv6` doctor check | `./le test unit pkg path ./internal/plugins/fib/vpp/`, `./le go lint run scope "./internal/plugins/fib/vpp/..."` |
| Stateful VPP stub SRv6 handlers + parse and VPP functional `.ci` tests | `./le test unit pkg path ./internal/test/cli/ run TestVPPStubSRv6`, `./le test functional parse` (`segment-routing-srv6-locator`), `./le test functional vpp` (`vpp-srv6-service-policy`) |
| Real-VPP AC-6 proof with configured locator and `locatorPrefix.Contains(bsid)` | `./le job run label vpp-srv6 command go test -tags integration -count=1 -timeout 30m ./internal/le/test/deployment -run '^TestVPPSRv6ServiceRoute$' -v` and `./le test deployment vpp-iface scenario bgp-srv6-change` |
| `RFC9252-5-3` kernel + VPP tags, native discrimination records, and `enforced` audit verdict | `./le rfc check`, independent `/ze-rfc-audit`, `grep RFC9252-5-3 standards/rfc/requirements/rfc9252.md` |
| Updated docs and public pages with valid source anchors | `./le doc check all`, `./le repo check` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Untrusted BGP Service SID input | Validate IPv6 unicast, non-IPv4-mapped, non-zone Service SID before allocation; ensure `allocateBSID` skips `addr == sid` so a peer advertising an address inside Ze's local locator prefix cannot trick Ze into using the remote SID as a BSID or crashing on collision. |
| Resource exhaustion & state-limit DoS | `reserveState` checks `rpc.StateListMax` (4096) and `allocateBSID` detects locator exhaustion BEFORE any durable write or VPP RPC; `allocateBSID` advances with `netip.Addr.Next()` while `prefix.Contains(candidate)` so it never overflows `uint64` on `/16`..`/63` prefixes and terminates in at most `len(b.policies) + len(live) + 2` iterations. |
| Config injection / invalid CIDR input | Reject non-canonical host bits, reserved ranges (`::/96`, `fe80::/10`, `ff00::/8`), `/0`..`/15`, `/127`..`/128`, IPv4-mapped addresses, and overlapping locators at candidate verification before config apply. |
| Fail-open / silent fallback | Verify zero code paths fall back to random `fd00::/8`, remote Service SID, or an arbitrary locator when 0 or >1 locators exist without a selector. |
| Unconfirmed / foreign VPP ownership | Verify planned-but-live policies and foreign steering entries still fail closed without adoption, overwrite, or deletion. |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- **Bounded scan for wide IPv6 locators (`/16`..`/63`):** Host offsets inside a `/16` span 112 bits, so advancing via `netip.Addr.Next()` starting at `prefix.Addr().Next()` while `prefix.Contains(candidate)` handles all prefix lengths `/16`..`/126` uniformly without `uint64` overflow and without allocation. Because `allocateBSID` returns the first address that is not `sid`, not in `b.policies`, and not in `livePolicies`, it examines at most `len(b.policies) + len(livePolicies) + 2` addresses before succeeding or hitting `!prefix.Contains(candidate)` (exact exhaustion on small prefixes like `/126`).
- **`pluginimports.go` discovery for `RegisterCandidateVerifier`:** `internal/component/config/segmentrouting` is not under `pluginDirs` and has no CLI commands, so extending `serviceBlockRegistrars` in `internal/le/plugin/imports/pluginimports.go` to include `RegisterCandidateVerifier` guarantees `segmentrouting`'s `init()` runs in every binary (including `core_only` without `ze_vpp`).

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Place `segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }` in always-on `internal/component/config/segmentrouting/` | Gate under `ze_vpp` or nest under `fib { vpp }` | Follows Thomas's 2026-11-24 owner ruling; keeps one shared top-level locator surface for VPP today and future kernel/static/IGP/BGP SRv6 consumers without moving config later. |
| Declare `ConfigReads: []string{"segment-routing/srv6"}` on `fib-vpp` (not `ConfigRoots`, not `claims/allowlist.json`) | Add to `ConfigRoots` or `claims/allowlist.json` | Delivers live reloads and `ze config validate` sections to `fib-vpp`, satisfies `TestConfigSchemaRootsClaimed` cleanly, and never auto-loads `fib-vpp` on kernel routers. |
| Sequential BSID allocation via `prefix.Addr().Next()` while `prefix.Contains(addr)` | Random ULA fallback, SID hashing, or `uint64` offset math | Deterministic, operator-readable (`::1`, `::2`, ...), reserves host `0` (`prefix.Addr()`), guarantees at least 2 simultaneous non-zero BSIDs for make-before-break SID replacement (`/16`..`/126`), handles wide prefixes uniformly without overflow, and detects exact exhaustion in O(live policies) steps before any mutation. |
| Exclude confirmed former-locator policies from `b.bySID` during `restore()` while keeping them in `b.policies` | Reject on restore or allow duplicate `b.bySID` entries | Prevents `"multiple owned SRv6 policies for SID"` on mid-migration restarts, preserves forwarding until routes refresh or withdraw, and enables clean make-before-break migration plus `doctor-fib-vpp-srv6-former-locator` reporting. |
| Extend `serviceBlockRegistrars` in `internal/le/plugin/imports/pluginimports.go` with `RegisterCandidateVerifier` | Hand-import `segmentrouting` from `cmd/ze` or `fib-vpp` | Derived from the AST with zero hardcoded lists (`ai/rules/principles.md`), ensuring candidate validation runs even in builds without `ze_vpp`. |

## Known Limitations
- Local SRv6 locator configuration here supplies VPP local BSID allocation only; local egress Service SID allocation/endpoint behaviors (`End.DT4`/`End.DT6`) and multi-segment static SRv6 steering plus global encapsulation source-address configuration remain out of scope (the latter is tracked in `plan/post-release/features/spec-srv6-static-segments.md`).
- VPP remains post-release and unsupported in the first release per Thomas's 2026-11-28 owner ruling.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 9252 Section 5 (`RFC9252-5-3`) | On `fib-kernel`, a received route carrying a valid SRv6 L3 Service SID installs IPv6 SEG6 encapsulation (`SEG6Encap{Mode: encap, Segments: [SID]}`) even when NLRI labels hold transposed SID bits; an invalid SID is refused. On `fib-vpp` with a configured `segment-routing srv6 locator`, a received route installs an encapsulating VPP SR policy (`IsEncap: true`, `Sids: [SID]`) under a distinct local BSID inside the locator prefix before steering the prefix to that BSID; unset/ambiguous/exhausted locator or invalid SID fails closed without installing broken steering. | Optional `fib { vpp { srv6 { locator <name>; } } }` selector when multiple locators are configured; `fib { vpp { table-id <n>; } }` underlay/main VPP table selection; ordinary IP, ECMP, blackhole, and MPLS routes without a Service SID retain non-SRv6 forwarding on both backends. | `TestSRv6ServiceSIDSelectsIPv6Encapsulation`, `TestSRv6KernelRejectsInvalidServiceSID`, `TestRFC9252VPPServiceRouteEncapsulatesTowardTheSID`, `TestRFC9252VPPServiceRouteRefusesUnsetOrInvalidEncap`, `test/vpp/vpp-srv6-service-policy.ci`, `TestVPPSRv6ServiceRoute`, `bgp-srv6-change` | `TestRouteWithoutServiceSIDKeepsMPLSEncapsulation`, `TestSRv6LocatorResolutionSingleMultiExplicit`, `TestSRv6ConsumerLifecycle`, `TestSRv6IPTransitions` |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test (N-A when Scope is tooling or docs, which delete that section)
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (`3f4a1ae362`, `b8e14fa1a3`, `b203c09338`):**
  - Extended `serviceBlockRegistrars` in `internal/le/plugin/imports/pluginimports.go` to discover `config.RegisterCandidateVerifier` callers and excluded white-box `plugin/all` test cycles in `compositionRootImporters`.
  - Added always-on `internal/component/config/segmentrouting` (`yang/ze-segment-routing-conf.yang`, `locator.go`, `register.go`, `locator_test.go`) defining top-level `segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }` with whole-tree candidate verification (`/16`..`/126`, canonical CIDR, non-reserved `::/96`, `::ffff:0:0/96`, `fe80::/10`, `ff00::/8`, pairwise non-overlap, `*opererr.Error` fixes).
  - Added optional `fib { vpp { srv6 { locator <leafref>; } } }` in `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang`, declared `ConfigReads: []string{segmentrouting.SRv6SectionPath}` in `internal/plugins/fib/vpp/register.go`, updated `internal/component/plugin/all/all.go`, proved non-autoload on kernel routers in `TestSegmentRoutingConfigDoesNotAutoLoadFibVPP`, and added `test/parse/segment-routing-srv6-locator.ci`.
- **Phase 2 (`b8cae0285d`):**
  - Removed random `crypto/rand` `fd00::/8` ULA BSID allocation from `internal/plugins/fib/vpp/srv6.go` completely (`ai/rules/no-layering.md`).
  - Added `srv6LocatorConfig`, `*srv6LocatorError`, `resolveActiveLocator`, `activePolicyForSID`, `steeringMatchesCurrent`, and deterministic sequential `allocateBSID` (`prefix.Addr().Next()` while `prefix.Contains(candidate)`, skipping host `0`, remote `sid`, `b.policies`, and live VPP policies, failing closed before `savePolicy`/`SrPolicyAdd`).
  - Stored resolved locator state in an `atomic.Pointer[srv6LocatorConfig]` outside `fibMu` (`register.go`, `fibvpp.go`) for lock-free live reload, updated `restore()` (`srv6_state.go`) so confirmed former-locator policies stay owned in `b.policies` outside `b.bySID`, updated `checkpointSRv6Fallback`/`steeringGrowth` (`srv6_fallback.go`), extended `fib-vpp-srv6` (`doctor_srv6.go`, `register_doctor.go`) with `*srv6LocatorError` `set ...` fixes and `doctor-fib-vpp-srv6-former-locator`, and added 7 unit test groups in `srv6_locator_test.go`.
- **Phase 3 (`91a7e75dd0`, `63d7f575de`, promoted in `a259c0cfc3`):**
  - Added stateful `sr_policy_add`, `sr_policy_del`, `sr_policies_dump`, `sr_steering_add_del`, `sr_steering_pol_dump`, `ip_table_add_del`, and `ip_table_dump` handlers with JSONL logging in `internal/test/cli/cmd_vpp_stub_srv6.go` (+ `cmd_vpp_stub_srv6_test.go`).
  - Added compiled functional fixture `vpp/vpp-srv6-service-policy` (`internal/test/fixture/vpp_srv6_service_policy_fixture.go`, `register_vpp_srv6_service_policy.go`) and promoted `test/vpp/vpp-srv6-service-policy.ci` after 80/80 zero-flake stress runs.
- **Phase 4 (`9a23e2d949`, `a259c0cfc3`, `0fff8a81d3`, `d5af3ef65f`):**
  - Updated real-VPP deployment proofs (`TestVPPSRv6ServiceRoute` external + managed restart phases and `bgp-srv6-change` against FRR in `internal/le/test/deployment/`) to configure `segment-routing { srv6 { locator local { prefix 2001:db8:96::/64; } } }` and assert `locator.Contains(bsid)`, `bsid != locator.Addr()`, and `bsid != sid` on every live policy and steering entry, backed by unit tests in `vpp_srv6_cli_test.go` and `vpp_srv6_oracle_integration_linux_test.go`.
  - Added `validateSRv6SID` (`internal/plugins/fib/kernel/nexthop_linux.go`) and `TestSRv6KernelRejectsInvalidServiceSID` (`RFC9252-5-3 negative`), tagged VPP `RFC9252-5-3` positive and negative units, recorded 5/5 native discrimination records (`standards/rfc/discrimination/rfc9252/RFC9252-5-3.json`), and promoted `RFC9252-5-3` from `weak` to `enforced` via independent `/ze-rfc-audit` (`standards/rfc/audit/rfc9252/RFC9252-5-3.json`).

### Bugs Found/Fixed
- **White-box `plugin/all` test import cycle (`b8e14fa1a3`):** Discovering `RegisterCandidateVerifier` initially pulled packages whose internal `*_test.go` imported `plugin/all` into `all.go`; fixed in `compositionRootImporters` (`internal/le/plugin/imports/pluginimports.go`) with regression coverage in `internal/le/plugin/imports/pluginimports_test.go`.
- **Kernel `buildRichRoute` silent acceptance of invalid SRv6 SID (`a259c0cfc3`):** `buildRichRoute` previously did not validate non-empty invalid `SRv6SID` values before falling through to plain IP or MPLS; fixed with `validateSRv6SID` (`internal/plugins/fib/kernel/nexthop_linux.go`), covered by `TestSRv6KernelRejectsInvalidServiceSID`.
- **Kernel test fake backend interface drift (`0fff8a81d3`):** Migrated `zoneIfaceBackend` and `outsideIfaceBackend` from retired `LinuxIndex` to `iface.LinuxControlDevice` (`Weakening-approved` by `ze-test-judge`) so the full `internal/plugins/fib/kernel` Linux test suite compiles and passes.
- **VPP v26.06 CLI formatting in `bgp-srv6-change` (`a259c0cfc3`, `d5af3ef65f`):** Live VPP v26.06 emits `, \b\b ` inside segment lists and two-column `L3 <prefix>\t<bsid>` rows in `show sr steering-policies`; fixed `parseVPPSRv6PoliciesCLI` and `parseVPPSRv6SteeringCLI` (`internal/le/test/deployment/vppifacebgpsrv6.go`) with unit coverage in `TestCheckVPPSRv6CLIState`.

### Documentation Updates
- `docs/guide/configuration.md` (`b203c09338`): added `Segment Routing (segment-routing)` section documenting `segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }` and `fib { vpp { srv6 { locator <name>; } } }` with source anchors to `ze-segment-routing-conf.yang`, `locator.go`, `ze-fib-vpp-conf.yang`, and `register.go`.
- `docs/architecture/fib/fib-depth-4-srv6.md` (`b8cae0285d`): fulfilled `departs` row by replacing random `fd00::/8` ULA BSID prose with deterministic locator BSID allocation, fail-closed `*srv6LocatorError`, `ConfigReads`, lock-free reload/migration, `restore()` former-locator handling, and `doctor-fib-vpp-srv6-former-locator` with verified `<!-- source: -->` and `<!-- test: -->` anchors.
- `docs/features/srv6.md` (`b8cae0285d`) and `docs/guide/vpp.md` (`b8cae0285d`): replaced stale `fd00::/8` prose with configured locator BSID allocation, validated examples, fail-closed `doctor-fib-vpp-srv6-refused`, and `doctor-fib-vpp-srv6-former-locator` with verified source anchors.
- `docs/functional-tests.md` (`91a7e75dd0`): documented stateful SRv6 and IP table handlers in `le test vpp stub` with source/test anchors to `cmd_vpp_stub_srv6.go` and `cmd_vpp_stub_srv6_test.go`.
- `docs/architecture/testing/interop.md` (`9a23e2d949`): documented configured `2001:db8:96::/64` locator and `locatorPrefix.Contains(bsid)` / `bsid != locatorPrefix.Addr()` / `bsid != sid` assertions in external/managed `TestVPPSRv6ServiceRoute` and `bgp-srv6-change`.
- `features/route-installation.md` (`a259c0cfc3` + Commit A): added `test/vpp/vpp-srv6-service-policy.ci` to `Real-path tests` and renewed `Doc review` on `2026-12-26`.
- `docs/architecture/doctor-and-health-checks.md` (Commit A): updated `fib-vpp-srv6` row and paragraph to include locator refusal fixes and `doctor-fib-vpp-srv6-former-locator`.
- `standards/rfc/requirements/rfc9252.md` and `docs/features/rfc-status.md`: verified fresh (`./le rfc update` produced zero diff; `RFC 9252: 20 of 25 MUST proven`, `RFC9252-5-3` enforced across 5 units).
- `./le doc check all`: 0 anchor or doc issues in any file touched by this spec (unrelated sibling dirty worktree files caused pre-existing compile/anchor errors in `cmd/ze`, `fw-6-firewall-vpp.md`, `integration/gates.go`, `filter_insertion.go`, `ssh.go`).
- Public pages: `features/route-installation.md` (`a259c0cfc3` + Commit A), `docs/guide/configuration.md` (`b203c09338`), `docs/features/srv6.md` (`b8cae0285d`), `docs/guide/vpp.md` (`b8cae0285d`), `docs/architecture/testing/interop.md` (`9a23e2d949`); `website/labs/vpp-dataplane/index.html` read and confirmed still accurate (describes `vppevidence.go` IPv4/firewall/traffic lab only, post-release); comparison pages `none` (`git grep -in -e srv6 -e vpp docs/comparison.md website/compare/` found zero VPP SRv6 BSID claims); news fragment `website/changes/fragments/vpp-srv6-service-policy.md` added in Commit A.
- Wiki pages left behind until next wiki sync: wiki pages synced from `docs/features/srv6.md`, `docs/guide/vpp.md`, and `docs/guide/configuration.md` (`../wiki` is outside the agent sandbox; main thread checks `wiki=` from `./le commit create` and `./le doc pages list spec vpp-srv6-service-policy`).

### Deviations from Plan
- **Candidate verifier name:** Registered as `"segment-routing-srv6"` (`internal/component/config/segmentrouting/locator.go`) instead of `"segment-routing-srv6-locators"`; behavior and registration path (`config.RegisterCandidateVerifier`) are identical.
- **Kernel `RFC9252-5-3` negative proof:** Added `validateSRv6SID` + `TestSRv6KernelRejectsInvalidServiceSID` alongside retained `TestRouteWithoutServiceSIDKeepsMPLSEncapsulation` rather than rewriting the existing MPLS-retention test, preserving prior coverage while adding a true Section 5 invalid-SID refusal proof.
- **Functional `.ci` RFC tag:** `RFC9252-5-3` tags were placed on the 5 Go unit carriers (kernel + VPP positive and negative) rather than `test/vpp/vpp-srv6-service-policy.ci`, which serves as the end-to-end functional carrier in `features/route-installation.md`; all 5 tagged units hold verified native discrimination records and independent `enforced` audit verdict.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 2 (`b8cae0285d`) added `doctor-fib-vpp-srv6-former-locator` and locator refusal fixes to `fib-vpp-srv6` and updated SRv6 docs, but missed updating the `fib-vpp-srv6` table row and paragraph in `docs/architecture/doctor-and-health-checks.md` | `docs/architecture/doctor-and-health-checks.md` carries a `<!-- source: internal/plugins/fib/vpp/doctor_srv6.go -->` anchor and enumerates every code `fib-vpp-srv6` emits | Closing agent Step 4 documentation review (`git grep -in fib-vpp-srv6 docs/`) | Updated `docs/architecture/doctor-and-health-checks.md` in Commit A |
| approach | Phase 4 (`a259c0cfc3`) added `test/vpp/vpp-srv6-service-policy.ci` to `features/route-installation.md` without renewing `Doc review` after `docs/guide/configuration.md` changed on `2026-12-26` | `internal/le/feature/staleness.go` (`staleDocReview`) refuses any declaration whose `Doc review` date precedes changes to itself or its `Docs` pages | Closing agent Step 4 documentation review (`./le feature check`) | Renewed `Doc review` in `features/route-installation.md` to `2026-12-26` in Commit A |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| 1. Shared top-level `segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }`, deterministic BSID allocation, fail-closed diagnostic when unset/ambiguous/exhausted | Done | `internal/component/config/segmentrouting/{locator.go,register.go,yang/ze-segment-routing-conf.yang}`, `internal/plugins/fib/vpp/{srv6.go,srv6_state.go,srv6_fallback.go,fibvpp.go,register.go,doctor_srv6.go,register_doctor.go,yang/ze-fib-vpp-conf.yang}` | Random `fd00::/8` generation deleted outright; `ConfigReads` prevents kernel autoload |
| 2. Real-VPP deployment proofs configure local SRv6 locator and assert every policy/steering BSID is inside locator prefix | Done | `internal/le/test/deployment/{vpp_srv6_integration_test.go,vpp_srv6_managed_integration_test.go,vpp_srv6_probe_integration_linux_test.go,vpp_srv6_managed_probe_integration_linux_test.go,vpp_srv6_oracle_integration_linux_test.go,vppifacebgpsrv6.go,vpp_srv6_cli_test.go}` | Both `TestVPPSRv6ServiceRoute` (external + managed) and `bgp-srv6-change` passed on live VPP v26.06 |
| 3. Stateful VPP stub SRv6 + `ip_table_dump` handlers, parse `.ci`, and VPP `.ci` functional test | Done | `internal/test/cli/{cmd_vpp_stub.go,cmd_vpp_stub_srv6.go,cmd_vpp_stub_srv6_test.go}`, `internal/test/fixture/{vpp_srv6_service_policy_fixture.go,register_vpp_srv6_service_policy.go}`, `test/parse/segment-routing-srv6-locator.ci`, `test/vpp/vpp-srv6-service-policy.ci` | 80/80 stress-repro PASS, promoted and passing in `./le test vpp -a` |
| 4. `RFC9252-5-3` kernel + VPP positive/negative coverage, native discrimination records, and rejudgment to `enforced` | Done | `internal/plugins/fib/kernel/{nexthop_linux.go,rfc9252_nexthop_srv6_linux_test.go}`, `internal/plugins/fib/vpp/rfc9252_srv6_encap_red_test.go`, `standards/rfc/{discrimination,audit}/rfc9252/RFC9252-5-3.json` | 5/5 native discrimination records verified; independent `/ze-rfc-audit` verdict `enforced` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `internal/plugins/fib/vpp/srv6.go` (`addSRv6Steer`, `acquirePolicy`), `TestRFC9252VPPServiceRouteEncapsulatesTowardTheSID`, `test/vpp/vpp-srv6-service-policy.ci`, `TestVPPSRv6ServiceRoute` | Encapsulating policy (`IsEncap: true`, `Sids: [sid]`) installed before steering with distinct local BSID |
| AC-2 | Done | `internal/component/config/segmentrouting/locator.go`, `internal/plugins/fib/vpp/{srv6.go,srv6_state.go,doctor_srv6.go}`, `test/parse/segment-routing-srv6-locator.ci`, `srv6_locator_test.go`, `test/vpp/vpp-srv6-service-policy.ci` | Deterministic offset `1+`, fail-closed `*srv6LocatorError` before mutation, live reload + migration, `doctor-fib-vpp-srv6-former-locator`, locator-free withdraw/replace |
| AC-3 | Done | `internal/plugins/fib/vpp/srv6.go` (`activePolicyForSID`, `delSRv6Steer`, `releasePolicy`), `TestSRv6ConsumerLifecycle`, `TestVPPSRv6ServiceRoute` | Shared policy retained while `refs > 0` across prefixes and tables |
| AC-4 | Done | `internal/plugins/fib/vpp/{srv6.go,tables.go}`, `TestSRv6ConsumerLifecycle`, `TestSRv6LocatorLiveReloadAndMigration`, `TestVPPSRv6ServiceRoute` | Make-before-break replacement, clean last-reference delete, per-table `(prefix, table)` ownership |
| AC-5 | Done | `internal/plugins/fib/vpp/{srv6_state.go,srv6_fallback.go,doctor_srv6.go}`, `TestRFC9252VPPServiceRouteRefusesUnsetOrInvalidEncap`, `TestSRv6RestoreMidMigrationTwoPoliciesForSameSID`, `TestSRv6PlannedOwnershipRefusesLive`, `test/vpp/vpp-srv6-service-policy.ci` | Failed/unconfirmed/ambiguous operations fail closed, preserve prior forwarding, report in `fib-vpp-srv6` |
| AC-6 | Done | `TestVPPSRv6ServiceRoute` (53.83s PASS on `claude` VPP v26.06) and `ZE_VPP_IFACE_SCENARIO=bgp-srv6-change ./le test deployment vpp-iface` (2m0s PASS, 0 loss) | Live VPP dumps and CLI verify `locatorPrefix.Contains(bsid)`, `bsid != locatorPrefix.Addr()`, `bsid != sid`, and wire packets reach egress decapsulator |
| AC-7 | Done | `standards/rfc/discrimination/rfc9252/RFC9252-5-3.json` (5/5 verified) and `standards/rfc/audit/rfc9252/RFC9252-5-3.json` (`enforced`) | Both `fib-kernel` and `fib-vpp` carry positive and negative proofs |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestParseLocatorsValidAndCanonical` | Done | `internal/component/config/segmentrouting/locator_test.go` | PASS |
| `TestParseLocatorsRejectsInvalidAndOverlapping` | Done | `internal/component/config/segmentrouting/locator_test.go` | PASS |
| `TestCandidateVerifierRunsThroughConfigVerify` | Done | `internal/component/config/segmentrouting/locator_test.go` | PASS |
| `TestPluginImportsDiscoversCandidateVerifier` | Done | `internal/le/plugin/imports/pluginimports_test.go` | PASS |
| `TestConfigSchemaRootsClaimed` | Done | `internal/component/plugin/all/config_claims_test.go` | PASS (0 errors on `segment-routing`) |
| `TestSegmentRoutingConfigDoesNotAutoLoadFibVPP` | Done | `internal/component/plugin/all/segmentrouting_autoload_test.go` | PASS |
| `TestRFC9252VPPServiceRouteEncapsulatesTowardTheSID` | Done | `internal/plugins/fib/vpp/rfc9252_srv6_encap_red_test.go` | PASS (`RFC9252-5-3 positive`) |
| `TestRFC9252VPPServiceRouteRefusesUnsetOrInvalidEncap` | Done | `internal/plugins/fib/vpp/rfc9252_srv6_encap_red_test.go` | PASS (`RFC9252-5-3 negative`) |
| `TestSRv6AllocatorDeterministicSkipsReservedOwnedLiveAndSID` | Done | `internal/plugins/fib/vpp/srv6_locator_test.go` | PASS |
| `TestSRv6AllocatorExhaustionFailsBeforeMutation` | Done | `internal/plugins/fib/vpp/srv6_locator_test.go` | PASS |
| `TestSRv6LocatorResolutionSingleMultiExplicit` | Done | `internal/plugins/fib/vpp/srv6_locator_test.go` | PASS |
| `TestSRv6WithdrawAndIPReplaceSucceedWithoutLocator` | Done | `internal/plugins/fib/vpp/srv6_locator_test.go` | PASS |
| `TestSRv6LocatorLiveReloadAndMigration` | Done | `internal/plugins/fib/vpp/srv6_locator_test.go` | PASS |
| `TestSRv6RestoreMidMigrationTwoPoliciesForSameSID` | Done | `internal/plugins/fib/vpp/srv6_locator_test.go` | PASS |
| `TestSRv6DoctorReportsLocatorRefusal` | Done | `internal/plugins/fib/vpp/srv6_locator_test.go` | PASS |
| `TestSRv6KernelRejectsInvalidServiceSID` | Done | `internal/plugins/fib/kernel/rfc9252_nexthop_srv6_linux_test.go` | PASS on Linux (`RFC9252-5-3 negative`) |
| `TestVPPStubSRv6PolicySteeringAndDump` | Done | `internal/test/cli/cmd_vpp_stub_srv6_test.go` | PASS (+ `TestVPPStubSRv6FaultInjectionAndMalformedBodies`) |
| `segment-routing-srv6-locator` (`.ci`) | Done | `test/parse/segment-routing-srv6-locator.ci` | 1/1 PASS (2.2s) |
| `vpp-srv6-service-policy` (`.ci`) | Done | `test/vpp/vpp-srv6-service-policy.ci` | 80/80 stress-repro PASS, promoted PASS in `./le test vpp -a` |
| `TestVPPSRv6ServiceRoute` & `bgp-srv6-change` | Done | `internal/le/test/deployment/` | PASS on live VPP v26.06 (53.83s and 2m0s, 0 loss) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/config/segmentrouting/{locator.go,locator_test.go,register.go,yang/ze-segment-routing-conf.yang}` | Done | Created in `b203c09338` |
| `internal/le/plugin/imports/{pluginimports.go,pluginimports_test.go}` | Done | Updated in `3f4a1ae362`, `b8e14fa1a3` |
| `internal/component/plugin/all/{all.go,segmentrouting_autoload_test.go}` | Done | Updated/created in `b203c09338` |
| `internal/plugins/fib/vpp/{fibvpp.go,register.go,srv6.go,srv6_state.go,srv6_fallback.go,doctor_srv6.go,register_doctor.go,yang/ze-fib-vpp-conf.yang,srv6_locator_test.go,rfc9252_srv6_encap_red_test.go,...}` | Done | Updated/created in `b203c09338`, `b8cae0285d`, `a259c0cfc3` |
| `internal/plugins/fib/kernel/{nexthop_linux.go,rfc9252_nexthop_srv6_linux_test.go,mplszone_linux_test.go,nexthop_index_linux_test.go}` | Done | Updated in `a259c0cfc3`, `0fff8a81d3` |
| `internal/test/cli/{cmd_vpp_stub.go,cmd_vpp_stub_srv6.go,cmd_vpp_stub_srv6_test.go}` | Done | Updated/created in `91a7e75dd0` |
| `internal/test/fixture/{vpp_srv6_service_policy_fixture.go,register_vpp_srv6_service_policy.go}` | Done | Created in `63d7f575de` |
| `internal/le/test/deployment/{vpp_srv6_*.go,vppifacebgpsrv6.go}` | Done | Updated/created in `9a23e2d949`, `a259c0cfc3`, `d5af3ef65f` |
| `test/parse/segment-routing-srv6-locator.ci`, `test/vpp/vpp-srv6-service-policy.ci` | Done | Created in `b203c09338`, `a259c0cfc3` |
| `standards/rfc/{discrimination,audit}/rfc9252/RFC9252-5-3.json` | Done | Updated in `a259c0cfc3` |
| `docs/{guide/configuration.md,guide/vpp.md,features/srv6.md,functional-tests.md,architecture/fib/fib-depth-4-srv6.md,architecture/testing/interop.md,architecture/doctor-and-health-checks.md}`, `features/route-installation.md`, `website/changes/fragments/vpp-srv6-service-policy.md` | Done | Updated across Phases 1–4 + Commit A |

### Audit Summary
- **Total items:** 20 TDD tests, 7 ACs, 4 task obligations, 5 end-to-end user stories
- **Done:** 20/20 tests, 7/7 ACs, 4/4 task obligations, 5/5 user stories
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 3 minor implementation refinements recorded in Deviations from Plan (verifier name, additive kernel negative test, Go unit carriers for RFC tags)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| 1. Shared top-level `segment-routing srv6 locator` schema, deterministic BSID allocation, and fail-closed diagnostics | Functional `.ci` + Unit `-race` | `./le test bgp parse --pattern segment-routing-srv6-locator` (1/1 PASS, 2.2s); `internal/component/config/segmentrouting` PASS; `internal/component/plugin/all` `TestSegmentRoutingConfigDoesNotAutoLoadFibVPP` & `TestConfigSchemaRootsClaimed` PASS; `internal/plugins/fib/vpp` (`srv6_locator_test.go`, 7 test groups) PASS on macOS (10.2s) and Linux `-race` (43.6s) |
| 2. Real-VPP deployment proofs configure local SRv6 locator and verify BSIDs inside locator prefix under live packet forwarding | Real-VPP v26.06 + FRR interop | `TestVPPSRv6ServiceRoute` PASS (53.83s on Linux `claude`: external + managed VPP restart + tenant tables + wire packet capture + `2001:db8:96::/64` BSID checks); `ZE_VPP_IFACE_SCENARIO=bgp-srv6-change ./le test deployment vpp-iface` PASS (2m0s, 0 packet loss across IP <-> SRv6 transitions + restart, live VPP CLI policy & steering verified inside `2001:db8:96::/64`) |
| 3. Stateful VPP stub SRv6 handlers and end-to-end functional `.ci` test | Unit + Functional `.ci` + Stress | `internal/test/cli` (`TestVPPStubSRv6PolicySteeringAndDump`, `TestVPPStubSRv6FaultInjectionAndMalformedBodies`) PASS; `./le test stress-repro run suite "vpp --draft" test vpp-srv6-service-policy any-failure iterations 80` 80/80 PASS (`burners=64 parallel=16`); `./le test vpp -a` `23/23 PASS 23 vpp-srv6-service-policy` (12.1s) |
| 4. `RFC9252-5-3` conformance promoted from `weak` to `enforced` across both FIB backends | Native RFC discrimination + Independent audit | `standards/rfc/discrimination/rfc9252/RFC9252-5-3.json` (5/5 units verified: 0 stale, 0 unproven); `standards/rfc/audit/rfc9252/RFC9252-5-3.json` (`verdict: "enforced"`, independent `/ze-rfc-audit` `7c3d180e`); `internal/plugins/fib/kernel` full Linux suite PASS including `TestSRv6KernelRejectsInvalidServiceSID` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None — all in-scope items (AC-1..AC-7, User Stories 1..5, and all 4 task obligations) are implemented and verified. Out-of-scope multi-segment static SRv6 routes and global encapsulation source-address configuration remain separately owned as declared in Required Reading and Known Limitations. | Out of scope for this spec | `plan/post-release/features/spec-srv6-static-segments.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vpp-srv6-service-policy-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md` |
| `./le spec review check` | `review_gate: OK (46 code files, clean, hashes match tmp/review/vpp-srv6-service-policy-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md)` |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring+spec (`/ze-review` steps 0–10, 14, 16–17 + `/ze-review-spec`), security+edge-cases+style (`/ze-review` steps 11–15, 18 against `docs/contributing/ze-go-style.md` 7 questions), protocol+interop+rfc9252 (`/ze-review` steps 4, 20–21 + design-documents lens) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | NOTE (doc-drift repaired in Step 4) | `fib-vpp-srv6` table row and paragraph omitted locator refusal fixes and `doctor-fib-vpp-srv6-former-locator` | `docs/architecture/doctor-and-health-checks.md` (`fib-vpp-srv6` row & summary) | Updated `docs/architecture/doctor-and-health-checks.md` in Commit A |
| doc-2 | NOTE (doc-drift repaired in Step 4) | `Doc review` date (`2026-12-22`) was older than `docs/guide/configuration.md` edit (`b203c09338`, `2026-12-26`) | `features/route-installation.md` (`Doc review`) | Renewed `Doc review` to `2026-12-26` in Commit A |

**Run 1 verdict:** `CLEAN` (0 BLOCKER, 0 ISSUE in product code, tests, wiring, security, style pass, design-documents lens, and RFC 9252 Section 5 conformance). Style pass checked all 7 `docs/contributing/ze-go-style.md` questions across every changed Go file: zero peer-reachable panics, all loops/maps bounded, concept names, paired lifecycle/lock comments present, private immutable validated types (`Locator`/`LocatorSet`), minimal return types.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/config/segmentrouting/locator.go` | Yes | `-rw-r--r--@ 1 thomas staff 13324 26 Dec 13:56 internal/component/config/segmentrouting/locator.go` |
| `internal/component/config/segmentrouting/locator_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 10603 26 Dec 13:39 internal/component/config/segmentrouting/locator_test.go` |
| `internal/component/config/segmentrouting/register.go` | Yes | `-rw-r--r--@ 1 thomas staff 454 26 Dec 13:39 internal/component/config/segmentrouting/register.go` |
| `internal/component/config/segmentrouting/yang/ze-segment-routing-conf.yang` | Yes | `-rw-r--r--@ 1 thomas staff 2434 26 Dec 13:40 internal/component/config/segmentrouting/yang/ze-segment-routing-conf.yang` |
| `internal/component/plugin/all/segmentrouting_autoload_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 2084 26 Dec 13:52 internal/component/plugin/all/segmentrouting_autoload_test.go` |
| `internal/plugins/fib/vpp/srv6_locator_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 29055 26 Dec 14:41 internal/plugins/fib/vpp/srv6_locator_test.go` |
| `internal/test/cli/cmd_vpp_stub_srv6.go` | Yes | `-rw-r--r--@ 1 thomas staff 16081 26 Dec 14:29 internal/test/cli/cmd_vpp_stub_srv6.go` |
| `internal/test/cli/cmd_vpp_stub_srv6_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 19819 26 Dec 14:34 internal/test/cli/cmd_vpp_stub_srv6_test.go` |
| `internal/test/fixture/register_vpp_srv6_service_policy.go` | Yes | `-rw-r--r--@ 1 thomas staff 360 26 Dec 14:55 internal/test/fixture/register_vpp_srv6_service_policy.go` |
| `internal/test/fixture/vpp_srv6_service_policy_fixture.go` | Yes | `-rw-r--r--@ 1 thomas staff 24051 26 Dec 14:58 internal/test/fixture/vpp_srv6_service_policy_fixture.go` |
| `internal/le/test/deployment/vpp_srv6_cli_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 5027 26 Dec 16:00 internal/le/test/deployment/vpp_srv6_cli_test.go` |
| `test/parse/segment-routing-srv6-locator.ci` | Yes | `-rw-r--r--@ 1 thomas staff 4546 26 Dec 13:42 test/parse/segment-routing-srv6-locator.ci` |
| `test/vpp/vpp-srv6-service-policy.ci` | Yes | `-rw-r--r--@ 1 thomas staff 2407 26 Dec 15:36 test/vpp/vpp-srv6-service-policy.ci` |
| `website/changes/fragments/vpp-srv6-service-policy.md` | Yes | Created in Commit A (news fragment for closure) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Policy (`IsEncap: true`, `Sids: [sid]`) installed before steering with distinct local BSID | Read `internal/plugins/fib/vpp/srv6.go` (`addSRv6Steer`, `acquirePolicy`) + `internal/test/fixture/vpp_srv6_service_policy_fixture.go` (`verifyVPPSRv6ConfiguredEvidence`: checks `policy.logIndex < steer.logIndex`, `isEncap`, `bsid == 2001:db8:96::1`, `bsid != sid`); PASS in `TestRFC9252VPPServiceRouteEncapsulatesTowardTheSID` & `vpp-srv6-service-policy.ci` |
| AC-2 | Deterministic locator BSID allocation, fail-closed `*srv6LocatorError`, valid/invalid locator rules, live reload & migration, former-locator doctor | Read `internal/component/config/segmentrouting/locator.go` (`ParseSRv6Section`, `validateLocatorPrefix`), `internal/plugins/fib/vpp/srv6.go` (`resolveActiveLocator`, `allocateBSID`, `steeringMatchesCurrent`), `doctor_srv6.go` (`srv6RefusalFix`, `codeSRv6FormerLocator`); PASS in `segment-routing-srv6-locator.ci`, `srv6_locator_test.go`, `vpp-srv6-service-policy.ci` |
| AC-3 | Two prefixes share one policy; withdrawing one retains policy | Read `internal/plugins/fib/vpp/srv6.go` (`activePolicyForSID`, `delSRv6Steer`, `releasePolicy` checking `policy.refs != 0`); PASS in `TestSRv6ConsumerLifecycle` & `TestVPPSRv6ServiceRoute` |
| AC-4 | Make-before-break replacement, clean last-ref delete, per-table isolation | Read `internal/plugins/fib/vpp/srv6.go` (`addSRv6Steer` overwrites steering before `releasePolicy(old)`), `tables.go` (`vppChangeOf`, `routeTableOf`); PASS in `TestSRv6LocatorLiveReloadAndMigration`, `TestSRv6ConsumerLifecycle`, `TestVPPSRv6ServiceRoute` |
| AC-5 | VPP/store/unconfirmed/ambiguous failures fail closed and surface in `fib-vpp-srv6` | Read `internal/plugins/fib/vpp/srv6_state.go` (`restore`), `doctor_srv6.go` (`srv6DoctorFindings`); PASS in `TestRFC9252VPPServiceRouteRefusesUnsetOrInvalidEncap`, `TestSRv6RestoreMidMigrationTwoPoliciesForSameSID`, `vpp-srv6-service-policy.ci` |
| AC-6 | Real VPP v26.06 packet forwarding & live dump BSID inside `2001:db8:96::/64` | Read `internal/le/test/deployment/vpp_srv6_probe_integration_linux_test.go` (`vppSRv6RoutesMatch`: checks `locator.Contains(bsid)`, `bsid != locator.Addr()`, `bsid != sid`) & `vppifacebgpsrv6.go` (`checkVPPSRv6CLIState`); PASS on Linux `claude` (`TestVPPSRv6ServiceRoute` 53.83s, `bgp-srv6-change` 2m0s 0 loss) |
| AC-7 | `RFC9252-5-3` kernel + VPP tags, native discrimination records, `enforced` audit | Read `standards/rfc/discrimination/rfc9252/RFC9252-5-3.json` (5 verified records), `standards/rfc/audit/rfc9252/RFC9252-5-3.json` (`"verdict": "enforced"`), `standards/rfc/requirements/rfc9252.md` (`RFC9252-5-3` row lists all 5 units), `./le rfc tree` (`RFC 9252: 20 of 25 MUST proven`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze config validate` for `segment-routing srv6 locator` and `fib vpp srv6 locator` leafref | `test/parse/segment-routing-srv6-locator.ci` | Yes — read full 206-line `.ci`: tests 3 valid configs (single, multi `/16`+`/126`, standalone) and 9 refusals (`/15`, `/127`, `/128`, host bits, `fe80::/64`, `::/64`, `ff00::/16`, overlap, dangling leafref); 1/1 PASS |
| BGP UPDATE -> `fib-vpp` -> VPP stub configured locator BSID + unset-locator `show doctor` refusal | `test/vpp/vpp-srv6-service-policy.ci` | Yes — read `.ci` and full 691-line `internal/test/fixture/vpp_srv6_service_policy_fixture.go`: Case A verifies disk store + `sr_policy_add` before `sr_steering_add_del` with `bsid=2001:db8:96::1` and `sids=[2001:db8:95::a]`; Case B verifies zero SRv6 VPP RPCs + `show doctor | json` `doctor-fib-vpp-srv6-refused` with `set segment-routing srv6 locator` fix; 80/80 stress-repro PASS + promoted `./le test vpp -a` PASS |
| Live BGP UPDATE -> real VPP v26.06 packet forwarding (external, managed restart, FRR egress) | `TestVPPSRv6ServiceRoute` & `bgp-srv6-change` (`internal/le/test/deployment`) | Yes — read `vpp_srv6_integration_test.go`, `vpp_srv6_managed_integration_test.go`, `vpp_srv6_probe_integration_linux_test.go`, `vppifacebgpsrv6.go`; both passed on live VPP v26.06 |
| `plugin/all` schema claims & verifier registration | `TestConfigSchemaRootsClaimed` & `TestSegmentRoutingConfigDoesNotAutoLoadFibVPP` (`internal/component/plugin/all`) | Yes — read `segmentrouting_autoload_test.go` and `internal/component/plugin/all/all.go`; PASS |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `ze-segment-routing-conf.yang` compiled and loaded via `./le yang glue update` with zero top-level container collision |
| A-2 | confirmed | `TestConfigSchemaRootsClaimed` passed with 0 errors on `segment-routing` and zero `claims/allowlist.json` entry (`fib-vpp` `ConfigReads`) |
| A-3 | confirmed | `internal/le/plugin/imports/pluginimports.go` (`RegisterCandidateVerifier` + white-box test cycle filter) regenerated `all.go` cleanly; `internal/le/plugin/imports` and `internal/component/plugin/all` tests PASS |
| A-4 | confirmed | `ze-fib-vpp-conf.yang` (`ze_vpp`) imports always-on `ze-segment-routing-conf` with `leafref` `/sr:segment-routing/sr:srv6/sr:locator/sr:name`; `test/parse/segment-routing-srv6-locator.ci` seq 12 refuses dangling leafref cleanly |
| A-5 | confirmed | Real VPP v26.06 accepted deterministic `2001:db8:96::1` BSIDs in both `TestVPPSRv6ServiceRoute` (53.83s PASS) and `bgp-srv6-change` (2m0s PASS, 0 packet loss) |
| A-6 | confirmed | `TestSRv6KernelRejectsInvalidServiceSID` + `validateSRv6SID` (`internal/plugins/fib/kernel/nexthop_linux.go`) added alongside retained MPLS test; 5/5 native discrimination records verified and independent `/ze-rfc-audit` promoted `RFC9252-5-3` to `enforced` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/fib/fib-depth-4-srv6.md` (`departs` row + VPP backend + Ownership and restart) | Read full 420-line page against `segmentrouting/locator.go`, `fib/vpp/{srv6.go,srv6_state.go,doctor_srv6.go,fibvpp.go}`; zero stale `fd00::/8` allocation claims; all `<!-- source: -->` and `<!-- test: -->` anchors valid | Yes |
| `docs/features/srv6.md`, `docs/guide/vpp.md`, `docs/guide/configuration.md` | Read updated SRv6/locator sections against YANG schemas and `srv6.go`; examples match `test/parse/segment-routing-srv6-locator.ci`; zero `./le doc check all` claims on these sections | Yes |
| `docs/architecture/doctor-and-health-checks.md` | Updated `fib-vpp-srv6` row and paragraph in Commit A to match `srv6CheckDecl.Codes` (`doctor-fib-vpp-srv6-refused`, `doctor-fib-vpp-srv6-former-table`, `doctor-fib-vpp-srv6-former-locator`) | Yes |
| `docs/functional-tests.md`, `docs/architecture/testing/interop.md` | Read commit diffs `91a7e75dd0` and `9a23e2d949` against `cmd_vpp_stub_srv6.go`, `vpp_srv6_probe_integration_linux_test.go`, and `vppifacebgpsrv6.go`; all anchors valid | Yes |
| `features/route-installation.md`, `website/labs/vpp-dataplane/index.html`, comparison pages | `features/route-installation.md` lists `test/vpp/vpp-srv6-service-policy.ci` and renewed `Doc review` (`2026-12-26`); `website/labs/vpp-dataplane/index.html` read in full and still accurate; `git grep -in -e srv6 -e vpp docs/comparison.md website/compare/` confirmed zero VPP SRv6 BSID claims | Yes |
| `standards/rfc/requirements/rfc9252.md`, `docs/features/rfc-status.md` | `./le rfc update` produced zero diff; `RFC 9252: 20 of 25 MUST proven`, `RFC9252-5-3` lists all 5 verified units | Yes |
