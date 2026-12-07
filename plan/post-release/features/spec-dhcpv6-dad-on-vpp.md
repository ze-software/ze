# Spec: the DHCPv6 client performs duplicate address detection on the VPP backend

<!-- DESIGN-TIME template: everything that must exist BEFORE code is written.
     The closure half (Implementation Summary, Audit, Goal Validation, Review
     Gate, Pre-Commit Verification, Mistake Log) lives in
     plan/templates/TEMPLATE-CLOSURE.md and is APPENDED by /ze-close at step 1.
     Do not copy it in advance: sections copied 300 lines ahead of their use
     reach closure untouched, the ones created when needed get filled. -->

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Post-release by owner ruling of 2026-11-28 (voice-transcribed: "VPP is for post-release"; "we do not have the time to complete VPP before the release"; `ai/META-DECISIONS.md`, Goal and scope): the first release ships the kernel dataplane and does not present VPP as supported, so this VPP work no longer holds it. It stays owed before VPP is announced as supported. Earlier release reason: Shipped behavior is incorrect: the DHCPv6 client is a capability Ze ships on the VPP backend, and RFC 9915 Section 18.2.10.1 obliges it to perform duplicate address detection. On VPP no layer performs it, so every leased address is refused as unconfirmed |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

<!-- Handoff: `verify` splits the work over two sessions -- the implementation session commits and stops at Status `verification`, a later session reviews that commit and closes. `-` closes in the same session. -->

<!-- Scope drives which optional blocks below apply. Say which one this is, so
     an absent section reads as "inapplicable" rather than "skipped".
     The file's DIRECTORY carries its work category (plan/README.md): release
     fixes, validation or delivery; post-release features or engineering; or
     proposals. Split mixed fixes and feature expansion into separate specs. -->

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

RFC 9915 Section 18.2.10.1: "The client MUST perform duplicate address
detection as per Section 5.4 of [RFC4862]". On the kernel backend the kernel performs it
and Ze reads the outcome (`IFA_F_TENTATIVE`, `IFA_F_DADFAILED`). On VPP nothing
does: Ze runs no DAD and reads no outcome. Since
`spec-refuse-instead-of-defaulting`, VPP's address read leaves
`InterfaceInfo.DADReported` false, so `v6Worker.checkDAD`
(`internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go`) refuses each leased
address through `dadUnreported(errDADNotReported)` rather than reading flagless
addresses as unique. The client is now correct and unusable on VPP.

Goal: the VPP backend performs DAD and reports its outcome, so `checkDAD`
declines a duplicate (RFC 9915 Section 18.2.10.1) and accepts a unique address.

