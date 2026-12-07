# Spec: bgp-otc-internet-facing-edge

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | `standards/rfc/short/rfc9234.md` names `route-server` in its Use cases row, and `standards/rfc/profiles/route-server.md` is a release profile (its Release row is `yes`), so this MUST NOT is owed before the first release |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Disposition (2026-12-07)

| Field | Value |
|-------|-------|
| Checked at | `66c0849ac7` |
| Verdict | REWORK: the behavior the skeleton asked for landed before the owner ruling below; what remains is its end-to-end proof and Thomas's choice between the landed mechanism and the one he ruled |
| Landed | `f2569d1c08` (2026-11-19) added `privateOTCLeavesPublicAS` to `OTCEgressFilter` (`internal/component/bgp/plugins/role/otc.go`). On an external session whose local AS and peer AS are both outside the RFC 6996 Private Use ranges, an UPDATE that advertises a route carrying a Private Use OTC is WITHHELD: the filter answers false and counts the `private-otc` suppression reason. `6b2738d041` (2026-11-22) tagged four units for RFC9234-5-9, recorded their discrimination proofs and landed the independent re-audit: `standards/rfc/audit/rfc9234/RFC9234-5-9.json` reads `enforced` |
| AC-1 of the skeleton | Met at HEAD by the withhold: no OTC other than the Internet-facing ASN leaves. Row `RFC9234-5-9` carries no gap annotation, and `docs/guide/bgp-role.md` documents the withhold and the `private-otc` suppression reason |
| Remaining 1 | The owner ruling of 2026-11-24 below asks for a different mechanism (rewrite the OTC to `local-as`, or strip it), recorded five days after the withhold landed, and asks that it be verified against FRR and BIRD. Neither daemon rewrites nor strips (`docs/architecture/meta/role.md`, Facts). This is a choice for Thomas |
| Remaining 2 | The functional fixture `plugin/role-private-otc-boundary` (`internal/test/fixture/role_private_otc.go`) is registered and no `.ci` file names it: a search of `test/` and `internal/test/` for `role-private-otc-boundary` finds the fixture's own file only, and `git log` finds no deleted `.ci` for it. The end-to-end proof never runs |
| Remaining 3 | No interop scenario shows another daemon not receiving the route. `ai/rules/interop-and-goal-validation.md` owes one for a protocol behavior change. The withhold landed under another spec's work, so no spec carried that obligation |
| Remaining 4 | The skeleton's Task and Current Behavior described the tree of 2026-11-14 ("keeps the value", "Ze has no concept of an Internet-facing AS", one tagged unit, verdict `weak`). All four statements are false at HEAD and are replaced below |
| Would overturn it | A `.ci` file that runs the fixture under another name, or an interop scenario already asserting the absence |

## Owner decisions (2026-11-24)

| Topic | Decision |
|-------|----------|
| Internet-facing edge detection and private-ASN OTC handling | Automatic on eBGP egress when `local-as` is a public ASN: if an incoming OTC carries an RFC 6996 private ASN, rewrite it to `local-as` (when the peer role requires OTC) or strip it (when the peer role does not), verified against FRR and BIRD source at design. |

**This design departs from that ruling.** It keeps the withhold that landed on
2026-11-19 instead of the rewrite or strip the ruling names, because a rewrite
or a strip changes an OTC that is set, which RFC9234-5-6 forbids on the default
configuration path, and because the verification the ruling asked for found no
precedent for either in FRR or BIRD. The ruling stays in force until Thomas
changes it (`ai/rules/rfc-compliance.md`), so the departure is put to him under
`### Choices for Thomas`, and the spec cannot reach `ready` until he answers.

## Task

Provenance: AC-11 of `spec-rfc-verdict-test-fix-pass` (closed 2026-11-14,
`plan/learned/051-rfc-verdict-test-fix-pass.md`) needed every `weak` audit
verdict named in an owning spec's acceptance criteria, and
`standards/rfc/audit/rfc9234/RFC9234-5-9.json` was `weak`.

