# Ruling: `policy address-group` is the one named address list, referenced from every address match

- **Date:** 2026-12-11
- **Owner:** Thomas Mangin
- **Context:** The design of `plan/post-release/features/spec-service-source-access-lists.md` proposed a named list of addresses, `policy { address-group <name> }`, referenced as `@name` from a service's `allow-from` and `deny-from`, and left open (its Choices C-2 and C-4) where the list lives and whether a firewall term may reference it too. The design judge also found that the rule for one address member (a bare host is its /32 or /128, host bits are refused with the fix) was stated twice, once by the firewall's address parser and once by the service check.

## Decision

Asked whether named lists live under `policy` as `address-group`, his words, as voice-transcribed and relayed by the main session:

> "Yes, using a policy statement is a good idea, but it means that we should effectively use it in BGP as well the specification make sure that we are going to reference it from all protocols and other section of the code"

The main session stated its reading back to him and he confirmed it: `policy { address-group <name> }` is Ze's single named address list, and every config place where an operator writes addresses or prefixes to match accepts `@name`, firewall terms included.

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
