# Spec: tunnel-outer-ttl-on-the-vpp-backend

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Unsupported VPP TTL is already refused; backend support is the remaining capability extension. AC-1 (VPP GRE, IPIP and VXLAN tunnel create idempotency, a correctness defect) moved in on 2026-11-28 from `plan/release/fixes/spec-network-services-1-iface-dataplane-defects.md` AC-13, post-release by the owner's ruling of that day (voice-transcribed: "VPP is for post-release"; "we do not have the time to complete VPP before the release"; `ai/META-DECISIONS.md`, Goal and scope). It stays owed before VPP is announced as supported |
| Scope | plugin |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-11-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**What the operator is promised.**
`internal/component/iface/yang/ze-iface-conf.yang` declares `leaf ttl` on the
`gre`, `gretap` and `ipip` tunnel kinds, typed `uint8`, defaulting to 64, with
the description "Outer-header TTL. 0 = inherit from the inner packet". A reader
takes `ttl 32` to set the outer IPv4 TTL on every packet the tunnel
encapsulates. The interface subtree carries one `backend` selector for the whole
daemon, so a reader also takes the leaf to work whichever dataplane carries the
tunnel.

**What Ze does instead.** On the kernel backend the leaf works:
`internal/plugins/iface/netlink/tunnel_linux.go` writes `link.Ttl = spec.TTL`
for each of the three kinds. On the VPP backend it does not, and the refusal for
that case has landed. Commit `d4a3b84f21` put `ze:backend "kernel"` on the three
leaves, so the data-plane verdict `refuseDataPlaneMismatches` (`internal/component/config/dataplane_verdict.go`) refuses
a VPP-backed tunnel that names any `ttl` value, and names the leaf path, the
active backend, and the backends that implement it. The accepted-and-ignored
half of the defect is therefore closed, and what remains is that the leaf does
not work under VPP at all. The producer says why. `createGRETunnel` and
`createIPIPTunnel` (`internal/plugins/iface/vpp/tunnel.go`) build a
`gre.GreTunnel` and an `ipip.IpipTunnel`, and neither type carries a hop limit.
`GreTunnel` and `GreTunnelV2`
(`vendor/go.fd.io/govpp/binapi/gre/gre.ba.go`) carry type, mode, flags, session
id, instance, outer table id, interface index, src and dst, and V2 adds key.
`IpipTunnel` (`vendor/go.fd.io/govpp/binapi/ipip/ipip.ba.go`) carries instance,
src, dst, interface index, table id, flags, mode and dscp. The one vendored type
that carries a `HopLimit` field is `tunnel_types.Tunnel`
(`vendor/go.fd.io/govpp/binapi/tunnel_types/tunnel_types.ba.go`), and no gre or
ipip message takes it.

**What closing it means.** The refusal exists, so the two ends of the choice are
not build-or-refuse. They are: publish the leaf as kernel-only and leave the
refusal as the answer, or carry the outer TTL through the VPP binapi so one
config works on both backends. Neither is obviously right, and the reason is
that the second is not a change Ze can make alone. The vendored binapi is
generated from the VPP API, so a hop limit on `gre_tunnel_add_del` or
`ipip_add_tunnel` needs VPP itself to carry one, followed by a binapi
regeneration and a VPP version floor. The flag Ze already has does not substitute
for it: `TUNNEL_API_ENCAP_DECAP_FLAG_ENCAP_COPY_HOP_LIMIT` copies the inner hop
limit, which is exactly the `0` case of this leaf and no other value, and the
comment above the annotated leaf records that Ze does not set it. So a cheaper
third option exists and the design has to rule on it: honor `ttl 0` under VPP
through that flag and keep refusing every non-zero value. That option makes one
enum-like value work and leaves 255 refused, which splits one leaf across two
behaviors, and `ai/rules/simplicity.md` is the rule that decides whether the
split earns its place. The parity decision belongs to the owner, because it sets
whether Ze owes VPP feature parity per leaf or publishes per-backend support.

**Owner decision, 2026-09-06: "The VPP API is what it is."** Parity is not
pursued. `GreTunnelV2` and `IpipTunnel` carry no hop limit, only
`tunnel_types.Tunnel` does, and no gre or ipip message takes it, so parity needs
a VPP API change and a binapi regeneration that Ze does not control.

