# Critical review of the Ze comparison tables

21 December 2026 · BGP, OSPF and IS-IS, and network operating systems

**Original review, before corrections.** The most consequential issues concern how Ze stores credentials and which protections cover dynamic BGP peers. The comparison also omits capabilities of several other projects. A reader should be able to distinguish a configurable option, working protocol behavior and an upstream test result.

The [evidence register](comparison-review-2026-12-21.csv) records every implementation and feature pair, including the evidence appendices. It preserves both the original claim and the source consulted for this review. The counts and input digests below describe the reviewed inputs. Links into the comparison data now point to the corrected entries.

## First pass on 21 December 2026

The revision corrects all 14 contradicted records and narrows or credits 431 others. Of those 431, 35 now explicitly leave the named operation unclear. The 23 previously definite answers without enough evidence now say Unclear. Open findings also include evidence appendix entries where a related operation failed to settle the question. All counts are records, including any duplicates between a matrix and its appendix.

### Disposition after the first pass

| Page | Supported | Corrected | Qualified | Open | Outside scope |
| --- | ---: | ---: | ---: | ---: | ---: |
| BGP | 689 | 3 | 204 | 234 | 14 |
| OSPF and IS-IS | 50 | 1 | 7 | 19 | 0 |
| Network OS | 873 | 10 | 185 | 158 | 1 |
| **Total** | **1,612** | **14** | **396** | **411** | **15** |

The 411 open records consist of 354 Unclear answers and 57 evidence notes that explain what remains unknown. Some notes describe the same questions as the matrix. The 52 previously unchecked combinations examined without conclusive results now say Unclear. The outside-scope category includes the 14 ExaBGP N/A entries whose exclusion the original review supported, plus the unspecified VyOS packet buffer implementation.

## Follow-up on 21 December 2026

We investigated all 354 entries marked Unclear after the first pass. We also revised 74 related appendix records. One of the 354 entries was itself in an appendix. These counts include repeated questions.

| Page | Yes | No within the stated scope | Partial | Descriptive finding | Unclear | Total |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| BGP | 6 | 119 | 3 | 43 | 63 | 234 |
| OSPF and IS-IS | 0 | 6 | 2 | 7 | 4 | 19 |
| Network OS | 12 | 24 | 3 | 17 | 45 | 101 |
| **Total** | **18** | **149** | **8** | **67** | **112** | **354** |

A descriptive finding records the particular operation we could establish. For instance, advertising an address family in OPEN leaves end-to-end exchange unverified. A negative finding requires a limit in the implementation, such as a closed list of negotiated families or a comparator that omits the named step. A search that found only a neighbouring feature leaves the answer unclear. The review date records when we inspected the evidence, including for inconclusive findings.

## Recheck of the 112 remaining findings on 21 December 2026

We traced the remaining questions through program entry points, protocol handlers, command trees, build recipes and upstream documentation. A negative answer applies only within the scope printed in the cell. For example, a daemon’s standard installation can omit a library even when the source tree contains reusable internal code. A descriptive answer identifies what the implementation actually does.

| Page | Yes | No within scope | Partial | Descriptive finding | Unclear | Total |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| BGP | 1 | 49 | 1 | 12 | 0 | 63 |
| OSPF and IS-IS | 0 | 4 | 0 | 0 | 0 | 4 |
| Network OS | 6 | 27 | 4 | 1 | 7 | 45 |
| **Total** | 7 | 80 | 5 | 13 | 7 | 112 |

We also updated 30 associated evidence notes and supplemented four other appendix entries with the FRR revision selected by the VyOS package recipe. A package recipe cannot identify the contents of every installed image.

We followed five additional appendix questions into the local freeRtr and VyOS sources. The web terminal and telemetry encoder now have direct references. The freeRtr application helper inventory and public plugin SDK, and the browser framework for the VyOS playground, remain unconfirmed.

