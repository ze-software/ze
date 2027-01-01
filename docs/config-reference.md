# Configuration Reference

A concise reference for Ze's configuration syntax. For the full guide with
examples for every feature, see [guide/configuration.md](guide/configuration.md).

## Syntax

Ze uses a JUNOS-like hierarchical format. YANG-driven parsing: each config
node's type (leaf, leaf-list, container, list) determines how it is parsed.
Unknown keys are rejected with a suggestion for the closest valid key, or with
the keys the block accepts when none is close. A key ze
once accepted and has since retired is rejected with the spelling that replaces
it: `plugin`, `attach`, `process`, and `exabgp` point to `bus` endpoints and
participant `bus` blocks, `certificate-fingerprint` becomes
`ca <pki-ca-name>` on a `bus hub client` block, and the firewall `domain-group`,
`source-domain-group` and `destination-domain-group` point to
`policy address-group <name> { dns [ ... ]; }`, used as `@<name>`.
<!-- source: internal/component/config/tokenizer.go -- tokenizer for JUNOS-like syntax -->
<!-- source: internal/component/config/yang_schema.go -- schemaFromResolved lowers the linked schema for config parsing -->
<!-- source: internal/component/config/retired.go -- retiredKeywords, RetiredKeywordHint -->

| Element | Syntax | Example |
|---------|--------|---------|
| Blocks | `name { ... }` | `bgp { ... }` |
| Values | `key value` or `key value;` | `router-id 1.2.3.4` |
| Comments | `#` to end of line | `# this is a comment` |
| Lists | `[ item1 item2 ]` | `allow [ bgp:update bgp:state ]` |
| Strings | Unquoted or `"double quoted"` | `run "/usr/bin/my-plugin"` |
| Terminators | Optional semicolons | Both `router-id 1.2.3.4` and `router-id 1.2.3.4;` work |
| Inline blocks | `name { key value; key value; }` | `asn { local 65000; remote 65001; }` |

Indentation is not significant.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- BGP config YANG schema -->

## Minimal Example

```
bgp {
    router-id 1.2.3.4;
    session { asn { local 65000; } }

    group upstream {
        session {
            family {
                ipv4/unicast { prefix { maximum 1000000; } }
                ipv6/unicast { prefix { maximum 200000; } }
            }
        }

        peer transit-a {
            connection {
                local  { ip auto; }
                remote { ip 10.0.0.1; }
            }
            session { asn { remote 65001; } }
        }
    }
}

bus {
    endpoint rib { internal bgp-rib; }
}
```

### `rib { distance { } }`

The administrative distance of each protocol, which decides who wins when two
protocols hold the same prefix. Lower wins.

| Leaf | Default | Accepts |
|------|---------|---------|
| `connected` | 5 | 0..255 |
| `static` | 10 | 1..255 |
| `ebgp` | 20 | 1..255 |
| `ospf` | 110 | 1..255 |
| `isis` | 115 | 1..255 |
| `ibgp` | 200 | 1..255 |

The block is optional and the defaults apply without it. `connected` defaults to
5 so an operator can still override an interface route with a static route or
import filter at distance 1..4 when needed; only `connected` accepts 0 in this
container. On Linux, `fib-kernel` writes each route's resolved administrative
distance as its kernel metric (`RTA_PRIORITY`), matching FRR, so Ze routes
coexist cleanly with RA, DHCP, and management defaults (metric 0 or 1024). RFC
4271 mandates no values; these follow the Cisco and Juniper convention. The
former spelling `admin-distance`, and the separate `bgp { admin-distance { } }`
container, are both retired, and a config using either is refused with a message
naming this one.

A peer holds two containers. `connection` holds the transport settings: the
local and remote address, the port, MD5, and TTL security. `session` holds the
protocol settings: the AS numbers, the router ID, the address families, and the
capabilities. Both are inherited from the group.

An internal bus endpoint is a named entry whose `internal` leaf gives the
built-in plugin name, so one plugin can run under a chosen endpoint name or in a
separate process (`process separate;`).
<!-- source: internal/component/bgp/config/resolve.go -- ResolveBGPTree -->

## Inheritance

Three-level deep-merge for containers:

| Level | Scope | Example |
|-------|-------|---------|
| BGP | All peers | `bgp { router-id 1.2.3.4; }` |
| Group | Peers in group | `group upstream { timer { receive-hold-time 180; } }` |
| Peer | Single peer | `peer transit-a { timer { receive-hold-time 90; } }` |

Containers (like `capability`, `family`, `timer`) are deep-merged across levels.
Leaf values override at the more specific level.
<!-- source: internal/component/bgp/config/resolve.go -- ResolveBGPTree, inheritance merging -->

## Peer Settings

Peers are keyed by name: `peer <name> { }` where the name must start with a letter.

| Setting | Description | Required |
|---------|-------------|----------|
| `connection { remote { ip; } }` | Peer IP address, or `dynamic` on a group | Yes |
| `connection { local { ip; } }` | Local bind address (`auto` selects it) | Yes |
| `session { asn { local; remote; } }` | Local and remote AS number | Yes (or inherited) |
| `session { router-id }` | BGP router ID for this peer | No (inherits `bgp/router-id`) |
| `description` | Human-readable description | No |
| `timer { receive-hold-time; send-hold-time; keepalive; connect-retry; delay-open; }` | Timer container; `delay-open` is 0..240 seconds, default 0 (off) | No |
| `connection { remote { connect } }` | Initiate outbound TCP (`true`/`false`, default: `true`) | No |
| `connection { local { accept } }` | Accept inbound TCP (`true`/`false`, default: `true`) | No |
| `connection { remote { port } }` | Port Ze dials to reach the peer (default: 179) | No |
| `connection { local { port } }` | Port Ze listens on for this peer, on its own listener (default: 179) | No |
| `connection { md5 { password; } }` | TCP MD5 authentication (RFC 2385). The password is bound to `remote ip`, so set `remote ip` to the address the neighbor connects from | No |
| `connection { ttl { max; set; min; } }` | TTL security / GTSM (RFC 5082) | No |
| `capture { }` | Protocol event capture, off by default | No |
| `bus { send { to [ ... ]; } receive { from [ ... ]; } }` | Bus participants this peer feeds and accepts messages from | No |
<!-- source: internal/component/bgp/config/peers.go -- PeersFromTree -->

GTSM's no-decrement rule concerns locally originated control traffic crossing
the router's own output path (RFC 5082 Section 3), not transit packets.
The Linux proof captures a configured TCP dialer's SYN and payload at an
adjacent namespace over a routed veth link and checks TTL 255 on that egress.
Loopback TTL tests are calibration only.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- peer settings -->

To wait up to five seconds before sending OPEN, set this inside the peer,
group, or BGP block:

```
timer {
    delay-open 5
}
```

A peer OPEN ends the wait early. Otherwise timer expiry sends OPEN, so two
speakers that both delay do not wait forever. `delay-open 0` preserves immediate
OPEN transmission. Values above 240 are refused by the schema.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- leaf delay-open -->


## Capabilities

Configured under `capability { }` at any inheritance level.