The operator-facing half is already closed. `d4a3b84f21` annotates the three
`ttl` leaves `ze:backend "kernel"`, so a commit that names a `ttl` on a
vpp-backed tunnel is refused rather than silently dropped, which is what
the walk of `ze:backend` annotations (`walkBackendFeaturesTree`,
`internal/component/config/backend_gate.go`) exists for. An operator now meets a message instead of a silent no-op.

That left this spec holding only the parity the owner declined, so it was
parked at `deferred` until 2026-11-28. It also no longer passes the `plan/immediate/` test, since
no operator meets it as a bug; relocating it is the owner's re-reading to make
(`plan/README.md`), so it stays here until then.

**Moved in on 2026-11-28: VPP tunnel create idempotency (AC-1).** AC-13 of
`plan/release/fixes/spec-network-services-1-iface-dataplane-defects.md` moved
here with its journal row (`identifier-reused-after-its-owner-is-gone`,
2026-08-19), because VPP is post-release by the owner's ruling of that day
(`ai/META-DECISIONS.md`, Goal and scope). The owner decision of 2026-09-06
above covers the TTL parity only: it declines no part of AC-1, which is an
owed correctness defect on the same producer. Owed work is not parked, so the
spec's status moved from `deferred` to `design` that day: AC-1 is the work it
now holds, owed before VPP is announced as supported, and its design is not
yet approved. `createGRETunnel`, `createIPIPTunnel`
(`internal/plugins/iface/vpp/tunnel.go`) and `createVxlanTunnel`
(`internal/plugins/iface/vpp/vxlan.go`) send their VPP add message on every
apply without checking `b.names.lookupIndex(spec.Name)`
(`internal/plugins/iface/vpp/naming.go`): a repeated apply creates a second
VPP interface, leaves a deleter aimed at the first, and a delete leaves a
stale reverse entry in `nameMap`. `ensureWireguardInterface`
(`internal/plugins/iface/vpp/wireguard.go`) already checks `lookupIndex` and
returns the existing index.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress.
     Capture what you learned as -> Decision: / -> Constraint: annotations, which
     survive compaction; track reading progress in the session state file. -->

