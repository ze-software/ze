---
spec: address-group-consumers-2-bgp-policy
topic: BGP
feature: policy-address-group
---

## Before

Address lists across BGP, route policy, MRT, CoPP, and the looking glass each parsed raw prefixes independently, could not reference `policy address-group` definitions, and differed on malformed inputs: BGP dynamic peer group `range`, `blackhole prefixes`, `policy statement` `when prefix` and `when next-hop`, `policy prefix-list`, CoPP `trusted-source`, and looking-glass `next-hop-range` silently masked host bits on non-canonical prefixes; the bus participant reader duplicated dynamic range parsing and skipped unparseable entries; and MRT `peer-filter` matched only exact peer addresses while silently dropping invalid entries instead of refusing them.

## After

All eight BGP, route-policy, MRT, CoPP, and looking-glass address-matching positions now use the shared `policy:address-member` YANG type and static CIDR `policy address-group` resolution, with tab completion scoped to `policy address-group`, strict refusal of prefixes with host bits set (with exact canonical repair commands preserving key children), bare-host normalization to `/32` and `/128`, standby empty placeholder support beside populated members, and fail-closed handling of explicit `none` and `invert yes` empty complements:

- **Route policy (`policy statement` and `policy prefix-list`):** `when prefix <key> { ge; le; }`, `when next-hop`, and `prefix-list * entry * prefix` expand `@<group>` references across IPv4 and IPv6 (including complement prefixes produced by `invert yes`) and validate every expanded prefix against that entry's own `ge` and `le` bounds—even on unattached statements and prefix-lists. Reversed bounds (`ge > le`) are refused even when `none` or an empty complement yields zero prefixes. Editing only `policy address-group` reconciles existing BGP exports on commit while retaining prior import decisions until each route's next UPDATE, and rolls back cleanly without bouncing unrelated sessions.
- **Dynamic BGP peer ranges (`bgp group * connection remote range`):** BGP peer resolution, bus participants, GTSM, and CoPP neighbor derivation all share `config.BGPRemoteRanges` (removing the duplicate lenient `dynamicGroupRanges` reader), expanding `@<group>` across both families and updating dynamic eligibility on policy-only reloads.
- **BGP blackhole authorization (`bgp [group [peer]] blackhole prefixes`):** All six readers (`bgp-rib`, `bgp-rpki`, `bgp-filter-community`, `internal/component/bgp/plugins/cmd/announce`, and both RPKI and community-filter doctor checks) resolve `@<group>` at each inheritance level before merging, re-resolve on policy-only reloads (triggering `bgp-rib` route reselection), leave no default agreement when the last grant resolves to `none` or an empty complement, and report parse errors rather than discarding them.
- **MRT (`mrt peer-filter`):** Accepts canonical CIDR prefixes, bare hosts, `@<group>`, and `none`; matches BGP messages in both directions by IP prefix containment while preserving state-change records and independent RIB dumps; fails closed (recording zero peer messages) on `none` or empty complements; refuses invalid literals via an offline `InProcessConfigVerifier`; and restores the prior filter on transaction rollback.
- **Control-plane protection (`control-plane-protection bgp trusted-source`):** Reads `policy` via `ConfigReads`, resolves `@<group>` beside literals with deduplication, and derives dynamic neighbor sets from resolved BGP ranges.
- **Looking Glass (`environment looking-glass next-hop-range <key>`):** Accepts `@<group>` as a list key applying `name` to each expanded IPv4 and IPv6 range, enforces the 256-entry limit on both written keys and expanded ranges, refuses duplicate canonical ranges across distinct keys naming both entries, and re-extracts labels on policy-only reloads.
- **Scoped startup isolation:** `bgp/peer[*]`, `bgp/group[*]`, nested `bgp/group[*]/peer[*]`, `mrt`, `control-plane-protection`, and `environment/looking-glass/next-hop-range` isolate bad group references at daemon start under `doctor-service-not-started` while keeping healthy siblings and services running and allowing live SIGHUP recovery; global `bgp/blackhole/prefixes`, `policy/statement`, and `policy/prefix-list` halt boot while preserving VPP startup pruning of kernel-only BGP TTL leaves.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