The requirement, RFC 9234 Section 5, as row `RFC9234-5-9` keeps it (the RFC
breaks the line after "Internet-"): "On egress from the Internet- facing AS,
the OTC Attribute MUST NOT contain a value other than the Internet-facing ASN."
The sentence after it is row `RFC9234-5-6`: "Once the OTC Attribute has been
set, it MUST be preserved unchanged (this also applies to an AS
Confederation)."

Ze already meets both by withholding the route (Disposition). Three pieces
remain:

1. Thomas chooses between the landed withhold and the rewrite or strip of his
   2026-11-24 ruling (`### Choices for Thomas`). The design below is the
   recommended option, the withhold.
2. A functional `.ci` pair runs the registered fixture
   `plugin/role-private-otc-boundary` through a real daemon, with `bgp-role`
   internal and forked.
3. An interop scenario pair shows FRR, as Ze's external Customer, receiving an
   unmarked route stamped with Ze's AS and never receiving a route carrying a
   Private Use OTC, shows the `private-otc` counter an operator reads to learn
   why, and records the red of a reverted check.

## Required Reading

- [ ] `ai/doors/system.md` - the shared design
  → Constraint: a plugin runs internal or forked, so every proof runs once with `bgp-role` internal and once forked (the `-forked` siblings), the same way the role `.ci` files and role interop scenarios do
- [ ] `ai/doors/le-tooling.md` - the functional and interop harnesses
  → Constraint: interop scenarios run through `internal/le/interoplab`, and a scenario's assertions are a declarative entry or a special checker in `internal/le/interoplab/bgp`, keyed by the scenario directory name; a compiled fixture returns an error when an assertion fails
- [ ] `ai/doors/bgp-plugins.md` - the role plugin
  → Constraint: the OTC egress procedure is the filter-list member the role plugin inserts (`bgp-role:otc-egress`); no engine or config code names it, and this spec changes neither
- [ ] `docs/architecture/testing/interop.md` - scenario discovery and vacuity traps
  → Constraint: an absence assertion needs a positive control on the same session and a red recorded with the fix reverted and the Ze image rebuilt
- [ ] `docs/architecture/meta/role.md` - Observability and Facts
  → Decision: `private-otc` is documented as the Internet-facing boundary refusal, "refused rather than rewritten at public egress"; the two Facts rows record what FRR and BIRD do with a present OTC
- [ ] `standards/rfc/short/rfc9234.md` - rows RFC9234-5-6 and RFC9234-5-9
  → Constraint: a rewrite or a strip of a present OTC breaks RFC9234-5-6 on the default path; a withhold meets both rows
- [ ] `standards/rfc/full/rfc9234.txt` Section 5 (lines 383-391) - the private-AS paragraph and the preserve rule, one sentence after the other
  → Constraint: the RFC leaves the private-AS scenario's details out of scope but states the egress MUST NOT and the preserve MUST unconditionally

## Current Behavior

**Source files read:** (2026-12-07, at `66c0849ac7`)
- [ ] `internal/component/bgp/plugins/role/otc.go` - `OTCEgressFilter` returns true at once for a non-unicast payload, then calls `privateOTCLeavesPublicAS` before every other rule and, when it answers true, counts `dropPrivateOTC` and answers false. `privateOTCLeavesPublicAS` answers true only when the destination session is external (`dest.IsIBGP` false), `dest.LocalAS` and `dest.PeerAS` are both non-zero and outside the Private Use ranges (`otcPrivateASN`: 64512 to 65534 and 4200000000 to 4294967294, inclusive), the UPDATE advertises NLRI, and it carries a well-formed OTC whose value is Private Use. The egress stamp at the end of `OTCEgressFilter` adds OTC = `dest.LocalAS` only when the route has none and the destination is a Customer, Peer or RS-Client. `otcAttrModHandler` keeps a present OTC (`KeepAll`) and refuses a suppress operation with a reported internal defect. `decideOTCIngress` applies no OTC procedure to a source with no role config
- [ ] `internal/component/bgp/plugins/filter_remove_private_as/filter_remove_private_as.go` - `evaluateRemovePrivateAS` answers a remove intent on `as-path` for a route whose AS_PATH or AS4_PATH carries a Private Use ASN, only on a chain where the operator attached the filter; it never reads or writes OTC
- [ ] `internal/test/fixture/role_private_otc.go` - `rolePrivateOTCBoundary`, registered as `plugin/role-private-otc-boundary`: waits for End-of-RIB from `peer1` and `dest-peer`, for two updates received from 127.0.0.1, quiesces, then requires the destination 127.0.0.2 to have been sent exactly one route update (updates sent minus End-of-RIB) and Adj-RIB-In to hold two routes. Its comment names the peer script's job: check the public OTC's exact wire and reject either NLRI form of the private-OTC route. No `.ci` runs it
- [ ] `internal/le/interoplab/bgp/check_rfc.go` - `checkOTCWithdrawal`, the special checker of `bgp-role-otc-withdraw-frr`: reads FRR's received OTC with `parseOTCValue` over `show bgp ipv4 unicast <prefix>` and compares it with Ze's local AS
- [ ] `internal/le/interoplab/bgp/checkers.go` - the declarative entry of `bgp-role-rs-client-learned-not-upward-frr`: a control prefix present at FRR, Ze's RIB counting the injected route, the injected prefix absent at FRR, the session still up

