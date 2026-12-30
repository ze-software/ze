# Spec: one-owner-per-domain-fact-1-bgp

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Shipped BGP paths answer one domain question differently depending on which copy a path reaches: an RFC 7705 migration session reads as EBGP to RIB best path and to the ASPA gate, and an AS_PATH ending in an AS_SET is read as a real origin on the RPKI rail without raw attributes. These are defects in implemented BGP capabilities |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-15 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Split on 2026-12-07 (4f7ffdb161) from the umbrella spec `one-owner-per-domain-fact`, which held BGP fixes, non-BGP fixes and tooling under one root cause. This child owns the BGP domain facts: umbrella AC-2 to AC-5, the BGP surfaces of umbrella AC-7 and AC-10, and the BGP rows the umbrella owned outside an AC. The non-BGP facts are `plan/release/fixes/spec-one-owner-per-domain-fact-2-non-bgp.md`; the fact-owner analyzer and the other tooling rows are `plan/post-release/engineering/spec-one-owner-per-domain-fact-tooling.md`.

**Root cause.** A BGP domain fact (who is an IBGP neighbour, what LOCAL_PREF Ze adds, how an RFC 6811 origin AS is derived, how a labelled withdrawal is framed, which families are CIDR, which next-hop a legacy family carries, how an event direction word parses) has no single owner. Each path that needs it writes its own copy, and a guard or a correction lands only on the copy its author was looking at.

**Goal.** Every BGP fact below is read from its one owner; every copy is deleted and its callers moved to the owner (no-layering, no wrapper). Where the owner already exists and is already on the wire to external plugins (the IBGP verdict, the RFC 8277 framing), the work deletes copies and reads the owner; it declares nothing new.

**Items** (their evidence is under Current Behavior):

1. IBGP rule (umbrella AC-2): every remaining `PeerAS`/`LocalAS` comparison reads the shipped `IsIBGP` verdict of `filterapi.InternalSession`.
2. Two stale comments (umbrella AC-2): the comment on `localPrefAllowedTo` and the one in `wireu/wellknown.go` say a session is internal when `LocalAS == PeerAS`, which is false for an RFC 7705 migration session; each is corrected to name `InternalSession` in the same change as item 1.
3. RFC 6811 origin AS (umbrella AC-3): one derivation, on the rail without raw attributes too.
4. RFC 8277 withdrawal framing (umbrella AC-4): every decoder asks `nlrisplit`.
5. LOCAL_PREF default (umbrella AC-5): one declared value.
6. BGP surfaces of umbrella AC-7: `update text` EVPN route types, the CIDR family set, the legacy next-hop rails, the mrt `direction` words.
7. BGP pairs of umbrella AC-10: the blackhole gate is open; simultaneous announce and withdraw landed (fb3251e5b5).
8. BGP rows the umbrella owned outside an AC: the `peer` selector declared twice, the MP_REACH next-hop reader, the forward pool's open-coded `releaseItem`, `Event.GetPeerGroup`, and `Reactor.findPeerByAddr` / `findPeerKeyByAddr` (`bgp/reactor/reactor_peers.go`) selecting one custom-port peer by map order among sessions to one address (transferred from `spec-cli-command-rationalization-show-bgp-peer` on closure).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` and the BGP doors `./le spec design documents` derives once Subsystems changed is declared
- [ ] `docs/architecture/route-selection.md` - the IBGP and neighbour-AS rules `neighborAS` implements
  → Constraint: plugins may run out of process, so an owner reachable only by a Go call does not serve an external plugin; plugins consume raw attributes through the shared accessor in `pkg/` or `internal/core`, and event JSON stays an output format
- [ ] `docs/architecture/core-design.md` - egress attribute modification on the forward rails
  → Constraint: a LOCAL_PREF or next-hop owner on the egress rails is read by the engine steps compiled into `policychain.Chain`, never re-derived per rail
- [ ] `docs/architecture/update-building.md` - the UPDATE builders that write LOCAL_PREF 100 today
  → Constraint: the builders' LOCAL_PREF default and the forward rail's default are one value; the RFC 4271 Section 5.1.5 placement stays with `localPrefAllowedTo`