| Capability | Config | Notes |
|------------|--------|-------|
| 4-byte ASN | `asn4 enable` | Mode enable (default), disable, require or refuse |
| Route Refresh | `route-refresh enable` | RFC 2918; mode enable, disable, require or refuse; absent means not advertised |
| Extended Message | `extended-message enable` | RFC 8654, raises max message to 65535 bytes; mode enable, disable, require or refuse |
| Graceful Restart | `graceful-restart { short-lived { restart-time 120; } }` | RFC 4724 / RFC 9494 (`short-lived`, `long-lived`) |
| ADD-PATH | `add-path { direction send/receive; }` | RFC 7911, with optional `limit { receive N; }` for PATHS-LIMIT |
| Extended Next Hop | `nexthop { ipv4/unicast ipv6; }` | RFC 8950, per-family NH mapping |
| BGP Role | `role { import provider; }`, set on the peer or group, not under `capability` | RFC 9234: provider, customer, rs, rs-client, peer |
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- capability definitions -->

## Address Families

Configured under `session { family { } }`. Each family requires a
`prefix { maximum N; }` block.

```
session {
    family {
        ipv4/unicast { prefix { maximum 1000000; } }
        ipv6/unicast { prefix { maximum 200000; } }
        l2vpn/evpn   { prefix { maximum 10000; } }
    }
}
```

IPv4/IPv6 unicast and multicast are built into the engine. Other families
(VPN, FlowSpec, EVPN, VPLS, BGP-LS, MPLS, MUP, MVPN, RTC) are loaded
automatically when you configure the corresponding family.
<!-- source: internal/component/bgp/plugins/nlri/ -- NLRI plugin registrations with Families field -->

### A Peer That Declares No Family

The block can be omitted. Such a peer advertises no Multiprotocol capability,
and RFC 4271 carries IPv4 unicast in the UPDATE message itself, so the session
exchanges IPv4 unicast. Ze negotiates that one family for it and sends the
End-of-RIB marker RFC 4724 Section 4 requires for it. The same rule applies to
the peer: a peer that advertises no Multiprotocol capability is read as
supporting IPv4 unicast.

A decode plugin attached to that peer fills the same gap. When the config
declares no family, Ze advertises the families decoded by plugins attached to
that peer; when no decode plugin is attached to the peer, Ze sends no
Multiprotocol capability and falls back to RFC 4271 implicit `ipv4/unicast`.
Config families win: a peer with a `family` block ignores plugin decode
families.
<!-- source: internal/core/bgp/capability/negotiated.go -- Negotiate treats a side with no Multiprotocol capability as advertising ipv4/unicast -->
<!-- source: internal/component/bgp/reactor/session_negotiate.go -- buildOpenFromSnapshot falls back to peer-attached plugin decode families -->

### Prefix Limits

The `prefix { }` block of one family holds the limit and what happens when the
peer crosses it.

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `maximum` | uint32, 1 to max | (none) | Hard maximum number of prefixes accepted |
| `warning` | uint32 | 90% of `maximum` | Warning threshold |
| `teardown` | boolean | `true` | End the session when `maximum` is crossed. `false` warns only |
| `count` | `offered` or `installed` | `offered` | Which prefixes the count holds |
| `idle-timeout` | uint16 seconds | `0` | Wait before reconnect after this family ended the session |
| `reconnect` | `never`, `backoff` or `timer` | (none) | What the peer does after this family ended the session |

`count offered` counts wire events: every announcement raises the count and
every withdrawal lowers it. A peer that re-announces one prefix to change an
attribute raises the count again, so the count can sit above the maximum.
`count installed` counts the set of prefixes the family currently holds, which
no re-announcement and no unmatched withdrawal can move.

Whatever `count` says, every family of every peer keeps that set: its size is
the peer's `routes-received` in `show bgp peer`, the routes the peer holds
before import policy. `count` chooses only which number the `maximum` judges.
During an RFC 7313 enhanced route refresh the set keeps the routes the peer has
not sent again until its End-of-Route-Refresh, then drops them, as the RIB does.

`idle-timeout` doubles on each repeat teardown, up to one hour. An unset
`reconnect` means `timer` when `idle-timeout` is more than 0, and `never` when
it is 0.

```
session {
    family {
        ipv4/unicast {
            prefix {
                maximum      1000000;
                count        installed;
                idle-timeout 60;
                reconnect    timer;
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container prefix -->

## Dynamic Peer Groups

A group whose `connection/remote/ip` is `dynamic` opens its own listening
socket and builds one peer for each accepted connection. The member inherits
the whole resolved group, its families, its filters and its `bus`
block included.

```
group ix {
    connection {
        local  { ip auto; }
        remote {
            ip        dynamic;
            connect   false;
            range     [ 198.51.100.0/24 2001:db8:1::/48 ];
            max-peers 500;
        }
    }
    session {
        asn { remote 65002; }
        family { ipv4/unicast { prefix { maximum 500000; } } }
    }
}
```

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `ip dynamic` | union with `enum dynamic` | (none) | Group level only. A peer that states it is skipped with a warning |
| `connect` | boolean | `true` | Must be stated as `false`. A dynamic group with no `connect` leaf is rejected |
| `range` | leaf-list of IP prefix | (none) | Accept a session from any address inside these prefixes. At least one is needed. A prefix that contains the address of a single peer is refused |
| `max-peers` | uint32, 1 to 100000 | `1000` | Maximum number of dynamic members of this group |

Overlapping ranges are resolved by longest prefix match. Each member is named
`dyn-<address>`.
<!-- source: internal/component/config/bgp_peer_in_range.go -- BGPPeersInRanges, RefuseBGPPeersInRanges -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container connection/remote -->

## Blackhole (RFC 7999)

The `blackhole { }` container states the RFC 7999 agreement on one BGP session,
in both directions. It is available at the `bgp`, `group` and `peer` levels.
Honoring is off by default.

```
peer transit-a {
    blackhole {
        communities [ blackhole 65001:666 ];
        prefixes    [ 192.0.2.0/24 ];
    }
}
```

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `communities` | leaf-list of string, cumulative | (none) | Communities that ask Ze to discard traffic sent toward a prefix this peer announces. `blackhole` and `65535:666` are one value |
| `prefixes` | leaf-list of string, cumulative | (none) | Prefixes this peer is authorized to blackhole within |

RFC 7999 Section 3.3 states two conditions and both must hold. A received route
is honored only when it carries a listed community and a listed prefix covers it
with an equal or shorter length. A container with neither list discards nothing.
A `prefixes` list with no `communities` list resolves the community to the
well-known `65535:666`, because naming those prefixes is the explicit
configuration directive Section 4 asks for. A stated `communities` list is taken
exactly, and `65535:666` is not added to it.

The same list gates the send side. `send bgp <sel> blackhole` and
`send bgp <sel> unicast <prefix> community 65535:666` reach only the sessions that
named the well-known value, and they name the refused peers when no selected
peer agreed.

An honored route becomes a discard route in the Linux FIB, or a drop in VPP. It
needs no next-hop and no pre-created static route.
<!-- source: internal/component/bgp/plugins/rib/yang/ze-rib.yang -- grouping blackhole-honor-fields -->

RPKI origin validation can reject a blackhole announcement, because a blackhole
prefix is as long as possible while the covering ROA carries its maxLength at the
aggregate. The `rpki { blackhole-exempt }` leaf answers that. It is available at
the `peer` and `group` levels only, and there is no global level for it.

```
peer transit-a {
    rpki { blackhole-exempt true; }
}
```

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `blackhole-exempt` | boolean | `false` | Keep a route carrying the BLACKHOLE community when its only validation fault is that the prefix is longer than a covering VRP allows |

The exemption is narrow. It applies only when a covering VRP names the route's
own origin AS and disagrees on nothing but length. A wrong origin AS stays
Invalid.
<!-- source: internal/component/bgp/plugins/rpki/yang/ze-rpki.yang -- grouping rpki-peer-policy -->

## Community Filters

The ingress community filter is available at the `bgp`, `group` and `peer`
levels, inside the existing `filter { }` container. It applies to external
sessions.

```
peer transit-a {
    filter {
        ingress {
            community {
                relation-tag          true;
                relation-function     3;
                scrub-own-ga          true;
                scrub-keep-function   [ 100 200 ];
                blackhole-propagation no-export;
            }
        }
    }
}
```

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `relation-tag` | boolean | `false` | Tag each received route with the relation this session has to the local AS (RFC 8195) |
| `relation-function` | uint32 | `3` | Function number the relation tag writes under the local AS |
| `scrub-own-ga` | boolean | `false` | Remove received communities whose Global Administrator is the local AS (RFC 7454 Section 11) |
| `scrub-keep-function` | leaf-list of uint32, cumulative | (none) | Function numbers a peer may still send under the local AS. An empty list keeps nothing |
| `blackhole-propagation` | `none`, `no-export` or `no-advertise` | `none` | Community added to a received route that carries BLACKHOLE, to bound how far it travels |

The `relation-function` number is never kept by `scrub-keep-function`, whatever
that list says. A kept relation function would let a peer state its own relation
to the local AS.

The existing `ingress { community { tag; strip; } }` and
`egress { community { tag; strip; } }` leaf-lists are unchanged.
<!-- source: internal/component/bgp/plugins/filter_community/yang/ze-filter-community.yang -- grouping community-filter-fields -->

## Transit-Leak Filter (`reject-asn`)

A `reject-asn` list names the ASNs that must not appear in a path exchanged with
a peer, and says WHERE in the AS_PATH each one is unacceptable. The type only
ever rejects, so the action is in the name. The list is an unordered reject set:
a route is rejected when any keyword matches, and there is no ordering between
them.

```text
policy {
    reject-asn NO-TRANSIT {
        indirect [ 174 701 3356 ];
        nth 2 {
            asn [ 3491 ];
        }
        regex    [ "^3356 174 " ];
    }
    statement reject-asn-NO-TRANSIT {
        rule allow-clean {
            when { reject-asn NO-TRANSIT; }
            action continue;
        }
        default deny;
    }
}

bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    peer transit-a {
        role {
            import peer;
        }
        filter {
            import {
                filters [ reject-asn-NO-TRANSIT ];
                final accept;
            }
            export {
                filters [ reject-asn-NO-TRANSIT ];
                final accept;
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->

| Keyword | Type | The listed ASN is |
|---------|------|-------------------|
| `direct` | leaf-list of uint32 | the peer we are talking to, prepends collapsed |
| `indirect` | leaf-list of uint32 | anything that is NOT the peer |
| `transit` | leaf-list of uint32 | past the peer and not the last |
| `origin` | leaf-list of uint32 | the last: it announced the route |
| `anywhere` | leaf-list of uint32 | at any position |
| `nth <n>` | keyed list, `asn` leaf-list | at collapsed position n, counted from us, 1-based |
| `regex` | leaf-list of string (1..512) | matched by an RE2 pattern over the whole flattened path |

`nth` counts runs, not tokens: a repeated ASN advances the collapsed index once,
so a peer cannot move which rule fires by prepending. A list with no keyword at
all is refused, because an empty list accepts everything.

A peer that declares an RFC 9234 `role` MUST name a `reject-asn` filter in each
chain the role binds, or name one prefixed with `inactive:` to record that the
session runs without the check. See [bgp-role.md](guide/bgp-role.md) for the
matrix and [architecture/bgp/filter-path-asn.md](architecture/bgp/filter-path-asn.md)
for the design.
<!-- source: internal/component/bgp/plugins/filter_path_asn/yang/ze-filter-path-asn.yang -- list reject-asn -->

## Policy Statements and Attribute Operations

A `policy { statement <name> }` block holds ordered `rule <name>` entries and
an optional `default` (`continue` by default, or `accept`/`deny`). Each rule
pairs optional `when` conditions (inline `prefix <cidr> { ge; le; }`, pure-data
`prefix-list`, `as-path`, `as-path-length`, `reject-asn`, `community-match`,
inline BGP `community`/`large-community`/`extended-community`,
`rpki-validation-state`, and route-source conditions) with optional `set`,
`del`, `increment`, or `decrement` operations and a mandatory `action`
(`accept`, `deny`, `next`, or `continue`). An absent `when` container matches
every route, and an unmatched rule steps to the next rule (or `default`).

```text
policy {
    statement scrub-med {
        rule drop-med-on-comm {
            when {
                community          [ 65001:100 ];
                large-community    [ 65001:100:200 ];
                extended-community [ target:65000:100 ];
            }
            del { med; }
            action continue;
        }
    }
}

bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
}
```

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `when/prefix` | keyed list (`prefix`, optional `ge`, `le`) | (none) | Inline CIDR prefix match (exact match when neither `ge` nor `le` is set) |
| `when/prefix-list` | string (`ze:reference`) | (none) | Match pure-data `policy { prefix-list }` (named entries, exact-match default) |
| `when/as-path` | string (`ze:reference`) | (none) | Match pure-data `policy { as-path-list }` (BGP only) |
| `when/community-match` | string (`ze:reference`) | (none) | Match pure-data `policy { community-match }` (BGP only) |
| `when/community` | leaf-list of string | (none) | Match the COMMUNITIES attribute (RFC 1997, BGP only) |
| `when/large-community` | leaf-list of string | (none) | Match the Large Communities attribute (RFC 8092, BGP only) |
| `when/extended-community` | leaf-list of string | (none) | Match the Extended Communities attribute (RFC 4360, BGP only) |
| `del/med` | empty | (none) | Remove the MULTI_EXIT_DISC attribute (RFC 4271 type 4) from the route (import only) |
| `action` | enum (`accept`, `deny`, `next`, `continue`) | mandatory | Rule decision when `when` holds |
| `default` | enum (`continue`, `accept`, `deny`) | `continue` | Statement fallback after the last rule |

`del { med; }` is the mechanism RFC 4271 Section 5.1.4 requires. It works on
an import chain only. An export chain refuses it at config load and logs why,
because RFC 4271 Section 9.1.2.2 makes MULTI_EXIT_DISC part of the decision
process (`doctor-bgp-modify-med-ignored`).

The `set { }` container holds `local-preference`, `med`, `origin`, `next-hop`,
`as-path-prepend`, and the community add and remove leaf-lists on BGP (and
`distance`, `tag`, `metric`, `metric-type` on Loc-RIB/IGP/redistribution). On a
BGP import chain, attaching an active `statement` carrying `set { as-path-prepend }`
is refused at config load (`ze config validate`, commit, boot, and reload) for
any peer or dynamic group whose effective `session { rs-client }` is `true`
(RFC 7947 Section 2.2.2.1) or whose effective `session { asn { local-options } }`
contains `no-prepend`; export-chain `as-path-prepend`, non-RS peers without
`no-prepend`, and deactivated (`inactive`) import references remain allowed.
The `del { }` container holds `med`. The `increment { }` and `decrement { }`
containers support `local-preference`, `med`, and `aigp`.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list statement -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- augment /policy:policy/policy:statement/policy:rule/policy:set -->
<!-- source: internal/component/bgp/config/statement_checks.go -- checkExportStatementMEDDelete, validateStatementImportASPathPrepend -->

### `bgp { defaults { attribute { } } }`

The value an `increment` or a `decrement` starts from when the route carries no
such attribute.

| Leaf | Default | Accepts |
|------|---------|---------|
| `med` | 0 | 0..4294967295 |
| `local-preference` | 100 | 0..4294967295 |

The block is optional and the defaults apply without it. RFC 4271 Section
9.1.2.2 supplies med's 0. Section 9.1.1 supplies no number for the degree of
preference and calls it a local matter, so 100 is a choice, and it is the value
FRR and BIRD use.

The leaves govern this arithmetic alone. A changed `med` does NOT move the
Decision Process, which compares an absent MULTI_EXIT_DISC as 0 whatever the
leaf holds, and `local-preference` does not supply the LOCAL_PREF an
eBGP-learned route carries into iBGP readvertisement. There is no `aigp` leaf:
RFC 7311 Section 4.1 removes a route with no AIGP TLV from consideration rather
than scoring it, so no number stands in for the absence.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container defaults -->

## Protocol Event Capture

A peer can write every inbound message to a bounded JSONL file as raw wire
bytes, together with the config operations applied while the capture runs.
`le test replay <file>` drives the same read path over the same input with an
injected clock. Capture is a diagnostic aid, so leave it off in steady state.

```
peer transit-a {
    capture {
        enabled      true;
        directory    /var/lib/ze/capture;
        maximum-size 100;
        on-limit     rotate;
    }
}
```

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `enabled` | boolean | `false` | Capture this peer's inbound protocol events |
| `directory` | string, 1 to 4096 characters | `/var/lib/ze/capture` | Directory holding the files, created if absent. One file per peer, named `bgp-<peer-address>.jsonl` |
| `maximum-size` | uint32 megabytes, 1 to 1024 | `100` | Hard cap on one capture file |
| `on-limit` | `rotate` or `stop` | `rotate` | `rotate` renames the file to `<file>.1` and starts a fresh one, so the newest events are kept. `stop` closes the file, so the oldest events are kept |

The file holds the peer's routing data. It holds no local secret: TCP MD5 keys
never reach the wire, and captured config payloads are redacted. Handle a
capture file like a routing-table dump. `ze doctor` reports whether the
directory is writable (`doctor-bgp-capture-directory`).
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container capture -->

## Bus Endpoints

Plugins and external programs are declared in the `bus { }` block as named
`endpoint` entries:

```
bus {
    endpoint rib { internal bgp-rib; }
    endpoint gr  { internal bgp-gr; }
    endpoint my-plugin {
        external { run "/path/to/binary"; }
        encoding json;
    }
}
```

An `internal` endpoint runs a compiled-in plugin as a goroutine inside the
daemon by default (`process in-daemon;`) via DirectBridge (zero IPC overhead).
Setting `process separate;` forks the running `ze` binary for that plugin over
TLS connect-back while keeping the same registration identity and grants.
An `external` endpoint runs a separate program Ze did not ship, with `run`,
optional `respawn`, `timeout`, and `on-exit` (`withdraw` default, or `keep` for
ExaBGP compatibility). `encoding` sets wire event encoding (`json` default, or
`text`). `internal` and `external` are mutually exclusive.

BGP itself is config-driven: if `bgp { }` is present, BGP loads. If not, ze
starts without BGP. The same mechanism works for `interface { }`, `firewall { }`,
and other top-level sections.
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- container bus, list endpoint -->
<!-- source: internal/component/plugin/server/startup_autoload.go -- config-driven plugin loading -->

## Message Bus Delivery

Every participant on the bus (BGP peers and groups, bus endpoints, and plugins
with their own configuration section) registers what messages it sends and
receives. With nothing written by the operator, every configured participant
sends and receives what it registered.

Write a `bus { }` block on a participant (or centrally under `bus { participant <path> { ... } }`
or directly on `bus { endpoint <name> { ... } }`) only when overriding defaults
— to narrow allowed message names, restrict destinations (`to`) or senders
(`from`), or filter by message tags:

```
peer transit-a {
    bus {
        receive {
            allow [ bgp:update ];
            from  [ /bus/endpoint/my-plugin ];
        }
        send {
            allow [ bgp:update bgp:state bgp:refresh ];
            to    [ /bus/endpoint/rib /bus/endpoint/my-plugin ];
        }
    }
}
```

| Field | Direction | Meaning |
|-------|-----------|---------|
| `receive > allow` | Inbound | Allowed message names (`<namespace>:<message>` or `cli:<path>`), or `none`. Absent allows every message the participant kind declared receiving |
| `receive > from` | Inbound | Allowed sender participant paths (short form, e.g. `/bgp/group/transit`, `/bgp/peer/edge1`, `/bgp/ip/198.51.100.7`, `/bus/endpoint/collector`), or `none`. Absent allows everybody |
| `receive > message <name>` | Inbound | Per-message `from` override (wins over block-level `from`) and `tag <name> [ <values> ]` filter |
| `send > allow` | Outbound | Allowed message names, or `none`. Absent allows every message the participant kind declared sending |
| `send > to` | Outbound | Destination participant paths replacing registered defaults whole (no add form), or `none`. Absent uses registered destinations |
| `send > message <name>` | Outbound | Per-message `to` override (wins over block-level `to`) and `tag <name> [ <values> ]` filter |

Common BGP message names include `bgp:update` (its `direction` tag, `received`
or `sent`, narrows it to one direction), `bgp:state`, `bgp:open`,
`bgp:notification`, `bgp:keepalive`, `bgp:refresh`, `bgp:negotiated`,
`bgp:eor`, `bgp:raw`, `bgp:congested`, `bgp:resumed`, `bgp:rpki`,
`bgp:listener-ready`, `bgp:update-notification`, `bgp:connected`, `bgp:fsm`,
and `bgp:signal`.

A `bus` block written on a group is inherited item by item by every peer of that
group, dynamic members included; any field a member writes replaces that field
from its group whole. `show event delivery` and `show config running | implied`
display the effective delivery graph alongside registered defaults.
<!-- source: internal/core/bgp/events/events.go -- event and send type names -->
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- grouping participant-bus -->

## Configuration Database

Ze stores configuration in a managed `database/` tree of netcapstring-framed
files beside the config file; a ZeFS blob is an artifact only. Configuration
is managed through an interactive editor with draft/commit workflow, not by
editing text files and sending SIGHUP (though SIGHUP reload is also supported).
<!-- source: internal/component/config/storage/open.go -- Open, detect -->

| Command | Purpose |
|---------|---------|
| `ze config edit` | Interactive editor with YANG-aware tab completion |
| `ze config validate <file>` | Validate a config file offline |
| `ze config import <file>` | Import a config file into the store |
| `ze config migrate <file>` | Rewrite a config in the set or hierarchical form |
| `ze signal reload` | Trigger config reload (same as SIGHUP) |
<!-- source: internal/component/config/cli/main.go -- config domain commands -->

## System Configuration

Ze contacts no outside server unless the configuration explicitly names it, and
Ze never reads `/etc/resolv.conf` at runtime on any platform. Every name lookup
routes through Ze's own DNS client (`system name-server` entries or learned
DHCP/PPPoE/RA servers; offline CLI commands read `system name-server` from
local `ze.conf` under `--system-name-server` > `ze.system.name-server` /
`ZE_SYSTEM_NAME_SERVER` > `ze.conf`, with explicit `ze config import-host-dns`
for one-shot host import). There are no built-in default servers for DNS, IRR
whois, PeeringDB, RIR delegation files, Flowtriq, container registries, NTP, or
AS name lookup; each outbound server entry also requires an explicit
`source-address` (`<ip>` or `auto`), and tab completion suggests known public
servers with comments. <!-- source: internal/core/network/source/lookup.go -- LookupHost, RegisterDNSClient --> <!-- source: internal/component/config/cli/import_host_dns.go -- cmdImportHostDNS -->

```
system {
    name-server 8.8.8.8 {
        source-address auto;
    }
    dns {
        timeout 5;
        cache-size 1000;
    }
    irr {
        server whois.radb.net;
        source-address auto;
    }
    peeringdb {
        url "https://www.peeringdb.com";
        source-address auto;
        margin 10;
    }
    rir {
        delegation-source ripencc {
            url "https://ftp.ripe.net/pub/stats/ripencc/delegated-ripencc-extended-latest";
            source-address auto;
        }
        delegation-source arin {
            url "https://ftp.arin.net/pub/stats/arin/delegated-arin-extended-latest";
            source-address auto;
        }
        delegation-source apnic {
            url "https://ftp.apnic.net/pub/stats/apnic/delegated-apnic-extended-latest";
            source-address auto;
        }
        delegation-source afrinic {
            url "https://ftp.afrinic.net/pub/stats/afrinic/delegated-afrinic-extended-latest";
            source-address auto;
        }
        delegation-source lacnic {
            url "https://ftp.lacnic.net/pub/stats/lacnic/delegated-lacnic-extended-latest";
            source-address auto;
        }
    }
    asn-lookup {
        zone asn.cymru.com;
    }
    update-check {
        url "https://archive.example.com/ze/version.json";
        source-address auto;
        interval 3600;
    }
}
```

| Block / leaf | Default | Description |
|--------------|---------|-------------|
| `system name-server <addr> source-address` | (none) | Static router DNS server and outbound `source-address` (`<ip>` or `auto`). Tab completion offers 40 known public DNS servers with comments. |
| `system irr server`, `source-address` | (none) | Whois server and outbound `source-address` required when any BGP or firewall IRR filter is configured. Tab completion offers `whois.radb.net`, `rr.ntt.net`, and `rr.arin.net`. |
| `system peeringdb url`, `source-address` | (none) | PeeringDB API base URL and outbound `source-address` required when an IRR filter resolves a bare AS number or when running `resolve peeringdb` / `update bgp peer <sel> prefix`. Tab completion offers `https://www.peeringdb.com`. |
| `system rir delegation-source <reg>` | (none) | Per-registry `url` + `source-address` or local `file` (`ripencc`, `arin`, `apnic`, `afrinic`, `lacnic`). All five registries are required for `country` address groups (and all five `url` + `source-address` entries for `update resolve rir`). Tab completion on `url` offers each registry's published HTTPS URL. |
| `system asn-lookup zone` | (none) | DNS zone (1-181 chars) for AS names (`AS<n>.<zone>`) and IP origin lookups (`origin.<zone>`, `origin6.<zone>`) through the router's DNS servers (no `source-address` needed). Tab completion offers `asn.cymru.com`. When unset, web and looking glass pages show bare AS numbers with no warning and send no DNS queries. |
| `system diagnostics drift-interval` | `300` | Seconds (0-86400) between two background checks that the dataplane holds what Ze programmed. Drift raises the warning `doctor-dataplane-drift`. `0` turns the background checks off. Overridden by `ze.system.diagnostics.drift-interval` and `--system-diagnostics-drift-interval`. |

<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system config, name-server, peeringdb, rir, asn-lookup, diagnostics -->
<!-- source: internal/plugins/irr/yang/ze-irr-conf.yang -- system irr server, source-address -->
<!-- source: internal/component/config/system/register_known_servers.go -- knownDNSServerValues, knownASNLookupZoneValues -->

### Firmware Update Check

The `update-check` block configures periodic version checking against a remote manifest.
Ze fetches the URL and compares the remote version against its own release version
(comparison of Ze's `YY.WW.DR` release names by ISO week-year, ISO week, ISO weekday, then build within the day, which nightlies and releases share, the same order as comparing the 8-character names as text; non-release development stamps never self-upgrade).

Each request includes an `X-Ze-Arch` header (e.g., `linux/arm64`) so the server can
reject requests from incompatible architectures.

The remote endpoint must serve a JSON object with a `version` field:

```json
{"version": "26.20.71"}
```

| Leaf | Default | Description |
|------|---------|-------------|
| `url` | (none, feature disabled) | HTTPS URL of the version manifest. HTTP allowed only for localhost. |
| `interval` | 86400 (daily) | Check interval in seconds (range: 60 to 604800). |
| `auto-apply` | false | Enable automated signed release archive download, SHA-256 verification, and version-directory staging. |
| `spread` | 3600 | Maximum random delay in seconds before download (deterministic per device+version). |
| `maintenance-window/start` | (none) | Start of version-directory installation window (HH:MM). |
| `maintenance-window/end` | (none) | End of version-directory installation window (HH:MM). Midnight crossing is valid. |
| `restart/time` | (none) | Scheduled restart time (HH:MM). Use `restart { immediate; }` for immediate. |

When a newer version is detected, a warning appears in `show warnings` and `show system update`.
With `auto-apply false` (default), Ze only reports availability. With `auto-apply true`, Ze downloads
the signed release archive into `<prefix>/lib/ze/`, verifies its SHA-256, unpacks and atomically
publishes a new version directory at `<prefix>/lib/ze/<release>/` beside the running version (with no
in-place replacement and no `.prev` backup), and restarts through `<prefix>/bin/ze` with `ZE_VERSION`
removed. To roll back, stop the service, remove the unwanted release with `ze uninstall version <release>`,
and start the service. See [guide/self-update.md](guide/self-update.md) for the full guide.

### Serving Updates

Ze includes a built-in command to serve a signed version manifest and release archive from build/release infrastructure:

```
ze update serve --archive /path/to/ze_26.49.41_linux_amd64.tar.gz --listen :8080
```

This starts a minimal HTTP server with three endpoints:

| Endpoint | Description |
|----------|-------------|
| `GET /` | Index page showing version, architecture, and available endpoints |
| `GET /version.json` | Signed manifest envelope (`statement`, `signature`, `paused`). Returns 404 if the request's `X-Ze-Arch` header does not match the server's architecture. |
| `GET /<goos>/<goarch>` | The signed release archive (`.tar.gz`) for that platform (e.g., `GET /linux/arm64`) |

The architecture check ensures a router only sees an update when a matching binary is
available. A mismatched request (e.g., `arm64` router checking an `amd64` server) gets
a 404, which the checker logs as "check failed" and retries at the next interval.

Run it on a build server after compiling Ze so that deployed routers can check for updates.
The router's web interface does not expose its own version (to avoid helping attackers fingerprint the device).

### PKI Certificate Store

```
pki {
    ca corp-root {
        certificate "<PEM or base64-DER>";
    }
    certificate lan {
        certificate  "<PEM or base64-DER>";
        intermediate [ "<PEM or base64-DER>" ];
        private-key  "<PEM or base64-DER>";
    }
}
```

X.509 certificates and private keys for IPsec and TLS. Each value is a PEM
document, quoted, with its header lines and line breaks kept, or the same
material as base64-encoded DER on one line. A value that opens `-----BEGIN` is
read as PEM and a broken one is refused as PEM, so a truncated paste is never
reported as a base64 error. The private key is stored as `$9$` in the config
file and is decoded on load. PKCS8, SEC1 (ECDSA) and PKCS1 (RSA) key encodings
are read.

| Node | Type | Description |
|------|------|-------------|
| `ca <name> { certificate }` | string, mandatory | Trusted CA certificate, PEM or base64 DER |
| `certificate <name> { certificate }` | string, mandatory | Device certificate, PEM or base64 DER |
| `certificate <name> { intermediate }` | leaf-list of string, ordered | Intermediate CAs, PEM or base64 DER, in order from the issuer of this certificate toward the trust anchor |
| `certificate <name> { private-key }` | string, sensitive | Private key for the device certificate, PEM or base64 DER |

RFC 7296 Section 3.6 asks an implementation to be able to send up to four X.509
certificates. This device certificate plus three intermediates is that maximum.

Certificates are validated at commit time. Health monitoring reports expiry
warnings (30 days) and errors (expired).
<!-- source: internal/component/pki/yang/ze-pki-conf.yang -- container pki -->

### TLS Listeners

The web server, the looking glass, and the DoT and DoH listeners of `as112` and
`geodns`, serve a certificate named in the PKI store. Each listener sends the
leaf certificate and every intermediate the store entry holds, so a client can
build the full chain.

```
environment {
    web {
        enabled     true;
        certificate lan;
        server main { ip 0.0.0.0; port 3443; }
    }
    looking-glass {
        enabled     true;
        certificate lan;
        server main { ip 0.0.0.0; port 8443; }
    }
}

service {
    as112  { tls { certificate lan; } }
    geodns { tls { certificate lan; } }
}
```

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `environment/web/certificate` | string, 1 to 255 characters, `[A-Za-z0-9._-]` | (none) | PKI store entry served on the HTTPS listener |
| `environment/looking-glass/certificate` | string, same pattern | (none) | PKI store entry served on the looking glass |
| `service/as112/tls/certificate` | string, same pattern | (none) | PKI store entry served on DoT and DoH |
| `service/geodns/tls/certificate` | string, same pattern | (none) | PKI store entry served on DoT and DoH |

An unset `certificate` means Ze generates a self-signed certificate and serves
that. A name the store does not hold, or an entry with no private key, stops the
listener. On the web listener and on the looking glass, Ze exits at startup and
names the certificate. A reload that names one is rejected as a whole. Ze never
falls back to a self-signed certificate for a configured name.

On both of those listeners a reload rotates the material through a per-handshake
lookup, with no rebind. The environment variables `ze.web.certificate` and
`ze.looking-glass.certificate` override the config file.

The looking glass reads a certificate from the PKI store, which needs no
`database/` store. The `database/` store holds the self-signed certificate only.

For `as112` and `geodns`, `certificate` and the older `cert-file` / `key-file`
pair are mutually exclusive, and setting both is a configuration error. The PKI
store lives in the hub process, so an externally started `as112` or `geodns`
cannot resolve a store name. Its secure listeners then do not start and the
error is logged. Cleartext DNS is unaffected.
<!-- source: internal/component/web/yang/ze-web-conf.yang -- leaf certificate -->
<!-- source: internal/component/lg/yang/ze-lg-conf.yang -- leaf certificate -->
<!-- source: internal/plugins/as112/yang/ze-as112-conf.yang -- container tls -->
<!-- source: internal/plugins/geodns/yang/ze-geodns-conf.yang -- container tls -->

### IPsec VPN

```
vpn {
    ipsec {
        tunnel <name> {
            ike {
                version 2;
                proposal <name> { encryption aes256gcm16; dh-group modp2048; prf sha256; }
                remote-address <ip>;
                authentication { method certificate; certificate <pki-name>; ca-certificate <pki-name>; }
                dpd { interval 30; timeout 120; }
            }
            child <name> {
                esp-proposal { encryption aes256gcm16; }
                local-ts <cidr>;
                remote-ts <cidr>;
                start-action auto;
            }
        }
    }
}
```

Native IKEv2 engine with XFRM dataplane. See [guide/configuration.md](guide/configuration.md) for the full reference.
<!-- source: internal/component/ike/ipsec/config.go -- IPsec config parser -->

#### Virtual IP pools

```
vpn {
    ipsec {
        remote-access {
            pool <name> { range <ipv4-cidr>; range6 <ipv6-cidr>; dns <address>; }
        }
        site-to-site {
            peer <name> { connection-type respond; virtual-ip-pool <name>; }
        }
    }
}
```

A `respond` peer whose `virtual-ip-pool` names a pool is leased one inner address
per family from it in IKE_AUTH, answered in a CFG_REPLY with the pool's DNS
servers, and its Child SAs are narrowed to that address. `range` takes /8 to /30,
`range6` /48 to /126. Commit refuses overlapping pools, an unknown pool name, an
empty `virtual-ip-pool` name, the leaf on a peer that is not `respond`, traffic
selectors whose remote prefixes do not
cover the pool, and a `domain` leaf, which Ze does not support. See [guide/ipsec.md](guide/ipsec.md).
<!-- source: internal/component/ike/ipsec/config.go -- parseVirtualIPPool -->
<!-- source: internal/component/ike/ipsec/validate.go -- validateVirtualIPPools, ValidateVirtualIPPoolBindings -->
<!-- source: internal/component/ike/engine/cp.go -- assignVirtualIP, buildCFGReply -->

### XFRM Interfaces

```
interface {
    xfrm <name> {
        if-id <N>;
        unit main {
            ipv4 { address [ <cidr> ]; }
        }
    }
}
```

Route-based IPsec. The `if-id` must match the IPsec SA's interface ID.

### Bond Interfaces

Configure link aggregation and IEEE 802.3ad LACP interfaces under
`interface bond <name>` (`ze:os "linux"`, `ze:backend "kernel vpp"`). Bonds work
on the Linux kernel and on VPP. See
[Bond Interfaces](guide/configuration.md#bond-interfaces-link-aggregation-and-lacp).
<!-- source: internal/plugins/iface/vpp/bond.go -- CreateBond -->
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- list bond -->

| Leaf / container | Type / values | Default | Backend |
|---|---|---|---|
| `name` | `string` (1..15 chars, no `/`, space, or `..`) | required key | `kernel vpp` |
| `member` | `leaf-list string` (`configured-interface`, Ethernet only) | empty | `kernel vpp` |
| `mode` | `802.3ad`, `active-backup`, `balance-xor`, `broadcast`, `balance-rr` | `802.3ad` | `kernel vpp` |
| `hash-policy` | `layer2`, `layer2+3`, `layer3+4`, `encap2+3`, `encap3+4`, `vlan+srcmac` | `layer2+3` | `kernel vpp` (VPP refuses `encap2+3`, `encap3+4`, `vlan+srcmac` at verify) |
| `min-links` | `uint16` (`<= len(member)` when members exist) | `0` | `kernel` |
| `primary` | `string` (`configured-interface`, must be in `member`, `active-backup` only) | unset | `kernel` |
| `primary-reselect` | `always`, `better`, `failure` (`active-backup` only) | `always` | `kernel` |
| `fail-over-mac` | `none`, `active`, `follow` | `none` | `kernel` |
| `miimon` | `uint32` (ms, `0` disables MII polling) | `100` | `kernel` |
| `up-delay` | `uint32` (ms, multiple of `miimon` when `miimon > 0`) | `0` | `kernel` |
| `down-delay` | `uint32` (ms, multiple of `miimon` when `miimon > 0`) | `0` | `kernel` |
| `lacp/rate` | `slow` (30 s), `fast` (1 s) (`802.3ad` only) | `slow` | `kernel vpp` |
| `lacp/mode` | `active`, `passive` (`802.3ad` only) | `active` | `kernel vpp` |
| `lacp/system-priority` | `uint16` (`1..65535`, `802.3ad` only) | `65535` | `kernel` |
| `lacp/select` | `stable`, `bandwidth`, `count` (`802.3ad` only) | `stable` | `kernel` |

`list bond` also includes `interface-l2` (with `offload`), `interface-unit`,
`qos-maps` on `bond/unit`, CoS augments on `bond` and `bond/unit`, and VRRP
augments on `bond/unit/ipv4` and `bond/unit/ipv6`.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- list bond, qos-maps augment on bond/unit -->
<!-- source: internal/component/iface/config_bond_verify.go -- verifyBonds, verifyBondVPPHashPolicy, verifyBondNumericBounds -->
<!-- source: internal/plugins/cos/yang/ze-cos-conf.yang -- bond and bond/unit augments -->
<!-- source: internal/plugins/vrrp/yang/ze-vrrp-conf.yang -- bond/unit/ipv4 and bond/unit/ipv6 augments -->

### IPv6 Router Advertisements

Ze sends Router Advertisements (RFC 4861) on an interface unit, which is the
role radvd fills on other systems. The container is Linux and kernel backend only. A
`backend vpp` tree that carries it is rejected at config verify.

```
interface {
    backend kernel;
    ethernet lan {
        mac { match 00:00:5e:00:53:01; }
        unit 0 {
            ipv6 {
                address [ 2001:db8:1::1/64 ];
                forwarding true;
                router-advertisement {
                    enabled true;
                    maximum-interval 900;
                    minimum-interval 300;
                    router-lifetime 1800;
                    hop-limit 64;
                    managed false;
                    other-config false;
                    prefix 2001:db8:1::/64 {
                        on-link true;
                        autonomous true;
                        valid-lifetime 86400;
                        preferred-lifetime 43200;
                    }
                    rdnss {
                        server [ 2001:db8:1::53 2001:db8:1::54 ];
                        lifetime 3600;
                    }
                }
            }
        }
    }
}
```

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `enabled` | boolean | `false` | Send advertisements on this unit |
| `maximum-interval` | uint16 seconds, 4 to 1800 | `600` | Longest wait between unsolicited advertisements |
| `minimum-interval` | uint16 seconds, 3 to 1350 | `200` | Shortest wait between unsolicited advertisements |
| `router-lifetime` | uint16 seconds, 0 to 9000 | `1800` | How long hosts keep Ze in their default router list. 0 means Ze is no default router, and the prefixes and resolvers still apply |
| `hop-limit` | uint8 | `64` | Hop limit hosts use on their own packets |
| `managed` | boolean | `false` | The M flag: hosts get addresses from DHCPv6 |
| `other-config` | boolean | `false` | The O flag: hosts get other settings from DHCPv6 |
| `reachable-time` | uint32 milliseconds, 0 to 3600000 | `0` | AdvReachableTime. 0 states no value |
| `retransmit-timer` | uint32 milliseconds | `0` | AdvRetransTimer. 0 states no value |

Each `prefix` list entry is keyed by the prefix:

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `on-link` | boolean | `true` | The L flag: hosts treat addresses in this prefix as on-link |
| `autonomous` | boolean | `true` | The A flag: hosts build addresses from this prefix by SLAAC |
| `valid-lifetime` | uint32 seconds | `2592000` | How long the prefix stays valid. 30 days by default |
| `preferred-lifetime` | uint32 seconds | `604800` | How long addresses from it stay preferred. It must not exceed `valid-lifetime` |

SLAAC needs a 64-bit prefix (RFC 4862 Section 5.5.3). The `rdnss` container
advertises resolvers with the RFC 8106 option:

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `server` | leaf-list of IPv6 address, at most 8 | (none) | Resolver addresses, all sharing one lifetime |
| `lifetime` | uint32 seconds | (none) | How long hosts may use these resolvers |

An unset `lifetime` sends 3 x `maximum-interval`, the value RFC 8106
Section 5.1 recommends. A `lifetime` of 0 tells hosts to stop using the
resolvers, which is why 0 is not the default: Ze could not otherwise tell an
operator retiring a resolver from one who set nothing.

Sending is separate from accepting. Set `forwarding true` on an advertising
interface, and leave `accept-ra` at 0 unless the same interface also learns
from another router. While any unit sets `forwarding true`, Ze also holds
`net.ipv6.conf.all.forwarding` at 1, because Linux forwards no IPv6 packet
without it. The kernel copies that switch into every device's `forwarding`;
Ze then writes back each unit's own `forwarding` leaf, so a unit set to false
stays a host.
`ze doctor` reports `doctor-iface-ra-forwarding` for an advertising interface
whose `net.ipv6.conf.<dev>.forwarding` is 0, or whose kernel forwards no IPv6
(`all.forwarding` 0 and the device's `force_forwarding` not 1).

There is no show command for this. Router Advertisements are observed through
Prometheus: `ze_iface_ra_sent_total{interface}` counts every advertisement, and
`ze_iface_ra_solicited_total{interface}` counts the subset that answers a Router
Solicitation.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- container router-advertisement -->
<!-- source: internal/plugins/iface/ra/sender_linux.go -- Router Advertisement send loop -->

### Interface Route Priority

`route-priority` is the metric of a default route the unit learns, from DHCP, a
Router Advertisement, or IPCP on a PPPoE client. Lower values are preferred.

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `interface { <kind> <name> { unit <u> { route-priority } } }` | uint32, 0 to 4294966271 | `254` | Metric for default routes learned on this unit |
| `interface { pppoe-client <name> { route-priority } }` | uint32, 0 to 4294966271 | `254` | Metric for the default route installed after IPCP completes |

The default was 0 in earlier releases. 254 ranks a learned default below a
static or protocol-learned one. On link-down the metric is raised by 1024, which
deprioritizes the interface.

For a router found by Router Advertisement, Ze installs the default route only when the
unit writes both `route-priority` above 0 and `ipv6 accept-ra 2`. Otherwise the kernel
handles it.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- leaf route-priority -->
<!-- source: internal/component/iface/register.go -- writtenRoutePriorities -->

### RPKI ASPA Policy

```
bgp {
    router-id 192.0.2.1;
    session {
        asn {
            local 65000;
        }
    }
    rpki {
        aspa {
            validation true;
            action {
                invalid reject;   # reject | log-only | accept
            }
        }
    }
}
```

ASPA path verification with configurable policy enforcement. Requires RTR v2 cache server.
The `action` block can also be set per-peer or per-group (peer > group > global, per leaf).

### Subscriber Authentication

PPPoE and L2TP each carry the same authentication pair. The credential is
verified by the shared `l2tp-auth-local` or `l2tp-auth-radius` handler.

```
pppoe {
    auth-method   chap-md5;
    allow-no-auth false;
}

l2tp {
    auth-method   chap-md5;
    allow-no-auth false;
}
```

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `auth-method` | `none`, `pap`, `chap-md5` or `ms-chap-v2` | `chap-md5` | PPP Auth-Protocol method first advertised in the LCP Configure-Request |
| `allow-no-auth` | boolean | `false` | Let LCP negotiation finish with no Auth-Protocol |

Set `auth-method none` only together with `allow-no-auth true`. With the default
`allow-no-auth false`, a peer that rejects every configured method is
disconnected rather than accepted with no authentication.
<!-- source: internal/component/l2tp/pppoe/yang/ze-pppoe-conf.yang -- leaf auth-method -->
<!-- source: internal/component/l2tp/yang/ze-l2tp-conf.yang -- leaf auth-method -->

### L2TP RADIUS NAS-Port-Id

An LNS has no physical port, so Ze composes the RFC 2869 Section 5.17
NAS-Port-Id from a template. It is resolved once per session, so the
Access-Request and every accounting record of one session carry the same text
and a billing system can join them.

```
l2tp {
    auth {
        radius {
            nas-identifier     "bng-1";
            nas-port-id-format "{nas-id}:{tunnel-id}.{session-id}";
        }
    }
}
```

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `nas-port-id-format` | string, 1 to 253 characters | (none) | Template for NAS-Port-Id. Unset sends no attribute |

The placeholders are `{nas-id}`, `{tunnel-id}` and `{session-id}`, and every
other character is copied. The 253-octet limit is the largest value a RADIUS
attribute can carry (RFC 2865 Section 5). Three templates are refused at commit
time: one naming an unknown placeholder, one using `{nas-id}` with no
`nas-identifier` set, and one whose widest resolution passes 253 octets because
the `nas-identifier` it expands is long.
<!-- source: internal/component/l2tp/plugins/authradius/yang/ze-l2tp-auth-radius-conf.yang -- leaf nas-port-id-format -->

### L2TP RADIUS server ports

Each `server` entry under `l2tp auth radius` has two destination ports on one
address. The Access-Request goes to `port`, and every Accounting-Request goes
to `accounting-port`.

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `port` | uint16, 1 to 65535 | 1812 | Destination of the Access-Request packets |
| `accounting-port` | uint16, 1 to 65535 | 1813 | Destination of the Accounting-Request packets (RFC 2866 Section 3) |

A server that takes both kinds on one socket needs `accounting-port` set to the
same value as `port`.
<!-- source: internal/component/l2tp/plugins/authradius/yang/ze-l2tp-auth-radius-conf.yang -- leaf accounting-port -->
<!-- source: internal/component/l2tp/plugins/authradius/config.go -- parseConfigFromTree -->

### RADIUS answer signing (BlastRADIUS)

Ze puts a Message-Authenticator first in every Access-Request it sends, on the
admin login path and the subscriber path alike, and no leaf turns that off
(draft-ietf-radext-deprecating-radius-10 Section 4.2). What a server row
decides is whether an UNSIGNED answer from that server is accepted.

| Leaf | Where | Default | Description |
|------|-------|---------|-------------|
| `require-message-authenticator` | each `server` under `system authentication radius` and under `l2tp auth radius` | true | Discard an Access-Accept, Access-Reject, Access-Challenge or Protocol-Error from this server that carries no Message-Authenticator, before its Response Authenticator is checked (Section 4.6). Set it false only for a server that cannot sign its answers |
| `coa-require-message-authenticator` | `l2tp auth radius` | false | Discard a CoA-Request or Disconnect-Request that carries no Message-Authenticator. This leaf was `require-message-authenticator` at the same level; the old spelling is refused |

Each discard steps `ze_radius_unsigned_response_discards_total{server}` and
logs a rate-limited warning naming the server and the leaf. `ze doctor` reports
a server that answers only unsigned (`doctor-radius-admin-unsigned-response`,
`doctor-radius-unsigned-response`).
<!-- source: internal/component/radius/yang/ze-radius-conf.yang -- leaf require-message-authenticator -->
<!-- source: internal/component/l2tp/plugins/authradius/yang/ze-l2tp-auth-radius-conf.yang -- leaf require-message-authenticator, leaf coa-require-message-authenticator -->
<!-- source: internal/component/radius/client.go -- dispatchResponse, discardUnsignedResponse -->

## Removed Syntax

| Form | State |
|------|-------|
| `env` at the top level | Parse error. `unknown top-level keyword: env` |
| `plugin` top-level block | Retired. Replaced by `bus { endpoint <name> { ... } hub { ... } }` |
| `attach` / `process` on a peer or group | Retired. Participants send and receive registered messages by default; override with `bus { send { ... } receive { ... } }` |
| `exabgp` top-level bridge block | Retired. Replaced by `bus { endpoint <name> { external { run "ze exabgp plugin ..."; } } }` |

`ze config validate` always rejected a top-level `env { }` block. One daemon
path used to accept it, read it once, and discard it. Both now refuse it. Set
environment variables in the process environment instead.

## Environment Variables

Ze uses typed, registered environment variables for runtime tuning. See
[guide/environment-variables.md](guide/environment-variables.md) for the full list.
<!-- source: internal/core/env/env.go -- env var registry -->

## Further Reading

| Topic | Document |
|-------|----------|
| Full configuration guide | [guide/configuration.md](guide/configuration.md) |
| Architecture overview | [architecture.md](architecture.md) |
| Plugin guide | [guide/plugins.md](guide/plugins.md) |
| Quick start | [guide/quickstart.md](guide/quickstart.md) |
| ExaBGP migration | [exabgp/exabgp-migration.md](exabgp/exabgp-migration.md) |
| Command reference | [guide/command-reference.md](guide/command-reference.md) |