**Behavior to preserve:**
- RFC9234-5-6: an OTC that is set is never changed or removed by Ze (`otcAttrModHandler`)
- The boundary test reads typed session facts (`dest.IsIBGP`, `dest.LocalAS`, `dest.PeerAS`), never ASN equality, so a local-AS migration session classified internal stays internal
- A public OTC, an OTC on an internal session, and an OTC on a session where either AS is Private Use all pass unchanged; a withdraw-only UPDATE is outside the check
- The four tagged units of RFC9234-5-9 and their discrimination records

**Behavior to change:** none in product code under the recommended option. The change is proof: a `.ci` pair that runs the existing fixture, and an interop scenario pair with its checker.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Internet-facing boundary check | `internal/component/bgp/plugins/role/otc.go` `privateOTCLeavesPublicAS`, called first in `OTCEgressFilter` | Withholds an advertised route carrying a Private Use OTC on an external session between two public ASNs, counted as `private-otc` | Extends by proof only under the recommended option. Under the owner's ruling it would be replaced by a rewrite or a strip |
| OTC preservation | same file, `otcAttrModHandler` | Keeps a present OTC; refuses a suppress operation out loud | Does not apply under the recommended option (unchanged). The ruling's rewrite and strip would both have to pass through it, which is where RFC9234-5-6 is enforced |
| Egress stamp | same file, the last block of `OTCEgressFilter` | Adds OTC = `dest.LocalAS` when absent, toward a Customer, Peer or RS-Client | Does not apply: unchanged, and it is the positive control of the interop scenario |
| `remove-private-as` filter | `internal/component/bgp/plugins/filter_remove_private_as` `evaluateRemovePrivateAS` | Operator-attached AS_PATH rewrite for Private Use ASNs; never touches OTC | Does not apply: it is the precedent that Ze changes a private ASN only where an operator attaches a filter, never automatically |
| Functional fixture | `internal/test/fixture/role_private_otc.go` `rolePrivateOTCBoundary` | Drives the boundary through a daemon; nothing runs it | Extends: gains the `.ci` pair that runs it, unchanged |
| Metric read in interop | `internal/le/interoplab/bgp` operations over `zeCommand("show metrics values")` (`check_extras.go`) | Read Ze's Prometheus series inside a scenario | Extends: the new checker reads `ze_role_route_suppressions_total{reason="private-otc"}` the same way |
| FRR role interop scenarios | `test/interop/scenarios/bgp-role-otc-withdraw-frr`, `bgp-role-rs-client-learned-not-upward-frr`; checkers `checkOTCWithdrawal`, `parseOTCValue` and the operations `opFRRRoute`, `opFRRRouteAbsent`, `opWaitJSONFields` | Prove the OTC stamp and an egress absence against FRR 10.7.1, with a raw injector as the source | Extends: the new scenario reuses the injector, the FRR image, `parseOTCValue` and the absence operation |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/meta/role.md` | Facts | anchored to `internal/component/bgp/plugins/role/otc.go` | "FRR never changes or removes an OTC Attribute that a route already carries, and has no Private Use test on its value: on egress, when the attribute exists it only decides suppression (local role customer, rs-client or peer withholds the route), and it adds OTC equal to the local AS only when the attribute is absent and the local role is provider, peer or rs-server." | agrees | The recommendation rests on it: the rewrite or strip of the ruling has no precedent in FRR, which obeys RFC9234-5-6 without exception, and FRR as the interop receiver never alters the OTC Ze sends, so what it prints is Ze's |
| `docs/architecture/meta/role.md` | Facts | anchored to `internal/component/bgp/plugins/role/otc.go` | "BIRD never changes or removes an OTC Attribute that a route already carries, and has no Private Use test on its value: its export check only withholds a route carrying OTC from a session whose local role is customer, peer or rs_client, and it sets OTC to `public_as` only when the attribute is absent and the local role is provider, peer or rs_server." | agrees | The recommendation rests on it: BIRD offers no precedent for a rewrite or a strip either |
| `docs/architecture/meta/role.md` | Observability | anchored to `internal/component/bgp/plugins/role/otc.go` | "a private OTC is refused rather than rewritten at public egress" | agrees | The recommended option keeps exactly this, and the interop checker proves the counter the section documents. Option B of the choice would depart from it, and the page would be rewritten in that work |
| `standards/rfc/short/rfc9234.md` | Compliance Checklist | `// RFC:` of `internal/component/bgp/plugins/role/otc.go` | "[RFC9234-5-9] [MUST NOT] On egress from the Internet- facing AS, the OTC Attribute MUST NOT contain a value other than the Internet-facing ASN. (S5)" | agrees | The withhold meets it; the `.ci` pair and the interop pair prove it through a daemon and at a foreign receiver |
| `standards/rfc/short/rfc9234.md` | Compliance Checklist | `// RFC:` of `internal/component/bgp/plugins/role/otc.go` | "[RFC9234-5-6] [MUST] Once the OTC Attribute has been set, it MUST be preserved unchanged (this also applies to an AS Confederation). (S5)" | agrees | The withhold changes no OTC; the `.ci` control carries a public OTC and must arrive byte for byte unchanged |
| `docs/architecture/testing/interop.md` | Design decisions | the `// Design:` page of `internal/le/interoplab/bgp` | "checks only the kernel capabilities it actually requires" | agrees | The scenario pair is pure BGP over the lab network: it declares no kernel capability, so the suite runs it without SRv6, IPsec or any other kernel feature |
| `docs/architecture/testing/interop.md` | Design decisions | the `// Design:` page of `internal/le/interoplab/bgp` | "End the historical 4.2 api-flow comparison" | agrees | The design adds a scenario pair and a checker beside the others and leaves the historical api-flow comparison and its end condition untouched |
| `docs/architecture/testing/interop.md` | Design decisions | the `// Design:` page of `internal/le/interoplab/bgp` | "Repair the scoped VPN helper startup race in spec #4" | agrees | The design touches no VPN helper or its fixture; the new checker uses the existing FRR, injector and Ze query operations only |
| `docs/architecture/route-selection.md` | Design decisions | anchored to `internal/le/interoplab/bgp` | "resolves next hops against directly connected networks without the operator writing a `connected { }` block" | agrees | The scenario's ze.conf writes no `connected { }` block: the injector's next hop is on the directly connected lab network, which the RIB resolves by itself, exactly as the other injector scenarios rely on |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | the `// Design:` page of `internal/le/interoplab/bgp` | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No refusal accounting changes; the checker only reads the role plugin's `private-otc` count after the withhold, and the red run reads 0 for it |

