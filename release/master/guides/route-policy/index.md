# Route Policy at the Loc-RIB

Ze holds one Loc-RIB for every route source. An import chain judges each route
as it enters that Loc-RIB. This page shows where you attach a chain, how the
chain decides, and what happens to a route it rejects. BGP sessions keep their
own import and export chains: [BGP Policy](../bgp-policy/index.md) covers them.

## The shared `policy` root

Every filter instance is defined once, under the top-level `policy {}` root.
Each filter type is a list there, and an entry of that list is a named
instance. A chain names instances. One name belongs to one filter type only.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- container policy -->
<!-- source: internal/component/policy/rib_compile.go -- registryFromPolicy -->

The same root holds [address groups](../configuration-model/index.md#address-groups).
An address group supplies data to an address match. Its name cannot
serve as a filter in a chain.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list address-group -->
<!-- source: internal/component/policy/registry.go -- collect, ValidateName -->

Two filter types can run at a Loc-RIB, IGP export, or redistribution attachment today:

| Filter type | What it does to a route |
|-------------|-------------------------|
| `statement` | Ordered `rule <name>` entries with optional `when` conditions, optional `set` edits (`distance`, `tag`, `metric`, `metric-type` depending on attachment), mandatory `action` (`accept`, `deny`, `next`, `continue`), and optional `default` (`continue` by default, or `accept`/`deny`). `accept` and `deny` end the chain immediately; `next` steps to the next rule (or `default` after the last rule); `continue` exits the statement past `default` to the next filter in the chain |
| `family-filter` | `action remove` rejects a route of the instance's family and passes every other route on. `action tear-down` closes a BGP session, so it is refused at a Loc-RIB attachment |
<!-- source: internal/component/policy/statement.go -- compileStatementRouteEvaluator, evaluateStatementRoute -->
<!-- source: internal/component/policy/statement_fields.go -- MustRegisterStatementOperationField, statementInstanceFields -->
<!-- source: internal/component/policy/match_route.go -- CompileRouteWhen -->
<!-- source: internal/component/policy/match.go -- CompileWhen -->
<!-- source: internal/component/bgp/plugins/filter_family/rib_evaluator.go -- compileRouteEvaluator -->

`statement` belongs to the policy component and is in every build,
so a build without the `ze_bgp` tag still supports full Loc-RIB, IGP export,
and redistribution statements (including inline `when { prefix <cidr> { ge; le; } }`,
`family`, `protocol`, `next-hop`, `interface`, `metric`, `tag`, `level`,
`route-type`, and `set` for `distance`, `tag`, `metric`, and `metric-type`).
Pure-data match lists (`prefix-list`, `as-path-list`, `community-match`) carry
no `action` and are referenced inside a statement's `when` block rather than
placed directly in `filters [ ... ]`. Their evaluators and conditions link into
the daemon and run inside the policy plugin, so a Loc-RIB chain needs no BGP
plugin process and no `bgp { }` block: a config with only `policy` and an
IS-IS, OSPF, static or connected import chain starts without BGP. The BGP
filter plugins themselves load only when the config holds a `bgp { }` block.
<!-- source: feature-gates.txt -- ze_bgp -->
<!-- source: internal/component/policy/statement.go -- StatementFilterType, registerStatementType -->
<!-- source: internal/component/policy/match_prefix.go -- ParsePrefixBounds, CompilePrefixEntries -->
<!-- source: internal/component/policy/register_match.go -- init -->
<!-- source: internal/component/policy/rib_compile.go -- compileRIBChain -->

### Composable `statement` rules and `when` conditions

A `statement` holds ordered `rule <name>` entries evaluated top to bottom, and
an optional `default` (`continue` when omitted, or `accept` / `deny`). Within
one rule:

- `when` names one or more conditions. Every named condition must hold; within
  one condition, multiple values or entries are alternatives. An omitted `when`
  block matches every route.
- `set` applies route edits (`distance` 0..255 on Loc-RIB import, `tag` uint32,
  `metric` 0..16777215 on IGP export and redistribution, `metric-type`
  `type-1`/`type-2` on OSPF export). Later rules in the same statement (after
  `action next`) and later statements in the chain (after `action continue`)
  see any `tag` or `metric` already written.
- `action` is mandatory on every rule and chooses what happens when the rule
  matches:
  - `accept`: applies edits and accepts the route immediately across the whole
    chain, bypassing remaining statements and `final`.
  - `deny`: drops the route immediately across the whole chain.
  - `next`: applies edits and advances to the next rule in the same statement.
    On the last rule, `next` walks into the statement's `default`.
  - `continue`: applies edits, exits the statement past `default`, and moves to
    the next filter in `filters [ ... ]`.

An unmatched rule advances to the next rule, or to the statement's `default`
after the last rule. If a statement has `default deny` and its final rule (in
configured order) uses `action next`, routes matching that rule apply their
edits and are then dropped by `default deny`. Both `ze doctor` and
`ze config validate` warn under `doctor-policy-next-into-default-deny` with the
exact command to switch that rule to `action continue` (or `action accept`).
<!-- source: internal/component/policy/statement.go -- StatementAction, StatementDefault, evaluateStatementRoute -->
<!-- source: internal/component/policy/doctor.go -- checkPolicyNextIntoDefaultDeny, policyNextIntoDefaultDenyFindings -->
<!-- source: internal/component/policy/register_doctor_codes.go -- CodeDoctorPolicyNextIntoDefaultDeny -->

Each condition is registered by the package that owns what it reads, and
`statement` itself names none: the policy component registers
inline `prefix` and the conditions over the fields every route carries,
`filter_prefix` registers `prefix-list`, `filter_community_match` registers
`community-match`, `filter_path_asn` registers
`reject-asn`, the AS-path filters register `as-path` and `as-path-length`, and
BGP registers inline `community`, `large-community`, and `extended-community`.
A build without the `ze_bgp` tag therefore keeps inline `prefix` and every
non-BGP condition, while BGP-only conditions and sets compile out cleanly. A
condition is a pure function of the route and the instance's config: it runs
inside the chain with zero per-route allocation, never in a plugin process.
<!-- source: internal/component/policy/match.go -- MustRegisterMatchCondition, Conditions.MustAdd, CompileWhen -->
<!-- source: internal/component/policy/register_match.go -- init -->
<!-- source: internal/component/bgp/plugins/filter_prefix/register.go -- MustRegisterMatchCondition -->
<!-- source: internal/component/bgp/plugins/filter_aspath/register.go -- MustRegisterMatchCondition -->
<!-- source: internal/component/bgp/plugins/filter_aspath_length/register.go -- MustRegisterMatchCondition -->
<!-- source: internal/component/bgp/plugins/filter_community_match/register.go -- MustRegisterMatchCondition -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/register.go -- MustRegisterMatchCondition -->

| Condition | Met when |
|-----------|----------|
| `prefix <member> { ge; le; }` | Inline prefix match (available in every build without a `prefix-list` wrapper). `<member>` is a canonical CIDR prefix, a bare host address (normalized to `/32` or `/128`), or `@<address-group>`. Matches when the route's prefix lies inside a resolved prefix and its length falls in `[ge, le]`. When neither `ge` nor `le` is set, each prefix matches its exact length only. `ge` alone matches `ge..32` (IPv4) or `ge..128` (IPv6). `le` alone matches `len..le` |
| `prefix-list <name>` | The route's prefix matches any named entry in the pure-data `prefix-list` instance (exact-match default when neither `ge` nor `le` is set). The editor completes the configured prefix-lists, and a commit naming any other is refused |
| `reject-asn <name>` | The named `reject-asn` instance rejects the route on neither arm: no listed ASN at a listed position of its AS path, and no pattern matching the whole path. The sender is known on import only. A BGP chain only. The editor completes the configured lists, and a commit naming any other is refused |
| `community-match <name>` | The route carries any standard, large, or extended community listed in the pure-data `community-match` instance. Only a BGP chain judges it. The editor completes the configured lists, and a commit naming any other is refused |
| `as-path <name>` | The UPDATE's AS path, read as its space-separated decimal ASNs, matches any regex entry in the pure-data `as-path-list` instance. Only a BGP chain judges it. The editor completes the configured lists, and a commit naming any other is refused |
| `as-path-length <name>` | The UPDATE's AS path hop count, every ASN of the path, lies within the named `as-path-length` instance's `min` and `max`. Only a BGP chain judges it. The editor completes the configured instances, and a commit naming any other is refused |
| `family [ ... ]` | The route's address family is listed, such as `ipv4/unicast` |
| `protocol [ ... ]` | The route's source is listed: a registered source such as `static`, or `ebgp` or `ibgp` for a BGP path |
| `next-hop [ ... ]` | The next hop lies in a listed canonical prefix, bare host (normalized to `/32` or `/128`), or `@<address-group>`. A connected route has no next hop |
| `interface [ ... ]` | The outgoing interface is listed |
| `metric { minimum; maximum; }` | The metric lies in the range. Either bound may be left out |
| `tag [ ... ]` | The route carries one of the tags |
| `level [ ... ]` | The IS-IS level is listed, 1 or 2 |
| `route-type [ ... ]` | The OSPF path type is listed: `intra-area`, `inter-area`, `external-1`, `external-2`, `nssa-1`, `nssa-2` |
<!-- source: internal/component/policy/match_prefix.go -- compileRoutePrefixCondition, ParsePrefixBounds, CompilePrefixEntries -->
<!-- source: internal/component/policy/match_route.go -- compileRouteFamily, compileRouteProtocol, CompileNextHopPrefixes, compileRouteNextHop, compileRouteMetric, compileRouteTag -->
<!-- source: internal/component/bgp/plugins/filter_prefix/condition.go -- compileRouteCondition -->
<!-- source: internal/component/bgp/plugins/filter_community_match/condition.go -- compileBGPCondition -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/condition.go -- compileBGPCondition -->
<!-- source: internal/component/bgp/plugins/filter_aspath/condition.go -- compileBGPCondition -->
<!-- source: internal/component/bgp/plugins/filter_aspath_length/condition.go -- compileBGPCondition -->
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list statement -->

#### Address groups in `when prefix` and `when next-hop`

Both `when prefix` keys and `when next-hop` entries accept static CIDR address
groups (`@<name>`) defined under `policy address-group`. Under the same
`policy` root, an address group can instead declare a live `url`, `dns`, or
`country` member source (with system-wide refresh and retry defaults under
`system address-group`). Route-policy leaves (`when prefix`, `when next-hop`,
and `policy prefix-list`) read commit-only groups and refuse `url`-, `dns`-, or
`country`-sourced groups at commit and in `ze config validate`, naming the
group, leaf, reason, and fix. Firewall terms follow sourced groups live without
a commit (see
[Sourced Address Groups](../firewall/index.md#sourced-address-groups-url-dns-and-country)).
<!-- source: internal/plugins/addressgroup/yang/ze-address-group-conf.yang -- country, url, dns, system address-group -->
<!-- source: internal/component/policy/address_group.go -- addressGroupReference -->

```ze
policy {
    address-group customers {
        cidr [ 203.0.113.0/24 2001:d00::/24 ];
    }
    address-group transit {
        cidr [ 192.0.2.0/28 ];
    }
    statement FILTER-CUSTOMERS {
        rule allow-customers {
            when {
                prefix @customers {
                    le 26;
                }
                next-hop [ @transit ];
            }
            action accept;
        }
        default deny;
    }
}
```
<!-- source: internal/component/policy/match_prefix.go -- CompilePrefixEntries, compilePrefixEntriesAt, ExpandPrefixBounds, validateRawPrefixBounds -->
<!-- source: internal/component/policy/match_route.go -- CompileNextHopPrefixes, compileRouteNextHop -->
<!-- source: internal/component/bgp/policychain/match_prefix.go -- compileBGPPrefixCondition, compileBGPNextHopCondition -->

When a `when prefix` key names `@<group>`, Ze expands every resolved member in
both address families (including every complement prefix produced by
`invert yes`) and checks each prefix against that key's own `ge` and `le`
bounds. Adjacent keys keep their own bounds. If any member or complement prefix
fails the key's bounds (for example `le 26` against a `/48`, or `le 24` against
an inverted `/32` whose complement contains longer prefixes), Ze refuses the
whole candidate even when no chain attaches the statement. Reversed bounds
(`ge > le`) are refused even when the key yields zero prefixes.

Literal prefixes with host bits set (such as `198.51.100.7/24` or
`2001:db8::7/64`) are refused in both `when prefix` and `when next-hop`. For
`when prefix` keys, the error suggests `rename` to the canonical network prefix
so child `ge` and `le` leaves stay intact. Bare host addresses normalize to
`/32` or `/128`.

An explicit `none` in `when next-hop`, a group holding `cidr [ none ]`, or an
inverted group covering its whole represented family
(`Resolution.EmptyComplements`) contributes zero prefixes and keeps the
positive condition present as false so the rule never widens. Literal `none` is
refused as a `when prefix` list key, while `@<group>` holding `none` or an
empty complement is permitted. An empty placeholder group can sit beside a
populated key or literal member, while a list holding only empty groups is
refused. Live-source groups (`dns`, `url`, `country`, `dynamic`) are refused at commit.
<!-- source: internal/component/policy/match_prefix.go -- compilePrefixEntriesAt, ExpandPrefixBounds, ParsePrefixBounds, validateRawPrefixBounds -->
<!-- source: internal/component/policy/match_route.go -- CompileNextHopPrefixes -->
<!-- source: internal/core/policygroup/resolve.go -- ResolveStatic, Resolution -->

The role plugin inserts `bgp-role:upstream-asn` where the declared role needs
the upstream check. You do not need a `reject-asn` match for this check.
The check compares provider ASNs from the config and any `role transit-asns`
set. Unlike the required OTC members, this member can be disabled.
See [BGP Role](../bgp-role/index.md#the-upstream-check-a-role-inserts).
<!-- source: internal/component/bgp/plugins/role/upstream.go -- upstreamInsertions, deriveUpstreamSet, evaluateUpstream -->

This hides every route tagged 4242, raises the administrative distance of routes
tagged 100 to 90, and keeps the others:

```ze
policy {
    statement RIB-IMPORT {
        rule drop-4242 {
            when { tag [ 4242 ]; }
            action deny;
        }
        rule prefer-100 {
            when { tag [ 100 ]; }
            set { distance 90; }
            action accept;
        }
        default continue;
    }
}
rib {
    filter {
        import {
            filters [ RIB-IMPORT ];
            final accept;
        }
    }
}
```

### The fields each attachment carries

Ze checks each instance against the fields it reads and sets. A route carries
only what its source knows, so a filter reading a field the source never sets
is refused rather than matching nothing.

| Attachment | Routes carry | A filter may set |
|------------|--------------|------------------|
| `connected filter import` | prefix, family, protocol, interface | distance, tag |
| `static filter import` | prefix, family, protocol, next-hop, interface, metric, tag | distance, tag |
| `ospf filter import` | prefix, family, protocol, next-hop, interface, metric, tag, route-type | distance, tag |
| `isis filter import` | prefix, family, protocol, next-hop, interface, metric, level | distance, tag |
| `rib filter import` | prefix, family, protocol, next-hop, interface, metric, tag, level, route-type | distance, tag |
| `isis filter export` | prefix, family, protocol, next-hop, metric, tag | metric |
| `ospf filter export` | prefix, family, protocol, next-hop, metric, tag | tag, metric, metric-type |
| `redistribute destination D import S` | prefix, family, protocol, next-hop, metric, tag | tag, metric |
| `bgp filter import`, `bgp filter export` (bgp, group and peer) | prefix, withdrawn, family, protocol, next-hop, origin-as, community, large-community, extended-community, as-path, local-preference, origin, aigp, med, atomic-aggregate, aggregator, originator-id, cluster-list | as-path, local-preference, community, large-community, extended-community, med, origin, next-hop, aigp |

BGP names a route's metric `med` and carries no `metric` field, so each fact
has one name. A `statement` rule with a `metric` condition is refused on a BGP
chain, and the refusal names `med` as the BGP field; the same statement still
loads at every other attachment that carries `metric`.
<!-- source: internal/plugins/connected/register.go -- MustRegisterRouteAttachment -->
<!-- source: internal/plugins/static/register.go -- MustRegisterRouteAttachment -->
<!-- source: internal/plugins/ospf/register.go -- MustRegisterRouteAttachment -->
<!-- source: internal/plugins/isis/register.go -- MustRegisterRouteAttachment -->
<!-- source: internal/component/sysrib/register.go -- MustRegisterRouteAttachment -->
<!-- source: internal/plugins/redistribute/register.go -- MustRegisterRouteAttachment -->
<!-- source: internal/component/bgp/config/register.go -- MustRegisterDerivedAttachment, MustRegisterFieldSynonym -->

IS-IS routes carry no tag, because Ze does not implement the IS-IS
administrative tag (RFC 5130). A static route carries a tag only when its `tag`
leaf is set, and `tag 0` is a real tag. An OSPF external route carries the tag
of its LSA. A redistributed route always carries a tag, 0 when its source set
none, so `tag [ 0 ]` on a redistribute import selects the untagged routes.

## Where you attach a chain

Five config roots carry `filter { import { ... } }`:

| Root | Chain | Routes it judges |
|------|-------|------------------|
| `isis` | source | Routes IS-IS installs |
| `ospf` | source | Routes OSPF installs |
| `static` | source | Static routes |
| `connected` | source | Connected routes |
| `rib` | central | Routes from every source, BGP included |
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- grouping rib-import-filter -->
<!-- source: internal/plugins/isis/register.go -- MustRegisterRIBImport -->
<!-- source: internal/plugins/ospf/register.go -- MustRegisterRIBImport -->
<!-- source: internal/plugins/static/register.go -- MustRegisterRIBImport -->
<!-- source: internal/plugins/connected/register.go -- MustRegisterRIBImport -->
<!-- source: internal/component/sysrib/register.go -- MustRegisterRIBImport -->

A route meets its source's chain first, then the `rib` chain. A route is
selected only when both accept it.
<!-- source: internal/core/rib/policy/policy.go -- Snapshot.Evaluate -->

Four more chains judge the routes one protocol or instance hands another, never the
routes the Loc-RIB selects:

| Config | Chain | Routes it judges |
|--------|-------|------------------|
| `redistribute { destination <protocol> { import <source> { ... } } }` | redistribute import | Each route a source offers that destination |
| `network { import { from <instance> { ipv4\|ipv6 { ... } } } }` / `network { instance <name> { import { ... } } }` | instance import | Each route leaked from another network instance (EventBus protocols and Option B2 BGP-to-BGP) |
| `isis filter export` | IS-IS export | Each redistributed route before it enters the LSP |
| `ospf filter export` | OSPF export | Each redistributed route before its AS-external LSA is originated |

A redistributed or leaked route meets its import chain first, and a destination
export chain (if any) runs next; a `set metric` or `set tag` in the export chain
replaces the one the import chain set. [Route Filters and
Redistribution](../redistribution/index.md) covers redistribution and [Cross-instance route
leaking](../network-instances/index.md#cross-instance-route-leaking) covers instance imports.

Every one of these chains, and the five above, judges the same typed route, so
each attachment registers with `MustRegisterRouteAttachment`, naming the fields
its routes carry and the fields a filter there may set ("The fields each
attachment carries", above).
<!-- source: internal/component/policy/fields.go -- MustRegisterRouteAttachment -->
<!-- source: internal/plugins/redistribute/register.go -- MustRegisterRouteAttachment chainAttachment -->
<!-- source: internal/component/bgp/plugins/rib/register.go -- MustRegisterRouteAttachment instanceImportAttachment -->
<!-- source: internal/plugins/isis/register.go -- MustRegisterRouteAttachment exportAttachment -->
<!-- source: internal/plugins/ospf/register.go -- MustRegisterRouteAttachment exportAttachment -->

### Members a plugin inserts for you

A BGP peer's `import` and `export` lists can hold members you did not write.
A plugin declares an insertion: a filter it serves, a direction, a priority and
one condition on the peer's config. When the peer's resolved config (`bgp`,
then its group, then the peer) meets the condition, config load places the
member ahead of your own members, in ascending priority. A peer whose config
does not meet it carries no member, and the plugin is never called for its
routes. An inserted member leaves the list's end disposition yours: a list
holding only inserted members is still unconfigured for RFC 8212, so an eBGP
peer with no `final` of your own still rejects at the end.

A plugin compiled into Ze conditions an insertion only on config its own YANG
module adds, so the member appears exactly where you configured that plugin.
Naming an inserted member yourself places it where you wrote it, or switches it
off with `inactive:`, unless the plugin marked it required: a required member
named in a chain is refused at load with the reason the plugin declared.
`bgp-role:otc-ingress` and `bgp-role:otc-egress`, which `bgp-role` inserts
where `role import` is set, are required, because RFC 9234 Section 5 forbids
the operator to modify those procedures (`docs/guide/bgp-role.md`).
`bgp-filter-community:blackhole-agreement`, which `bgp-filter-community`
inserts on export to every eBGP session that is not a route-server client, is
required too: RFC 7999 Section 3.1 says the BLACKHOLE community "MUST be agreed
upon by the two networks before advertising it" (`docs/guide/bgp-policy.md`).
The community settings themselves (`filter ingress community`, `filter egress
community`, `relation-tag`) run only where you name their member, as any
other member: `bgp-filter-community:ingress` and `bgp-filter-community:relation`
in `import`, `bgp-filter-community:egress` in `export`. A peer whose settings
no member of its chain (bgp, group or peer level) runs is refused at load with
the line to add; a deactivated member counts as absent. Because inserted
members come first, a procedure such as `bgp-gr:llgr-ingress` judges the
route as the peer sent it, before your community strip or tag changes it.
<!-- source: internal/component/bgp/config/filter_insertion.go -- insertDeclaredFiltersInInstance, insertForPeer, requiredInsertionRefusal -->
<!-- source: internal/component/bgp/plugins/filter_community/community_filter.go -- communityFilterDecls, communityInsertions -->
<!-- source: internal/component/bgp/plugins/filter_community/chain_member.go -- checkCommunityMembers -->
<!-- source: internal/component/config/schema_origin.go -- CheckFilterInsertionPaths -->
<!-- source: internal/component/bgp/filterapi/policy.go -- UnconfiguredAccepts -->

## How a chain decides

A chain is an ordered `filters` list and a mandatory `final`. Each filter in a
chain returns one of three chain verdicts (`RouteVerdict`):

- `Accept` (a statement rule's `action accept` or `default accept`): applies
  the accumulated edits and accepts the route immediately across the chain,
  bypassing remaining filters and `final`.
- `Deny` (a statement rule's `action deny`, `default deny`, or a rejecting
  filter): stops the chain immediately and rejects the route.
- `Continue` (a statement rule's `action continue`, `default continue`, or a
  passing non-terminal filter): applies accumulated edits to the route view the
  next filter reads and advances to the next member in `filters [ ... ]`.

After the last filter continues, `final` decides (`final accept` accepts with
the accumulated edits; `final deny` rejects).
<!-- source: internal/component/policy/rib_compile.go -- RouteChain.Evaluate -->

This example installs `10.0.0.0/24` from IS-IS and hides `10.1.0.0/24` using a
pure-data `prefix-list` and a `statement` with `final deny`:

```ze
policy {
    prefix-list ISIS-IN {
        entry allowed { prefix 10.0.0.0/24; }
    }
    statement ISIS-IN-PREFIXES {
        rule allow-listed {
            when { prefix-list ISIS-IN; }
            action accept;
        }
        default continue;
    }
}
isis {
    net 49.0001.0000.0000.0001.00;
    filter {
        import {
            filters [ ISIS-IN-PREFIXES ];
            final deny;
        }
    }
}
```

`10.0.0.0/24` matches `ISIS-IN`, so `allow-listed` takes `action accept` and
installs the route immediately (bypassing `final deny`). `10.1.0.0/24` misses
`allow-listed`, walks into `default continue`, and hits `final deny`. For a
single prefix or range, write `when { prefix 10.0.0.0/24; }` directly inside
the rule with no `prefix-list` wrapper.
<!-- source: internal/component/bgp/plugins/filter_prefix/condition.go -- compileRouteCondition -->
<!-- source: internal/component/policy/statement.go -- compileStatementRouteEvaluator, evaluateStatementRoute -->
<!-- source: internal/component/policy/rib_compile.go -- RouteChain.Evaluate -->

## What a rejected route becomes

**The protocol's own database is never filtered.** The chain judges the route
as it enters the Loc-RIB. IS-IS keeps the prefix in its LSDB and floods it to
its neighbors, and OSPF keeps its LSDB the same way.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- grouping rib-import-filter -->

**A rejected route stays in the Loc-RIB as a hidden path.** A hidden path is
never selected, so it is not the best path and it does not reach the FIB. When
every path for a prefix is hidden, the prefix has no best path and Ze removes
its FIB entry.
<!-- source: internal/core/rib/locrib/policy.go -- admit -->
<!-- source: internal/core/rib/locrib/entry.go -- selectBest -->

**A reload re-judges every stored path.** When you commit a changed chain, Ze
judges each path again from the values its protocol offered, hidden paths
included. Relax the filter and the hidden path is installed, with no IS-IS or
OSPF event and no SPF run. Tighten it and the path is withdrawn.
<!-- source: internal/component/policy/rib_compile.go -- installRIBImports -->
<!-- source: internal/core/rib/locrib/policy.go -- PublishPolicy -->

## Seeing the hidden paths

`show rib` lists every path each protocol offered in the main route table, hidden
ones included, one row per path. `other-tables-total` in the answer counts the
other tables that hold a route, and `show rib | limit table-id <number>` lists
one of them. For a [network instance](../network-instances/index.md), write its name:
`show rib | limit table red`, or `show network instance red rib`. `show rib | best` keeps only the selected rows, so a hidden path
never appears there, and `show rib | hidden` keeps only the hidden ones. Type
a prefix after `show rib` to see that prefix alone (it runs as
`show rib | limit exact 192.0.2.0/24`):

```
show rib 192.0.2.0/24 | hidden
```

Each row carries its `protocol`, `next-hop`, `interface`, `distance`,
`metric` and the OSPF `route-type`, and under `attributes` the instance, tag
and IS-IS level its protocol states. `selected` marks the rows the Loc-RIB
chose to forward over. A hidden row has `hidden` true and `hidden-reason`
naming the attachment whose chain hid it, such as `isis import` or
`rib import`, and `attributes` carries `hidden-by`, set to `source` (its own
protocol's chain) or `central` (the `rib` chain). The chain shown is the one
whose verdict the Loc-RIB acted on, not a fresh evaluation, so a reload in
flight cannot make the answer disagree with what was installed. The answer is
structured, so `| json`, `| table` and `| where` apply.
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- Candidates -->
<!-- source: internal/component/sysrib/route_view_candidates.go -- readCandidates, scanCandidates -->
<!-- source: internal/component/sysrib/candidates.go -- candidateEntryOf, candidatePathOf -->
<!-- source: internal/component/sysrib/show_rib.go -- routeViewClient.ShowRIB, candidateRow, hiddenReasonOf -->
<!-- source: internal/core/rib/locrib/policy.go -- admit, rejectingChain -->

## Internal and external system RIB

The system RIB can run inside the daemon or as a subprocess. Both placements
use the daemon's Loc-RIB for import policy, distance and selection. The
subprocess receives selected routes, then resolves next hops and builds FIB
output with the same forwarding worker as the internal plugin.
<!-- source: internal/component/sysrib/route_view_client.go -- openRouteViewMonitoredClient -->
<!-- source: internal/component/sysrib/route_view_worker.go -- consume -->

Choose one of these `bus` endpoint blocks. `rib` names the system RIB
implementation, while `bgp-rib` names BGP route storage.

```ze
bus {
    endpoint system-rib {
        internal rib;
    }
}
```

```ze
bus {
    endpoint system-rib {
        internal rib;
        process separate;
    }
}
```
<!-- source: internal/component/sysrib/register.go -- init, runSysRIBPlugin -->
<!-- source: internal/component/plugin/cli/cli.go -- RunPlugin -->

Use the same `rib`, source import chains and `policy` instances with either
block. `show rib` reads the daemon's full candidates, including hidden
paths, and `show rib | best` and `show rib | ecmp` mark the configured
worker's selected and equal-cost forwarding state on them. `show rib nexthop`
reads the worker's resolved next hops. Changing placement does not change these
commands or their selectors.
<!-- source: internal/component/sysrib/register.go -- routeViewCommandHandler -->
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- Candidates, candidates -->

At startup and after a distance change, the worker waits for the daemon to
acknowledge the complete distance table. A reset stops publication until a
fresh selected snapshot completes. Process loss withdraws that generation's
published output. A replacement reconstructs current state before publishing.
<!-- source: internal/component/sysrib/route_view_client.go -- openRouteViewMonitoredClient -->
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- reopen -->
<!-- source: internal/component/sysrib/route_view.go -- cleanupLocked -->

Use `show doctor` to diagnose an unavailable routing view. The runtime check
reports initialization, reconstruction or failure and gives the configured
instance's restart command, such as `ze request plugin restart system-rib`.
Readiness means the view and emitted output are synchronized. It does not
confirm a backend's kernel installation.
<!-- source: internal/component/sysrib/doctor_route_view.go -- findings, markSynchronized -->
<!-- source: internal/component/sysrib/route_view_output.go -- publish -->

## When an IGP filter blackholes transit traffic

Filtering an IS-IS or OSPF prefix locally does not stop the IGP from flooding
it, so the routers around you keep sending its traffic here. When the hidden
prefix is the route a selected next hop resolves through, this router resolves
that next hop through a shorter prefix, or not at all, and the traffic is
blackholed or loops. `show doctor` warns with
`doctor-policy-igp-import-hides-nexthop` when a hidden IS-IS or OSPF path is
longer than the cover a selected route's next hop resolves through now. The
warning names the chain, the hidden prefix, the next hop and the route, and
points at `show rib <prefix>`. Let the chain accept that
prefix, or stop originating it in the IGP. The check reads the running
daemon's Loc-RIB, so `ze doctor` before a start does not report it.
<!-- source: internal/component/policy/doctor.go -- igpImportDoctorCheck, igpImportHidesNextHop -->
<!-- source: internal/component/policy/rib.go -- RIBImport.Floods -->

## Metrics

| Metric | Labels | Counts |
|--------|--------|--------|
| `ze_rib_policy_hidden_paths` | `source` | Paths of that source the Loc-RIB holds hidden now |
| `ze_rib_policy_rejected_total` | `source`, `chain` (`source` or `central`) | Rejections. Every route a protocol offers that a chain rejects counts once. A reload counts a stored path again only when its verdict changes, so recommitting the same chain adds nothing |
<!-- source: internal/core/rib/locrib/policy_metrics.go -- SetPolicyMetricsRegistry, accountStored, accountRemoved -->

## Decision lines on a BGP chain

A `statement` on a BGP peer chain writes, for each UPDATE it judges, the line its
condition's filter writes, on the same logger and at the same level. Turn a
logger on with its `ze.log.<subsystem>` variable, for example
`ze.log.bgp.filter.prefix=info`. `show policy test` writes none of them,
because it refuses no route.

| Condition | Logger | Line |
|-----------|--------|------|
| `prefix-list` | `bgp.filter.prefix` | Info `prefix-list accept`, `reject` or `modify`, with `filter=<list>`, `peer`, `nlri` (the judged prefixes), and `accepted` and `rejected` counts for a modify |
| `as-path` | `bgp.filter.aspath` | Info `as-path-list accept`, `reject` or `modify`, with `filter=<list>`, `peer`, `as-path` |
| `as-path-length` | `bgp.filter.aspath-length` | Info `as-path-length reject` only, with `filter=<instance>`, `peer`, `length`, `max`, `min` (-1 for a bound not set) |
| `community-match` | `bgp.filter.community.match` | Info `community-match accept`, `reject` or `modify`, with `filter=<list>`, `peer` |
| `reject-asn` | `bgp.filter.path.asn` | Info `reject-asn reject` with `filter=<list>`, `direction`, `peer`, then `asn` and `position` (and `index` for nth), or `pattern`, then `as-path`; Debug `reject-asn accept` with `as-path` |
<!-- source: internal/component/bgp/policychain/match_report.go -- MustAddMatchReporter, MatchOutcome -->
<!-- source: internal/component/bgp/plugins/filter_prefix/condition.go -- compileBGPReport -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/condition.go -- compileBGPReport, logListedReject, logPatternReject -->

A statement writes one line per UPDATE however the chain judges it. When an
UPDATE announces two or more prefixes and a statement on the chain reads
`prefix`, Ze judges each announced prefix through the whole chain and splits
the UPDATE by outcome. Each statement's line then counts and lists the
prefixes that reached it, in the order the UPDATE carries them, and the lines
come in chain order. However the chain judges the UPDATE, the prefixes it
withdraws pass through unjudged: no line counts or lists them, and no
statement drops them. A line that prints the AS path prints the received one,
because a prepend by an earlier member is applied when the UPDATE is rebuilt,
after the chain. The one exception is a statement that reads
`rpki-validation-state` on an export chain: Ze runs it on the rebuilt UPDATE
(RFC 8893 Section 1), so its line prints the path the chain rewrote. An inline
`when { prefix <cidr> { ... } }` condition writes no line: only a named list
writes its list's line.
<!-- source: internal/component/bgp/policychain/statement_group.go -- RunGrouped, reportGroupedStatements -->
<!-- source: internal/component/bgp/policychain/statement.go -- stmtTally, runStatementMultiPrefix -->

## What Ze refuses

Ze checks every chain when it verifies the config. These are refused, and the
message names the chain and the fix:

| Refused | Why |
|---------|-----|
| An `import` with no `final` | Every import chain needs `final accept` or `final deny`, even with no filters |
| A `<plugin>:<filter>` reference | The Loc-RIB gate runs in the engine and never calls a plugin process. Name an instance from the `policy` root instead |
| A name that is not a filter instance | The name must be an entry of a filter type list under `policy` (`statement` or `family-filter` on Loc-RIB/IGP/redistribute chains; pure-data `prefix-list`, `as-path-list`, and `community-match` are referenced inside `statement` `when` blocks rather than placed directly in `filters [ ... ]`) |
| A filter that reads a field the routes do not carry | For example, a community match on IS-IS routes |
| A filter type with no Loc-RIB route evaluator | The message lists the filter types that have one |
| A `family-filter` with `action tear-down` | A Loc-RIB route has no session to close |
| A `statement` rule on a BGP peer chain that reads or sets a non-BGP field | A `statement` runs at a BGP chain over BGP-carried conditions (`prefix`, `prefix-list`, `community`, `large-community`, `extended-community`, `community-match`, `as-path`, `as-path-list`, `as-path-length`, `reject-asn`, `rpki-validation-state`, `next-hop`, `family`, `protocol`) and BGP-settable fields; one that reads `tag`, `metric`, or `level` or sets `distance`, `tag`, `metric`, or `metric-type` is refused naming the field |
<!-- source: internal/component/bgp/config/peers.go -- validateChainNames, bgpServesFilterType -->
<!-- source: internal/component/policy/rib_compile.go -- readRIBChain, compileRIBChain -->
<!-- source: internal/component/policy/fields.go -- CheckChain -->
<!-- source: internal/component/bgp/policychain/statement.go -- compileBGPStatement -->
<!-- source: internal/component/bgp/plugins/filter_family/rib_evaluator.go -- compileRouteEvaluator -->

Tab on `filters` offers the filter references this chain accepts, and only
those: every entry of a filter type list under `policy` whose fields fit the
attachment (so `isis filter import filters [ ` offers a `statement` reading
prefixes and not one reading `community-match`), plus any built-in references
the attachment owner registers with `policy.MustRegisterChainBuiltins` (BGP
export registers `next-hop:self`, `next-hop:unchanged`, and `next-hop:auto`;
BGP import does not offer them and refuses them at commit) and any names the
owner computes when Tab is pressed (`policy.MustRegisterChainNames`; BGP answers
the compiled-in plugins a chain may name alone,
[BGP Policy](../bgp-policy/index.md#a-chain-that-names-a-plugin-filter)). A
`policy route`
entry or pure-data match list is never offered. Commit asks the same question of
every name, member by member, with the refusals in the table above, so a name
the editor did not offer still commits when the attachment accepts it: a
qualified `statement:NAME`, or an external plugin's `<plugin>:<filter>` on a BGP
chain. A redistribute import chain is checked the same way, through the path its
plugin registers (`policy.MustRegisterRouteChainPath`).
<!-- source: internal/component/policy/route_chain_path.go -- MustRegisterRouteChainPath, routeChainMemberCheck -->
<!-- source: internal/component/policy/reference_source.go -- filterReference, chainLeafAt, MustRegisterChainLeaf, MustRegisterChainBuiltins, MustRegisterChainNames -->
<!-- source: internal/component/bgp/config/register.go -- MustRegisterChainLeaf, MustRegisterChainBuiltins, MustRegisterChainNames -->
<!-- source: internal/component/cli/completer.go -- referenceCompletions -->


## Related tasks

- [Redistribute routes](https://ze-software.net/release/master/guides/redistribution/) — Choose which sources feed another protocol.
- [Inspect the system RIB](https://ze-software.net/release/master/guides/cli/#system-rib-commands) — Check which path Ze selected.
- [Control the FIB](https://ze-software.net/release/master/guides/configuration-model/#fib-programming) — Select protocols to withhold from forwarding.


## Feature overview

- [Route Policy](https://ze-software.net/release/master/features/#feature-route-policy) — Choose which learned routes enter the system routing table.


## Implementation evidence

- [Route Policy](https://ze-software.net/release/master/reference/feature-status/#feature-route-policy) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
