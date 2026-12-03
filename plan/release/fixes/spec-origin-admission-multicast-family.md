# Spec: origin-admission-multicast-family

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Redistribution admission refuses IPv4 multicast prefixes (`224.1.1.0/24`) before dispatch in the shipped `forward-mpreach-nexthop-self-two-peer` functional scenario even though IPv4 multicast (SAFI 2) is registered and BGP redistribution supports it. BGP is a first-release supported protocol. |
| RFC gaps | - |
| Depends | Provenance: surfaced during wider Linux verification under `spec-yang-enum-vocabulary-agreement-gate` (2026-11-29). |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-03 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Symptom.** In `test/plugin/forward-mpreach-nexthop-self-two-peer.ci`, `fakel2tp` offers `224.1.1.0/24` under `ipv4/multicast` through `redistribute { destination bgp { import l2tp { filters [ redistribute-bgp-l2tp ]; final accept; } } }`. Neither BGP peer (`127.0.0.1` via local `127.0.0.4`, `127.0.0.2` via local `127.0.0.5`) receives the MP_REACH_NLRI UPDATE.

**Root cause.** Three layers of the accepted-redistribution admission path restrict the family to IPv4 and IPv6 unicast only:
1. `internal/core/ipc/yang/ze-plugin-callback.yang` (`grouping origin-admission-identity`, `leaf family`) restricts the leaf to 12 characters matching `ipv[46]/unicast`.
2. `pkg/plugin/rpc/origin_admission_lookup.go` (`OriginAdmissionLookupInput.Validate`) accepts only `"ipv4/unicast"` and `"ipv6/unicast"`, returning an error for any other registered family.
3. `internal/component/bgp/redistribute/admission.go` (`bgpAcceptedSource`) accepts only `family.IPv4Unicast` and `family.IPv6Unicast` even though `bgpAcceptedKey` already carries `family.Family`, and `internal/component/bgp/reactor/origin_admission.go` (`originAdmissionPrefix`) refuses every family other than `family.IPv4Unicast` and `family.IPv6Unicast`.

**Intended fix.** Admit the registered IPv4 and IPv6 multicast prefix families alongside unicast across `ze-plugin-callback.yang`, `OriginAdmissionLookupInput.Validate`, `bgpAcceptedSource`, and `originAdmissionPrefix`, keeping unicast and multicast accepted records for an identical prefix distinct across announcement, lookup, and withdrawal, and restore green execution of `test/plugin/forward-mpreach-nexthop-self-two-peer.ci`.

## Required Reading

- [ ] `ai/doors/system.md` - platform boundaries and public `pkg/` wire contract
  → Constraint: `pkg/plugin/rpc` changes are wire-contract changes affecting external plugins as well as internal ones
- [ ] `ai/doors/bgp-engine.md` - BGP reactor boundaries and MP_REACH encoding
  → Constraint: native NLRI prefix decoding must enforce canonical masked prefixes and reject ADD-PATH identity on accepted redistribution records
- [ ] `ai/doors/plugin-infra.md` - `ze-plugin-callback.yang` RPC contract and `OriginAdmissionLookup` validation
  → Constraint: YANG schema and `rpc.OriginAdmissionLookupInput.Validate` must agree on accepted family values
- [ ] `docs/architecture/api/process-protocol.md` - accepted redistribution boundary and `origin-admission-lookup` contract
  → Decision: original accepted snapshots are queried independently of source-producer authority

## Current Behavior

**Source files read:**
- [ ] `internal/core/ipc/yang/ze-plugin-callback.yang` - `grouping origin-admission-identity` declares `leaf family` with `length "12..12"` and `pattern "ipv[46]/unicast"`, rejecting `ipv4/multicast` and `ipv6/multicast`.
- [ ] `pkg/plugin/rpc/origin_admission_lookup.go` - `OriginAdmissionLookupInput.Validate` switches on `"ipv4/unicast"` and `"ipv6/unicast"` only, rejecting every other family with `"origin-admission-lookup family is not a unicast prefix family"`.
- [ ] `internal/component/bgp/redistribute/admission.go` - `bgpAcceptedKey` carries `family family.Family`, and `bgpAcceptedRecords.lookup` compares `input.Family != fam.String()`, but `bgpAcceptedSource` rejects every family other than `family.IPv4Unicast` and `family.IPv6Unicast`.
- [ ] `internal/component/bgp/reactor/origin_admission.go` - `originAdmissionPrefix` decodes IPv4 and IPv6 prefixes only when `n.Family()` is `family.IPv4Unicast` or `family.IPv6Unicast`, refusing multicast with `"accepted redistribution uses only native unicast prefixes"`.
- [ ] `test/plugin/forward-mpreach-nexthop-self-two-peer.ci` - configures L2TP-to-BGP redistribution for `ipv4/multicast` (`224.1.1.0/24`) to two peers expecting distinct MP_REACH next hops (`127.0.0.4` and `127.0.0.5`).