### Architecture Docs
- [ ] `docs/architecture/<doc>.md` - [why relevant]
  → Decision: [specific architectural decision that constrains this spec]
  → Constraint: [specific rule from the doc that applies here]

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfcNNNN.md` - [why relevant]
  → Constraint: [specific RFC rule that applies here]

**Key insights:** (minimal context to resume after compaction)
- [insight from docs]

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `path/to/file.go` - [what it currently does]
- [ ] `internal/plugins/iface/vpp/tunnel.go` and `vxlan.go` - (AC-1, moved in) `createGRETunnel`, `createIPIPTunnel` and `createVxlanTunnel` send VPP add messages on every apply without checking `b.names.lookupIndex(spec.Name)` and leave stale reverse entries in `nameMap` on delete, unlike `ensureWireguardInterface`.
- [ ] `internal/plugins/iface/vpp/naming.go` - (AC-1, moved in) `nameMap.lookupIndex` and `Remove` are the existence check and the cleanup the creates and the delete do not call.

**Behavior to preserve:** (unless the user explicitly said to change it)
- [output format, function signature, or `.ci` expectation callers depend on]

**Behavior to change:** (only what the user asked for)
- [list, or "None - preserve all existing behavior"]

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The VPP backend's name map | `internal/plugins/iface/vpp/naming.go`, `nameMap.lookupIndex`, `nameMap.Remove` | Holds the forward (Ze name to VPP interface index) and reverse entries of every interface the VPP backend created | Extends: AC-1 has the GRE, IPIP and VXLAN creates call `lookupIndex` first, and their delete call `Remove` |
| The idempotent WireGuard create | `internal/plugins/iface/vpp/wireguard.go`, `ensureWireguardInterface` | Returns the existing index when `lookupIndex` already holds the name, and creates nothing | Extends: AC-1 gives the three tunnel creates the same shape, rather than a second existence check |
| The commit-time backend feature gate | `internal/component/config/dataplane_verdict.go`, `refuseDataPlaneMismatches` (called from `loader.go` and `plugin_verify.go`), whose `evaluateBackendFeatureWalkEntries` runs `walkBackendFeaturesTree` (`backend_gate.go`) over the `ze:backend "kernel"` annotations of the `ttl` leaves in `internal/component/iface/yang/ze-iface-conf.yang` (`docs/architecture/core-design.md`, section 14a) | Refuses a VPP-backed tunnel config that names a `ttl`, with the leaf path and the backends that implement it | Does not apply to AC-1. It stays the answer to the TTL parity, which the owner declined on 2026-09-06 |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Operator config, at commit. The `ttl` leaf inside the `gre`, `gretap` or
  `ipip` case of the tunnel `kind` choice, under `interface`
  (`internal/component/iface/yang/ze-iface-conf.yang`), on a daemon whose
  `interface > backend` leaf names `vpp`.
- Format at entry: the `interface` subtree as `[]sdk.ConfigSection`, each
  leaf value arriving as a string. `parseTunnelLeaves`
  (`internal/component/iface/config.go`) reads `caseMap["ttl"]`,
  `strconv.ParseUint`s it into `spec.TTL` and sets `spec.TTLSet`.
- The second entry point is the packet: the outer IPv4 header VPP writes on
  every encapsulated packet is where the operator observes the value, or its
  absence.

### Transformation Path
1. `parseTunnelLeaves` fills `iface.TunnelSpec.TTL` and `TTLSet`
   (`internal/component/iface/tunnel.go`), which is backend-neutral.
2. `validateBackendGate` (`internal/component/iface/register.go`) runs
   `config.ValidateBackendFeaturesJSON` over the same section against the
   `ze:backend` annotation on the leaf. The three leaves carry
   `ze:backend "kernel"` since `d4a3b84f21`, so a VPP-backed commit naming any
   `ttl` value is refused here, with the leaf path and the active backend. The
   spec's remaining work sits BEHIND this refusal.
3. On the kernel backend the spec reaches
   `internal/plugins/iface/netlink/tunnel_linux.go`, which writes
   `link.Ttl = spec.TTL` under `if spec.TTLSet` for each kind, and the value
   reaches the kernel link.
4. On the VPP backend the spec reaches
   `(*vppBackendImpl).CreateTunnel` (`internal/plugins/iface/vpp/tunnel.go`),
   which dispatches on `spec.Kind` to `createGRETunnel` or `createIPIPTunnel`.
5. Those two build a `gre.GreTunnel` (type, mode, src, dst) and an
   `ipip.IpipTunnel`, and send `gre.GreTunnelAddDel` / the ipip add message on
   the binapi channel. Neither struct has a field for a hop limit, so
   `spec.TTL` has no destination and the path ends without carrying it.
6. The one vendored type with a `HopLimit` field is `tunnel_types.Tunnel`
   (`vendor/go.fd.io/govpp/binapi/tunnel_types/tunnel_types.ba.go`), and no gre
   or ipip message takes it. This is the boundary the design decision sits on.
7. **VPP tunnel idempotency (AC-1, moved in):** Check `b.names.lookupIndex(spec.Name)` at the start of `createGRETunnel`, `createIPIPTunnel` and `createVxlanTunnel` (returning nil when already present), and make the delete call `b.names.Remove(name)` so no stale reverse entry remains in `nameMap`.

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
| Registration over hardcoding: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |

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

## Acceptance Criteria

<!-- Define BEFORE implementation. Each row is a testable assertion, stated as
     observable behavior, never as the mechanism used to reach it. -->
| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Moved in on 2026-11-28 from AC-13 of `plan/release/fixes/spec-network-services-1-iface-dataplane-defects.md`: GRE, IPIP and VXLAN tunnel configs are applied repeatedly and then deleted on the VPP backend | `createGRETunnel`, `createIPIPTunnel` and `createVxlanTunnel` check `b.names.lookupIndex(spec.Name)`, so repeated applies create each VPP interface exactly once; deleting one releases the index and clears its reverse entry through `b.names.Remove(name)`. A new tunnel whose name is absent from `nameMap` still gets a fresh VPP interface index with its forward and reverse entries |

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
| `TestVPPTunnelCreateIdempotentAndDeleteCleansNameMap` | `internal/plugins/iface/vpp/tunnel_test.go` | AC-1: a second apply of each kind sends no add message and returns the first index; a delete leaves no reverse entry in `nameMap` | |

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
| `vpp-tunnel-reapply-creates-once` (planned) | `test/vpp/vpp-tunnel-reapply-creates-once.ci` | AC-1: on the VPP backend, a GRE, an IPIP and a VXLAN tunnel survive a second commit of the same config as one VPP interface each, and deleting one leaves no interface behind; a regression guard beside the existing `test/vpp/vpp-iface-create.ci` | |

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
- `internal/plugins/iface/vpp/tunnel.go` - AC-1: existence check in `createGRETunnel` and `createIPIPTunnel`, `nameMap` cleanup on delete
- `internal/plugins/iface/vpp/vxlan.go` - AC-1: existence check in `createVxlanTunnel`
- `internal/plugins/iface/vpp/naming.go` - AC-1: `lookupIndex` and `Remove` as the creates and the delete call them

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
| 1 | New user-facing feature? | | `docs/features.md` |
| 2 | Config syntax changed? | | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | | `docs/architecture/api/commands.md` |
| 5 | Plugin added/changed? | | `docs/guide/plugins.md` |
| 6 | Has a user guide page? | | `docs/guide/<topic>.md` |
| 7 | Wire format changed? | | `docs/architecture/wire/*.md` |
| 8 | Plugin SDK/protocol changed? | | `ai/rules/plugins.md`, `docs/architecture/api/process-protocol.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | | `standards/rfc/short/rfcNNNN.md` and the `docs/features/rfc-status.md` row, with source anchors |
| 10 | Test infrastructure changed? | | `docs/functional-tests.md` |
| 11 | Affects daemon comparison? | | `docs/comparison.md` |
| 12 | Internal architecture changed? | | `docs/architecture/core-design.md` or subsystem doc |
| 13 | Route metadata keys added/changed? | | `docs/architecture/meta/README.md`, `docs/architecture/meta/<plugin>.md` |
| 14 | Prometheus counters added/changed? | | `docs/plugin-development/metrics.md` or subsystem telemetry doc |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | | `docs/plugin-overview.md`, `docs/features/plugins.md`, `docs/guide/status.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | | DERIVED, do not answer from memory: `./le spec citation anchors spec plan/<this-spec>.md` lists them. A doc DECLARED by a changed file's `// Design:` header BLOCKS until named here; a doc that only `<!-- source: -->` mentions it is advisory. Naming it as unaffected, with the reason, satisfies the check |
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

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/features/interfaces.md` | Tunnel Reload Behaviour | the `// Design:` page of `internal/plugins/iface/vpp/tunnel.go` and `vxlan.go` | Tunnels whose spec is unchanged are left alone; when no previous spec is available and a tunnel of the configured kind holds the name, Ze keeps it | agrees | AC-1 gives the VPP creates the same answer: a name `nameMap` already holds is kept, not created a second time. The page describes the kernel path; whether it gains a VPP sentence is decided at design |
| `docs/features/interfaces.md` | Design decisions | decisions of 2026-11-22 on `docs/features/interfaces.md` | `ze init` claims every discovered device by default; `ze init --confirm` takes only an explicit answer | silent | Neither AC-1 nor the TTL parity touches `ze init` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 on `docs/research/vpp-deployment-reference.md` | Form (1) adopts a live VPP on the presence of data and reconciles in the background, as the iface reconcile does; a mismatch it finds is repaired | agrees | AC-1 is what makes that background re-apply safe for tunnels: re-applying an adopted VPP's tunnels creates no second interface |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 on `docs/research/vpp-deployment-reference.md` | VPP is post-release: no VPP work, test or evidence holds the first release | agrees | This spec is post-release; AC-1 moved here from a release spec for that reason |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the other rows of 2026-11-23 and 2026-11-28 (supervision, loss declaration, restart, withdrawal, pidfd unit check, packaging, v26 patch port, appliance image, nFPM) | VPP supervision, recovery and packaging | silent | Neither AC-1 nor the TTL parity touches VPP supervision, recovery or packaging |

## Design Insights
<!-- LIVE: write immediately when you learn something. At closure these route to
     a subsystem arch doc, a rule, or the learned summary. -->

## Owned journal rows
<!-- Every open journal row this spec will fix, one line each; `./le commit create`
     refuses an open row no spec lists (plan/journal/README.md, "Owned rows"). -->
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `identifier-reused-after-its-owner-is-gone.md` | 2026-08-19 | AC-1: vpp `createGRETunnel`, `createIPIPTunnel`, `createVxlanTunnel` create on every apply (moved in from `spec-network-services-1-iface-dataplane-defects`) |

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
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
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
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] `./le verify worktree` passes. It runs every stage against a COMMIT in a throwaway worktree, which is the pre-commit gate (`ai/rules/git-safety.md`). An in-place `./le verify current` is void the moment the tree moves under it
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes (all 6 checks in `ai/rules/quality.md`)
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/session/review.go`
- [ ] Learned summary written to `plan/learned/NNN-<name>.md`
- [ ] **Commit A:** code + tests + docs + spec + learned summary
- [ ] **Commit B:** `git rm plan/<spec>` only (commit A preserves the spec in history)