We checked freeRtr at `ceb9f05b` and vyos-1x at `db29bdc8`. The local ExaBGP manual at `2d6190a2` describes a program passing a decoded route between peers. We confirmed the same passage in the [manual at the comparison revision](https://github.com/Exa-Networks/exabgp/blob/c0ed0b135e07c03cb855da7b3b3516b3b7ef0726/doc/man/exabgp.conf.5#L706-L712).

### Web review on 21 December 2026

We checked six questions against public sources. The previous table preserves the count before this search.

- **Symptom-based diagnostics.** We had credited Ze for a guide while requiring automatic diagnosis from VyOS. The [VyOS IPsec guide](https://docs.vyos.io/en/rolling/configuration/vpn/ipsec/troubleshooting_ipsec.html#viewing-logs-for-debugging) directs operators to the log when security associations are down. The [VPP script](https://docs.vyos.io/en/rolling/vpp/troubleshooting.html#vpp-diagnostic-collection-script) collects a preset list. The row now describes the Ze guide, VyOS guide and named freeRtr checks separately. These examples do not show automatic diagnosis.
- **VyOS looking glass.** [hyperglass](https://github.com/thatmattlove/hyperglass#features) and [Looking Glass](https://github.com/gmazoyer/looking-glass/blob/main/docs/configuration.md) support VyOS as external applications. Neither establishes that the router image includes a web viewer.
- **VyOS routing tests.** The [netlab results](https://release.netlab.tools/_html/vyos-clab-bgp) record a 4 September 2026 run of 04-originate. The [validation log](https://release.netlab.tools/vyos/clab/bgp/04-originate.yml-validate.log) shows sessions and receipt of 172.42.42.0/24 at three peers. The [lab inventory](https://release.netlab.tools/vyos/clab/bgp/04-originate.yml-up.log) identifies FRR 10.6.1 peers. [VyOS uses FRR](https://docs.vyos.io/en/rolling/configuration/system/frr.html) too. This is an external test with a shared routing implementation.
- **freeRtr captive portal, support archive and OpenAPI.** We downloaded the [upstream archive](http://www.freertr.org/rtr.zip) identified by [the release file](http://www.freertr.org/rtr.ver) and the version constants as 26.12.20-cur. Both URLs change over time. The archive SHA-256 was `af8d26b62c0872d26aac1b5264970a2cc6243073a9a2da8b87d45bb26c9218ac`. In `src/org/freertr/`, `serv/servHttpHost.java` lines 935–971 handle HTTP authentication, path permissions and redirects. `user/userFlash.java` lines 311–314 and 984–1007 package a directory. `serv/servHttpUtil.java` lines 136–167 and 1442–1492 dispatch permitted operations. These paths leave all three questions open. The published table still cites the pinned March source.

### Evidence still needed

The six Unclear entries cover five distinct questions. The services and diagnostics tables both cover freeRtr support archives. The links below point to the evidence we did find.

| Project | What to look for next | Evidence already inspected |
| --- | --- | --- |
| freeRtr | A portal login that changes network forwarding permissions | [Web authentication and redirection](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servHttp.java#L459-L464) |
| freeRtr | A single command that gathers logs, configuration and diagnostics before packaging them | [Archive creation from a directory](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/user/userFlash.java#L298) |
| freeRtr | An OpenAPI specification for the built-in HTTP commands | [Built-in API lists command permissions](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servHttpUtil.java#L122) |
| VyOS | A bundled web route viewer or looking glass | [Authenticated HTTP route queries](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/services/api/rest/routers.py#L852-L871) |
| VyOS | A test against a different routing implementation that checks exchanged routes | [netlab validation](https://release.netlab.tools/vyos/clab/bgp/04-originate.yml-validate.log) |

### Current disposition of the complete register

| Page | Supported | Corrected | Qualified | Open | Outside scope |
| --- | ---: | ---: | ---: | ---: | ---: |
| BGP | 864 | 3 | 263 | 0 | 14 |
| OSPF and IS-IS | 60 | 1 | 16 | 0 | 0 |
| Network OS | 991 | 10 | 211 | 14 | 1 |
| **Total** | 1,915 | 14 | 490 | 14 | 15 |

The 14 open records include six Unclear findings and eight appendix notes, some covering the same questions. Use `recheck = finding` and `current_status = Unclear` to see the six entries. Use `disposition = open` for all open records.

### Register columns

| Register field | How to use it |
| --- | --- |
| `review`, `action`, `assessment`, `evidence_url`, `locator` | Original finding, decision and evidence trail. A pointer on an open question identifies the boundary of the search. |
| `web_reviewed`, `before_web_review`, `supplemental_evidence` | Date of the web review, preceding record and any separately versioned source archive with its URL, SHA-256 and location. |
| `recheck`, `before_recheck` | Select findings and linked appendix entries from the second investigation. The JSON object preserves the preceding claim, source locations, explanations, hashes and disposition on changed rows. |
| `followup`, `followup_number` | Select the follow-up or its related appendix entries. Join on the number within this review to see both accounts of a finding. Use the IDs across reviews. |
| `explanation`, `evidence_hash` | Read the cell explanation. The extra SHA-256 digest covers the current claim hash, explanation, decoded evidence URL array and current locator, in order, as a compact UTF-8 JSON array. |
| `previous_disposition`, `previous_qualification`, `previous_evidence_urls`, `previous_locator` | Recover the disposition from the first pass and, for revisited entries, its wording and citations. |
| `disposition` | Filter for corrected, qualified, supported, open or outside scope. An open finding can still credit a related operation. |
| `file`, `json_pointer`, `current_line` | Resolve the cell in this revision with a JSON Pointer or open the line. An array reorder can change both positions. |
| `id`, `current_id` | Join revisions by identity. Keep both IDs when a feature is renamed. |
| `claim_hash`, `current_claim_hash`, `change` | Compare the claims before and after correction. The space-separated list of changed fields includes date changes. An empty list means those fields did not change. |
| `current_status`, `current_qualification`, `current_notes`, `current_feature` | Wording now used by the generator. The original columns remain unchanged. |
| `current_version`, `current_reviewed`, `source_key`, `current_source`, `current_locator` | Software revision, individual review date when recorded, JSON source key, URL and location within that source. |

`current_evidence_urls` and `current_note_urls` are JSON arrays inside the CSV. The first lists the primary source, inline cell links and additional references, including line locations extracted from the source inventory. The second holds links from the shared row notes. `example_url` identifies the feature example. Shared notes and examples do not prove an individual product claim. For an open record, the references identify what was inspected. For an archive, use `current_locator` to navigate to the file and symbol.

The website JSON remains the publication source. The register is a dated snapshot. For the next review, match the new JSON records against `current_id`, recompute the hash using the resolved source URL and software version, then inspect changed claims and open questions first. Recheck an unchanged claim when a rolling manual or the project revision changes. A hash compares wording and source pointers. It cannot detect changes behind a URL.

## Original findings by page

| Page | Records | Supported in scope | Contradicted | Qualify or expand | Unresolved | Outside scope |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| BGP | 1,144 | 703 | 3 | 219 | 219 | 0 |
| OSPF and IS-IS | 77 | 50 | 1 | 7 | 19 | 0 |
| Network OS | 1,227 | 873 | 10 | 205 | 138 | 1 |
| **Total** | 2,448 | 1,626 | 14 | 431 | 376 | 1 |

These counts describe records. One mistake may occur in a summary and its appendix. A qualification can add missing credit to a project, narrow a broad answer or clarify an ambiguous task. No tests were run for this review.

Of the 1,233 inherited findings, 1,029 have support within the scope in the register, 176 need qualification, 23 remain unresolved and five conflict with the evidence. Of the 726 inherited findings without a direct source, 617 now have support in the register, 100 need qualification, five remain unresolved and four conflict with the evidence. The 259 cells already carrying a review date include 45 needing qualification and 11 whose uncertainty remains justified.

## Priority findings in the original review

| Record | What the reader needs to know | Evidence |
| --- | --- | --- |
| [nos.json L3924](../../website/data/comparisons/nos.json#L3924) | **Ze TACACS secrets.** The editor persists the key as entered. The dump command can apply reversible `$9$` obfuscation. Redaction in a display does not encrypt the stored key. | [Evidence](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/tacacs.md#L89-L97) |
| [bgp.json L2261](../../website/data/comparisons/bgp.json#L2261) | **Ze session protection.** Scope TCP MD5 to explicitly addressed peers at this revision. A dynamic group password does not enforce listener authentication. Its first SYN-ACK can use the default TTL. Qualify GTSM and dynamic neighbors too. | [Evidence](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/bgp-peering.md#L223-L241) · [GTSM](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/bgp-peering.md#L237-L241) · [Dynamic peers](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/bgp-peering.md#L223-L241) |
| [nos.json L4322](../../website/data/comparisons/nos.json#L4322) | **Ze commit.** Use `commit now` for an immediate commit. The command parser rejects a bare `commit`. Separate web actions from CLI syntax. | [Evidence](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/cli/contract/commit.go#L82-L133) |
| [nos.json L4422](../../website/data/comparisons/nos.json#L4422) | **Ze OpenAPI.** The registered route is authenticated `GET /api/v1/openapi.json`. The shorter path appears in a stale comment. | [Evidence](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/api/rest/server.go#L460-L464) |
| [nos.json L4910](../../website/data/comparisons/nos.json#L4910) | **Ze dashboard.** Type bare `monitor bgp` interactively for the dashboard. The one-shot CLI command in the appendix streams events. | [Evidence](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/monitoring.md#L8-L23) |
| [nos.json L3310](../../website/data/comparisons/nos.json#L3310) | **Ze storage.** The live database is a directory. The appliance imports its ZeFS seed on first boot. | [Evidence](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/architecture/zefs-format.md#L635-L641) |
| [nos.json L3794](../../website/data/comparisons/nos.json#L3794) | **Ze address groups.** The YANG model has a `dynamic` container under address-group. Remove the obsolete `flags-dynamic` example. | [Evidence](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/firewall/yang/ze-firewall-conf.yang#L1140-L1175) |
| [nos.json L2109](../../website/data/comparisons/nos.json#L2109) | **freeRtr control-plane policy.** Per-VRF IPv4 and IPv6 controls exist in both directions. Reconcile the [appendix](../../website/data/comparisons/nos.json#L3936) and [gap list](../../website/compare/nos.md#L196). Limit Ze’s entry to BGP. | [Evidence](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgVrf.java#L806) · [Receive](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/ip/ipFwd.java#L1533) · [Transmit](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/ip/ipFwd.java#L1664) |
| [nos.json L4777](../../website/data/comparisons/nos.json#L4777) | **VyOS guest containers.** The generator writes Quadlet definitions under `/run/containers/systemd`. Correct the [second occurrence](../../website/data/comparisons/nos.json#L5215) as well. | [Evidence](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/conf_mode/container.py#L57) · [Unit creation](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/conf_mode/container.py#L634-L646) |
| [igp.json L164](../../website/data/comparisons/igp.json#L164) | **BIRD opaque LSAs.** Both versions originate OSPFv2 opaque Grace-LSAs. In `proto/ospf/topology.c`, see `ospf_originate_gr_lsa` at lines 1805 and 1788 respectively. Calls are in `proto/ospf/ospf.c` at lines 521 and 531. | [Evidence](https://bird.nic.cz/download/bird-2.19.2.tar.gz) · [BIRD 3.3.2 archive](https://bird.nic.cz/download/bird-3.3.2.tar.gz) |
| [bgp.json L2955](../../website/data/comparisons/bgp.json#L2955) | **GoBGP selection.** The comparator uses the peer ID and neighbor address. Withdraw the two unqualified claims for cluster length and originator ID. Loop checks and attribute handling serve other purposes. | [Evidence](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/internal/pkg/table/destination.go#L456-L522) · [Peer ID](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/internal/pkg/table/destination.go#L870-L913) |
| [bgp.json L3022](../../website/data/comparisons/bgp.json#L3022) | **OpenBGPD selection.** Its 7.8 manual uses next-hop reachability as an eligibility condition. The decision order includes weight. It does not describe ranking candidates by IGP cost. | [Evidence](https://man.openbsd.org/OpenBSD-7.8/bgpd.8#DESCRIPTION) |

## Claims that need a narrower question

| Record | Recommendation | Evidence |
| --- | --- | --- |
| [bgp.json L1648](../../website/data/comparisons/bgp.json#L1648) | Specify the restarter role and the disabled default for FRR 10.7.1. | [Evidence](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bgp.rst#L1188-L1200) |
| [bgp.json L1637](../../website/data/comparisons/bgp.json#L1637) | Credit rustbgpd with the planned restarting-speaker role alongside the helper role. | [Evidence](https://github.com/lance0/rustbgpd/blob/f1264993a7b76b71b5ef4237f9b3955c984ae27d/docs/reference/rfc-notes.md#L1301-L1308) |
| [bgp.json L2047](../../website/data/comparisons/bgp.json#L2047) | Credit rustbgpd policy expressions for relative MED and LOCAL_PREF changes. | [Evidence](https://github.com/lance0/rustbgpd/blob/f1264993a7b76b71b5ef4237f9b3955c984ae27d/docs/reference/rpol-language.md#L1654-L1656) |
| [bgp.json L1497](../../website/data/comparisons/bgp.json#L1497) | Credit RustyBGP with VPN export filtering by route target. Distinguish membership signaling from filtering. | [Evidence](https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/tests/e2e/README.md#L120) |
| [bgp.json L1855](../../website/data/comparisons/bgp.json#L1855) | Credit ExaBGP with role negotiation and scoped OTC handling. Its lack of a decision process is a separate fact. | [Evidence](https://github.com/Exa-Networks/exabgp/blob/c0ed0b135e07c03cb855da7b3b3516b3b7ef0726/doc/RFC_COMPLIANCE.md#L4639-L4675) |
| [bgp.json L3041](../../website/data/comparisons/bgp.json#L3041) | bio-rd’s Linux writer sets one gateway. Separate BGP multipath selection, ADD-PATH and installation of multiple next hops. | [Evidence](https://github.com/bio-routing/bio-rd/blob/14a8de966e8b3f488a207aa0d02454a447ed5c99/protocols/kernel/kernel_linux.go#L80-L101) |
| [bgp.json L2305](../../website/data/comparisons/bgp.json#L2305) | freeRtr documents a sending TTL. Require evidence of receive-side checking before giving full GTSM credit. | [Evidence](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrBgpParam.java#L2145-L2146) |
| [bgp.json L2350](../../website/data/comparisons/bgp.json#L2350) | OpenBGPD AS override and private ASN removal do different things. Require specific evidence for the latter. | [Evidence](https://man.openbsd.org/OpenBSD-7.8/bgpd.conf.5#as-override) |
| [bgp.json L1940](../../website/data/comparisons/bgp.json#L1940) | Credit the documented OpenBGPD AS position, set and comparison operators. They do not by themselves establish general regular expressions. | [Evidence](https://man.openbsd.org/OpenBSD-7.8/bgpd.conf.5#AS~2) |
| [bgp.json L1831](../../website/data/comparisons/bgp.json#L1831) | Name RFC 9003 for shutdown communication. It supersedes RFC 8203. Distinguish Cease from an attached human-readable message. | [Evidence](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/bgp/yang/ze-bgp-conf.yang#L1394-L1410) |
| [igp.json L155](../../website/data/comparisons/igp.json#L155) | Keep FRR PE/CE support uncertain. The [gap summary](../../website/compare/igp.md#L85) speaks more strongly than the DN-bit evidence permits. | [Evidence](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospfd/ospfd.h#L56) |
| [nos.json L1389](../../website/data/comparisons/nos.json#L1389) | The VyOS FRR template explicitly configures traffic engineering and a router address. It does not establish every TE function. | [Evidence](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/frr/ospfd.frr.j2#L203) |
| [nos.json L1408](../../website/data/comparisons/nos.json#L1408) | Credit upstream OSPF BFD and LDP synchronization scenarios. Keep implementation results separate from any claim of Ze interoperability. | [Evidence](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/cfg/rout-ospf61.tst#L32) |

In the original revision, 23 unresolved entries made an affirmative, negative, partial or descriptive claim. Six say Yes, eight say No, eight say Partial and one gives a description. The rest of the unresolved group comprises 244 Unclear cells, 52 Not checked cells and 57 appendix entries. An unresolved source records where the investigation stopped. It does not demonstrate absence.

## Related prose covered by the corrections

These items sit outside the matrix counts. A table correction needs to reach the text a reader sees beside it.

- [BGP address families](../../website/compare/bgp.md#L66) and [the technical notes](../../docs/comparison.md#L68) leave RustyBGP IPv6 FlowSpec unclear. Its [scenario inventory](https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/tests/e2e/README.md#L113) names both IP versions. Credit the scenario without claiming a run. The same paragraphs stop at a GoBGP policy match. Its [export path](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/pkg/server/server.go#L620-L639) also filters by peer interest when RTC is enabled.
- The [GoBGP source comment](../../website/compare/bgp.md#L112) uses a different revision. Point to the [pinned OPEN builder](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/pkg/server/fsm.go#L1279-L1299). In [Notification GR](../../website/compare/bgp.md#L362), also credit [FRR 10.7.1](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bgp.rst#L1084-L1098) and specify reset conditions.
- The [selection notes](../../website/compare/bgp.md#L350) cite freeRtr AIGP tests. Its [comparator](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/tab/tabRouteAttr.java#L1425) compares the accumulated metric after local preference and before path length. This differs from ordinary recursive next-hop cost.
- For [freeRtr OSPF](../../website/data/comparisons/nos.json#L1399), preserve both [BFD](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/cfg/rout-ospf26.tst#L30) and [LDP sync](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/cfg/rout-ospf61.tst#L32) examples. Upstream records results in [rtr.csv at 4025](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.csv#L4025) and [4060](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.csv#L4060).
- The [NOS inventory](../../website/compare/nos.md#L309) gives 4,426 freeRtr scenario files. The [pinned tree](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/cfg) contains **4,288** direct `cfg/*.tst` entries. The 27 top-level `src/t*.sh` scripts agree. Count file names at the cited commit and keep that count separate from passes.

## Independent review and corrections on 21 December 2026

A second reader checked the corrected pages against the pinned sources.
The comparison data carries the resulting status, evidence, explanation and
review date of each cell. The register rows below this review predate it, so
the data wins where the two differ. The register still holds the address of
every source the data no longer cites.

The main corrections were:

- Ze update signatures use ECDSA P-384 or ML-DSA-87, not Ed25519.
- Ze sends configuration changes only over gNMI, so push telemetry is partial.
- VyOS has kernel crash capture, scheduled tasks and log event handlers.
- ExaBGP decodes and originates three of the seven MVPN route types.
- FRR 10.7.1 has no RFC 5310 authentication and leaks no IS-IS prefixes
  between levels. The development branch has gained both.
- SR Policy and MUP now follow one standard for every BGP implementation:
  route support is stated as such when nothing programs forwarding from it.
- The operating system page gained ten features. They include gateway
  redundancy, VPN over TLS, WAN load balancing and intrusion detection.
- The BGP page gained the advertisement interval, and regained the BGP MIB,
  recursive next hops and message capture.
- Every cell with a source now shows it, with its review date.

Four of the five open questions were closed from the reviewed source. For
freeRtr, the HTTP login authorizes a web request without changing forwarding,
no built-in command gathers a support bundle, and the source tree holds no
OpenAPI description. The VyOS web service serves a closed list of paths, none
of them a looking glass. Whether VyOS tests routing against a different
implementation remains unclear: its smoke tests check one image, and the
external netlab run uses FRR peers.

## How to repeat the review

1. Filter the CSV by `review`, `implementation` or `table`. For follow-up, filter for `open` in the disposition column. The action column records the original recommendation. Read the original qualification and shared row notes alongside the assessment.
2. Start with `current_evidence_urls` and `current_locator`. Use `evidence_url` and `locator` for the original review. A source archive needs the path and symbol or line numbers in the locator. An adjacent source snapshot can supplement a manual. Use the named release as the basis of the finding. The BIRD OSPF entry covers two source archives. A few external references are rolling documents. The original audit recorded 1,291 distinct evidence URLs, counting separate line anchors.
3. Match `page`, `table`, `area`, `feature` and `product` in the JSON. Use `current_feature` and `current_line` for the corrected revision. Compare the original version and claim before reusing evidence. Update the table, appendix and related prose together. In particular, keep the security notes beside [BGP security](../../website/compare/bgp.md#L243) and the router notes beside the [NOS appendix](../../website/compare/nos.md#L174).
4. Record a cell review date after examining the sources and documenting any remaining uncertainty. Preserve the audit date separately. A build or a page-wide review cannot refresh every finding.

The register uses a stable `id` from the first 16 hexadecimal digits of SHA-256 over the five matching fields above. The `claim_hash` covers version, status, qualification, notes and original source URL in that order. Both inputs are compact UTF-8 JSON arrays with literal Unicode. A changed hash calls for a fresh review even if the feature label stayed the same. A renamed feature needs a new match.

## Scope and limits

This was a source and documentation review. The references include project manuals, capability lists, handlers, configuration grammar, comparator code, scenario definitions and published results. An upstream scenario establishes its intended coverage. Only an upstream result establishes that its author recorded a pass. We examined source and documentation without running routers or tests. A local preview renders the findings for editorial review. A supported finding applies within the stated qualification and explanation. Compound appendix entries may contain secondary statements that need their own evidence.

The register preserves original citations and historical dates. Its new source column records the review trail even when a question remains open. The packet-buffer comparison across external VyOS daemons has no single implementation specified. It stays outside scope. No support scores or project rankings follow from these counts.

## Original input inventory

| Source | Lines | Source comments | Relative links | Last committed change |
| --- | ---: | ---: | ---: | --- |
| [website/compare/comparison.md](../../website/compare/comparison.md) | 65 | 0 | 9 | 2026-12-03 |
| [docs/comparison.md](../../docs/comparison.md) | 864 | 138 | 6 | 2026-12-21 |
| [website/compare/bgp.md](../../website/compare/bgp.md) | 429 | 24 | 7 | 2026-12-21 |
| [website/compare/nos.md](../../website/compare/nos.md) | 340 | 6 | 4 | 2026-12-21 |
| [website/compare/igp.md](../../website/compare/igp.md) | 89 | 0 | 1 | New |
| [website/data/comparisons/bgp.json](../../website/data/comparisons/bgp.json) | 2,105 | 0 | 0 | New |
| [website/data/comparisons/igp.json](../../website/data/comparisons/igp.json) | 301 | 0 | 0 | New |
| [website/data/comparisons/nos.json](../../website/data/comparisons/nos.json) | 4,419 | 0 | 11 | New |

The inventory includes uncommitted revisions. There are 168 source comments and 38 relative link occurrences across the eight inputs. The review traced repository paths in source comments and inspected relative link destinations. It did not run the site link checker. The following digests identify the exact data inputs even if the checkout changes.

| Data | Original SHA-256 | Corrected SHA-256 |
| --- | --- | --- |
| bgp | `0a3228a6b5c6e68b0fb3fdd745484e837e1ddbe22294b624cbb8826d425a4cbc` | `d29f205aca3cbd7d0235a31786241242c891106626bc604e70ff7823a26f4e17` |
| igp | `7b90904e3876d46dd70df16a6dc514bede3a94788965ae5e1b7ebc75fbbc8b74` | `b64670ab112778b294e98262f396f13b1a74c6c79973ce84720f0efd4537e146` |
| nos | `1008790d23985ebf2e321195cebe39bbf6283dbab8315a10dbb62a75ae35bfec` | `8030f1a8cb9db85a655440d5630d92bf6121ddd47d4a302e868c9d9c2d9a9626` |

## Comparison data after the web review

| File | SHA-256 |
| --- | --- |
| [bgp.json](../../website/data/comparisons/bgp.json) | `3817fa57b20e7d57a3d40b70c0298325c0278ce7bbc26be73985cb94c5d9cb2d` |
| [igp.json](../../website/data/comparisons/igp.json) | `dda0ccd8b32cd68ff5e02a3c23d37dc579c1d1fdc8ec324168658efbb1a402ab` |
| [nos.json](../../website/data/comparisons/nos.json) | `a96462d6053208f18b122817d0bcc3c88791426ce5dcf1bf6fe2e013437261bc` |
| [comparison-review-2026-12-21.csv](../../plan/audits/comparison-review-2026-12-21.csv) | `7f7fec3e55cecac480361f7103ea94111d3041ff21455fe8f50b8b2b4d608cd9` |