- [ ] `docs/architecture/plugin/rib-storage-design.md` - CIDR family owner
- [ ] `docs/architecture/pool-architecture.md` - one forward pool release point

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc7705.md` - migration AS and the IBGP rule
- [ ] `standards/rfc/short/rfc6811.md` - Route Origin ASN derivation
- [ ] `standards/rfc/short/rfc8277.md` - withdrawal Compatibility field
- [ ] `standards/rfc/short/rfc4271.md` - LOCAL_PREF
- [ ] `standards/rfc/short/rfc7999.md` - BLACKHOLE readvertisement

## Current Behavior (MANDATORY)

**Source files read (2026-12-07, at the working tree over `ba94733247`):**
- [ ] `internal/component/bgp/filterapi/internal_session.go` - `InternalSession(peerAS, localAS, migrationAS)`, the owner: internal when the peer's AS is ours or, per RFC 7705 Section 4.2, the configured migration AS. Its verdict reaches plugins as `IsIBGP` on the structured event and on `PeerFilterInfo`
- [ ] `internal/component/bgp/plugins/gr/gr_egress.go` - landed reader: the LLGR egress reads `dest.IsIBGP` ("Comparing ASNs here loses RFC 7705 migration sessions"). The `filter_community` relation tag reads `src.IsIBGP` too (umbrella Disposition)
- [ ] `internal/component/bgp/plugins/rib/bestpath.go` - open copy: `neighborAS` returns 0 when `c.PeerASN != c.LocalASN`, and three EBGP-over-IBGP steps compute `bEBGP := b.PeerASN != b.LocalASN`. The RIB receives the verdict (`peerMetadata.IsIBGP`), but `Candidate` carries only the two ASNs. The umbrella also names `rib_flowspec_validation.go` (two sites), `rib_next_hop.go` and `rib_bestchange.go`
- [ ] `internal/component/bgp/plugins/rib/rib_commands.go` - `extractCandidateInto` fills `PeerASN` and `LocalASN` from `peerMeta`, and sets `LocalPref: 100, // RFC 4271 default` for a route without one (a LOCAL_PREF producer)
- [ ] `internal/component/bgp/plugins/rpki/rpki.go` - `originASFromParsed` returns the last ASN of the flattened path, which cannot see a final AS_SET; with raw attributes, origin and ASPA read `rpkiOriginASFromASPath`. The ASPA gate compares the ASNs (also `rpki_reload.go`). Journal `guard-added-to-one-half-of-a-pair.md` 2026-08-30 records that the JSON event carries neither the segment types nor the local AS
- [ ] `internal/component/bgp/plugins/filter_community/filter.go` - `applyIngressFilter(payload, defs, fc, localAS, peerAS, routeServerAS)` tells iBGP from eBGP by the two ASNs; its config-time doctor (`doctor.go`) does the same
- [ ] `internal/component/bgp/reactor/loopdetect/loop.go` - `isIBGP := src.LocalAS == src.PeerAS`
- [ ] `internal/component/bgp/reactor/forward_local_pref.go` - the `localPrefAllowedTo` comment: "A session is internal when LocalAS == PeerAS (PeerSettings.IsEBGP)"; the byte array `localPrefDefault` is a LOCAL_PREF producer
- [ ] `internal/component/bgp/wireu/wellknown.go` - the NO_EXPORT comment: "a session is internal when LocalAS == PeerAS (PeerSettings.IsIBGP)"
- [ ] `internal/core/bgp/nlri/nlrisplit/prefix_key.go` - `CarriesCompatibility`, `CompatibilitySplitter`, `GetWithdrawalWriter`, the RFC 8277 framing owner. The forward rail was fixed on 2026-10-21 (`TestFwdWithdrawalLabelledCompatibility`)
- [ ] `internal/component/bgp/reactor/rfc8277_label_rsrv.go` - `mpReachLabeledNLRI` switches on `SAFIMPLSLabel` and `SAFIVPN` itself instead of asking the owner
- [ ] `internal/component/bgp/server/codec.go` - `decodeMPNLRIs(nlriBytes, fam, addPath, withdraw)`; whether its withdraw path frames the Compatibility field through the owner is not verified
- [ ] `internal/core/bgp/nlri/nlritype/nlritype.go` - `Retain`; not verified against a labelled withdrawal. The RIB JSON rail and the VPN decoder are not verified either; each owes a red-first test before it is called fixed
- [ ] `internal/component/bgp/rib/commit.go` - `localPref = attribute.LocalPref(100)` for iBGP
- [ ] `internal/component/bgp/reactor/peer_rib_routes.go` - `var localPref attribute.LocalPref = 100`; `reactor_api_batch.go` writes another literal (umbrella Disposition)
- [ ] `internal/component/bgp/message/update_build_flowspec.go` - `attribute.LocalPref(100)` when `ub.IsIBGP`
- [ ] `internal/component/bgp/message/update_build.go` - `const localPrefDefault = 100`. Journal `helper-bypassed-by-an-open-coded-copy.md` 2026-09-04: `bgp/defaults/attribute/local-preference` is the base of the `increment` and `decrement` arithmetic, a different fact that shares the number, and whether the iBGP emission default gets an operator knob is undecided
- [ ] `internal/component/bgp/plugins/cmd/update/update_text_evpn.go` - accepts only `mac-ip`, `ip-prefix` and `multicast` as route types, so `ethernet-ad` and `ethernet-segment` are refused
- [ ] `internal/component/bgp/plugins/rib/storage/familyrib.go` - `IsCIDRFamily` (unicast, multicast, MPLS-label SAFIs), whose comment says "A second copy of the predicate would let the two disagree"
- [ ] `internal/component/bgp/plugins/rs/retained_membership.go` - `isRSCIDRFamily`, a second predicate built from `isRSSimplePrefixFamily` and `nlrisplit.KeysByCIDR`
- [ ] `internal/component/bgp/reactor/peer_forward_facts.go` - `applySelfLegacyNextHop`; `Family.LegacyNextHop` no longer exists, so the four-rail row is re-read before its fix is designed
- [ ] `internal/core/events/ids.go` - `ParseDirection` owns the direction words
- [ ] `internal/plugins/mrt/component.go` - switches on the literals `"received"` and `"sent"` itself
- [ ] `internal/component/bgp/plugins/rib/ribout_entry.go` - `extractNextHopFromMPReach` now reads `wireu.MPReachWire(value).NextHop()` (since 5050b3ec88, 2026-10-03), so the open-coded octet-count switch the row describes is gone; `extractMPNextHopAddr` (`rib_bestchange.go`) walks `OtherAttrs` for MP_REACH itself. The design confirms both read the one owner and closes the row with a test
- [ ] `internal/component/bgp/reactor/forward_pool.go` - `releaseItem` is the single release point; the umbrella names the supersede path and the RS direct-write path (`forward_rs.go`) as open-coded copies
- [ ] `internal/component/bgp/event.go` - `GetPeerGroup` unmarshals `e.Peer` into a fresh `PeerInfoJSON` per call
- [ ] `internal/component/bgp/message/update_split.go` - `splitUpdateWithMP`; fb3251e5b5 (2026-10-09) suppresses only mixed empty MP withdrawal fields, so parsed rebuilding cannot fabricate an End-of-RIB: the simultaneous announce and withdraw pair is landed
- Not read here: the `peer` selector declared twice for one merged command container (`ze-cli-announce-cmd.yang`, `ze-raw-cmd.yang`, `ze-update-cmd.yang`), and the blackhole gate, for which the umbrella found no owned row on 2026-12-07; the design locates both halves at HEAD

