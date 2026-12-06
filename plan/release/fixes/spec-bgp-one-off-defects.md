# Spec: BGP one-off defects from the journal

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Umbrella routing the 74 remaining open shipped BGP one-off defects (wire, RIB, FSM, plugin relay, and protocol test/interop proofs) by subsystem door while retiring 58 already-fixed journal rows (33 here, 25 across children 1–3) with HEAD evidence |
| RFC gaps | - |
| Depends | - |
| Phase | split-by-door umbrella |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-06 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Set: this file is the umbrella of `spec-bgp-one-off-defects-<N>-<name>.md`, children 1 to 3, all in `plan/release/fixes/`. Per `ai/META-DECISIONS.md` ("a spec whose edits need many doors is split into narrower child specs"), the 74 open journal rows that survived the 2026-11-26 umbrella audit (33 retired here) and the 2026-12-06 child-spec audits (25 more retired: 6 in Child 1, 12 in Child 2, 7 in Child 3; 58 retired total) are partitioned with zero overlap across three door-scoped child specs (`bgp-engine.md`, `bgp-plugins.md`, `le-tooling.md`). The umbrella edits no code itself, holds the initial 33-row retirement ledger, holds zero `## Owned journal rows` of its own, and closes once all three children close.

## Task

The 2026-10-23 journal sweep gathered 67 BGP one-off defects and later amendments added rows up to 132 owned journal entries spanning BGP engine packages, BGP plugins, MRT, and functional/interop test suites. Audits against HEAD code and git history on 2026-11-26 and 2026-12-06 retired 58 already-fixed rows and partitioned the remaining 74 open rows:

- **33 owned journal rows** (covering 22 whole or partial acceptance criteria, plus AC-62 and the MRT callback type half of AC-24) were retired on 2026-11-26 into `## Existing Mechanisms` and `## Rows found already fixed` below, with exact file, symbol, and commit SHA evidence. All MRT one-off rows (`AC-50`, `AC-58` MRT abbreviated `MP_REACH_NLRI`, `AC-62` ADD-PATH Path ID, and the `AC-24` callback type) landed in `238bdb62e9`, `381e927417`, `4db24861ee`, and `d07e4dc944`, leaving zero open `system-plugins.md` MRT work in this set.
- **25 additional journal rows** were verified already fixed at HEAD on 2026-12-06 during independent design review of the three children and retired into each child's `## Rows found already fixed` with `fixed:` markers in `plan/journal/` (6 in Child 1, 12 in Child 2, 7 in Child 3), bringing total retired rows to **58**.
- **74 open journal rows** remain (`54 + 12 + 8 = 74`; `58 + 74 = 132`) and are split cleanly by subsystem door with zero duplicate AC or journal ownership across three release-fix child specs:
  1. `spec-bgp-one-off-defects-1-bgp-engine` (closed; `ai/doors/bgp-engine.md`, plus `ai/doors/bgp-plugins.md` for lockstep `plugins/rs/server_text.go` in AC-6; 53 rows repaired/retired, 6 retired pre-impl, 1 macOS-only GTSM row moved to `plan/post-release/features/spec-bgp-gtsm-macos.md`)
  2. `spec-bgp-one-off-defects-2-bgp-plugins` (closed; `ai/doors/bgp-plugins.md`; 12 rows repaired and 12 retired)
  3. `spec-bgp-one-off-defects-3-tests-and-interop` (closed; `ai/doors/le-tooling.md`, plus `ai/doors/bgp-engine.md` & `ai/doors/core.md` for the `internal/core/bgp/attribute` unit test; 8 rows repaired and 7 retired)

Standing architectural constraints that every child spec enforces:
1. **Startup, essential-service boot, and per-peer BGP failures (`docs/architecture/core-design.md`, `Design decisions`)**:
   - Essential services (BGP, the RIB, and every BGP filter) hold the boot (2026-11-29) and keep only the management plane running on a mandatory plugin boot failure (2026-11-30; plugin boot-failure recovery itself is post-release per `ai/META-DECISIONS.md`): no child spec starts Ze in service with BGP, the RIB, or a BGP filter left out or pruned.
   - Individual invalid BGP peer definitions (such as an oversized OPEN > 4096 octets or a peer/group name collision) are reported for the affected peers under a declared doctor code while Ze remains in service when the BGP engine runs, and an accepted configuration commit retries corrected peers whose effective definition requires re-establishment (2026-12-01); commit, reload, and `ze config validate` still refuse.
   - The 2026-11-26 "Ze always starts" rows apply to additional services only.
2. **Process-boundary parity (`docs/architecture/plugin/plugin-system.md`, `docs/architecture/api/process-protocol.md`)**: BGP plugin fixes work both internal and forked; transient report-bus issues from forkable plugins use `sdk.Plugin.RaiseIssue` through `issuequeue` rather than direct `internal/core/report` calls, register every code with `diagnostic.Register` and `diagnostic.RegisterEventCode`, and declare emitted EventBus events in both `registry.Registration.Sends` and Stage 1 `sdk.Registration.Sends`.
3. **Wire-visible protocol proofs and test governance**: every wire-visible fix names its interop scenario under `test/interop/scenarios/` (or records an explicit departure); every test expectation or RFC-tag change is judged by `ze-test-judge`; functional plugin/LG tests live under `test/plugin/*.ci`.

## Children

| # | Spec | Subsystem Door | Open Rows | Scope | Status |
|---|------|----------------|-----------|-------|--------|
| 1 | `spec-bgp-one-off-defects-1-bgp-engine` | `ai/doors/bgp-engine.md` (+ `ai/doors/bgp-plugins.md` for `plugins/rs/server_text.go` AC-6) | 0 (53 fixed/retired; 1 macOS-only row moved to `plan/post-release/features/spec-bgp-gtsm-macos.md`) | Reactor, FSM, wire/wireu, BGP config, BGP CLI decode, BGP server/format/textparse, core BGP attributes, lockstep `plugins/rs/server_text.go` (6 retired) | closed |
| 2 | `spec-bgp-one-off-defects-2-bgp-plugins` | `ai/doors/bgp-plugins.md` | 0 (12 fixed) | BGP plugins (`cmd/peer`, `filter_community`, `rib`, `adj_rib_in`, `rr`, `rpki`, `nlri/{ls,mvpn,rtc,vpls,mup,flowspec}`) (12 retired) | closed |
| 3 | `spec-bgp-one-off-defects-3-tests-and-interop` | `ai/doors/le-tooling.md` (+ `bgp-engine.md` / `core.md` for `attribute` unit test) | 0 (8 fixed) | `.ci` functional tests, QEMU/Linux Go fixtures, `test/interop/scenarios/`, `internal/le/interoplab/bgp/`, `standards/rfc/short/` enrollment, `docs/architecture/testing/interop.md` (7 retired) | closed |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, process boundary, public `pkg/` API, compile-out boundaries, and operator message rules
  → Constraint: every child fix must survive running plugins forked, keep compile-out isolation, and produce operator messages naming what failed, why, and the exact fix.