## Data Flow

### Entry Point
- An UPDATE received from a neighbour in a privately numbered domain, carrying OTC = a Private Use ASN (set by that neighbour's own RFC 9234 egress stamp, or by Ze's ingress stamp from a Provider or Peer whose AS is Private Use, or sent raw by a test injector with no role configured)

### Transformation Path
1. Ingress: `decideOTCIngress` accepts it (a source with no role config gets no OTC procedure; a Provider or RS source may carry any OTC)
2. The route is forwarded toward each destination through the export filter list, where the role plugin's inserted member calls `OTCEgressFilter`
3. For a destination on an external session between two public ASNs, `privateOTCLeavesPublicAS` answers true before any other rule, `recordDrop(dropPrivateOTC)` counts it, and the filter answers false: the route is not written to that destination
4. Destinations inside the private domain (a Private Use AS on either side, or an internal session) receive it with the OTC unchanged
5. An unmarked route to the same public destination passes the check and is stamped with OTC = `dest.LocalAS` when the destination is a Customer, Peer or RS-Client

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Role filter → forward rail | the filter verdict (false = withheld) of the inserted `bgp-role:otc-egress` member, internal or over `filter-update` when forked | No (proved by the `.ci` pair) |
| Ze → external neighbour | the UPDATE that is not sent; the control UPDATE that is | No (proved by the interop pair) |

