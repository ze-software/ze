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
`set interface backend kernel`. See
[Features by Data Plane](dataplane-features.md).
<!-- source: internal/component/config/dataplane_verdict.go -- evaluateDataPlaneVerdict -->

## Configuration

Policy routing lives in the `route` list of the top-level `policy` block.
The same `policy` block holds named `statement` entries and the data they
match, such as a `prefix-list`. A filter chain can name a statement.
It cannot name a prefix list or a `policy route` entry directly.
See [BGP Policy](bgp-policy.md) for the filters.
<!-- source: internal/plugins/policyroute/yang/ze-policyroute-conf.yang -- augment /policy:policy -->
<!-- source: internal/component/policy/registry.go -- BuildRegistry, ValidateName -->

An address or port match can reference a policy group with `@name` (see
[Firewall Guide](firewall.md#policy-groups-and-generated-kernel-sets) for group
syntax). `source-address` and `destination-address` are ordered leaf-lists of
`policy:address-member` that accept canonical CIDR prefixes, bare host
addresses (normalized to `/32` or `/128`), `@<name>` references to
`policy address-group`, mixed lists combining literals and groups (including
defined empty standby groups beside other members), or the lone keyword `none`
to match nobody. `source-port` and `destination-port` stay scalar leaves of
`policy:port-member` that accept a port, range, comma-separated list, or
`@<name>` referencing a `policy port-group`.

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
installs the new ip rules before it removes the old ones, and leaves identical
rules in place. Marks and automatic table numbers are allocated again when the
policies change. An edit that shifts the allocation order can therefore change
another policy’s mark or table. If installation fails, Ze reports the error
and attempts to restore the previous state.
<!-- source: internal/plugins/policyroute/rules_diff.go -- policiesUnchanged, replaceRules -->
<!-- source: internal/plugins/policyroute/register.go -- applyPolicies -->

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
            order 20;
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
            order 30;
            when {
                destination-address 0.0.0.0/0;
                destination-port 80,443;
                protocol tcp;
                tcp-flags syn;
            }
            then {
                table 100;
                tcp-mss 1436;
            }
        }
        rule surfprotect-tcp {
            order 40;
            when {
                destination-address 0.0.0.0/0;
                destination-port 80,443;
                protocol tcp;
            }
            then {
                table 100;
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
list mixes `eth1` and `ppp*`. A VyOS `l2tp*` match converts to `ppp*`.

To match every ingress interface, omit `interface`. A bare `*` reaches
the nftables backend as an empty interface name and prevents the shared
firewall ruleset from being applied.
<!-- source: internal/plugins/policyroute/config.go -- parseIfaceSpec -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerIfaceMatch -->

```ze
policy {
    route example {
        interface "ppp*";
        interface eth1;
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
            then { table 100; }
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

<!-- source: internal/plugins/policyroute/translate.go -- ruleTerms, termName -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- addChainRules, mergeRuleCounters -->

The `order` leaf still decides which rule runs first. The nftables rules
of one policy rule stay together, in the order the interfaces are
listed.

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

| Keyword | Description |
|---------|-------------|
| `accept` | Skip this policy, packet routes normally |
| `drop` | Drop the packet |
| `table N` | Route via kernel table N (user must populate the table) |
| `next-hop IP` | Route via the specified next-hop (table auto-managed) |
| `tcp-mss N` | Clamp TCP MSS to at most N bytes (combinable with `table` or `next-hop`) |

Only one terminal action (`accept`, `drop`, `table`, or `next-hop`) is
allowed per rule. `tcp-mss` is a modifier and can be combined with a
terminal action.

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

`then { table 100; }` internally allocates an fwmark from the reserved
range 0x50000-0x5FFFF, adds a SetMark action to the nftables rule, and
creates a kernel ip rule mapping that fwmark to table 100. The user
must populate table 100 (e.g., via static routes).

### next-hop action

`then { next-hop 10.0.0.1; }` works like `table` but also auto-manages
the kernel routing table. Ze allocates a table from range 2000-2999,
adds a default route via the specified next-hop, and creates the fwmark
and ip rule. Multiple rules targeting the same next-hop share a single
auto-allocated table. The table and routes are cleaned up on config
reload or shutdown. With `firewall { flush-on-shutdown false; }` a shutdown
leaves them, with the nftables table and the ip rules, and the next start
reconciles them ([Clean-shutdown teardown](firewall.md#clean-shutdown-teardown)).

## Rule ordering

Rules are evaluated in `order` value order (lower first). Rules with
equal order are sorted alphabetically by name. If `order` is omitted,
it defaults to 0.

```ze
policy {
    route example {
        interface eth1;
        rule first {
            order 10;
            when { destination-address 192.0.2.10; }
            then { accept; }
        }
        rule second {
            order 20;
            when { destination-address 192.0.2.0/24; }
            then { table 100; }
        }
        rule third {
            order 30;
            when { destination-address 0.0.0.0/0; }
            then { accept; }
        }
    }
}
```
<!-- source: internal/plugins/policyroute/yang/ze-policyroute-conf.yang -- rule order -->

## Reserved ranges

Ze reserves these ranges to prevent collisions:

| Range | Owner | Purpose |
|-------|-------|---------|
| Tables 1-252 and 256-999 | user | Explicit table IDs in config |
| Tables 253-255 | kernel | default (253), main (254), local (255) |
| Tables 1000-1999 | ze VRF | Reserved for VRFs |
| Tables 2000-2999 | ze policy-routing | Auto-allocated next-hop tables |
| Tables 3000-3999 | ze IPsec | IPv6 tunnel-source guard tables |
| Tables 4000 and above | user | Explicit table IDs in config |
| Priority 30000 | ze IPsec | IPsec source-guard `ip rule` (`IPsecSourceGuardPriority`) |
| fwmarks 0x50000-0x5FFFF | ze policy-routing | Packet marks for table steering |

<!-- source: internal/core/iprule/iprule.go -- ZeTableRanges -->
<!-- source: internal/core/iprule/priorities.go -- IPsecSourceGuardPriority -->
<!-- source: internal/core/iprule/marks.go -- PolicyRouteMarks -->
<!-- source: internal/plugins/policyroute/yang/ze-policyroute-conf.yang -- leaf table -->
<!-- source: internal/plugins/policyroute/marks.go — autoTableBase/autoTableMax 2000-2999 -->

### Routing rule priorities

Linux reads its routing rules from the lowest priority to the highest, and uses
the first matching rule whose table has a route for the packet. These rules
share that order:

| Priority | Owner | What the rule does |
|----------|-------|--------------------|
| 0 | kernel | Delivers packets for the router's own addresses |
| 1 and 2 | ze MPLS | Sends marked packets into a label-switched path. Present once Ze needs one |
| From 100 upward | ze policy-routing | Sends the packets that a `policy route` rule marked to its table. Each rule with a `table` or `next-hop` action takes the next number |
| 30000 | ze IPsec | Keeps traffic from an IPv6 tunnel address inside its tunnel |
| 32766 and 32767 | kernel | The main table, then the default table |

Ze accepts any priority from 1 to 32765 for your own `routing rule` entries, and
refuses 30000 alone. So avoid the other numbers in the table yourself:

- Use 20000 to 29999 for a rule that runs after the policies.
- Do not use 1 or 2, or a number that a policy holds. Linux runs two rules of the
  same priority in the order they were added, which can change at a restart.

`ip rule show` and `ip -6 rule show` list the rules that the kernel holds.

<!-- source: internal/plugins/fib/kernel/mplscontext_linux.go -- mplsContextPriority, mplsGuardPriority -->
<!-- source: internal/plugins/policyroute/translate.go -- translate, buildActions -->
<!-- source: internal/plugins/routingtable/rule.go -- routingRulePriorityMin, routingRulePriorityMax -->
<!-- source: internal/component/ike/engine/source_guard.go -- IPsecSourceGuardPriority -->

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
        mark-mask 0x1
        table tproxy
    }
    rule tproxy-v6 {
        priority 20000
        family ipv6
        mark 0x1
        mark-mask 0x1
        table tproxy
    }
}
```

- `priority`: integer `1..32765` (after kernel local table `0` and before kernel
  main table `32766`). Priority `30000` is reserved for the IPsec source-guard
  rule and refused. Priorities must be unique within the same address family
  (the same priority may be used once in `ipv4` and once in `ipv6`).
  [Routing rule priorities](#routing-rule-priorities) says which numbers Ze uses
  itself and which to choose.
- `family`: `ipv4` or `ipv6`.
- `mark`: non-zero 32-bit packet mark in hexadecimal (`0x1`) or decimal (`1`).
  Marks overlapping the `policy route` reserved range `0x50000..0x5FFFF` are
  refused.
- `mark-mask`: optional non-zero 32-bit bitmask (hex or decimal); defaults to
  `0xffffffff` when omitted. `mark` and `mark-mask` must share at least one set
  bit (`(mark & mark-mask) != 0`), because Linux `fib_rule_match` evaluates
  `(mark ^ flowi_mark) & mark_mask == 0` and disjoint bits would match unmarked
  packets (`0x0`).
- `input-interface`: optional Linux ingress device name (`iif`, 1 to 15
  characters, no whitespace or slashes).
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