**Behavior to preserve:** every answer an owner already gives where it is correct (`InternalSession`, `rpkiOriginASFromASPath`, `nlrisplit`, `IsCIDRFamily`, `ParseDirection`).

**Behavior to change:** every copy answers what the owner answers, because it is deleted and its caller calls the owner.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Received UPDATE bytes, operator commands (`update text`), config.

### Transformation Path
1. Each fact is declared once in its BGP domain package.
2. Engine and plugins read BGP semantics through the raw attribute accessor or the shipped verdict; event JSON stays an output format and no plugin re-derives semantics from it.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine and plugin | Shipped `IsIBGP` verdict and the raw attribute accessor, not JSON re-decoding | No |

### Integration Points
- `neighborAS`, `originASFromParsed`, `nlrisplit`, `filterapi.InternalSession`, `policychain.Chain`.

## Risks & Assumptions

| ID | Item | Mitigation |
|----|------|------------|
| A-1 | Each owned fact has one correct answer the copies should share | per-fact RFC read during design |
| R-1 | Moving a hot-path copy to an owner adds a call or allocation | owner inlineable and allocation-free; `./le perf` UPDATE throughput before and after |
| R-2 | Fixing the IBGP rule changes best path on migration sessions | owned by RFC 7705; the interop test proves the new answer |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| UPDATE from an RFC 7705 migration peer | → | `IsIBGP` verdict read by `neighborAS` and the other IBGP sites | `test/plugin/rib-migration-as-is-ibgp.ci` |
| UPDATE with AS_PATH ending in an AS_SET on the structured RPKI rail | → | RFC 6811 owner | `test/plugin/rpki-origin-as-set-none.ci` |
| MP_UNREACH labelled withdrawal with Compatibility 0x800000 | → | `nlrisplit` withdrawal framing | `test/encode/rfc8277-withdraw-compat.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | RFC 7705 migration session (umbrella AC-2) | RIB best path (MED step, `neighborAS`, the EBGP-over-IBGP steps), flowspec validation, next-hop, best-change, the RPKI ASPA gate, the `filter_community` ingress scrub and doctor, and reactor loop detection all treat it as IBGP, each reading the shipped `IsIBGP` verdict; no `PeerAS`/`LocalAS` comparison remains outside `InternalSession` |
| AC-2 | The comments on `localPrefAllowedTo` and in `wireu/wellknown.go` (umbrella AC-2) | They name `InternalSession` as the rule and no longer define internal as `LocalAS == PeerAS` |
| AC-3 | Route whose final AS_PATH segment is AS_SET, on either RPKI rail (umbrella AC-3) | Origin AS is NONE on both, per RFC 6811 Section 2; `originASFromParsed` is deleted |
| AC-4 | Labelled MP_UNREACH withdrawal with Compatibility 0x800000, on the RIB JSON rail, reactor prefix walk, `decodeMPNLRIs`, `nlritype.Retain`, the VPN decoder and `mpReachLabeledNLRI` (umbrella AC-4) | Every path withdraws the right prefix with no framing error, and asks `nlrisplit` which families carry the field |
| AC-5 | Ze adds LOCAL_PREF on any rail (umbrella AC-5) | One declared value; no literal 100 remains in the seven producers; the `increment`/`decrement` base stays its own fact |
| AC-6 | `update text` EVPN `ethernet-ad`/`ethernet-segment`; CIDR family set; legacy next-hop families; mrt direction words (BGP part of umbrella AC-7) | Each answered by one owner; every rail accepts what config accepts |
| AC-7 | The blackhole gate pair (BGP part of umbrella AC-10) | Both halves call one owner and give one answer |
| AC-8 | The `peer` selector, the MP_REACH next-hop readers, the forward pool release, `Event.GetPeerGroup` (umbrella rows outside an AC) | Each answered by its one owner: one selector declaration, `wireu.MPReachWire`, `fwdPool.releaseItem`, one decode of the peer JSON |
| AC-9 | Each owned row's representative reproduction (BGP part of umbrella AC-11) | No longer reproduces; the row is closed with its test name |
| AC-10 | Simultaneous announce and withdraw (BGP part of umbrella AC-10) | Done: fb3251e5b5; journal `guard-added-to-one-half-of-a-pair.md` 2026-10-09 (`splitUpdateWithMP`) reads `fixed:` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates |
|------|------|-----------|
| `TestNeighborASHonoursMigrationAS` | `internal/component/bgp/plugins/rib/bestpath_test.go` | AC-1 |
| `TestOriginASBothRailsRFC6811` | `internal/component/bgp/plugins/rpki/rpki_test.go` | AC-3 |
| `TestWithdrawFramingCompatibilityField` | `internal/core/bgp/nlri/nlrisplit/split_test.go` | AC-4 |

### Boundary Tests (numeric inputs)
| Field | Range | Last valid | First invalid |
|-------|-------|------------|---------------|
| RFC 8277 Compatibility | 0x800000 or label | 0x800000 | N-A (any other value is a label) |

### Functional Tests
| Test | Validates |
|------|-----------|
| `test/plugin/rib-migration-as-is-ibgp.ci` | AC-1 |
| `test/plugin/rpki-origin-as-set-none.ci` | AC-3 |
| `test/encode/rfc8277-withdraw-compat.ci` | AC-4 |
| `test/plugin/evpn-update-text-all-route-types.ci` | AC-6 |

### Interop Tests (Scope: protocol)
| Scenario | Validates |
|----------|-----------|
| `bgp-migration-as-ibgp-frr` (new) | AC-1 against FRR |
| `bgp-vpn-labelled-withdraw-frr` (new) | AC-4 against FRR |

## Subsystems changed

Declared when this spec moves to `design`, one bullet per narrowest directory, from the producers under Current Behavior; the doors and design pages it owes are derived from that list then.

### Documentation Update Checklist (BLOCKING)
- [ ] `docs/architecture/route-selection.md` - IBGP owner and migration AS
- [ ] `docs/architecture/plugin/rib-storage-design.md` - CIDR family owner
- [ ] `docs/architecture/pool-architecture.md` - one forward pool release point

## Implementation Steps

1. Design: re-verify each item at HEAD, declare Subsystems changed, locate the blackhole gate pair and the `peer` selector declarations, decide how the rail without raw attributes reaches the RFC 6811 owner.
2. One commit per fact: move every caller to the owner, delete the copy, add its red-first test (AC-1 to AC-8).
3. Re-run every owned row's reproduction and close the row with its test name (AC-9).

## Work Not Done

| Item | Owner |
|------|-------|
| `Session.SendAnnounce` bypasses `writeUpdateGated` next-hop admission (guard row 2026-10-09) | Belongs to `plan/release/fixes/spec-wire-or-delete-unreached-code.md`, which owns the `Peer.SendAnnounce` test-only row (AC-7 there: wire it through an entry point or delete it with its tests), and so decides the fate of the session method that wrapper alone reaches. That spec was being edited, uncommitted, by another agent on 2026-12-07, so the row is held in this spec's table until its owner takes it; this spec does not design its fix |
| role `configuredPeerKeys` copies the peer walk with the raw address (helper row 2026-10-15) | Belongs to `plan/release/fixes/spec-typed-identity-keys.md`, which canonicalizes `configuredPeerKeys` through `configjson.PeerKey` (its per-peer config key phase). That spec was being edited, uncommitted, by another agent on 2026-12-07, so the row is held in this spec's table until its owner takes it; this spec does not design its fix |
| The fact-owner analyzer (umbrella AC-1), which refuses a new `PeerASN == LocalASN` or `attribute.LocalPref(100)` copy | `plan/post-release/engineering/spec-one-owner-per-domain-fact-tooling.md` |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-10-18 | `update text` EVPN keeps its own route-type list |
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-10-17 | CIDR family set declared twice |
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-10-13 | `filter_community` relation tag open-codes the IBGP rule |
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-10-01 | RIB `neighborAS` open-codes the IBGP rule |
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-09-04 | LOCAL_PREF 100 written as a literal by several producers |
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-09-04 | `peer` selector declared twice for one merged container |
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-08-29 | `extractNextHopFromMPReach` second MP_REACH next-hop reader |
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-08-10 | forward pool supersede paths open-code `releaseItem` |
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-09-14 | four rails open-code the legacy next-hop rule |
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-09-14 | mrt `direction` parsed with its own literals |
| `same-bytes-decoded-once-per-accessor.md` | 2026-08-14 | `Event.GetPeerGroup` re-unmarshals the peer JSON per accessor |
| `guard-added-to-one-half-of-a-pair.md` | 2026-08-31 | RPKI origin AS: structured rail ignores the final segment type |
| `guard-added-to-one-half-of-a-pair.md` | 2026-08-30 | RPKI RFC 6811 origin derivation reached one rail only |
| `guard-enumerates-instead-of-subtracting.md` | 2026-10-21 | `mpReachLabeledNLRI` lists the labelled families again beside `nlrisplit` |
| `guard-added-to-one-half-of-a-pair.md` | 2026-10-09 | `Session.SendAnnounce` bypasses `writeUpdateGated` (held for `spec-wire-or-delete-unreached-code.md`, see Work Not Done) |
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-10-15 | role `configuredPeerKeys` copies the peer walk (held for `spec-typed-identity-keys.md`, see Work Not Done) |
| `key-omits-a-fact-the-builder-uses.md` | 2026-12-14 | `Reactor.findPeerByAddr` picks one custom-port peer by map order among sessions to one address (transferred from `spec-cli-command-rationalization-show-bgp-peer`) |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-10 demonstrated
- [ ] Every owned row's reproduction no longer reproduces
- [ ] Targeted tests pass: `./le test unit` over the changed packages, `./le test functional plugin`, `./le test functional encode`, `./le test integration` for the two new interop scenarios
- [ ] `./le perf` UPDATE throughput pasted before and after the LOCAL_PREF and withdrawal-framing moves

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features
