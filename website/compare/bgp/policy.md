# Policy and route manipulation

## Policy & Route Manipulation

Ze uses composable in-process `policy { statement <name> }` blocks, alongside
built-in `next-hop:*` steps and optional external `<plugin>:<filter>` plugins,
to filter and modify routes in ordered import and export chains across BGP,
Loc-RIB, IGP export, and `redistribute`. Each direction lists chain members
under `filters` and requires `final accept;` or `final deny;`.

This import policy accepts only `203.0.113.0/24` with the single ASN 65001
in its path and sets the local preference to 200.

```ze
policy {
    prefix-list X {
        entry customer { prefix 203.0.113.0/24; }
    }
    as-path-list Y {
        entry "^65001$";
    }
    statement ALLOW-X-AND-Y {
        rule match-xy {
            when {
                prefix-list X;
                as-path Y;
            }
            set {
                local-preference 200;
            }
            action accept;
        }
    }
}
bgp {
    router-id 192.0.2.1;
    session { asn { local 65000; } }
    filter {
        import {
            filters [ ALLOW-X-AND-Y ];
            final deny;
        }
    }
}
```

Each `statement` holds ordered `rule <name>` entries with optional `when`
conditions (inline `prefix <cidr> { ge; le; }` alongside `prefix-list`,
`as-path` (a reference to an `as-path-list`), `community-match`, `reject-asn`, `as-path-length`, inline
communities, RPKI validation state, and route-source fields), optional
`set`/`del`/`increment`/`decrement` edits, and one of four actions: `accept`,
`deny`, `next`, or `continue`. Because `default` defaults to `continue`,
global `deny` guards, group taggers, and peer allow statements compose cleanly
in ordered chains, with multi-prefix UPDATE splitting when prefixes in one
UPDATE match rules with different attribute edits. External `<plugin>:<filter>`
members speak the versioned, batched `filter-update` RPC contract.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list statement -->
<!-- source: internal/component/bgp/policychain/chain.go -- Chain.run, rawOutcome, endFinal -->

<!-- comparison:policy -->

<!-- source: internal/component/bgp/plugins/filter_prefix/yang/ze-filter-prefix.yang -- leaf prefix-list -->
<!-- source: internal/component/bgp/plugins/filter_aspath/yang/ze-filter-aspath.yang -- list as-path-list -->
<!-- source: internal/component/bgp/plugins/filter_aspath_length/filter_aspath_length.go -- RunFilterAsPathLength -->
<!-- source: internal/component/bgp/plugins/filter_community_match/filter_community_match.go -- runFilterCommunityMatch -->
<!-- source: internal/component/bgp/plugins/filter_community/yang/ze-filter-community.yang -- container community -->
<!-- source: internal/component/bgp/policychain/statement_ops.go -- compileStatementRuleOps -->

An assignment replaces an attribute. A delta adds to or subtracts from the old
value. [bio-rd][bio-policy] documents MED and local preference assignments.
[GoBGP][go-policy] also documents signed MED changes and AS path length tests.
For ExaBGP, setting attributes on an injected route leaves decisions about learned routes to the application.

The per-protocol row compares where policy applies. It does not say that two
products treat a route the same way.

In Ze, BGP filters routes on import and export for each peer. For OSPF and IS-IS,
the import filter decides which routes enter Ze's routing table, and the export
filter decides which redistributed routes are advertised. Static and connected
routes have an import filter, and one more import filter covers routes from every
source. Ze marks this feature Experimental.
<!-- source: internal/core/rib/locrib/policy.go -- admit, PublishPolicy -->
<!-- source: internal/component/config/redistribute/yang/ze-redistribute-conf.yang -- list import -->

## Cross-Protocol Redistribute

Ze can import connected, static, L2TP, IS-IS and OSPF routes into BGP.
An import names a source under its destination protocol. To select one
address family, match it in a policy statement and apply that statement
to the import. For example, this configuration imports only IPv4 unicast
static routes into BGP.

```ze
bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
}
policy {
    statement V4 {
        rule v4 {
            when {
                family [ ipv4/unicast ]
            }
            action accept
        }
    }
}
redistribute {
    destination bgp {
        import static {
            filters [ V4 ]
            final deny
        }
    }
}
```

In the other direction, `import ibgp` and `import ebgp` select best paths
learned from internal or external peers. Use a BGP import policy to
filter routes when a peer announces them.

`import bgp` names Ze's own Loc-RIB and derives the peer-to-plugin delivery it
depends on, so no second binding is written by hand. A consumer that registers
after a producer emitted is replayed that producer's current set, so the outcome
does not depend on which protocol started first.
<!-- source: internal/component/config/redistribute/yang/ze-redistribute-conf.yang -- list destination, list import -->
<!-- source: internal/plugins/redistribute/redistribute.go -- subscribe, replayConsumers, handleBatch -->

Ze redistributes routes between IS-IS and BGP in both directions. IPv4 and
IPv6 share one SPF tree. [FRR][isisfr] also offers RFC 5120 Multi-Topology.
Ze does not implement it.
<!-- source: internal/plugins/isis/redistribute/consumer.go -- InjectRoute -->
<!-- source: internal/plugins/isis/spf/computer.go -- Computer.Run -->

Ze exports OSPFv2 routes into BGP and injects connected/static/BGP routes as Type 5 AS-External LSAs.
The [IGP comparison](../../igp/) covers OSPF and IS-IS themselves.
<!-- source: internal/plugins/ospf/redistribute/consumer.go -- InjectRoute -->
<!-- source: internal/plugins/ospf/redist_wiring.go -- InjectExternal -->
