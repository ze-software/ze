# Policy Routing

Ze supports policy-based routing (PBR) to steer traffic through alternate
routing tables or next-hops based on L3/L4 match criteria. This is used
for content filtering (Surfprotect), split tunneling, and traffic
engineering scenarios where destination-based routing is insufficient.

Before upgrading, rename the match block in each policy routing rule from
`from` to `when` in saved configurations and automation, including `set`
commands. Keep the conditions and the `then` block intact. Ze rejects the old
keyword. Removing the conditions would create a catch-all within the same scope.

Under the hood, ze uses nftables packet marking with kernel ip rules.
Each matching packet gets an fwmark; a kernel ip rule maps that mark to
the target routing table.

Because policy routing programs Linux kernel `ip rule` entries and nftables
marks only, configuring `policy route` under `interface backend vpp` is refused
at `ze config validate`, commit, reload, and daemon start (and reported by
`ze doctor` under `doctor-dataplane-mismatch`), with the fix
`set interface backend kernel`. A refused policy route or an invalid group
reference inside one policy route is never left out at startup: Ze runs the
earlier configuration recorded on this router under `doctor-config-rescue`
instead, or exits 1 when no earlier accepted version can run. See
[Features by Data Plane](../dataplane-features/index.md).
<!-- source: internal/component/config/dataplane_verdict.go -- evaluateDataPlaneVerdict -->

## Configuration

Policy routing lives in the `route` list of the top-level `policy` block.
The same `policy` block holds named `statement` entries and the data they
match, such as a `prefix-list`. A filter chain can name a statement.
It cannot name a prefix list or a `policy route` entry directly.
See [BGP Policy](../bgp-policy/index.md) for the filters.
<!-- source: internal/plugins/policyroute/yang/ze-policyroute-conf.yang -- augment /policy:policy -->
<!-- source: internal/component/policy/registry.go -- BuildRegistry, ValidateName -->

