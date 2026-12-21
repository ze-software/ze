# Policy-Based Routing

`internal/plugins/policyroute` steers traffic with nftables packet marking and
`ip rule` table selection.

Config shape: `policy { route <name> { interface; rule { when; then; } } }`. The
`when` block carries ordered source and destination address leaf-lists
(prefixes, bare hosts, `@address-group` references, or `none`), scalar source
and destination ports (or `@port-group` references), protocol, and TCP flags.
The `then` block carries at most one terminal action: accept, drop, `table N`,
or a next-hop IP. `tcp-mss N` may accompany a terminal action or stand alone;
alone it adjusts MSS without adding a terminal action.
The firewall module supplies both the `transport-match` grouping (ports,
protocol and TCP flags) and the `tcp-mss-action` grouping. The firewall
uses them inside its `when-block` and `then-block` groupings. Policy routing
imports them directly. Address matches differ because only firewall terms
can read sourced and packet sets.
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- grouping transport-match, tcp-mss-action, when-block, then-block -->
<!-- source: internal/plugins/policyroute/yang/ze-policyroute-conf.yang -- list route, list rule, container when, container then -->
<!-- source: internal/plugins/policyroute/config.go -- parsePolicyMatch, parsePolicyAction -->

## Decisions

### A plugin with `policy/route[*]` service-block scoping

<!-- source: internal/plugins/policyroute/register.go -- init, configRoot, configRootPolicy -->

Policy routing registers as a plugin, like static routes. It owns the nested
root `policy/route` (so a `policy {}` block holding only filters or groups does
not auto-load policy routing), reads `policy` through `ConfigReads`, and
depends on the firewall component for nftables backend access. Its `init()`
registers `policy/route[*]` as a service block (`config.RegisterServiceBlock`),
so an invalid group reference inside one policy route excludes only that policy
route at startup with its original cause and fix while other valid policy routes
stay installed.

### One `ze_pr` table for every policy

<!-- source: internal/plugins/policyroute/translate.go -- table and term construction -->
<!-- source: internal/plugins/policyroute/translate.go -- ruleTerms, termName -->

All policies merge into one nftables table (type filter, hook prerouting,
priority -150) with one chain. Rule ordering stays simple, and several tables
competing for hook priority does not arise.

### One term for each named interface

A rule installs one term for each interface its policy names. A policy that
names no interface gets one term with no interface match. The interface match is
the first match of its term, and the rule's own matches follow it.

The interface leaf-list is an OR, because a packet arrives on exactly one
interface. nftables ANDs the matches inside a rule and has no branch inside one.
The alternatives therefore cannot share a term: separate rules are the only OR
nftables has.

A term is named `<policy>-<rule>` when the policy names one interface or none.
It is named `<policy>-<rule>-<N>` when the policy names several, where N is the
interface's position in the leaf-list, counted from 1. When a rule's address
match survives in both IPv4 and IPv6, translation emits the IPv4 per-interface
terms under `<policy>-<rule>` immediately followed by the adjacent IPv6 twin
terms under `<policy>-<rule>_v6` (and `<policy>-<rule>_v6-<N>` for multiple
interfaces), refusing any collision with an explicit `<rule>_v6` rule name.

The position rather than the interface name, because `mergeRuleCounters`
(`internal/plugins/firewall/nft/backend_linux.go`) sums every kernel rule that
shares a term name into one counter row. A shared name would report the group's
total once for each interface.

The terms of one rule stay together, in leaf-list order within each family,
where the single term sat. At most one of them can match a packet. Their
relative order therefore decides nothing, and the `order` leaf keeps deciding
which rule runs first.

### Policy group resolution in `ze_pr`