### Changed-Wire Census

**Search evidence:** no wire changes under the recommended option, because no product code changes: searched `internal/component/bgp/plugins/role` for every writer of attribute code 35 (`OTCEgressFilter` egress stamp, `otcAttrModHandler`, the ingress stamp decided by `decideOTCIngress`) and every reader (`findOTC`, `checkOTCEgress`, `privateOTCLeavesPublicAS`); none is edited. Known control: the egress stamp, which the interop scenario observes unchanged at FRR as OTC 64497. Under option B of the choice the wire would change (writer `otcAttrModHandler`; readers FRR `bgp_otc_filter`, BIRD's ingress procedure in `bgp_finish_attrs`, and Ze's own `decideOTCIngress` on a Ze-to-Ze session), and this census would be redone.

### Integration Points
- `test/plugin` runs the fixture through `le test fixture plugin/role-private-otc-boundary`, the same way `test/plugin/rfc9234-rs-client-learned-not-upward.ci` runs `plugin/role-otc-egress-filter`
- The interop checker registers under each scenario's directory name in `internal/le/interoplab/bgp`, beside `checkOTCWithdrawal`

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | Ze accepts the injector's route carrying OTC 64512 on ingress when the injector session has no role config | `decideOTCIngress` returns before any OTC procedure when `getFilterConfig` finds no config | The scenario asserts Ze's own RIB holds both injected prefixes before it asserts the absence at FRR | validated by source |
| A-2 | FRR 10.7.1 prints a received OTC in `show bgp ipv4 unicast <prefix>` | `parseOTCValue` already reads it in `checkOTCWithdrawal` on the same image | The positive control assertion fails loudly if it does not | validated by an existing scenario |
| A-3 | FRR with no `local-role` adds no OTC of its own, so the value it prints is the one Ze sent | `bgp_otc_filter` and `bgp_otc_egress` both return at once when the peer has no role flag (FRR `f1ebf4328a`); the withdraw scenario relies on the same | Copy that scenario's FRR neighbour block without `local-role` | validated by source |
| A-4 | Ze treats AS 64497 and 64498 as public: 64496 to 64511 is the RFC 5398 documentation range, outside RFC 6996 Private Use | `otcPrivateASN` tests only 64512 to 65534 and 4200000000 to 4294967294; the tagged units use the same pair | The positive control (stamped route) arrives only on a session the check treats as public-to-public | validated by source |
| A-5 | With `bgp-role` forked, its suppression counter still reaches the daemon's `show metrics values` | Unverified: the counter is registered through `setMetricsRegistry` in the plugin, and no test reads it from a forked role plugin | The forked scenario asserts it. If it reads nothing, that is a defect in a documented surface, fixed in this work (the scope widens to `internal/component/bgp/plugins/role` and the spec is judged again) | unvalidated |
| R-1 | The absence passes vacuously because the session to FRR is down or the injector never delivered the route | An absent prefix reads the same as a dead session | Control prefix present at FRR with OTC = Ze's AS; Ze's RIB holds both injected prefixes; FRR session asserted established after the absence window; the counter reads at least 1; red recorded with the check reverted and the image rebuilt | mitigated |
| R-2 | FRR echoes a relayed route back to Ze and confuses the readiness barrier | The withdraw scenario needed a prefix-list because it ran on the non-prepending route-server rail | This scenario runs on the plain eBGP rail, where Ze prepends its AS and loop detection drops an echo; keep FRR's outbound limited to its own readiness prefix anyway | mitigated |
| R-3 | The counter read fails because `show metrics values` answers only with Prometheus enabled | Comment in `test/reload/bgp-role-export-reload.ci` | The scenario's ze.conf enables Prometheus | mitigated |
| R-4 | Thomas confirms option B, making this design's test plan incomplete | Owner ruling of 2026-11-24 | Option B's added work is listed under `### Choices for Thomas`; the spec is reworked and judged again before `ready` | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| UPDATE with a Private Use OTC received by the daemon and forwarded toward an external Customer between two public ASNs | → | `privateOTCLeavesPublicAS` in `OTCEgressFilter`, `bgp-role` internal | `test/plugin/role-otc-private-boundary.ci` |
| Same, `bgp-role` forked | → | same, through `filter-update` | `test/plugin/role-otc-private-boundary-forked.ci` |
| Same, received by FRR as Ze's Customer | → | same, on the wire to another implementation | interop scenarios `bgp-role-otc-private-boundary-frr` and `bgp-role-otc-private-boundary-frr-forked` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `test/plugin/role-otc-private-boundary.ci`: a source peer at 127.0.0.1 delivers two advertised routes, one carrying a public OTC and one carrying a Private Use OTC; the destination at 127.0.0.2 is an external Customer, and Ze's local AS and the destination's AS are both public | The destination receives the public-OTC route with its OTC byte for byte unchanged and is sent exactly one route update; the peer script rejects either NLRI form of the private-OTC route; Adj-RIB-In holds both routes; fixture `plugin/role-private-otc-boundary` passes | The public-OTC route survives, because RFC9234-5-9 constrains only a value other than the Internet-facing ASN leaving the Internet-facing AS, and RFC9234-5-6 forbids changing it |
| AC-2 | `test/plugin/role-otc-private-boundary-forked.ci`: AC-1 with `bgp-role` forked | Same outcomes | Same survivors |
| AC-3 | Interop `bgp-role-otc-private-boundary-frr`: a raw injector (AS 64512, no role) sends Ze (AS 64497) prefix P1 carrying OTC 64512 and prefix P2 carrying no OTC; FRR (AS 64498, no `local-role`) is Ze's Customer (`role { import provider; }` on Ze's side) | FRR holds P2 with OTC 64497 (read by `parseOTCValue`); Ze's own RIB holds P1 and P2; FRR holds no entry for P1 after a window of at least 30 seconds; the FRR session is still established after that window | P2 survives with Ze's AS as its OTC, which proves the session carries Ze's routes and the stamp still runs, so P1's absence is the boundary's verdict and not a dead session |
| AC-4 | After AC-3, the checker reads Ze's `show metrics values` (Prometheus enabled in the scenario's ze.conf) | `ze_role_route_suppressions_total{reason="private-otc"}` reads at least 1 | No other reason series counts P1: the destination is a Customer, so the Provider, Peer and RS suppressions and the export set do not apply to it |
| AC-5 | AC-3 and AC-4 with `bgp-role` forked (`bgp-role-otc-private-boundary-frr-forked`; ze.conf's plugin block alone differs) | Same outcomes | Same survivors |
| AC-6 | `privateOTCLeavesPublicAS` forced to answer false, the Ze image rebuilt, AC-1 and AC-3 rerun | The `.ci` fails on the extra update to the destination; the scenario fails at P1's absence, with FRR holding P1 carrying OTC 64512, and the counter reads 0; the interop checker's tag `RFC requirement: RFC9234-5-9` gets its discrimination record from `./le rfc record` in `standards/rfc/discrimination/rfc9234/RFC9234-5-9.json` | n/a: a discrimination proof. Restoring the function returns both to green |
| AC-7 | The existing tagged units of RFC9234-5-9 and RFC9234-5-6, and `./le rfc check` for `rfc9234` | All pass, unchanged; the audit `RFC9234-5-9.json` stays `enforced` (re-judged by an agent that wrote none of the tests if the new tag stales it) | Every OTC on an internal session, on a session with a Private Use AS on either side, and on a withdraw-only UPDATE survives unchanged, as `TestPrivateOTCBoundaryPreservesOtherSessions` proves |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| (existing) `TestRFC9234PrivateOTCDoesNotLeavePublicEgress`, `TestPublicOTCBoundaryStillStampsUnmarkedRoutes`, `TestPrivateOTCBoundaryPreservesOtherSessions`, `TestOTCEgressStampLocalASN` | AC-7: the boundary and the preserve rule in isolation, internal and forked paths | passing at HEAD |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `role-otc-private-boundary` | `test/plugin/role-otc-private-boundary.ci` | An operator's public AS receives a route a private domain marked with its own ASN; the external Customer never receives it, while a public-OTC route reaches it unchanged (AC-1) | planned |
| `role-otc-private-boundary-forked` | `test/plugin/role-otc-private-boundary-forked.ci` | Same with `bgp-role` forked (AC-2) | planned |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-role-otc-private-boundary-frr` | `test/interop/scenarios/bgp-role-otc-private-boundary-frr` | FRR 10.7.1 (the image of `bgp-role-rs-client-learned-not-upward-frr`) | AC-3, AC-4, AC-6: FRR receives the stamped control and never the Private Use OTC route, and Ze counts why | planned |
| `bgp-role-otc-private-boundary-frr-forked` | `test/interop/scenarios/bgp-role-otc-private-boundary-frr-forked` | FRR 10.7.1 | AC-5 | planned |

## Goal Validation

| Goal (from Task) | Evidence |
|------------------|----------|
| The Internet-facing boundary holds through a real daemon, internal and forked | `test/plugin/role-otc-private-boundary.ci` and `-forked.ci` pass, and fail with the check reverted (AC-1, AC-2, AC-6) |
| Another implementation never receives a Private Use OTC from Ze's public edge, while Ze's routes still reach it | Interop pair against FRR, with the recorded red (AC-3, AC-5, AC-6) |
| An operator can see why the route is missing | The checker's read of `ze_role_route_suppressions_total{reason="private-otc"}`, internal and forked (AC-4, AC-5) |
| Thomas's ruling and the landed mechanism agree | His answer under `### Choices for Thomas`, recorded as a row of the role page's Design decisions by the main session |

## Subsystems changed

- `test/plugin` - the `.ci` pair that runs fixture `plugin/role-private-otc-boundary`
- `test/interop/scenarios` - the two scenario directories (ze.conf, frr.conf, frr-image, inject.msg, inject-args)
- `internal/le/interoplab/bgp` - the scenario pair's checker, tagged `RFC requirement: RFC9234-5-9`, and its registration under both scenario names
- `standards/rfc/discrimination/rfc9234` - the record `./le rfc record` writes for the new tag

### Integration Checklist
- [ ] Applicable surfaces checked: N-A for YANG, CLI grammar, completion, env var and doctor check (no product surface changes); the Prometheus counter exists and is documented in `docs/guide/bgp-role.md`; functional and interop tests are the deliverable

### Documentation Update Checklist
- [ ] `docs/guide/bgp-role.md` and `docs/architecture/meta/role.md` already describe the withhold and the counter; verified unaffected under the recommended option via `./le spec citation anchors spec plan/release/fixes/spec-bgp-otc-internet-facing-edge.md`. Under option B both are rewritten in the same work

## Design presentation

### What changes
- Nothing an operator sees under the recommended option: the boundary Ze already enforces gains a functional test pair and an FRR interop pair, with its counter, that fail if the check is removed

### Before and after
- **Before:** the only proof of the Internet-facing boundary is four unit tests; the fixture written for it is registered and never run, and no other implementation has been shown not to receive the route
- **After:** with Ze at AS 64497 and FRR at AS 64498 as its Customer, a route that arrived with OTC 64512 never appears in FRR's `show bgp ipv4 unicast`, an unmarked route appears there with OTC 64497, and `show metrics values` on Ze reads `ze_role_route_suppressions_total{reason="private-otc"}` at 1; removing the check turns both the `.ci` and the scenario red

### Alternatives set aside
- Rewrite or strip (the 2026-11-24 ruling): set aside as the recommendation because it breaks RFC9234-5-6 on the default path and has no precedent in FRR or BIRD; it remains option B of the choice below
- FRR as the source of the private OTC (a second FRR container with a Private Use AS and `local-role provider` stamping it): closer to a real data-centre edge, but the raw injector already sources OTC-bearing routes in `bgp-role-otc-withdraw-frr`, and the boundary decision does not depend on who set the OTC
- The counter read in the fixture rather than the interop checker: set aside because the fixture package's `// Design:` headers name some 140 pages, so the change would owe the decisions of every one of them, while the interop checker already reads `show metrics values`
- No interop scenario, relying on the `.ci` pair: refused by `ai/rules/interop-and-goal-validation.md` for a protocol behavior

### Documents departed from
none. The design departs from the owner ruling recorded in this spec's `## Owner decisions (2026-11-24)`, which is on no design page; that departure is the choice below.

### Choices for Thomas

**1. How a private OTC is kept from leaving the Internet-facing AS.** Your
ruling of 2026-11-24 says: rewrite it to `local-as` when the peer role
requires OTC, strip it when the role does not, "verified against FRR and BIRD
source at design". Ze has withheld the route since 2026-11-19 (`f2569d1c08`),
and this design keeps the withhold, which departs from your ruling.

| Option | What the external neighbour sees for a route that arrived with OTC 64512 | RFC 9234 Section 5 |
|--------|--------------------------------------------------------------------------|--------------------|
| A. Keep the withhold (recommended) | It does not receive the route; `ze_role_route_suppressions_total{reason="private-otc"}` rises | Meets RFC9234-5-9 and RFC9234-5-6 |
| B. Rewrite or strip (your ruling) | A Customer, Peer or RS-Client receives it with OTC 64497 (Ze's AS); a neighbour with no role receives it with no OTC; a Provider, Peer or RS still never receives it, because a route carrying OTC never goes to them | Meets RFC9234-5-9; breaks RFC9234-5-6 ("MUST be preserved unchanged") on the default path |

Recommendation: A. The verification you asked for found that neither FRR
(`bgp_otc_egress`, `f1ebf4328a`) nor BIRD (`bgp_preexport` and
`bgp_update_attrs`, `4d2e0fa1`) ever changes or removes an OTC that is present,
or tests its value for a Private Use ASN (`docs/architecture/meta/role.md`,
Facts). B's gain is reachability for routes a privately numbered domain marked
with its own ASN. If you confirm B, the spec gains: rewrite and strip criteria,
a change to `otcAttrModHandler` and `privateOTCLeavesPublicAS`, an
explicit-departure note on row RFC9234-5-6, new records and a new audit for
both rows, rewritten pages (`docs/guide/bgp-role.md`, the role page's
Observability), and your decision recorded as a row of the role page's Design
decisions.

## Implementation Steps

1. **Phase: functional proof.** Write the `.ci` pair through `/ze-test` against the unchanged fixture, run both, then force `privateOTCLeavesPublicAS` false and confirm both go red, then restore.
2. **Phase: interop proof.** Write the scenario pair and its checker, run it against FRR, then revert the check, rebuild the Ze image, record the red through `./le rfc record`, restore and rebuild.
3. **Phase: closure.** `./le rfc check` for `rfc9234`; re-judge the audit if the new tag stales it; `/ze-review`.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## RFC Documentation (Scope: protocol)

No enforcing code changes under the recommended option: `privateOTCLeavesPublicAS` already carries the RFC 9234 Section 5 quotes of both rows. The new interop checker carries `// RFC requirement: RFC9234-5-9` above its absence assertion.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 9234 Section 5, RFC9234-5-9 | Any eBGP session between two public ASNs with the `bgp-role` plugin running (its OTC egress member is inserted on every peer): an advertised unicast route carrying a Private Use OTC is not sent | None: RFC9234-5-11 gives the operator no override, and the `remove-private-as` filter acts on AS_PATH only | `role-otc-private-boundary` pair, `bgp-role-otc-private-boundary-frr` pair, the four tagged units | n/a |
| RFC 9234 Section 5, RFC9234-5-6 | Every session: a present OTC is sent unchanged or not at all | None | `TestPrivateOTCBoundaryPreservesOtherSessions`; the `.ci` control route | n/a |

## Review Gate

### Run 1
| Reviewer | Findings | Resolved |
|----------|----------|----------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test functional plugin`, the interop pair, `./le test unit pkg path ./internal/le/interoplab/bgp/`, `./le go lint run scope "./internal/le/interoplab/bgp/..."`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