**Behavior to preserve:**
- Canonical masked prefix checks (rejecting host bits, IPv4-mapped IPv6 addresses, and address-family mismatches between IPv4/IPv6 families and prefix address kind).
- Rejection of ADD-PATH path identifiers on accepted redistribution records in `originAdmissionPrefix`.
- Rejection of unknown or non-IP-prefix families in `OriginAdmissionLookupInput.Validate`, `bgpAcceptedSource`, and `originAdmissionPrefix`.

**Behavior to change:**
- Admit `ipv4/multicast` (and `ipv6/multicast` if in scope during design) across `ze-plugin-callback.yang`, `OriginAdmissionLookupInput.Validate`, `bgpAcceptedSource`, and `originAdmissionPrefix`, matching IPv4 families to IPv4 prefixes and IPv6 families to non-4-in-6 IPv6 prefixes.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Accepted-record key and store | `internal/component/bgp/redistribute/admission.go` `bgpAcceptedKey`, `bgpAcceptedRecords` | Indexes accepted records by `(family, protocol, instance, table, prefix)` and checks exact family match on lookup | Extends: widens `bgpAcceptedSource` family check to admit registered IP multicast family while preserving per-family key isolation |
| Origin admission callback contract | `internal/core/ipc/yang/ze-plugin-callback.yang` `origin-admission-identity`; `pkg/plugin/rpc/origin_admission_lookup.go` `OriginAdmissionLookupInput.Validate` | Validates callback family, canonical prefix, and family/prefix address-kind match | Extends: widens YANG family constraint and Go validation switch to admit multicast prefix family |
| Reactor accepted-origin prefix decoder | `internal/component/bgp/reactor/origin_admission.go` `originAdmissionPrefix`, `originSourceFromAdmission` | Decodes native NLRI wire bytes into canonical `netip.Prefix` and queries `OriginAdmissionLookup` with `n.Family().String()` | Extends: decodes IPv4/IPv6 multicast NLRI prefixes with the same wire-length and mask checks used for unicast |

## Design documents

<!-- DERIVED: run `./le spec design documents spec plan/release/fixes/spec-origin-admission-multicast-family.md` when moving this spec to design. -->

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| (to be populated during design) | - | - | - | - | - |

## Data Flow

### Entry Point
- Redistributed route event (`fakel2tp` or another redistribution source) carrying an `ipv4/multicast` prefix into `redistribute` targeting BGP.

### Transformation Path
1. `internal/component/bgp/redistribute/admission.go` `bgpAcceptedRecords.offer` -> `bgpAcceptedSource` validates family and prefix and stores a record keyed by `bgpAcceptedKey` (including `family.Family`).
2. BGP update dispatch reaches `internal/component/bgp/reactor/origin_admission.go` `originSourceFromAdmission` -> `originAdmissionPrefix`, which decodes the native NLRI and calls `OriginAdmissionLookup`.
3. `pkg/plugin/rpc/origin_admission_lookup.go` `OriginAdmissionLookupInput.Validate` and `OriginAdmissionLookupOutput.Validate` check the callback payload against `ze-plugin-callback.yang` `origin-admission-identity`.
4. Reactor encodes MP_REACH_NLRI with per-session next-hop-self (`127.0.0.4` / `127.0.0.5`) to each negotiated peer.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| BGP reactor → accepting redistribute process | `ze-plugin-callback:origin-admission-lookup` over DirectBridge or TLS RPC | No |