<!-- source: internal/plugins/policyroute/register.go -- init, configRootPolicy -->
<!-- source: internal/plugins/policyroute/sets.go -- policyLookupFromSections, parsePolicySections, verifyPolicySections, resolvePolicyGroups, resolvePolicyRuleMatch, ruleFamilyConstraint, lowerRuleAddresses -->
<!-- source: internal/plugins/policyroute/model.go -- PolicyMatch, ResolvedPolicyMatch -->
<!-- source: internal/plugins/policyroute/translate.go -- referencedSets, translatePolicy, ruleIPRuleFamilies, buildActions -->
<!-- source: internal/component/firewall/policy_group.go -- ResolveAddressLeaf, ResolveTermAddressFamilies, LowerAddressLeafForFamily, ResolvePortMatch, TableSetCollector, EmptyAddressSet -->
<!-- source: internal/core/policygroup/source.go -- Lookup, FromSection -->

An nftables set resolves only inside the table that holds the rule, and
operator-defined firewall table sets no longer exist. Policy routing therefore
drops `firewall` from `ConfigReads` and reads `policy` directly
(`ConfigReads: ["policy"]`) beside its own `policy/route` root. Whenever either
root changes, the engine delivers both sections whole (for internal and forked
plugins alike, and for `ze config validate`), and `policyLookupFromSections`
constructs a fresh `policygroup.Lookup` from that transaction's `policy`
section without ever reusing a prior transaction's lookup.

For each rule, `resolvePolicyRuleMatch` resolves `source-address` and
`destination-address` leaf-lists (bare hosts, canonical prefixes, `@group`
references, mixed lists, empty standby groups beside real members, or explicit
`none`) and scalar `source-port`/`destination-port` leaves (`@port-group` or
literal port specs) through `firewall`'s shared policy-group helpers
(`ResolveAddressLeaf`, `ResolveTermAddressFamilies`,
`LowerAddressLeafForFamily`, and `ResolvePortMatch`). Policy-routing address
leaves do not declare `ze:sourced-address-group-reader`, so referencing a
`url`- or `dns`-sourced `policy address-group` is refused by the config
reference walk at commit and in `ze config validate`, naming the group, leaf,
reason, and fix. A `next-hop` action
narrows the rule's family constraint to that next-hop's address family.
Nonempty groups with zero members in the narrowed family set are refused even
beside usable members, and disjoint source/destination families are refused.

Resolved per-family address matches, port matches, and generated sets ride on
`PolicyMatch.Resolved` (`ResolvedPolicyMatch`). During translation,
`referencedSets` deduplicates all generated sets into `ze_pr` through
`firewall.TableSetCollector`, using the shared prefixes `pg4_` (IPv4 address
group), `pg6_` (IPv6 address group), `pgp_` (port group), `pgh_` (SHA-256
fallback above 255 bytes), and `pg4__empty`/`pg6__empty` for address leaves
resolving to nobody or an empty complement, refusing any generated-name
collision across distinct origins. For `table` actions, `ruleIPRuleFamilies`
and `buildActions` install IPv4 and/or IPv6 `ip rule` entries for each
surviving family (`AF_INET` and/or `AF_INET6`); rules with no address match
keep a single IPv4 rule.

`verifyPolicySections` runs the same parse, group resolution, and translation
as apply on a fresh allocator that touches neither plugin state nor the kernel,
so any translation refusal (invalid `tcp-flags`, twin rule collision, set name
collision, or mark/table exhaustion) surfaces at commit rather than at apply.

### A reinstall changes only what changed

<!-- source: internal/plugins/policyroute/rules_diff.go -- policiesUnchanged, replaceRules -->
<!-- source: internal/plugins/policyroute/register.go -- applyPolicies -->

Because the `policy` root is a read root, every `policy` commit reaches the
apply, and most of them change no group a policy route names. Each policy rule
carries its resolved group matches and sets in `PolicyMatch.Resolved` (value
types comparable by `reflect.DeepEqual`), so `policiesUnchanged` compares the
new resolved policies with the installed ones and touches nothing when they are
equal: a commit that edits an unrelated policy filter or unreferenced group
reinstalls nothing, while one that changes a referenced group's membership
reconciles `ze_pr` and the `ip rule`s. Before a first install succeeded there
is nothing to keep, so the comparison never skips it.

