# Policy-Based Routing

`internal/plugins/policyroute` steers traffic with nftables packet marking and
`ip rule` table selection.

Config shape: `policy { route <name> { interface; rule { when; then; } } }`. The
`when` block carries ordered source and destination address leaf-lists
(prefixes, bare hosts, `@address-group` references, or `none`), scalar source
and destination ports (or `@port-group` references), protocol, and TCP flags.
The `then` block requires one explicit disposition (`accept`, `drop`, or
`continue`) and accepts at most one routing target (`table N`, a next-hop IP, or
`network-instance <name>`, valid with `accept` or `continue` only). `tcp-mss N`
may accompany `accept` or `continue` (with or without a routing target).
The firewall module supplies both the `transport-match` grouping (ports,
protocol and TCP flags) and the `tcp-mss-action` grouping. The firewall
uses them inside its `when-block` and `then-block` groupings. Policy routing
imports them directly. Address matches differ because only firewall terms
can read sourced and packet sets.
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- grouping transport-match, tcp-mss-action, when-block, then-block -->
<!-- source: internal/plugins/policyroute/yang/ze-policyroute-conf.yang -- list route, list rule, container when, container then -->
<!-- source: internal/plugins/policyroute/config.go -- parsePolicyMatch, parsePolicyAction -->
<!-- source: test/policy -- functional tests for policy-routing rules, actions, and interface lists -->

## Decisions

### A plugin without `policy/route[*]` service-block scoping

<!-- source: internal/plugins/policyroute/register.go -- init, configRoot, configRootPolicy -->