- [ ] `docs/architecture/core-design.md` - component boundaries and `Design decisions` on additional-service start (2026-11-26), essential services holding boot (2026-11-29), mandatory boot failure keeping only the management plane (2026-11-30), and per-peer BGP failures and commit retry (2026-12-01)
  → Constraint: the 2026-11-26 "Ze always starts" rows apply to additional services only; essential services (BGP, RIB, BGP filters) hold the boot and never start in service with an essential service left out or pruned (with plugin boot-failure recovery itself post-release per `ai/META-DECISIONS.md`); individual invalid BGP peer definitions stay unstarted and are reported under a declared doctor code while Ze remains in service when the BGP engine runs, an accepted commit retries corrected peers, and commit, reload, and `ze config validate` still refuse.
- [ ] `plan/journal/README.md` - owned journal row rules and `fixed:` marker format
  → Constraint: every open row belongs to exactly one child spec's `## Owned journal rows` table; retiring a row requires HEAD commit evidence and flipping the row's Fix marker to `fixed: `.

**Key insights:**
- Auditing HEAD before designing and during child-spec judging retired 58 of 132 journal rows (33 here including all MRT defects in `system-plugins.md`, plus 25 across Children 1 to 3 on 2026-12-06), leaving 74 open rows split cleanly across three door-scoped child specs with zero cross-door sprawl.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/message/rfc7606.go` (`validateAttributeFlags`) - delegates to `attribute.AttributeCode.FlagsConflict` (`c6f6672895`), covering all registered attributes including `0xC0` AIGP discard (`rfc7311_aigp_test.go`).
- [ ] `internal/component/bgp/fsm/fsm.go` (`handleOpenSent`, `handleOpenConfirm`, `handleEstablished`) - ignores Start events with no state or counter change (`42bdb05df3`), and recovers panicking FSM callbacks (`898caba3f6`).
- [ ] `internal/component/bgp/reactor/session_hold_expiry.go`, `session_write.go`, `peer_bfd.go`, `session_open_as.go`, `session_handlers.go`, `reactor_notify.go`, `forward_pool.go`, `peer_initial_sync_test.go`, `rfc8654_directional_session_test.go` - verified HEAD fixes for AC-2, AC-14, AC-19, AC-24 (callback type), AC-35, AC-40, AC-57, `validateOpenPeerAS`, `takeOverflowReleased`, `delay_open_test`, and `reactor_connection` clock.
- [ ] `internal/component/bgp/config/routeattr.go` (`parseRawAttributeInto`) - refuses duplicate generic and typed attributes per RFC 4271 Section 6.3 (`6399061087`).
- [ ] `internal/component/bgp/plugins/rib/rib_replay.go` (`resendRoutesWithCursor`), `storage/attrparse.go`, `plugins/adj_rib_in/rib.go` (`handleReceived`), `plugins/rpki/rtr_cache_restart_test.go`, `internal/component/bgp/server/events.go` (`procRequiresPeerUpBarrier`) - verified HEAD fixes for AC-6, AC-7 storage/rebuilds, AC-59, AC-60, and the RPKI restart test race.
- [ ] `internal/plugins/mrt/dump.go`, `component.go` - verified HEAD fixes for AC-50, AC-58 (MRT abbreviated `MP_REACH_NLRI`), AC-62 (ADD-PATH Path ID), and AC-24 (callback type).
- [ ] `internal/core/network/md5_freebsd.go` - verified `TCPMD5Supported()` returns `false` on FreeBSD (`2cfa63332e`).

**Behavior to preserve:**
- Every already-fixed mechanism retired in `## Existing Mechanisms` stays green and is never regressed by child-spec work.

**Behavior to change:**
- None in the umbrella itself; all remaining behavior repairs are owned by Children 1 to 3.

## Existing Mechanisms (MANDATORY)