Evidence gathered (2026-10-23, the refuse-by-default spec's F4 phase):

- VPP has DAD since March 2026: `src/vnet/ip6-nd/ip6_dad.c`, `ip6_dad.api`
  v1.0.0. It is enabled globally by `ip6_dad_enable_disable`, off by default.
  The per-address outcome arrives only as `ip6_dad_event`, after
  `want_ip6_dad_events`. A duplicate address STAYS configured and usable, so Ze
  must remove it itself (RFC 4862 Section 5.4.5).
- govpp v0.13.0, the vendored release, carries no `ip6_dad` binapi. Only govpp
  master (v0.14.0-alpha) does.
- Owner rule (`ai/META-DECISIONS.md`, "Code and dependencies"): a change Ze needs
  in a third-party Go module is kept as a diff against the upstream release and
  applied at build time. The `ip6_dad` binapi is added that way over govpp
  v0.13.0, never by moving the dependency to an alpha.
- Design questions to answer from the RFC and VPP source before `design`:
  when Ze enables VPP's global DAD (backend start, or first DHCPv6 lease), how
  the event maps onto `AddressState.DADReported`, `Tentative` and `DADFailed`
  (`internal/component/iface/resolve.go`), and how long `checkDAD` waits for an
  event before it reads "not yet known".

**Moved in on 2026-11-28: VPP address lifetimes.** AC-7 of
`plan/release/fixes/spec-network-services-1-iface-dataplane-defects.md` moved
here with its journal row (`reconciler-claims-state-another-owner-installed`,
2026-10-18), because VPP is post-release by the owner's ruling of that day
(`ai/META-DECISIONS.md`, Goal and scope). It is AC-1 below; the DAD criteria
are written at design. Both are the VPP backend's address read failing to
report what the kernel backend reports. `reconcileOnReadyWithJournal`
(`internal/component/iface/config_apply.go`) removes every unnamed address on
an enabled unit unless it is learned or leased. On the kernel backend
`learnedAddrSet` spares finite-lifetime addresses (SLAAC, DHCPv6) and unnamed
`fe80::` link-locals (`0fbb8b2065`), and `RegisterLeasedAddresses` spares
registered DHCPv4 and DHCPv6 leases, infinite ones included (`6b5c69ec11`).
The VPP backend's address read (`internal/plugins/iface/vpp/query.go`) leaves
`AddrInfo.ValidLifetime` (`internal/component/iface/iface.go`) unset, so on VPP
a learned address reads as static and the reconcile removes it.

**Moved in on 2026-12-07: the owed-apply guard and VPP-shaped lease coverage.**
AC-1 and AC-2 of
`plan/release/fixes/spec-single-owner-reload-reconcile-2-iface-reconcile.md`
moved here with the journal row `reconciler-repairs-against-a-stale-snapshot`
2026-10-17, because both act only on the VPP backend, which is post-release
(`ai/META-DECISIONS.md`, Goal and scope). They are AC-2 and AC-3 below, and
they belong with AC-1: all three are the `iface` address reconcile acting
wrongly over VPP.

- **Owed-apply guard (AC-2).** `applyConfig`
  (`internal/component/iface/config_apply.go`) leaves the apply owed
  (`owedApply`) when a step answers `ErrBackendNotReady`, which only the VPP
  backend returns before its GoVPP handshake, and `applyOwedConfig` keeps it
  owed when the replay fails after VPP connected. `activeCfg` then holds a
  config the data plane never received. `reconcileOnRegistryChange`, run when
  `RegisterOwnedAddresses` or `UnregisterOwnedAddresses` changes the owned
  registry, loads `activeCfg` and calls `reconcileOnReady` without asking
  `applyIsOwed()`, so every registry event targets devices VPP never created
  and logs one Warn per address. The fix returns from
  `reconcileOnRegistryChange` while `applyIsOwed()` is true, touching no
  address: the owed apply, when `applyOwedConfig` succeeds, reconciles the
  full desired state including the live `ownedAddresses()` snapshot in the
  same pass. Set aside: reconciling against the owed apply's `previous`
  config, because the data plane may hold no connected channel at all and is
  not converged on that config either; skipping until the owed apply succeeds
  applies `ownedAddresses()` in the one pass that brings the data plane
  current.
- **VPP-shaped lease coverage (AC-3).** VPP's `ip_address_details` carries no
  lifetime, so a VPP address read gives `AddrInfo.ValidLifetime == 0`
  (`docs/features/interfaces.md` note `[2]`). `RegisterLeasedAddresses`
  spares a registered lease whatever its lifetime, and `learnedAddrSet`
  spares unconfigured `fe80::` link-locals, but no unit test drives the
  reconcile with zero-lifetime addresses shaped as VPP reports them. The
  test proves both survive a commit while a dropped configured address is
  removed.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress.
     Capture what you learned as -> Decision: / -> Constraint: annotations, which
     survive compaction; track reading progress in the session state file. -->

### Architecture Docs
- [ ] `docs/architecture/<doc>.md` - [why relevant]
  → Decision: [specific architectural decision that constrains this spec]
  → Constraint: [specific rule from the doc that applies here]

### RFC Summaries (Scope: protocol)
- [ ] `rfc/short/rfcNNNN.md` - [why relevant]
  → Constraint: [specific RFC rule that applies here]

**Key insights:** (minimal context to resume after compaction)
- [insight from docs]

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `path/to/file.go` - [what it currently does]
- [ ] `internal/component/iface/config_apply.go` - (AC-1, moved in) `learnedAddrSet` and `RegisterLeasedAddresses` already spare kernel DHCPv4, DHCPv6, SLAAC and unnamed `fe80::` link-local addresses (`0fbb8b2065`, `6b5c69ec11`), leaving only VPP address lifetimes unreported.
- [ ] `internal/plugins/iface/vpp/query.go` - (AC-1, moved in) the VPP address read sets no `AddrInfo.ValidLifetime`, so `reconcileOnReadyWithJournal` cannot tell a learned address from a static one on VPP.
- [ ] `internal/component/iface/config_apply.go` - (AC-2, moved in 2026-12-07) `applyConfig` sets `owedApply` only when `applyConfigPass` reports a step answered `ErrBackendNotReady`, `applyOwedConfig` keeps it owed when its replay fails, and `reconcileOnRegistryChange` loads `activeCfg` and calls `reconcileOnReady` with no `applyIsOwed()` check. Verified at HEAD on 2026-12-07.
- [ ] `internal/plugins/iface/vpp/query.go` - (AC-3, moved in 2026-12-07) `fillAddresses` / `addrInfoOf` build `AddrInfo` from `ip.IPAddressDetails` with address, prefix length and family only, so every VPP address reads with `ValidLifetime == 0`; this is the shape the AC-3 test feeds the reconcile.

**Behavior to preserve:** (unless the user explicitly said to change it)
- [output format, function signature, or `.ci` expectation callers depend on]

**Behavior to change:** (only what the user asked for)
- [list, or "None - preserve all existing behavior"]

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- [Where data enters: wire bytes, API command, config, plugin message]
- [Format at entry]

### Transformation Path
1. [Stage 1: for example "Wire parsing in internal/component/bgp/message/"]
2. [Stage 2: ...]
3. **VPP address lifetimes (AC-1, moved in):** Populate `AddrInfo.ValidLifetime` (and preserve leased/learned addresses via `RegisterLeasedAddresses`) in the VPP interface backend so `reconcileOnReadyWithJournal` spares learned addresses on VPP as it already does on kernel.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | [JSON format, command syntax] | No |

### Integration Points
- [Existing function/type this connects to] - [how it integrates]

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | |

## Risks & Assumptions

<!-- LIVE: written during RESEARCH/DESIGN, statuses updated during implementation.
     Gate answers from /ze-spec (assumption challenge, Failure Mode Analysis)
     land HERE, not only in conversation. -->

### Assumptions
<!-- Every row needs a validation method. `unvalidated` is not a valid final
     status: closure re-checks each one. A broken assumption also gets a
     Mistake Log row and a Deviations entry. -->
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | [what this design assumes] | [where the assumption comes from] | [impact on design] | [test/grep/user confirmation] | unvalidated |
| A-2 | An owed apply exists only while the VPP backend is not connected, or after its replay failed (AC-2) | `applyConfig` sets `owedApply` only on `ErrBackendNotReady`, returned only by `internal/plugins/iface/vpp`; `applyOwedConfig` keeps it on a failed replay | A kernel deferral would also skip registry reconciles until the apply runs, which is still correct: the data plane has not received `activeCfg` | `TestRegistryReconcileWaitsForOwedApply` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | [what goes wrong] | [how we notice it] | [what we do about it] |

## Blast Radius

<!-- What a wrong landing costs, and how to get out. A reviewer reads this first. -->
| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | [live sessions dropped / routes mis-encoded / config rejected / nothing user-visible] |
| How is it reverted? | [single commit revert / needs config migration / not revertible once peers see it] |
| Who else touches this path? | [other plugins, components, or specs working the same files] |

## Wiring Test (MANDATORY -- NOT deferrable)

<!-- BLOCKING: proves the feature is reachable from its intended entry point.
     Without it the feature exists in isolation: unit tests pass, nothing calls it.
     Every row needs a concrete test name. "Deferred"/"TODO"/empty is rejected
     by `internal/le/hookruntime/lifecycle.go`, which is the point: an unedited row fails. -->
| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| [config/CLI/event that triggers it] | → | [function that actually runs] | [test name proving the chain] |
| `RegisterOwnedAddresses` while `applyIsOwed()` is true (AC-2) | → | `reconcileOnRegistryChange` early return, then `applyOwedConfig` on VPP connect | `TestRegistryReconcileWaitsForOwedApply` (`internal/component/iface/config_apply_deferred_test.go`) |

## Acceptance Criteria

<!-- Define BEFORE implementation. Each row is a testable assertion, stated as
     observable behavior, never as the mechanism used to reach it. -->
| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Moved in on 2026-11-28 from AC-7 of `plan/release/fixes/spec-network-services-1-iface-dataplane-defects.md`: VPP interface reconciliation (`reconcileOnReadyWithJournal`) runs while learned or leased addresses exist on VPP interfaces | The VPP interface backend reports `AddrInfo.ValidLifetime` and preserves learned and leased addresses, so the reconcile spares them on VPP as it already does on the kernel (`0fbb8b2065`, `6b5c69ec11`); static addresses removed from config that are neither learned nor leased are still removed |
| AC-2 | Moved in on 2026-12-07 from AC-1 of `plan/release/fixes/spec-single-owner-reload-reconcile-2-iface-reconcile.md`: VPP refuses an apply (leaving `applyIsOwed() == true`), then an owned-address registry event triggers `reconcileOnRegistryChange` | `reconcileOnRegistryChange` returns at once, leaving the owed-apply record intact and issuing zero backend calls; once VPP connects and `applyOwedConfig` succeeds, that pass applies the deferred config together with the current `ownedAddresses()` snapshot, so the registered address is on the device. Permitted survivors: a registry-triggered reconcile while `applyIsOwed() == false` still runs `reconcileOnReady` at once, because the data plane already holds `activeCfg` |
| AC-3 | Moved in on 2026-12-07 from AC-2 of the same spec: a commit runs while a VPP interface holds a zero-lifetime address registered through `RegisterLeasedAddresses`, an unconfigured `fe80::` link-local, and a configured address the commit drops (every `AddrInfo` with `ValidLifetime == 0`, as VPP's address read gives it) | The commit keeps the registered lease and the link-local on the unit and removes the dropped configured address. Permitted survivors: registered leases and unconfigured `fe80::` link-locals, because Ze owns only configured addresses; a dropped configured address has none |

## End-to-End User Stories

<!-- One row per user-facing operation the feature enables. ACs verify that
     components work; stories verify the chain is connected. A broken link in a
     path is a spec gap: add the missing component to ACs, Files, and Test Plan
     before proceeding. Delete this section when Scope is tooling or docs. -->
| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | [for example "receives SR-Policy UPDATE from peer"] | [wire -> mpnlri -> splitter -> Parse -> RIB] | [test name] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestXxx` | `internal/.../xxx_test.go` | [description] | |
| `TestVPPLearnedAddressesSparedOnReconcile` | `internal/plugins/iface/vpp/reconcile_test.go` | AC-1: a learned and a leased address on a VPP interface survive `reconcileOnReadyWithJournal`, a config-removed static address does not | |
| `TestRegistryReconcileWaitsForOwedApply` | `internal/component/iface/config_apply_deferred_test.go` | AC-2: a registry event while an apply is owed makes no backend call and keeps the owed record; the later `applyOwedConfig` applies the registered address | |
| `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease` | `internal/component/iface/reconcile_learned_test.go` | AC-3: zero-lifetime registered lease and `fe80::` survive a commit, a dropped configured address does not | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| [field] | [min-max] | [value] | [value or N/A] | [value or N/A] |

### Functional Tests
<!-- REQUIRED: a unit test proves the algorithm, a .ci proves the user can reach
     the feature. New RPCs/APIs are never covered by unit tests alone.
     Structure: ai/patterns/functional-test.md -->
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `test-xxx` | `test/.../*.ci` | [what the user expects to happen] | |
| `vpp-iface-learned-address-survives-commit` (planned) | `test/vpp/vpp-iface-learned-address-survives-commit.ci` | AC-1: on the VPP backend, an address learned by the DHCP client is still on the interface after an unrelated commit, and a static address removed from the config is gone | |

### Interop Tests (Scope: protocol)
<!-- REQUIRED when wire-visible behavior changes. See
     ai/rules/interop-and-goal-validation.md, including the vacuity traps: prove
     the test FAILS when the behavior under test is reverted. -->
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `NN-feature-peer` | `test/interop/scenarios/` | [FRR/BIRD/GoBGP/strongSwan] | [protocol behavior validated] | |

## Files to Modify
<!-- MUST include feature code (internal/*, cmd/*), not only test files.
     Check each file's // Design: annotation: if the change alters behavior the
     referenced architecture doc describes, list that doc here too. -->
- `internal/...` - [feature changes]
- `internal/plugins/iface/vpp/query.go` - AC-1: report `AddrInfo.ValidLifetime` on the VPP address read
- `internal/component/iface/config_apply.go` - AC-1: the reconcile reads the VPP lifetimes as it reads the kernel's

## Files to Create
- `internal/...` - [new feature file]
- `test/.../*.ci` - [functional test for end-user behavior]

### Integration Checklist
<!-- Answer every row Yes / No / N-A. Never leave a bare marker: an unanswered
     row is indistinguishable from a forgotten one. N-A needs a reason. -->
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | | `internal/component/<name>/yang/` or the owning plugin's `yang/`. Read `ai/rules/config.md` (YANG vs env var) and `ai/rules/config.md` (naming) |
| YANG validation constraints | | Every leaf takes maximum native validation: `range`, `length`, `pattern`, `enumeration`, `type` from `ze-types.yang`. See `ai/patterns/config-option.md` |
| YANG custom validators | | Where native constraints are insufficient: `ze:validate` + `ValidateFn` + `CompleteFn` for completion |
| CLI commands/flags | | `cmd/ze/*/main.go` or subcommand files |
| CLI grammar (keyword before value) | | `ai/rules/cli.md` |
| Editor autocomplete | | Automatic for YANG enum/type leaves. Dynamic values need `CompleteFn` |
| Functional test for new RPC/API | | `test/plugin/*.ci` or `test/decode/*.ci` |
| Pipe completeness | | Route output through `ApplyPipes`/`ProcessPipes` per `ai/rules/cli.md` |
| Env var registration | | YANG leaves under `environment/` need a matching `ze.<name>.<leaf>` via `env.MustRegister()` |
| Doctor check for runtime dependencies | | Any new file path, socket, service, kernel module, listen port, procfs/sysctl, netlink socket, binary, or certificate: owning-package check + `internal/core/diagnostic/codes.go` + unit and functional test (`ai/rules/repo-maintenance.md`) |
| Prometheus counters/metrics | | Observable state: define, register, and list the metric names and labels here |
| BGP family surface (new SAFI / capability / attribute) | | The 12-section checklist in `ai/patterns/bgp-family.md` -- read it and record the answers there, not inline |

### Documentation Update Checklist (BLOCKING)
<!-- Answer every row Yes / No / N-A. A No must be backed by a source-aware
     check, not a guess: at minimum grep docs/ for source anchors pointing at the
     files you changed. Any factual doc change carries a source anchor. -->
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | | `features/<id>.md` (renders `docs/features.md`); `./le feature report` shows its level and the gap to the next |
| 2 | Config syntax changed? | | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | | `docs/architecture/api/commands.md` |
| 5 | Plugin added/changed? | | `docs/guide/plugins.md` |
| 6 | Has a user guide page? | | `docs/guide/<topic>.md` |
| 7 | Wire format changed? | | `docs/architecture/wire/*.md` |
| 8 | Plugin SDK/protocol changed? | | `ai/rules/plugins.md`, `docs/architecture/api/process-protocol.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | | `rfc/short/rfcNNNN.md` and the `docs/features/rfc-status.md` row, with source anchors |
| 10 | Test infrastructure changed? | | `docs/functional-tests.md` |
| 11 | Affects daemon comparison? | | `docs/comparison.md` |
| 12 | Internal architecture changed? | | `docs/architecture/core-design.md` or subsystem doc |
| 13 | Route metadata keys added/changed? | | `docs/architecture/meta/README.md`, `docs/architecture/meta/<plugin>.md` |
| 14 | Prometheus counters added/changed? | | `docs/plugin-development/metrics.md` or subsystem telemetry doc |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | | `docs/plugin-overview.md`, `docs/features/plugins.md`, `docs/guide/status.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | | DERIVED, do not answer from memory: `./le spec citation anchors spec plan/<work-folder>/spec-<name>.md` lists them. A doc DECLARED by a changed file's `// Design:` header BLOCKS until named here; a doc that only `<!-- source: -->` mentions it is advisory. Naming it as unaffected, with the reason, satisfies the check |
| 17 | Existing docs show config/CLI/API examples for this area? | | Verify examples against YANG/parser/handler and update stale syntax |

## Implementation Steps

<!-- Concrete phases of work, not a restatement of the /ze-implement stages
     (those live in the skill). Phase 1 is ALWAYS wiring. Order by dependency:
     schema before resolution, resolution before CLI. Each phase follows TDD
     (write test -> fail -> implement -> pass) and ends with a self-critical
     review; fix what it finds before starting the next phase. -->

1. **Phase: Wiring (MANDATORY FIRST)** -- register entry points, write failing wiring tests
   - Tests: [wiring test names from the Wiring Test table]
   - Files: [register.go, handler skeleton, route registration]
   - Verify: the entry point exists and is reachable. The wiring test fails because the feature is a stub
2. **Phase: [name]** -- [what to implement]
   - Tests: [test names from the TDD Plan]
   - Files: [files from Files to Modify]
   - Verify: tests fail → implement → tests pass → wiring test progresses

### Critical Review Checklist

<!-- Feature-SPECIFIC checks. The generic ones in ai/rules/quality.md always
     apply and are not repeated here. A row that would read the same on any spec
     is not worth a row. -->
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | [feature-specific, for example "merge order correct", "error messages name the offending value"] |
| Naming | [feature-specific, for example "JSON keys kebab-case", "YANG leaf matches env var leaf"] |
| Data flow | [feature-specific, for example "resolution in X only, reactor unaware of Y"] |
| Rule: [relevant rule] | [what to check] |

### Deliverables Checklist

<!-- Every deliverable with a command that proves it. "Looks done" is not a
     verification method. -->
| Deliverable | Verification method |
|-------------|---------------------|
| [concrete thing that must exist] | [grep/ls/test command] |

### Security Review Checklist

<!-- Feature-specific: untrusted input, injection, resource exhaustion, error
     leakage, authorization that could fail open. -->
| Check | What to look for |
|-------|-----------------|
| Input validation | [what inputs need validation and how] |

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
<!-- LIVE: write immediately when you learn something. Route each lesson to its
     governing surface under ai/rules/planning.md. A problem-class journal row
     is appropriate only when no surface governs the lesson yet; closure alone
     requires no lesson artifact. -->

## Owned journal rows
<!-- Every open journal row this spec will fix, one line each; `./le commit create`
     refuses an open row no spec lists (plan/journal/README.md, "Owned rows"). -->
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `silent-fall-through.md` | 2026-10-23 | the DHCPv6 client on the VPP backend performs and reads no DAD |
| `reconciler-claims-state-another-owner-installed.md` | 2026-10-18 | AC-1: `reconcileOnReadyWithJournal` on VPP, where no address lifetime is reported (moved in from `spec-network-services-1-iface-dataplane-defects`) |
| `reconciler-repairs-against-a-stale-snapshot.md` | 2026-10-17 | AC-2: `reconcileOnRegistryChange` ignores `applyIsOwed` (moved in from `spec-single-owner-reload-reconcile-2-iface-reconcile`) |

## Key Design Decisions
<!-- "Chose X over Y because Z." The rejected alternative is the valuable half. -->
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|

## Known Limitations
<!-- Deliberate scope boundaries. Anything here that is actually outstanding work
     is not a limitation: write it as its own spec, in the bucket that item
     belongs to, and name that spec here (ai/rules/planning.md). -->
- [What was deliberately not done and why]

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code.
MUST document: validation rules, error conditions, state transitions, timer
constraints, message ordering, and every MUST/MUST NOT.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test (N-A when Scope is tooling or docs, which delete that section)
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches, and `./le verify current fast`. The full gate (`./le verify current`, which is `./le verify worktree` at HEAD) runs once, over the closing commits, after commit A (`/ze-close` step 6f), and never before it: it judges HEAD, which does not hold the work until then. A red there gets a fix commit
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