### Integration Points
- `internal/core/family` (`family.IPv4Multicast`, `family.IPv6Multicast`)
- `internal/core/ipc/yang/ze-plugin-callback.yang`
- `pkg/plugin/rpc/origin_admission_lookup.go`
- `internal/component/bgp/redistribute/admission.go`
- `internal/component/bgp/reactor/origin_admission.go`

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | `bgpAcceptedRecords` already isolates identical prefixes across unicast and multicast because `bgpAcceptedKey` includes `family.Family` | `internal/component/bgp/redistribute/admission.go` `bgpAcceptedKey` | Unit test admitting and withdrawing the same prefix under both `ipv4/unicast` and `ipv4/multicast` | unvalidated |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| L2TP redistribution of `224.1.1.0/24` under `ipv4/multicast` | → | `bgpAcceptedSource`, `originAdmissionPrefix`, `OriginAdmissionLookupInput.Validate` | `test/plugin/forward-mpreach-nexthop-self-two-peer.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Redistributed `ipv4/multicast` route (`224.1.1.0/24`) offered to BGP peers negotiating `ipv4/multicast` | `bgpAcceptedSource`, `OriginAdmissionLookupInput.Validate`, `ze-plugin-callback.yang`, and `originAdmissionPrefix` admit the route, and each peer receives MP_REACH_NLRI with its session next hop (`test/plugin/forward-mpreach-nexthop-self-two-peer.ci` passes) |
| AC-2 | Identical prefix admitted under both unicast and multicast, then withdrawn from one family | Each family keeps a distinct accepted record, lookup matches family exactly, and withdrawing one family leaves the other family's record intact |
| AC-3 | Malformed family/prefix pairs (IPv6 prefix with `ipv4/multicast`, host bits set, unregistered family) | Validation fails closed across YANG, `OriginAdmissionLookupInput.Validate`, `bgpAcceptedSource`, and `originAdmissionPrefix` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestOriginAdmissionLookupMulticastFamily` | `OriginAdmissionLookupInput.Validate` accepts canonical multicast prefix and rejects address-kind mismatch / host bits | |
| `TestBGPAcceptedRecordsUnicastMulticastIsolation` | Identical prefix admitted under unicast and multicast keeps distinct records across announce, lookup, and withdrawal | |
| `TestOriginAdmissionPrefixMulticast` | `originAdmissionPrefix` decodes `family.IPv4Multicast` wire NLRI and rejects host bits / ADD-PATH | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `forward-mpreach-nexthop-self-two-peer` | `test/plugin/forward-mpreach-nexthop-self-two-peer.ci` | Redistributed `ipv4/multicast` route fans out to two peers with distinct per-session MP_REACH next hops | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| (confirm during design whether existing MP_REACH multicast interop scenario covers redistributed multicast or a dedicated scenario is required) | `test/interop/scenarios/` | FRR / BIRD | MP_REACH_NLRI IPv4 multicast advertisement accepted by peer daemon | |

## Subsystems changed
- `internal/core/ipc/yang` - widen `origin-admission-identity` `leaf family` pattern to admit multicast prefix families
- `pkg/plugin/rpc` - widen `OriginAdmissionLookupInput.Validate` to accept multicast prefix families with address-kind checks
- `internal/component/bgp/redistribute` - widen `bgpAcceptedSource` to admit registered IP multicast families
- `internal/component/bgp/reactor` - widen `originAdmissionPrefix` to decode native IP multicast NLRI prefixes

### Integration Checklist
- [ ] Applicable surfaces checked: `ze-plugin-callback.yang`, `origin_admission_lookup_schema_test.go`, `docs/architecture/api/process-protocol.md`

### Documentation Update Checklist
- [ ] Updated any doc whose `<!-- source: -->` or `// Design:` claim changed (verify via `./le spec citation anchors spec plan/release/fixes/spec-origin-admission-multicast-family.md`)

## Design presentation

### What changes
- Admit registered IP multicast families in the accepted-redistribution admission lookup and prefix decoder so redistributed multicast prefixes reach BGP peers.

### Before and after
- **Before:** Redistributing `224.1.1.0/24` under `ipv4/multicast` fails admission before dispatch because `origin-admission-identity`, `OriginAdmissionLookupInput.Validate`, `bgpAcceptedSource`, and `originAdmissionPrefix` accept only `ipv4/unicast` and `ipv6/unicast`.
- **After:** Redistributing `224.1.1.0/24` under `ipv4/multicast` passes admission and delivers MP_REACH_NLRI with per-session next hops while keeping unicast and multicast records of an identical prefix distinct.

### Alternatives set aside
- Bypassing `origin-admission-lookup` for multicast would drop the accepted-source provenance boundary for multicast redistribution.

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Design** -- finalize whether both `ipv4/multicast` and `ipv6/multicast` are admitted together, complete `## Design documents`, and pass `ze-design-judge`.
2. **Phase: Fix and prove** -- add unit tests covering multicast validation and unicast/multicast prefix isolation, update YANG/RPC/redistribute/reactor producers, and verify `test/plugin/forward-mpreach-nexthop-self-two-peer.ci` and scoped unit/lint checks pass.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `schema-omits-a-leaf-the-backend-supports.md` | 2026-11-29 | redistribution admission refuses IPv4 multicast before dispatch (`forward-mpreach-nexthop-self-two-peer`) |

## RFC Documentation (Scope: protocol)

Assess the fix on the default configuration path, preserve explicit options and extensions, name the configuration each claim covers, and test both paths.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4760 Section 3 (MP_REACH_NLRI) | Peer negotiating `ipv4/multicast` receives redistributed multicast prefixes in MP_REACH_NLRI with session next hop | Unicast redistribution (`ipv4/unicast`, `ipv6/unicast`) and explicit export next-hop policy | `test/plugin/forward-mpreach-nexthop-self-two-peer.ci` | Existing unicast redistribution and next-hop policy tests |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path ./pkg/plugin/rpc/ ./internal/component/bgp/redistribute/ ./internal/component/bgp/reactor/ ./internal/core/ipc/yang/` and `./le test plugin forward-mpreach-nexthop-self-two-peer`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove plan/release/fixes/spec-origin-admission-multicast-family.md`)