Every defect retired at HEAD is recorded here with exact symbol and commit evidence so no child spec duplicates solved work:

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Registry-derived attribute flag validation & AIGP discard (AC-8, AC-17) | `internal/component/bgp/message/rfc7606.go` `validateAttributeFlags`; `internal/core/bgp/attribute/flags_spec.go` `FlagsConflict`; `internal/component/bgp/message/rfc7311_aigp_test.go` `TestRFC7606AIGPTransitiveIsDiscarded` | Validates every registered attribute code from its registration metadata and discards `0xC0` AIGP (`c6f6672895`) | Does not apply: AC-8 and AC-17 retired as already fixed at HEAD |
| FSM Start-event ignore & callback panic recovery (AC-9, AC-23 part 2) | `internal/component/bgp/fsm/fsm.go` `handleOpenSent`, `handleOpenConfirm`, `handleEstablished`, `FSM.Event` | Ignores Start events in OpenSent/OpenConfirm/Established (`42bdb05df3`) and recovers panicking callbacks without crashing the daemon (`898caba3f6`) | Does not apply: AC-9 and FSM panic half of AC-23 retired as already fixed at HEAD |
| Hold and Send-Hold timer lock-free expiry (AC-2) | `internal/component/bgp/reactor/session_hold_expiry.go` `holdTimerExpiredLocked`; `session_write.go` `sendHoldTimerExpired`; `rfc9687_rib_release_test.go` `TestRFC9687Event29ReleasesTheLivePeersRIB` | Fires `FSM.Event` without `Session.mu` held (`1c6795e9e4`, `51aa251107`, `86b381c3b4`) | Does not apply: AC-2 retired as already fixed at HEAD |
| Non-waiting BFD client release (AC-14) | `internal/component/bgp/reactor/peer_bfd.go` `stopBFDClient`, `releaseBFDClient`, `awaitBFDRelease` | Separates non-waiting release from subscriber join so a BFD Down callback cannot wait on itself (`9886507d51`) | Does not apply: AC-14 retired as already fixed at HEAD |
| Refused resend accounting (AC-6) | `internal/component/bgp/plugins/rib/rib_replay.go` `RIBManager.resendRoutesWithCursor` | Returns `(resent, refused int)` and counts refused commands into `refused`, never `resent` (`b561f1c5e1`) | Does not apply: AC-6 retired as already fixed at HEAD |
| Partial bit preservation in RIB storage, AS4 conversion, community rebuilds, and Prefix-SID cleanup (AC-7 phases 1-4) | `internal/component/bgp/plugins/rib/storage/attrparse.go` (`c0fad815db`); `wireu/aspath_collapse.go` & `aspath_transcode.go` (`30d31d0b49`); `plugins/filter_community/handler.go` (`313de90fee`); `reactor/filter_delta_handlers.go` & `forward_prefix_sid.go` (`6c22530c23`) | Preserves received Partial bits across storage, AS4 width conversion, community rebuilds, and Prefix-SID cleanup | Extends in Child 1: remaining typed `Flags()` / peer-visible end-to-end wire proof moves to Child 1 |
| Labeled withdrawal 0x800000 framing across walks (AC-19) | `session_prefix.go` `forEachPrefixEntry`, `server/codec.go` `decodeMPNLRIs`, `nlritype.go` `Retain`, `plugins/nlri/{vpn,labeled}` `DecodeNLRIHex`, `rib_validation.go` `reconcileReceivedNLRIs`, `rib_recovery.go` `recoverySentNLRI` | Every withdrawn walk takes explicit withdrawal framing (`445c5e3f97`, `691bd048e9`, `af69577952`) | Does not apply: AC-19 retired as already fixed at HEAD |
| MRT TABLE_DUMP_V2 SAFI, abbreviated MP_REACH_NLRI, ADD-PATH Path ID, and peer callback type (AC-50, AC-58 MRT, AC-62, AC-24 callback) | `internal/plugins/mrt/dump.go` `writeTableDumpV2` (`381e927417`, `4db24861ee`, `d07e4dc944`); `internal/component/bgp/reactor/reactor_notify.go` `callbackAdapter.OnPeerEstablished` (`238bdb62e9`) | Emits `RIB_GENERIC` / `RIB_GENERIC_ADDPATH`, abbreviates `MP_REACH_NLRI` per RFC 6396 §4.3.4, carries 4-octet ADD-PATH Path ID via `OnRouteAddPath`, and adapts `*Peer` to `*plugin.PeerInfo` | Does not apply: all MRT defects retired as already fixed at HEAD |
| Adj-RIB-In complex-family JSON ingest & peer-up barrier registration identity (AC-59, AC-60) | `internal/component/bgp/plugins/adj_rib_in/rib.go` `handleReceived` (`b60d8b92a5`, `44411d90c3`); `internal/component/bgp/server/events.go` `procRequiresPeerUpBarrier` (`9779726169`) | Routes non-simple families through `installComplexNLRIsWithFilter` preserving RD per NLRI; resolves peer-up barrier via `proc.RegistrationName()` | Does not apply: AC-59 and AC-60 retired as already fixed at HEAD |
| Duplicate raw attribute refusal, RFC 8654 asymmetric receive limit, RFC 7313 unknown subtype ignore, no-family EOR, initial-sync hold removal, ordinary selected-route egress, FreeBSD MD5 check, superseded route store deletion, legacy FlowSpec reader deletion, and reactor hygiene fixes (AC-1a, AC-23c, AC-34 FreeBSD, AC-35, AC-39, AC-40, AC-43b/c, AC-55, plus 6 unnumbered rows) | `config/routeattr.go` `parseRawAttributeInto` (`6399061087`); `rfc8654_directional_session_test.go` (`a936e853c7`, `737e5494f6`); `session_handlers.go` `screenRouteRefresh` (`d7bccb81ed`); `peer_initial_sync_test.go` `TestInitialSyncEORSentWhenNeitherSideDeclaredAFamily` (`df44d8d279`); `peer_initial_sync.go` (`9c93f82bb4`); `a27a951239`; `5682b2c17c`; `md5_freebsd.go` (`2cfa63332e`); `1ba6055caf`; `1b1b36cb5f`; `ca7f979d74`; `c8a7d38c3f`; `7825b5ec49`; `d4737dfa1b`; `86b381c3b4`; `3917f8277d` | Each defect is repaired and covered at HEAD | Does not apply: all retired with commit evidence in `## Rows found already fixed` |
| Journal ownership and door-scoped spec sets | `internal/le/spec/journal/owner.go` `UnownedOpenRows`; `internal/le/spec/status/specset.go` `GroupSets` | Tracks open journal rows across all specs and groups bare umbrella stems with numbered children | Extends: splits the remaining 74 open rows cleanly across Children 1 to 3 (`54 + 12 + 8`) with zero duplicate ownership, alongside 58 retired rows (33 here, 25 in Children 1 to 3) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Every plugin, ours included, runs either internal (a goroutine in the daemon) or external (a forked subprocess that talks only over TLS and RPC). The SDK hides which. Code that only works internal is broken." | agrees | Every child spec preserves process-boundary parity; no child adds direct cross-process calls into daemon state. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-26 owner ruling (additional services only, narrowed by 2026-11-29) | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started" | agrees | Applies to additional services only (as narrowed by the 2026-11-29 row); no child spec exits `ze start` over an additional-service failure, and reload remains refused on invalid config. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-29 owner ruling (essential services hold boot) | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | Children 1 to 3 never start Ze in service with BGP, the RIB, or any BGP filter left out or pruned when its boot configuration fails. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-30 owner ruling (mandatory plugin boot failure) | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | No child spec enters service or leaves non-management plugins running on a mandatory plugin boot failure; plugin boot-failure recovery itself is post-release per `ai/META-DECISIONS.md`, so no child adds first-release recovery work. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-01 owner ruling (per-peer BGP failures stay in service) | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Children 1 to 3 treat individual invalid BGP peer definitions (such as oversized OPEN > 4096 or peer/group name collision) as peer-level failures reported under a declared doctor code while Ze remains in service when the BGP engine runs; commit, reload, and `ze config validate` still refuse. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-01 owner ruling (accepted commit retries corrected peers) | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment, including a neighbour held at startup whose configuration was corrected." | agrees | Children 1 to 3 preserve live-commit retry for corrected BGP neighbours held at startup without restarting unrelated established peers. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- No runtime code is edited by this umbrella; each child spec traces its own entry points (BGP wire/session/config in Child 1, BGP plugin RPC/bus/command rails in Child 2, functional/interop test harness in Child 3).

### Transformation Path
1. Audit every owned journal row and acceptance criterion against HEAD.
2. Retire already-fixed rows into `## Existing Mechanisms` and `## Rows found already fixed` with exact file, symbol, and commit SHA evidence, flipping their Fix marker in `plan/journal/` to `fixed: `.
3. Route each remaining open defect and journal row to the single child spec matching its subsystem door.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Umbrella ↔ Child specs 1–3 | Disjoint `## Owned journal rows` tables and `## Work Not Done` cross-links | Yes |

### Changed-Wire Census

**Search evidence:** No runtime or wire code is modified by this umbrella (`## Files to Modify` and `## Files to Create` are empty). Every wire-visible change and its paired writer/reader census is owned by Child 1 (`spec-bgp-one-off-defects-1-bgp-engine`, closed) and Child 2 (`spec-bgp-one-off-defects-2-bgp-plugins`, closed).

