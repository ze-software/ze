# Static Routes

Ze supports static routes with ECMP, weighted load balancing, BFD-tracked
failover, blackhole, and reject. Routes are grouped under named tables for
policy-based routing support. A [network instance](#routes-in-a-network-instance) has
static routes of its own.

A route in the MAIN table is ranked against every other protocol that offers the
same prefix, and the winner is programmed by the FIB plugin. A route in a NAMED
table is programmed directly, through netlink or through VPP, because a named
table has only one writer and nothing to rank.

## Check a lab route

Use an isolated router with a reachable next hop. The [first example](#configuration)
changes the default route, so it can also change the path back to your terminal.
Record the existing default before trying it.

At the Ze prompt, run [`show rib static`](#cli). Look for the default prefix,
the intended next hop and a selected row. If it is missing, run
`show rib static | skipped` and read `skip-reason`. If the selected route is
[missing from the kernel](../production-diagnostics/index.md#11-kernel-route-missing),
check [which plugin writes it](#route-programming). Remove the lab route or
[restore the previous configuration](../config-editor/index.md#rollback) and check the default again.

## Configuration

All routes live under a named table. Use `default` for the main
routing table:

```ze
static {
    table default {
        route 0.0.0.0/0 {
            next hop 10.0.0.1
        }
    }
}
```

### Named routing tables

Define a named table inside the top-level `routing` block (`routing { table <name> { ... } }`) and place its
static routes inside its nested `static` container:

```ze
routing {
    table lns {
        id 100
        static {
            route 0.0.0.0/0 {
                next interface tun100
            }
        }
    }
}
```

The same prefix can appear in different tables independently.
Routes in non-default tables are not redistributed into BGP.

`static filter import` and `rib filter import` apply to the routes of the main
table and of network instances. Named-table routes bypass the Loc-RIB and go
directly to their configured backend, so neither import attachment filters them.
Use a main-table route when it must participate in Loc-RIB policy or compete with
another protocol.
<!-- source: internal/plugins/static/model.go -- throughLocRIB -->
<!-- source: internal/plugins/static/locrib.go -- applyProgrammed -->

Ze rejects reserved table IDs (0, 253-255 and 1000-3999). A 32-bit build also
rejects a table ID or route metric above 2147483647, because the netlink library
bindings carry both in a machine int and would otherwise install the route in
the main table at the kernel's default metric without reporting anything.
Ze's released targets are 64-bit, where the full uint32 range is available.

<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- typedef operator-table-id -->
<!-- source: internal/core/routingtable/registry.go — validateTableID, maxEncodableTableID -->
<!-- source: internal/plugins/static/config.go — validateRouteMetric, maxNetlinkInt -->

### Routes in a network instance

Write the routes of a [network instance](../network-instances/index.md) in a `static` block
inside the instance. There is no `table` around them, because the instance has one:

```ze
interface {
    ethernet customer {
        mac { match 00:00:5e:00:53:01; }
        unit 0 {
            ipv4 {
                address [ 192.0.2.1/24 ]
            }
        }
    }
}
network {
    instance red {
        table 1001
        interface [ customer ]
        static {
            route 0.0.0.0/0 {
                next hop 192.0.2.254
            }
        }
    }
}
```

Packets that arrive on `customer` now have a default route. Ze looks up the next hop in
the instance too, so it must be on a network of the instance. You do not need a
top-level `static` block. A next-hop `bfd` block opens a single-hop BFD session
in the route's own network instance, using a profile from the top-level `bfd`
block. Everything on this page that is true for a main-table route is true here,
except these two:

- An interface that you name must be in the instance. In the same way, a route of
  the main table or of a named routing table cannot name an interface of an
  instance. No route can name an instance as its interface, and a route of `red`
  cannot name `red`. To steer a prefix across instances at the routing lookup,
  use [`next-table`](#next-table-routes) (or a
  [cross-connect](../configuration-model/index.md#join-two-network-instances) for point-to-point
  links).
- Within the same instance, `redistribute` imports the instance's static routes
  into protocols running in that instance (`destination bgp`, `destination ospf`,
  `destination isis`), and `import` under `network` or `network instance` can leak
  them into another instance. See
  [Rules in a Network Instance](../redistribution/index.md#rules-in-a-network-instance) and
  [Cross-instance route leaking](../network-instances/index.md#cross-instance-route-leaking).

To see the routes, use `show rib static | limit table red`. If a routing table is
also named `red`, that command lists the routes of both. `show network instance red
rib static` lists those of the instance only.
<!-- source: internal/plugins/static/instance.go -- parseInstanceStaticRoutes -->
<!-- source: internal/plugins/static/inject.go -- setupBFDLocked -->
<!-- source: internal/plugins/static/register_interface_use.go -- init, inEachInstance -->
<!-- source: internal/core/networkinstance/interface_use.go -- deviceInInstanceRefusal -->

### Next-table routes

Use `next-table <instance>` to continue route lookup for a matching prefix in
another network instance (`default` or any declared `network instance <name>`).
This is valid in `static { table default { ... } }` and in
`network { instance <name> { static { ... } } }`:

```ze
network {
    instance surfprotect {
        table 1001
        static {
            route 192.0.2.0/24 {
                next-table default
            }
        }
    }
}
static {
    table default {
        route 10.1.0.0/24 {
            next-table surfprotect
        }
    }
}
```
<!-- source: internal/plugins/static/yang/ze-static-conf.yang -- case next-table -->

- **Named routing tables refuse `next-table`.** Routes under
  `routing { table <name> { static { ... } } }` sit outside network instances
  and bypass the shared Loc-RIB, so configuring `next-table` there is refused at
  validation and commit.
- **Direct self-loops and exact-prefix cycles are refused.** Ze rejects
  `default -> default`, `red -> red`, and any multi-instance cycle for the same
  canonical prefix (such as `red` `10.9.0.0/24 -> blue` and `blue`
  `10.9.0.0/24 -> red`), naming the cyclic prefix and participating instances.
- **Overlapping two-way `next-table` routes are allowed.** A configuration such
  as `surfprotect` `0.0.0.0/0 -> default` paired with `default`
  `10.1.0.0/24 -> surfprotect` uses distinct prefixes and validates cleanly;
  packets that bounce without matching a more-specific concrete route are dropped
  at the data-plane lookup depth limit (`fib-vpp` uses VPP's table lookup;
  `fib-kernel` programming for `next-table` requires Ze's Linux kernel).
<!-- source: internal/plugins/static/validate.go -- resolveAndValidateNextTables, detectNextTableCycle -->
<!-- source: internal/plugins/static/config.go -- nextTableInRoutingTableError -->

### Interface-only next-hops

For point-to-point links (PPPoE, GRE tunnels) where the next-hop is
the interface itself:

```ze
static {
    table default {
        route 0.0.0.0/0 {
            next interface pppoe0
        }
    }
}
```

This short form is what you type, and it is what the editor's `show`, `show
config` and the web config view display for a route through one interface.
`ze config fmt`, `show | compare`, the editor's change view and a saved file
in the hierarchical form never use the short form. They print the full block form:

```ze
static {
    table default {
        route 0.0.0.0/0 {
            next {
                interface {
                    pppoe0
                }
            }
        }
    }
}
```

Both forms read back to the same route, so you can type either one. The same
holds for `next hop 192.0.2.1`, which the full block form writes as a `hop
192.0.2.1` block inside `next`. A value after the interface name is its
weight, so `next interface pppoe0 3` is the one interface with weight 3. Two
interfaces print as one `interface` block with one row each, `interface {
pppoe0 3; pppoe1 1; }`, on the screen and in the file.
<!-- source: internal/component/config/serialize.go -- Serialize, Form, FormFile, FormScreen, Form.Serialize -->
<!-- source: internal/component/config/parser_list.go -- parseListInlineEntry -->

When the interface is a `pppoe-client` the configuration declares, the route
waits for the session rather than failing. It is committed while the session is
down (at boot, before the access concentrator answers, or in the same commit
that adds the client), and `show rib static` lists it with the next-hop inactive,
not selected and not skipped. Once the session's device is up, the route is installed through it;
when the session drops it is removed, and when the session comes back it is
installed again, with no reload. This holds in the main table and in a named
table. An interface the configuration does not declare is resolved at commit
as before: if no such device exists, the route is skipped with its reason and
retried on the next commit.

Interface-only next-hops do not support BFD profiles (BFD requires a
peer address). Weight is supported for ECMP:

```ze
static {
    table default {
        route 0.0.0.0/0 {
            next {
                interface pppoe0 { weight 3; }
                interface pppoe1 { weight 1; }
            }
        }
    }
}
```

### Mixed ECMP

Gateway and interface-only next-hops can coexist in the same route:

```ze
static {
    table default {
        route 0.0.0.0/0 {
            next {
                hop 10.0.0.1 { weight 3; }
                interface pppoe0 1
            }
        }
    }
}
```

When `pppoe0` is a declared `pppoe-client`, the group follows the session.
While the session is down the route goes through `10.0.0.1` alone; once it is
up, through both with their weights; after it drops, through `10.0.0.1` alone
again. The route is never withdrawn while one member is active.

### Multiple next-hops (ECMP)

All next-hops are installed simultaneously as a multipath route:

```ze
static {
    table default {
        route 10.0.0.0/8 {
            next {
                hop 192.168.1.1
                hop 192.168.1.2
                hop 192.168.1.3
            }
        }
    }
}
```

### Weighted ECMP

The `weight` field controls traffic distribution. Higher weight means
more traffic. Default is 1 (equal distribution).

```ze
static {
    table default {
        route 0.0.0.0/0 {
            next {
                hop 10.0.0.1 {
                    weight 3
                }
                hop 10.0.0.2 {
                    weight 1
                }
            }
        }
    }
}
```

This sends 75% of traffic via 10.0.0.1 and 25% via 10.0.0.2.

### BFD failover

Add a `bfd` block on each next-hop (optionally naming a profile from
top-level `bfd { profile ... }`, or omitting `profile` to use the BFD
defaults). When the BFD session goes down, that next-hop is removed from the
ECMP group and the route is reprogrammed with the remaining active next-hops.
When the session recovers, the next-hop is re-added.

```ze
bfd {
    profile wan-fast {
        detect-multiplier 3
        desired-min-tx 100000
        required-min-rx 100000
    }
}

static {
    table default {
        route 0.0.0.0/0 {
            next {
                hop 10.0.0.1 {
                    weight 3
                    bfd {
                        profile wan-fast
                    }
                }
                hop 10.0.0.2 {
                    weight 1
                    bfd {
                        profile wan-fast
                    }
                }
            }
        }
    }
}
```

If all BFD-tracked next-hops go down, the route is withdrawn entirely.

The session to a next-hop is single-hop and runs in the network instance of the
route. The daemon at startup, a commit,
a SIGHUP reload and `ze config validate` each refuse an enabled `bfd` block
while the `bfd` section is absent or sets `enabled false`, so BFD cannot be
removed from under a monitored route: remove or disable (`bfd { enabled false; }`)
the next-hop `bfd` blocks first. They also refuse a `bfd { profile ... }`
that names no profile under `bfd { profile ... }`, naming the profiles that
exist (the editor completes those names), and one whose profile sets `passive`,
because RFC 5881 §3 requires both ends of a single-hop session to be Active.
For a route inside a named network instance, the refusal names
`network instance <name> static route <prefix> next hop <addr>`. If BFD refuses
to open a session when a route applies (for example, an IPv6 next hop while
`bfd { bind-v6 false }` is set), the next hop stays active without BFD and
`show warnings` reports `doctor-static-bfd-untracked` naming the instance,
route, next hop, reason, and fix command.
<!-- source: internal/component/bfd/client/static/yang/ze-bfd-static-conf.yang -- grouping static-bfd-config -->
<!-- source: internal/plugins/static/register.go -- checkBFDProfiles, bfdNextHopPath -->
<!-- source: internal/plugins/static/inject.go -- setupBFDLocked, reportBFDRefusalLocked -->
<!-- source: internal/component/bfd/api/profile_check.go -- CheckProfile -->
<!-- source: internal/component/bfd/api/profile_reference.go -- profileReference -->

### Blackhole and reject

Blackhole silently discards matching packets. Reject discards and sends
an ICMP unreachable reply.

```ze
static {
    table default {
        route 192.0.2.0/24 {
            blackhole { }
        }
        route 198.51.100.0/24 {
            reject { }
        }
    }
}
```

### Local delivery routes (named tables, kernel-only)

Inside a named routing table (`routing { table <name> { static { ... } } }`), a
route may use the `local { interface <if>; }` action to program a Linux
`RTN_LOCAL` route (`proto 251`, `SCOPE_HOST` on IPv4) on that interface. This is
commonly paired with standalone `routing { rule <name> { ... } }` entries for transparent proxy
(TPROXY) interception so marked packets are delivered to local listening
sockets:

```ze
routing {
    table tproxy {
        id 100
        static {
            route 0.0.0.0/0 {
                local {
                    interface lo
                }
            }
            route ::/0 {
                local {
                    interface lo
                }
            }
        }
    }
}
```

- `local` is accepted only inside `routing { table <name> { static { ... } } }`;
  writing `local` under top-level `static { table default { ... } }` is refused
  by the schema.
- Named-table `local` routes bypass the Loc-RIB and are never redistributed to
  BGP or IGPs.
- Configuring `routing { table <name> { static { ... } } }` automatically loads the
  `static` plugin even when no top-level `static { }` block is written, and
  `show config running | implied` lists it.
- `local` programs Linux kernel netlink routes only (`ze:backend "kernel"`):
  configuring it under `interface { backend vpp; }` is refused at
  `ze config validate`, commit, reload, and daemon start.

<!-- source: internal/plugins/static/yang/ze-static-conf.yang -- augment /rt:routing/rt:table, case local -->
<!-- source: internal/plugins/static/backend_linux.go -- buildLocalNetlinkRoute, removeLocalRoute -->
<!-- source: internal/plugins/routingtable/register.go -- ConfigNeeds auto-load for nested static -->

### IPv6

IPv6 routes work the same way. For link-local next-hops, specify the
outgoing interface, which you declare under `interface`:

```ze
static {
    table default {
        route 2001:db8::/32 {
            next hop 2001:db8::1
        }
        route 2001:db8:1::/48 {
            next {
                hop fe80::1 {
                    interface uplink
                }
            }
        }
    }
}
```

### Route attributes

```ze
static {
    table default {
        route 172.16.0.0/12 {
            description "internal networks"
            metric 100
            tag 42
            next hop 10.0.0.1
        }
    }
}
```

- `description`: operator note (not programmed to kernel)
- `metric`: route metric (lower is preferred). In a named table it is the kernel
  route priority. In the main table and in a network instance the kernel priority is the route's
  [administrative distance](#administrative-distance), and the metric only
  decides between routes of equal distance
- `tag`: opaque value for route policy matching in redistribute

The tag is not programmed to the kernel, because Linux has no route tag
attribute. It travels with the route into redistribution, where it does two
things. A `redistribute { destination <proto> { import static { filters [ T ];
final deny; } } }` rule whose `policy { statement T { rule allow-tag { when { tag [ N ]; } action accept; } } }`
statement reads the tag imports only the routes carrying `N`. And when the route reaches OSPF, Ze
writes the tag into the External Route Tag of the AS-external LSA (RFC 2328
Appendix A.4.5), unless a `statement` rule on the `ospf filter export` chain
sets another tag with `set { tag ...; }`.
[OSPF redistribution](../ospf/index.md) shows the chain.

<!-- source: internal/plugins/static/inject.go -- emitRouteChangeID -->

The tag also rides on the path the route installs in the Loc-RIB, so a
`static filter import` or `rib filter import` chain can match it: a `statement`
rule with `when { tag [ 4242 ]; } action deny;` hides every static route tagged
4242 and leaves the others selected. A route with no `tag` leaf carries no
tag, so it never meets a `tag` condition; `tag 0` is a real tag.
[Route Policy at the Loc-RIB](../route-policy/index.md) covers the chains.
<!-- source: internal/plugins/static/locrib.go -- staticPath -->
<!-- source: internal/plugins/static/config.go -- parseRoute -->
<!-- source: internal/plugins/ospf/redistribute/export.go -- exportVerdict -->

## CLI

```
ze> show rib static
ze> show rib static | skipped
ze> show rib static | limit table lns
ze> show network instance red rib static
```

The last command lists the static routes of one
[network instance](../network-instances/index.md#run-a-command-in-one-instance).

`show rib static` lists every configured static route, in the main table, in
named tables and in network instances, the routes Ze skipped included, as rows of `show rib`: one row per
next hop, and one for a blackhole, reject, `next-table`, or `local` route (a `local` route sets
`attributes.forwarding-action` to `"local"` and top-level `interface` to its
configured interface; a `next-table` route sets `attributes.forwarding-action` to
`"next-table"` and `attributes.next-table` to the target instance name). A row is `selected` when
static installed that next hop. `table` is `default` for the main table, and
otherwise the name of the routing table or of the network instance. The static fields sit under `attributes`: the
`forwarding-action`, the next hop's `weight`, `bfd-profile` and `active` flag,
the route's `tag` and `description`, the `table-id` of a table other than the main one, and a skipped
route's `skip-reason`. `| skipped` keeps only the routes Ze could not program,
and the `| limit` keys of `show rib` narrow the rows as they do there.

Bare `show rib` lists only the routes the Loc-RIB holds, so it shows neither a
named-table route nor a skipped one: `show rib static` is where they appear.
<!-- source: internal/plugins/static/show_rib_provider.go -- ribProvider, ribRoute.appendRows -->

## Route programming

A route of the main table or of a network instance is programmed with `RTPROT_ZE`
(protocol 250) by the FIB plugin. A named-table route is programmed with `RTPROT_STATIC` (protocol 251) by
the static plugin itself. On config reload, the plugin computes the diff between
old and new routes and applies only the changes.

Kernel ECMP uses `RTA_MULTIPATH` with per-next-hop weight mapped from
the `weight` field (kernel weight = weight - 1). The kernel carries that share in
one octet, so a `weight` above 255 is capped at 255.

**A main-table route needs a FIB plugin, and Ze loads one for you.** The system
RIB selects the winner and a FIB plugin writes it. Write no `fib { ... }` block
and Ze loads the plugin for the data plane your config already selects at
`interface { backend }`: `fib-kernel` for `kernel`, which is the default, and
`fib-vpp` for `vpp`.

Write `fib { kernel { } }` or `fib { vpp { } }` when you want to set one of that
plugin's own leaves, or to pick a plugin other than the one Ze would load. Your
block always wins. Explicit `fib` blocks are checked against `interface backend`
at `ze config validate`, commit, reload, and daemon start (and reported by
`ze doctor` under `doctor-dataplane-mismatch`):

- `fib vpp` under `interface backend kernel` is refused with `set interface backend vpp`.
- `fib kernel` alone under `interface backend vpp` is refused with `set fib vpp`, because VPP's FIB would otherwise receive no routes. Writing `fib kernel` beside `fib vpp` is accepted so Linux keeps routes for the host's own traffic.

Ze loads that plugin at start for static routes in a named table too, also when no
route is in the main table. Static programs the named-table routes itself, and the
plugin writes every route that the system RIB selects. Named-table routes follow
the data plane selected by `interface backend` (`kernel` or `vpp`) and never
fall back to the kernel when `vpp` is selected. See
[Features by Data Plane](../dataplane-features/index.md).

When `fib-kernel` starts, it also turns on IPv4 and IPv6 forwarding in the kernel, so
the machine forwards packets between its interfaces. A value that you set wins. To keep
IPv4 forwarding off, write
`sysctl { setting net.ipv4.conf.all.forwarding { value 0; } }`. The IPv6 setting is
`net.ipv6.conf.all.forwarding`.
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- emitForwardingDefaults -->
<!-- source: internal/plugins/static/backend_linux.go -- newStaticBackendForDataPlane -->
<!-- source: internal/component/plugin/registry/dataplane_writer.go -- HeldNeedProducers -->
<!-- source: internal/component/config/dataplane_verdict.go -- evaluateFIBWriters -->

**When VPP does not answer**, Ze waits 10 seconds for the first named-table route
and then sends no other one in that commit. The commit succeeds, and main-table
routes are not affected. `ze show warnings` lists `doctor-static-vpp-timeout`
with the routes, and `show rib static | skipped` gives a `skip-reason` that says
VPP did not answer. A commit while the connection to VPP is lost does the same,
without the wait. VPP may or may not have the first route, because it can act
on the request later. Ze sends the routes again at the next commit that changes a
static route, a routing table, BFD or an interface, and when VPP reconnects. A
next hop that BFD holds down stays out of a route that Ze sends again. To send
the routes now, check that VPP answers (`vppctl show version`), then run
`ze request plugin restart static`. The warning goes away when VPP confirms the
routes. It also goes away when you change `interface backend`, because static no
longer programs routes in VPP. The log then names the routes that VPP may still
have.

`ze.vpp.reply-timeout` changes the 10 seconds
([environment variables](../environment-variables/index.md)). A value above about 6
seconds helps only while VPP still answers Ze's check that it is alive, and a
commit ends after 30 seconds whatever the value is.

When static runs as a separate process, it has no connection to VPP. It skips
every named-table route under `interface backend vpp`, and Ze reports
`doctor-static-vpp-channel` instead of the warning above.
<!-- source: internal/plugins/static/unanswered.go -- sendLocked, reprogramLocked, reportUnansweredLocked -->
<!-- source: internal/plugins/static/inject.go -- resentLocked, reportVPPChannelFailure -->

When your config selects a data plane no plugin programs, or one this build
was compiled without, ze refuses to start or reload it, and `ze doctor` reports
`doctor-plugin-no-dataplane-writer` at error severity beforehand, in the same
words, with the fix the refusal names. An explicit `fib { ... }` block is never
reported: its plugin is the writer.

## Administrative distance

`rib { distance { static N } }` decides which route the kernel forwards on when a
static route and a dynamic protocol both offer one prefix. Lower wins. The default
is 10, which beats eBGP at 20 and every IGP.

```ze
rib {
    distance {
        static 250
    }
}
```

At 250 a static route LOSES the prefix to an eBGP route at 20, and the kernel
forwards on the BGP next-hop. At 5 it keeps the prefix. The RIB looks the number
up each time it ranks, so a commit or reload that changes only the distance
re-ranks the routes already installed, and the kernel moves to the new winner.
The number applies to the routes of the main table and of network instances: a
named-table route has nothing to be ranked against.
<!-- source: internal/core/rib/locrib/distance.go -- resolvedDistance, Reselect -->
<!-- source: internal/component/sysrib/route_view_distances.go -- applyDistances -->

One route can carry its own distance, which wins over `static N` for that route
alone:

```ze
static {
    table default {
        route 10.0.0.0/8 {
            distance 3
            next hop 192.0.2.1
        }
    }
}
```

A reload that changes `rib { distance { static } }` leaves such a route at its
own number.
<!-- source: internal/plugins/static/config.go -- parseRouteDistance -->
<!-- source: internal/plugins/static/locrib.go -- staticPath -->

`show rib | best` reports the winner per prefix with the protocol that holds it.

## Redistribute

On a router with BGP configured, add this rule to import static routes
into BGP.

```ze-routing-redist-bgp
redistribute {
    destination bgp {
        import static
    }
}
```

Every route in the default table is redistributed, `blackhole` and `reject`
routes included, as FRR and BIRD do. A discard route is the usual way to
originate an aggregate: install `blackhole { }` for the covering prefix and
import it into BGP or OSPF, and the more specific routes keep forwarding.


## Related tasks

- [Track reachability](https://ze-software.net/release/master/guides/bfd/) — Choose BFD timers and check the session.
- [Steer traffic](https://ze-software.net/release/master/guides/policy-routing/) — Select a routing table from packet fields.
- [Inspect the system RIB](https://ze-software.net/release/master/guides/cli/#system-rib-commands) — Check which path Ze selected.


## Feature overview

- [Static Routes](https://ze-software.net/release/master/features/#feature-static-routes) — Set explicit next hops for destinations on the router.


## Implementation evidence

- [Static Routes](https://ze-software.net/release/master/reference/feature-status/#feature-static-routes) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