When something changed, the `ze_pr` table is registered and applied first, then
the ip rules and auto routes move by difference (`replaceRules`). What the new
result holds and the old one does not goes in first, auto routes before the
rules that steer into their tables. What only the old result held comes out
after, rules before routes. A rule both hold is never touched, so a packet a
rule steered before and after the change is steered throughout. An auto table
holds one route, so a next hop that changed and kept its table is replaced in
place. When an install fails, what that call added is removed again, a replaced
next hop is put back, the previous tables are registered and applied again, and
the previous rules stay in place, so the failure is reported over the state the
transaction recorded.

### What a stop leaves, and the start that follows it

<!-- source: internal/plugins/policyroute/register.go -- withdrawOnStop, applyPolicies -->
<!-- source: internal/plugins/policyroute/rules_linux.go -- linuxRuleManager.leftBehind, policyIPRule -->
<!-- test: internal/plugins/policyroute/rules_integration_linux_test.go TestFirstInstallMovesFromWhatAnEarlierRunLeft -->

A daemon stop withdraws the `ze_pr` table, the ip rules and the auto routes,
unless `firewall { flush-on-shutdown false; }` makes ze a one-shot provisioner
(`firewall.FlushOnShutdownEnabled`): then all three stay. A reload that removes
the plugin says so with a `bye` whose reason is `removed`, and always withdraws.

The first install of a process therefore can meet the rules of an earlier one,
after a one-shot stop or a crash. The kernel refuses to add a rule it already
holds, and marks are allocated in order, so an old rule can carry a mark the new
configuration gives to another table. `leftBehind` lists the rules that are
exactly what `encodeIPRule` builds for a mark in the reserved range, with the
auto tables they lead to, and `replaceRules` moves from them as it moves from an
earlier commit. A rule with a mark in that range and any other selector belongs
to somebody else and is left alone. An unused auto table loses its route.

The option is read in process, like the table registry, so policy-routes
declares `RunsInProcessOnly`: config validation refuses `process separate;` for
it, and `ze plugin policy-routes` says why it stops.
<!-- source: internal/plugins/policyroute/register.go -- init -->
<!-- test: internal/plugins/policyroute/register_process_test.go TestPolicyRoutesRunsInProcessOnly -->

### Reserved ranges by construction

<!-- source: internal/plugins/policyroute/marks.go -- fwmarkBase, autoTableBase, autoTableMax -->

The fwmark range is `0x50000` to `0x5FFFF`. The auto table range is 2000 to 2999.
Allocation is sequential with dedup: the same next hop reuses a table.

Ze reserves three table ranges: VRF tables (1000 to 1999, held for VRFs, no
producer yet), policy-routing auto tables (2000 to 2999) and the IKE engine's
IPv6 tunnel-source guard tables (3000 to 3999). Each is declared once in
`internal/core/iprule` (`VRFTables`, `PolicyRouteAutoTables`,
`IPsecSourceGuardTables`), `TestTableRangesAreDisjoint` checks them against each
other, and `iprule.Reserved` answers the range that holds a table ID.
The shared YANG type `zt:operator-table-id` excludes these ranges, table 0
and kernel tables 253 to 255 from both `then table` and `routing table` IDs.
The two plugin checks (`validateActionTable` and `routingtable.ValidateTableID`)
also ask `iprule.Reserved` and enforce the platform limit.
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- typedef operator-table-id -->
<!-- source: internal/plugins/policyroute/config.go -- validateActionTable -->
<!-- test: internal/plugins/policyroute/yang/shared_test.go TestOperatorTableID -->

The `ip rule` encoder also lives in `internal/core/iprule`. Policy routing
uses `iprule.Mark.Rule` and the IKE engine uses `iprule.Source.Rule` to build
source-prefix rules. Neither gated component needs to import the other.

<!-- source: internal/core/iprule/iprule.go -- TableRange, PolicyRouteAutoTables, IPsecSourceGuardTables, Reserved, Mark -->
<!-- source: internal/core/routingtable/registry.go -- validateTableID -->
<!-- source: internal/core/iprule/iprule_linux.go -- newRule, Mark.Rule, Source.Rule -->