### Integration Points
- `spec-bgp-one-off-defects-1-bgp-engine` - Closed BGP engine defects (`ai/doors/bgp-engine.md`).
- `spec-bgp-one-off-defects-2-bgp-plugins` - Closed BGP plugin defects (`ai/doors/bgp-plugins.md`).
- `spec-bgp-one-off-defects-3-tests-and-interop` - Closed functional tests, interop scenarios, and RFC short enrollment (`ai/doors/le-tooling.md`).
- `spec-rfc2545-readvertise-on-condition-flip` - Closed sibling release fix that delivered RFC 2545 condition-flip re-advertisement (the re-advertisement half of historical AC-10).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Umbrella changes no code; each child stays within its declared subsystem door(s) |
| No unintended coupling (components stay isolated) | Yes | Three child specs split cleanly across `bgp-engine.md`, `bgp-plugins.md`, and `le-tooling.md` |
| No duplicated functionality (extends existing, does not recreate) | Yes | 58 already-fixed rows retired into `## Existing Mechanisms` / `## Rows found already fixed` (33 here, 25 across Children 1 to 3) rather than re-implemented |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Child 1 preserves pooled buffer-first encoding on every wire fix |
| Registration over hardcoding, outbound | Yes | Child 1 and Child 2 preserve registry-driven dispatch and doctor code registration |
| Registration over hardcoding, inbound | Yes | No central switch or hardcoded list added by any child spec |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | All 58 retired rows (33 here, 25 across Children 1 to 3) are genuinely repaired at HEAD and need no further product edit | Verified against HEAD source files and git commits on 2026-11-26 and 2026-12-06 | Re-open the specific row in its door-scoped child spec | Source inspection and commit log review (`c6f6672895`, `42bdb05df3`, `1c6795e9e4`, `9886507d51`, `b561f1c5e1`, `445c5e3f97`, `381e927417`, `4db24861ee`, `d07e4dc944`, `238bdb62e9`, `b60d8b92a5`, `9779726169`, `6399061087`, `2cfa63332e`, and Children 1–3 audits) | confirmed |
| A-2 | The 74 open journal rows partition cleanly with zero overlap across Children 1 to 3 | Verified across all 132 original rows (`33 + 25` retired + `54 + 12 + 8` open `= 132`) | Any misrouted row moves cleanly to its true door child | `UnownedOpenRows` check on Children 1–3 closure commits (`c7ada0d4b1`, `587e795550`, `2d77c3d097`) and `git grep` over `plan/journal/` showing 0 unfixed rows | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | An open row in Child 1 or Child 2 turns out to be already fixed when its red test is written | Red-first test passes immediately at HEAD | Move the row to that child's `## Existing Mechanisms` / `## Rows found already fixed` with HEAD commit evidence and flip its journal Fix marker to `fixed: ` |
| R-2 | Child 1 `peerOnLink` work overlaps with `spec-rfc2545-readvertise-on-condition-flip.md` | Both touch `internal/component/bgp/reactor/link_scope.go` | Child 1 restricts its scope to the receiving-interface scope guard (`peerOnLink`) and leaves condition-flip re-advertisement to `spec-rfc2545-readvertise-on-condition-flip.md` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Only spec routing or journal ownership accounting; umbrella modifies no runtime code |
| How is it reverted? | Single commit revert of the spec and journal-marker updates |
| Who else touches this path? | `spec-rfc2545-readvertise-on-condition-flip.md`, `spec-bgp-ls-receiver-accept-and-limit-controls.md`, `spec-doctor-coverage-6-bgp-engine` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Spec set discovery and journal ownership | → | `specset.GroupSets` and `specjournal.UnownedOpenRows` | `./le spec design check spec plan/release/fixes/spec-bgp-one-off-defects.md` and per-child wiring tests in Children 1 to 3 |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-U1 | All three child specs (`1-bgp-engine`, `2-bgp-plugins`, `3-tests-and-interop`) complete and close | Every one of the 74 remaining open BGP one-off journal rows (54 in Child 1, 12 in Child 2, 8 in Child 3) is repaired with red-first evidence or retired with HEAD proof, and all three child specs are closed | None: every owned row must reach a verified `fixed:` state before this umbrella closes |
| AC-U2 | Cross-spec journal ownership check runs across the umbrella and all three children | Every open journal row from the original 132-row table is owned by exactly one child spec with zero duplicate rows and zero unowned open rows | The 58 retired rows (33 in this umbrella and 25 across Children 1 to 3) are marked `fixed:` in `plan/journal/` and recorded in `## Rows found already fixed`, so they need no open owner |
| AC-U3 | Sibling overlap with `spec-rfc2545-readvertise-on-condition-flip.md` | Condition-flip re-advertisement stays owned by `spec-rfc2545-readvertise-on-condition-flip.md` while Child 1 owns `peerOnLink` receiving-interface scope without duplicating work | Sibling spec owns re-advertisement so neither spec duplicates `reactor_readvertise.go` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| Child 1 unit tests | `spec-bgp-one-off-defects-1-bgp-engine` (closed) | All BGP engine defects | Done |
| Child 2 unit tests | `spec-bgp-one-off-defects-2-bgp-plugins` (closed) | All BGP plugin defects | Done |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| Child 1–3 `.ci` functional tests | `test/plugin/*.ci`, `test/parse/*.ci`, `test/encode/*.ci` | End-to-end daemon, plugin, and config behavior | Done |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| Child 1 and Child 3 interop scenarios | `test/interop/scenarios/` | FRR / GoBGP / BIRD | Wire-visible BGP compliance across real peers | Done |

## Files to Modify
- None (umbrella routes work to Children 1 to 3 and holds the retirement ledger).

## Files to Create
- None (Children 1 to 3 are sibling specs listed under `## Children`).

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | Umbrella changes no code; tracked per child |
| YANG validation constraints | N-A | Umbrella changes no code; tracked per child |
| YANG custom validators | N-A | Umbrella changes no code; tracked per child |
| CLI commands/flags | N-A | Umbrella changes no code; tracked per child |
| CLI grammar (keyword before value) | N-A | Umbrella changes no code; tracked per child |
| Editor autocomplete | N-A | Umbrella changes no code; tracked per child |
| Functional test for new RPC/API | N-A | Umbrella changes no code; tracked per child |
| Pipe completeness | N-A | Umbrella changes no code; tracked per child |
| Env var registration | N-A | Umbrella changes no code; tracked per child |
| Doctor check for runtime dependencies | N-A | Umbrella changes no code; tracked per child |
| Doctor code per problem class | N-A | Umbrella changes no code; tracked per child |
| Prometheus counters/metrics | N-A | Umbrella changes no code; tracked per child |
| BGP family surface (new SAFI / capability / attribute) | N-A | Umbrella changes no code; tracked per child |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Bug-fix umbrella only |
| 2 | Config syntax changed? | No | Umbrella edits no config |
| 3 | CLI command added/changed? | No | Umbrella edits no CLI |
| 4 | API/RPC added/changed? | No | Umbrella edits no RPCs |
| 5 | Plugin added/changed? | No | Umbrella edits no plugins |
| 6 | Has a user guide page? | No | Tracked per child |
| 7 | Wire format changed? | No | Tracked per child |
| 8 | Plugin SDK/protocol changed? | No | Tracked per child |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | Tracked in Child 1 and Child 3 (`standards/rfc/short/`) |
| 10 | Test infrastructure changed? | No | Tracked in Child 3 |
| 11 | Affects daemon comparison? | No | No daemon comparison change |
| 12 | Internal architecture changed? | No | Tracked per child |
| 13 | Route metadata keys added/changed? | No | No new metadata keys |
| 14 | Prometheus counters added/changed? | No | Tracked per child |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Tracked in Child 2 |
| 16 | Any changed source file referenced by existing doc source anchors? | No | Umbrella modifies no source files (`./le spec citation anchors spec plan/release/fixes/spec-bgp-one-off-defects.md` exits 0) |
| 17 | Existing docs show config/CLI/API examples for this area? | No | Tracked per child |

