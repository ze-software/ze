# Spec: wire-or-delete-unreached-code

| Field | Value |
|-------|-------|
| Status | design |
| Scope | tooling |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Shipped code that no entry point reaches is either a feature the operator was told exists and cannot use (BGP flush, RADIUS helpers, the remote-access pool, the L2TP IPv6 path) or dead weight a reviewer reads as live. Both falsify what Ze claims to do. |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Family S5 of the journal backlog analysis (2026-10-23).

## Task

**Root cause.** Features are built library-first: the function, method, field
or parameter is written and unit-tested, and the step that connects it to an
entry point (a command, a config reader, a dispatcher, a registry) never
happens. The two checks that look for this judge only exported symbols, so an
unexported function, a method, a package variable that is only read, a field
only tests fill and a parameter every caller fills with the same constant all
pass unseen.

**Goal.** One check, run on every commit over the Go it carries, refuses a
function, method, package variable, struct field or parameter with no
production reach: no non-test caller, no non-test writer, or a parameter every
caller fills identically. Every existing instance in the journal is then wired
to its entry point, with a test through that entry point, or deleted.

**Why it matters for shipping.** `Server.DecodeNLRI` has no caller, so the
engine never asks a plugin to decode NLRI; `fwdDedupMetricsPtr` is never
stored, so the dedup counters never reach Prometheus; `builtinReadOnlyProfile`
is reachable from tests only, so the profile the docs describe is not the one
the daemon applies. Each row is a claim the binary does not keep.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/core-design.md` (the cross-package wiring check and the added-symbol wiring check)
  -> Constraint: the check runs on the commit's own files, so the cost is paid where the defect is cheapest to fix.
- [ ] `ai/rules/no-layering.md`
  -> Decision: the new check replaces both existing checks; neither survives beside it.
- [ ] `ai/rules/principles.md` ("Work MUST NOT be called done until a user reaches the behavior through the real entry point")

**Key insights:**
- Two checks exist today and overlap: `internal/le/repo/wiring.go` (cross-package, exported, changed files) and `internal/le/doc/wiring/wiring.go` (added exported symbols, non-test reference). Both match by whole-word text, not by type information.

## Current Behavior (MANDATORY)

Verified at the producer on 2026-10-23.

**Source files read:**
- [ ] `internal/le/repo/wiring.go` - header: "answers one question about every exported symbol a session added: does anything OUTSIDE its own package call it", by whole-word search
- [ ] `internal/le/repo/repository.go` - `Run` calls `checkCrossPackageWiring` among the repository checks
- [ ] `internal/le/doc/wiring/wiring.go` - header: checks "whether every ADDED exported symbol has a non-test reference", reading lines rather than a Go parser, with an allowlist in `allowlist.go`
- [ ] `internal/component/bgp/reactor/peer_send.go` - `(*Peer).SendAnnounce`
- [ ] `internal/component/authz/authz.go` - `builtinReadOnlyProfile`
- [ ] `internal/component/cli/editor.go` - `(*Editor).HasPendingLive`
- [ ] `internal/component/bgp/reactor/forward_dedup.go` - `fwdDedupMetricsPtr`
- [ ] `internal/component/plugin/server/events.go` - `(*Server).DecodeNLRI`

| Symbol | Non-test references on 2026-10-23 | Why neither check saw it |
|--------|-----------------------------------|--------------------------|
| `(*Peer).SendAnnounce` | none; the only production `SendAnnounce` call is the session method inside it | a method; same-package |
| `builtinReadOnlyProfile` | none | unexported |
| `(*Editor).HasPendingLive` | none | exported method on a type that has callers; word match finds the type |
| `fwdDedupMetricsPtr` | four `Load` calls, no `Store` | a variable that is read is "referenced" |
| `(*Server).DecodeNLRI` | none | predates the added-symbol check |
| `(*Transaction).QueueAnnounce` | none; the production `QueueAnnounce` call is on a `Peer`. Since 2026-12-22 `request commit announce` calls it | word match counts the other receiver's call |
| `installerKernelFallbackPath` | two callers, but its input `build/kernel/.variant` is written only by `internal/test/fixture/install_fixture.go` | the function is called; its input has no production writer |

The analysis evidence for S5 (`SendAnnounce`, `builtinReadOnlyProfile`,
`HasPendingLive`, `fwdDedupMetricsPtr`) holds today.

**Behavior to preserve:** every exemption the two checks carry for a real
reach the text search cannot see (interface dispatch by an external library,
generated gRPC registration, `init` registration, templ and embed use) stays
an exemption, declared at the symbol rather than in a central list.

**Behavior to change:** the two checks become one; its population widens from
exported symbols to every declaration kind above.

## Existing Mechanisms (MANDATORY)

Found from `ai/doors/le-tooling.md`, `docs/architecture/core-design.md` (the
two check headers name it) and `.golangci.yml`, re-read at `df2a90c8d6` on
2026-12-07.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Cross-package wiring check | `internal/le/repo/wiring.go` `checkCrossPackageWiring`, run from `internal/le/repo/repository.go` | For each exported symbol in the changed files, a whole-word search over `internal/`, `cmd/` and `pkg/` for a caller outside its own package, with seven bounded exemptions | Replaces it (no-layering: delete first). The disposition below moves this half to a post-release engineering spec, and notes that `spec-fixit-unexport-package-private-symbols.md` takes this function as its classifier |
| Added-symbol wiring check | `internal/le/doc/wiring/wiring.go`, `allowlist.go`, run by `./le doc wiring` | For each exported symbol a change adds under `internal/` or `cmd/`, a line-based search for a non-test reference, with a central allowlist | Replaces it, and its allowlist becomes exemptions declared at the symbol |
| `unused` linter | `.golangci.yml`, `linters` list; its `run:` section sets no `tests` key | Reports an unexported declaration with no use. Test files are part of the analysis, so a use from a `_test.go` file counts and a test-only function passes | Does not apply as written: the gap this spec closes is the test-only caller, which `unused` counts as a use |
| `unparam` linter | `.golangci.yml`, `linters` list, run by `./le go lint run scope` | Reports a parameter every caller fills with the same value; it found all five `parameter-no-caller-ever-fills` rows | AC-3 restates it. The redesign extends `unparam` (runs it where those rows hide) rather than building a second detector |
| CLI handler coverage check | `internal/le/repo/repository.go` `checkCLIHandlerCoverage` | For each CLI command registered in a changed file, a search for a `.ci` that names it | Does not apply to the check; it is the check that found the `set debug` row |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le commit create` with Go files in the commit; `./le repo check`.