Policy routing registers as a plugin, like static routes. It owns the nested
root `policy/route` (so a `policy {}` block holding only filters or groups does
not auto-load policy routing), reads `policy` through `ConfigReads`, and
depends on the firewall component for nftables backend access. It does not
register `policy/route[*]` as a service block (`config.RegisterServiceBlock`):
a refused policy route or an invalid group reference inside one policy route
never excludes that route at startup. Instead, startup treats it as a refused
configuration text and runs the earlier configuration recorded on this router
(`docs/architecture/hub-architecture.md`, "Starting from an earlier accepted
configuration").
<!-- source: cmd/ze/hub/rescue.go -- newRescueRequest -->

### One `ze_pr` table for every policy

<!-- source: internal/plugins/policyroute/translate.go -- table and term construction -->
<!-- source: internal/plugins/policyroute/translate.go -- ruleTerms, termName -->

All policies merge into one nftables table (type filter, hook prerouting,
priority -150) with one chain on the hook. Rule ordering stays simple, and several
tables competing for hook priority does not arise. The other chains have no hook and
are reached by a jump: `arrival`, when a rule marks, one guard for each marking rule
on a member of a network instance, and `hold`, while an interface is held.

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

The kernel keeps at most 256 bytes of a term name. The verify refuses a policy and a rule
whose longest term name would not fit, and names both. It always counts the suffix `_v6`,
the suffix `-mark` of the term behind a guard and the number of the last interface, also
when the rule has no such term now. So no commit of another section can make a name too
long. The two names have at most 247 bytes together with one interface, and 244 with
twelve. The name of a hold counts for nothing, because it loses its start when it is too
long.
<!-- source: internal/plugins/policyroute/hold.go -- checkRuleNames, holdTermName -->
<!-- test: internal/plugins/policyroute/operation_test.go TestPolicyRuleNameLimit -->

The position rather than the interface name, because `mergeRuleCounters`
(`internal/plugins/firewall/nft/backend_linux.go`) sums every kernel rule that
shares a term name into one counter row. A shared name would report the group's
total once for each interface.

The terms of one rule stay together, in leaf-list order within each family,
where the single term sat. At most one of them can match a packet. Their
relative order therefore decides nothing, and the order of the rules decides
which one runs first.

### Rules run in the written order

<!-- source: internal/plugins/policyroute/config.go -- parsePolicyRoute -->
<!-- source: internal/plugins/policyroute/verify_risk.go -- movedRules -->
<!-- test: internal/plugins/policyroute/config_test.go TestParsePolicyConfigRuleOrder, TestParsePolicyConfigRulesNeedTheirOrder -->
<!-- test: internal/plugins/policyroute/installer_test.go TestPolicyReorderReachesTheKernel -->
<!-- test: internal/plugins/policyroute/verify_risk_test.go TestReorderedPolicyRulesWarn -->

`rule` is `ordered-by user`, and `parsePolicyRoute` reads it with `configorder.Entries`, as
the firewall reads the terms of a chain. Nothing sorts the rules after that, and `ze_pr`
holds their terms in the same order. Two or more rules that arrive with no order are
refused. The operator does not order the policies themselves: Ze sorts them by name.

A commit that only moves a rule changes no rule. Two comparisons see it all the same:

- `policiesUnchanged` compares the rules as a list, so another order is a change, and `ze_pr`
  is written again.
- The risk check of a remote commit (`policyRouteRiskWarnings`) counts a rule as changed when
  other rules run before it than before the commit. It compares the set of the rules in front,
  among those that both configurations have. The rank alone would pass over the middle rule of
  a reversed list.

### The device of an interface

<!-- source: internal/plugins/policyroute/device.go -- bindDevices, policyState.bind, rebind, moveToDevices -->
<!-- source: internal/plugins/policyroute/model.go -- InterfaceSpec -->
<!-- source: internal/plugins/policyroute/repair.go -- repairEvents -->
<!-- test: internal/plugins/policyroute/device_test.go TestPolicyMatchesTheDeviceOfItsInterface, TestPolicyOfAPlainNameStaysAsItWas, TestPolicyFollowsItsInterfaceToAnotherDevice, TestPolicyKeepsItsDeviceWhileNobodyKnows, TestPolicyDeviceChangeWaitsAndIsTriedAgain -->

The kernel compares the interface match with the name of its device. So an install asks
`iface.ResolveDevice` for the device of each interface a policy names. With `ethernet wan {
mac { match 00:00:5e:00:53:01; } }` and a card that Linux calls `eth0`, a policy on `wan` matches
`eth0`, and one on `wan.100` matches `eth0.100`. `os-name` works the same way. A name with no selector is its own device.

| The name in the policy | What the rule matches |
|---|---|
| has a device | that device |
| has a selector that no device fits | nothing: the rule has no term for it. Another device can have the name |
| cannot be answered now, because the interfaces cannot be read or two have the MAC address | the device the running policy has for it, or nothing for a new one |
| a pattern, such as `eth*` | each kernel device whose name fits. A pattern is never compared with the names in the configuration |

<!-- test: internal/plugins/policyroute/follow_test.go TestPolicyFindsItsDeviceAtTheEndOfTheStartup, TestPolicyFollowsAfterAReloadThatDidNotEnd, TestRefusedRebindWaits, TestQueuedRebindClaimsNothing, TestTickThatEndsAHoldWritesTheRoute -->

The worker looks again after a `created`, `up`, `down`, `addr-added`, `instance-addr-added` or
`instance-addr-removed` event, at the end of the startup, at the end of a reload and every 5
seconds. `addr-removed`, the removal of an address of the default instance, does not wake it.
The look compares the devices with those of the running policy and writes nothing when they are
the same. Otherwise it writes `ze_pr` once. Marks and ip rules do not depend on a device, so
they stay. A next-hop route that the kernel deleted with the old device is written again. The
look waits while a reload is open, an undo is owed or `ze_pr` is not settled. When the firewall
refuses the new table, the old one stays and `doctor-policy-route-left` reports it. The next
look tries again. After a second refusal of the same table, the next try comes a minute later
(`refusedRebindWait`), or at the first look after a device changes again.

**At a boot** policy routing does not wait for the interface plugin. If it did, packets would
pass with no policy while the interfaces are already up, and no policy would go in when the
interface plugin fails to start. So the first install can come before the interface plugin has
published its selectors. The name of each interface then counts as its device, and a policy on
`wan` with a `mac match` matches nothing yet. The first look after that finds its card. It comes
at the next interface event, and at the latest when all plugins have started
(`OnAllPluginsReady`).

The deletion of a device and the event that says so are two moments. Another device that takes
its name in between is matched until the look, at most 5 seconds.

The guards and the numbers belong to the network instance and to the destination, not to the
device. A hold drops the packets of the device that the policy matches (`matchedBy`). `show`
answers the name in the configuration.

### A mark ends when its packet comes back in

<!-- source: internal/plugins/policyroute/guard.go -- arrivalRule -->
<!-- test: internal/plugins/policyroute/guard_test.go TestPolicyArrivalRule, TestPolicyTableUnchangedWithoutInstance -->

A mark lives until its packet leaves the router. A virtual device can pass the packet
back in with the mark on it, and an old mark would then decide its route a second time.
So a table with a marking rule starts with a rule for the marks of policy routing
(`0x50000` under `0xffff0000`), which jumps to the chain `arrival`. That chain sets the
mark to 0, and the policies of the arriving interface judge the packet afresh. It is
there on every router, with a named instance or without. A table that only accepts,
drops or sets the MSS does not have it.

A packet of a member meets the hook twice: with its own interface, and then with the
VRF device, still with the mark a policy just gave it. The chain therefore returns first
for an input device of the kind `vrf`. It is a return and not a reversed match, because
the match fails for a device that has no kind.

### The guard of a marking rule on a member

<!-- source: internal/plugins/policyroute/guard.go -- guardList.behind, guardSets, readGuards, writeGuards, routerAddresses -->
<!-- source: internal/plugins/policyroute/guard_linux.go -- linuxRuleManager.instanceAddresses, syncGuardSet -->
<!-- source: internal/plugins/policyroute/installer.go -- policyState.refreshGuards, syncGuards -->
<!-- source: internal/plugins/policyroute/register_doctor_codes.go -- policyState.checkGuards -->
<!-- test: internal/plugins/policyroute/guard_test.go TestPolicyGuardKeepsLaterTerms, TestPolicyGuardOnlyForMembers, TestPolicyGuardAddresses -->
<!-- test: internal/plugins/policyroute/guard_integration_linux_test.go TestPolicyGuardNetNS -->

The ip rules of a member have the priorities 100 to 999, because the lookup of an
instance ends at 1000. With a named instance the local table is at 1001, so a marked
packet for the router itself would be steered away before the router can receive it. In
the default instance the policies come at 10000, after the local table, and need no
guard.

A rule that marks on a member jumps to a chain of its own, `guard-<N>`. The chain returns
a packet for the router and then sets the mark. A returned packet meets the next rule of
the policy, as if the first had not matched. An MSS is set before the jump, so it applies
to both. The chain returns for:

- the set `member4_<instance>`: the IPv4 addresses of the members, and the broadcast
  address of each prefix shorter than /31
- the set `member6_<instance>`: the IPv6 addresses of the members, and the subnet-router
  anycast address of each prefix shorter than /127
- `ff00::/8`

The addresses of the VRF device itself count like those of a member.

The sets hold what the kernel has and not what the configuration says, because an address
can come from DHCP or a router advertisement. An install reads the addresses before it
changes anything, and fails when it cannot. It also fails when it cannot write one to a set
that is there, because the update of `ze_pr` keeps the elements of that set. After that an
address event of the interface component changes one element and no rule, and so does a
commit that changes no policy. The registered table gets the elements too, since a table
that is made again takes them from there.

The worker compares the sets with the kernel again every 5 seconds. So an address whose
event found no set yet comes in, and a failed read or write is tried again. The runtime
check `doctor-policy-route-guard-addresses` reports a failure until the next success. A
router with no policy on a member does not pay for this look.

A stop of the firewall plugin alone flushes every table, and its next start gives back only
those of owners that did not register since. An address change registers `ze_pr` again. When
the kernel has no `ze_pr` then, Ze asks the firewall for it, but not while the daemon stops.
<!-- source: internal/plugins/policyroute/unsettled.go -- policyState.putTableBack -->
<!-- source: internal/component/firewall/registry.go -- RegisterTables, readmitFlushedTables -->
<!-- test: internal/plugins/policyroute/unsettled_test.go TestPolicyTickFillsTheGuards, TestPolicyTablePutBackAfterAFlush, TestPolicyInstallFailsOnAnUnwrittenGuard -->
<!-- test: internal/plugins/policyroute/guard_integration_linux_test.go TestPolicyInstanceAddressesNetNS -->

### Policy group resolution in `ze_pr`

<!-- source: internal/plugins/policyroute/register.go -- init, configRootPolicy -->
<!-- source: internal/plugins/policyroute/sets.go -- policyLookupFromSections, parsePolicySections, verifyPolicySections, resolvePolicyGroups, resolvePolicyRuleMatch, ruleFamilyConstraint, lowerRuleAddresses -->
<!-- source: internal/plugins/policyroute/model.go -- PolicyMatch, ResolvedPolicyMatch -->
<!-- source: internal/plugins/policyroute/translate.go -- referencedSets, translatePolicy, ruleIPRuleFamilies, buildActions -->
<!-- source: internal/component/firewall/policy_group.go -- ResolveAddressLeaf, ResolveTermAddressFamilies, LowerAddressLeafForFamily, ResolvePortMatch, TableSetCollector, EmptyAddressSet -->
<!-- source: internal/core/policygroup/source.go -- Lookup, FromSection -->

An nftables set resolves only inside the table that holds the rule, and
operator-defined firewall table sets no longer exist. Policy routing therefore
drops `firewall` from `ConfigReads` and reads `policy` directly beside its own
`policy/route` root. It also reads `interface`, for the addresses a next hop can
wait for, and `network`, for the members of the network instances. Whenever one of
these roots changes, the engine delivers each section whole (for internal and
forked plugins alike, and for `ze config validate`), and `policyLookupFromSections`
constructs a fresh `policygroup.Lookup` from that transaction's `policy`
section without ever reusing a prior transaction's lookup.
<!-- source: internal/plugins/policyroute/addresses.go -- configuredAddresses -->
<!-- source: internal/plugins/policyroute/placement.go -- readInstances -->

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
keep a single IPv4 rule. For `network-instance` actions, `placePolicies`
resolves `"default"` to `254` (`networkinstance.DefaultTableID`) and named
instances to their configured table (`1000..1999`) even when no member
interfaces are configured, refusing unknown names with `opererr`;
`destinationOf` targets the instance's kernel table directly with no
`2000..2999` auto-table allocation, and `ruleIPRuleFamilies` installs both IPv4
and IPv6 `ip rule` entries when `when` omits address filters (and only the
surviving families when address filters are present).
<!-- source: internal/plugins/policyroute/placement.go -- placePolicies, resolveNetworkInstanceTable -->
<!-- source: internal/plugins/policyroute/translate.go -- destinationOf, ruleIPRuleFamilies -->
<!-- test: internal/plugins/policyroute/network_instance_test.go TestPolicyRouteNetworkInstance -->

`verifyPolicySections` runs the same parse, group resolution, and translation
as apply on a fresh allocator that touches neither plugin state nor the kernel,
so any translation refusal (invalid `tcp-flags`, twin rule collision, set name
collision, or mark/table exhaustion) surfaces at commit rather than at apply.

### A reinstall changes only what changed

<!-- source: internal/plugins/policyroute/rules_diff.go -- policiesUnchanged, replaceRules -->
<!-- source: internal/plugins/policyroute/installer.go -- policyState.apply, move, switchTo, undo, settle -->
<!-- source: internal/plugins/policyroute/marks.go -- destination, allocator, checkLimits -->
<!-- test: internal/plugins/policyroute/installer_test.go TestPolicyNumbersKeepTheirMeaning, TestPolicyInstallUndo, TestPolicyStartOverWhatAnEarlierRunLeft, TestPolicyNextHopLimit -->
<!-- test: internal/plugins/policyroute/instance_cases_test.go TestPolicyInstallUndoOfMember, TestPolicyNextHopLimitWithInstance -->
<!-- test: internal/plugins/policyroute/member_integration_linux_test.go TestPolicyMemberSteersThroughEachInstallNetNS -->

`policy`, `interface` and `network` are read roots, so every commit that changes one
of them reaches the apply, and most of them change no group a policy route names. Each policy rule
carries its resolved group matches and sets in `PolicyMatch.Resolved` (value
types comparable by `reflect.DeepEqual`), so `policiesUnchanged` compares the
new resolved policies with the installed ones and touches nothing when they are
equal: a commit that edits an unrelated policy filter or unreferenced group
reinstalls nothing, while one that changes a referenced group's membership
reconciles `ze_pr` and the `ip rule`s. Before a first install succeeded there
is nothing to keep, so the comparison never skips it.

When something changed, an install writes in this order (`replaceRules`):

1. The auto routes that the kernel does not hold, then the ip rules that it does
   not hold. No packet has their marks yet.
2. `ze_pr`, in one nftables transaction. A packet has an old mark before it and a
   new mark after it.
3. The old ip rules go, then the old auto routes.

A rule that both configurations have is never touched. A mark therefore leads to its
own table from the moment a packet can have it, and a packet that a rule steers
before and after the change is steered throughout.

This needs numbers that keep their meaning. A `destination` is a table (`table` or `network-instance`) or a next hop
(with its member, in a named instance), with the address families of its rules and the band of its priorities. Each has one
mark, whatever number of policy rules send to it. A destination or a next hop that
the running configuration has keeps its mark and its table. A new one gets the lowest
number that neither that configuration nor the kernel uses (`newAllocatorOver`).

Both configurations are in the kernel for a moment, so each may use half of the auto
tables: 500 different next hops. A configuration has at most 10,000 destinations in
the default instance and 900 for members of named instances, one for each priority of
the band. Verify refuses more (`checkLimits`).

The old side of an install is what the kernel holds (`held`), not a record of this
process. So a rule that could not be deleted is found and deleted by the next install.

When a step before the removals fails, `ze_pr` is put back first and what the install
added goes after it, so the old policy never stops. When `ze_pr` cannot be put back,
the rules and routes of both configurations stay, because the kernel can hold either
table. The repair worker asks for `ze_pr` again every 5 seconds, and then removes what
the running configuration does not use (`settle`). The undo of a commit that a later
participant refuses installs the old result again under the numbers it had. A rule or a
route the kernel refuses then does not stop the undo, and the rollback is reported as
incomplete.

### An install while the firewall is being restored

<!-- source: internal/plugins/policyroute/installer.go -- reconcileTables, policyState.finish, policyState.stop -->
<!-- source: internal/plugins/policyroute/repair.go -- startRepairWorker, policyState.repairOn -->
<!-- test: internal/plugins/policyroute/queued_test.go TestPolicyInstallQueuedByRestore, TestPolicyUnchangedInstallOverAnUncertainTable -->

A [filter-input restore](../firewall/table-ownership-and-shutdown-flush.md#filter-input-restore)
owns the firewall for part of a reload. `firewall.Reconcile` then answers
`ReconcileQueued`: `ze_pr` is registered and reaches the kernel later, or never when the
restore goes back. The kernel can hold the old table or the new one meanwhile. So the
install succeeds and the rules, routes and tables of both configurations stay.

The worker asks again every 5 seconds. It does nothing between the apply of a reload and
its completion, because an undo can still come. The first answer `ReconcileApplied` after
that lets it remove what the running configuration does not use. An install that finds an
earlier one unfinished tries to finish it first.

A rejected reload applies the earlier configuration as a new install, and it can do so while
the restore still owns the firewall. Until the state is settled, Ze therefore keeps the
numbers of each configuration that the kernel can hold, and an install that brings one of
them back takes its own numbers again. Without that, two configurations of 500 next hops
would leave no table for it.
<!-- source: internal/plugins/policyroute/unsettled.go -- setUnsettled, markSettled -->
<!-- source: internal/component/plugin/server/reload_compensation.go -- restoreReload -->
<!-- test: internal/plugins/policyroute/unsettled_test.go TestPolicyUnsettledInstallsKeepTheirNumbers, TestPolicyRemovalFailureIsSaidOnce, TestReconcileAnswerOfEachResult -->

The state and its worker belong to the daemon and not to one run of the plugin. When the
plugin stops while its table is queued, or while the firewall refuses to remove the table,
the worker still removes the rules and routes once the table is gone. When the daemon itself
stops (`registry.DaemonStopping`), no worker is left, so the rules and routes go at once.
<!-- test: internal/plugins/policyroute/unsettled_test.go TestPolicyStopOverARefusedTable -->

A commit that changes no policy touches only the addresses in the guards and the next-hop
routes that the kernel lost. After a `ze_pr` that could not be put back it asks for the
table again, and fails while the kernel refuses it.
<!-- test: internal/plugins/policyroute/unsettled_test.go TestPolicyUnchangedCommitWritesALostRoute -->

### A next hop whose interface is not there

<!-- source: internal/plugins/policyroute/installer.go -- installWriter.owe, policyState.repair -->
<!-- source: internal/plugins/policyroute/addresses.go -- awaitedInterface -->
<!-- source: internal/plugins/policyroute/repair.go -- startRepairWorker -->
<!-- source: internal/plugins/policyroute/register_doctor_codes.go -- policyState.checkNextHopRoutes -->
<!-- test: internal/plugins/policyroute/installer_test.go TestPolicyNextHopRouteReturns -->
<!-- test: internal/plugins/policyroute/instance_cases_test.go TestPolicyNextHopIsOwedInEachPlace, TestPolicyNextHopRouteReturnsAtEachEvent -->
<!-- test: internal/plugins/policyroute/left_integration_linux_test.go TestPolicyNextHopRouteNetNS -->

The kernel deletes the route of a next hop when its interface goes down, and does not
write it back. The worker writes each missing route again after an `up`, `addr-added`,
`instance-addr-added` or `instance-addr-removed` event of the interface component. A configuration with no `interface`
block has no interface monitor, so it has no such event.

The kernel refuses a route whose next hop it cannot reach. The install then compares
the next hop with the IPv4 prefixes of the `interface` section. When one of them holds
the next hop and no interface that is up has its address, that interface is down,
missing or without its address, and the route is owed. The install succeeds, the
packets take the ordinary routes, and the route goes in when the interface is there.
Any other unreachable next hop fails the commit. The comparison uses addresses and not
device names, because an ethernet entry can select its device by a hardware address.

The runtime check `doctor-policy-route-next-hop` compares the installed next hops with
the kernel at each `ze show doctor`, and names each one that has no route.

### A next hop of a member

<!-- source: internal/plugins/policyroute/placement.go -- placePolicies, memberTo, checkNamedInterfaces, instanceOf, checkDefaultNextHop, nameMembers -->
<!-- source: internal/plugins/policyroute/rules_linux.go -- linuxRuleManager.applyAutoRoutes, memberLink -->
<!-- test: internal/plugins/policyroute/placement_test.go TestPolicyNextHopMember, TestPolicyNextHopRefused, TestPolicyMemberNextHopIsOwed -->
<!-- test: internal/plugins/policyroute/guard_integration_linux_test.go TestPolicyNextHopRouteNetNSOfMember -->
<!-- test: internal/plugins/policyroute/member_integration_linux_test.go TestPolicyMemberLinkLossNetNS -->

Two instances can use the same prefix, so an address alone does not say where a next hop
is. The instance of the interfaces a policy names decides. The next hop is reached
through the member of that instance whose configured IPv4 prefix holds it: the longest
prefix, then the first name. The route in the auto table names the device of that member.
Each pair of next hop and member has a table of its own and counts towards the limit of
500.

A next hop of a member is owed on the same terms as any other, but only the addresses of
that member count.

Verify refuses a rule with `table` or `next-hop` that would take a packet out of its
instance:

- a policy with no interface, with a pattern that matches a member or the device of an
  instance, or with the name of such a device. The fix names an interface that the policy
  can have instead (`interfaceToName`)
- a policy with a pattern that matches the device `os-name` gives a member, or with the name
  of that device (`memberDevices`). With `os-name eth0` on member `wan`, `eth*` and `eth0`
  are both refused, and the fix names `wan`. With `mac match` only the kernel knows the device,
  so [the install compares it](#a-policy-that-takes-the-device-of-a-member)
- a `next-hop` rule whose policy names interfaces of two instances
- a next hop that no prefix of the instance holds, or that is an address of a member
- a next hop of the default instance that only the prefix of a member holds

A router with no member has none of these checks.

#### A policy that takes the device of a member

<!-- source: internal/plugins/policyroute/device.go -- excludeMembers, memberDevicesNow -->
<!-- source: internal/plugins/policyroute/placement.go -- takenMembers -->
<!-- source: internal/plugins/policyroute/guard.go -- memberChain -->
<!-- source: internal/plugins/policyroute/register_doctor_codes.go -- policyState.checkMembers -->
<!-- test: internal/plugins/policyroute/taken_member_test.go TestPolicyThatTakesAMemberIsRefusedAtTheInstall, TestPolicyLeavesOutAMemberWhoseCardComesLater, TestConfigKnowsItsMembers -->

Take member `wan` of instance `red`, with `mac match` and the card that Linux calls `eth3`. A policy of the
default instance on `eth*` or on `eth3` would take the packets of `wan`. An install and each
look resolve the members and note such devices in `PolicyRoute.Excluded`.

| When | What Ze does |
|---|---|
| a commit makes the conflict, and the card is there | the install refuses it with the text of verify |
| the card comes later, or Ze finds it at a start | the policy leaves the device out, and `doctor-policy-route-member` reports it |
| a later commit keeps a conflict that was there before it, or goes back to it | it passes, and the finding stays |

A term that leaves a device out marks in a chain `guard-<N>`, which first returns the packets of
that device. They meet the next rule, so the policy on `wan` steers them. Nothing is held for
this: `outOfPlace` passes over the device for the policies of the default instance. A drop would
also hit the policy on `wan`, and would never end, because the card is where it belongs. The
fix in the finding changes the interface of the policy, and never moves the card.

A start refuses nothing, because a refusal would take every policy away.

**A known limit.** A policy on a member can name a table that has a route out of a VRF device,
such as `default dev blue`. An IPv6 packet that the policy steers there circles in the router
until its hop limit ends, and nobody receives it. A packet sent with the hop limit 64 passes
63 times, so a host whose packets the policy steers can make the router do that work. This was
observed on Linux 7.4. Two things make the circle:

- The kernel looks up an IPv6 packet that leaves by a VRF device with its mark. So the rule of
  the policy, at 100 to 999, finds the route into `blue` again. For IPv4 the kernel uses no
  mark there, and the packet follows the routes of `blue`.
- The chain `arrival` returns for a VRF device and leaves the mark. By the kind of the device
  it cannot tell this packet from one of a member on its second pass.

Ze refuses a static route, in any table, that names a network instance as its interface. So
two routes can still lead there: one that another program wrote, and a static route out of a
VRF device that somebody made by hand and that no instance names. To join two instances, use
an `interface cross-connect`, where the mark ends on arrival. The same Linux 7.4
`vrf_process_v6_outbound` mark-retention behavior applies to IPv6 `bandMember` (`100..999`)
rules using `then { network-instance <name>; }` when the target table routes out of a VRF
device; default-instance policies (`bandDefault` `10000..19999`, after `l3mdev` `1000` and
`local` `1001`) execute cleanly for both IPv4 and IPv6.
<!-- source: internal/plugins/static/register_interface_use.go -- init -->
<!-- source: internal/core/networkinstance/interface_use.go -- InterfaceUse, instanceDeviceRefusal -->
<!-- test: internal/plugins/policyroute/circle_integration_linux_test.go TestPolicyPacketDoesNotCircleNetNS -->
<!-- test: internal/plugins/static/register_interface_use_test.go TestStaticRouteIntoAnInstance -->

An unchanged commit reads the routing rules and the next-hop routes from the kernel when a
policy has a next hop, to write a lost route again.

### An interface that moves between network instances

<!-- source: internal/plugins/policyroute/hold_state.go -- policyState.hold, release, lift, toHold, holdAgain -->
<!-- source: internal/plugins/policyroute/installer.go -- policyState.goBack, runEnded -->
<!-- source: internal/plugins/policyroute/hold.go -- heldTables, holdChain, wantedPlaces, outOfPlace -->
<!-- source: internal/plugins/policyroute/place_linux.go -- linuxRuleManager.places -->
<!-- source: internal/plugins/policyroute/register_doctor_codes.go -- policyState.checkHeld -->
<!-- test: internal/plugins/policyroute/hold_test.go TestHoldLastsUntilTheMove, TestHoldFailsAndHoldsNothing, TestInstallFailsAfterTheMove, TestHoldStaysWhileTheInterfaceIsAway, TestHeldMemberGetsNoRoute, TestHoldIsForOneInterface, TestNoInstanceReadsNoPlace, TestStartAfterAHold, TestFailedUndoKeepsTheHold, TestFailedUndoOfANewPolicy, TestUndoHoldsWhatIsAway, TestHoldOverAnUncertainTable, TestHoldOutlivesItsReload -->
<!-- test: internal/plugins/policyroute/hold_device_test.go TestHoldDropsOnTheDeviceOfAnotherName, TestPolicyOnTheDeviceOfAMemberRefused, TestSnapshotWhileAnUndoIsOwed, TestRefusedHoldAtTheEndOfARunIsTriedAgain, TestNextReloadForgetsTheMovesOfALostOne, TestCommitRejectedAfterItsSuccess -->
<!-- test: internal/plugins/policyroute/hold_integration_linux_test.go TestPolicyHoldNetNS, TestPolicyHoldKeepsTheDuplicateCheckNetNS -->

While an interface moves, its policy names routes of the place it left or of the one it has
not reached. So the packets the policy steers are dropped until the interface is there. Two
functions do this, and a commit that moves such an interface calls each through an
operation ([below](#the-two-operations-of-a-commit)).

- `hold` runs before the move. In one update of `ze_pr` it puts a rule in front of each
  installed marking rule that can match the interface. The rule has the same matches for that
  interface alone, and jumps to the chain `hold`, which accepts `ff00::/8` and drops the
  rest. Marks, ip rules, routes and the rules of other interfaces stay as they are.
- `apply` runs after the move. It is the ordinary install. Its update of `ze_pr` ends the
  hold, after the new rules and routes are in.

`release` undoes `hold`, and `undo` returns from `apply` to the held table.

A rule is never installed for an interface that the kernel has in another instance, or in one
with another table, than the configuration says. Each install, undo and `release` reads the
places from the kernel and holds what is out of place. A VRF device without Ze's mark counts
as the default instance, and an interface with no device is in no other place. When the read
fails, every interface that a policy steers is held. A router with no named instance reads
nothing.

A route to a next hop over a member that is held or out of place is not written. It would
lead out of the instance. The policies of other interfaces with that next hop drop nothing,
and their packets take the ordinary routes until the route is back.

The holds are part of the installed configuration (`policyInstall.holds`), and `ze_pr` is
always registered in the form they give it (`heldTables`). So a new address in a guard, a
repeated reconcile or a table that is put back does not end a hold.

| What happens | What a packet meets |
|---|---|
| `hold` fails | the old policy. Nothing may move |
| an earlier install is not settled, and `hold` cannot finish it | the old policy. `hold` fails, because the kernel can have the rules of another configuration |
| a filter restore would queue `hold` | the old policy. `hold` registers the old table again and fails, because the drop would come after the move |
| `apply` fails after the move, or is undone | the drop, until the interface is back and `release` ran |
| the kernel does not answer the undo of `apply` | the drop. `release`, and after it each look, goes back to the old configuration first |
| a filter restore queues `apply` | the drop, until the restore ends |
| the interface is not back at `release` | the drop, for that interface alone. The rollback is reported as incomplete |
| the rollback never sends `release` | the drop, until the completion of the reload looks again. When none comes, until the first tick after 10 minutes or the next commit |
| the plugin ends during the reload | the drop, until the first tick after 10 minutes or the next commit that reaches policy routing. The transaction goes on without the plugin and can still move the interface. A new run of the plugin keeps the drop |
| the plugin ends during the reload, after `apply`, and the firewall refuses the drop | the new policy, until the firewall takes the drop. Ze asks again every 5 seconds (`retryHold`), and the check reports it at once |

No tick and no event ends a hold during a reload. `release` ends the reload for policy
routing, also when it fails, because no completion follows a failed inverse. The completion
ends it too. From then on Ze looks again at each event in `repairEvents`, and every 5 seconds
while something is held. The runtime check `doctor-policy-route-held` names the interface,
the policy, both places and the command that ends the hold.

Neither `release` nor the completion comes when the engine rejects a commit and another plugin
fails to go back. The reload then counts as over once it is older than 10 minutes
(`longestReload`): 30 seconds for the apply, three times the sum of all apply budgets for the
undo (6 minutes for a sum of 2), and 90 seconds for each of the restore and the completion. The
next tick looks at the devices and the holds again (`settle`). A drop ends when the interface is
in its place. While it is not, the check names both places and the command.

The next reload forgets which interfaces the earlier one moved, once no undo is owed
(`forgetMoves`). While an undo is owed, `snapshot` answers the configuration it goes back to,
so a second commit that fails does not return to the one that was refused.

An interface that somebody moves by hand after the install gets no drop. Ze looks at the
places at an install, an undo and a `release`, and later only while something is held.

**Known limits.** In three cases the kernel has the new rules while the rollback takes the
interface back, until the firewall takes the held table at a later look:

- The firewall takes the table of `apply`, the answer is lost, and the firewall then refuses
  the old table too.
- The firewall takes the table of `apply`, a later step of the commit fails, and the firewall
  refuses the table of the undo.
- The kernel does not answer the undo of the rules and routes, and the firewall then refuses
  the new hold.

A member can also select another device in the commit. With `os-name` the devices of the old
and the new configuration are both held. With `mac match` only the kernel knows the device,
so the hold is for the one the installed policy matches and the one the name has at that moment.
Nothing is held for a device that a new `mac match` selects. Verify does not compare it with the
interfaces of a policy, and [the install does](#a-policy-that-takes-the-device-of-a-member).

A route written by hand that leads into the device of a network instance is not seen either.

A daemon that dies during a hold leaves the held `ze_pr`, the ip rules and the routes. The
packets stay dropped until the next start, which [installs or removes all of
it](#what-a-stop-leaves-and-the-start-that-follows-it).

#### The two operations of a commit

<!-- source: internal/plugins/policyroute/operation.go -- decomposePolicyOperations, changingInterfaces, policyOperations -->
<!-- source: internal/plugins/policyroute/register.go -- runPolicyRoutePlugin -->
<!-- test: internal/plugins/policyroute/operation_test.go TestPolicyHeldWhileInterfaceChangesInstance, TestPolicyOperationsOnlyForAMove, TestHeldPolicyStaysWhenInterfaceIsNotBack, TestPolicyHoldRefusedDuringRestore, TestPolicyOperationRefused -->
<!-- test: internal/plugins/policyroute/hold_device_test.go TestPolicyOperationsKnowTheDevice -->
<!-- test: internal/component/plugin/server/reload_policyroute_test.go TestReloadHoldsAPolicyAroundTheMoveOfItsInterface -->

The decomposer of `policy/route` compares where the old and the new configuration put each
interface. It has `policy`, `interface` and `network` as further roots, so a commit that
changes one of those alone is planned too. An interface changes when its instance, the table
of the instance or the device it selects differs. When a policy of the old or the new
configuration steers such an interface, or reaches a next hop over it, the plan has two
operations. They carry the whole change of policy routing:

| Operation | Runs | Its undo |
|---|---|---|
| `hold-policy` | `hold`, for the interfaces it names and the devices of each | `release` |
| `install-policy` | `apply` | `undo` |

The decomposer reads the two configurations alone, never the kernel or the running
selectors, because the planner asks twice and needs the same answer. An interface that
`mac match` selects can have any device, so its move has the two operations when any policy
steers.

`hold-policy` comes before the first address goes, and `install-policy` after the interfaces
and addresses are in place and the firewall has its section. The phases of the planner give
this order, because both operations have a resource kind of their own: one destroys it and
the other changes it. No rule of the engine or of the interface component names the plugin
([a change of the network instances](../config/apply-ordering.md#a-change-of-the-network-instances)).

A failed operation leaves nothing to undo. A failed `hold-policy` also ends the reload for
policy routing. The plugin keeps both undos until the completion, because a later step can
still fail.

A commit that moves no such interface has neither operation, on a router with or without an
instance. Policy routing then applies its section in one step.

### What a stop leaves, and the start that follows it

<!-- source: internal/plugins/policyroute/installer.go -- policyState.stop, withdraw -->
<!-- source: internal/plugins/policyroute/rules_linux.go -- linuxRuleManager.held, dumpAutoTables, policyIPRule -->
<!-- source: internal/plugins/policyroute/left.go -- policyState.removeLeftAtStart, lookForLeft -->
<!-- source: internal/plugins/policyroute/table_linux.go -- linuxRuleManager.policyTableHeld, deletePolicyTable -->
<!-- test: internal/plugins/policyroute/left_test.go TestLeftPolicyRemovedAtStart, TestPolicyRouteTestsHaveOwnNamespace -->
<!-- test: internal/plugins/policyroute/left_integration_linux_test.go TestLeftPolicyNetNS -->
<!-- test: internal/plugins/policyroute/rules_integration_linux_test.go TestFirstInstallMovesFromWhatAnEarlierRunLeft -->

A daemon stop withdraws the `ze_pr` table, the ip rules and the auto routes,
unless `firewall { flush-on-shutdown false; }` makes ze a one-shot provisioner
(`firewall.FlushOnShutdownEnabled`): then all three stay. A reload that removes
the plugin says so with a `bye` whose reason is `removed`, and always withdraws.

The first install of a process therefore can meet the rules of an earlier one,
after a one-shot stop or a crash. `held` lists the rules that are exactly what
`encodeIPRule` builds for a mark in the reserved range, and the default routes with
the protocol number of policy routing in the auto tables. The install takes none of
their numbers and moves from them as it moves from an earlier commit, so the earlier
policy steers until the new one does. A rule with a mark in that range and any other
selector belongs to somebody else and is left alone. When a crash during an install
left so much that no number is free, the install removes it all first.

A start with no policy has no install. The boot effect of the plugin
(`registry.Registration.BootEffect`) removes what is left: the table `ze_pr`, then the
rules, then the routes. It runs once at a start of the daemon, after the plugins have
configured, whether or not policy-routes is loaded, and does nothing while a policy is
installed. It talks to nftables itself. The table registry would load a firewall
backend that nobody closes, and with the VPP firewall it would change VPP and leave the
kernel table.

It logs one warning with the code `doctor-policy-route-left` that names what went.
Another Ze that still runs in the same network namespace loses its policy routing that
way, and the warning says so. A delete that fails stops nothing. The runtime check of
the same code looks again at each `ze show doctor`, and names what is still there with
the reason and the command that deletes it. A process with no right to read nftables
cannot see the table: the log says that once, and the check stays silent.

Functional tests that install a policy therefore declare `option=netns-link`, which
gives each one a network namespace of its own.

The option is read in process, like the table registry, so policy-routes
declares `RunsInProcessOnly`: config validation refuses `process separate;` for
it, and `ze plugin policy-routes` says why it stops.
<!-- source: internal/plugins/policyroute/register.go -- init -->
<!-- test: internal/plugins/policyroute/register_process_test.go TestPolicyRoutesRunsInProcessOnly -->

### Reserved ranges by construction

<!-- source: internal/plugins/policyroute/marks.go -- fwmarkBase, autoTableBase, autoTableMax -->

The fwmark range is `0x50000` to `0x5FFFF`. The auto table range is 2000 to 2999.
Policies that name the same next hop share its table
([allocation](#a-reinstall-changes-only-what-changed)).

Ze reserves three table ranges: VRF tables (1000 to 1999, one for each network
instance, with the number the operator gives it), policy-routing auto tables (2000 to 2999) and the IKE engine's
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

`internal/core/iprule` also declares two ranges of packet marks: the one above
(`PolicyRouteMarks`) and that of the MPLS bypass, `0x5a000000` to `0x5a00ffff`
(`MPLSContextMarks`). `iprule.ReservedMark` answers the range that a value under
a mask can match. A mask that reads low bits only, such as `0x1/0xff`, matches a
mark of each range. The firewall asks it about each `mark-set` of its config with
the kernel backend, and refuses one that can give a packet such a mark. An operator
rule gets the same test on its mark and mask. So does the `fwmark` of a WireGuard
interface, which is a whole mark: the kernel looks up the encapsulated packets of
the tunnel by it.
<!-- source: internal/component/iface/wireguard_mark.go -- checkWireguardMark -->
<!-- source: internal/plugins/routingtable/rule_ranges.go -- checkOperatorMark -->
<!-- source: internal/component/firewall/validate_mark.go -- refuseZeMarkSets -->
<!-- source: internal/core/iprule/marks.go -- MarkRange.Matches, ZeMarkRanges, ReservedMark -->
<!-- test: internal/core/iprule/marks_test.go TestReservedMark, TestMarkRangeMatchesAgreesWithEveryMark -->

### One table of rule priorities

`iprule.RuleLayout` gives the priorities of every rule on a router, lowest
first. The kernel reads the rules in that order.

| Priority | Rule |
|----------|------|
| 0, or 1001 with a named network instance | the local table |
| 100 to 999 | policy routing for the interfaces of named instances |
| 1000 | l3mdev: a packet of an instance goes to the table of that instance |
| 1010, 1011 | the MPLS selector and its guard |
| 1100 to 9999 | operator rules |
| 10000 to 19999 | policy routing for the default instance |
| 20000 to 32765, not 30000 | operator rules |
| 30000 | the IPsec source guard |
| 32766, 32767 | the main and default tables of the kernel |

The layout is the same on every router, with a named instance and without, and every
owner takes its priorities from it. The kernel backend of the interface component moves
the local rule and makes the device of each instance (`iface.InstanceBackend`), when a
config names one.
<!-- source: internal/core/iprule/priorities.go -- RuleLayout, OperatorPriority -->
<!-- test: internal/core/iprule/priorities_test.go TestRuleLayout, TestOperatorPriorityIsTheOperatorRows -->

`iprule.L3mdev` and `iprule.Local` add and delete the l3mdev and local rules. At
priority 1000 and 0 they carry the protocol the kernel gives its own rules, so
an add beside the kernel's rule makes no second one. `netlink.RuleList` drops
the l3mdev attribute, and a rule with it reads as a rule with no table.
`iprule.List` reads the kernel's answer itself and keeps the attribute and the
action. It asks again when the rules changed during the read (`nldump.Complete`),
up to four times.

`L3mdev.Is` and `Local.Is` tell whether a listed rule is one of these: the same
priority, table and action, and no selector. The protocol does not count, because a rule
another program added does the same. A rule with an attribute the listing does not know
is never one of them, since that attribute can be a selector.

Another program can add the same rule. What Ze then does depends on the place:

| Place | A rule of another program that does the same |
|---|---|
| local, 0 | counts as the rule: Ze adds no second one, and deletes it when the local rule moves |
| local, 1001 | does not count: Ze adds its own beside it, and deletes only its own |
| l3mdev, 1000 | stays: a delete takes only the one with the protocol `kernel` |

At 1001 that program can take its rule away at any time. If Ze had none of its own there,
the router would no longer find its own addresses.

The kernel compares the protocol in both directions (`net/core/fib_rules.c`, Linux 6.12).
An add with `NLM_F_EXCL` is refused only when an installed rule is equal in every field,
the protocol among them (`rule_exists`), so two equal rules of two protocols stand side by
side. A delete takes the first rule that fits, and skips each field the request leaves out
(`rule_find`), so a request that names the protocol of Ze passes the rule of another
program and takes Ze's behind it.

A delete says what a rule has and never what it lacks. The kernel would thus take a rule
with a selector that fits too and stands in front. `InstanceBackend.DeleteInstanceRule`
looks for one in the list before its first delete, and then deletes nothing. At 0 and 1000
the call fails, and its error ends with the exact `ip rule del` command for the rule in
front. At 1001 Ze's rule stays, which changes no lookup, and one
information line in the log has the command.

The caller adds the local rule in its new place before it deletes the one in the old place.
`DeleteInstanceRule` refuses to delete a local rule while the other place has none.

`iprule.Route` has a `Metric`. `iprule.UnreachableDefaultMetric` (4278198272) is that of
the unreachable default route in the table of an instance. It ends a lookup that would
go on to the main table, and any other default route of the table wins over it.
<!-- source: internal/core/iprule/instance_linux.go -- L3mdev.Is, Local.Is -->
<!-- source: internal/plugins/iface/netlink/instance_rules_linux.go -- AddInstanceRule, DeleteInstanceRule, ownRules, requireOtherLocalRule -->
<!-- source: internal/core/iprule/instance_linux.go -- Local.DeleteFits, L3mdev.DeleteFits -->
<!-- source: internal/core/iprule/command_linux.go -- DeleteCommand -->
<!-- source: internal/core/iprule/iprule.go -- Route, UnreachableDefaultMetric -->
<!-- test: internal/plugins/iface/netlink/instance_rules_linux_test.go TestInstanceRulesNetNS, TestRulesOfADelete -->
<!-- test: internal/core/iprule/instance_linux_test.go TestDeleteFits, TestDeleteKeepsTheRuleOfAnotherProgram -->
<!-- test: internal/core/iprule/command_linux_test.go TestDeleteCommand -->
<!-- test: internal/core/iprule/iprule_linux_test.go TestRouteMetricEncoding -->
<!-- source: internal/core/iprule/instance_linux.go -- L3mdev.request, Local.Rule -->
<!-- source: internal/core/iprule/list_linux.go -- List, decodeRule -->
<!-- source: internal/core/nldump/nldump_linux.go -- Complete -->
<!-- test: internal/core/iprule/instance_linux_test.go TestL3mdevRuleRoundTrip, TestL3mdevRuleInTheKernel, TestLocalRuleMovesInTheKernel -->

### Explicit disposition and routing target per rule

Every rule MUST state one explicit disposition (`accept`, `drop`, or `continue`):

- `accept`: ends `ze_pr` chain evaluation for matching packets (`firewall.Accept{}`). Alone, the packet takes no fwmark and routes via `main`; paired with `table` or `next-hop`, Ze sets the fwmark and ends `ze_pr` evaluation (`[SetTCPMSS?, SetMark, Accept]`, first-match-wins). On a member-guarded or member-excluding rule (`guardChain` / `memberChain`), `tail` (`[SetMark, Accept]`) moves into the guard chain so packets returning unmarked (router-destined or member traffic) still reach later `ze_pr` rules while marked packets terminate `ze_pr`.
- `drop`: emits `firewall.Drop{}` and cannot combine with `table`, `next-hop`, or `tcp-mss`.
- `continue`: applies any `tcp-mss` or `table`/`next-hop` fwmark and falls through to later rules in `ze_pr`.

Conflicting dispositions, conflicting routing targets (`table` + `next-hop`), `drop` paired with a target or `tcp-mss`, and missing dispositions are refused at parse time (`parsePolicyAction` in `internal/plugins/policyroute/config.go`).

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Every `policy route` rule must declare an explicit disposition (`accept`, `drop`, or `continue`), separating rule termination (`accept`, `continue`) from optional routing targets (`table`, `next-hop`) and fixing `buildActions` so `accept` emits `firewall.Accept{}` after marking. | Leaving rule disposition implicit after `table`, `next-hop`, or `tcp-mss`, or silently continuing after a steering rule that did not ask for `continue`. | plan/post-release/features/spec-sdwan-0-umbrella.md | 2026-12-27 |
| Thomas: "then remove order from policy route once insert is done". The approved reading: the rules of a `policy route` run in the order they are written, as firewall terms do, and `insert` moves one. | An `order` leaf on a rule, a sort of the rules by number or by name, or an order that Ze makes up when none is delivered. | d0247cf8dc | 2026-12-27 |

## The registry pattern this reinforces

`firewall.RegisterTables("policy-routes", tables)` followed by
`firewall.Reconcile()` is how a non-firewall plugin contributes nftables tables. A plugin
that changes nothing after its tables can call `firewall.ApplyAll()`, which is the same
without the answer.
The registry merges every owner's tables, so no `Apply` deletes another owner's
work.

## Related

### Standalone mark-based routing rules (`routing { rule <name> }`)

When an operator marks packets in firewall rules (such as transparent proxy
interception) and wants a kernel `ip rule` targeting a named routing table
without configuring `policy route` or pulling in the `policy-routes` plugin,
the `routing-table` plugin owns `routing { rule <name> }` entries under the
top-level `routing` root and the `show routing rule` command.

Each rule declares `priority` (in one of the operator rows of the table above, and
unique within its address family), `family` (`ipv4` or
`ipv6`), non-zero `mark` (refused when, under its mask, it can match a mark of
`iprule.ZeMarkRanges`), optional `mark-mask` (defaulting to `0xffffffff`,
refusing explicit `0` and disjoint `(mark & mark-mask) == 0` which would match
unmarked packets under Linux `fib_rule_match`), optional `input-interface`
(`1..15` chars, and not the name of a network instance, because the table of the
instance ends each lookup at 1000), and `table` (`ze:reference "routing-table"`, verified against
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