## Design presentation

### What changes

This umbrella retires 33 already-fixed BGP journal rows (including all MRT one-off defects and 22 whole or partial acceptance criteria verified at HEAD) into `## Existing Mechanisms` and `## Rows found already fixed`, while 2026-12-06 child-spec audits retired 25 additional rows (6 in Child 1, 12 in Child 2, 7 in Child 3; 58 retired total) and partitioned the remaining 74 open rows cleanly by subsystem door into three focused release-fix child specs: BGP engine (`1-bgp-engine`, 54 open), BGP plugins (`2-bgp-plugins`, 12 open), and BGP tests/interop/RFC enrollment (`3-tests-and-interop`, 8 open). Operators see no direct change from the umbrella itself; each child delivers its door's fixes independently.

### Before and after

1. **Multi-door spec gating before:** editing `plan/release/fixes/spec-bgp-one-off-defects.md` required loading five unrelated doors (`bgp-engine.md`, `bgp-plugins.md`, `system-plugins.md`, `commands-cli.md`, `le-tooling.md`) and re-auditing 58 already-fixed defects alongside 74 open ones. **After:** the umbrella edits no code and holds the initial 33-row retirement ledger; each child holds its own retired rows and scopes open edits to its declared subsystem door(s) (`bgp-engine.md` plus lockstep `plugins/rs/server_text.go` in Child 1; `bgp-plugins.md` in Child 2; `le-tooling.md` plus the `internal/core/bgp/attribute` `RFC2545-3-2` unit test in Child 3), with zero duplicate journal or AC ownership.
2. **MRT and retired RFC/engine defects before:** `AC-2`, `AC-6`, `AC-8`, `AC-9`, `AC-14`, `AC-17`, `AC-19`, `AC-35`, `AC-39`, `AC-40`, `AC-50`, `AC-55`, `AC-57`, `AC-58` (MRT), `AC-59`, `AC-60`, `AC-62`, 6 unnumbered journal rows, and 25 additional rows verified fixed across Children 1 to 3 appeared open in the spec despite already landing on `main`. **After:** every retired defect is documented with exact file, symbol, and commit SHA evidence, and its `plan/journal/` Fix marker is `fixed: `.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep all 74 open rows in one monolithic spec | Violates `ai/META-DECISIONS.md` ("a spec whose edits need many doors is split into narrower child specs") and forces every implementation session to load three unrelated doors |
| Split into one spec per individual defect (70+ micro-specs) | Violates `ai/META-DECISIONS.md` ("The number of specs is kept as low as the work allows"); one child per subsystem door matches `spec-dropped-error-0-umbrella` |
| Leave the 58 already-fixed rows (33 umbrella, 25 child) in `## Owned journal rows` | Keeps solved defects in release-fix scope and wastes implementation time rediscovering landed commits |

### Documents departed from

none

### Choices for Thomas

none

## Implementation Steps

1. Implement and close `spec-bgp-one-off-defects-1-bgp-engine` (`ai/doors/bgp-engine.md`) — closed.
2. Implement and close `spec-bgp-one-off-defects-2-bgp-plugins` (`ai/doors/bgp-plugins.md`) — closed.
3. Implement and close `spec-bgp-one-off-defects-3-tests-and-interop` (`ai/doors/le-tooling.md`) — closed.
4. Close this umbrella once all three child specs have closed.

## Work Not Done

All 74 remaining open rows from the original 132-row table (after 33 retired here and 25 retired across Children 1 to 3) were routed to these sibling/child specs (zero work left unowned; all three children and sibling are now closed):