### Transformation Path
1. Load the packages of the commit's Go files with type information.
2. For each function, method, package variable, struct field and parameter the
   commit adds or whose body it changes, collect its references across the
   module, excluding `_test.go` files.
3. Refuse when there is no non-test call, no non-test write (variables and
   fields), or every non-test caller passes the same constant (parameters).
4. Honour an exemption only when it is declared on the symbol with a reason
   naming the reach (registry, interface dispatch, generated code).
5. The refusal names the symbol, what is missing (caller, writer, varying
   argument), and the two ways out: wire it with a test through its entry
   point, or delete it.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| le <-> the Go module | type-checked package load of the commit's packages | No |

### Integration Points
- `internal/le/commit` structural gates: the check joins them.
- `internal/le/repo` `Run`: the check replaces `checkCrossPackageWiring`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | No | |
| No unintended coupling | No | |
| No duplicated functionality | No | two checks become one |
| Zero-copy preserved where applicable | No | N/A, tooling |
| Registration over hardcoding, outbound | No | |
| Registration over hardcoding, inbound | No | exemptions live at the symbol, no allowlist file |

## The fix

1. Replace `internal/le/repo/wiring.go` and `internal/le/doc/wiring/wiring.go`
   (with its `allowlist.go`) by one type-checked reachability check. Delete the
   two first, then build the one (`ai/rules/no-layering.md`).
2. Run it on every commit that carries Go, over the declarations the commit
   adds or changes, and in `./le repo check` over the whole tree.
3. Wire or delete every owned row. Wiring means the entry point reaches the
   symbol and a test drives that entry point; a seam kept on purpose
   (`FeatureEntry.SrcAS`) is wired to its consumer or removed with its writer.
