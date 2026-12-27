# RFC 7454 - BGP Operations and Security

No entry in the public support list. Every requirement listed for RFC 7454, the tests linked to it, and their recorded reviews. This summary is excluded from automatic compliance checks.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 0 | of 0 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 0 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 0 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 0 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 0 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 0 | 0 of 0 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |
| Audit verdicts | 0 | of 0 mandatory requirements reviewed | 0 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 0 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 0 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 0 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 0 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 0 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level), not checked | 0 | of 64 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements listed in this summary. This RFC is excluded from automatic checks (non-normative), so these requirements are not checked. The counts above show what the summary records. |

No card above is a part of a population, so there is nothing to add up.

A color names what the measure MEANS, not how well Ze scores on it. Green is a good outcome at any value, red is a bad one, and neither a population nor a scope count is an outcome, so both take no color. The number under the label is what says how far Ze has got. An outlined card with no colored edge, under Totals, is a total the other cards are counted against, not a measure.

| Card | Tone here | Why that color |
|---|---|---|
| Out of scope | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Tested both ways | ok | green at every value: a test pair is the outcome this gate exists to produce, and the count under the label is what says how far Ze has got |
| One polarity plus reason | ok | green at every value: where no counter-case exists, one polarity IS the complete answer, and a recorded reason is what the gate demands beside it |
| One polarity, unexcused | ok | green at zero, RED above it: one test direction is missing without a recorded reason |
| Partial test coverage | ok | green at zero, RED above it: testing one clause does not verify the whole requirement |
| Declared gap or no test | ok | green at zero, RED above it: a binding obligation that nothing shows Ze meets is owed, whether or not a reason is stated |
| Not applicable | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Met below Ze | neutral | no color: an obligation met below Ze is neither a test Ze wrote nor work Ze owes, and the two green counts above are what says how much Ze's own tests verify |
| Optional feature declined | neutral | no color: an obligation whose condition Ze never meets is neither an achievement nor a failure. The absent FEATURE is disclosed on the RFC's own status row, as an implementation gap a later scope decision can revisit |
| Linux cannot do this | neutral | neutral at every value: an evidenced platform limit is neither test verification nor a scope exemption |
| Tests shown to detect a fault | ok | green at every value: these tests have been shown to detect a deliberate fault. This card counts individual tests separately, so its total cannot be added to the requirement counts above |
| Audit verdicts | ok | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level), not checked | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | No entry in the public support list |
| Automatic checks | Excluded (non-normative) |
| Requirements | 64 |
| Mandatory requirements (MUST level), not checked | 0 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 0 |
| Tests linked to requirements | 0 |
| Recorded audit verdicts | 0 |
| Fault test records | 0 |
| Summary | `standards/rfc/short/rfc7454.md` |
| Requirement table | `standards/rfc/requirements/rfc7454.md` |
| RFC text | `standards/rfc/full/rfc7454.txt` |

## Automatic checks

Excluded from automatic checks (non-normative, the document imposes no MUST-level obligation on an implementation, so there is nothing to gate): BGP Operations and Security, published as BCP 194 with IETF category Best Current Practice. A capitalised MUST / MUST NOT / SHALL / SHALL NOT scan over standards/rfc/full/rfc7454.txt hits four keywords and all four sit inside the RFC 2119 key-words sentence of section 1.1, which tells a reader how to read the other sentences and states no obligation of its own. Outside that sentence the document uses no MUST-level keyword except one NOT REQUIRED in section 5.1, and that phrase negates a requirement instead of stating one. The summary written 2026-08-08 therefore captures 64 requirements and gates none of them: 42 SHOULD, 12 SHOULD NOT, 8 RECOMMENDED, 1 MAY, and the single NOT REQUIRED of section 5.1 recorded at the OPTIONAL level. The document also addresses network administrators rather than protocol implementers, and section 12 states that it "does not aim to describe existing BGP implementations". A zero-MUST BCP can reach the public ledger two ways, as a non-normative disposition or as a manual-walk extraction sign-off with a register-reason, and that choice is a ledger judgement for the owner. Thomas made it on 2026-08-12: non-normative, on the grounds that the scan recorded above finds no MUST-level keyword outside the key-words sentence, so backlog overstated a debt this text does not create. The choice is no longer open.

