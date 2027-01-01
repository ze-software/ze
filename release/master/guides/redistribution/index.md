# Route Filters and Redistribution

This page covers two things an operator writes for routes. Route FILTERS decide
what a BGP session accepts and advertises. Route REDISTRIBUTION moves a route
from one protocol into another. They are separate config roots and separate
mechanisms. The filters come first, and
[Route Redistribution](#route-redistribution) is at the end.

## Route Filters

Route filters let plugins act as route filters on import (ingress) and export
(egress). Filters are configured per peer, group, or globally using named
references in a `filter {}` config block. Named filter instances are defined
in the top-level `policy { }` block, which every protocol shares with policy
routing's `policy route`.

<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter container -->
<!-- source: internal/component/policy/registry.go -- BuildRegistry, ValidateName -->

### Quick Start

```ze
policy {
    loop-detection no-self-as {
        allow-own-as 0;
    }
    prefix-list CUSTOMERS {
        entry customer-a { prefix 198.51.100.0/24; }
    }
    statement CUSTOMERS-IN {
        rule allow {
            when { prefix-list CUSTOMERS; }
            action accept;
        }
    }
    statement PREPEND-2 {
        rule prepend {
            set { as-path-prepend 2; }
            action continue;
        }
    }
}

bgp {
    router-id 192.0.2.1;
    session {
        asn {
            local 65000;
        }
    }
    filter {
        import {
            filters [ no-self-as ];
            final accept;
        }
    }
    group customers {
        filter {
            import {
                filters [ CUSTOMERS-IN ];
                final deny;
            }
            export {
                filters [ PREPEND-2 ];
                final accept;
            }
        }
        peer customer-a {
            connection {
                local { ip 192.0.2.1; }
                remote { ip 192.0.2.2; }
            }
            session {
                asn { remote 65001; }
                family { ipv4/unicast { prefix { maximum 100; } } }
            }
        }
    }
}
```

`customer-a` is an external peer. RFC 8212 rejects every route in a direction
that has no explicit policy, so the group states both. Ze accepts only the
customer's own prefix, and sends the customer every route with the local AS
prepended two more times.
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->

<!-- source: internal/component/bgp/reactor/filter/yang/ze-loop-detection.yang -- loop-detection type -->

### Filter Types

Filter types are YANG lists under the top-level `policy` root, each marked with `ze:filter`.
A list without the marker, such as policy routing's `route`, is not a filter
type, and a chain that names one of its entries is refused.
Plugins add new filter types via YANG `augment "/policy:policy"`. Each list entry is a named
filter instance referenced by name in peer `filter { import/export }` chains.

### Built-in: loop-detection

Facade over the in-process `LoopIngress` wire-bytes filter. Configures AS loop
detection (RFC 4271 Section 9) and cluster-list loop detection (RFC 4456 Section 8).

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| allow-own-as | uint8 (0-10) | 0 | Own-AS occurrences to tolerate before rejecting |
| cluster-id | ipv4-address | (router-id) | Override Router ID for CLUSTER_LIST loop check |

<!-- source: internal/component/bgp/reactor/loopdetect/loop.go -- LoopIngress -->

### External plugin filters

External plugins declare filters at startup using `<plugin>:<filter>` names. For
example, a plugin of yours named `acme` that declares the filter `scrub` is
written `acme:scrub`. If the named plugin is not running, the chain rejects every
route. RPKI origin validation is not a chain member: configure it under
`bgp { rpki { } }` ([RPKI](../rpki/index.md)).

### How It Works

1. Filter types (`statement`, `loop-detection`, `family-filter`, etc.) and pure-data match lists (`prefix-list`, `as-path-list`, `community-match`) are defined in `policy { }` as named instances.
2. Each `filter` direction block lists filter instances under `filters` and states `final accept;` or `final deny;`.
3. Default filters (e.g., loop-detection) auto-populate in every peer's import chain.
4. On each received UPDATE, the engine runs the import filter chain.
5. On each forwarded UPDATE, the engine runs the export chain per destination peer.
6. Each `statement` rule applies optional edits and executes `accept`, `deny`, `next`, or `continue`; each external plugin filter responds accept (continue), reject, or modify.

<!-- source: internal/component/policy/chain.go -- ExtractChain, ConcatChains -->
<!-- source: internal/component/bgp/config/peers.go -- prependDefaultFilters -->

### Deactivating Filters

Default filters can be deactivated per-peer using the inline `inactive:` prefix:

```ze
policy {
    loop-detection no-self-as {
    }
}

bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    peer special {
        connection {
            local {
                ip 192.0.2.1
            }
            remote {
                ip 192.0.2.2
            }
        }
        session {
            asn {
                remote 65001
            }
        }
        filter {
            import {
                filters [ inactive:no-self-as ];
                final accept;
            }
        }
    }
}
```

The `inactive:` prefix is an input shorthand: it is normalized at parse time into
an out-of-band per-member deactivation marker (the stored filter name stays
clean), so on serialize it round-trips to the canonical `inactive: filters
no-self-as;` statement inside the direction block. The deactivated ref stays in the chain but is
skipped at runtime.

In the CLI editor, use `deactivate` and `activate`:

```
deactivate bgp peer special filter import filters no-self-as
activate bgp peer special filter import filters no-self-as
```

<!-- source: internal/component/config/parser_list.go -- stripInactiveMemberPrefix (inline inactive: normalization) -->
<!-- source: internal/component/policy/chain.go -- RefsFromMembers retains Inactive -->
<!-- source: internal/component/bgp/config/library_chains.go -- compileLibraryChain skips policy.Ref.Inactive -->

### Chain Order

Chains are cumulative across config levels:

| Level | Merge rule |
|-------|-----------|
| Default | Auto-populated first (loop-detection) |
| bgp | Base user chain |
| group | Appended to bgp chain |
| peer | Appended to group chain |

Each configured direction requires its own `final`, even with no active filters.
The most specific configured direction supplies the effective final decision.
An absent direction inherits its parent's policy without creating a new policy.
With no configured policy at any level, operator policy stays absent. EBGP then
rejects in both directions under RFC 8212 Section 3. IBGP accepts received
routes, but Ze sends a learned route to an IBGP peer only under an export policy
or through a route-server or reflector role. Automatic
and inactive references do not supply an operator policy.
<!-- source: internal/component/bgp/filterapi/export_kind.go -- UnconfiguredExportAccepts -->
<!-- source: internal/component/policy/chain.go -- ExtractChain, ConcatChains -->
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.Configured, Policy.AcceptsAtEnd -->

Use the `insert` command in the CLI editor to control position:

```
insert filter import filters reject-bogons before no-self-as
insert filter import filters new-filter last
```

### Filter Responses

For in-process `policy { statement }` rules:

| Action | Meaning |
|--------|---------|
| `accept` | Apply edits and accept immediately across the chain (post-policy RFC egress guards and trailing `next-hop:auto` still run) |
| `deny` | Drop the update immediately and stop the chain |
| `next` | Apply edits and advance to the next rule in the statement (or `default` after the last rule) |
| `continue` | Apply edits, exit the statement past `default`, and advance to the next member in `filters [ ... ]` |

For external `<plugin>:<filter>` members over `filter-update` RPC:

| Response | Meaning |
|----------|---------|
| accept | Continue to the next filter with the current update |
| reject | Drop the update immediately and stop the chain |
| modify | Apply attribute changes and continue to the next filter |
<!-- source: internal/component/bgp/policychain/chain.go -- Chain.run, rawOutcome, endFinal -->

When every active member continues without an immediate `accept` or `deny`,
`final accept;` permits the route and `final deny;` drops it. A raw payload
rewrite stops later filters, but the final decision still applies.
<!-- source: internal/component/bgp/policychain/chain.go -- Chain.run, rawOutcome, endFinal -->

### Conditioning edits without dropping the rest

Put conditional edits in a `policy { statement }` rule with `action continue;`
(or `action next;` when later rules in the same statement should also run).
Unmatched routes fall into the statement's `default continue` and pass through
unchanged:

```ze
policy {
    statement blackhole-to-discard {
        rule rewrite-nh {
            when {
                community [ blackhole ];
            }
            set {
                next-hop 192.0.2.1;
            }
            action continue;
        }
    }
}

bgp {
    router-id 192.0.2.254
    session {
        asn {
            local 65000
        }
    }
    peer customer {
        connection {
            local {
                ip 192.0.2.254
            }
            remote {
                ip 192.0.2.2
            }
        }
        session {
            asn {
                remote 65001
            }
        }
        filter {
            import {
                filters [ blackhole-to-discard ];
                final accept;
            }
        }
    }
}
```

A rule with no `when` block matches every route that reaches it. See
`internal/component/policy/yang/ze-policy-conf.yang` and
`internal/component/bgp/yang/ze-bgp-conf.yang` for the full statement schema.
<!-- source: internal/component/bgp/policychain/statement.go -- compileBGPStatement, runStatementMember -->
<!-- source: internal/component/bgp/policychain/statement_ops.go -- compileStatementRuleOps, compiledRuleOps.applyTo -->

### Filters Cannot Override the RFC 4271 Egress Rules

Four Section 5 rules are asked after the export chain has run, so no filter can
grant what the RFC refuses: LOCAL_PREF is removed toward an external peer
(5.1.5), a relayed MULTI_EXIT_DISC is removed toward another neighboring AS
(5.1.4), a route whose final next hop is the destination peer's own address is
withheld (5.1.3), and an UPDATE advertising no reachable NLRI keeps no attribute
a filter would have created on it (4.3 and 6.3). See
[BGP protocol features](../../features/bgp-protocol/index.md) for the full table.

A modification that cannot be applied suppresses the route for that destination
rather than forwarding it unmodified, and increments
`ze_bgp_update_modify_failed_total{reason}`.

### Failure Handling

Each filter declares its own failure mode at startup:

| Mode | Behavior on IPC error/timeout |
|------|-------------------------------|
| `reject` | Fail-closed: drop the update |
| `accept` | Fail-open: continue to the next filter, then apply the policy's final decision |
<!-- source: internal/component/bgp/policychain/chain.go -- Chain.failure -->

### Writing a Filter Plugin

A filter plugin is a normal ze plugin that includes `filters` in its stage 1
`declare-registration`. See [Plugin Guide](../plugins/index.md) for general plugin
development and `docs/architecture/api/process-protocol.md` for the wire protocol.

## Route Redistribution

Redistribution moves a route a protocol already holds into another protocol.
The `redistribute` root is a separate config root from `bgp { filter }`, and
nothing in this section changes what a BGP session accepts or advertises.

Configure BGP, OSPFv3 for IPv6 and IS-IS before adding these rules.
Ze checks that each required protocol has its own configuration block.
<!-- source: internal/component/config/loader_redistribute.go -- RefuseRedistributeRules, refuseAbsentRoot -->

```ze-routing-redist-bgp-isis-ospf
policy {
    statement redistribute-ospf-bgp {
        rule only-v6 {
            when { family [ ipv6/unicast ]; }
            action accept;
        }
        default deny;
    }
}
redistribute {
    destination ospf {
        import bgp {
            filters [ redistribute-ospf-bgp ];
            final deny;
        }
    }
    destination isis {
        import connected
        import static
    }
}
```

A `destination <protocol>` block names the protocol that RECEIVES the routes.
Each `import <source>` under it names where they come from. A rule with no
`filters` imports every route the source holds. To narrow or edit routes, name
`policy { statement }` (or other filter) instances from the top-level `policy`
root in `filters [ ... ]` and end the chain with `final accept` or `final
deny`. A statement rule's `action accept` moves the route immediately
(bypassing remaining statements and `final`), `action deny` drops it
immediately, `action next` applies edits and steps to the next rule in the same
statement, and `action continue` exits the statement past `default` to the next
statement in `filters [ ... ]`. `filters` without a `final` is refused. The
chain sits at the `redistribute import` attachment, so the editor completes the
instances that fit it and `ze config validate` refuses a name the `policy` root
does not define or a field `redistribute import` does not allow (such as
`set distance`). The [route policy guide](../route-policy/index.md) lists the filter
types, statement actions, and attachment fields.

A `statement` rule narrows by inline `prefix <cidr> { ge; le; }`, pure-data
`prefix-list`, address family (`family [ ... ]`), and route tag (`tag [ ... ]`),
among its other conditions. The route tag is the value the source protocol
attached to the route, for example the `tag` leaf of a static route.
<!-- source: internal/component/config/loader_redistribute.go -- importChain -->
<!-- source: internal/plugins/redistribute/config.go -- compileRuleChains -->
<!-- source: internal/plugins/redistribute/register_reference.go -- importFiltersPattern -->
<!-- source: internal/plugins/redistribute/redistribute.go -- redistRoute -->

On a router running OSPF, use this rule to import only static routes
with tag 4242.

```ze-routing-redist-ospf
policy {
    statement redistribute-ospf-static {
        rule allow-tag-4242 {
            when { tag [ 4242 ]; }
            action accept;
        }
        default deny;
    }
}
redistribute {
    destination ospf {
        import static {
            filters [ redistribute-ospf-static ];
            final deny;
        }
    }
}
```

The value 0 is a tag like any other. A redistributed route with no tag carries
0, so `tag [ 0 ]` selects the untagged routes alone. The filter runs for each route, not for each
batch, so one source can feed two destinations with two different tag sets.

Changing a static route's tag announces the route again with the new tag, and
nothing is withdrawn first. Each destination then treats the new announcement as
a replacement, the way a BGP import policy does. A destination whose rule
accepts the new tag updates the route in place, so it does not flap. A
destination whose rule rejects the new tag removes the route it held. A
destination that never held the route sees nothing.

The rule only decides what may enter a destination, never what must leave it.
When a source withdraws a route a destination holds, the withdrawal reaches
that destination even if its rule would reject the withdrawal itself, for
instance because the rules changed since the route was announced.
<!-- source: internal/plugins/redistribute/held.go -- removeReplacedRoute -->
<!-- source: internal/plugins/static/inject.go -- applyRouteLocked -->

A withdrawal goes to the destination instance that accepted the route. When a
destination protocol registers a new instance while the orchestrator keeps
running, the new instance holds only what it is sent itself, and a route the
earlier instance accepted is still withdrawn at that earlier instance, also when
its source replaces it with a version the rules refuse. When the orchestrator
itself restarts, the instances it dispatched to end with it and it holds
nothing from before: the engine retires the BGP contributions of the process
that ended. The orchestrator forgets a route only
once the instance that holds it confirms the withdrawal. When it cannot, for
example because BGP did not confirm the withdrawal toward a peer, the route
stays held at that same instance. The next removal of the route or the next
change of the `redistribute` rules withdraws it there again, and nothing retries
on a timer. Each unconfirmed withdrawal is logged and reported as
`doctor-redistribute-withdrawal-unconfirmed`, with the source, its instance and
table, and the destination; `ze show errors` lists it.
<!-- source: internal/plugins/redistribute/held.go -- retireEpisode, claimRemove, settleWithdrawal, withdrawClaim -->
<!-- source: internal/plugins/redistribute/redistribute.go -- watchConsumers, withdrawAccepted -->
<!-- source: internal/plugins/redistribute/withdrawal_diagnostic.go -- reportUnconfirmedWithdrawal -->

A reload that changes an import's `filters` or `final` judges the routes each
destination already holds again, at once, rather than when each source next
announces them: a route the new chain rejects is withdrawn, a route it now
accepts is dispatched, and a route whose chain now sets a different tag or
metric is sent again with the new value. The orchestrator withdraws first, then
asks every producer to re-send its current set, which the new rules judge (the
replay described under "Startup Order Does Not Decide the Outcome"). Every
producer answers: static, connected, L2TP, AS112, BGP, IS-IS and OSPF. Only
what changed reaches the destination: a route it already holds, judged the same
and carrying the same tag, metric, origin AS and communities, is not sent
again, so a commit that leaves a route's verdict alone sends no UPDATE for it.
When another plugin refuses the same transaction and it rolls back, the previous
rules return and the same reconciliation puts back what the apply changed. A
route that was being dispatched while the reload applied is judged again under
the new rules before the destination keeps it, and is withdrawn once if they
reject it.
<!-- source: internal/plugins/redistribute/config.go -- reconcileConsumers -->
<!-- source: internal/plugins/redistribute/held.go -- withdrawRejectedHeld, claimRejected, heldRoutes.beginAdd, heldRoutes.settleAdd -->
<!-- source: internal/plugins/redistribute/redistribute.go -- replayConsumers, settleDispatchedAdd -->

### Setting the metric

A `statement` rule in the import chain can `set { metric <n>; }` (and `set { tag <n>; }`). What the destination
does with that metric depends on the protocol:

| Destination | A `set metric` becomes | With no `set metric` |
|-------------|------------------------|----------------------|
| `bgp` | the route's MULTI_EXIT_DISC | the route is sent with no MULTI_EXIT_DISC |
| `isis` | the TLV 135 or TLV 236 prefix metric | the default prefix metric, 100 |
| `ospf` | the AS-external LSA metric | the default external metric, 20 |

At `isis` and `ospf` the IGP's own export chain judges the route next, and a
`set metric` there replaces the one the import chain set (below). A `set tag`
in the import chain reaches OSPF the same way, as the External Route Tag, until
an export chain sets another. This is FRR's precedence for its one route-map on
`redistribute`: `ospf_external_lsa_body_set` takes the route-map's metric over
the redistribute default, and isisd's `route_set_metric` overwrites the default
`isis_redist_update` started from.

BGP takes the metric as MED the way FRR does: `bgp_redistribute_add` makes the
redistributed metric the route's MED, and `redistribute <source> metric N`
replaces it. Ze sends a MED only when a filter set one, the way BIRD sends a MED
only when an export filter sets `bgp_med`, because a producer's own metric (an
IGP cost, a static route's zero) is not a figure a BGP neighbour can compare.
<!-- source: internal/component/bgp/redistribute/consumer.go -- formatAnnounce -->
<!-- source: internal/plugins/redistribute/redistribute.go -- dispatchEntryToConsumer, applySets -->
<!-- source: internal/plugins/isis/redistribute/export.go -- exportVerdict -->
<!-- source: internal/plugins/ospf/redistribute/export.go -- exportVerdict -->

On a router running BGP, this rule sets MED to 50 for imported static routes.

```ze-routing-redist-bgp
policy {
    statement redistribute-bgp-static {
        rule mark-metric {
            set { metric 50; }
            action accept;
        }
    }
}
redistribute {
    destination bgp {
        import static {
            filters [ redistribute-bgp-static ];
            final deny;
        }
    }
}
```

### The export chain of an IGP

The import chain decides what may leave the source. IS-IS also judges every
route it receives with its own chain, `isis filter export`, before the route
enters its LSP. A route that chain rejects is not advertised, and a prefix it
advertised before is withdrawn. A `statement` rule's `set { metric <n>; }`
there is the prefix metric, and it replaces any metric the import chain set.
The export chain cannot match on `level`: the level is where IS-IS injects the
route, at every level the router originates, not a property the route arrives
with, so a `when { level [ ... ]; }` there is refused at load.
`ze config validate` refuses a name in `filters` that the `policy` root does
not define.

```ze
policy {
    statement loopback-export {
        rule allow-loopbacks {
            when { prefix 0.0.0.0/0 { ge 32; le 32; } }
            set { metric 10; }
            action accept;
        }
        default deny;
    }
}
isis {
    filter {
        export {
            filters [ loopback-export ];
            final deny;
        }
    }
}
```

A reload that changes the export chain judges the routes the IGP already holds
again: a route the new chain rejects leaves the LSP or has its AS-external LSA
flushed, a route it now accepts is advertised, and a changed set replaces what
was advertised. A commit that fails after IS-IS or OSPF applied it takes the
new chain back, and the routes are judged again by the chain of the config
still running.
<!-- source: internal/plugins/isis/redistribute/export.go -- exportVerdict -->
<!-- source: internal/plugins/isis/config_tx.go -- runtimeConfig -->
<!-- source: internal/plugins/ospf/config_transaction.go -- ospfTransactionConfig -->
<!-- source: internal/plugins/isis/redistribute/consumer.go -- Rejudge -->
<!-- source: internal/plugins/ospf/redistribute/consumer.go -- Rejudge -->
<!-- source: internal/plugins/isis/register.go -- init, MustRegisterRouteAttachment exportAttachment -->

That block is the whole configuration. It needs no `bus` endpoint block and no
per-peer `bus` wiring. The orchestrator that dispatches the routes auto-loads
because the `redistribute` root is present, at the top level or in a
[network instance](#rules-in-a-network-instance), and it installs the rules from
that root itself. It needs no `bgp` block either: a router that runs IS-IS or OSPF
without BGP redistributes static, connected and IGP routes between them. When a
rule names BGP, BGP must be configured (below). The bus delivery the rules
depend on comes from the registered defaults (below).

<!-- source: internal/component/config/redistribute/yang/ze-redistribute-conf.yang -- redistribute container -->
<!-- source: internal/component/config/loader_redistribute.go -- ExtractRedistributeRules -->
<!-- source: internal/plugins/redistribute/register.go -- StartAfter bgp, no hard dependency -->
<!-- source: internal/plugins/redistribute/config.go -- ruleState -->

### Sources and Destinations

A source is a name a component registers at startup, so which names this build
accepts depends on which components it carries. No command prints the set. A
name this build does not carry is refused at load, and `ze doctor` names the
token first.

| Source | Registered by | What it contributes |
|--------|---------------|---------------------|
| `bgp`, `ibgp`, `ebgp` | the BGP engine | the Loc-RIB's best paths, all sessions or internal or external only. Each best path carries the class of the peer it was learned from, so `ebgp` moves only eBGP-learned paths and `ibgp` only iBGP-learned ones; a locally originated path has no peer class and moves through `bgp` alone |
| `connected` | the connected plugin | prefixes of addresses reported by the active interface provider, except the unroutable ones below. A prefix of a [network instance](#rules-in-a-network-instance) is offered to the rules of that instance only |
| `static` | the static plugin | the static routes of the default table, `blackhole` and `reject` included. A static route of a [network instance](#rules-in-a-network-instance) is offered to the rules of that instance only |
| `kernel` | the kernel plugin | routes another program installed in the OS FIB of the default instance (main table `254`) or a configured [network instance](#rules-in-a-network-instance) (that instance's table `1000..1999`); a route in an unconfigured table is not imported, nor is an IPv6 route limited to a source prefix (`from`). When a prefix has several such routes in one table, the one with the lowest metric is announced, and the prefix is withdrawn when the last one goes. When Linux drops an IPv4 route because its link went down or lost its address, it does not say so, and ze reads the table to find out. The next best route takes over within about a second, and a prefix with no other route is withdrawn within about two. Where a read of the table takes long, add for the first the time of one IPv6 read and ten times that of an IPv4 read, and for the second twice as much. Linux reports the loss of an IPv6 route, and ze follows it at once, unless `net.ipv6.route.skip_notify_on_dev_down` is 1 or `net.ipv4.nexthop_compat_mode` is 0. Ze then reads the IPv6 table after a link or next-hop change, and with the first setting also after the removal of an IPv6 address: another route takes over within the same times, with the two families exchanged, but a prefix with no other route stays announced for as long as IPv6 routes are removed during every read. With the first setting, the routes of a link that has no IPv6 address stay announced when `disable_ipv6` of that link becomes 1, until another such change. All are withdrawn when the plugin stops or when the instance is removed on reload <!-- source: internal/plugins/kernel/kernel.go -- importableProtocol, publishPreferred, applyConfiguredTables --> <!-- source: internal/plugins/kernel/follow.go -- reader, settleReadFor --> |
| `isis`, `ospf` | the IGP plugins | that protocol's SPF-selected routes. An IS-IS or OSPF route of a [network instance](#rules-in-a-network-instance) is offered to the rules of that instance only |
| `as112`, `l2tp` | those plugins | the covering prefixes and the per-session routes they own |
| `ipsec` | the IKE engine | every remote traffic selector of each established Child SA, one route per selector: a Child SA that negotiated an IPv4 pair and an IPv6 pair contributes both prefixes, and withdraws both when it goes. A Child SA rekey that changes the set withdraws only the prefixes it dropped and announces only the ones it added; a prefix kept across the rekey is not withdrawn and re-announced <!-- source: internal/component/ike/engine/redistribute.go -- emitRouteAdd, emitRouteRemove, rekeyTunnelRoutes --> |

`connected` needs an active interface provider to learn interface addresses.
It declares `interface` as an unconditional optional dependency, so loading
`connected { }` pulls the interface plugin and starts the configured backend's
monitor ahead of `connected`, even without an `interface { }` stanza. When
connected starts or restarts, it subscribes before requesting that inventory,
so addresses already present on the host need no new change to reach the
Loc-RIB and redistribution. The same path serves internal and external
connected plugins. The replay request itself does not start an absent provider:
in a build without the interface plugin, or if the provider is not running,
connected has no initial address inventory and continues without waiting for a
reply.
<!-- source: internal/plugins/connected/register.go -- init -->
<!-- source: internal/component/iface/register.go -- runEngine, OnConfigure -->
<!-- source: internal/plugins/connected/eventbus.go -- followInterfaceAddresses, handleEvent -->

On Linux a config that holds BGP loads `connected` the same way, with no
`connected { }` block. The BGP RIB declares it as an unconditional optional
dependency, so that a received next hop on a directly connected subnet resolves
and the route can be selected (`docs/architecture/route-selection.md`, "Phase 2:
Best-Path Selection"). In addition, `connected` attaches list-key `ConfigNeeds`
to `redistribute-orchestrator` for `redistribute/destination/*/import` and
`network/instance/*/redistribute/destination/*/import` with value `connected`,
so any top-level or per-instance `import connected` rule automatically loads
`connected` even when no `connected { }` block or `bgp` block is present.
Loading `connected` alone redistributes nothing: connected prefixes
reach peers only through an `import connected` rule.
<!-- source: internal/component/bgp/plugins/rib/register_connected_linux.go -- ribOptionalDependencies -->
<!-- source: internal/plugins/connected/register.go -- init -->

When the internal connected plugin stops, it removes its paths from the
Loc-RIB and preserves paths that other protocols hold for the same prefixes.
<!-- source: internal/plugins/connected/locrib.go -- withdrawLocalPaths, removePath -->

A live removal first drains accepted address changes and redistribution replays,
then withdraws the connected prefixes from redistribution before acknowledging
the removal. Later address events and replays cannot announce that stopped
observer's routes again. If publication fails, the observer tries to restore its
current announcements and refuses removal. It reports any restoration failure
too, retains its address inventory and continues accepting events, so a subsequent
removal can retry.
<!-- source: internal/plugins/connected/lifecycle.go -- retire -->

If a connected-route replay fails, connected logs the failed prefix and raises
an active "Event handler failed" warning through the daemon, in both plugin
modes. The warning names the publication error and the log command to inspect
it. A complete successful replay clears the warning, including when all
addresses have since been removed. A refused warning update is returned as an
event application error.
<!-- source: internal/plugins/connected/connected.go -- reemitAll -->
<!-- source: internal/plugins/connected/eventbus.go -- followInterfaceAddresses, handleEvent -->

`connected` never offers a prefix whose network address is loopback
(127.0.0.0/8, ::1/128), link-local (169.254.0.0/16, fe80::/10), multicast
(224.0.0.0/4) or in the zero network (0.0.0.0/8). The address `lo` carries
would otherwise reach every OSPF, IS-IS or BGP neighbor, which then routes its
own loopback range through this router. The prefix still enters the Loc-RIB,
because the kernel holds its route, so `show rib` lists it; only the
redistribution feed leaves it out. FRR's zebra refuses the same set on its
redistribute path (`zebra_check_addr`), and BIRD's `direct` protocol skips any
address of host or link scope.
<!-- source: internal/plugins/connected/connected.go -- redistributable, announceID -->

A destination is the name of a protocol that receives routes: `bgp`, `ospf`
and `isis` today. Each protocol declares its destination when its package
loads, with the config block it needs, so the config check knows `destination
isis` needs an `isis { }` block before any plugin starts. The consumer that
receives the routes comes later. OSPF and IS-IS register theirs when their
plugins start. BGP declares a consumer factory, which the orchestrator builds
over its own connection to the engine. A build without a protocol has neither,
so a build without BGP has no `bgp` destination, and a config naming one is
refused at load with the list of destinations the build does declare.

When BGP receives a redistributed route with a gateway, it chooses the next hop
for each destination peer. Internal peers normally keep that gateway. External
peers use this router's address on their BGP session, so a gateway on another
internal link does not make the announcement unusable. If the gateway is the
internal peer itself, the announcement also uses this router's session address.
An IGP IPv6 link-local gateway uses the session address for internal and external
peers, because the IGP gateway's interface scope does not carry across sessions.
The peer's configured next-hop policy can override that default. A route with
no gateway, such as a connected prefix, uses the session address. Each selected
address must still meet the wire-format and negotiated-capability checks.
<!-- source: internal/component/bgp/redistribute/consumer.go -- formatAnnounce -->
<!-- source: internal/component/bgp/reactor/peer.go -- defaultOriginationNextHop, resolveNextHop -->

**A protocol is never redistributed into itself.** `destination isis { import
isis }` parses and moves nothing, at every guard: the config evaluator, the
dispatch fan-out and the replay all ask one predicate.

<!-- source: internal/component/config/redistribute/registry.go -- RegisterSource, LookupSource -->
<!-- source: internal/component/config/redistribute/destination.go -- Destination, RegisterDestination -->
<!-- source: internal/component/config/redistribute/consumer_factory.go -- ConsumerFactory -->
<!-- source: internal/component/bgp/redistribute/register.go -- the BGP destination and consumer factory -->
<!-- source: internal/plugins/isis/register.go -- registerISIS, the isis destination -->
<!-- source: internal/plugins/ospf/register.go -- registerOSPF, the ospf destination -->
<!-- source: internal/core/redistevents/registry.go -- WouldLoop, the one loop definition -->

### Rules in a Network Instance

A [network instance](../network-instances/index.md) can have a `redistribute` block of its
own. A rule belongs to the instance its block is in: it moves only routes of that
instance, to a protocol that runs in that instance. A rule at the top level belongs
to the default instance, and never moves a route of a named one.

A destination must have its block in the same instance — for example, `network {
instance red { ospf { ... } redistribute { destination ospf { import static; } } } }`
redistributes `red`'s static routes into `red`'s OSPF external LSAs (judged by `red`'s own
`ospf filter export` chain), `destination isis { import static; }` does the same for
IS-IS LSPs, and `destination bgp { import connected; }` originates `red`'s connected
routes into `red`'s BGP peers (with `update-route` stamped for `red` and peer-up replay
targeted strictly at `red`'s table). When a destination has no block in that instance, Ze
refuses the rule and prints the command that deletes it:

```text
network instance red redistribute destination bgp: bgp does not run in network instance red
```

A `bgp`, `isis`, or `ospf` block at the top level does not help, because that protocol runs
in the default instance.

A source must have routes in an instance. Today `connected`, `static`, `kernel`, `isis`, `ospf`, and `bgp` (`ibgp`, `ebgp`) do. Ze refuses every other source there, such as `as112`.

<!-- source: internal/component/config/loader_redistribute.go -- redistributeBlocks, refuseSource, refuseDestination -->
<!-- source: internal/component/config/redistribute/registry.go -- RouteSource.InstanceRoutes -->
<!-- source: internal/plugins/redistribute/register.go -- init -->
<!-- source: internal/plugins/redistribute/consumers.go -- tableConsumerHub -->
<!-- test: internal/component/config/loader_redistribute_instance_test.go TestRedistributeSourceWithoutInstanceRouteRefused -->
<!-- test: internal/component/plugin/all/redistribute_parity_test.go TestInstanceRouteSourcesAreThoseThatStateThem -->

### Cross-Instance Route Leaking

Intra-instance `redistribute` moves routes between protocols in the same routing
table. To leak routes across routing tables, configure an `import` block under
`network` (importing into the `default` instance, table `254`) or under
`network { instance <name> }` (importing into that instance's table):

```ze
policy {
    statement ALLOW-V4 {
        rule customer-range {
            when { prefix 198.51.100.0/24; }
            action accept;
        }
        default deny;
    }
}

network {
    import {
        from red {
            ipv4;
        }
    }
    instance red {
        table 1001;
        import {
            from default {
                ipv4 {
                    filters [ ALLOW-V4 ];
                    final deny;
                }
                ipv6;
            }
        }
    }
}
```

Each `from <instance>` entry names `default` or a declared network instance,
refuses self-import (`default` from `default`, `red` from `red`), and must
enable at least one of `ipv4` or `ipv6`. An empty family container (`ipv4;` or
`ipv6;`) accepts all unicast routes of that family from the source instance;
adding `filters [ ... ]` requires an explicit `final accept;` or `final deny;`.

Accepted routes are installed into the target instance's Loc-RIB under the
internal non-redistributable protocol `vrf-leak` with `NextHopTableID` set to
the source instance's table (`254` for `default`, `1000..1999` for a named
instance) and the source route's administrative distance preserved, so next hops
resolve in the source table without colliding with native routes in the target
table. Re-leaking an already-leaked route (`NextHopTableID != 0`) across a
third instance is blocked to prevent transitive leaking loops.

<!-- source: internal/component/config/redistribute/yang/ze-instance-import-conf.yang -- grouping instance-import -->
<!-- source: internal/component/config/redistribute/instance_import.go -- ExtractInstanceImportRules, InstanceImportRule.Accept -->
<!-- source: internal/plugins/redistribute/instance_import.go -- leakManager.applyBatch, leakManager.reconcile -->
<!-- source: internal/core/redistevents/registry.go -- VRFLeakProtocolName, RegisterVRFLeakProtocol -->

### What the Rules Wire For You

A `redistribute` rule needs no per-peer `bus` block. Registered bus defaults
cover both paths automatically, and each applies only when a rule uses it.

| You write | Effective bus delivery | Because |
|-----------|------------------------|---------|
| `import bgp` (or `ibgp`, `ebgp`) | `bgp-rib` sees sent and received UPDATEs, peer state changes and received ROUTE-REFRESH messages | the source is the daemon's own Loc-RIB, fed by peers on the bus |
| `destination bgp` | `redistribute-orchestrator` receives `bgp:state` and sends `bgp:update` to peers | that plugin puts the redistributed route on the peer's wire |

Two things follow, and both are deliberate:

- A peer or endpoint whose own `bus` block narrows delivery keeps its override.
  Configuration validation refuses a missing required edge and names the filter to correct on peers that
  participate in BGP redistribution.
- A rule loads only what it needs. A router that only imports IS-IS into OSPF
  requires no BGP participants at all.

<!-- source: internal/component/bgp/config/bus_requirements.go -- checkRedistributionRequirements, requirePeerFeedsEndpoint -->
<!-- source: internal/component/bgp/plugins/rib/register.go -- ribBusReceives -->
<!-- source: internal/component/bgp/reactor/send_permission.go -- Peer.maySend -->

### Startup Order Does Not Decide the Outcome

A producer emits its routes once, when it has them. A destination protocol
registers its consumer when its plugin starts. Nothing orders the two, so a
consumer can register after the routes were already sent.

When that happens the consumer asks for them again. Becoming registered fires a
replay request, every producer re-emits its CURRENT set, and the answer is
injected through that consumer alone.

A replay reflects what the producer holds NOW rather than what it once sent. A
route withdrawn before the consumer registered is therefore absent. A route the
producer removes while its replay is under way is not revived either: the
orchestrator drops a replayed route whose removal reached it after the request,
whichever producer sent it. Static, connected, kernel, L2TP, AS112 and BGP also
publish their replay under the lock that orders their own announcements, so the
removal follows the replay.

The same mechanism covers a BGP peer that establishes after an injection, where
the replay reaches that one peer, and a reload of the import rules, where every
consumer is replayed under the new rules.

<!-- source: internal/plugins/redistribute/replay.go -- onPeerUp, onConsumerRegistered, noteIncremental, removedSince -->
<!-- source: internal/plugins/redistribute/redistribute.go -- watchConsumers -->
<!-- source: internal/plugins/static/inject.go -- reemitAll -->
<!-- source: internal/plugins/kernel/kernel.go -- subscribeReplay, reemitAll -->

### When Redistribution Cannot Work

The daemon REFUSES to start on a `redistribute` block it cannot turn into rules,
and the error names what you typed:

| The config says | What happens |
|-----------------|--------------|
| `import rip`, and no component registers `rip` | the load fails: `redistribute: unknown source "rip" under destination "ospf"` |
| `destination ospf { }` with no import | the load fails: the destination imports nothing |
| `import bgp` or `destination bgp`, and no `bgp { }` block | the load, `ze config validate` and a commit fail: `redistribute: "destination bgp" needs bgp configured, and this config has no bgp { } block`, with the fix on its own line |
| `import isis` or `destination isis`, and no `isis { }` block | the same refusal: `redistribute: "destination isis" needs isis configured, and this config has no isis { } block` |
| `import ospf` or `destination ospf`, and no `ospf { }` block | the same refusal: `redistribute: "destination ospf" needs ospf configured, and this config has no ospf { } block` |
| `destination ospv3 { import connected }`, a name no protocol in this build declares | the load, `ze config validate` and a commit fail: `redistribute: "destination ospv3" names no protocol that receives redistributed routes`, then a line listing the declared destinations (read from the registry, so it is what this build carries) and the fix |
| `import as112` in the instance `red`, or any source with no route in an instance | the load, `ze config validate` and a commit fail: `network instance red redistribute destination bgp import as112: the source as112 has no route in the table of a network instance`, with the command that deletes the rule |
| `destination bgp` in the instance `red`, which has no `bgp { }` block of its own | the same doors fail: `network instance red redistribute destination bgp: bgp does not run in network instance red`, with the command that deletes the destination |

A refusal is deliberate. Ze used to warn once and carry on with redistribution
disabled for the WHOLE file. One mistyped word silently stopped rules that were
written correctly.

`ze doctor` on such a config reports the same refusal, as its config-parse
diagnostic `doctor-config-parse`. Every `ze doctor` entry point (the command,
`show doctor` on a running daemon, and the support bundle) loads the config
through the same door the daemon boots through, so the refusal is the whole
report and no separate redistribution check exists.

```
ze doctor
```

<!-- source: internal/component/config/loader_redistribute.go -- RefuseRedistributeRules, refuseUndeclaredDestination -->
<!-- source: internal/component/config/redistribute/destination.go -- DestinationNames -->
<!-- source: internal/component/doctor/doctor.go -- runChecks -->

### Counters

| Counter | What it counts |
|---------|----------------|
| `ze_bgp_redistribute_events_received` | route-change batches the orchestrator received |
| `ze_bgp_redistribute_announcements` | accepted add entries dispatched to a consumer |
| `ze_bgp_redistribute_withdrawals` | withdrawals dispatched to a consumer: accepted remove entries, and held routes a rejected entry or a reload removes |
| `ze_bgp_redistribute_filtered_protocol_total` | batches skipped by the loop guard |
| `ze_redistribute_chain_rejected_total{destination,source}` | routes an import rule covers whose `filters` chain rejected them, by destination and source protocol. A route no import rule names is not counted |
| `ze_bgp_redistribute_replay_total{source,network_instance}` | routes replayed, to a new peer, to a consumer that registered late, or to every consumer after a reload changed the import rules, labeled by source protocol and network instance |

<!-- source: internal/plugins/redistribute/redistribute.go -- setMetricsRegistry -->

### A source that states no routing table

If a source announces or withdraws a route and does not state its routing table, Ze gives
the change to no destination and records `doctor-redistribute-no-table`. `ze show errors`
shows the source and the first route. This is a defect in the source, not in your
configuration. Correct the plugin if it is your own, else report the event to the Ze
maintainers.
<!-- source: internal/plugins/redistribute/table_diagnostic.go -- reportNoTable -->

### BGP delivery failures

If BGP cannot announce or withdraw a redistributed route, the log and the
orchestrator's report bus record `doctor-bgp-redistribution`. `ze show errors`
and the recent-events doctor check retain the failed operation, exact route,
peer selector and original cause. Run `ze show bgp peer` to check the session and negotiated family.
If bus filters block delivery, restore permission for `redistribute-orchestrator`
to send `bgp:update` to the peer and for the peer to receive it.
After you correct the failure, retry the source change or its replay. These are bounded incident records; later success does
not rewrite an earlier failed operation. When an announcement reaches no peer
and BGP retains no candidate, the incident includes the warnings BGP returned.
An accepted retained loser with zero
announcements is not reported as a delivery failure. A withdrawal BGP did not
confirm keeps the route's original admission at the BGP instance that
accepted it, and the orchestrator also records
`doctor-redistribute-withdrawal-unconfirmed`: the next removal of the route or
reload of the rules withdraws it there again under the same admission.
<!-- source: internal/component/bgp/redistribute/consumer_diagnostic.go -- reportFailure -->
<!-- test: internal/component/bgp/redistribute/consumer_no_peer_doctor_test.go TestBGPConsumerNoPeerRaisesRedistribution -->
<!-- source: internal/component/bgp/redistribute/register.go -- redistribution event-code ownership -->


## Related tasks

- [Apply route policy](https://ze-software.net/release/master/guides/route-policy/) — Filter routes before they enter the system RIB.
- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.
- [Check policy results](https://ze-software.net/release/master/guides/bgp-policy/#verify-policy) — Inspect accepted and advertised routes.


## Feature overview

- [Route Redistribution](https://ze-software.net/release/master/features/#feature-redistribution) — Share selected connected and kernel routes with routing protocols.


## Implementation evidence

- [Connected Routes](https://ze-software.net/release/master/reference/feature-status/#feature-connected-routes) — Check support, known limits and tests.
- [Kernel Routes](https://ze-software.net/release/master/reference/feature-status/#feature-kernel-routes) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