4. The whole-tree run is clean at closure: no ledger of tolerated findings.

## Wiring Test (MANDATORY -- NOT deferrable)
| Entry Point | -> | Feature Code | Test |
|-------------|----|--------------|------|
| `./le commit create` with a planted unexported function with no caller | -> | reachability check | `TestReachabilityRefusesUncalledUnexportedFunc` (new) |
| `./le commit create` with a planted variable that is only loaded | -> | reachability check | `TestReachabilityRefusesNeverWrittenVar` (new) |
| `./le repo check` over the tree | -> | reachability check, whole-tree mode | `TestReachabilityTreeModeOnRealCheckout` (new) |

## Acceptance Criteria
| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | A commit adds an unexported function or a method with no non-test caller | refused, naming symbol and the wire-or-delete fix |
| AC-2 | A commit adds a package variable or struct field never written outside tests | refused |
| AC-3 | A commit adds a parameter every non-test caller fills with the same constant | refused |
| AC-4 | A symbol reached only through a declared exemption (registry, interface dispatch, generated code) | accepted; an exemption without a reason is refused |
| AC-5 | The old checks | `internal/le/repo/wiring.go` and `internal/le/doc/wiring/wiring.go` with `allowlist.go` are gone; no caller names them |
| AC-6 | `./le repo check` over the tree at closure | zero reachability findings |
| AC-7 | Each owned row | its symbol is reached from the entry point named in the row, with a test through that entry point, or it is deleted together with its tests. **Transferred from `spec-rfc-weak-verdict-proof-gaps` (2027-01-02):** `reactorAPIAdapter.SendRoutes`, `Session.SendAnnounce`, and `rib.CommitService` have no production caller (`commitToPeer` calls `NewCommitService`, and only `SendRoutes` leads there as read). Wire each or delete it, with the two tests of `RFC4760-3-3` and `RFC4760-3-4` that drive them |
| AC-8 | Reproduce: revert the wiring of one owned row (`fwdDedupMetricsPtr` store) | the check refuses it again |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestReachabilityRefusesUncalledUnexportedFunc` | `internal/le/repo/reachability_test.go` | AC-1 | |
| `TestReachabilityRefusesNeverWrittenVar` | `internal/le/repo/reachability_test.go` | AC-2 | |
| `TestReachabilityRefusesConstantParameter` | `internal/le/repo/reachability_test.go` | AC-3 | |
| `TestReachabilityHonoursDeclaredExemption` | `internal/le/repo/reachability_test.go` | AC-4 | |
| `TestReachabilityTreeModeOnRealCheckout` | `internal/le/repo/reachability_test.go` | AC-6 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | N/A | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| one `.ci` per wired feature row | `test/plugin/`, `test/reload/`, `test/exabgp-compat/` | the operator reaches the feature (flush, BoRR and EoRR, decode-nlri, pipe alias in the TUI, remote-access pool, L2TP IPv6) | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N/A | - | - | tooling check; protocol rows that get wired carry their interop proof in their own test | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- delete the two checks, build the reachability check, register it in the commit gate and the repository check
   - Tests: AC-1 to AC-5
2. **Phase: owned rows** -- wire or delete each, one commit per row group, each with its entry-point test
   - Tests: AC-7
3. **Phase: tree clean** -- run the whole-tree mode, resolve what it finds beyond the journal rows the same way
   - Tests: AC-6, AC-8

## Files to Modify
- `internal/le/repo/repository.go`
- `internal/le/commit/` structural gate registration
- the file of each owned symbol (Owned journal rows)

## Files to Create
- `internal/le/repo/reachability.go` and `reachability_test.go`

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| unwired-feature | 2026-10-17 | `Server.DecodeNLRI` no caller |
| unwired-feature | 2026-10-14 | `L3VPNRoute` has no PathID; vpn `EncodeRoute` never sets it |
| unwired-feature | 2026-10-10 | `Editor.HasPendingLive` no non-test caller |
| unwired-feature | 2026-10-08 | `findRPC`, `findRPCByCommand`, `registerCLICommand` test-only |
| unwired-feature | 2026-10-08 | bridge `formatFlushRequest`; `newSocketReloadNotifier` |
| unwired-feature | 2026-09-06 | `fwdDedupMetricsPtr` never stored |
| unwired-feature | 2026-09-05 | `builtinReadOnlyProfile` test-only |
| unwired-feature | 2026-08-31 | radius exported symbols with no cross-package caller |
| unwired-feature | 2026-08-11 | iface vpp logger is `DiscardLogger` with no setter |
| unwired-feature | 2026-08-10 | l2tp ppp `IfaceBackend` onlink gateway implemented by no backend |
| unwired-feature | 2026-08-14 | ike engine exported symbols with no cross-package caller |
| unwired-feature | 2026-08-14 | five web config templates reach no caller |
| unwired-feature | 2026-08-19 | cli `formatChangeEntry` no production caller |
| unwired-feature | 2026-08-21 | plugin pipe alias unreachable from the `ze cli` TUI client |
| unwired-feature | 2026-08-25 | iface `LinkPayload`, `StatePayload` no caller |
| unwired-feature | 2026-08-30 | l2tp PPP IPv6 subscriber path unreachable (RA sender, DHCPv6-PD) |
| unwired-feature | 2026-09-05 | trafficfeature `FeatureEntry.SrcAS` written, never consumed |
| unwired-feature | 2026-09-28 | `rfcgap.SkipNow`, `storage.HistorySeverityUnspecified` no non-test reference |
| unwired-feature | 2026-10-13 | `Peer.SendAnnounce` test-only |
| parameter-no-caller-ever-fills | 2026-10-10 | `installerKernelFallbackPath`, `installerKernelBuildMatches` need `.variant` only a fixture writes |
| parameter-no-caller-ever-fills | 2026-10-08 | rsvpte `resvFrom` `style` constant |
| parameter-no-caller-ever-fills | 2026-09-08 | le qemu `vrrpKeepalivedConfig` `priority` constant |
| parameter-no-caller-ever-fills | 2026-09-12 | pppoe interop helpers `timeout`, `username`, `peer`, `needle` constant |
| parameter-no-caller-ever-fills | 2026-09-15 | reactor test `yangEnumValues` `module` constant |
| unwired-feature | 2026-09-14 | debug `set debug profile name` and `set debug active name` reached by no `.ci` |

25 rows. On 2026-12-07 two moved to the table below, because their journal rows already read `fixed`; the earlier count of 30 was wrong, the table held 28. On 2026-12-23 the `QueueAnnounce` row moved there for the same reason.

## Rows found already fixed

| Class file | Date | Surface (short) | Evidence |
|------------|------|-----------------|----------|
| unwired-feature | 2026-08-15 | rib storage `(*RouteEntry).ToWireBytes` no caller | called by `internal/component/bgp/plugins/rib/rib_recovery.go` (best-path recovery) and `rib_flowspec_validation.go` |
| unwired-feature | 2026-08-16 | ike remote-access virtual IP pool allocator built, never used | the journal row reads `fixed: spec-ike-virtual-ip-assignment` (`cp.go` leases from the pool before SAr2) |
| production-function-only-tests-call | 2026-10-17 | filter_irr `irrPrefixList.evaluateUpdate` test-only | the journal row reads `fixed`: the producer was removed, and the plugin judges through `judgeNLRI` |
| unwired-feature | 2026-09-05 | `(*Transaction).QueueAnnounce` test-only | the journal row reads `fixed`: `request commit announce` calls it (`internal/component/bgp/plugins/cmd/commit/announce.go`) |

## Rows considered and not owned

All other open `unwired-feature` rows (45) have another root cause:

| Destination | Dates of the rows |
|-------------|-------------------|
| S1, YANG leaf, RPC or notification with no reader, or the parser value mode | 10-23, 10-22, 10-10, 09-04 (seven rows), 09-03 (three rows), 08-29, 09-06 (manual-eor), 09-09, 09-20 |
| S3 lifecycle (`spec-single-owner-lifecycle.md`) | 10-13 (`addPeerLocked`), 09-08 (`handleState`) |
| S3 reload (`spec-single-owner-reload-reconcile.md`) | 10-11, 09-20 (isis), 08-31 (bmp environment) |
| S4, one fact coded twice | 08-12 (large-community enrich), 08-30 (legacy env alias) |
| S7, ExaBGP bridge and migration | 09-05 (conf-watchdog), 10-17 (three rows) |
| T2 or other tooling | 09-07, 09-02 (codeql), 08-31 (interop inject), 08-19 (two rows), 08-28, 09-06 (reload runner), 09-14 |
| Protocol and product one-offs | 09-14 (kernel AH), 09-08 (GR capability tuples), 09-03 (RADIUS accounting), 09-02 (loop-detection), 08-22, 08-15 (two mcp rows), 08-17, 08-23 |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Producer evidence re-read for every row before implementation starts
- [ ] No code snippets

### Goal Gates (MUST pass)
- [ ] AC-1 to AC-8 each proven by a named test
- [ ] Wiring Test table complete
- [ ] Targeted tests pass: `./le test unit` over `internal/le/repo` and each package an owned row touches, and `./le verify current fast`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: tooling)

### Closure
- [ ] Owned rows re-pointed to this spec's closure

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | `df2a90c8d6` |
| Verdict | REWORK |
| Targets | Both checks the Task replaces still exist: `checkCrossPackageWiring` (`internal/le/repo/wiring.go`) and the added-symbol check (`internal/le/doc/wiring/wiring.go`, `allowlist.go`). 22 of the 26 owned rows are still open, whole or in part, at HEAD (table below) |
| Release scope | The one-check half is tooling (Scope `tooling`), which `ai/META-DECISIONS.md` ("Goal and scope", release scope) files under `plan/post-release/` |
| Overlap | `plan/post-release/engineering/spec-gates-share-one-semantic-population.md` changes the population `./le doc wiring` and `./le repo check` read. `plan/post-release/engineering/spec-fixit-unexport-package-private-symbols.md` (Status ready) uses `checkCrossPackageWiring` as its classifier, so deleting that function changes its input. `plan/post-release/features/spec-l2tp-ipv6-subscriber.md` and `plan/post-release/features/spec-anomaly-7-as-entities-cohorts.md` are the planned consumers of two owned rows |
| Duplicate mechanism | AC-3 restates the `unparam` linter, which `.golangci.yml` already enables and which found all five `parameter-no-caller-ever-fills` rows |
| Size | The open rows reach about fifteen directories under eleven doors, and each release row is its own wire-or-delete design. `ai/META-DECISIONS.md` ("How agents work") splits a spec whose edits need many doors into narrower child specs |

The goal holds: shipped code that no entry point reaches is still in the tree,
and some of it is code a page tells the operator or a plugin author works.
The design does not fit `main` as written, for four reasons. The check is
tooling, and tooling is post-release. Two later specs work on the same two
checks. AC-3 rebuilds a linter Ze already runs. And one spec cannot carry the
design of about fifteen unrelated fixes. The smallest redesign that fits keeps
the rows where a page or a test claims behavior the binary does not have in
`plan/release/fixes/`, as narrow child specs. Everything else goes to the
post-release spec that already owns the class or the consumer. That re-cut
creates specs and amends specs outside this one, so it is the main session's
to make. Until it lands this spec keeps every row it owns, its file lists
stay as written (the edit hook refuses an empty `## Subsystems changed`), and
its design is not presented.