### One terminal action per rule

Only one of accept, drop, table or next-hop is allowed. The conflict is detected
at parse time with an error listing the conflicting actions. A TCP-MSS-only rule
keeps its unspecified terminal action through translation, so it adds neither a
verdict nor a routing-table selection.

## The registry pattern this reinforces

`firewall.RegisterTables("policy-routes", tables)` followed by
`firewall.ApplyAll()` is how a non-firewall plugin contributes nftables tables.
The registry merges every owner's tables, so no `Apply` deletes another owner's
work.

## Related

### Standalone mark-based routing rules (`routing { rule <name> }`)

When an operator marks packets in firewall rules (such as transparent proxy
interception) and wants a kernel `ip rule` targeting a named routing table
without configuring `policy route` or pulling in the `policy-routes` plugin,
the `routing-table` plugin owns `routing { rule <name> }` entries under the
top-level `routing` root and the `show routing rule` command.

Each rule declares `priority` (`1..32765`, refusing `iprule.IPsecSourceGuardPriority`
`30000` and duplicates within the same address family), `family` (`ipv4` or
`ipv6`), non-zero `mark` (refusing overlap with `policyroute`'s reserved
`0x50000..0x5FFFF` range), optional `mark-mask` (defaulting to `0xffffffff`,
refusing explicit `0` and disjoint `(mark & mark-mask) == 0` which would match
unmarked packets under Linux `fib_rule_match`), optional `input-interface`
(`1..15` chars), and `table` (`ze:reference "routing-table"`, verified against
the candidate `routing { table ... }` map so deleting a referenced table is refused).

Because `routing { table ... }` entries remain valid on VPP for named-table static
routes while `routing { rule ... }` programs Linux kernel `ip rule` entries only,
`routing-table` registers a predicate `DataPlaneFeature` (`ConfigPath:
"routing rule"`, `Planes: ["kernel"]`, `DisablePaths: ["routing/rule"]`) whose
predicate returns `InUse: true` only when at least one `routing { rule ... }` entry is
configured. On start and reload, the reconciler diffs desired vs owned
`iprule.Mark` entries, adds new rules before deleting removed ones (rolling
back newly added rules on add error), retains any mark whose deletion fails in
`pendingDeletes` so subsequent reconciles and shutdown retry deletion and keep
the `routing-rule-delete` runtime doctor warning active until every leaked rule
deletes cleanly, and deletes only its own rules on shutdown without touching
kernel default rules, `policyroute` rules, or IPsec priority `30000` rules.

<!-- source: internal/plugins/routingtable/yang/ze-routing-table-conf.yang -- container routing, list rule -->
<!-- source: internal/plugins/routingtable/yang/ze-routing-table-cmd.yang -- show routing rule command schema -->
<!-- source: internal/plugins/routingtable/register.go -- routing root, DataPlaneFeature, transaction wiring -->
<!-- source: internal/plugins/routingtable/register_doctor_codes.go -- doctor-routing-rule-delete-failed code and runtime check -->
<!-- source: internal/plugins/routingtable/rule.go -- routingRule, parseRoutingRules -->
<!-- source: internal/plugins/routingtable/rule_reconcile.go -- reconciler transaction logic and runtime doctor findings -->
<!-- source: internal/plugins/routingtable/rule_reconcile_linux.go -- Linux iprule.Mark reconciler -->
<!-- source: internal/plugins/routingtable/rule_reconcile_other.go -- non-Linux iprule.Mark reconciler -->
<!-- source: internal/plugins/routingtable/cmd_show.go -- show routing rule handler and | limit keys -->
<!-- test: internal/plugins/routingtable/rule_test.go TestRoutingRuleValidationAndCollisions -->
<!-- test: internal/plugins/routingtable/routing_rule_integration_linux_test.go TestRoutingRuleNetNS -->

Table IDs and route metrics reaching the netlink library go through the bound described in
[netlink library int field truncation](netlink-int-field-truncation.md).
