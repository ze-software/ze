# Spec: bgp-otc-internet-facing-edge

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | `standards/rfc/short/rfc9234.md` names `route-server` in its Use cases row, and `standards/rfc/profiles/route-server.md` is a release profile (its Release row is `yes`), so this MUST NOT is owed before the first release |
| RFC gaps | - |
| Depends | - |
| Phase | 3/3 |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Disposition (2026-12-07)

| Field | Value |
|-------|-------|
| Checked at | `66c0849ac7` |
| Verdict | REWORK: the behavior the skeleton asked for landed on 2026-11-19, and Thomas's ruling of 2026-12-07 below keeps it; what remains is its end-to-end proof |
| Landed | `f2569d1c08` (2026-11-19) added `privateOTCLeavesPublicAS` to `OTCEgressFilter` (`internal/component/bgp/plugins/role/otc.go`). On an external session whose local AS and peer AS are both outside the RFC 6996 Private Use ranges, an UPDATE that advertises a route carrying a Private Use OTC is WITHHELD: the filter answers false and counts the `private-otc` suppression reason. `6b2738d041` (2026-11-22) tagged four units for RFC9234-5-9, recorded their discrimination proofs and landed the independent re-audit: `standards/rfc/audit/rfc9234/RFC9234-5-9.json` reads `enforced` |
| AC-1 of the skeleton | Met at HEAD by the withhold: no OTC other than the Internet-facing ASN leaves. Row `RFC9234-5-9` carries no gap annotation, and `docs/guide/bgp-role.md` documents the withhold and the `private-otc` suppression reason |
| Remaining 1 | Settled on 2026-12-07: Thomas ruled that Ze follows RFC 9234, FRR and BIRD and keeps the withhold (`## Owner decisions (2026-12-07)` below). The entry recorded here on 2026-11-24, which asked for a rewrite or a strip, was a mis-recording, and his ruling replaces it |
| Remaining 2 | The functional fixture `plugin/role-private-otc-boundary` (`internal/test/fixture/role_private_otc.go`) is registered and no `.ci` file names it: a search of `test/` and `internal/test/` for `role-private-otc-boundary` finds the fixture's own file only, and `git log` finds no deleted `.ci` for it. The end-to-end proof never runs |
| Remaining 3 | No interop scenario shows another daemon not receiving the route. `ai/rules/interop-and-goal-validation.md` owes one for a protocol behavior change. The withhold landed under another spec's work, so no spec carried that obligation |
| Remaining 4 | The skeleton's Task and Current Behavior described the tree of 2026-11-14 ("keeps the value", "Ze has no concept of an Internet-facing AS", one tagged unit, verdict `weak`). All four statements are false at HEAD and are replaced below |
| Would overturn it | A `.ci` file that runs the fixture under another name, or an interop scenario already asserting the absence |

## Owner decisions (2026-12-07)

| Topic | Decision |
|-------|----------|
| Private-ASN OTC at the Internet-facing edge | Follow RFC 9234, FRR and BIRD: Ze keeps withholding the route (the withhold that landed in `f2569d1c08`), and never rewrites or strips an OTC Attribute a route already carries. His words, transcribed: `plan/records/ruling-otc-private-asn-follows-rfc-9234.md`. Recorded as the 2026-12-07 row of `docs/architecture/meta/role.md`, Design decisions |