### Owned rows at HEAD

Checked by `gopls references` on each symbol and by `git grep` with a known
hit as control. "Read, not run" marks a claim made from source with no test
run.

| Row (class, date) | State | Evidence at `df2a90c8d6` | Proposed destination |
|-------------------|-------|--------------------------|----------------------|
| unwired-feature 2026-10-17, `Server.DecodeNLRI` | open | One test caller (`plugin/server/server_test.go`), no production caller. `docs/architecture/api/process-protocol.md` documents the engine-to-plugin `decode-nlri` RPC that nothing sends | release child spec |
| unwired-feature 2026-10-14, `L3VPNRoute` PathID | open | `L3VPNRoute` (`bgp/types/types.go`) has no PathID field; `LabeledUnicastRoute` beside it has one | release child spec |
| unwired-feature 2026-10-10, `Editor.HasPendingLive` | open | No reference anywhere, tests included | post-release engineering (the check spec's tree-clean pass) |
| unwired-feature 2026-10-08, `findRPC`, `findRPCByCommand`, `registerCLICommand` | open | Callers only in `plugin/server/schema_test.go` | post-release engineering |
| unwired-feature 2026-10-08, `formatFlushRequest`; `newSocketReloadNotifier` | half fixed | `formatFlushRequest` fixed by `ad7fb9a31d`. `newSocketReloadNotifier` (`cli/reload.go`) has one test caller | post-release engineering |
| unwired-feature 2026-09-06, `fwdDedupMetricsPtr` | open | Four `Load` calls, no `Store` in the tree. No page names the Prometheus counters | post-release engineering |
| unwired-feature 2026-09-05, `(*Transaction).QueueAnnounce` | fixed since | `request commit announce` calls it (`internal/component/bgp/plugins/cmd/commit/announce.go`, commits 9acfffb85c and adb950097e) | none: the journal row is closed |
| unwired-feature 2026-09-05, `builtinReadOnlyProfile` | open | Test callers only (`authz_test.go`, `explicit_test.go`). `docs/architecture/cli/command-verbs.md` cites it as the source of the read-only profile's `debug` denial | release child spec |
| unwired-feature 2026-08-31, radius exported symbols | open | `EncodeUserPassword`, `EncodeVSA`, `VerifyResponseAuth` have no caller outside `internal/component/radius` | `spec-fixit-unexport-package-private-symbols.md` |
| unwired-feature 2026-08-11, iface vpp logger | open | `ifacevpp.go` `init` stores `slogutil.DiscardLogger()` and the package has no setter | first-release (`3c5ba4d6da` superseded the 2026-11-28 VPP deferral): needs a VPP or iface-wiring spec to own it |
| unwired-feature 2026-08-10, l2tp ppp onlink gateway | fixed by redesign | The string-gateway `IfaceBackend` is gone. `SessionHandle.AddRoute` and `RemoveRoute` (`l2tp/ppp/session_handle.go`) take a `netip.Addr`, and the native writer (`iface/netlink/native_ppp_request_linux.go`) sends a device route when the gateway is not valid. Read, not run | close the journal row |
| unwired-feature 2026-08-14, ike engine exported symbols | open | `ChildSA`, `GenerateSPI`, `GenerateNonce` have no caller outside `ike/engine` (the fixture hit is a JSON field with the same name) | `spec-fixit-unexport-package-private-symbols.md` |
| unwired-feature 2026-08-14, five web config templates | open | `configBreadcrumb`, `configCommit`, `configNotification`, `configCommand`, `configCommandForm` have no caller outside their own `.templ` files | post-release engineering |
| unwired-feature 2026-08-19, cli `formatChangeEntry` | open | Test callers only (`cli/model_commands_test.go`) | post-release engineering |
| unwired-feature 2026-08-21, pipe alias in the `ze cli` TUI | open | `executeOperationalCommand` (`cli/model_mode.go`) still resolves the pipe chain in the client with `command.ProcessPipesDefaultFormatChecked`, and no alias table reaches the client. Read, not run | release child spec |
| unwired-feature 2026-08-25, iface `LinkPayload`, `StatePayload` | fixed | No occurrence in the tree; `238bdb62e9` removed them | close the journal row |
| unwired-feature 2026-08-30, l2tp PPP IPv6 subscriber path | open | `poolPlugin.handle` (`l2tp/plugins/pool/register.go`) still declines every non-IPv4 request. Owner ruling of 2026-08-30: the first release is IPv4-only | `spec-l2tp-ipv6-subscriber.md` |
| unwired-feature 2026-09-05, `FeatureEntry.SrcAS` | open by design | Written by `finalizeAddrs` (`trafficfeature/feature.go`), read by no production code; `spec-anomaly-7-as-entities-cohorts.md` reads it | `spec-anomaly-7-as-entities-cohorts.md` |
| unwired-feature 2026-09-28, `rfcgap.SkipNow`, `storage.HistorySeverityUnspecified` | half fixed | `HistorySeverityUnspecified` is read by `storage/cli/repair_verdict.go`. `SkipNow` is now a method of `recorder` in `internal/test/rfcgap`, test infrastructure | post-release engineering |
| unwired-feature 2026-10-13, `Peer.SendAnnounce` | open | Twelve test callers, RFC 2545 tests among them, and no production caller, so those tests prove next-hop behavior on a path the daemon does not take | release child spec |
| unwired-feature 2026-09-14, `set debug profile name`, `set debug active name` | probably fixed | Both commands now have evidence rows in `internal/test/localdatacoverage` (`localdatacoverage.go`, `debugChange` in `tool_commands.go`). Which `.ci` runs that driver is not confirmed | confirm the driver, then close the journal row |
| parameter-no-caller-ever-fills 2026-10-10, `installerKernelFallbackPath`, `installerKernelBuildMatches` | open | `installerKernelBuildMatches` (`appliance/cmd_iso.go`) reads `build/kernel/.variant`. The only writer is `internal/test/fixture/install_fixture.go`; production code (`invalidateInstallerKernelVariant`, `cmd_kernel.go`) only removes the file | release child spec |
| parameter-no-caller-ever-fills 2026-10-08, rsvpte `resvFrom` `style` | open | Every caller passes `StyleSharedExplicit` | post-release engineering (`unparam`) |
| parameter-no-caller-ever-fills 2026-09-08, `vrrpKeepalivedConfig` `priority` | fixed | Now in `internal/le/test/qemu/vrrp_keepalived_linux.go`, with no priority parameter | close the journal row |
| parameter-no-caller-ever-fills 2026-09-12, pppoe interop helpers | shape changed | `waitLogsContain` is gone and `waitZeRESTReady` takes no timeout. `pppdDial` (`interoplab/pppoe/check_ac.go`) still takes `password` and `service`, which the callers read fill with the same two constants | post-release engineering (`unparam`) |
| parameter-no-caller-ever-fills 2026-09-15, reactor test `yangEnumValues` `module` | moved | The reactor copy is gone. Eight copies of the helper now live in `yang_enum_agreement_test.go` files under `bgp/config` and `bgp/plugins/*`, most called with one module name | post-release engineering |

### Re-cut

| Part | Rows | Directories reached today | Destination |
|------|------|---------------------------|-------------|
| The one reachability check, replacing both checks (AC-1 to AC-6, AC-8 without AC-3), and the tree-clean pass over the dead-code rows | the ten "post-release engineering" rows above | `internal/le/repo`, `internal/le/doc/wiring`, `internal/le/commit`, and each row's package | `plan/post-release/engineering/spec-reachability-from-ze-main.md`, which absorbed the check on 2026-12-09 as its commit-time tier (its C-1); AC-3 is dropped in favour of `unparam` |
| Package-private exports | radius, ike engine | `internal/component/radius`, `internal/component/ike/engine` | amend `spec-fixit-unexport-package-private-symbols.md` |
| Planned consumers | l2tp IPv6, `FeatureEntry.SrcAS` | `internal/component/l2tp`, `internal/component/trafficfeature` | amend `spec-l2tp-ipv6-subscriber.md` and `spec-anomaly-7-as-entities-cohorts.md` to own the rows |
| VPP | iface vpp logger | `internal/plugins/iface/vpp` | a VPP or iface-wiring spec (VPP is first-release under `3c5ba4d6da`) |
| Release: a page or a test claims what the binary does not do | `DecodeNLRI`, `L3VPNRoute` PathID, `builtinReadOnlyProfile`, `Peer.SendAnnounce`, TUI pipe alias, installer `.variant` | `internal/component/plugin/server` and `pkg/plugin/sdk`; `internal/component/bgp/types` and `bgp/plugins/nlri/vpn`; `internal/component/authz`; `internal/component/bgp/reactor`; `internal/component/cli`; `internal/appliance` | narrow child specs under `plan/release/fixes/`, one per design. This spec can become one of them or their umbrella |
| Fixed at HEAD | l2tp onlink, `LinkPayload`/`StatePayload`, `vrrpKeepalivedConfig`, `formatFlushRequest`, `HistorySeverityUnspecified`, probably `set debug` | none | close the journal rows with the evidence above |
