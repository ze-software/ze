# Ruling: `policy address-group` is the one named address list, referenced from every address match

- **Date:** 2026-12-11
- **Owner:** Thomas Mangin
- **Context:** The design of `plan/post-release/features/spec-service-source-access-lists.md` proposed a named list of addresses, `policy { address-group <name> }`, referenced as `@name` from a service's `allow-from` and `deny-from`, and left open (its Choices C-2 and C-4) where the list lives and whether a firewall term may reference it too. The design judge also found that the rule for one address member (a bare host is its /32 or /128, host bits are refused with the fix) was stated twice, once by the firewall's address parser and once by the service check.

## Decision

Asked whether named lists live under `policy` as `address-group`, his words, as voice-transcribed and relayed by the main session:

> "Yes, using a policy statement is a good idea, but it means that we should effectively use it in BGP as well the specification make sure that we are going to reference it from all protocols and other section of the code"

The main session stated its reading back to him and he confirmed it: `policy { address-group <name> }` is Ze's single named address list, and every config place where an operator writes addresses or prefixes to match accepts `@name`, firewall terms included.

*Amendment (2026-12-18, Choice C-1/C-2 of `spec-tproxy-intercept-3-composite-and-external-sets`, verified end to end under `spec-tproxy-intercept-0-umbrella` in `TestTProxyInterceptUmbrellaEndToEndNetNS` and `test/firewall/tproxy-intercept-e2e.ci`):* `policy { address-pair-group <name> }` is added beside `address-group` for correlated `(source, destination)` address-prefix pairs (referenced via `when { source-destination-address @<name>; }` through `policy-address-pair-group` so unary `address-group` consumers never encounter 2-tuples, refusing CIDR host bits and nested/duplicate pairs at verify time), and firewall-augmented `external` is added as the 6th mutually exclusive source on `address-group` and `address-pair-group` under the same single-table scoping, `invert yes` refusal, and reload-preservation rules as `dynamic`.

## Second ruling, the same day: a BGP prefix-list entry may name a group