This replaces the entry recorded here on 2026-11-24 (rewrite the OTC to
`local-as`, or strip it). Thomas says that entry was most likely a
misunderstanding or a mis-recording: it would break RFC9234-5-6 ("MUST be
preserved unchanged") with no justification, and non-compliance with an RFC
needs one (`ai/META-DECISIONS.md`, "Goal and scope", "RFC compliance is the
line"). The design below is the one he ruled, and it departs from no owner
decision.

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

Ze already meets both by withholding the route (Disposition), and Thomas's
ruling of 2026-12-07 keeps that withhold (`## Owner decisions (2026-12-07)`).
Two pieces remain:

1. Functional `.ci` files run the registered fixture
   `plugin/role-private-otc-boundary` through a real daemon, with `bgp-role`
   internal and forked, once with a control route whose OTC is Ze's own AS and
   once with one whose OTC is a public upstream AS.
2. An interop scenario pair shows FRR, as Ze's external Customer, receiving an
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
- [ ] `docs/architecture/meta/role.md` - Observability, Design decisions and Facts
  → Decision: `private-otc` is documented as the Internet-facing boundary refusal, "refused rather than rewritten at public egress"; the 2026-12-07 Design decisions row keeps the withhold and forbids rewriting or stripping a present OTC on any egress path; the two Facts rows record what FRR and BIRD do with a present OTC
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

**Behavior to change:** none in product code. The change is proof: four `.ci` files (two control variants, each internal and forked) that run the existing fixture, and an interop scenario pair with its checker.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Internet-facing boundary check | `internal/component/bgp/plugins/role/otc.go` `privateOTCLeavesPublicAS`, called first in `OTCEgressFilter` | Withholds an advertised route carrying a Private Use OTC on an external session between two public ASNs, counted as `private-otc` | Extends by proof only: Thomas's ruling of 2026-12-07 keeps it as the mechanism |
| OTC preservation | same file, `otcAttrModHandler` | Keeps a present OTC; refuses a suppress operation out loud | Does not apply: unchanged. It is where RFC9234-5-6 is enforced, and the 2026-12-07 ruling forbids any rewrite or strip that would have to pass through it |
| Egress stamp | same file, the last block of `OTCEgressFilter` | Adds OTC = `dest.LocalAS` when absent, toward a Customer, Peer or RS-Client | Does not apply: unchanged, and it is the positive control of the interop scenario |
| `remove-private-as` filter | `internal/component/bgp/plugins/filter_remove_private_as` `evaluateRemovePrivateAS` | Operator-attached AS_PATH rewrite for Private Use ASNs; never touches OTC | Does not apply: it is the precedent that Ze changes a private ASN only where an operator attaches a filter, never automatically |
| Functional fixture | `internal/test/fixture/role_private_otc.go` `rolePrivateOTCBoundary` | Drives the boundary through a daemon; nothing runs it | Extends: gains the `.ci` files that run it, unchanged. Each file carries one control route beside the Private Use OTC route, so the fixture's two received updates, one forwarded route update and two Adj-RIB-In routes hold in both control variants of AC-1 |
| Metric read in interop | `internal/le/interoplab/bgp` operations over `zeCommand("show metrics values")` (`check_extras.go`) | Read Ze's Prometheus series inside a scenario | Extends: the new checker reads `ze_role_route_suppressions_total{reason="private-otc"}` the same way |
| Forked plugin metrics transport | `internal/component/plugin/cli/cli.go` `withForkedMetrics`; `pkg/plugin/sdk/metrics.go` `NewMetricsPublisher`, `ConnWithMetrics`; `internal/component/plugin/server/dispatch_metrics.go` `opMetricsPublish` | In a forked plugin, `withForkedMetrics` runs the registration's `ConfigureMetrics` (for `bgp-role`, `setMetricsRegistry` in `internal/component/bgp/plugins/role/register.go`) against a `sdk.NewMetricsPublisher`, and `sdk.ConnWithMetrics` carries that publisher to the SDK plugin `RunEngine` builds. The publisher sends its accumulated updates over `ze-plugin-engine:metrics-publish` every `MetricsIntervalDefault` (5 s), and the daemon's `opMetricsPublish` applies them to its own registry. The server side is tested by `TestForkedPluginMetricsMatchInProcess`, `TestForkedPluginMetricsSurviveARestart`, `TestForkedPluginMetricsWaitForTheRegistry` and the `dispatch_metrics_publisher_*_test.go` units, each over a `NewMetricsPublisher` and `ConnWithMetrics` pair, and end to end by `test/plugin/plugin-metrics-forked.ci` with a fixture's counter | Does not apply: unchanged. AC-5 rides on it, and the forked scenario is the first test to read a `bgp-role` counter through it (A-5) |
| FRR role interop scenarios | `test/interop/scenarios/bgp-role-otc-withdraw-frr`, `bgp-role-rs-client-learned-not-upward-frr`; checkers `checkOTCWithdrawal`, `parseOTCValue` and the operations `opFRRRoute`, `opFRRRouteAbsent`, `opWaitJSONFields` | Prove the OTC stamp and an egress absence against FRR 10.7.1, with a raw injector as the source | Extends: the new scenario reuses the injector, the FRR image, `parseOTCValue` and the absence operation |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/meta/role.md` | Facts | anchored to `internal/component/bgp/plugins/role/otc.go` | "FRR never changes or removes an OTC Attribute that a route already carries, and has no Private Use test on its value: on egress, when the attribute exists it only decides suppression (local role customer, rs-client or peer withholds the route), and it adds OTC equal to the local AS only when the attribute is absent and the local role is provider, peer or rs-server." | agrees | The design rests on it: a rewrite or a strip has no precedent in FRR, which obeys RFC9234-5-6 without exception, and FRR as the interop receiver never alters the OTC Ze sends, so what it prints is Ze's |
| `docs/architecture/meta/role.md` | Facts | anchored to `internal/component/bgp/plugins/role/otc.go` | "BIRD never changes or removes an OTC Attribute that a route already carries, and has no Private Use test on its value: its export check only withholds a route carrying OTC from a session whose local role is customer, peer or rs_client, and it sets OTC to `public_as` only when the attribute is absent and the local role is provider, peer or rs_server." | agrees | The design rests on it: BIRD offers no precedent for a rewrite or a strip either |
| `docs/architecture/meta/role.md` | Design decisions | anchored to `internal/component/bgp/plugins/role/otc.go` | "an OTC Attribute a route already carries is never rewritten or stripped" | agrees | The design is this ruling (the decision of 2026-12-07): it keeps the withhold and changes no product code, so no egress path rewrites, strips or otherwise changes a present OTC; the `.ci` controls prove a public OTC, Ze's own AS or a public upstream AS, arrives byte for byte unchanged, and AC-7 keeps the preserve rule's tagged units green |
| `docs/architecture/meta/role.md` | Observability | anchored to `internal/component/bgp/plugins/role/otc.go` | "a private OTC is refused rather than rewritten at public egress" | agrees | The design keeps exactly this, and the interop checker proves the counter the section documents |
| `standards/rfc/short/rfc9234.md` | Compliance Checklist | `// RFC:` of `internal/component/bgp/plugins/role/otc.go` | "[RFC9234-5-9] [MUST NOT] On egress from the Internet- facing AS, the OTC Attribute MUST NOT contain a value other than the Internet-facing ASN. (S5)" | agrees | The withhold meets it, read within the scope of its paragraph on private AS numbers behind an Internet-facing ASN (AC-1 quotes the RFC lines): a Private Use OTC never leaves, while an OTC equal to Ze's AS or set by a public upstream AS leaves unchanged; the `.ci` files and the interop pair prove it through a daemon and at a foreign receiver |
| `standards/rfc/short/rfc9234.md` | Compliance Checklist | `// RFC:` of `internal/component/bgp/plugins/role/otc.go` | "[RFC9234-5-6] [MUST] Once the OTC Attribute has been set, it MUST be preserved unchanged (this also applies to an AS Confederation). (S5)" | agrees | The withhold changes no OTC; each `.ci` control (OTC 64497, Ze's own AS, and OTC 64496, a public upstream AS) must arrive byte for byte unchanged |
| `docs/architecture/testing/interop.md` | Design decisions | the `// Design:` page of `internal/le/interoplab/bgp` | "checks only the kernel capabilities it actually requires" | agrees | The scenario pair is pure BGP over the lab network: it declares no kernel capability, so the suite runs it without SRv6, IPsec or any other kernel feature |
| `docs/architecture/testing/interop.md` | Design decisions | the `// Design:` page of `internal/le/interoplab/bgp` | "End the historical 4.2 api-flow comparison" | agrees | The design adds a scenario pair and a checker beside the others and leaves the historical api-flow comparison and its end condition untouched |
| `docs/architecture/testing/interop.md` | Design decisions | the `// Design:` page of `internal/le/interoplab/bgp` | "Repair the scoped VPN helper startup race in spec #4" | agrees | The design touches no VPN helper or its fixture; the new checker uses the existing FRR, injector and Ze query operations only |
| `docs/architecture/route-selection.md` | Design decisions | anchored to `internal/le/interoplab/bgp` | "resolves next hops against directly connected networks without the operator writing a `connected { }` block" | agrees | The scenario's ze.conf writes no `connected { }` block: the injector's next hop is on the directly connected lab network, which the RIB resolves by itself, exactly as the other injector scenarios rely on |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | the `// Design:` page of `internal/le/interoplab/bgp` | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No refusal accounting changes; the checker only reads the role plugin's `private-otc` count after the withhold, and the red run reads 0 for it |
| `docs/architecture/le-tooling.md` | Design decisions | primary design doc of `internal/le/interoplab/bgp` (`internal/le/README.md`) | "Publish development documentation under `release/master/` and reserve `release/YY.WW.XX/` for each release. Project pages showcase the latest features." | agrees | This proof-only spec adds `.ci` files and an interop scenario pair; it touches no website build, release path, or project page |
| `docs/architecture/le-tooling.md` | Design decisions | primary design doc of `internal/le/interoplab/bgp` (`internal/le/README.md`) | "Use the feature catalogue for discovery, a primary operator guide for instructions and the feature inventory for evidence. Derive links from the same cards." | agrees | No website feature cards, guides, or inventory pages change; existing `docs/guide/bgp-role.md` already documents the withhold |
| `docs/architecture/le-tooling.md` | Design decisions | primary design doc of `internal/le/interoplab/bgp` (`internal/le/README.md`) | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles. Use the existing pre-publication site check and compare guide and feature labels with their sources." | agrees | No website or guide example changes, and the site validation pipeline is untouched |
| `docs/architecture/le-tooling.md` | Design decisions | primary design doc of `internal/le/interoplab/bgp` (`internal/le/README.md`) | "For Codex CLI, use the in-process adapter and verified reads. Keep one check chain with zero duplicated policy." | agrees | No hook runtime or Codex CLI adapter code is touched; only an interop BGP scenario checker is added |
| `docs/architecture/le-tooling.md` | Design decisions | primary design doc of `internal/le/interoplab/bgp` (`internal/le/README.md`) | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze. A check asks a `ze` built from the same commit and reads the list it prints. A test that runs Ze's code directly lives in a Ze test build that `le` starts." | agrees | The new interop checker in `internal/le/interoplab/bgp` queries a running Ze container over CLI commands and imports no Ze engine or plugin code |
| `docs/architecture/le-tooling.md` | Design decisions | primary design doc of `internal/le/interoplab/bgp` (`internal/le/README.md`) | "`le` hands the building of an appliance image to `ze-host`. Of Ze's component code, `le` keeps only the shared toolbox: the code that reads commands and prints their answers, and the YANG compiler, which runs before Ze can be built." | agrees | The interop checker adds no Ze component imports or image-builder code to `le`; it uses the existing `interoplab/bgp` operations only |
| `docs/architecture/address-group-owner.md` | Design decisions | anchored to `test/plugin` | "Replace `firewall domain-group` with an address group: a list fed by DNS names becomes a member source of `policy address-group` (`policy { address-group cdn { dns [ example.net ]; } }`), and `firewall domain-group`, its commands and its plugin are removed, with every config, test and doc that uses it converted in the same work." | agrees | This proof-only spec adds BGP role OTC tests and configures neither `policy address-group` nor any firewall domain group |
| `docs/architecture/address-group-owner.md` | Design decisions | anchored to `test/plugin` | "Move the bounded change log for sourced address groups from `<config-dir>/firewall-domain-group.dns.jsonl` into managed `statestore` under `meta/address-group/history/{group}` (`ValueMax` 64 KiB) via SDK `StatePut` so the owner plugin works identically internal and forked without a raw-disk path or `fspersistence.go` exemption." | agrees | This spec touches no address-group plugin, state store, or raw-disk persistence path |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `test/plugin/ddos-local-stale-table-swept.ci` | "Static policy groups hold values without per-entry expiry. This applies when policy groups replace firewall table sets." | agrees | This spec touches no firewall or policy group code or configuration |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `test/plugin/ddos-local-stale-table-swept.ci` | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | This spec touches no firewall tables or dynamic policy groups |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `test/plugin/ddos-local-stale-table-swept.ci` | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | This spec touches no firewall packet learning or expiry code |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `test/plugin/ddos-local-stale-table-swept.ci` | "The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables` limit: restrict each `dynamic` address group to at most one firewall table, keeping Ze's 1:1 kernel table model. Chains sharing a dynamic group sit in one `inet` table." | agrees | This spec touches no firewall tables, `nf_tables` lowering, or dynamic address groups |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to `test/plugin/ddos-local-stale-table-swept.ci` | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads via in-place chain and rule updates; flush and recreate a dynamic set only when its own `size` or `family` changes." | agrees | This spec touches no firewall reload or dynamic set preservation code |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | This spec touches no VPP or kernel data-plane validation; all new tests run standard kernel BGP sessions |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | No config validation or data-plane mismatch behavior changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | No firewall verifier or YANG annotation is touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | No data-plane selector code or test config using old backend names is introduced |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`)." | agrees | No BGP session or next-hop configuration changes; the interop scenario uses default eBGP export behavior |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | No policy statement or next-hop authoring syntax changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs" | agrees | No built-in export chain step or plugin RPC contract changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset." | agrees | No export chain next-hop folding or raw override provenance changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No import or export next-hop address handling changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | No forwarded or locally originated next-hop rewriting changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam" | agrees | The existing `bgp-role:otc-egress` insertion is unchanged and no implied-filter seam changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No daemon startup or service error handling changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration" | agrees | No start-time data-plane mismatch behavior changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | No essential-service boot handling changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`. The operator's explicit value wins." | agrees | No plugin mandatory-boot declaration or registration changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | No boot-failure or management-plane recovery behavior changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above. Configuration apply order is independent of process startup." | agrees | Existing plugin failure handling and process startup behavior are untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | No reactor locking or filter-definition subscriber code changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu` (`sendRouteRefreshContext`, `SoftClearPeer`) choose their peers under the lock, release it, and then write." | agrees | No reactor command or lock-release behavior changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers. Ze remains in service when the BGP engine itself is running." | agrees | No peer definition failure reporting or BGP startup code changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment, including a neighbour held at startup whose configuration was corrected." | agrees | No BGP commit retry or peer re-establishment logic changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No firewall term syntax or config editor behavior changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model rather than bypassing system-RIB arbitration on `(mpls-fib, entry)`" | agrees | No MPLS, LDP, RSVP-TE, or sysrib code changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "Ze provides the built-in `admin` and `read-only` authorization profiles that `docs/guide/authorization.md` promises" | agrees | No authorization profile or authz store code changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | No BGP prefix-list or address-group resolution code changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses, and raises the warning `doctor-bgp-router-id-shared`" | agrees | No BGP router-id collision handling changes; the test scenarios use distinct router-ids per peer |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused, and refusing to start is not the answer either: Ze gets a rescue feature, as Junos has" | agrees | No policy-route or startup rescue code changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to `test/plugin/fib-withhold-controller-programs-no-route.ci` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path: a service that fails a post-parse check (other than a policy route) is still left out alone" | agrees | No startup recovery or earlier-configuration execution path changes |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | anchored to `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` | "The RIB code the reactor code are based on the same commit compile and therefore the families implemented are the same in both side and need no developement to ensure they work." | agrees | This spec adds only IPv4 unicast BGP role OTC tests and changes no RIB or reactor family handling |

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
| Role filter → forward rail | the filter verdict (false = withheld) of the inserted `bgp-role:otc-egress` member, internal or over `filter-update` when forked | Yes (`test/plugin/role-otc-private-boundary{,-upstream}{,-forked}.ci`, 4/4 PASS + 320/320 load stress + 4/4 FAIL under `privateOTCLeavesPublicAS` mutant) |
| Ze → external neighbour | the UPDATE that is not sent; the control UPDATE that is | Yes (`bgp-role-otc-private-boundary-frr` and `bgp-role-otc-private-boundary-frr-forked` against FRR 10.7.1, plus `RFC9234-5-9` mutant discrimination proof) |

### Changed-Wire Census

**Search evidence:** no wire changes, because no product code changes: searched `internal/component/bgp/plugins/role` for every writer of attribute code 35 (`OTCEgressFilter` egress stamp, `otcAttrModHandler`, the ingress stamp decided by `decideOTCIngress`) and every reader (`findOTC`, `checkOTCEgress`, `privateOTCLeavesPublicAS`); none is edited. Known control: the egress stamp, which the interop scenario observes unchanged at FRR as OTC 64497.

### Integration Points
- `test/plugin` runs the fixture through `le test fixture plugin/role-private-otc-boundary`, the same way `test/plugin/rfc9234-rs-client-learned-not-upward.ci` runs `plugin/role-otc-egress-filter`
- The interop checker registers under each scenario's directory name in `internal/le/interoplab/bgp`, beside `checkOTCWithdrawal`

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | Ze accepts the injector's route carrying OTC 64512 on ingress when the injector session has no role config | `decideOTCIngress` returns before any OTC procedure when `getFilterConfig` finds no config | The scenario asserts Ze's own RIB holds both injected prefixes before it asserts the absence at FRR | confirmed (`checkOTCPrivateBoundary` assertion 4 passed in both internal and forked FRR scenarios) |
| A-2 | FRR 10.7.1 prints a received OTC in `show bgp ipv4 unicast <prefix>` | `parseOTCValue` already reads it in `checkOTCWithdrawal` on the same image | The positive control assertion fails loudly if it does not | confirmed (`checkOTCPrivateBoundary` assertion 3 decoded OTC 64497 on control `10.10.2.0/24` and assertion 5 decoded leaked OTC 64512 on `10.10.1.0/24` during mutant red run) |
| A-3 | FRR with no `local-role` adds no OTC of its own, so the value it prints is the one Ze sent | `bgp_otc_filter` and `bgp_otc_egress` both return at once when the peer has no role flag (FRR `f1ebf4328a`); the withdraw scenario relies on the same | Copy that scenario's FRR neighbour block without `local-role` | confirmed (FRR printed OTC 64497 on P2 and leaked OTC 64512 on P1 in live FRR 10.7.1 runs) |
| A-4 | Ze treats AS 64497 and 64498 as public: 64496 to 64511 is the RFC 5398 documentation range, outside RFC 6996 Private Use | `otcPrivateASN` tests only 64512 to 65534 and 4200000000 to 4294967294; the tagged units use the same pair | The positive control (stamped route) arrives only on a session the check treats as public-to-public | confirmed (4/4 `.ci` tests and both FRR scenarios passed; mutant of `privateOTCLeavesPublicAS` flipped all to red) |
| A-5 | With `bgp-role` forked, its suppression counter still reaches the daemon's `show metrics values` | The forked runner's `withForkedMetrics` hands the role registration's `ConfigureMetrics` (`setMetricsRegistry`) a `sdk.NewMetricsPublisher`, and `sdk.ConnWithMetrics` carries that publisher to the SDK plugin; the publisher sends the counter's updates over `ze-plugin-engine:metrics-publish` every 5 s, and the daemon's `opMetricsPublish` applies them (Existing Mechanisms, "Forked plugin metrics transport"). The server-side tests drive that same publisher and connection pair, and `test/plugin/plugin-metrics-forked.ci` carries a fixture's counter end to end; no test reads a `bgp-role` counter through it, and none calls `withForkedMetrics` itself | The forked scenario settles it: the checker reads the counter after the absence window of at least 30 seconds, which spans several 5 s publish intervals. If it reads nothing, that is a defect in a documented surface, fixed in this work (the scope widens to `internal/component/bgp/plugins/role` and the spec is judged again) | confirmed (`bgp-role-otc-private-boundary-frr-forked` passed live against FRR 10.7.1 in 2m36s on Linux, proving `ze_role_route_suppressions_total{reason="private-otc"} >= 1` reaches `show metrics values` over forked metrics transport) |
| R-1 | The absence passes vacuously because the session to FRR is down or the injector never delivered the route | An absent prefix reads the same as a dead session | Control prefix present at FRR with OTC = Ze's AS; Ze's RIB holds both injected prefixes; FRR session asserted established after the absence window; the counter reads at least 1; red recorded with the check reverted and the image rebuilt | mitigated |
| R-2 | FRR echoes a relayed route back to Ze and confuses the readiness barrier | The withdraw scenario needed a prefix-list because it ran on the non-prepending route-server rail | This scenario runs on the plain eBGP rail, where Ze prepends its AS and loop detection drops an echo; keep FRR's outbound limited to its own readiness prefix anyway | mitigated |
| R-3 | The counter read fails because `show metrics values` answers only with Prometheus enabled | Comment in `test/reload/bgp-role-export-reload.ci` | The scenario's ze.conf enables Prometheus | mitigated |
| R-4 | The design rests on an owner choice that is still open | The entry of 2026-11-24 asked for a rewrite or a strip of a present OTC | Thomas ruled on 2026-12-07 to follow RFC 9234, FRR and BIRD and keep the withhold (`## Owner decisions (2026-12-07)`, the role page's Design decisions row of that date); the design is that ruling, and no choice remains open | closed |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| UPDATE with a Private Use OTC received by the daemon and forwarded toward an external Customer between two public ASNs | → | `privateOTCLeavesPublicAS` in `OTCEgressFilter`, `bgp-role` internal | `test/plugin/role-otc-private-boundary.ci`, `test/plugin/role-otc-private-boundary-upstream.ci` |
| Same, `bgp-role` forked | → | same, through `filter-update` | `test/plugin/role-otc-private-boundary-forked.ci`, `test/plugin/role-otc-private-boundary-upstream-forked.ci` |
| Same, received by FRR as Ze's Customer | → | same, on the wire to another implementation | interop scenarios `bgp-role-otc-private-boundary-frr` and `bgp-role-otc-private-boundary-frr-forked` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Two `.ci` files of one shape, mirroring the `internet-facing local OTC` and `public upstream OTC` cases of `TestPrivateOTCBoundaryPreservesOtherSessions`: a source peer at 127.0.0.1 with no role config delivers two advertised routes, a control route and a route carrying OTC 64512 (Private Use); the destination at 127.0.0.2 is an external Customer at AS 64498, and Ze's local AS is 64497, both public. In `test/plugin/role-otc-private-boundary.ci` the control carries OTC 64497, Ze's own AS; in `test/plugin/role-otc-private-boundary-upstream.ci` it carries OTC 64496, a public upstream AS | In each file the destination receives the control with its OTC byte for byte unchanged (64497 in the first, 64496 in the second) and is sent exactly one route update; the peer script rejects either NLRI form of the private-OTC route; Adj-RIB-In holds both routes; fixture `plugin/role-private-otc-boundary` passes | Both controls survive with their OTC unchanged. The own-AS control carries the Internet-facing ASN, which RFC9234-5-9 permits in its own words. The upstream control survives under the scope reading Ze takes of RFC9234-5-9: the sentence closes Section 5's paragraph on private AS numbers behind an Internet-facing ASN (`standards/rfc/full/rfc9234.txt` lines 383-388: "The procedures specified in this document in scenarios that use private AS numbers behind an Internet-facing ASN (e.g., a data-center network [RFC7938] or stub customer) may be used, but any details are outside the scope of this document. On egress from the Internet-facing AS, the OTC Attribute MUST NOT contain a value other than the Internet-facing ASN."), so the values it bounds are the Private Use ASNs behind that ASN, and a public OTC another AS set upstream is outside it. RFC9234-5-6 (lines 390-391: "Once the OTC Attribute has been set, it MUST be preserved unchanged") then forbids changing 64496. A reading that refused every OTC other than the local AS would contradict Section 5's own procedure, which sets the OTC to a Provider's or Peer's AS on ingress (RFC9234-5-3) and carries it on to Customers unchanged, so it would hold every public AS that relays such a route in breach. Neither FRR nor BIRD tests an OTC's value on egress (`docs/architecture/meta/role.md`, Facts) |
| AC-2 | `test/plugin/role-otc-private-boundary-forked.ci` and `test/plugin/role-otc-private-boundary-upstream-forked.ci`: AC-1's two files with `bgp-role` forked | Same outcomes | Same survivors |
| AC-3 | Interop `bgp-role-otc-private-boundary-frr`: a raw injector (AS 64512, no role) sends Ze (AS 64497) prefix P1 carrying OTC 64512 and prefix P2 carrying no OTC; FRR (AS 64498, no `local-role`) is Ze's Customer (`role { import provider; }` on Ze's side) | FRR holds P2 with OTC 64497 (read by `parseOTCValue`); Ze's own RIB holds P1 and P2; FRR holds no entry for P1 after a window of at least 30 seconds; the FRR session is still established after that window | P2 survives with Ze's AS as its OTC, which proves the session carries Ze's routes and the stamp still runs, so P1's absence is the boundary's verdict and not a dead session |
| AC-4 | After AC-3, the checker reads Ze's `show metrics values` (Prometheus enabled in the scenario's ze.conf) | `ze_role_route_suppressions_total{reason="private-otc"}` reads at least 1 | No other reason series counts P1: the destination is a Customer, so the Provider, Peer and RS suppressions and the export set do not apply to it |
| AC-5 | AC-3 and AC-4 with `bgp-role` forked (`bgp-role-otc-private-boundary-frr-forked`; ze.conf's plugin block alone differs) | Same outcomes | Same survivors |
| AC-6 | `privateOTCLeavesPublicAS` forced to answer false, the Ze image rebuilt, AC-1 and AC-3 rerun | Both AC-1 `.ci` files fail on the extra update to the destination; the scenario fails at P1's absence, with FRR holding P1 carrying OTC 64512, and the counter reads 0; the interop checker's tag `RFC requirement: RFC9234-5-9` gets its discrimination record from `./le rfc record` in `standards/rfc/discrimination/rfc9234/RFC9234-5-9.json` | n/a: a discrimination proof. Restoring the function returns both to green |
| AC-7 | The existing tagged units of RFC9234-5-9 and RFC9234-5-6, and `./le rfc check` for `rfc9234` | All pass, unchanged; the audit `RFC9234-5-9.json` stays `enforced` (re-judged by an agent that wrote none of the tests if the new tag stales it) | Every OTC on an internal session, on a session with a Private Use AS on either side, and on a withdraw-only UPDATE survives unchanged, as `TestPrivateOTCBoundaryPreservesOtherSessions` proves |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| (existing) `TestRFC9234PrivateOTCDoesNotLeavePublicEgress`, `TestPublicOTCBoundaryStillStampsUnmarkedRoutes`, `TestPrivateOTCBoundaryPreservesOtherSessions`, `TestOTCEgressStampLocalASN` | AC-7: the boundary and the preserve rule in isolation, internal and forked paths | passing (`-race`, 1.523s) |
| (new) `TestRolePrivateOTCSuppressionCount`, `TestRequireZeReceivedPrefixes`, `TestHoldFRRRouteWithheld`, `TestCheckOTCPrivateBoundaryFailureAssertions`, `TestRFCInteropCheckerBindings` | AC-3, AC-4, AC-5, AC-6: both-polarity predicate and checker binding tests in `internal/le/interoplab/bgp/` | passing (`-race`, 2.39s) |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `role-otc-private-boundary` | `test/plugin/role-otc-private-boundary.ci` | An operator's public AS receives a route a private domain marked with its own ASN; the external Customer never receives it, while a route whose OTC is Ze's own AS reaches it unchanged (AC-1) | passing (Linux 1.4s + 80/80 load stress; red under mutant) |
| `role-otc-private-boundary-upstream` | `test/plugin/role-otc-private-boundary-upstream.ci` | Same private-OTC route; the control's OTC is a public upstream AS (64496), and it reaches the Customer unchanged (AC-1) | passing (Linux 1.4s + 80/80 load stress; red under mutant) |
| `role-otc-private-boundary-forked` | `test/plugin/role-otc-private-boundary-forked.ci` | The own-AS file with `bgp-role` forked (AC-2) | passing (Linux 1.5s + 80/80 load stress; red under mutant) |
| `role-otc-private-boundary-upstream-forked` | `test/plugin/role-otc-private-boundary-upstream-forked.ci` | The upstream file with `bgp-role` forked (AC-2) | passing (Linux 1.5s + 80/80 load stress; red under mutant) |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-role-otc-private-boundary-frr` | `test/interop/scenarios/bgp-role-otc-private-boundary-frr` | FRR 10.7.1 (the image of `bgp-role-rs-client-learned-not-upward-frr`) | AC-3, AC-4, AC-6: FRR receives the stamped control and never the Private Use OTC route, and Ze counts why | passing (Linux 4m32s; clean 1m43s + 2/2 mutant red in `./le rfc record`) |
| `bgp-role-otc-private-boundary-frr-forked` | `test/interop/scenarios/bgp-role-otc-private-boundary-frr-forked` | FRR 10.7.1 | AC-5 (confirms A-5 forked metrics transport) | passing (Linux 2m36s) |

## Subsystems changed

- `test/plugin` - the four `.ci` files (own-AS and upstream controls, each internal and forked) that run fixture `plugin/role-private-otc-boundary`
- `test/interop/scenarios` - the two scenario directories (ze.conf, frr.conf, frr-image, inject.msg, inject-args)
- `internal/le/interoplab/bgp` - the scenario pair's checker, tagged `RFC requirement: RFC9234-5-9`, and its registration under both scenario names
- `standards/rfc/discrimination/rfc9234` - the record `./le rfc record` writes for the new tag

### Integration Checklist
- [x] Applicable surfaces checked: N-A for YANG, CLI grammar, completion, env var and doctor check (no product surface changes); the Prometheus counter exists and is documented in `docs/guide/bgp-role.md`; functional and interop tests are the deliverable

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update / Evidence |
|---|----------|----------|---------------------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Proof-only spec; no product code changed (`git grep` on `features/` returns no stale claim; `features/plugins.md` unchanged) |
| 2 | Config syntax changed? | No | No YANG or parser files modified |
| 3 | CLI command added/changed? | No | No CLI command handlers modified |
| 4 | API/RPC added/changed? | No | No API/RPC handlers or wire methods modified |
| 5 | Plugin added/changed? | No | No plugin registrations or product code in `internal/component/bgp/plugins/role/` modified |
| 6 | Has a user guide page? | No (already current) | `docs/guide/bgp-role.md` ("Scope" and "Config That Cannot Be Reached") already documents the Internet-facing private-OTC withhold and `ze_role_route_suppressions_total{reason="private-otc"}` with valid source anchors |
| 7 | Wire format changed? | No | No wire encoder/decoder modified |
| 8 | Plugin SDK/protocol changed? | No | No `pkg/plugin/` or `internal/component/plugin/` files modified |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes (proof recorded; summary unchanged) | `standards/rfc/discrimination/rfc9234/RFC9234-5-9.json` and `standards/rfc/audit/rfc9234/RFC9234-5-9.json` updated in `9a033e252c`; `standards/rfc/short/rfc9234.md` row `RFC9234-5-9` already has no gap annotation; `docs/features/rfc-status.md` is derived on demand and untracked (`8ae7424594`) |
| 10 | Test infrastructure changed? | No | Uses existing `.ci` runner, existing fixture `plugin/role-private-otc-boundary`, and existing `internal/le/interoplab/bgp` special-checker registry; no test runner or harness contract changed |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | `docs/comparison.md` and `website/data/comparisons/bgp.json` (`BGP Roles (RFC 9234)`) already list Ze as `Yes` |
| 12 | Internal architecture changed? | No | `docs/architecture/meta/role.md` already documents `private-otc` (Observability), the 2026-12-07 withhold ruling (Design decisions), and FRR/BIRD Facts |
| 13 | Route metadata keys added/changed? | No | No meta keys modified |
| 14 | Prometheus counters added/changed? | No | `ze_role_route_suppressions_total{reason="private-otc"}` already exists and is documented in `docs/guide/bgp-role.md` and `docs/architecture/meta/role.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No runtime registry inventory changed |
| 16 | Any changed source file referenced by existing doc source anchors? | No (verified unaffected) | `./le spec citation anchors spec plan/release/fixes/spec-bgp-otc-internet-facing-edge.md` and `git grep` on `docs/` confirm every existing anchor in `docs/architecture/testing/interop.md` and `docs/functional-tests.md` points to unrelated untouched symbols (`waitZePeerState`, `checkOSPFFastReroute`, `checkHoldtimeDeadPeer`, `TestBespokeCheckerBranches`, `TestCheckerFailureKeepsPrimaryCauseWhenLogsFail`, ISIS checkers) |
| 17 | Existing docs show config/CLI/API examples for this area? | No (verified current) | `docs/guide/bgp-role.md` examples match current `ze-role.yang` and `otc.go` |

### Public Pages (BLOCKING when an operator sees the change)

Operators see no change: this spec adds functional tests, FRR interop scenarios, an interop checker, and RFC 9234 discrimination/audit records without modifying any product code, YANG schema, CLI command, or operator-visible behavior (`no-news` on Commit B). Checked `docs/guide/bgp-role.md`, `docs/architecture/meta/role.md`, `features/plugins.md`, `docs/comparison.md`, and `website/data/comparisons/bgp.json` against the diff; none is stale. `./le doc pages list spec bgp-otc-internet-facing-edge` is owed in the main thread (sandbox blocked reading `../wiki/.git`).

## Design presentation

### What changes
- Nothing an operator sees: the boundary Ze already enforces gains functional tests (a control whose OTC is Ze's own AS, and one whose OTC is a public upstream AS, each internal and forked) and an FRR interop pair, with its counter, that fail if the check is removed

### Before and after
- **Before:** the only proof of the Internet-facing boundary is four unit tests; the fixture written for it is registered and never run, and no other implementation has been shown not to receive the route
- **After:** with Ze at AS 64497 and FRR at AS 64498 as its Customer, a route that arrived with OTC 64512 never appears in FRR's `show bgp ipv4 unicast`, an unmarked route appears there with OTC 64497, and `show metrics values` on Ze reads `ze_role_route_suppressions_total{reason="private-otc"}` at 1; removing the check turns the `.ci` files and the scenario red

### Alternatives set aside
- Rewrite or strip (the entry recorded on 2026-11-24, which Thomas's ruling of 2026-12-07 replaced as a mis-recording): a Customer, Peer or RS-Client would receive the route with OTC 64497 (Ze's AS), and a neighbour with no role would receive it with no OTC. Set aside because either changes an OTC Attribute that is set, which RFC9234-5-6 forbids on the default path ("MUST be preserved unchanged"), with no justification for breaking the RFC, and because neither FRR (`bgp_otc_egress`) nor BIRD (`bgp_preexport`, `bgp_update_attrs`) ever changes or removes a present OTC or tests its value for a Private Use ASN (`docs/architecture/meta/role.md`, Facts). The role page's 2026-12-07 Design decisions row forbids it
- FRR as the source of the private OTC (a second FRR container with a Private Use AS and `local-role provider` stamping it): closer to a real data-centre edge, but the raw injector already sources OTC-bearing routes in `bgp-role-otc-withdraw-frr`, and the boundary decision does not depend on who set the OTC
- The counter read in the fixture rather than the interop checker: set aside because the fixture package's `// Design:` headers name some 140 pages, so the change would owe the decisions of every one of them, while the interop checker already reads `show metrics values`
- No interop scenario, relying on the `.ci` files: refused by `ai/rules/interop-and-goal-validation.md` for a protocol behavior

### Documents departed from
none.

### Choices for Thomas

**1. How a private OTC is kept from leaving the Internet-facing AS.**
Answered on 2026-12-07: follow RFC 9234, FRR and BIRD. Ze keeps withholding
the route, and never rewrites or strips an OTC Attribute a route already
carries. His words, transcribed, are in
`plan/records/ruling-otc-private-asn-follows-rfc-9234.md`, and the ruling is
the 2026-12-07 row of `docs/architecture/meta/role.md`, Design decisions. He
also said the choice should never have been put to him: an RFC answers it, and
breaking an RFC needs a justification this one lacked (`ai/META-DECISIONS.md`,
"RFC compliance is the line"). No choice remains open.

## Implementation Steps

1. **Phase: functional proof.** Write the four `.ci` files through `/ze-test` against the unchanged fixture, run them, then force `privateOTCLeavesPublicAS` false and confirm all four go red, then restore.
2. **Phase: interop proof.** Write the scenario pair and its checker, run it against FRR, then revert the check, rebuild the Ze image, record the red through `./le rfc record`, restore and rebuild.
3. **Phase: closure.** `./le rfc check` for `rfc9234`; re-judge the audit if the new tag stales it; `/ze-review`.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-7 has concrete proof across the four `.ci` files, the two FRR interop scenarios, the checker, and the `RFC9234-5-9` discrimination record |
| Correctness | Both `.ci` control variants assert exact byte-for-byte OTC preservation (64497 and 64496) and reject either NLRI encoding of the private-OTC route; the interop checker verifies Ze's RIB holds both injected prefixes, FRR receives P2 with OTC 64497, FRR stays established across the 30 s absence window, P1 is absent at FRR, and `ze_role_route_suppressions_total{reason="private-otc"}` >= 1 |
| Discrimination | Forcing `privateOTCLeavesPublicAS` to return false turns all four `.ci` files and the FRR interop scenario red (with FRR receiving P1 carrying OTC 64512 and counter = 0), and `./le rfc record` records that red |
| Forked parity | Both `.ci` control variants and the FRR interop scenario run with `bgp-role` internal and forked, proving the forked metrics publisher carries `private-otc` to `show metrics values` |
| No product-code drift | No product code in `internal/component/bgp/plugins/role` or engine/config packages changes unless A-5 exposes a forked-metrics defect |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Four `.ci` functional tests (`role-otc-private-boundary{,-upstream}{,-forked}.ci`) | `ls test/plugin/role-otc-private-boundary*.ci` and `./le test functional plugin` |
| FRR interop scenario pair (`bgp-role-otc-private-boundary-frr{,-forked}`) | `ls test/interop/scenarios/bgp-role-otc-private-boundary-frr*` and `./le test integration` for both scenarios |
| Interop checker tagged `// RFC requirement: RFC9234-5-9` | `grep -rn RFC9234-5-9 internal/le/interoplab/bgp/` and `./le test unit pkg path ./internal/le/interoplab/bgp/` |
| Fresh discrimination record and clean `rfc9234` check | `./le rfc check` for `rfc9234` |

### Security Review Checklist

| Check | What to look for |
|-------|------------------|
| Untrusted / forged wire OTC | Verify the interop scenario exercises a raw peer-supplied Private Use OTC (64512) crossing Ze's Internet-facing edge and proves it is withheld rather than leaked or silently rewritten |
| Vacuity / fail-open proof | Confirm positive control (P2 with OTC 64497), RIB presence of P1, established FRR session after the absence window, counter >= 1, and recorded red with the boundary check disabled |
| No secrets or host paths | Confirm `.ci` files and scenario configs contain only RFC 5398 / RFC 6996 documentation/private ASNs, loopback/lab addresses, and no host paths or credentials |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## RFC Documentation (Scope: protocol)

No enforcing code changes: `privateOTCLeavesPublicAS` already carries the RFC 9234 Section 5 quotes of both rows. The new interop checker carries `// RFC requirement: RFC9234-5-9` above its absence assertion.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 9234 Section 5, RFC9234-5-9 | Any eBGP session between two public ASNs with the `bgp-role` plugin running (its OTC egress member is inserted on every peer): an advertised unicast route carrying a Private Use OTC is not sent. Scope reading: the requirement closes the paragraph on private AS numbers behind an Internet-facing ASN (`standards/rfc/full/rfc9234.txt` lines 383-388: "The procedures specified in this document in scenarios that use private AS numbers behind an Internet-facing ASN (e.g., a data-center network [RFC7938] or stub customer) may be used, but any details are outside the scope of this document. On egress from the Internet-facing AS, the OTC Attribute MUST NOT contain a value other than the Internet-facing ASN."), so it bounds Private Use values from behind that ASN; an OTC equal to Ze's AS, or one a public upstream AS set (lines 390-391: "Once the OTC Attribute has been set, it MUST be preserved unchanged"), is sent unchanged | None: RFC9234-5-11 gives the operator no override, and the `remove-private-as` filter acts on AS_PATH only | `role-otc-private-boundary` and `role-otc-private-boundary-upstream` files with their forked siblings, `bgp-role-otc-private-boundary-frr` pair, the four tagged units | n/a |
| RFC 9234 Section 5, RFC9234-5-6 | Every session: a present OTC is sent unchanged or not at all | None | `TestPrivateOTCBoundaryPreservesOtherSessions`; the own-AS and upstream `.ci` control routes | n/a |

## Checklist

- [x] Tests written (`d8e3e75a86`: 4 `.ci` files, 2 FRR interop scenarios, `checkOTCPrivateBoundary` + 4 unit test suites)
- [x] Tests FAIL under mutant (`privateOTCLeavesPublicAS` in `internal/component/bgp/plugins/role/otc.go`, `dest.IsIBGP` -> `!dest.IsIBGP`: 0/4 `.ci` PASS, all 4 fail with `ZE-OBSERVER-FAIL: public egress sent 2 route updates` + `ZE-PEER-REJECTED`; `./le rfc record` 2/2 consecutive broken FRR runs fail at `assertion 5: FRR learned 10.10.1.0/24 (OTC 64512, private-otc suppressions 0)`)
- [x] Tests PASS (Linux: 4/4 `.ci` PASS + 320/320 load stress; `bgp-role-otc-private-boundary-frr` PASS 4m32s / 1m43s; `bgp-role-otc-private-boundary-frr-forked` PASS 2m36s; Mac: `interoplab/bgp` unit tests PASS `-race` 2.39s; `plugins/role` unit tests PASS `-race` 1.523s; `./le rfc check` clean on `RFC9234-5-9`)
- [x] Scoped verification run by main thread (with `./le go lint run scope "./internal/le/interoplab/bgp/..."`, `./le rfc check`, and `./le doc pages list spec bgp-otc-internet-facing-edge` confirmed in closure Owed commands)
- [x] Closure: closure sections appended, independent `/ze-review` gate CLEAN and hash-pinned, Commit A + Commit B (`remove` + `no-news`) handed back to main thread

---

## Implementation Summary

### What Was Implemented
- `d8e3e75a86` (`test, interop: add RFC 9234 private-OTC boundary proofs`):
  - Four `.ci` functional tests under `test/plugin/` driving `le test fixture plugin/role-private-otc-boundary` against a real `ze` daemon with `bgp-role` internal and forked (`process separate;`), covering both Ze's own public AS control (OTC 64497) and a public upstream AS control (OTC 64496): `role-otc-private-boundary.ci`, `role-otc-private-boundary-upstream.ci`, `role-otc-private-boundary-forked.ci`, `role-otc-private-boundary-upstream-forked.ci` (AC-1, AC-2).
  - Two Docker interop scenarios under `test/interop/scenarios/` (`bgp-role-otc-private-boundary-frr` and `bgp-role-otc-private-boundary-frr-forked`, FRR 10.7.1 without `local-role`, raw injector AS 64512 sending P1 `10.10.1.0/24` with OTC 64512 and P2 `10.10.2.0/24` without OTC, Ze AS 64497 with `import provider` toward Customer FRR AS 64498, Prometheus enabled) (AC-3, AC-4, AC-5).
  - Interop checker `checkOTCPrivateBoundary` in `internal/le/interoplab/bgp/check_otc_private_boundary.go` tagged `// RFC requirement: RFC9234-5-9 negative`, registered under both scenario names in `check_special.go`, pinned in `TestRFCInteropCheckerBindings` (`bgp_test.go`), and covered by both-polarity unit tests in `check_otc_private_boundary_test.go` (`TestRolePrivateOTCSuppressionCount`, `TestRequireZeReceivedPrefixes`, `TestHoldFRRRouteWithheld`, `TestCheckOTCPrivateBoundaryFailureAssertions`).
- `9a033e252c` (`rfc: record RFC9234-5-9 interop mutant proof and re-audit`):
  - Mutant discrimination record for `internal/le/interoplab/bgp/check_otc_private_boundary.go::checkOTCPrivateBoundary` (`privateOTCLeavesPublicAS` `dest.IsIBGP` -> `!dest.IsIBGP`, citation `5`) in `standards/rfc/discrimination/rfc9234/RFC9234-5-9.json` (AC-6).
  - Independent `/ze-rfc-audit` re-audit stamping `RFC9234-5-9` as `enforced` across all 5 tagged units in `standards/rfc/audit/rfc9234/RFC9234-5-9.json` (AC-7).
- Closure Commit A stale-citer cleanup:
  - Updated `plan/records/release-user-defects-by-impact.md` row 11 and `plan/records/ruling-otc-private-asn-follows-rfc-9234.md` to bare stem `` `spec-bgp-otc-internet-facing-edge` `` before Commit B removes the spec file.

### Bugs Found/Fixed
- None in product code: `privateOTCLeavesPublicAS` (`internal/component/bgp/plugins/role/otc.go`) and forked metrics transport (`withForkedMetrics`, `sdk.NewMetricsPublisher`, `opMetricsPublish`) both passed end-to-end as implemented.

### Documentation Updates
- None required in `docs/`, `features/`, or `website/`: `docs/guide/bgp-role.md` ("Scope" and "Config That Cannot Be Reached") and `docs/architecture/meta/role.md` (Observability, Design decisions, Facts) already document the Internet-facing private-OTC withhold and `ze_role_route_suppressions_total{reason="private-otc"}` with valid source anchors. Verified via `./le spec citation anchors spec plan/release/fixes/spec-bgp-otc-internet-facing-edge.md` and `git grep -n -E 'private-otc|role-otc-private-boundary|bgp-role-otc-private-boundary|check_otc_private_boundary|check_special\.go|bgp_test\.go' -- docs/ features/ website/`.
- `./le doc check all`: 0 issues on any file touched by this spec (3 pre-existing unrelated issues: `docs/guide/dataplane-features.md` drift + 2 sandbox `operation not permitted` reads of `../wiki/command-catalog.md` and `../gh-pages/data/cli-commands.json`; 2 pre-existing journal `CAPTURE UNRESOLVED` lines).
- Public pages: operators see no change (`no-news` on Commit B). Checked `docs/guide/bgp-role.md`, `docs/architecture/meta/role.md`, `features/plugins.md`, `docs/comparison.md`, and `website/data/comparisons/bgp.json` against the diff; none is stale. `./le doc pages list spec bgp-otc-internet-facing-edge` is in main-thread Owed commands because the subagent sandbox cannot stat `../wiki/.git`.
- Wiki pages left behind: none expected (proof-only change with no `docs/` edits; confirmed when main thread runs `./le doc pages list spec bgp-otc-internet-facing-edge`).

### Deviations from Plan
- None. All 7 ACs were delivered as specified with zero product-code changes.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Functional `.ci` files running `plugin/role-private-otc-boundary` internal and forked, own-AS control (64497) and public upstream AS control (64496) | Done | `test/plugin/role-otc-private-boundary{,-upstream}{,-forked}.ci` | 4/4 PASS + 320/320 load stress + 4/4 red under mutant |
| FRR interop scenario pair (internal + forked) proving stamped control (OTC 64497), private-OTC (64512) withheld across 30s window, `private-otc` counter >= 1, and recorded red proof | Done | `test/interop/scenarios/bgp-role-otc-private-boundary-frr{,-forked}/`, `internal/le/interoplab/bgp/check_otc_private_boundary.go`, `standards/rfc/discrimination/rfc9234/RFC9234-5-9.json` | Both scenarios PASS against FRR 10.7.1; mutant red recorded and re-audited `enforced` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `test/plugin/role-otc-private-boundary.ci`, `test/plugin/role-otc-private-boundary-upstream.ci` | Linux `./le test bgp plugin --pattern role-otc-private-boundary`: PASS (1.4s each) + 80/80 stress each |
| AC-2 | Done | `test/plugin/role-otc-private-boundary-forked.ci`, `test/plugin/role-otc-private-boundary-upstream-forked.ci` | Linux `./le test bgp plugin --pattern role-otc-private-boundary`: PASS (1.5s each) + 80/80 stress each |
| AC-3 | Done | `test/interop/scenarios/bgp-role-otc-private-boundary-frr/`, `checkOTCPrivateBoundary` assertions 1-6 | Linux FRR 10.7.1: PASS (4m32s; 1m43s clean in `./le rfc record`) |
| AC-4 | Done | `checkOTCPrivateBoundary` assertion 7 (`waitRolePrivateOTCSuppression`, `rolePrivateOTCSuppressionCount`) | Linux FRR 10.7.1: `ze_role_route_suppressions_total{reason="private-otc"} >= 1` verified |
| AC-5 | Done | `test/interop/scenarios/bgp-role-otc-private-boundary-frr-forked/`, `checkOTCPrivateBoundary` | Linux FRR 10.7.1: PASS (2m36s), confirming A-5 forked metrics transport |
| AC-6 | Done | `GOFLAGS=-overlay` mutant on `privateOTCLeavesPublicAS` (`internal/component/bgp/plugins/role/otc.go`, `dest.IsIBGP` -> `!dest.IsIBGP`) + `./le rfc record` in `standards/rfc/discrimination/rfc9234/RFC9234-5-9.json` | 0/4 `.ci` PASS (`ZE-OBSERVER-FAIL` + `ZE-PEER-REJECTED`); 2/2 consecutive broken FRR runs fail at `assertion 5: FRR learned 10.10.1.0/24 (OTC 64512, private-otc suppressions 0)` |
| AC-7 | Done | `internal/component/bgp/plugins/role/rfc9234_{private_,}otc_test.go`, `standards/rfc/audit/rfc9234/RFC9234-5-9.json` | Mac `-race` unit run PASS (1.523s); independent `/ze-rfc-audit` (`48f2cd8b`) stamped `enforced` across all 5 units; `./le rfc check` zero findings on `RFC9234-5-9` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestRFC9234PrivateOTCDoesNotLeavePublicEgress`, `TestPublicOTCBoundaryStillStampsUnmarkedRoutes`, `TestPrivateOTCBoundaryPreservesOtherSessions`, `TestOTCEgressStampLocalASN` | Done (existing, unchanged) | `internal/component/bgp/plugins/role/rfc9234_private_otc_test.go`, `rfc9234_otc_test.go` | PASS (`-race`, 1.523s) |
| `TestRolePrivateOTCSuppressionCount`, `TestRequireZeReceivedPrefixes`, `TestHoldFRRRouteWithheld`, `TestCheckOTCPrivateBoundaryFailureAssertions`, `TestRFCInteropCheckerBindings` | Done (added) | `internal/le/interoplab/bgp/check_otc_private_boundary_test.go`, `bgp_test.go` | PASS (`-race`, 2.39s) |
| `role-otc-private-boundary`, `role-otc-private-boundary-upstream`, `role-otc-private-boundary-forked`, `role-otc-private-boundary-upstream-forked` | Done | `test/plugin/role-otc-private-boundary*.ci` | 4/4 PASS + 320/320 load stress + 4/4 red under mutant |
| `bgp-role-otc-private-boundary-frr`, `bgp-role-otc-private-boundary-frr-forked` | Done | `test/interop/scenarios/bgp-role-otc-private-boundary-frr*` | Both PASS against FRR 10.7.1; internal recorded red via `./le rfc record` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `test/plugin/role-otc-private-boundary{,-upstream}{,-forked}.ci` (4 files) | Done (`d8e3e75a86`) | Under `test/plugin` |
| `test/interop/scenarios/bgp-role-otc-private-boundary-frr{,-forked}/{frr-image,frr.conf,inject-args,inject.msg,ze.conf}` (10 files) | Done (`d8e3e75a86`) | Under `test/interop/scenarios` |
| `internal/le/interoplab/bgp/{check_otc_private_boundary.go,check_otc_private_boundary_test.go,check_special.go,bgp_test.go}` (4 files) | Done (`d8e3e75a86`) | Under `internal/le/interoplab/bgp` |
| `standards/rfc/discrimination/rfc9234/RFC9234-5-9.json` | Done (`9a033e252c`) | Under `standards/rfc/discrimination/rfc9234` |
| `standards/rfc/audit/rfc9234/RFC9234-5-9.json` | Done (`9a033e252c`) | Independent re-audit required by AC-7 |
| `plan/records/release-user-defects-by-impact.md`, `plan/records/ruling-otc-private-asn-follows-rfc-9234.md` | Done (Commit A) | Stale spec citations restated as bare stem before Commit B removal |

### Audit Summary
- **Total items:** 7 ACs, 20 implementation/RFC files + 2 stale-citer edits, 4 functional tests, 2 interop scenarios, 5 checker/binding unit test suites
- **Done:** All
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| The Internet-facing boundary holds through a real daemon, internal and forked (own-AS and public upstream controls) | Functional `.ci` + load stress + mutant red proof | `./le test bgp plugin --pattern role-otc-private-boundary` on Linux (`d8e3e75a86`): 4/4 PASS (`1471` 1.5s, `1472` 1.5s, `1473` 1.4s, `1474` 1.4s); load stress (`burners=64 parallel=16 iterations=80`) 320/320 PASS; `GOFLAGS=-overlay` mutant (`privateOTCLeavesPublicAS` `dest.IsIBGP` -> `!dest.IsIBGP`) 0/4 PASS (`ZE-OBSERVER-FAIL: public egress sent 2 route updates` + `ZE-PEER-REJECTED: 180A0000`) |
| Another implementation never receives a Private Use OTC from Ze's public edge, while Ze's routes still reach it | FRR 10.7.1 Docker interop + mutant discrimination record | `bgp-role-otc-private-boundary-frr` PASS (4m32s; 1m43s clean during `./le rfc record`) and `bgp-role-otc-private-boundary-frr-forked` PASS (2m36s); `./le rfc record` exit 0 (8m24s) with 2/2 consecutive broken runs failing at `assertion 5: FRR learned 10.10.1.0/24 (OTC 64512, private-otc suppressions 0)`, sealed in `standards/rfc/discrimination/rfc9234/RFC9234-5-9.json` (`9a033e252c`) |
| An operator can see why the route is missing, internal and forked | FRR 10.7.1 interop metric assertion + checker unit tests | `checkOTCPrivateBoundary` assertion 7 (`waitRolePrivateOTCSuppression`) verified `ze_role_route_suppressions_total{reason="private-otc"} >= 1` in both `bgp-role-otc-private-boundary-frr` and `bgp-role-otc-private-boundary-frr-forked`; `TestRolePrivateOTCSuppressionCount` PASS (`-race`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | All 7 ACs, functional proofs, FRR interop proofs (internal + forked), mutant red record, and RFC9234-5-9 re-audit are complete | n/a |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/bgp-otc-internet-facing-edge-7ac6227b-0a8b-4039-926e-a224b10d7773.md` |
| `./le spec review check` | `review_gate: OK (8 code files, clean, hashes match tmp/review/bgp-otc-internet-facing-edge-7ac6227b-0a8b-4039-926e-a224b10d7773.md)` |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring+spec-completeness, security+edge-cases+vacuity, design-documents+docs+rfc+go-style (all 3 lenses over complete diff of `d8e3e75a86`, `9a033e252c`, and Commit A citer edits) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | Independent Run 1 CLEAN: 0 BLOCKER, 0 ISSUE, 0 NOTE | all 22 reviewed files | n/a |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/plugin/role-otc-private-boundary{,-upstream}{,-forked}.ci` | Yes | `ls -la test/plugin/role-otc-private-boundary*.ci`: 4 files (5244B, 5371B, 5669B, 5761B) |
| `test/interop/scenarios/bgp-role-otc-private-boundary-frr/{frr-image,frr.conf,inject-args,inject.msg,ze.conf}` | Yes | `ls -la test/interop/scenarios/bgp-role-otc-private-boundary-frr`: all 5 files present (101B, 1064B, 12B, 1999B, 2021B) |
| `test/interop/scenarios/bgp-role-otc-private-boundary-frr-forked/{frr-image,frr.conf,inject-args,inject.msg,ze.conf}` | Yes | `ls -la test/interop/scenarios/bgp-role-otc-private-boundary-frr-forked`: all 5 files present (101B, 1064B, 12B, 2006B, 1762B) |
| `internal/le/interoplab/bgp/{check_otc_private_boundary.go,check_otc_private_boundary_test.go,check_special.go,bgp_test.go}` | Yes | `git show --stat d8e3e75a86` + `./le go style check` OK on all 4 files |
| `standards/rfc/discrimination/rfc9234/RFC9234-5-9.json`, `standards/rfc/audit/rfc9234/RFC9234-5-9.json` | Yes | `git show --stat 9a033e252c`: 5 discrimination entries (incl. `checkOTCPrivateBoundary` mutant) and `verdict: "enforced"` across all 5 units |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Internal own-AS (64497) and upstream (64496) `.ci` controls arrive byte-identical while OTC 64512 is withheld and both remain in Adj-RIB-In | Read `role-otc-private-boundary.ci` (`C023040000FBF1` expected, `180A0000` rejected, `reason=private-otc` stderr) and `role-otc-private-boundary-upstream.ci` (`C023040000FBF0` expected) + `role_private_otc.go` (`rolePrivateOTCBoundary`); Linux PASS (1.4s each) + 80/80 stress each |
| AC-2 | Forked siblings (`process separate;`) match AC-1 | Read `role-otc-private-boundary-forked.ci` and `role-otc-private-boundary-upstream-forked.ci`; Linux PASS (1.5s each) + 80/80 stress each |
| AC-3 | FRR holds P2 with OTC 64497, Ze RIB holds P1+P2, P1 absent at FRR across 30s, FRR stays Established | Read `check_otc_private_boundary.go` (`checkOTCPrivateBoundary`, assertions 1-6) + `grep -rn RFC9234-5-9 internal/le/interoplab/bgp/`; Linux FRR 10.7.1 PASS (4m32s; 1m43s clean) |
| AC-4 | `ze_role_route_suppressions_total{reason="private-otc"} >= 1` via `show metrics values` | Read `check_otc_private_boundary.go` (`waitRolePrivateOTCSuppression`, `rolePrivateOTCSuppressionCount`); Linux FRR 10.7.1 PASS + Mac `TestRolePrivateOTCSuppressionCount` PASS (`-race`) |
| AC-5 | Forked FRR scenario matches AC-3 and AC-4 | `diff -u` of scenario directories confirms only `ze.conf` bus block (`process separate;` + hub) and `inject.msg` comment differ; Linux FRR 10.7.1 PASS (2m36s) |
| AC-6 | Disabling `privateOTCLeavesPublicAS` turns all 4 `.ci` files and FRR interop red; recorded via `./le rfc record` | `GOFLAGS=-overlay` mutant (`privateOTCLeavesPublicAS` `dest.IsIBGP` -> `!dest.IsIBGP`): 0/4 `.ci` PASS; `standards/rfc/discrimination/rfc9234/RFC9234-5-9.json` entry 5 (`route: "mutant"`, `citation: "5"`, `unit-sha: "8b3609ddbc72ac74"`, `producer-sha: "3e50ea2446ab721f"`) |
| AC-7 | Existing 4 tagged units unchanged and pass; `RFC9234-5-9` audit stays `enforced`; `./le rfc check` clean | `grep` confirmed all 4 test funcs in `internal/component/bgp/plugins/role/`; Mac `-race` PASS (1.523s); `standards/rfc/audit/rfc9234/RFC9234-5-9.json` `verdict: "enforced"` across all 5 units; `./le rfc check` zero findings on `RFC9234-5-9` (re-verified in main-thread Owed commands) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File / Scenario | Verified |
|-------------|---------------------|----------|
| UPDATE with Private Use OTC forwarded toward public external Customer (`bgp-role` internal) | `test/plugin/role-otc-private-boundary.ci`, `test/plugin/role-otc-private-boundary-upstream.ci` | Yes — read both files: `ze --plugin ze.bgp-role` runs `le test fixture plugin/role-private-otc-boundary` and two `le test peer` processes on `127.0.0.1` and `127.0.0.2` |
| Same with `bgp-role` forked (`process separate;`) | `test/plugin/role-otc-private-boundary-forked.ci`, `test/plugin/role-otc-private-boundary-upstream-forked.ci` | Yes — read both files: `endpoint bgp-role { internal bgp-role; process separate; }` relays `reason=private-otc` WARN and enforces identical wire verdict |
| Same over live eBGP wire to FRR 10.7.1 (internal + forked) | `test/interop/scenarios/bgp-role-otc-private-boundary-frr`, `bgp-role-otc-private-boundary-frr-forked` | Yes — registered in `specialCheckers` (`check_special.go`), pinned by `TestRFCInteropCheckerBindings` (`bgp_test.go`), both ran green against FRR 10.7.1 |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `checkOTCPrivateBoundary` assertion 4 (`waitZeReceivedPrefixes`) passed on both live FRR scenarios, proving P1 (`10.10.1.0/24`) and P2 (`10.10.2.0/24`) entered Ze's received RIB from roleless injector AS 64512 |
| A-2 | confirmed | `checkOTCPrivateBoundary` assertion 3 decoded OTC 64497 from FRR `show bgp ipv4 unicast 10.10.2.0/24`, and mutant red run decoded leaked OTC 64512 on `10.10.1.0/24` |
| A-3 | confirmed | `frr.conf` omits `local-role`; FRR printed Ze's stamped OTC 64497 on P2 and leaked OTC 64512 verbatim on P1 during mutant red |
| A-4 | confirmed | AS 64497 and 64498 treated as public by `otcPrivateASN` (`internal/component/bgp/plugins/role/otc.go`), confirmed live by all 4 `.ci` tests and both FRR scenarios + mutant red |
| A-5 | confirmed | `bgp-role-otc-private-boundary-frr-forked` passed live in 2m36s on Linux, proving `ze_role_route_suppressions_total{reason="private-otc"} >= 1` reaches `show metrics values` over forked metrics transport |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/guide/bgp-role.md` & `docs/architecture/meta/role.md` (withhold + `private-otc` counter) | Read both files against `internal/component/bgp/plugins/role/otc.go` (`privateOTCLeavesPublicAS`); both already state the exact withhold and counter with valid source anchors | Yes |
| Existing source anchors to changed files | `./le spec citation anchors spec plan/release/fixes/spec-bgp-otc-internet-facing-edge.md` + `git grep` on `docs/` show only unrelated untouched symbols in `check_special.go` and `bgp_test.go` | Yes |
| Public pages & comparisons (`features/`, `docs/comparison.md`, `website/data/comparisons/bgp.json`) | Proof-only spec with no operator-visible change (`no-news` on Commit B); `docs/comparison.md` and `website/data/comparisons/bgp.json` (`BGP Roles (RFC 9234)`) already mark Ze as `Yes`; `docs/features/rfc-status.md` is derived/untracked (`8ae7424594`) | Yes |
| Stale spec citers cleared before Commit B removal | `git grep spec-bgp-otc-internet-facing-edge`: updated `plan/records/release-user-defects-by-impact.md` and `plan/records/ruling-otc-private-asn-follows-rfc-9234.md` to bare stem `` `spec-bgp-otc-internet-facing-edge` `` | Yes |