- `spec-bgp-one-off-defects-1-bgp-engine` - Closed (`9481f841d0` / `c7ada0d4b1`); 53 BGP engine journal rows repaired/retired and 6 retired pre-impl across reactor, FSM, wire/wireu, BGP config, CLI decode, format/textparse, core BGP attributes, and lockstep `plugins/rs/server_text.go`; 1 post-release macOS-only GTSM row transferred to `plan/post-release/features/spec-bgp-gtsm-macos.md`.
- `spec-bgp-one-off-defects-2-bgp-plugins` - Closed (`144b6fc077` / `587e795550`); 12 BGP plugin journal rows repaired and 12 retired across `cmd/peer`, `filter_community`, `rib`, `adj_rib_in`, `rr`, `rpki`, and `nlri/{ls,mvpn,rtc,vpls,mup,flowspec}`.
- `spec-bgp-one-off-defects-3-tests-and-interop` - Closed (`e20b710b06`, `eda1c12f5a`, `afd8655ff2` / `2d77c3d097`); 8 test/fixture/interop/RFC-short journal rows repaired and 7 retired (`RFC2545-3-2` unit proof & `new-v6.ci`, `draft-simpson-idr-flowspec-redirect-02` enrollment, Prefix-SID FRR peer difference in `interop.md`, multihop link-local idempotent route setup, `plugin/rfc2545-joint-subnet-frr` QEMU fixture, `bgp-labeled-withdraw-compatibility-frr` OPENSENT 5/0, `rpki-decorator-merge.ci`, and promoted `rib-rail-two-octet-source.ci`).
- `spec-rfc2545-readvertise-on-condition-flip` - Closed (`33957b8f1b` / `3ddb24bfec`) sibling release fix for RFC 2545 condition-flip re-advertisement (`refreshPeerLinkScopes` re-advertise half of historical AC-10).

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| macOS-only GTSM socket-option row (1 of Child 1's 54 rows) | Production is Linux; non-Linux defects wait until post-release (`ai/META-DECISIONS.md`), transferred when Child 1 closed (`9481f841d0`) | `plan/post-release/features/spec-bgp-gtsm-macos.md` |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Rows found already fixed

| Class file | Date | Surface | Evidence |
|------------|------|---------|----------|
| `test-asserts-superseded-behaviour` | 2026-10-30 | reactor RS tests lack the fast-path receive grant | `c8a7d38c3f` (already `fixed:` in journal) |
| `guard-added-to-one-half-of-a-pair` | 2026-10-03 | `reconcileReceivedNLRIs` | HEAD `internal/component/bgp/plugins/rib/rib_validation.go` uses `nlrisplit.SplitWithdrawn` (already `fixed:` in journal) |
| `grace-bound-hides-a-missing-signal` | 2026-08-15 | initial-sync hold waits for a ready only bgp-rib sends (AC-55) | `9c93f82bb4` removed `apiSyncTimeout` wait (already `fixed:` in journal) |
| `unwired-feature` | 2026-08-17 | normal selected-route egress (AC-43 part 2) | `a27a951239` ordinary `bgp-rib` selected-route dissemination (already `fixed:` in journal) |
| `test-reads-producer-state-unlocked` | 2026-10-30 | rpki cache-restart test races `cacheGroup.load` | `ca7f979d74` (`internal/component/bgp/plugins/rpki/rtr_cache_restart_test.go`) |
| `assertion-reads-state-the-scheduler-owns` | 2026-10-27 | `TestRFC4271DelayOpenBothSidesHold` closed-pipe deadline | `7825b5ec49` (`internal/component/bgp/reactor/delay_open_test.go`) |
| `clock-bypass` | 2026-10-27 | `reactor_connection.go` forward write deadline | `d4737dfa1b` (`internal/component/bgp/reactor/reactor_connection.go`) |
| `guard-keyed-on-a-field-its-consumer-ignores` | 2026-10-26 | `validateOpenPeerAS` reads ASN4 capability with `asn4 disable` | `86b381c3b4` (`internal/component/bgp/reactor/session_open_as.go` passes `!settings.DisableASN4`) |
| `bulk-rename-corruption` | 2026-09-13 | `flowspec_legacy_test.go` (AC-1 part 1) | `1b1b36cb5f` deleted the legacy flow route reader and test |
| `callback-reenters-held-lock` | 2026-10-22 | BGP hold/send-hold timer callbacks (AC-2) | `1c6795e9e4`, `51aa251107`, `86b381c3b4` (`session_hold_expiry.go`, `session_write.go`, `rfc9687_rib_release_test.go`) |
| `counter-counts-the-wrong-packets` | 2026-10-13 | `resendRoutesWithCursor` (AC-6) | `b561f1c5e1` (`internal/component/bgp/plugins/rib/rib_replay.go` returns `(resent, refused int)`) |
| `derived-flags-overwrite-what-the-wire-carried` | 2026-09-20 | `validateAttributeFlags` (AC-8) | `c6f6672895` (`internal/component/bgp/message/rfc7606.go` delegates to `FlagsConflict` in `internal/core/bgp/attribute/flags_spec.go`) |
| `error-answered-with-another-errors-code` | 2026-10-05 | `handleOpenSent` (AC-9) | `42bdb05df3` (`internal/component/bgp/fsm/fsm.go` ignores Start events in OpenSent, OpenConfirm, Established) |
| `goroutine-waits-on-its-own-exit` | 2026-10-13 | `Peer.stopBFDClient` (AC-14) | `9886507d51` (`internal/component/bgp/reactor/peer_bfd.go` splits `releaseBFDClient` from `awaitBFDRelease`) |
| `guard-added-to-one-half-of-a-pair` | 2026-09-05 | AIGP receive, `rfc7606.go` (AC-17) | `c6f6672895` (`internal/component/bgp/message/rfc7311_aigp_test.go` `TestRFC7606AIGPTransitiveIsDiscarded`) |
| `guard-added-to-one-half-of-a-pair` | 2026-10-03 | `forEachPrefixEntry` (AC-19) | `445c5e3f97`, `af69577952` (`session_prefix.go` passes `!sec.announce`) |
| `guard-added-to-one-half-of-a-pair` | 2026-10-03 | `decodeMPNLRIs` (AC-19) | `445c5e3f97` (`server/codec.go` passes `true` for `WithdrawnBytes`) |
| `guard-added-to-one-half-of-a-pair` | 2026-10-03 | `nlritype.Retain` (AC-19) | `691bd048e9` (`internal/core/bgp/nlri/nlritype/nlritype.go` takes `announce bool`) |
| `guard-added-to-one-half-of-a-pair` | 2026-10-03 | `DecodeNLRIHex` (AC-19) | `445c5e3f97` (`plugins/nlri/{vpn,labeled}` `DecodeNLRIHex` takes `withdraw bool`) |
| `paraphrase-becomes-the-authority` | 2026-10-13 | `recoverySentNLRI` (AC-19) | `445c5e3f97` (`internal/component/bgp/plugins/rib/rib_recovery.go`) |
| `refcount-released-outside-the-lock` | 2026-08-18 | rib route store `releaseRoute` (AC-23 part 3) | `aae53cb1b8` fixed under lock; `1ba6055caf` deleted the superseded store |
| `declared-format-contradicts-payload` | 2026-10-07 | MRT `writeTableDumpV2` ignores SAFI (AC-50) | `381e927417`, `4db24861ee` (`internal/plugins/mrt/dump.go` uses `TDV2RIBGeneric`/`TDV2RIBGenericAP`) |
| `declared-format-contradicts-payload` | 2026-10-30 | MRT TABLE_DUMP_V2 RIB entry carries MP_REACH_NLRI unabbreviated (AC-58 MRT) | `4db24861ee` (`internal/plugins/mrt/dump.go` abbreviates code 14 per RFC 6396 §4.3.4) |
| `green-that-could-not-have-been-red` | 2026-08-31 | `handleRouteRefresh` unknown subtype not ignored (AC-57) | `d7bccb81ed` (`session_handlers.go` `screenRouteRefresh` ignores unknown subtypes via `routeRefreshSubtypeUnknown`) |
| `silent-fall-through` | 2026-09-01 | `setTCPMD5Sig` FreeBSD (AC-34 FreeBSD) | `2cfa63332e` (`internal/core/network/md5_freebsd.go` `TCPMD5Supported()` returns `false`) |
| `silent-fall-through` | 2026-08-16 | peer with no `family` block (AC-35) | `df44d8d279` (`peer_initial_sync_test.go` `TestInitialSyncEORSentWhenNeitherSideDeclaredAFamily`) |
| `unguarded-goroutine-kills-the-process` | 2026-10-01 | bgp fsm callback panic (AC-23 part 2) | `898caba3f6` (`internal/component/bgp/fsm/fsm.go`) |
| `wire-carries-both-arms-of-an-either-or` | 2026-10-18 | `parseRawAttribute` (AC-39) | `6399061087` (`internal/component/bgp/config/routeattr.go` `parseRawAttributeInto`) |
| `green-that-could-not-have-been-red` | 2026-10-05 | RFC8654-6-1 asymmetric receive limit (AC-40) | `a936e853c7`, `737e5494f6` (`internal/component/bgp/reactor/rfc8654_directional_session_test.go`) |
| `unwired-feature` | 2026-09-07 | `interface-event-reactions.md` cease subcode 6 paragraph (AC-43 part 3) | `5682b2c17c` removed the stale paragraph from `docs/architecture/bgp/interface-event-reactions.md` |
| `parked-work-returns-out-of-order` | 2026-11-13 | forward pool `takeOverflowReleased` | `3917f8277d` (`internal/component/bgp/reactor/forward_pool.go`) |
| `declared-format-contradicts-payload` | 2026-10-20 | AC-59: adj-rib-in `handleReceived` VPN NLRI RD | `b60d8b92a5`, `44411d90c3` (`internal/component/bgp/plugins/adj_rib_in/rib.go` `installComplexNLRIsWithFilter`) |
| `gate-excludes-part-of-its-population` | 2026-09-02 | AC-60: `countPeerUpBarrier` by registration name | `9779726169` (`internal/component/bgp/server/events.go` `procRequiresPeerUpBarrier`) |
| (no journal row; AC-62) | 2026-11-14 | MRT TABLE_DUMP_V2 ADD-PATH Path Identifier | `d07e4dc944`, `4db24861ee` (`internal/plugins/mrt/dump.go` `OnRouteAddPath`) |
| (no journal row; AC-24 part 2) | 2026-10-13 | MRT `onPeerEstablished` / `onPeerClosed` callback type | `238bdb62e9` (`internal/component/bgp/reactor/reactor_notify.go` `callbackAdapter`) |

---

## Implementation Summary

### What Was Implemented
- Umbrella routing spec modified zero runtime Go, YANG, CLI, API, or config files; it retired 33 already-fixed BGP/MRT journal rows with HEAD file, symbol, and commit SHA evidence and partitioned the remaining 74 open rows across three door-scoped child specs plus the independent RFC 2545 re-advertise sibling, all of which are now closed in git history:
  - Child 1 (`spec-bgp-one-off-defects-1-bgp-engine`): closed in `9481f841d0` / `c7ada0d4b1` (53 rows fixed/retired, 6 retired pre-impl, 1 macOS-only GTSM row transferred to `plan/post-release/features/spec-bgp-gtsm-macos.md`; operator news published in `website/changes/fragments/bgp-one-off-defects-1-bgp-engine.md`).
  - Child 2 (`spec-bgp-one-off-defects-2-bgp-plugins`): closed in `144b6fc077` / `587e795550` (12 rows fixed, 12 retired; operator news published in `website/changes/fragments/bgp-one-off-defects-2-bgp-plugins.md`).
  - Child 3 (`spec-bgp-one-off-defects-3-tests-and-interop`): impl `e20b710b06` (+ `eda1c12f5a`), closed in `afd8655ff2` / `2d77c3d097` (8 rows fixed, 7 retired).
  - Sibling (`spec-rfc2545-readvertise-on-condition-flip`): closed in `33957b8f1b` / `3ddb24bfec`.
- Cleared all tracked external work-folder citations of `plan/release/fixes/spec-bgp-one-off-defects.md` in `plan/post-release/engineering/tooling-one-off-evidence.md`, `plan/post-release/features/spec-bgp-ls-receiver-accept-and-limit-controls.md`, and `plan/release/fixes/spec-typed-identity-keys.md` ahead of umbrella removal.

### Bugs Found/Fixed
- None in the umbrella itself; all product, plugin, test, fixture, and interop defects were fixed and verified inside Children 1–3 and the sibling spec.

### Documentation Updates
- None in `docs/` (umbrella modifies zero product source files; `bin/le-child1-ci/le spec citation anchors spec plan/release/fixes/spec-bgp-one-off-defects.md` exits 0 with zero anchored pages; RFC/doc updates landed in Children 1–3).
- Updated tracked `plan/` citers (`plan/post-release/engineering/tooling-one-off-evidence.md`, `plan/post-release/features/spec-bgp-ls-receiver-accept-and-limit-controls.md`, `plan/release/fixes/spec-typed-identity-keys.md`) to restate bare stem `spec-bgp-one-off-defects` (closed).
- `bin/le-child1-ci/le doc check all`: 0 findings on umbrella or citer edits (2 pre-existing unrelated drift issues in `docs/guide/dataplane-features.md` and `internal/component/doctor/doctor_checks.go` from concurrent sessions; 3183 digest anchors resolve).

### Deviations from Plan
- One macOS-only GTSM row in Child 1 was transferred to `plan/post-release/features/spec-bgp-gtsm-macos.md` upon Child 1 closure (`9481f841d0`) per `ai/META-DECISIONS.md` (production is Linux; non-Linux defects wait until post-release).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Retire 33 already-fixed BGP/MRT rows with HEAD evidence | Done | `plan/release/fixes/spec-bgp-one-off-defects.md` (`## Existing Mechanisms`, `## Rows found already fixed`) | All 33 rows verified at HEAD and `fixed:` in `plan/journal/` |
| Partition remaining 74 open rows across 3 door-scoped children (25 more retired during child audits) | Done | `c7ada0d4b1`, `587e795550`, `2d77c3d097` | Disjoint partition (`54 + 12 + 8 = 74`), 0 overlap, all 3 children closed |
| Keep umbrella `## Owned journal rows` empty and close after children close | Done | `plan/release/fixes/spec-bgp-one-off-defects.md` (`## Owned journal rows`) | 0 open rows in umbrella; 0 unfixed `spec-bgp-one-off-defects` rows in `plan/journal/` |
| Clear all external tracked work-folder citations before spec removal | Done | `plan/post-release/engineering/tooling-one-off-evidence.md`, `plan/post-release/features/spec-bgp-ls-receiver-accept-and-limit-controls.md`, `plan/release/fixes/spec-typed-identity-keys.md` | `git grep` over `plan/release/ plan/post-release/ docs/ internal/ cmd/ pkg/` shows only self-references |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-U1 | Done | `c7ada0d4b1`, `587e795550`, `2d77c3d097`, `ls -la plan/release/fixes/spec-bgp-one-off-defects*` | All 3 children absent from `plan/release/fixes/` and closed in git history; 73 rows repaired/retired + 1 macOS-only GTSM row transferred to `plan/post-release/features/spec-bgp-gtsm-macos.md` |
| AC-U2 | Done | `git grep -n "spec-bgp-one-off-defects" -- plan/journal/ \| grep -v "fixed:"` (0 hits) | All 132 original rows accounted for (`33 + 25` retired + `54 + 12 + 8` child-owned); 0 duplicate or unowned open rows |
| AC-U3 | Done | `3ddb24bfec` (`spec-rfc2545-readvertise-on-condition-flip`), `c7ada0d4b1` (Child 1 `peerOnLink`) | Both specs closed cleanly without duplicating `reactor_readvertise.go` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Child 1 unit, functional `.ci`, and FRR interop tests | Done | `9481f841d0` / `c7ada0d4b1` | Closed after CLEAN Round 2 review and live FRR interop verification |
| Child 2 unit and functional `.ci` tests | Done | `144b6fc077` / `587e795550` | Closed after CLEAN Round 1 review and scoped unit/functional verification |
| Child 3 unit, `.ci`, QEMU fixture, and FRR 10.7.1 interop tests | Done | `e20b710b06`, `eda1c12f5a`, `afd8655ff2` / `2d77c3d097` | Closed after CLEAN Round 1 review and live QEMU/FRR 10.7.1 verification |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| None (umbrella modifies no runtime code) | Done | `Files to Modify` and `Files to Create` are `None`; closure edits only the umbrella spec and 3 tracked `plan/` citer files |

### Audit Summary
- **Total items:** 10 (4 task requirements, 3 ACs, 3 child test suites)
- **Done:** 10
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (macOS-only GTSM row moved to `plan/post-release/features/spec-bgp-gtsm-macos.md` per Linux-only release target in `ai/META-DECISIONS.md`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Retire 33 already-fixed BGP/MRT journal rows (plus 25 in child audits = 58 total) with HEAD proof | Source inspection + git history | Verified against HEAD source (`rfc7606.go`, `fsm.go`, `session_hold_expiry.go`, `routeattr.go`, `rib_replay.go`, `attrparse.go`, `adj_rib_in/rib.go`, `server/events.go`, `mrt/dump.go`, `md5_freebsd.go`) and `git grep` over `plan/journal/` returning 0 unfixed rows |
| Partition and close all 74 remaining open BGP one-off defects by subsystem door with zero overlap | Git history + child closure verification | Child 1 closed `c7ada0d4b1` (`9481f841d0`), Child 2 closed `587e795550` (`144b6fc077`), Child 3 closed `2d77c3d097` (`e20b710b06`, `eda1c12f5a`, `afd8655ff2`), sibling RFC 2545 closed `3ddb24bfec`; `ls` confirms all four absent from `plan/release/fixes/` |
| Keep umbrella approved design digest intact and clear all tracked citations ahead of removal | Native spec checks + `git grep` | `bin/le-child1-ci/le spec design check spec plan/release/fixes/spec-bgp-one-off-defects.md` reports `ready to present` on approved digest `8386534c86e9`; `git grep -n "spec-bgp-one-off-defects\.md" -- plan/release/ plan/post-release/ docs/ internal/ cmd/ pkg/` returns only self-references |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/bgp-one-off-defects-a94054b2-4ae5-4d65-85c8-e2ca796720c0.md` |
| `./le spec review check` | clean |
| Rounds | 1 |
| Reviewer lenses used | spec-completeness, journal-ownership, citation-hygiene, design-documents, security-and-docs |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| - | none | 0 BLOCKER, 0 ISSUE, 0 NOTE in Round 1 independent review | `plan/release/fixes/spec-bgp-one-off-defects.md`, 3 tracked `plan/` citers | Clean on Round 1 |

### AC-7 historical storage review (landed in `c0fad815db`, `30d31d0b49`, `313de90fee`, `6c22530c23`)

| Run | Scope | Independent reviewer | Result |
|-----|-------|----------------------|--------|
| Storage 1 | RIB storage Partial bit preservation (`storage/routeentry.go`, `attrparse.go`, `familyrib.go`), AS4 conversion, community rebuilds, Prefix-SID cleanup | Independent `classic_daemon_publication_review` context | Source clean; storage, AS4, community, and Prefix-SID repairs landed on `main`. Remaining peer-visible AC-7 wire proof completed in Child 1 (`spec-bgp-one-off-defects-1-bgp-engine`, closed). |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `plan/post-release/features/spec-bgp-gtsm-macos.md` | Yes | `ls -la`: `-rw-r--r--@ 1 thomas staff 5098 6 Dec 06:24 plan/post-release/features/spec-bgp-gtsm-macos.md` |
| `website/changes/fragments/bgp-one-off-defects-1-bgp-engine.md` | Yes | `ls -la`: `-rw-r--r--@ 1 thomas staff 5145 6 Dec 06:24 website/changes/fragments/bgp-one-off-defects-1-bgp-engine.md` |
| `website/changes/fragments/bgp-one-off-defects-2-bgp-plugins.md` | Yes | `ls -la`: `-rw-r--r--@ 1 thomas staff 4207 6 Dec 03:07 website/changes/fragments/bgp-one-off-defects-2-bgp-plugins.md` |
| Children 1–3 and sibling removed from `plan/release/fixes/` | Yes | `ls -la plan/release/fixes/spec-bgp-one-off-defects* plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md` returns only `plan/release/fixes/spec-bgp-one-off-defects.md` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-U1 | All 3 child specs closed and all 74 open rows resolved (73 repaired/retired + 1 macOS-only GTSM moved post-release) | `git log -n 2 --oneline` confirms closures `c7ada0d4b1` (`9481f841d0`), `587e795550` (`144b6fc077`), `2d77c3d097` (`afd8655ff2`, `e20b710b06`); `ls` confirms all 3 absent from `plan/release/fixes/` and `spec-bgp-gtsm-macos.md` present |
| AC-U2 | Zero duplicate or unowned open journal rows across the 132-row set | `## Owned journal rows` in umbrella is empty (0 rows); `git grep -n "spec-bgp-one-off-defects" -- plan/journal/ \| grep -v "fixed:"` returns `ZERO open journal rows for spec-bgp-one-off-defects` |
| AC-U3 | Sibling `spec-rfc2545-readvertise-on-condition-flip` closed without duplicating `peerOnLink` | `git log -n 2 --oneline -- plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md` confirms closure `3ddb24bfec` (`33957b8f1b`); `ls` confirms absent from `plan/release/fixes/` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Spec set discovery & design check (`specset.GroupSets`, `specjournal.UnownedOpenRows`, `specdesign.DesignDigest`) | N/A (umbrella edits no runtime code; Child 1–3 `.ci` & interop suites verified in `c7ada0d4b1`, `587e795550`, `2d77c3d097`) | Yes (`bin/le-child1-ci/le spec design check spec plan/release/fixes/spec-bgp-one-off-defects.md` returns `ready to present` on approved digest `8386534c86e9`; `bin/le-child1-ci/le spec citation anchors` exits 0) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | All 58 retired rows (33 here, 25 across Children 1–3) verified at HEAD source and git commits (`c6f6672895`, `42bdb05df3`, `1c6795e9e4`, `9886507d51`, `b561f1c5e1`, `445c5e3f97`, `381e927417`, `4db24861ee`, `d07e4dc944`, `238bdb62e9`, `b60d8b92a5`, `9779726169`, `6399061087`, `2cfa63332e`) with `fixed:` markers in `plan/journal/` |
| A-2 | confirmed | All 74 open rows partitioned with zero overlap (`54 + 12 + 8`) across Children 1–3, all three closed cleanly (`c7ada0d4b1`, `587e795550`, `2d77c3d097`), and `git grep` confirms 0 unfixed journal rows remain |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Anchored docs & non-applicable categories (#1–8, #10–17) | `bin/le-child1-ci/le spec citation anchors spec plan/release/fixes/spec-bgp-one-off-defects.md` exited 0 (umbrella modifies no runtime source files); `bin/le-child1-ci/le doc check all` reported 0 findings on umbrella or citer edits | Yes |
| RFC behavior category (#9) | Completed and verified in Child 1 (`c7ada0d4b1`) and Child 3 (`e20b710b06` / `2d77c3d097`) | Yes |
| External tracked spec citers cleared | `git grep -n "spec-bgp-one-off-defects\.md" -- plan/release/ plan/post-release/ docs/ internal/ cmd/ pkg/` finds only self-references inside `plan/release/fixes/spec-bgp-one-off-defects.md` (historical `plan/learned/051-rfc-verdict-test-fix-pass.md` left untouched per `ai/META-DECISIONS.md`) | Yes |