Relayed by the main session as his ruling; no words of his were transcribed for it. A BGP prefix-list entry may name an address group (the main session's example was an entry naming `@customers` with `le 24`). Each prefix of the group becomes a route-matching entry that carries that entry's `ge` and `le` bounds. Prefix-lists stay the route-filter concept.

## Third ruling, the same day: a deny, drop or reject rule naming an empty group

Asked what a rule that refuses, drops or rejects traffic does when it names an empty address group, with the options to refuse the commit, or to accept the rule as matching nothing, he chose "Refuse the commit": such a rule is refused at commit, and the refusal carries the fix.

## Fourth ruling, the same day: an explicit keyword for nobody

His words, as voice-transcribed and relayed by the main session:

> "we shoud have an special keyword for the list meaning "nobody" explicitely"

The main session stated this reading back to him and he confirmed it: one keyword, `none`, may stand alone in any address list (`allow-from [ none ]` admits nobody; `policy address-group quarantine { address [ none ]; }` is a group deliberately holding nobody). An empty list or an empty group never means anything on its own: Ze refuses it at commit and says to write `none` if nobody is intended. A rule that blocks traffic and names a group holding `none` is refused too (the third ruling), because it would block nobody. An absent list still means no restriction.

## Fifth ruling, the same day: `firewall domain-group` is replaced

Asked whether to remove `firewall domain-group`, he chose "Yes, replace it": a list fed by DNS names becomes a member source of `policy address-group` (`policy { address-group cdn { domain-names [ example.net ]; } }`), and `firewall domain-group`, its commands and its plugin are removed, with every config, test and doc that uses it converted in the same work.

## What the main session read from them

These points are readings, not his words.

1. One definition, many references: an address group is defined once under `policy` and every address match names it as `@name`. No feature adds a named address list of its own kind beside it.
2. A match leaf gains groups by using one shared YANG type, never by code of its own; the group names reach the config engine through one `ze:reference` source.
3. The rule for one member (a prefix, or a bare host that stands for its /32 or /128, host bits refused with the fix) is declared once and taken by every parser of an address member, the firewall's included.
4. A prefix-list keeps route-match semantics. A group named by an entry contributes its prefixes; the entry contributes the length bounds.
5. The work is split: a foundation spec (`plan/post-release/features/spec-policy-address-group.md`) owns the group, the `@name` syntax, the shared type, the reference source, delivery and the member rule; the service lists and every other consumer depend on it.

## Where it is recorded

- `docs/architecture/config/yang-config-design.md`, `## Design decisions`, the row of 2026-12-11 that begins "`policy { address-group <name> }` is Ze's one named list": that page documents the shared value types every match leaf uses (section 9, "Value Typing") and how a leaf names something defined elsewhere.
- `docs/architecture/core-design.md`, `## Design decisions`, the row of 2026-12-11 that begins "A BGP prefix-list entry may name an address group": that page documents the policy filter chain the prefix-list filter runs in.
- `docs/architecture/config/yang-config-design.md`, `## Design decisions`, the rows of 2026-12-11 that begin "Refuse the commit: a deny, drop or reject rule" (third ruling) and "One keyword, `none`, may stand alone in any address list" (fourth ruling).
- `docs/architecture/firewall/firewall-domain-group.md`, `## Design decisions`, the row of 2026-12-11 that begins "Replace `firewall domain-group` with an address group" (fifth ruling): that page documents the DNS-fed list it replaces.
- `docs/architecture/config/yang-config-design.md`, `## Design decisions`, the row of 2026-12-11 that begins "A deny, drop or reject rule whose own address list is the literal `[ none ]`" (sixth ruling).

## Sixth ruling: a blocking rule written with the literal `[ none ]`

Asked whether Ze should refuse a blocking rule whose list is the literal `[ none ]` (for example `from source-address [ none ]; then drop;`), Thomas chose "Accept it" over the recommended "Refuse it": writing `none` is explicit, so the rule is accepted and blocks nobody, for example as a placeholder. Not yet settled: whether the same reasoning applies to a blocking rule naming a group that explicitly holds `none`, which the fourth ruling's confirmed reading refuses.

## Seventh ruling: a blocking rule naming a group that holds `none`

Shown `from source-address @quarantine; then drop;` with `quarantine` holding `[ none ]`, Thomas wrote (voice-transcribed): "it must be accepted". The rule is accepted and blocks nobody, as the literal `[ none ]` is. Only a group holding nothing at all is refused in a blocking rule (third ruling). This reverses the clause of the fourth ruling's confirmed reading that refused it; that row on `docs/architecture/config/yang-config-design.md` was corrected, and a new row of 2026-12-11 beginning "A deny, drop or reject rule that names an address group holding `none`" records this ruling.

## Eighth ruling: every named definition lives under `policy`

Thomas wrote (voice-transcribed): "we should also move the definition within the firewall block in the policy block and probably restructure the code to have all definition in policy". The main session read it as: the named sets a firewall table declares (`firewall table <t> set <name> { type ...; element ...; }`) leave the firewall and become groups under `policy`, referenced by `@name` from any table, service or protocol, with one registry in the policy component that every consumer resolves names through. Asked which set types move, he chose "All types move" over "Only address sets move": address, port, interface, mark and MAC sets all become policy groups, and the firewall chooses the kernel set flags (interval, timeout, dynamic, constant) itself. Recorded as the row of 2026-12-12 on `docs/architecture/config/yang-config-design.md` that begins "Every named definition a config references by `@name` lives under `policy`".

## Ninth ruling: member sources are named `cidr` and `dns`

Shown that the group's member sources were named `address [ ... ]` and `domain-names [ ... ]`, which he found inconsistent, Thomas wrote (voice-transcribed): "can you use cidr for address and dns for hostname". An address group's literal prefixes and host addresses are written `cidr [ ... ]`, and the host names Ze resolves are written `dns [ ... ]`: `policy { address-group noc { cidr [ 198.51.100.0/24 192.0.2.7 ]; } address-group partners { dns [ api.partner.example ]; } }`. The fourth and fifth rulings stand; only the leaf names in their examples change. Recorded as the row of 2026-12-12 on `docs/architecture/config/yang-config-design.md` that begins "An address group names each source of its members by the form of its entries".

## Tenth ruling, 2026-12-12, an empty group alongside other members

Thomas wrote:

> we allow an empty @name with other things .. having it pre-configured allow to only have to edit it when required

An operator can define `policy { address-group standby { } }` and write `deny-from [ @standby 10.0.0.0/8 ]`. The rule blocks 10.0.0.0/8. Adding `cidr [ 192.0.2.7 ]` to `standby` makes the same rule block that host too. The operator edits only the group.

This qualifies the third and fourth rulings. A defined empty group can contribute zero members to a mixed list. The earlier refusal still applies when the empty group stands alone. A missing definition remains an error. The sixth and seventh rulings still apply to explicit `none`.

## Eleventh ruling, 2026-12-12, static group membership

The question put to Thomas was

> Should static policy groups contain addresses only, as recommended, or retain firewall-only expiry metadata?

Thomas replied

> go

This records the recommended option for decision 1. Static policy groups
carry values without per-entry expiry. A timed firewall entry cannot be
converted automatically to a permanent entry. Packet-learned membership
has a separate lifetime decision.

## Decisions 2 through 10a, 2026-12-12

Numbers follow the design presentation, where decision 1 is the eleventh
ruling above. Each reply below answers the option or question in its row.

| Decision | Thomas's reply | Question or selected option |
|---|---|---|
| 2 | “yed happy” | Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`. |
| 3 | “refuse” | A nonempty group with no address of the table’s family is refused even beside usable literals or groups. In an IPv4 table, reject `source-address [ @v6only 10.0.0.0/8 ]`. Mixed-family groups with usable members remain valid. The empty placeholder and explicit `none` rulings stand. |
| 4 | “B” | The longest matching prefix wins across service `allow-from` and `deny-from`. A host allow overrides a broader deny and a host deny overrides a broader allow. |
| 4a | “a” | Equal-length matches on both service lists deny access. This applies to literals and expanded groups alike. |
| 5 | “A” | A management access change that would lock out the committing session requires a confirmed commit with automatic rollback. |
| 6 | “A” | Protect the entire `policy` root against data-plane pruning at startup. Refuse startup if that pruning would change policy. Keep separate handling for invalid group definitions. |
| 7 | “yes” | Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies. Keep the negotiated peer limit separate. Prove equivalent enforcement before adopting a backend. |
| 8 | “yes in the [] it is or” | An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`. A placeholder has none. Members of a bracketed match list are alternatives (OR). Different match conditions in one block must all hold (AND). |
| 9 | “allow both no warning” | An address group `url` accepts HTTP and HTTPS without a scheme warning. HTTPS verifies the certificate and hostname. |
| 10 | “having a generic invert seems good” | Use the group-level `invert yes` modifier for the complement of membership. The default is ordinary membership. |
| 10a | “sure” | `invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`. Refuse inversion on an empty placeholder or explicit `none`. Empty or unavailable source data must never yield a universal match. |

On the IPsec example Thomas wrote

> use muktiplme kernel nftable subtable so it is two tests - this may be the wrong name but it is possible to jump on test and have two blocks

The follow-up asked whether to investigate chained lookups and XFRM marks
before imposing a limit. The answer approved the investigation. Eight sites
and nine branches are the comparison case. No local limit was selected.

On match conditions Thomas wrote

> it should be an AND between the terms in the same block like junos

He then asked

> we should not have multiple cidr/dns/url it makes no sense - do you agree ?

Decision 8 records the clarification. In a match block, either member of
`source-address [ @offices @partners ]` suffices, and the packet must also
satisfy `destination-port @web` when present.

Thomas reconfirmed the scope of inversion explicitly

> Should invert yes apply to all five: yes

These answers leave DNSSEC trust policy and the scope and lifetime of
packet-learned membership open.

## Shared learned membership, 2026-12-13

Asked whether an address learned by one firewall table becomes visible
to every table referencing the dynamic group, Thomas chose A.

11. A dynamic address group has one membership shared by all referring
    firewall tables. A table may read the group without an insertion rule.
    The separate lifetime question remains open.

See [firewall ownership](../../docs/architecture/firewall/table-ownership-and-shutdown-flush.md#shared-learned-membership)
and the [dynamic group spec](../post-release/features/spec-firewall-dynamic-address-group.md#shared-learned-membership).

## Sliding expiry, 2026-12-13

For a 60-second timeout and insertions at seconds 0 and 50, Thomas chose
B. The address expires at second 110.

12. Each successful `add-to-group` for the same address restarts its
    timeout across all referring tables. A read-only match does not
    refresh it. This decision covers live traffic. It leaves the effect
    of rebuilding the firewall open.

See [firewall ownership](../../docs/architecture/firewall/table-ownership-and-shutdown-flush.md#sliding-expiry)
and [the dynamic group spec](../post-release/features/spec-firewall-dynamic-address-group.md#sliding-expiry).

## Dynamic group Linux nf_tables limits and reload preservation, 2026-12-14

Presented with three Linux `nf_tables` constraints and the open rebuild question
from decision 12, Thomas selected the recommended option for each:

13. **Refuse `invert yes` on `dynamic` groups at commit.** Linux `nf_tables`
    negated set lookup (`NFT_LOOKUP_F_INV`) matches every packet on an empty
    set and provides no packet-path expression to test `set->nelems > 0`
    atomically against live expiries, which conflicts with decision 10a's rule
    that empty source data must never match everyone. Keep `invert yes` on
    `cidr`, `dns`, `url` and `country`, and refuse `invert yes` on `dynamic`
    groups at commit with the Linux limit and fix.
14. **Restrict each `dynamic` group to one firewall table.** Linux `nf_tables`
    sets belong strictly to one kernel table (`struct nft_table`). Rather than
    collapsing multiple logical tables into one kernel `inet` table, each
    `dynamic` address group may be referenced by at most one firewall table;
    operators put chains that share a learned set in one `inet` table. This
    narrows decision 11 under the Linux `nf_tables` constraint while keeping
    decision 12's sliding expiry across every chain in that table.
15. **Preserve learned entries across unrelated firewall reloads.** Unrelated
    firewall reloads update chains and rules in place without deleting the
    table or its dynamic sets, preserving learned entries and remaining
    timeouts. Because Linux makes `set->size` immutable after creation,
    changing a dynamic group's own `size` or `family` recreates and flushes
    that set.

See [YANG config design](../../docs/architecture/config/yang-config-design.md#design-decisions)
and [firewall ownership](../../docs/architecture/firewall/table-ownership-and-shutdown-flush.md#design-decisions).

## Removal of `address-pair-group`, 2026-12-20

Reviewing the TPROXY firewall feature, Thomas questioned adding a separate `policy address-pair-group` with `pair` entries and `when { source-destination-address @<name>; }` instead of matching on `source-address` and `destination-address` with ordinary `policy address-group` definitions. Confirming that separate terms replace paired lists cleanly ("yes this two term looks right to me") and approving the exact post-removal config ("LGTM"), he removed:

- `policy address-pair-group` (its `pair` list, `address-pair-member` typedef, and `policy-address-pair-group` reference source),
- firewall `when { source-destination-address ... }`, `external` augmented on `address-pair-group`, `SetFieldSrcDstAddr`, `SetTypeIPv4Pair`, `SetTypeIPv6Pair`, `SetElementPair`, `Set.PairElements`, and `MatchInSet.Invert`,
- Linux `nf_tables` PIPAPO concatenated pair lowering/readback/show, VPP pair checks, and the `firewall-concat-interval` kernelcap check and doctor codes (`doctor-firewall-concat-interval-unavailable`, `doctor-firewall-concat-interval-unknown`).

Unary `external` on `policy address-group` (`pg4_`/`pg6_`, single-table scoping, `invert yes` refusal, in-place reload/rollback preservation, live readback in `show firewall group` and `show firewall ruleset`, zero drift) stays unchanged. Firewall rules that need to match specific `(source, destination)` combinations use unary `policy address-group` definitions matched with `source-address` and `destination-address` (writing one `when` term per distinct source/destination combination when needed).

See [YANG config design](../../docs/architecture/config/yang-config-design.md#design-decisions).