## Published support status

No entry in the public support list, so its summary declares `| Support | - |` and docs/features/rfc-status.md carries no row for RFC 7454.

## Coverage

RFC 7454 lists no mandatory requirements for these checks, so nothing is counted here.

## Figures

- **MUST bar**: no rows
- **Overview bar**: Not assessed 64

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 0 |
| MUST rows kept (the MUST bar) | 0 |
| Ze verified | 0 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 0 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 64 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 64 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc7454.json](../../../../../data/rfc/rfc7454.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC7454-2-1` | every configured exception might have an impact on the entire inter-domain routing environment, and network administrators SHOULD carefully appraise this impact before implementation. (§2) | SHOULD | 2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-4-1` | The BGP speaker needs to be protected from attempts to subvert the BGP session. This protection SHOULD be achieved by an Access Control List (ACL) that would discard all packets directed to TCP port 179 on the local device and sourced from an address not known or permitted to become a BGP neighbor. (§4) | SHOULD | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-4-2` | If supported, an ACL specific to the control plane of the router SHOULD be used (receive-ACL, control-plane policing, etc.), to avoid configuration of data-plane filters for packets transiting through the router (and therefore not reaching the control plane). (§4) | SHOULD | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-5.1-1` | While MD5 is still the most used mechanism due to its availability in vendors' equipment, TCP-AO SHOULD be preferred when implemented. (§5.1) | SHOULD | 5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-5.1-4` | network administrators SHOULD block spoofed packets (packets with a source IP address belonging to their IP address space) at all edges of their network (§5.1) | SHOULD | 5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-5.2-1` | Network administrators SHOULD implement TTL security on directly connected BGP peerings. (§5.2) | SHOULD | 5.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.1.1-1` | The IANA IPv4 Special-Purpose Address Registry [23] maintains the list of IPv4 special-purpose prefixes and their routing scope, and it SHOULD be used for prefix-filter configuration. (§6.1.1.1) | SHOULD | 6.1.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.1.1-2` | Prefixes with value "False" in column "Global" SHOULD be discarded on Internet BGP peerings. (§6.1.1.1) | SHOULD | 6.1.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.1.2-1` | The IANA IPv6 Special-Purpose Address Registry [24] maintains the list of IPv6 special-purpose prefixes and their routing scope, and it SHOULD be used for prefix-filter configuration. (§6.1.1.2) | SHOULD | 6.1.1.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.1.2-2` | Only prefixes with value "False" in column "Global" SHOULD be discarded on Internet BGP peerings. (§6.1.1.2) | SHOULD | 6.1.1.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.2.1-1` | network administrators SHOULD ensure that all IPv6 prefix filters are updated within a maximum of one month after any change in the list of IPv6 prefixes allocated by IANA. (§6.1.2.1) | SHOULD | 6.1.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.2.2.1-1` | Refreshing the filters on a daily basis SHOULD be considered (§6.1.2.2.1) | SHOULD | 6.1.2.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.2.2.1-2` | network administrators SHOULD publish and maintain their resources properly in the IRR database maintained by their RIR, when available. (§6.1.2.2.1) | SHOULD | 6.1.2.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.2.2.2-1` | network administrators SHOULD implement any SIDR proposed mechanism (for example, route origin validation) on top of the other existing mechanisms even if they could sometimes appear to be targeting the same goal. (§6.1.2.2.2) | SHOULD | 6.1.2.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.2.2.2-2` | If route origin validation is implemented, the reader SHOULD refer to the rules described in RFC 7115 [15]. (§6.1.2.2.2) | SHOULD | 6.1.2.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.2.2.2-3` | each external route received on a router SHOULD be checked against the Resource Public Key Infrastructure (RPKI) data set (§6.1.2.2.2) | SHOULD | 6.1.2.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.2.2.2-4` | If a corresponding ROA (Route Origin Authorization) is found and is valid, then the prefix SHOULD be accepted. (§6.1.2.2.2) | SHOULD | 6.1.2.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.2.2.2-5` | If the ROA is found and is INVALID, then the prefix SHOULD be discarded. (§6.1.2.2.2) | SHOULD | 6.1.2.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.2.2.2-6` | If a ROA is not found, then the prefix SHOULD be accepted (§6.1.2.2.2) | SHOULD | 6.1.2.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.2.2.2-7` | If a ROA is not found, then the prefix SHOULD be accepted, but the corresponding route SHOULD be given a low preference. (§6.1.2.2.2) | SHOULD | 6.1.2.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.2.2.2-8` | network administrators SHOULD sign their routing objects so their routes can be validated by other networks running origin validation. (§6.1.2.2.2) | SHOULD | 6.1.2.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.4-1` | A network SHOULD filter its own prefixes on peerings with all its peers (inbound direction). (§6.1.4) | SHOULD | 6.1.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.5.1-2` | If the IXP LAN prefix is accepted at all, it SHOULD only be accepted from the ASes that the IXP authorizes to announce it (§6.1.5.1) | SHOULD | 6.1.5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.5.2-1` | any IXP member SHOULD make sure it has a route for the IXP LAN prefix or a less specific prefix on all its routers (§6.1.5.2) | SHOULD | 6.1.5.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.5.2-2` | any IXP member SHOULD make sure it has a route for the IXP LAN prefix or a less specific prefix on all its routers and that it announces the IXP LAN prefix or the less specific route (up to a default route) to its downstreams. (§6.1.5.2) | SHOULD | 6.1.5.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.5.2-3` | The announcements done for this purpose SHOULD pass IRR-generated filters described in Section 6.1.2.2.1 as well as "prefixes that are too specific" filters described in Section 6.1.3. (§6.1.5.2) | SHOULD | 6.1.5.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.2.1.1.2-1` | Before applying a strict policy, the reader SHOULD check the impact on the filter and make sure the solution is not worse than the problem. (§6.2.1.1.2) | SHOULD | 6.2.1.1.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.2.2.1-1` | The inbound policy with end customers is pretty straightforward: only customer prefixes SHOULD be accepted (§6.2.2.1) | SHOULD | 6.2.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.2.2.1-2` | The inbound policy with end customers is pretty straightforward: only customer prefixes SHOULD be accepted, all others SHOULD be discarded. (§6.2.2.1) | SHOULD | 6.2.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-9-1` | Network administrators SHOULD accept from customers only 2-byte or 4-byte AS paths containing ASNs belonging to (or authorized to transit through) the customer. (§9) | SHOULD | 9 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-9-2` | If network administrators cannot build and generate filtering expressions to implement this, they SHOULD consider accepting only path lengths relevant to the type of customer they have (§9) | SHOULD | 9 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-9-3` | If network administrators cannot build and generate filtering expressions to implement this, they SHOULD consider accepting only path lengths relevant to the type of customer they have (as in, if these customers are a leaf or have customers of their own) and SHOULD try to discourage excessive prepending in such paths. (§9) | SHOULD | 9 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-9-5` | An exception could occur when an upstream is offering some particular service like black-hole origination based on a private AS number: in that case, prefixes SHOULD be accepted. (§9) | SHOULD | 9 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-9-10` | Private AS numbers are conventionally used in contexts that are "private" and SHOULD NOT be used in advertisements to BGP peers that are not party to such private arrangements, and they SHOULD be stripped when received from BGP peers that are not party to such private arrangements. (§9) | SHOULD | 9 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-10-1` | an inbound route policy SHOULD be applied on IXP peerings in order to set the next hop for accepted prefixes to the BGP peer IP address (belonging to the IXP LAN) that sent the prefix (§10) | SHOULD | 10 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-10-3` | This policy also SHOULD be adjusted if the best practice of Remote Triggered Black Holing (aka RTBH as described in RFC 6666 [13]) is implemented. (§10) | SHOULD | 10 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-11-1` | Network administrators SHOULD scrub inbound communities with their number in the high-order bits, and allow only those communities that customers/peers can use as a signaling mechanism (§11) | SHOULD | 11 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-11-3` | In particular, they SHOULD keep original communities when they apply a community. (§11) | SHOULD | 11 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-A-1` | Any IXP member SHOULD make sure it filters prefixes more specific than X.Y.0.0/23 from all its EBGP peers. (§A) | SHOULD | A | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-A-2` | The IXP SHOULD originate X.Y.0.0/22 and advertise it to its members through an EBGP peering (most likely from its BGP route servers, configured with AS64496). (§A) | SHOULD | A | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-A-3` | The IXP members SHOULD accept the IXP prefix only if it passes the IRR generated filters (§A) | SHOULD | A | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-A-4` | IXP members SHOULD then advertise X.Y.0.0/22 prefix to their downstreams. (§A) | SHOULD | A | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.2-1` | Network administrators SHOULD NOT consider solutions described in this section if they are not capable of maintaining updated prefix filters: the damage would probably be worse than the intended security policy. (§6.1.2) | SHOULD NOT | 6.1.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.4-2` | In some cases, for example, multihoming scenarios, such filters SHOULD NOT be applied, as this would break the desired redundancy. (§6.1.4) | SHOULD NOT | 6.1.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.5.1-1` | When a network is present on an IXP and peers with other IXP members over a common subnet (IXP LAN prefix), it SHOULD NOT accept more- specific prefixes for the IXP LAN prefix from any of its external BGP peers. (§6.1.5.1) | SHOULD NOT | 6.1.5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-9-4` | Network administrators SHOULD NOT accept prefixes with private AS numbers in the AS path unless the prefixes are from customers. (§9) | SHOULD NOT | 9 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-9-6` | Network administrators SHOULD NOT accept prefixes when the first AS number in the AS path is not the one of the peer's unless the peering is done toward a BGP route server [17] (for example, on an IXP) with transparent AS path handling. (§9) | SHOULD NOT | 9 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-9-7` | Network administrators SHOULD NOT advertise prefixes with a nonempty AS path unless they intend to provide transit for these prefixes. (§9) | SHOULD NOT | 9 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-9-8` | Network administrators SHOULD NOT advertise prefixes with upstream AS numbers in the AS path to their peering AS unless they intend to provide transit for these prefixes. (§9) | SHOULD NOT | 9 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-9-9` | Private AS numbers are conventionally used in contexts that are "private" and SHOULD NOT be used in advertisements to BGP peers that are not party to such private arrangements (§9) | SHOULD NOT | 9 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-9-11` | Network administrators SHOULD NOT override BGP's default behavior, i.e., they should not accept their own AS number in the AS path. (§9) | SHOULD NOT | 9 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-10-2` | This policy SHOULD NOT be used on route-server peerings or on peerings where network administrators intentionally permit the other side to send third-party next hops. (§10) | SHOULD NOT | 10 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-11-2` | Networks administrators SHOULD NOT remove other communities applied on received routes (communities not removed after application of the previous statement). (§11) | SHOULD NOT | 11 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-11-4` | In particular, network administrators SHOULD NOT (generally) remove the no-export community, as it is usually announced by their peer for a certain purpose. (§11) | SHOULD NOT | 11 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-5.1-3` | operators are RECOMMENDED to consider the trade-offs and to apply TCP session protection where appropriate. (§5.1) | RECOMMENDED | 5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.6.1-1` | Typically, the 0.0.0.0/0 prefix is not intended to be accepted or advertised except in specific customer/provider configurations; general filtering outside of these is RECOMMENDED. (§6.1.6.1) | RECOMMENDED | 6.1.6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.1.6.2-1` | Typically, the ::/0 prefix is not intended to be accepted or advertised except in specific customer/provider configurations; general filtering outside of these is RECOMMENDED. (§6.1.6.2) | RECOMMENDED | 6.1.6.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-6.2-1` | It is RECOMMENDED that each Autonomous System configures rules for advertised and received routes at all its borders (§6.2) | RECOMMENDED | 6.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-7-1` | This document RECOMMENDS following IETF and RIPE recommendations and using BGP route flap dampening with the adjusted configured thresholds. (§7) | RECOMMENDED | 7 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-8-1` | It is RECOMMENDED to configure a limit on the number of routes to be accepted from a peer. (§8) | RECOMMENDED | 8 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-8-2` | From peers, it is RECOMMENDED to have a limit lower than the number of routes in the Internet. (§8) | RECOMMENDED | 8 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-8-3` | From upstreams that provide full routing, it is RECOMMENDED to have a limit higher than the number of routes in the Internet. (§8) | RECOMMENDED | 8 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-4-3` | In addition to strict filtering, rate-limiting MAY be configured for accepted BGP traffic. (§4) | MAY | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC7454-5.1-2` | Protection of TCP sessions used by BGP is thus NOT REQUIRED even when peerings are established over shared networks where spoofing can be done (like IXPs) (§5.1) | OPTIONAL | 5.1 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

RFC 7454 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

RFC 7454 has no requirements included in automatic checks, linked to tests, or reviewed, so there is no test evidence to show.

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude (spec-rfc-profile-declared-membership review fix) |
| Signed off | 2026-10-26 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc7454.txt |
| Source fingerprint | 82b05a99d6a67464 |
| Record | standards/rfc/extraction/rfc7454.json |
| Mapped sentences | 0 |
| Declined as scope | 1 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | Title page, abstract, status, copyright and contents | 0 | skipped (front-matter) | Title page, abstract, status, copyright and contents |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 0 | reviewed | not stated |
| `5.1` | not stated | 1 | reviewed | not stated |
| `5.2` | not stated | 0 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `6.1` | not stated | 0 | reviewed | not stated |
| `6.1.1` | not stated | 0 | reviewed | not stated |
| `6.1.1.1` | not stated | 0 | reviewed | not stated |
| `6.1.1.2` | not stated | 0 | reviewed | not stated |
| `6.1.2` | not stated | 0 | reviewed | not stated |
| `6.1.2.1` | not stated | 0 | reviewed | not stated |
| `6.1.2.2` | not stated | 0 | reviewed | not stated |
| `6.1.2.2.1` | not stated | 0 | reviewed | not stated |
| `6.1.2.2.2` | not stated | 0 | reviewed | not stated |
| `6.1.3` | not stated | 0 | reviewed | not stated |
| `6.1.4` | not stated | 0 | reviewed | not stated |
| `6.1.5` | not stated | 0 | reviewed | not stated |
| `6.1.5.1` | not stated | 0 | reviewed | not stated |
| `6.1.5.2` | not stated | 0 | reviewed | not stated |
| `6.1.6` | not stated | 0 | reviewed | not stated |
| `6.1.6.1` | not stated | 0 | reviewed | not stated |
| `6.1.6.2` | not stated | 0 | reviewed | not stated |
| `6.2` | not stated | 0 | reviewed | not stated |
| `6.2.1` | not stated | 0 | reviewed | not stated |
| `6.2.1.1` | not stated | 0 | reviewed | not stated |
| `6.2.1.1.1` | not stated | 0 | reviewed | not stated |
| `6.2.1.1.2` | not stated | 0 | reviewed | not stated |
| `6.2.1.2` | not stated | 0 | reviewed | not stated |
| `6.2.2` | not stated | 0 | reviewed | not stated |
| `6.2.2.1` | not stated | 0 | reviewed | not stated |
| `6.2.2.2` | not stated | 0 | reviewed | not stated |
| `6.2.3` | not stated | 0 | reviewed | not stated |
| `6.2.3.1` | not stated | 0 | reviewed | not stated |
| `6.2.3.2` | not stated | 0 | reviewed | not stated |
| `6.3` | not stated | 0 | reviewed | not stated |
| `6.3.1` | not stated | 0 | reviewed | not stated |
| `6.3.2` | not stated | 0 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `9` | not stated | 0 | reviewed | not stated |
| `10` | not stated | 0 | reviewed | not stated |
| `11` | not stated | 0 | reviewed | not stated |
| `12` | not stated | 0 | reviewed | not stated |
| `13` | References | 0 | skipped (references) | References |
| `13.1` | Normative references | 0 | skipped (references) | Normative references |
| `13.2` | Informative references | 0 | skipped (references) | Informative references |
| `A` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `5.1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | NOT REQUIRED negates a requirement rather than stating one, and the sentence addresses operators, not an implementation: it directs nothing. Its advisory half, operators are RECOMMENDED to consider TCP session protection, is captured as RFC7454-5.1-3, and the NOT REQUIRED clause is recorded at the OPTIONAL level as RFC7454-5.1-2 | Protection of TCP sessions used by BGP is thus NOT REQUIRED even when peerings are established over shared networks where spoofing can be done (like IXPs), but operators are RECOMMENDED to consider the trade-offs and to apply TCP session protection where appropriate. |

## Superseded

No document obsoletes RFC 7454, so its obligations are stated where they were written.