An address or port match can reference a policy group with `@name` (see
[Firewall Guide](../firewall/index.md#policy-groups-and-generated-kernel-sets) for group
syntax). `source-address` and `destination-address` are ordered leaf-lists of
`policy:address-member` that accept canonical CIDR prefixes, bare host
addresses (normalized to `/32` or `/128`), `@<name>` references to
`policy address-group`, mixed lists combining literals and groups (including
defined empty standby groups beside other members), or the lone keyword `none`
to match nobody. `source-port` and `destination-port` stay scalar leaves of
`policy:port-member` that accept a port, range, comma-separated list, or
`@<name>` referencing a `policy port-group`.

The prefixes and hosts you write in one list must be all IPv4 or all IPv6. Ze refuses
`source-address [ 192.0.2.0/24 2001:db8::/32 ]` at commit and in `ze config validate`. To
match both families in one rule, put the prefixes in a `policy address-group` and write
`source-address @<name>`. You can also write one rule for each family.
<!-- source: internal/component/firewall/address_list.go -- ParseAddressList, refuseMixedAddressFamily -->
<!-- source: internal/component/firewall/policy_group.go -- ResolveAddressLeaf -->
<!-- test: internal/plugins/policyroute/groups_test.go TestPolicyMixedLiteralFamiliesRefused, TestPolicyRouteGroupSets -->

Because nftables resolves a set only inside its own table, Ze builds the
referenced group sets (`pg4_<name>`, `pg6_<name>`, `pgp_<name>`,
`pgh_<sha256-hex>`, and `pg4__empty`/`pg6__empty`) directly inside the
policy-routing table `ze_pr`, deduplicated across all policy routes, and
`show firewall ruleset | limit name pr` lists them. A rule whose address match
resolves to both IPv4 and IPv6 emits adjacent rules per family in `ze_pr`
(`<policy>-<rule>` for IPv4 and `<policy>-<rule>_v6` for IPv6) and installs
matching IPv4 and IPv6 `ip rule` entries. A commit that changes either `policy`
group definitions or `policy route` re-resolves every policy route from the
same transaction, so editing a referenced group updates `ze_pr` automatically.
<!-- source: internal/plugins/policyroute/sets.go -- policyLookupFromSections, parsePolicySections, verifyPolicySections, resolvePolicyGroups, resolvePolicyRuleMatch -->
<!-- source: internal/plugins/policyroute/translate.go -- referencedSets, translatePolicy, ruleIPRuleFamilies -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerMatchInSet -->
<!-- source: test/policy/policy-set-reference.ci -- policy route group sets programmed in ze_pr and updated on group-only reload -->

A commit whose resolved policies come out the same as the installed ones
re-applies nothing: a commit that changes only a policy group no policy route
names, or leaves a referenced group's resolved membership unchanged, leaves
`ze_pr`, the ip rules and the routes alone. When the policies did change, Ze
installs the new ip rules and routes, then changes `ze_pr`, then removes the old
rules and routes, and leaves identical ones in place. A table or next hop that the
old and the new policies both use keeps its mark and its automatic table number.
If installation fails, Ze reports the error, and the previous policies stay in
force.
<!-- source: internal/plugins/policyroute/rules_diff.go -- policiesUnchanged, replaceRules -->
<!-- source: internal/plugins/policyroute/installer.go -- policyState.apply -->
<!-- source: internal/plugins/policyroute/marks.go -- newAllocatorOver -->

The commit is refused, naming the leaf and the group with a repair command,
when no policy group of the expected kind exists under that name, when a group
of a different kind holds that name (for example, naming a `port-group` on
`source-address`), when an address list references only empty groups or a
scalar port leaf references an empty port group, or when a group's families do
not match the rule's other address match or `next-hop` target family. Policy
route leaves are commit-only: groups populated from external runtime sources
are refused at commit.
<!-- source: test/parse/policy-route-set-reference.ci -- policy route @address-group and @port-group validation and type refusals -->

```ze
policy {
    address-group bypass {
        cidr [ 192.0.2.10 192.0.2.20 ];
    }
    port-group web {
        port [ 80 443 ];
    }
    route surfprotect {
        interface "ppp*";

        rule bypass-dst {
            when {
                destination-address @bypass;
                destination-port @web;
                protocol tcp;
            }
            then {
                accept;
            }
        }
        rule bypass-src {
            when {
                destination-port @web;
                protocol tcp;
                source-address 198.51.100.80/29;
            }
            then {
                accept;
            }
        }
        rule block-quic {
            when {
                destination-address 0.0.0.0/0;
                destination-port 80,443;
                protocol udp;
            }
            then {
                drop;
            }
        }
        rule surfprotect-syn {
            when {
                destination-address 0.0.0.0/0;
                destination-port 80,443;
                protocol tcp;
                tcp-flags syn;
            }
            then {
                table 100;
                tcp-mss 1436;
                accept;
            }
        }
        rule surfprotect-tcp {
            when {
                destination-address 0.0.0.0/0;
                destination-port 80,443;
                protocol tcp;
            }
            then {
                table 100;
                accept;
            }
        }
    }
}
```

Table 100 must be populated separately via static routes. Define a named
routing table mapping to kernel table ID 100 and add the route inside its
nested `static` block:

```ze
routing {
    table pbr {
        id 100
        static {
            route 0.0.0.0/0 {
                next { interface tun100 { } }
            }
        }
    }
}
```

## Interface binding

Each policy route binds to one or more ingress interfaces. The list is an
OR: the policy matches a packet that arrives on any one of the named
interfaces. A trailing `*` enables wildcard matching (e.g., `ppp*`
matches every PPP session interface, which is how the kernel names Ze's
L2TP LNS sessions), and each entry keeps its own wildcard state, so one
list mixes `office` and `ppp*`. A VyOS `l2tp*` match converts to `ppp*`.

Write the name that the interface has in your configuration. If `ethernet wan` has a
`mac match` or an `os-name`, a policy on `wan` takes the packets of that device, and a policy on
`wan.100` those of its VLAN 100. `ze show policy routes` answers `wan`.

If no card fits the selector yet, the policy takes no packet of that interface. It starts to
work within 5 seconds after the card comes, with no commit.

A pattern is different: the kernel compares it with the names of its own devices. `eth*`
matches a card that Linux calls `eth0` even if you call it `wan`, and `wan*` does not.
<!-- source: internal/plugins/policyroute/device.go -- bindDevices, policyState.rebind -->
<!-- test: internal/plugins/policyroute/device_test.go TestPolicyMatchesTheDeviceOfItsInterface, TestPolicyFollowsItsInterfaceToAnotherDevice -->

The names of a policy and of each of its rules have at most 247 bytes together, and a few
bytes less when the policy names several interfaces. Ze refuses longer names at commit and
says how many bytes fit, because the kernel takes no longer name for an nftables rule.
<!-- source: internal/plugins/policyroute/hold.go -- checkRuleNames -->

To match every ingress interface, omit `interface`. A bare `*` reaches
the nftables backend as an empty interface name and prevents the shared
firewall ruleset from being applied.
<!-- source: internal/plugins/policyroute/config.go -- parseIfaceSpec -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerIfaceMatch -->

Here `office` is a card that you declare under `interface`:

```ze
policy {
    route example {
        interface "ppp*";
        interface office;
        rule bypass-dns {
            when {
                protocol udp;
                destination-port 53;
            }
            then { accept; }
        }
        rule steer-web {
            when {
                protocol tcp;
                destination-port 80,443;
            }
            then {
                table 100;
                accept;
            }
        }
    }
}
```
<!-- source: internal/plugins/policyroute/yang/ze-policyroute-conf.yang -- route interface, rule when and then -->

Ze installs one nftables rule for each named interface, for each rule of
the policy, with the interface match first. Two interfaces and two rules
therefore install four nftables rules. nftables ANDs the matches inside
one rule, so separate rules are the only way to write the alternative.

`show firewall ruleset` reports each of those rules as its own counter
row. The row is named `<policy>-<rule>` when the policy names one
interface. It is named `<policy>-<rule>-<N>` when the policy names
several, where N is the interface's position in the list, counted from
1. A multi-interface policy therefore gets one row for each interface,
and each row names the rule the traffic can take, rather than one merged
row for the whole policy.

The packet and byte counts in those rows are per interface. The kernel firewall
backend puts the counter after the rule's matches, so each row counts
the packets that arrived on the interface the row names. An interface
that carries nothing reads zero while its siblings climb.

A policy that names no interface matches every ingress interface.

The rules run in [the order you write them](#rule-ordering). The nftables rules
of one policy rule stay together, in the order the interfaces are
listed.
<!-- source: internal/plugins/policyroute/translate.go -- ruleTerms, termName -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- addChainRules, mergeRuleCounters -->

### Interfaces of a network instance

A policy also works on an interface of a [network instance](../network-instances/index.md).
As soon as an instance lists an interface, Ze checks every policy of the router that has a
rule with `table`, `next-hop`, or `network-instance`:

- The policy must name its interfaces. Ze refuses a policy with no `interface`, and a
  pattern such as `eth*` that matches an interface or the device of an instance. Delete
  the pattern, then set each interface by its name.
- Neither a pattern nor a name may match the device that `os-name` gives an interface of the
  instance. If interface `wan` selects the card that Linux calls `eth0`, set `wan` and not `eth0`. The same holds
  for the device that `mac match` finds.
- The policy must not name the device of the instance, which has the name of the instance.
  Every packet of the instance passes that device.
- A `next-hop` rule serves one instance. Write one policy for each instance.

Rules with `accept`, `drop` or only `tcp-mss` have no such limit.

With `mac match` the card can come after the commit. If the pattern or the device name in
another policy then fits the card, Ze leaves its packets out of that policy, and your policy on
`wan` works. `ze show doctor` reports `doctor-policy-route-member` with the policy, the
interface and the change to make. For a policy `lan` on `eth*` that is `delete policy route lan
interface eth*`, then `set policy route lan interface wan`. Later commits pass while the finding
is there.
<!-- source: internal/plugins/policyroute/placement.go -- takenMembers -->
<!-- source: internal/plugins/policyroute/register_doctor_codes.go -- policyState.checkMembers -->

A packet for an address of the router itself is not steered, whatever the rule matches:
Ze leaves out the addresses of the instance, their broadcast addresses and IPv6
multicast. Ze follows address changes with no commit. If it cannot,
`ze show doctor` reports `doctor-policy-route-guard-addresses` with the reason. Ze tries
again every 5 seconds, so the finding goes by itself once the cause is gone. If it stays,
compare the addresses of the instance with the sets `member4_<instance>` and
`member6_<instance>` of `ze_pr` in `ze show firewall ruleset`.
<!-- source: internal/plugins/policyroute/placement.go -- checkNamedInterfaces, instanceOf -->
<!-- source: internal/plugins/policyroute/guard.go -- guardChain, guardSets -->
<!-- source: internal/plugins/policyroute/register_doctor_codes.go -- policyState.checkGuards -->

If the kernel has an interface in another instance than your configuration says when Ze
installs the policy, Ze drops the packets of that interface that a `table`, `next-hop`, or
`network-instance` rule matches. The policy would send them by the wrong routes. An interface that you move by hand
after that gets no drop. `ze show doctor` reports `doctor-policy-route-held` with the
interface, the policy, both instances and what to do, for example
`ip link set dev eth1 nomaster`. There, `eth1` is the Linux name of the card. The drop ends by itself within 5 seconds once the interface
is in its place, with no commit. If a commit did not end, Ze looks again 10 minutes after it
began. The next commit of a policy route can end the drop sooner.
<!-- source: internal/plugins/policyroute/register_doctor_codes.go -- policyState.checkHeld -->

### A commit that moves an interface

A commit moves an interface when it changes its network instance, or the table of that
instance. If a `table`, `next-hop`, or `network-instance` rule matches packets of the interface, Ze drops those
packets from before the move until the new policy is installed. The rule would otherwise send
them by the routes of the wrong instance.

- The drop has the same match as the rule. With `protocol tcp` and `destination-port 443`,
  only that traffic is lost.
- A rule with a broad match drops nearly everything that arrives on the interface, also the
  packets for the router itself. An SSH session through it stops, a BFD session over it goes
  down, and the router finds no new IPv6 neighbor there. ARP and IPv6 multicast still pass.
- The drop lasts as long as the commit. If the commit fails, it lasts until the interface is
  back in its place, and then the old policy works again.
- A policy on another interface drops nothing. If its next hop is behind the interface that
  moves, or behind a VLAN unit that stops with it, its packets follow the ordinary routes of
  their own instance until the interface is up and Ze has written the route again.

`request data restore path <file> config` cannot move such an interface when the file also
holds saved filter inputs, such as the prefix list of an IRR filter, and changes the firewall
or the policies. Ze refuses it before anything moves. Commit the change of network instance
first, and then restore.

If policy routing stops during such a commit and Ze cannot drop the packets,
`doctor-policy-route-held` reports it at once with the reason. Ze tries again every 5 seconds.

If the commit gives an interface a new `mac match`, Ze does not know the new device before
the move, so it drops nothing for that device. Ze checks the device against your policies when
it installs them, and refuses the commit if a policy of the default instance takes it.
<!-- source: internal/plugins/policyroute/hold.go -- heldTables, holdTerms, holdChain -->
<!-- source: internal/plugins/policyroute/hold_state.go -- policyState.hold, policyState.release, holdQueued -->
<!-- source: internal/plugins/policyroute/operation.go -- decomposePolicyOperations, policyOperations -->
<!-- test: internal/plugins/policyroute/operation_test.go TestHeldPolicyStaysWhenInterfaceIsNotBack, TestPolicyHoldRefusedDuringRestore -->

## Match criteria (when block)

| Keyword | Description | Example |
|---------|-------------|---------|
| `source-address` | Ordered leaf-list of IP prefixes, bare hosts, `@name` `policy address-group` references, or lone `none` | `10.0.0.0/8`, `[ @allowed-src 192.0.2.1 ]` |
| `destination-address` | Ordered leaf-list of IP prefixes, bare hosts, `@name` `policy address-group` references, or lone `none` | `0.0.0.0/0`, `@bypass` |
| `source-port` | Source port, range, comma-list, or `@name` referencing a `policy port-group` | `1024-65535`, `@ephemeral` |
| `destination-port` | Destination port, range, comma-list, or `@name` referencing a `policy port-group` | `80,443`, `@web` |
| `protocol` | L4 protocol name | `tcp`, `udp`, `icmp`, `icmpv6`, `gre`, `esp`, `ah`, `ospf`, `vrrp`, `sctp` |
| `tcp-flags` | TCP flags with an optional mask | `syn`, `syn,ack`, `syn/syn,rst`, `none/syn,rst` |

`protocol` takes one of the ten names the firewall backends can program, listed
with their IANA numbers in the firewall guide. A different spelling is refused
at commit, naming the leaf and the accepted values. Before this check existed
the commit succeeded and the rule failed later, inside the firewall reconcile,
where the failure was not local to the rule that caused it.

Group references (`@name`) resolve directly against static `cidr`
`policy address-group` and `policy port-group` definitions in the `policy`
config section. Policy routes read members only from the committed
configuration and do not follow live refreshes, so referencing a `url`- or
`dns`-sourced `policy address-group` is refused at commit and in
`ze config validate`, naming the group, the leaf, why it cannot be used, and
the fix (name a group with `cidr` members or remove the reference).
<!-- source: internal/component/policy/address_group.go -- addressGroupReference -->

Use the same TCP flags as in a firewall rule. For example, `syn` requires SYN
and ignores the other flags. `syn/syn,rst` also requires RST to be clear.
`none/syn,rst` requires both SYN and RST to be clear. The available flags are
`fin`, `syn`, `rst`, `psh`, `ack` and `urg`.
<!-- source: internal/plugins/policyroute/yang/ze-policyroute-conf.yang -- leaf-list source-address, destination-address, uses fw:transport-match -->
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- grouping transport-match, typedef tcp-flags -->
<!-- source: internal/component/firewall/config.go -- ParseTCPFlags, parseMaskedTCPFlags -->
<!-- source: internal/plugins/policyroute/config.go -- parsePolicyMatch -->
<!-- source: test/firewall/policy-route-address-group.ci -- policy route source-address and destination-port policy group sets and packet routing -->
<!-- source: test/firewall/policy-route-mixed-group.ci -- policy route mixed address-group and literal leaf-list routing -->

## Actions (then block)

| Keyword | Role | Description |
|---------|------|-------------|
| `accept` | disposition | Stop evaluating later `policy route` rules after applying any `table`, `next-hop`, or `tcp-mss` (or route normally via `main` if used alone) |
| `drop` | disposition | Drop matching packets at prerouting (cannot combine with `table`, `next-hop`, or `tcp-mss`) |
| `continue` | disposition | Apply any `table`, `next-hop`, or `tcp-mss` and keep evaluating later rules in `ze_pr` |
| `table N` | target | Route via kernel table N (user must populate the table; pair with `accept` or `continue`) |
| `next-hop IP` | target | Route via the specified next-hop (table auto-managed; pair with `accept` or `continue`) |
| `network-instance NAME` | target | Steer matching packets into the named network instance's routing table (`default` or a configured instance; pair with `accept` or `continue`) |
| `tcp-mss N` | modifier | Clamp TCP MSS to at most N bytes (combine with `accept` or `continue`, with or without `table`, `next-hop`, or `network-instance`) |

Every rule MUST end with exactly one disposition (`accept`, `drop`, or
`continue`). At most one routing target (`table`, `next-hop`, or
`network-instance`) may accompany `accept` or `continue`. Missing
dispositions, conflicting dispositions or targets, and `drop` paired with
`table`, `next-hop`, `network-instance`, or `tcp-mss` are refused at commit.

`tcp-mss N` is an upper bound, never a value written over the one a host
offered. A SYN that offers a larger MSS leaves with N, one that offers N or less
leaves unchanged, and a SYN with no MSS option gains none. Only a SYN carries
the option, so match `tcp-flags syn`. RFC 6691 Section 2 sets N as the path MTU
minus the fixed IP and TCP headers: 40 bytes for IPv4 and 60 for IPv6, so a
1492-byte PPPoE link takes 1452 for IPv4 and 1432 for IPv6, and the example
above, 1436, fits a 1476-byte GRE tunnel.
<!-- source: internal/plugins/policyroute/translate.go -- buildActions -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerSetTCPMSS -->

### table action

`then { table 100; accept; }` internally allocates an fwmark from the reserved
range 0x50000-0x5FFFF, adds a `SetMark` action plus `accept` to the nftables
rule (use `continue;` instead of `accept;` to evaluate later rules after
marking), and creates a kernel ip rule mapping that fwmark to table 100. The
user must populate table 100 (e.g., via static routes).

### next-hop action

`then { next-hop 10.0.0.1; accept; }` works like `table` but also auto-manages
the kernel routing table. Ze allocates a table from range 2000-2999,
adds a default route via the specified next-hop, and creates the fwmark
and ip rule. Multiple rules targeting the same next-hop share a single
auto-allocated table. The table and routes are cleaned up on config
reload or shutdown. The next hop is an IPv4 address: Ze refuses an IPv6 one.
<!-- source: internal/plugins/policyroute/config.go -- parsePolicyAction -->

A configuration can name at most 500 different next hops, because a commit needs
the tables of the old and the new policies at once. Ze refuses the commit above
that. Use fewer next hops, or send some rules to a table with
`then { table 100; accept; }`.
<!-- source: internal/plugins/policyroute/marks.go -- nextHopsMax, checkLimits -->

A next hop can be behind an interface that is down, missing or without its
address. When the next hop is in an IPv4 prefix that the `interface` block
configures, Ze accepts the commit, and the packets of the rule take the ordinary
routes for that time. Ze writes the route when the interface is up with its
address, also after a later loss of the link, with no commit. Until then
`ze show doctor` reports `doctor-policy-route-next-hop` and names the next hop and
the interface. Ze follows interfaces only when the configuration has an `interface`
block. Ze refuses a commit whose next hop it cannot reach for any other reason.
<!-- source: internal/plugins/policyroute/installer.go -- installWriter.owe, policyState.repair -->
<!-- source: internal/plugins/policyroute/register_doctor_codes.go -- policyState.checkNextHopRoutes -->

On an interface of a network instance, Ze reaches the next hop only through an interface
of that instance: the one whose configured IPv4 prefix holds the next hop. With several,
the longest prefix wins, then the first name. Ze refuses the commit when no prefix of the
instance holds the next hop, or when the next hop is an address of the router. The same
next hop in two instances counts as two.
<!-- source: internal/plugins/policyroute/placement.go -- memberTo -->

### network-instance action

`then { network-instance <name>; accept; }` (or `continue;`) steers matching
packets directly into the routing table of `default` (kernel table `254`) or
a configured [network instance](../network-instances/index.md) (kernel table
`1000-1999`). Like `table`, it allocates an fwmark from `0x50000-0x5FFFF` and
installs `ip rule` entries pointing straight to the target instance's kernel
table. It allocates no table in `2000-2999` and installs no static default
route.
<!-- source: internal/plugins/policyroute/placement.go -- placePolicies, resolveNetworkInstanceTable -->
<!-- source: internal/plugins/policyroute/translate.go -- destinationOf, buildActions -->
<!-- test: internal/plugins/policyroute/network_instance_test.go TestPolicyRouteNetworkInstance -->

When `when` omits `source-address` and `destination-address`, Ze installs both
IPv4 and IPv6 `ip rule` entries so dual-stack traffic reaches the target
instance's table. When `when` includes address filters, Ze installs `ip rule`
entries only for the surviving address families. Unknown network instance
names are refused at commit and in `ze config validate`, even when the router
has no member interfaces assigned.
<!-- source: internal/plugins/policyroute/translate.go -- ruleIPRuleFamilies -->
<!-- source: internal/plugins/policyroute/placement.go -- resolveNetworkInstanceTable -->

When a policy binds to an interface of a named network instance (`bandMember`
priorities `100-999`), the rule carries the same `member4_`/`member6_` return
guards as `table`. Note that Linux retains the `fwmark` when forwarding IPv6
packets outbound through a VRF device (`vrf_process_v6_outbound`): an IPv6
member-interface rule whose target table routes out of a VRF device circles
until its hop limit expires. Policies on default-instance interfaces
(`bandDefault` priorities `10000-19999`, after `l3mdev` at `1000` and `local`
at `1001`) steer both IPv4 and IPv6 traffic into a named instance cleanly.
<!-- source: internal/plugins/policyroute/marks.go -- bandMember, bandDefault -->
<!-- source: internal/plugins/policyroute/guard.go -- guardChain, guardSets -->

Policy routing programs Linux kernel `ip rule` entries and nftables marks only,
so `policy route` rules using `network-instance` are refused under
`interface { backend vpp; }`.
<!-- source: internal/plugins/policyroute/register.go -- init, DataPlaneFeatures -->

### What stays after a stop or a crash

A crash leaves the nftables table, the ip rules and the routes in the kernel, and so
does a shutdown with `firewall { flush-on-shutdown false; }`
([Clean-shutdown teardown](../firewall/index.md#clean-shutdown-teardown)). They go on acting on
packets. What the next start does depends on its configuration:

- With a policy, Ze installs it and then removes the earlier rules and routes.
- With no policy, Ze removes the table, the rules and the routes, and logs a warning
  with the code `doctor-policy-route-left` that names them.

If something cannot be removed, `ze show doctor` names it, with the reason and the
command that deletes it.

Do not start a second Ze with no policy in the network namespace of a Ze that has one:
it removes the policy routing of the first, which stays without it until its restart.
<!-- source: internal/plugins/policyroute/left.go -- policyState.removeLeftAtStart -->

## Rule ordering

The rules of a policy run from the first to the last, in the order you write them, as the
terms of a firewall chain do. The name of a rule does not decide when it runs. In this
example `steer-net` never sees a packet for 192.0.2.10, because `keep-host` ends the
evaluation for it:

```ze
policy {
    route example {
        interface office;
        rule keep-host {
            when { destination-address 192.0.2.10; }
            then { accept; }
        }
        rule steer-net {
            when { destination-address 192.0.2.0/24; }
            then {
                table 100;
                accept;
            }
        }
        rule block-smtp {
            when { protocol tcp; destination-port 25; }
            then { drop; }
        }
    }
}
```
<!-- source: internal/plugins/policyroute/config.go -- parsePolicyRoute -->
<!-- source: test/policy/policy-interface-list.ci -- the kernel holds the rules in the written order, which is not the alphabetical one -->

A rule that you add goes to the end. To put a rule in another place, use `insert` in the
configuration editor:

```
insert policy route example rule block-smtp before keep-host
```

The new order takes effect at `commit`, and `show | compare` shows the moved rule before
that. [Moving a list entry](../config-editor/index.md#moving-a-list-entry) describes the command.

A move can cut off the session you type in, for example when a `drop` rule that matches it
now runs before the rule that accepts it. If the commit changes which rules run before a
rule that drops or steers your session, Ze refuses a plain `commit now` from a remote
session and names that rule. Use `commit confirmed 120`: if you lose access and cannot type
`commit accept`, Ze goes back to the earlier configuration. In `ze cli` or `ze ssh` you can
use [`commit monitored 120`](../config-editor/index.md#commit-monitored) instead: Ze watches your
connection, and needs no `commit accept`.
<!-- source: internal/component/cli/commit_window.go -- WindowCommit.RunMonitored -->
<!-- source: internal/plugins/policyroute/verify_risk.go -- policyRouteRiskWarnings, movedRules -->
<!-- source: internal/component/config/transaction/verify_risk.go -- TxCoordinator.checkRiskGate -->

This is the order of the rules in one policy. When several policies match a packet, Ze runs
the policies in the alphabetical order of their names, wherever they stand in the
configuration. To decide which of two rules comes first, put both in one policy.
<!-- source: internal/plugins/policyroute/config.go -- parsePolicyConfig -->

## Reserved ranges

Ze reserves these ranges to prevent collisions:

| Range | Owner | Purpose |
|-------|-------|---------|
| Tables 1-252 and 256-999 | user | Explicit table IDs in config |
| Tables 253-255 | kernel | default (253), main (254), local (255) |
| Tables 1000-1999 | ze network instances | One table for each [network instance](../network-instances/index.md) |
| Tables 2000-2999 | ze policy-routing | Auto-allocated next-hop tables |
| Tables 3000-3999 | ze IPsec | IPv6 tunnel-source guard tables |
| Tables 4000 and above | user | Explicit table IDs in config |
| Rule priorities | several | See [Routing rule priorities](#routing-rule-priorities) |
| fwmarks 0x50000-0x5FFFF | ze policy-routing | Packet marks for table steering |
| fwmarks 0x5A000000-0x5A00FFFF | ze MPLS | Packet marks of the MPLS bypass |

<!-- source: internal/core/iprule/iprule.go -- ZeTableRanges -->
<!-- source: internal/core/iprule/marks.go -- PolicyRouteMarks, MPLSContextMarks -->
<!-- source: internal/plugins/policyroute/yang/ze-policyroute-conf.yang -- leaf table -->
<!-- source: internal/plugins/policyroute/marks.go — autoTableBase/autoTableMax 2000-2999 -->

### Routing rule priorities

Linux reads its routing rules from the lowest priority to the highest, and uses
the first matching rule whose table has a route for the packet. These rules
share that order:

| Priority | Owner | What the rule does | Can you use it |
|----------|-------|--------------------|----------------|
| 0, or 1001 with a network instance | kernel at 0, ze at 1001 | Delivers packets for the router's own addresses | No |
| 100 to 999 | ze policy-routing | Sends the packets that a `policy route` rule marked on an interface of a network instance to its table | No |
| 1000 | kernel | Sends the packets of a network instance to the table of that instance | No |
| 1010 | ze MPLS | Sends the packets of an MPLS bypass to its label-switched path. Present once Ze needs one | No |
| 1011 | ze MPLS | Answers "unreachable" to the packets of a bypass that is gone | No |
| 1100 to 9999 | you | Your own `routing rule` entries, before the policies | Yes |
| 10000 to 19999 | ze policy-routing | Sends the packets that a `policy route` rule marked on any other interface to its table | No |
| 20000 to 29999 | you | Your own `routing rule` entries, after the policies | Yes |
| 30000 | ze IPsec | Keeps traffic from an IPv6 tunnel address inside its tunnel | No |
| 30001 to 32765 | you | Your own `routing rule` entries, after the IPsec rule | Yes |
| 32766 | kernel | The main table | No |
| 32767 | kernel | The default table | No |

Give your own rules a priority of 1100 to 9999, or 20000 to 32765 but not 30000. Ze
refuses any other number. Two of your rules in one address family cannot have the same
number.

**Which range to use.** There are two because the policies sit between them. For the
policies the choice changes nothing: Ze refuses a mark that a policy uses, so no packet
matches both your rule and a policy. The number decides two things:

- Whether your rule comes before the IPsec rule at 30000. That rule ends the lookup for
  a packet sent from an IPv6 tunnel address. With `priority 20000`, a marked packet from
  such an address goes to your table. With `priority 30001`, it stays in the tunnel.
- Which of two rules of yours comes first when a packet matches both. A rule for
  `mark 0x20001` at 1100, and one for `mark 0x20000` with `mark-mask 0x20000` at 1200,
  both match the mark 0x20001. The packet uses the table of the first, and the table of
  the second only when the first has no route for it.

**Which marks to use.** Ze puts marks of its own on packets: `0x50000-0x5ffff` for the
policies and `0x5a000000-0x5a00ffff` for the MPLS bypass. A rule must not match any of
them:

- With no `mark-mask`, use any mark outside these two ranges, such as `mark 0x1`.
- With a `mark-mask`, include a bit that none of Ze's marks has: bit 17, 19 to 24, 26,
  29, 31. Bit 17 is 0x20000, so `mark 0x20010` with `mark-mask 0x200ff` is accepted.
  `mark 0x10` with `mark-mask 0xff` is refused, because it also matches 0x50010.

Do not give a packet one of Ze's marks with another program either. A policy that uses the
mark would then steer the packet. The firewall of Ze
[refuses such a mark](../firewall/index.md#marks-ze-keeps-for-itself).

**Packets of a network instance.** They never reach your rules, because the lookup ends in
the table of the instance, at 1000. So Ze refuses an `input-interface` that names a network
instance. Use a `policy route` that names the interfaces of the instance.

**Packets of a VRF device that you made by hand.** The table of the device comes first here
too. The MPLS bypass, the policies and your rules act only on a packet that this table has no
route for. `ze show doctor` lists your rules and those of the bypass under
`doctor-instance-rules`, and a policy on such an interface under `doctor-instance-member`. To
put a policy first,
[configure the device as a network instance](../network-instances/index.md#a-vrf-device-that-you-made-by-hand).

**Limits.** Each table or next hop that a policy sends to is a destination, and takes one
priority. The policies of the default instance can use 10,000 different destinations, and those
on interfaces of network instances 900 in all. Many rules that send to one table count once, but
the table counts again for rules that send other address families there.

**Rules you add with `ip rule`.** The MPLS bypass needs its two places. Ze sets up no new
bypass while a rule that is not its own, and that does not select on a mark, has a
priority below 1012. A plain rule for the table `local` at 0 or 1001 does not count. The log then says `mpls push install failed`, with
`conflicts with existing rule at priority 500`. Move that rule to 1012 or above.

**After an update from an older Ze.** Older versions accepted any priority from 1 to
32765 but 30000, and a mask such as `0x1`. If Ze now refuses your configuration, change
the priority to one of your ranges. For a refused mark, delete `mark-mask`, or add a free
bit to the mark, to the mask, and to the firewall rule that sets the mark. The older MPLS
rules had the priorities 1 and 2. If you update without a reboot they can stay in the
kernel, so reboot, or delete them once:

```
ip rule del priority 1
ip rule del priority 2
ip -6 rule del priority 1
ip -6 rule del priority 2
```

`ip rule show` and `ip -6 rule show` list the rules that the kernel holds.

<!-- source: internal/core/iprule/priorities.go -- RuleLayout, OperatorPriority -->
<!-- source: internal/plugins/policyroute/marks.go -- destination, checkLimits -->
<!-- source: internal/component/iface/doctor_instance.go -- judgeRules, reportPolicyBehind -->
<!-- source: internal/core/iprule/marks.go -- ZeMarkRanges, ReservedMark, FreeMarkBitsText -->
<!-- source: internal/plugins/fib/kernel/mplscontext_linux.go -- ensureMPLSSelector, checkMPLSSelectorRules -->
<!-- source: internal/plugins/policyroute/translate.go -- translate, buildActions -->
<!-- source: internal/plugins/routingtable/rule_ranges.go -- checkOperatorPriority, checkOperatorMark, checkInputInstances -->
<!-- source: internal/component/ike/engine/source_guard.go -- IPsecSourceGuardPriority -->
<!-- test: internal/plugins/routingtable/rule_ranges_test.go TestRulePriorityTextsAgree, TestOperatorRulePriorities -->

Ze rejects table ID 0, the kernel tables 253-255 and the reserved tables
1000-3999 in both `policy route` rules and named `routing table` entries.
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- typedef operator-table-id -->
<!-- source: internal/plugins/routingtable/yang/ze-routing-table-conf.yang -- leaf id -->

The upper bound is the kernel's own: table IDs run to 4294967295. A 32-bit
build cannot program an ID above 2147483647 (the netlink library bindings carry a
table ID in a machine int), and rejects it at config validation rather than
installing a rule that would silently select no table. Ze's released targets
are 64-bit, where the whole range is available.

<!-- source: internal/plugins/policyroute/config.go — validateActionTable, maxEncodableTable -->
<!-- source: internal/core/routingtable/registry.go — validateTableID, maxEncodableTableID -->

## Standalone routing rules (`routing rule`)

When packets are already marked by firewall rules (for example, transparent
proxy interception with `tproxy`) and you only need kernel `ip rule` entries
steering those marks into a named routing table, configure `rule` entries
directly inside the top-level `routing` block. Standalone routing rules are
owned by the `routing-table` plugin and require neither `policy route` nor
`firewall`:

```ze
routing {
    table tproxy {
        id 100
        static {
            route 0.0.0.0/0 {
                local { interface lo }
            }
            route ::/0 {
                local { interface lo }
            }
        }
    }
    rule tproxy-v4 {
        priority 20000
        family ipv4
        mark 0x1
        table tproxy
    }
    rule tproxy-v6 {
        priority 20000
        family ipv6
        mark 0x1
        table tproxy
    }
}
```

- `priority`: 1100 to 9999, or 20000 to 32765 but not 30000. Ze refuses any other
  number. Two rules of one address family cannot have the same number, but an `ipv4`
  rule and an `ipv6` rule can.
  [Routing rule priorities](#routing-rule-priorities) says who uses the other numbers
  and which of the two ranges to choose.
- `family`: `ipv4` or `ipv6`.
- `mark`: non-zero 32-bit packet mark in hexadecimal (`0x1`) or decimal (`1`).
  Ze refuses a mark that, with its `mark-mask`, can match a mark of Ze's own:
  `0x50000-0x5ffff` for the policies and `0x5a000000-0x5a00ffff` for the MPLS bypass.
- `mark-mask`: optional non-zero 32-bit bitmask (hex or decimal); defaults to
  `0xffffffff` when omitted. `mark` and `mark-mask` must share at least one set
  bit (`(mark & mark-mask) != 0`), because Linux `fib_rule_match` evaluates
  `(mark ^ flowi_mark) & mark_mask == 0` and disjoint bits would match unmarked
  packets (`0x0`). A mask of low bits alone, such as `0xff`, is refused:
  [Routing rule priorities](#routing-rule-priorities) lists the bits that are free.
- `input-interface`: optional Linux ingress device name (`iif`, 1 to 15
  characters, no whitespace or slashes). It cannot name a network instance.
- `table`: name of a configured `routing { table <name> }` entry. Deleting a
  routing table still referenced by a `routing { rule <name> }` entry is refused.
- Data plane: `routing { rule ... }` programs Linux kernel `ip rule` entries only and is
  refused under `interface { backend vpp; }` (while `routing { table ... }`-only VPP
  configs remain accepted).

Inspect active standalone rules with `show routing rule`:

```
ze> show routing rule
ze> show routing rule | limit family ipv6
ze> show routing rule | limit table tproxy
ze> show routing rule tproxy-v4
```

A rule name or a table name Ze does not hold is refused, and the refusal lists
the names it holds. A family with no rule, or a configured table that no rule
selects, answers an empty list.

Output columns use lowercase kebab-case keys: `name`, `priority`, `family`,
`mark`, `mark-mask`, `input-interface`, `table`, and `table-id`.

<!-- source: internal/plugins/routingtable/yang/ze-routing-table-conf.yang -- container routing, list rule -->
<!-- source: internal/plugins/routingtable/yang/ze-routing-table-cmd.yang -- show routing rule -->
<!-- source: internal/plugins/routingtable/rule.go -- parseRoutingRules -->
<!-- source: internal/plugins/routingtable/rule_reconcile.go -- routingRuleReconciler -->
<!-- source: internal/plugins/routingtable/cmd_show.go -- commandDecls, pipeDecls, handleCommand -->

## CLI

```
ze> show policy routes
```

Returns JSON with all configured policy routes, their interface
bindings, rules, and actions.

## nftables internals

All policy routes are merged into a single nftables table `ze_pr` with
family `inet`, chain type `filter`, hook `prerouting`, and priority -150.
Term names follow the pattern `<policy>-<rule>` (and `<policy>-<rule>_v6` for
the IPv6 twin of a dual-family rule, with `-<N>` per interface when several
interfaces are listed). Referenced policy groups become table-local sets
(`pg4_`, `pg6_`, `pgp_`, `pgh_`, `pg4__empty`, `pg6__empty`) inside `ze_pr`.

When a rule has `table`, `next-hop`, or `network-instance`, the table starts with a rule that jumps to the
chain `arrival`. It clears the mark of a packet that comes back into the router, so the
policies judge it again. For an interface of a network instance the mark is set in a
chain `guard-<N>`, which first returns the packets for the router: the sets
`member4_<instance>` and `member6_<instance>` hold its addresses.
<!-- source: internal/plugins/policyroute/guard.go -- arrivalRule, guardChain, guardSets -->

The table is managed through the firewall backend, sharing the same Apply
reconciliation used by the firewall component.
<!-- source: internal/plugins/policyroute/translate.go -- policyRoutingTable, translate, translatePolicy, ruleTerms -->

## Dependencies

The policy-routes plugin loads only when the config holds at least one
`policy route` entry: its config root is the list path `policy/route`, not the
whole `policy` block. A `policy {}` block holding only filters therefore loads
neither policy routing nor the firewall.
<!-- source: internal/plugins/policyroute/register.go -- configRoot -->
<!-- source: internal/component/config/tree.go -- collectPaths -->

The policy-routes plugin depends on the firewall plugin. Both must be
available for policy routing to function. The kernel firewall backend is
loaded by the firewall plugin; policy routing registers its tables with
the shared firewall table registry. The daemon holds that registry, so
policy-routes runs inside the daemon only: a commit refuses
`process separate;` for it.

Auto-managed routes use protocol `ze-policy-route` (RTPROT 252).


## Related tasks

- [Add a static route](https://ze-software.net/release/master/guides/static-routes/) — Set a destination and next hop.
- [Apply firewall rules](https://ze-software.net/release/master/guides/firewall/) — Match traffic and choose the action.
- [Apply route policy](https://ze-software.net/release/master/guides/route-policy/) — Filter routes before they enter the system RIB.
- [Separate networks](https://ze-software.net/release/master/guides/network-instances/) — Give interfaces a routing table of their own (VRF).


## Feature overview

- [Policy Routing](https://ze-software.net/release/master/features/#feature-policy-routing) — Choose a next hop or routing table based on packet fields.


## Implementation evidence

- [Policy Routing](https://ze-software.net/release/master/reference/feature-status/#feature-policy-routing) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
