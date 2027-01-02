# Configuration

Ze uses a JUNOS-like hierarchical configuration format.

## Syntax Rules

| Element | Syntax | Example |
|---------|--------|---------|
| Blocks | `name { ... }` | `bgp { ... }` |
| Values | `key value` or `key value;` | `router-id 1.2.3.4` |
| Comments | `#` to end of line; `ze config fmt` keeps each one beside its statement, and so does an editor commit with no editing session, which writes the hierarchical form; a commit from an editing session writes the set-meta form, which drops them | `# this is a comment` |
| Lists | `[ item1 item2 ]` | `allow [ bgp:update bgp:state ]` |
| Strings | Unquoted or `"double quoted"` | `run "/usr/bin/my-plugin"` |
| Terminators | `;`, or automatic after a value token at a newline, EOF, or before `}` | Both `edit { default-action deny }` and `edit { default-action deny;}` work |
| Inline blocks | `name { key value; key value; }` | `remote { ip 10.0.0.1; port 179; }` |
<!-- source: internal/component/config/tokenizer.go -- tokenizer.scan -->
<!-- source: internal/component/cli/editor.go -- Editor.stampedWorkingContent -->

Indentation is not significant. Unknown keys are rejected with a suggestion for the closest valid key, or with the keys the block accepts when none is close.

A block written twice, such as two `filter { ... }` blocks, is read as one.
A list both blocks set, such as `filters [ a b ]` and then `filters [ b c ]`,
holds the members of both: `[ a b c ]`. An ordered list keeps every copy in
order, so it can hold a member twice. A member deactivated with `inactive:` in
either block stays deactivated. Ze refuses the file when an ordered list ends
up holding a deactivated member more than once, because it cannot tell which
copy you meant to deactivate. Write that list once, in one block, or remove
its `inactive:` line. The rules and the error text are in
[the configuration syntax reference](https://github.com/ze-software/ze/blob/main/docs/architecture/config/syntax.md#leaf-list-single-or-multiple-values).
<!-- source: internal/component/config/tree.go -- mergeFrom, checkMergedRepeatsLocked -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- BGP config YANG schema; internal/component/bgp/config/resolve.go -- ResolveBGPTree -->

A plugin that registers no schema at build time has its schema selected at
startup with `--plugin`, for example `ze --plugin ze.<name> ...`. The schemas of
the internal plugins, `bgp-ls-export` and `bgp-epe` among them, are always loaded,
so their configuration needs no selection. Reload verification retains that selection,
including when a configuration removes and later restores the plugin's root.
It does not enable schemas for other optional plugins.
<!-- source: internal/component/config/loader.go -- LoadConfig -->
<!-- source: internal/component/bgp/config/loader_create.go -- createReloadFunc -->

Commands that assign a schema-marked secret are masked before they enter a CLI
transcript, command accounting, or the dispatcher's refusal and audit output.
The mask covers the entire value, including quoted words, while execution and
authorization receive the original arguments. Words after a complete `set` or
`delete` statement are masked too. A configuration path the schema cannot resolve
is redacted in full after `set` and `config delete`. A `set` or `delete` later in
the line, as in `show version; set ...`, is masked from its path to a secret. A
line with neither word, or with a misspelled one such as `sett`, is masked only
after credential words such as `password`, so a value typed after `key` is
recorded in clear.
<!-- source: internal/component/config/mask.go -- DisplayCommand -->
<!-- source: internal/component/cli/transcript.go -- TranscriptWriter.Record -->
<!-- source: internal/component/plugin/dispatch/command.go -- BeginAccounting, unauthorizedError, recordCommandAudit -->

## File Format

```ze
# Global BGP settings
bgp {
    router-id 1.2.3.4;
    session {
        asn {
            local 65000;
        }
    }

    # Peer group with shared defaults
    group upstream {
        timer {
            receive-hold-time 180;
        }
        connection {
            local {
                ip auto;
            }
            remote {
                connect false;   # passive: do not initiate outbound
            }
        }
        session {
            capability {
                asn4 enable;
                route-refresh enable;
            }
            family {
                ipv4/unicast {
                    prefix {
                        maximum 1300000;
                    }
                }
                ipv6/unicast {
                    prefix {
                        maximum 300000;
                    }
                }
            }
        }
        filter {
            import {
                final accept;
            }
            export {
                final accept;
            }
        }

        peer transit-a {
            connection {
                remote {
                    ip 10.0.0.1;
                }
            }
            session {
                asn {
                    remote 65001;
                }
            }
        }

        peer transit-b {
            connection {
                remote {
                    ip 10.0.0.2;
                }
            }
            session {
                asn {
                    remote 65002;
                }
            }
            timer {
                receive-hold-time 90;    # overrides group value
            }
        }
    }

    # Standalone peer (no group)
    peer internal {
        connection {
            remote {
                ip 192.168.1.1;
            }
            local {
                ip 192.168.1.2;
            }
        }
        session {
            asn {
                remote 65000;
            }
            router-id 192.168.1.2;
            family {
                ipv4/unicast {
                    prefix {
                        maximum 1300000;
                    }
                }
            }
        }
        filter {
            export {
                final accept;    # send learned routes to this IBGP peer
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- bgp, peer-fields, filter-policy -->

The upstream group deliberately permits route exchange in both directions.
With two transit providers, replace its export policy with one that names your
own prefixes, or Ze offers each provider the routes of the other. The peers
inherit the group's explicit policies. Without an import or export policy
at any level, EBGP rejects routes in that direction, but the session can still
establish. An IBGP peer accepts received routes without a policy, but Ze sends
it a route learned from another peer only when it has an export policy.
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->
<!-- source: internal/component/bgp/filterapi/export_kind.go -- UnconfiguredExportAccepts -->
<!-- source: internal/component/policy/chain.go -- ConcatChains -->

By default, every peer sends the global `router-id` as its BGP Identifier.
A peer or group can set `session { router-id ... }` to select another non-zero
identifier. Only the affected peers send that override in their OPEN messages.
This option differs from RFC 6286 Section 2.1, which defines one identifier for
every local interface and peer. RFC conformance is assessed separately on the
default path, with no overrides or requested identifier changes.

<!-- source: internal/component/bgp/reactor/config.go — parsePeerSettings, parseRouterID; internal/component/bgp/yang/ze-bgp-conf.yang — session router-id -->

One router uses one router-id on every session, so a neighbor that peers with Ze
over both IPv4 and IPv6 presents the same router-id twice. Two different routers
in one AS must not share a router-id, and an OPEN does not say which case it is.
`bgp { session { allow-shared-router-id } }` gives the answer:

| Value | A second peer of the same AS presents a router-id already in use |
|-------|------------------------------------------------------------------|
| absent (default) | Ze accepts the session and raises the warning `doctor-bgp-router-id-shared`, which names both peers |
| `true` | Ze accepts the session with no warning |
| `false` | Ze refuses the session with a Bad BGP Identifier NOTIFICATION |

For example, this configuration accepts one router over both families in silence:

```ze
bgp {
    session { allow-shared-router-id true; }
}
```

RFC 6286 Section 2.1 says that a router-id "should be unique within an AS", in
lowercase, so all three values conform. `ze show warnings` lists the warning. It
clears when that peer's session ends, or when a reload sets the value to `true`.
A reload applies a changed value to the next OPEN and leaves running sessions up.

Under every value, a peer claims its router-id while its OPEN is validated and
gives it up when that connection ends. With `false`, the first peer to present
the router-id keeps it, whichever session establishes first. An incumbent and
its one admitted incoming candidate hold separate claims; closing either cannot
release the other's identifier. Removing the peer releases all its connection
claims. A candidate's validated identifier becomes the peer's published
identifier only when that same Session is selected.

<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang — allow-shared-router-id; internal/component/bgp/reactor/routerid_unique.go — SharedRouterIDPolicy, routerIDClaims, warnRouterIDShared; internal/component/bgp/reactor/peer.go — validateOpen -->

`allow-shared-router-id` does not relax RFC 6286 Section 2.2, which Ze always
enforces on reception: an OPEN whose BGP Identifier is `0.0.0.0`, or whose BGP
Identifier is Ze's own router-id when the peer is in the same AS (an internal peer),
is answered with OPEN Message Error / Bad BGP Identifier and the connection is
closed. The same identifier from an *external* peer is accepted, as the RFC
requires; if that leads to a connection collision, Section 2.3 preserves the
connection initiated by the speaker with the larger AS number. Ze also refuses to
start with its own `router-id 0.0.0.0`, since Section 2.1 defines the BGP Identifier
as a non-zero integer and every conformant peer would reject such an OPEN.

Two facts decide "internal peer" for that check, and neither is taken from the
OPEN alone. The AS is the configured `session { asn { remote } }` when the session
has one, and the AS the peer advertises only for a dynamic peer that has none. That
AS is internal when it equals Ze's own AS, and also when it equals a configured
`session { asn { migration } }`: RFC 7705 Section 4.2 makes a peer reached under
either ASN of a migrating pair an iBGP peer, so the Section 2.2 identifier check
binds it exactly as it binds a peer in the same AS.

<!-- source: internal/component/bgp/reactor/session_open_validation.go — validateOpenIdentifier; internal/component/bgp/reactor/peer.go — sessionPeerAS; internal/component/bgp/reactor/session_as_migration.go — isIBGPWith; internal/component/bgp/message/open.go — ValidateBGPIdentifier; internal/component/bgp/reactor/session.go — detectCollision; internal/component/bgp/reactor/config.go — parseRouterID -->

## Address groups

Define a group once under `policy`. An address list that accepts groups
can then refer to it as `@noc`. For example, this group holds one IPv4
network, one IPv6 network and a single IPv4 host.

```ze
policy {
    address-group noc {
        cidr [ 198.51.100.0/24 2001:db8:100::/48 192.0.2.7 ];
    }
    address-group standby { }
    address-group quarantine { cidr [ none ]; }
}
```

Ze stores a bare host with its host prefix length, `/32` for IPv4 and
`/128` for IPv6. Write the network address when you give a prefix length.
A group cannot include another group.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list address-group -->
<!-- source: internal/component/policy/address_group.go -- addressGroupReference -->

Use `[ @noc @standby ]` to reserve a place for future addresses. Adding
a member to `standby` changes every list that refers to it. Ze refuses
`[ @standby ]` while the group is empty. To match nobody on purpose,
write `[ none ]` or refer to `@quarantine`. The literal `none` must stand
alone. A group that holds `none` can appear beside other members.
<!-- source: internal/core/policygroup/resolve.go -- resolveList -->
<!-- source: internal/component/policy/address_group.go -- checkEmptyGroups -->
<!-- test: internal/component/policy/address_group_test.go TestEmptyGroupBesideMembers -->

To match addresses outside a network, write
`address-group outside { cidr [ 192.0.2.0/24 ]; invert yes; }` under
`policy`. This group matches all other IPv4 addresses and no IPv6
addresses. Ze inverts the whole group within each address family present
in it. You cannot invert an empty group or a group that holds `none`.
<!-- source: internal/core/policygroup/source.go -- inspect -->
<!-- source: internal/core/policygroup/resolve.go -- expand -->

An address group can instead populate its members from a live HTTP/HTTPS list
(`url`), from DNS names (`dns`), or from Regional Internet Registry (RIR)
registration-country files (`country`), owned by the `address-group` plugin,
with system-wide refresh and retry defaults under `system address-group`. A
`country` group also needs a source for all five registries under `system rir`:

```ze
system {
    address-group {
        refresh-interval 3600;
        country-refresh-interval 86400;
        retry-interval 60;
    }
    rir {
        delegation-source afrinic {
            url https://ftp.afrinic.net/pub/stats/afrinic/delegated-afrinic-extended-latest;
            source-address auto;
        }
        delegation-source apnic {
            url https://ftp.apnic.net/pub/stats/apnic/delegated-apnic-extended-latest;
            source-address auto;
        }
        delegation-source arin {
            url https://ftp.arin.net/pub/stats/arin/delegated-arin-extended-latest;
            source-address auto;
        }
        delegation-source lacnic {
            url https://ftp.lacnic.net/pub/stats/lacnic/delegated-lacnic-extended-latest;
            source-address auto;
        }
        delegation-source ripencc {
            url https://ftp.ripe.net/pub/stats/ripencc/delegated-ripencc-extended-latest;
            source-address auto;
        }
    }
}
policy {
    address-group drop-list {
        url https://lists.example.net/drop.txt;
        source-address auto;
        refresh-interval 1800;
        retry-interval 60;
    }
    address-group partners {
        dns [ api.partner.example ];
        ttl-floor 300;
    }
    address-group home {
        country [ NL BE ];
    }
}
```

Each populated group carries at most one source (`cidr`, `url`, `dns`,
`country`, `dynamic`, or `external`). To combine sources, name multiple groups in the
consumer leaf. `country` accepts only assigned uppercase ISO 3166-1 alpha-2
country codes (for example `NL`, `BE`, `US`, and `GB`) and refuses `EU`, `AP`,
and `UK`. It matches RIR registration records rather than physical device
geolocation. Firewall terms follow `url`, `dns`, and `country` refreshes
without a commit (see
[Sourced Address Groups](../firewall/index.md#sourced-address-groups-url-dns-and-country)).
<!-- source: internal/plugins/addressgroup/yang/ze-address-group-conf.yang -- country, url, dns, refresh-interval, retry-interval, ttl-floor, system address-group -->

Consumers that read members only from the commit refuse sourced, `dynamic`, and
`external` groups at commit and in `ze config validate`, naming the group, leaf,
reason, and fix. Those consumers include policy routes, service source access
lists, WireGuard `allowed-ips`, BGP prefix lists, and route policy.
<!-- source: internal/component/policy/address_group.go -- addressGroupReference -->

An address group can also declare a packet-learned `dynamic` source for
firewall filter terms on the Linux `kernel` backend. Populate it with
`add-to-group` in a `then` block and match it by `@<name>` in any chain of the
same firewall table:

```ze
policy {
    address-group recent {
        dynamic {
            family ipv4;
            timeout 60;
            size 4096;
        }
    }
}
firewall {
    backend kernel;
    table wan {
        family inet;
        chain input {
            type filter;
            hook input;
            priority 0;
            policy accept;
            term learn {
                when {
                    protocol tcp;
                    destination-port 23;
                }
                then {
                    add-to-group {
                        group @recent;
                        field source;
                    }
                    drop;
                }
            }
            term block-recent {
                when {
                    source-address @recent;
                }
                then {
                    drop;
                }
            }
        }
    }
}
```

All three leaves under `dynamic` are mandatory: `family` (`ipv4` or `ipv6`),
`timeout` (`1..86400` seconds), and `size` (`1..65536` entries). `add-to-group`
requires `group @<name>` and `field` (`source` or `destination`). A `dynamic`
group cannot combine with `invert yes`, belongs to at most one firewall table,
and does not persist across reboot or daemon shutdown (see
[Dynamic Address Groups](../firewall/index.md#dynamic-address-groups-packet-learned)).
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- container dynamic, container add-to-group -->
<!-- source: internal/component/firewall/dynamic_group.go -- parseDynamicPacketSet, parseAddToGroupAction, validateDynamicSingleTable -->
<!-- source: internal/core/policygroup/packetset.go -- RegisterPacketSetSource, ParsePacketSet -->

On the Linux `kernel` firewall backend, `address-group` also accepts an
`external` container for kernel sets populated out-of-band over netlink:

```ze
policy {
    address-group bypass-targets {
        external {
            family ipv4;
            interval true;
            size 65536;
        }
    }
}
```

All `external` groups refuse `invert yes`. An `external` container requires
`family` (`ipv4` or `ipv6`), defaults `interval` to `true`, accepts optional
`size` and `timeout` (seconds), may be referenced by at most one firewall
table, and preserves its elements populated over netlink across unrelated reloads
and rollbacks (see
[Externally Populated Sets](../firewall/index.md#externally-populated-sets-external)).
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- container external, grouping external-set-leaves -->
<!-- source: internal/component/firewall/pair_external_group.go -- parseExternalPacketSet -->

### Typed policy groups

Alongside `address-group`, `policy` defines four typed scalar groups, each with
its own `@<name>` namespace and tab completion scoped to its kind:

- `port-group <name> { port [ 80 443 8080-8090 ]; }` (`policy:port-member`) —
  single decimal ports and inclusive ranges (`1-65535`), one per entry (no
  comma-lists).
- `interface-group <name> { interface [ uplink printer ]; }`
  (`policy:interface-member`) — exact interface names of the configuration (`1-15` bytes, no
  trailing `*` wildcard).
- `mark-group <name> { mark [ 100 0x200 ]; }` (`policy:mark-member`) —
  unsigned 32-bit decimal or `0x` hex marks without masks (definition only; no
  firewall match reads it yet).
- `mac-group <name> { mac [ 00:11:22:33:44:55 ]; }` (`policy:mac-member`) —
  six colon-separated hex octets (definition only; no firewall match reads it
  yet).

Operator-defined `firewall table <t> set <name>` blocks are removed; firewall
terms, policy routes, container `port-blocked` checks, and WireGuard
`allowed-ips` all reference these `policy` groups via `@<name>` (see the
[Firewall guide](../firewall/index.md#converting-from-firewall-table-t-set-name)).
<!-- source: internal/component/policy/typed_group.go -- portGroupReference, interfaceGroupReference, markGroupReference, macGroupReference -->
<!-- source: internal/core/policygroup/typed.go -- ResolvePort, ResolveInterface, KindPort, KindInterface, KindMark, KindMAC -->
<!-- source: test/parse/typed-policy-groups.ci -- typed policy groups grammar, kind isolation, and deletion/emptying refusals -->

### Service source access lists

Every client-facing service container accepts `allow-from` and `deny-from`
from the shared `policy:source-access` grouping: SSH, web UI, REST, gRPC,
gNMI, MCP, looking glass, Prometheus exporter, plugin hub, BMP collector,
image server, LAN DNS resolver, AS112, GeoDNS, L2TP, TFTP server, RADIUS
CoA/DM, and WireGuard (`interface wireguard <name>`, when the
`firewall-wireguard` plugin is linked). Both leaves accept bare hosts,
canonical CIDR prefixes, lone `none`, and static `@name` references to
`policy address-group`. Longest-prefix wins with deny resolving ties,
commits swap policies live without rebinding sockets, and remote management
commits refuse self-lockout unless confirmed with `commit confirmed`.
See [Service source access lists](../source-access-lists/index.md) for the full
service table, startup behavior, and WireGuard firewall lowering.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- source-access -->
<!-- source: internal/core/sourceaccess/policy.go -- Build, checkLists.lookup -->
<!-- source: internal/core/sourceaccess/commit_guard.go -- CheckCommitLockout -->

### BGP, route-policy, MRT, CoPP, and looking-glass consumers

Eight routing, recording, control-plane, and display paths accept `@<name>`
references to static CIDR `policy address-group` definitions through the shared
`policy:address-member` type:

| Config path | Shape | Behavior |
|-------------|-------|----------|
| `bgp group <name> connection remote range` | leaf-list | Expands `@group` through `config.BGPRemoteRanges` for dynamic BGP peer admission, bus participants, GTSM, and CoPP neighbor derivation. A dynamic group with `none`, a group holding `none`, or an empty complement stays a valid dormant template admitting zero peers, while an absent `range` is refused. A range that contains the address of a single peer is refused: see [BGP peering](../bgp-peering/index.md) <!-- source: internal/component/config/bgp_peer_in_range.go -- BGPPeersInRanges --> |
| `bgp [group [peer]] blackhole prefixes` | leaf-list | Resolves `@group` at each inheritance level before cumulative merging across RIB, RPKI, community filtering, announcement, and diagnostic readers. `none` or an empty complement adds zero authorizations and creates no default `65535:666` agreement |
| `policy prefix-list <name> entry <entry> prefix` | scalar leaf | Expands each member of `@group` (in IPv4 and IPv6, including `invert yes` complements) with that entry's `ge` and `le` bounds. Refuses the candidate if any member fails the bounds or if `ge > le` |
| `policy statement <name> rule <rule> when prefix <member>` | list key | Expands each `@group` key with its own `ge` and `le` bounds. Literal `none` is refused as a key, while `@group` holding `none` or an empty complement stays present as a false condition |
| `policy statement <name> rule <rule> when next-hop` | leaf-list | Matches any route whose next hop lies inside a resolved member prefix. `none` or an empty complement keeps the condition false |
| `mrt peer-filter` | leaf-list | Matches BGP peer addresses by prefix containment across resolved members. Present `none` or an empty complement fails closed and records zero peer messages |
| `control-plane-protection bgp trusted-source` | leaf-list | Deduplicates resolved prefixes into `trusted-<prefix>` terms. `none` or an empty complement adds zero trusted terms while keeping BGP neighbor rules intact |
| `environment looking-glass next-hop-range <member>` | list key | Applies the entry's `name` to every expanded range, refuses duplicate expanded ranges across distinct keys, and enforces 256 written entries and 256 expanded ranges independently |

All eight paths require static commit-only groups (refusing live `dns`, `url`,
`country`, or `dynamic` groups), normalize bare host addresses to `/32` or `/128`, and
refuse explicit prefixes with host bits set (`rename` repair for keyed paths,
delete/set for leaf-lists). Editing a referenced `policy address-group` alone
updates all active consumers on reload.
<!-- source: internal/component/config/bgp_neighbor_sources.go -- BGPRemoteRanges, BGPNeighborSources -->
<!-- source: internal/component/bgp/blackholecfg/blackholecfg.go -- Extract, Raw.Resolve, Parse -->
<!-- source: internal/component/policy/match_prefix.go -- CompilePrefixEntries, ExpandPrefixBounds, ParsePrefixBounds -->
<!-- source: internal/component/policy/match_route.go -- CompileNextHopPrefixes -->
<!-- source: internal/component/bgp/plugins/filter_prefix/config.go -- parsePrefixLists, parseOneEntry -->
<!-- source: internal/plugins/mrt/component.go -- New, Component.shouldRecord -->
<!-- source: internal/plugins/copp/config.go -- parseCoppSections, parseTrustedSources -->
<!-- source: internal/component/config/lg_next_hop_ranges.go -- ExtractLGNextHopRanges, ValidateLGNextHopRanges -->

### Service and protocol consumers

Seven detection, DNS, MPLS, and IPsec paths also accept `@<name>` references to
static CIDR `policy address-group` definitions through `policy:address-member`:

| Config path | Shape | Behavior |
|-------------|-------|----------|
| `anomaly shape allowlist` | leaf-list | Protects overlapping sources of either family. Refuses malformed non-prefix entries instead of dropping them. Accepts `@standby` beside real members and lone `none`. See [Behavioral Anomaly Detection](../anomaly/index.md) |
| `ddos detect policy rule <prefix>` | list key | Expands each `@group` key to one rule per member carrying the entry's `action`, `match`, and `scope` (with defaults). Merges identical settings, refuses colliding prefixes with different settings naming both keys, keeps single-member semantics on `match source`, accepts `@standby` beside real keys and `@group` holding `none`/empty complement, and refuses bare `none` as a key. See [DDoS Detection and Auto-Mitigation](../ddos-mitigation/index.md#traffic-policy) |
| `service geodns source <prefix>` | list key | Expands each `@group` key to one client-IP source entry per member pointing at the entry's `host-set` (validated by YANG `leafref`). Merges identical `(prefix, host-set)` pairs, refuses conflicting host-sets for the same canonical prefix naming both keys, accepts `@standby` beside real keys and `@group` holding `none`/empty complement, and refuses bare `none` as a key |
| `rsvp-te reservation-policy rule <index> sender-prefix` / `endpoint-prefix` | single leaves | Matches any IPv4 member of `@group` per side (mixed groups keep their IPv4 members, nonempty IPv6-only values including `cidr [ ::/0 ]; invert yes;` are refused ahead of empty complements). Omitting a leaf matches any address, while `none`, `@nobody`, or an IPv4 empty complement matches nobody even on `deny`. See [RSVP-TE](../rsvp-te/index.md#reservation-policy) |
| `vpn ipsec site-to-site peer <name> authentication certificate-url-allow` | leaf-list | Adds resolved prefixes to the Hash-and-URL fetcher exceptions and `ze doctor` checks. Accepts `@standby` beside real members and lone `none`. Requires `hash-and-url true`. See [Native IKEv2 and IPsec](../ipsec/index.md#hash-and-url-certificates) |
| `vpn ipsec policy <name> local prefix` / `remote prefix` | single leaves | Projects distinct same-family `(local, remote)` pairs into flat XFRM SPD entries up to 256 pairs per entry (`MaxSPDPolicyPairs`), keeping direction, ports, ICMP masks, and transit projections. Checks family compatibility ahead of empty-complement inertness. Explicit nobody or a family-compatible empty complement makes the entry inert (even for `discard`). See [Native IKEv2 and IPsec](../ipsec/index.md#security-policy-database-entries) |
| `vpn ipsec site-to-site peer <name> traffic-selector <n> local prefix` / `remote prefix` | single leaves | Expands distinct same-family pairs up to 64 pairs per peer (`MaxPeerTrafficSelectorPairs`) in one TSi/TSr set. Keeps transport mode at one entry and one host pair, checks family compatibility ahead of empty complements, and refuses an explicitly written list yielding zero total pairs. See [Native IKEv2 and IPsec](../ipsec/index.md#traffic-selectors-and-narrowing) |

All seven consumers require static commit-only `cidr` groups (refusing `dns`,
`url`, `country`, and `dynamic` groups), normalize bare hosts to `/32` or
`/128`, refuse explicit prefixes with host bits set (`rename` repair for keyed
paths, delete/set for leaves), and reload live when only a referenced `policy
address-group` changes. At daemon start, a group or consumer failure isolates
only the owning scoped block (`anomaly/shape`, `ddos/detect`, `service/geodns`,
`rsvp-te`, or `vpn/ipsec`) under `doctor-service-not-started` while unrelated
services start.
<!-- source: internal/plugins/anomaly/shape/config.go -- ParseConfigWithGroups, resolveAllowlist, validateShapeTree -->
<!-- source: internal/plugins/ddos/detect/config.go -- parsePolicyWithGroups, mergeExpandedRule, ruleCollisionError, validateDetectTree -->
<!-- source: internal/plugins/geodns/source.go -- parseGeoDNSSources, expandGeoDNSSources, sourceCollisionError, validateGeoDNSSources -->
<!-- source: internal/plugins/rsvpte/policy.go -- parseReservationPolicy, parseReservationPolicySide, validateRSVPTEReservationPolicy -->
<!-- source: internal/component/ike/ipsec/policy_group.go -- MaxPeerTrafficSelectorPairs, MaxSPDPolicyPairs -->
<!-- source: internal/component/ike/ipsec/config_auth_policy.go -- parseCertificatePolicy -->
<!-- source: internal/component/ike/ipsec/spd_policy.go -- parseSPDPolicy, SPDPolicy.EffectivePairs -->
<!-- source: internal/component/ike/ipsec/traffic_selector.go -- parseTrafficSelectors -->

## Serve different DNS answers by client address

Use GeoDNS to return a different address for the same host to clients
in a particular network. The most specific matching source prefix selects
the host set. By default, Ze uses the EDNS Client Subnet (ECS) in the
query when present and otherwise uses the packet source address.
<!-- source: internal/core/dnsserver/client.go -- ClientIP -->
<!-- source: internal/core/dnsserver/matcher.go -- Matcher.Lookup -->
<!-- source: internal/plugins/geodns/config.go -- defaultClientIPSource -->
<!-- source: internal/plugins/geodns/server.go -- answerQuery, resolveHost -->

In this lab, use a host with port 5300 free on loopback for UDP and
TCP. The `eu` group selects the regional answer. The empty `standby`
group reserves a place for more prefixes. The IPv4 default covers the
other IPv4 clients, including the loopback client.

```ze
policy {
    address-group eu {
        cidr [ 192.0.2.0/24 2001:db8:e::/48 ]
    }
    address-group standby {
    }
}
service {
    geodns {
        enabled true
        listener loopback {
            ip 127.0.0.1
            port 5300
        }
        zone geodns.example.
        nameserver 127.0.0.1
        host-set eu {
            host app.geodns.example. {
                address 198.51.100.10
            }
        }
        host-set global {
            host app.geodns.example. {
                address 198.51.100.20
            }
        }
        source @eu {
            host-set eu
        }
        source @standby {
            host-set eu
        }
        source 0.0.0.0/0 {
            host-set global
        }
    }
}
```
<!-- source: internal/plugins/geodns/config.go -- parseGeoDNS, parseListeners, parseHostSet -->
<!-- source: internal/plugins/geodns/source.go -- expandGeoDNSSources, buildMatcher -->
<!-- source: internal/plugins/geodns/register.go -- init -->

Validate and [apply the configuration](../config-reload/index.md). On the router,
check the listener and the two host sets. Use `dig` to ask for the same
name twice. The second query supplies the regional subnet.

```bash
ze cli -c "show geodns | json"
dig @127.0.0.1 -p 5300 app.geodns.example. A +short
dig @127.0.0.1 -p 5300 app.geodns.example. A +subnet=192.0.2.0/24 +short
```
<!-- source: internal/plugins/geodns/show.go -- handleShowGeoDNS -->
<!-- source: internal/plugins/geodns/server.go -- answerQuery, answerQuestions -->

Look for `enabled` set to true, `127.0.0.1:5300` in `listeners` and
`host-sets` equal to 2. Expect `198.51.100.20` first and `198.51.100.10`
second. If both answers use the default, check `client-ip-source`.
The `packet` setting ignores ECS. If you see no answer, omit `+short`
to see the response code. For `REFUSED`, check the zone and the
[source access lists](../source-access-lists/index.md). Ze checks access
against the packet source before selecting a host set.
<!-- source: internal/plugins/geodns/show.go -- handleShowGeoDNS -->
<!-- source: internal/plugins/geodns/server.go -- answerQuery, answerQuestions -->
<!-- source: internal/core/dnsserver/client.go -- ClientIP -->

## Loc-RIB Import Filters

`isis`, `ospf`, `static` and `connected` each accept a
`filter { import { filters [ ... ]; final accept|deny; } }` block that judges
the routes the protocol offers to the Loc-RIB. The same block under `rib`
judges routes from every source, after the protocol's own chain. The names in
`filters` are filter instances defined under `policy {}`, such as a
`statement` or `family-filter`.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- grouping rib-import-filter -->
<!-- source: internal/core/rib/policy/policy.go -- Snapshot.Evaluate -->

A statement rule's `action accept` or `action deny` ends the chain immediately,
`action next` steps to the next rule (or `default`), and `action continue`
passes the route to the next filter; `final` decides a route that continues
past every filter. A rejected route is kept as a hidden path: it is
not selected and does not reach the FIB, while the protocol's LSDB keeps it. A
commit that relaxes the chain installs it again with no protocol event. A chain
with no `final`, a `<plugin>:<filter>` reference, or a filter type that cannot
run at the Loc-RIB is refused at load. See
[Route Policy at the Loc-RIB](../route-policy/index.md).
<!-- source: internal/component/policy/rib_compile.go -- ribChain.Evaluate, readRIBChain, compileRIBChain, installRIBImports -->
<!-- source: internal/core/rib/locrib/policy.go -- admit, PublishPolicy -->

## OSPF

The top-level `ospf` block enables Ze's native OSPF engine in the default
instance; on Linux with the `kernel` backend, the same `ospf` block can also
run inside any named network instance (`network { instance <name> { ospf { ... } } }`,
see [OSPF in a network instance](../ospf/index.md#ospf-in-a-network-instance)). The root
container configures OSPFv2 for IPv4; `ospf { address-family ipv6 { ... } }`
enables the OSPFv3 IPv6 instance on the same engine. Interface and neighbor
state, LSDB flooding, SPF, inter-area logic, NSSA policy, redistribution, and
route installation are shared. The wire codec, raw transport, and prefix
strategy are address-family specific.

For IPv4, the engine opens active non-passive broadcast and point-to-point
interfaces through the raw IPv4 transport. For IPv6, it uses the OSPFv3 raw IPv6
transport (`ff02::5` / `ff02::6`) and the OSPFv3 prefix model
(Intra-Area-Prefix, Link, AS-External, and NSSA LSAs). Both families install
selected routes through the shared Loc-RIB -> sysrib -> fibkernel path.
<!-- source: internal/plugins/ospf/register.go -- registerOSPF, runOSPFEngine -->
<!-- source: internal/plugins/ospf/neighbor/table.go -- Hello -->
<!-- source: internal/plugins/ospf/neighbor/dd.go -- HandleDBDesc -->
<!-- source: internal/plugins/ospf/neighbor/lsreq.go -- HandleLSUpdate -->
<!-- source: internal/plugins/ospf/lsdb/lsdb.go -- LSDB, Summary -->
<!-- source: internal/plugins/ospf/lsdb/flooding.go -- ReceiveUpdate, ReceiveAck -->
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- module ze-ospf-conf -->

Declare each interface that a protocol example on this page names under `interface`, with the
[card to bind](#binding-by-hardware-mac-macmatch).

```ze
ospf {
    router-id 10.0.0.1
    reference-bandwidth 100000
    maximum-paths 8

    areas {
        area 0.0.0.0 {
            area-type normal
        }
    }

    interfaces {
        interface core {
            area 0.0.0.0
            network-type point-to-point
            hello-interval 10
            dead-interval 40
            priority 1
        }
        interface lo0 {
            area 0.0.0.0
            network-type loopback
        }
    }
}
```

Area binding is per interface: `interfaces/interface/area` must reference a
declared `areas/area`. `network-type` accepts `broadcast`, `point-to-point`, or
`loopback`; loopback records send no Hellos and open no raw socket. The NSM
consumes interface `mtu-ignore`, retransmit, transmit-delay, and dead-interval
settings during DD exchange and inactivity tracking. `router-id` must be dotted
quad when configured; if it is omitted, Ze derives one from the highest loopback
IPv4 address, then the highest interface IPv4 address. Numeric leaves are
range-checked by YANG, including `maximum-paths 1..32`, interface cost
`1..65535`, priority `0..255`, and OSPF metrics `0..16777215`.
<!-- source: internal/plugins/ospf/config.go -- parseOSPFConfig, validateConfig, deriveRouterIDFromInterfaces -->

The IPv6 address family mirrors the area and interface model under
`address-family ipv6`. Presence of the `ipv6` container enables the OSPFv3
instance; `instance-id` defaults to 0 and is used for RFC 5340 per-link
demultiplexing.
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- address-family ipv6 -->
<!-- source: internal/plugins/ospf/config.go -- parseOSPFConfig, v6AFConfig, v6Families -->

The `router-information` container advertises this router's optional capabilities
in the RFC 7770 Router Information LSA. `enabled true` originates it; the `scope`
leaf-list (`link` / `area` / `as`, multiple allowed) selects the flooding scope and
defaults to area + AS when enabled with no scope listed. It applies to both address
families (a top-level container drives the OSPFv3 family unless that family sets its
own); OSPFv2 additionally requires `opaque true`, since the OSPFv2 RI LSA is an opaque
LSA. See the OSPF guide's Router Information section for the advertised capability bits.
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- router-information, scope -->
<!-- source: internal/plugins/ospf/config.go -- parseRouterInformation -->

The `extended-prefix` and `extended-link` boolean leaves gate origination of the RFC 7684
Extended Prefix (Opaque type 7) and Extended Link (Opaque type 8) Opaque LSAs. Both default
false and require `opaque true`; they are the prefix/link attribute containers a Segment
Routing (or other prefix/link-attribute) application fills, so they stay off until such a
producer needs them. Reception and decode of a peer's Extended Prefix/Link LSAs is always on
once the plugin is built, regardless of these leaves. See the OSPF guide's Extended
Prefix/Link Attributes section.
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- extended-prefix, extended-link -->
<!-- source: internal/plugins/ospf/config.go -- cfg.ExtendedPrefix, cfg.ExtendedLink -->

The `segment-routing` container enables OSPF Segment Routing over the MPLS data plane
(RFC 8665 for the IPv4 family, RFC 8666 for the IPv6 family under `address-family ipv6`).
It carries an `enabled` toggle, an `srgb` and `srlb` range (each `lower-bound`/`upper-bound`
MPLS labels), a `prefix-sid` list (keyed by prefix, with an `index` into the SRGB plus the
`node-sid`, `no-php`, and `explicit-null` flags), and an optional `srms-preference`. The
SRGB and SRLB must be disjoint contiguous ranges within 16..1048575 and must not overlap the
LDP or RSVP-TE label space; the `ze doctor` check `doctor-ospf-segment-routing-overlap`
reports an unsound range. When enabled the RI LSA advertises SR-Algorithm 0 plus the SRGB/SRLB,
the Extended Prefix LSA carries the node Prefix-SIDs, and the Extended Link LSA carries the
Adjacency-SIDs. See the OSPF guide's Segment Routing section.

```ze
ospf {
    router-id 10.0.0.1;
    opaque true;
    segment-routing {
        enabled true;
        srgb { lower-bound 16000; upper-bound 23999; }
        srlb { lower-bound 40000; upper-bound 40999; }
        prefix-sid 10.0.0.1/32 { index 1; node-sid true; }
    }
}
```
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- segment-routing grouping -->
<!-- source: internal/plugins/ospf/sr_config.go -- parseSegmentRouting, applySRConfig -->

The `fast-reroute` container enables RFC 5286 LFA / TI-LFA IP fast reroute: SPF
pre-computes a loop-free backup next-hop per primary. On `fib-vpp`, Ze programs
precomputed LFA and TI-LFA backups (including uniform-mode repair labels)
natively alongside the primary path via `FibPath.Preference` (`0` primary, `1`
backup) so VPP shifts traffic to the backup in the data plane when the primary
link fails without a control-plane rewrite. On `fib-kernel`, steady-state
nexthop backup entries are not installed in the kernel FIB (kernel LFA backup
rewrites remain separate; see the fast reroute section of the OSPF guide). `enabled` (default `false`) turns it on; `mode` selects
`lfa` (default, base loop-free alternates only) or `ti-lfa` (adds a Segment-Routing
repair-list fallback, which requires `segment-routing` with an `srgb` range and carries repair labels on
IPv4 only); `node-protection` (default `true`) prefers node-protecting alternates.
It is a router-wide policy that also drives the OSPFv3 family (base-LFA selection).

```ze
ospf {
    router-id 10.0.0.1;
    opaque true;
    segment-routing {
        enabled true;
        srgb { lower-bound 16000; upper-bound 23999; }
    }
    fast-reroute {
        enabled true
        mode ti-lfa
        node-protection true
    }
}
```
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- fast-reroute container -->
<!-- source: internal/plugins/ospf/config.go -- parseFastReroute -->

At the root IPv4 level, `area-type` selects `normal`, `stub`, or `nssa`. A stub
or NSSA area sets `default-cost` (the injected default metric) and may set
`no-summary true` for a totally-stubby/totally-NSSA area. An NSSA area takes an
`nssa { ... }` block with `translate-role` (`candidate` electing by highest
Router ID, `always`, or `never`), `stability-interval` (translator hysteresis in
seconds, `0..65535`, default 40), and `default-originate` (originate a Type 7
default into the NSSA). In `address-family ipv6`, the area entry currently
selects only `area-type`.

`default-originate` is an internal-router leaf. An NSSA border router originates
the default RFC 3101 requires whatever the leaf says, so setting it there changes
nothing, and it is inert in an area that also sets `no-summary true` because RFC
3101 section 1.3 makes an internal router's Type 7 default and the no-summary
option mutually exclusive. The two leaves together validate and load; the area
takes its default from the border router's summary-LSA.

```ze
ospf {
    router-id 10.0.0.1
    areas {
        area 0.0.0.0 {
            area-type normal
        }
        area 0.0.0.9 {
            area-type nssa
            default-cost 20
            nssa {
                translate-role candidate
                stability-interval 40
            }
        }
    }
    interfaces {
        interface core {
            area 0.0.0.0
        }
        interface branch {
            area 0.0.0.9
        }
    }
}
```

```ze
ospf {
    router-id 172.30.0.2
    address-family ipv6 {
        instance-id 0
        areas {
            area 0.0.0.0 {
                area-type normal
            }
            area 0.0.0.9 {
                area-type nssa
            }
        }
        interfaces {
            interface core {
                area 0.0.0.0
                network-type point-to-point
            }
            interface branch {
                area 0.0.0.9
                network-type point-to-point
            }
        }
    }
}
```
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- area-type, no-summary, default-cost, nssa -->
<!-- source: internal/plugins/ospf/config.go -- parseArea, validNSSATranslateRole -->

Interface authentication uses named key chains. A `key-chains <name>` block holds one
or more keys (each with an `algorithm`, a `$9$`-encoded `secret`, and optional send/
accept lifetimes); `extended-sequence true` selects RFC 7474 AuType 3. Bind a chain to
an interface directly, or set the interface `authentication { mode inherit }` and the
chain bound to its area (`area { authentication { key-chain } }`) is used. `algorithm`
is one of `simple`, `md5`, or `hmac-sha-1/256/384/512`; secrets are masked and
`$9$`-encoded at rest, never shown in plaintext. A `key-chain` leaf naming no
`key-chains` entry is refused at commit, and the error names the chain: a misspelled
name would otherwise leave the interface accepting every packet unsigned. An interface
runs unauthenticated when neither it nor its area names a chain and it sets no mode, or
when it sets `mode none`, which opts it out of the chain of its area. `mode none` beside a
`key-chain` of the same interface is refused. An interface that asks for authentication and
gets no usable key is refused too. A commit, a reload, `ze config validate` and a start of Ze
all refuse such a configuration with the same message, which names the fix.

```ze-guide-ospf
ospf {
    router-id 10.0.0.1
    key-chains core {
        extended-sequence true
        key 1 {
            algorithm hmac-sha-256
            secret $9$encoded
        }
    }
    areas {
        area 0.0.0.0 {
            authentication {
                key-chain core
            }
        }
    }
    interfaces {
        interface core {
            area 0.0.0.0
            authentication {
                mode inherit
            }
        }
    }
}
```
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- key-chains, authentication, extended-sequence -->
<!-- source: internal/plugins/ospf/auth_keystore.go -- configure, decodeSecret -->

Redistribution and default route origination make the router an ASBR.
Under `ospf`, `default-information` controls the default route. The export
chain runs before OSPF originates each external LSA. A rule in a policy
statement can set the metric, metric type and tag. If neither the import
nor the export chain changes them, OSPF uses metric 20, `type-2` and the
route's original tag.

Under `redistribute`, `destination ospf` selects the sources. OSPF advertises
accepted routes in OSPFv2 Type 5 LSAs for IPv4, OSPFv3 AS-External-LSAs for
normal IPv6 areas and OSPFv3 NSSA-LSAs for attached IPv6 NSSA areas.
The reverse rule, `destination bgp { import ospf; }`, exports OSPF routes
to BGP. OSPF ignores imports from itself to prevent loops.
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- default-information, redistribute and filter export -->

```ze
bgp {
    router-id 10.0.0.1
    session {
        asn {
            local 65000
        }
    }
}

policy {
    statement ospf-export-connected {
        rule tag-connected {
            when {
                protocol [ connected ];
            }
            set {
                metric 20;
                metric-type type-2;
                tag 100;
            }
            action continue;
        }
    }
}

ospf {
    router-id 10.0.0.1

    default-information {
        originate true
        always false
        metric 10
        metric-type type-2
    }

    filter {
        export {
            filters [ ospf-export-connected ]
            final accept
        }
    }

    areas {
        area 0.0.0.0 {
        }
    }
    interfaces {
        interface core {
            area 0.0.0.0
        }
    }
}

redistribute {
    destination ospf {
        import connected
        import static
        import bgp
    }
    destination bgp {
        import ospf
    }
}
```

With `default-information originate` and `always false`, Ze advertises the
Type 5 default (`0.0.0.0/0`) only while the RIB contains a non-OSPF default
route. Set `always true` to advertise it unconditionally. The default route
metric ranges from 0 to 16777215. Use the export policy to set the metric
for redistributed routes. The per-source setting under `ospf redistribute`
is `nssa-propagate`, which controls Type 7 propagation.
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- default-information, list redistribute and nssa-propagate -->

`ospf { drain-on-shutdown <seconds>; }` (default `0`, replacing the removed
`max-metric router-lsa on-shutdown` leaf) enables OSPF's pre-stop drain across
both OSPFv2 and OSPFv3. Before daemon teardown, OSPF re-originates its
Router-LSAs with RFC 6987 `MaxLinkMetric` (`0xffff`), raises OSPFv2 stub links
and OSPFv3 Router-referencing Intra-Area-Prefix-LSA prefixes to `0xffff`, and
raises Ze-injected external LSAs (Type 5 and Type 7, defaults included) to
`0xfffffe` for type 2 and `0x7fffff` for type 1, then waits up to the configured
seconds (bounded by the 60 s daemon drain ceiling; larger values are refused at
commit). A non-zero value also raises the RFC 7770 stub-router capability bit
and is reported as `drain-on-shutdown-seconds` in `show ospf`. On `restart` or
`reboot`, OSPF with the graceful-restart restarter role instead originates
RFC 3623/5187 Grace-LSAs and waits for neighbour acknowledgements.
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- leaf drain-on-shutdown -->
<!-- source: internal/plugins/ospf/drain.go -- drainExternalMetric, graceReasonForCause -->

Each `import` is scoped to the `destination` protocol that encloses it: an
`import connected` under `destination bgp` feeds only BGP, and does NOT also leak
into OSPF or IS-IS. To feed the same source into two protocols, list it under both
destinations. Routes injected by a redistribute source (connected, static, l2tp,
...) into `destination bgp` also replay to a BGP peer that establishes AFTER the
injection (e.g. a dynamic/inbound peer), matching how received/best-path routes are
delivered to a new peer.

The `as112` DNS plugin is also a redistribute source: `redistribute { destination bgp { import as112 } }` originates its four fixed covering prefixes (192.175.48.0/24, 192.31.196.0/24, 2620:4f:8000::/48, 2001:4:112::/48) into BGP. Three leaves under `service { as112 { ... } }` tune the announcement: `asn` (origin AS on the wire, default 112), `community` (leaf-list of well-known names or AA:NN values attached to the routes), and `watchdog` (boolean, default true: announce only while the DNS node is serving, RFC 7534 Section 3.3).
<!-- source: internal/plugins/as112/yang/ze-as112-conf.yang -- asn/community/watchdog leaves -->
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- default-information, redistribute -->
<!-- source: internal/plugins/ospf/default.go -- applyDefaultInformation -->
<!-- source: internal/plugins/ospf/redistribute/consumer.go -- Consumer InjectRoute -->
<!-- source: internal/component/config/redistribute/route.go -- ImportRule.Destination, destination-scoped Accept -->
<!-- source: internal/plugins/redistribute/replay.go -- late-join replay-on-peer-up -->

## Inheritance

Configuration uses 3-level inheritance: BGP globals, group defaults, peer overrides.

| Level | Scope | Example |
|-------|-------|---------|
| BGP | All peers | `bgp { router-id 1.2.3.4; }` |
| Group | Peers in group | `group upstream { timer { receive-hold-time 180; } }` |
| Peer | Single peer | `peer transit-a { timer { receive-hold-time 90; } }` |

Containers (like `capability`, `family`, `timer`) are deep-merged across levels. Leaf values (like `receive-hold-time` inside `timer`) override.
<!-- source: internal/component/bgp/config/resolve.go -- ResolveBGPTree, inheritance merging -->

## Peer Settings

Peers are keyed by name (`peer <name> { }`) where the name must start with a letter.

| Setting | Description | Required |
|---------|-------------|----------|
| `connection { remote { ip; } }` | Peer IP address | Yes |
| `connection { local { ip; } }` | Local bind address, or `auto` to let the kernel choose the source address | Yes (or inherited) |
| `session { asn { local; remote; } }` | Local and peer AS numbers | Yes (`local` can be inherited) |
| `session { router-id; }` | Peer or group override of the global `bgp router-id` | Yes (or inherited) |
| `description` | Human-readable description | No |
| `timer { }` | Timer container: `receive-hold-time` (seconds, 0 or 3-65535, default 90), `send-hold-time` (seconds, 0 or 480-65535, default 0, and a non-zero value must be greater than `receive-hold-time` per RFC 9687 Section 4.4), `connect-retry` (seconds, default 120, dynamic peers only: how long Ze keeps a disconnected one), `delay-open` (seconds, 0..240, default 0/off) | No |
| `connection { remote { connect; } }` | Initiate outbound TCP connections: `true` or `false` (default: true) | No |
| `connection { local { accept; } }` | Accept inbound TCP connections: `true` or `false` (default: true) | No |
| `connection { remote { port; } }` | Port Ze dials to reach the peer | No (default: 179) |
| `connection { local { port; } }` | Port Ze listens on for this peer, on a listener of its own. Ze binds no source port on an outbound connection, so the value applies to the listener alone | No (default: 179) |
| `connection { md5 { password; } }` | TCP MD5 authentication. At most 80 octets | No |
| `connection { ttl { max; } }` | TTL security (RFC 5082 GTSM), as a hop count: Ze sends with TTL 255 and refuses a packet that arrives with less than 256 minus the value. `1` accepts a directly connected peer only. Not together with `set` or `min`. See [TTL security and the path to a peer](../bgp-peering/index.md#ttl-security-and-the-path-to-a-peer) | No |
| `connection { ttl { min; } }` | Minimum TTL for incoming packets | No |
| `connection { ttl { set; } }` | TTL for outgoing packets | No |
| `behavior { group-updates true; }` | Enable/disable UPDATE grouping | No (default: enable) |
| `behavior { manual-eor; }` | `true` withholds every automatic End-of-RIB marker from this peer: the one its initial sync sends after the first routes of the session, and the one a plugin's replay (the route server's, the route reflector's) sends when it ends. A marker a process or the operator asks for (`update text nlri eor`, `mp <family> eor`, or an ExaBGP script's `announce eor`) is always written, during the initial sync too, after the routes already queued for the peer. Set it when a process that originates every route decides when the table is complete. RFC 4724 Section 4 still owes the peer the marker once the initial routing update completes, so that process must ask for it | No (default: `false`) |
| `behavior { rs-fast-path; }` | Enable reactor-native RS forwarding, which bypasses plugin dispatch for UPDATE forwarding. The fast path runs each destination's active export filters itself, not a bypass. Destinations with an effective export reject, including absent EBGP export policy, or whose export filters could not run, or whose export filters refused an UPDATE that must be withdrawn one address family at a time, return on the skipped list, and `bgp-rs` applies policy to them on the cached path. Both peers must admit `bgp-rs` on the bus: the source delivers `bgp:update` with direction `received` to the route server, and the destination accepts `bgp:update` from it. Both directions are allowed by default unless narrowed in a peer's `bus { ... }` block ([Route Reflection, Plugin Bindings](../route-reflection/index.md#plugin-bindings)) | No (default: `false`) |
| `blackhole { }` | Honor RFC 7999's BLACKHOLE community from this peer. See [Blackhole Honoring](#blackhole-honoring-rfc-7999) | No (default: off) |
| `flowspec-redirect-check { enabled }` | The draft-simpson-idr-flowspec-redirect-02 Section 3 check on a FlowSpec rule from an EBGP peer that carries a redirect-to-IP action (0x0800) to next hop X. Ze finds the longest unicast match for X in the rule's own domain (a flow-vpn rule's Route Distinguisher); when its origin AS is not the peer's AS, Ze keeps the rule but drops the action: it installs the rule without 0x0800 and forwards it without 0x0800 and with a zero next-hop length. `false` turns the check off for the session. Also settable at the bgp and group levels; the peer's value beats the group's, and the group's beats the bgp level's | No (default: the check runs) |
| `srv6-sid-resolvability { ignore; family <name> { ignore; } }` | Local policy for RFC 9252 Sections 5 and 6 SRv6 Service SID resolvability before BGP best-path selection. When omitted everywhere, Ze enforces strict resolvability and excludes any path whose reconstructed Service SID has no covering route in the Loc-RIB (retaining it in Adj-RIB-In for automatic recovery when locator reachability changes). Setting `ignore true` (or `family <name> { ignore true; }` for a registered address family such as `ipv4/mpls-vpn`, `ipv6/mpls-vpn`, `ipv4/unicast`, `ipv6/unicast`, or `l2vpn/evpn`) bypasses the BGP pre-selection reachability check at that scope so paths can win best-path and be propagated (for example on a route reflector or when an alternate steering mechanism reaches the egress PE); `sysrib` keeps its single-SID FIB guard as defense-in-depth, and neither RFC 9252 Section 7 SID validity nor RFC 4271 `NEXT_HOP` resolvability is bypassed. Settable at `bgp`, `group`, `peer`, and `group/peer` scopes; most-specific wins (`peer family` > `peer` > `group family` > `group` > `bgp family` > `bgp` > strict default `false`). Reload and rollback re-evaluate retained routes immediately | No (default: strict resolvability enforced) |
| `session { enforce-first-as; }` | Check that the leftmost AS in the AS_PATH an EBGP peer sends is that peer's AS, and handle a route that fails as withdrawn (RFC 4271 Section 6.3, RFC 7606 Section 7.2). Set it to `false` on a peer or group whose route server does not prepend its own AS, as RFC 7947 Section 2.2.2.2 allows; a peer's value beats its group's. No effect on IBGP. A session configured with `role { import rs-client; }` skips the check whatever the leaf says. Changing it restarts the session, so the peer sends every route again and each is judged under the new setting | No (default: `true`) |
| `session { flowspec-redirect-next-hop; }` | Enable the draft-simpson-idr-flowspec-redirect-02 Section 3 extension on this peer or group: carry a 4- or 16-octet MP_REACH_NLRI next hop when advertising or forwarding a FlowSpec route that carries the 0x0800 redirect/copy-to-IP-next-hop community. When `false` (the default), Ze enforces RFC 8955 Section 4 unconditionally and emits a zero-length next hop on every FlowSpec route. `ze exabgp migrate` enables this leaf automatically for migrated neighbors with Simpson redirect routes or an API process on a FlowSpec family | No (default: `false`) |
<!-- source: internal/component/bgp/reactor/config.go -- parsePeerFromTree, parsePeerSettings; internal/component/bgp/yang/ze-bgp-conf.yang -- peer-fields, container timer -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSection -->
<!-- source: internal/component/bgp/reactor/session_validation.go -- firstASPeer -->
<!-- source: internal/component/bgp/plugins/rib/rib_flowspec_redirect.go -- parseFlowSpecRedirectConfig, flowSpecRedirectRefused -->
<!-- source: internal/component/bgp/plugins/rib/rib_srv6_resolvability_config.go -- parseSRv6ResolvabilityConfig, srv6SIDResolvabilityIgnoredLocked -->
<!-- source: internal/component/bgp/plugins/rib/yang/ze-rib.yang -- srv6-sid-resolvability-fields -->

For example, `timer { delay-open 5; }` holds the local OPEN for up to five
seconds after TCP connects. A peer OPEN releases it early; otherwise the timer
does. The same leaf can be inherited from a BGP or group block. Set it to zero
to send OPEN immediately.
<!-- source: internal/component/bgp/reactor/session_connection.go -- connectionEstablished -->
<!-- source: internal/component/bgp/reactor/session_delay_open.go -- delayOpenExpired -->


## Startup Convergence Hold (`update-delay`)

A speaker that has just started advertises to each peer as soon as that session
reaches Established, before the RIB has learned what the other neighbors are
going to send. The neighbor sees an initial route set and then a rapid sequence
of additions and withdrawals while the local best path settles.

`update-delay` holds the first advertisement until the RIB settles, so the
neighbor receives one set:

```ze
bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    update-delay {
        max-delay 30
        establish-wait 10
    }
}
```

| Leaf | Meaning | Required |
|------|---------|----------|
| `max-delay` | Seconds to hold the first advertisement, 0 to 3600. 0 disables the hold. When it is not written, Ze holds after a restart only (below) | No |
| `establish-wait` | Seconds after which the peers that ARE up end the hold. Must not be more than `max-delay` | No |

What you write for `max-delay` decides what each start does:

| `max-delay` | First start | Start after BGP ran with graceful restart before |
|-------------|-------------|--------------------------------------------------|
| not written | no hold | up to 120 seconds, when a peer has graceful restart |
| `60` | up to 60 seconds | up to 60 seconds |
| `0` | no hold | no hold |

Each network instance has its own `update-delay` and its own hold. A value under
`bgp` holds the peers of the default instance alone. For the instance `blue`,
write it under `network instance blue bgp`, and read its hold with
`show network instance blue bgp update-delay`.
<!-- source: internal/component/bgp/reactor/deferral_bound.go -- DeferralBound, deferAtStart -->

The hold ends on the first of three conditions. Every configured peer finishes
its initial routing update to Ze. Or `establish-wait` elapses with one or more
peers established. Or `max-delay` elapses. A peer that never comes up cannot
extend the wait past `max-delay`.

After the first or the last of these, Ze also finishes its route selection before
it advertises. `show bgp update-delay` then answers `holding true` for a moment
although every peer has converged. An instance that imports the routes of another
one waits for the selection of that one too. When nothing reports the selection
within the longest `max-delay` of all network instances plus 30 seconds, Ze
advertises without it, logs the warning `doctor-bgp-selection-not-reported`, and
gives the reason `selection-not-reported`. `establish-wait` does not wait for the
selection.
<!-- source: internal/component/bgp/reactor/update_delay.go -- meetRuleLocked, awaitSelection -->

**Ze waits for the End-of-RIB marker, not for Established.** Established says the
neighbor answered; the marker says it has finished sending (RFC 4724 Section 2).
Releasing on Established would advertise before Ze had learned anything, which is
the churn the feature exists to remove.

Two kinds of peer are excluded from that wait, and RFC 4724 Section 4.1 names
both: a peer that advertised no graceful-restart capability has promised no
marker, and a peer whose capability carries the Restart State bit is deferring
its own initial update. Ze counts each of them as finished when its session
reaches Established.

A dynamic-group member is held like every other peer. Ze cannot know how many
members will come, so `show bgp update-delay` counts the configured peers only.
The route selection does wait for a member that is up, when that member has
graceful restart and did not restart itself, until it has sent its End-of-RIB or
its session ends. The advertisement follows the selection.
<!-- source: internal/component/bgp/plugins/rib/selection_deferral.go -- onPeerNegotiated, evaluateReleasesLocked -->

Ze does not wait for a neighbor that `shutdown` keeps down, on the peer or on its
group. When you remove a neighbor or shut it down while Ze holds, Ze stops
waiting for it at the commit.
<!-- source: internal/component/bgp/reactor/deferral_bound.go -- awaitedPeers, settleStartupHolds -->

`establish-wait` has no effect after a restart in a network instance where a peer
has graceful restart. There, RFC 4724 Section 4.1 lets only the End-of-RIB markers
or `max-delay` end the wait. `show bgp update-delay` then answers 0 for
`establish-wait-seconds`.
<!-- source: internal/component/bgp/reactor/deferral_bound.go -- instanceDeferrals -->

`establish-wait` alone does nothing: it can only end early a hold that
`max-delay` armed. When `establish-wait` elapses and NO peer is established, Ze
keeps waiting until `max-delay`, because there is no peer to advertise to yet. Ze
refuses a configuration whose `establish-wait` is more than its `max-delay`, at
`ze config validate` as well as at startup.

`show bgp update-delay` reports whether Ze is holding, which condition ended a
hold that has finished, and how many of the expected peers have converged. Read
it when a speaker has come up and advertised nothing: it separates a hold that is
working from a daemon that is wedged. The engine logs the same facts at the INFO
level, which the WARN default suppresses.

**The hold is a STARTUP hold, so a changed `update-delay` takes effect at the
next restart.** A reload validates the new values and Ze keeps running with the
hold it already armed, or with none. Ze never re-arms a hold on a speaker that is
already advertising, because that would withhold routes a neighbor has.

A network instance that you remove during its hold and add again, or bind to
another table, goes on with the rest of that hold. It does not wait for its peers
longer than the first `max-delay`. An instance that you add for the first time does not wait.
<!-- source: internal/component/bgp/reactor/deferral_bound.go -- updateDelayOf -->

A long hold has a cost. While Ze holds, a route a plugin pushes toward a peer is
queued rather than sent, and that queue is bounded (`bgp peer behavior
op-queue-size`). Without an explicit limit, Ze uses the greater of 10000 and the
largest configured family prefix maximum, up to 2000000 operations. An explicit
limit can be between 1 and 2000000. Changing it takes effect on the running
peer. Lowering it preserves queued work. Ze refuses new operations until the
backlog falls below the new limit.

When the queue is full, `doctor-bgp-op-queue-full` names the peer, the backlog,
the cap and the dropped operation. Raise the limit with the suggested `set`
command and commit, then retry the operation. At the maximum limit, reduce the
operation rate and retry after the queue drains.

While Ze holds, sessions negotiate, reach Established and receive UPDATE
messages as usual. Ze sends no UPDATE and no End-of-RIB marker until the hold
ends, with one exception. RFC 4724 Section 4.1 prescribes the same deferral for a
speaker that has restarted, and requires the configurable upper bound `max-delay`
supplies.

The exception is a peer with `rib from disable` that asks for its routes with a
ROUTE-REFRESH during the hold. When Ze did not advertise graceful restart to that
peer, or the session has no enhanced route refresh, Ze sends the configured routes of
that peer at once. `clear bgp rib out` does the same. With both, the answer waits for
the End-of-RIB marker. Routes of other peers do not leave in either case.
<!-- source: internal/component/bgp/reactor/session_handlers.go -- handleRouteRefresh -->
<!-- source: internal/component/bgp/reactor/reactor_rib_refresh.go -- ResendDirectAndConfiguredForPeer -->
<!-- source: internal/component/bgp/reactor/selected_refresh_eor.go -- checkBoRRAllowedHeld -->

Some neighbors also limit how long they keep stale routes after the session is
back (RFC 4724 Section 4.2 allows such a timer, and RFC 8538 Section 4.1 requires
an implementation to support one). Keep `max-delay` below that limit. A neighbor
that runs Ze keeps them for its
[`end-of-rib-wait`](../graceful-restart/index.md#limit-the-wait-for-end-of-rib), 360
seconds by default. That time counts from the return of the session, so the length
of the restart plays no part.
<!-- source: internal/component/bgp/plugins/gr/gr_end_of_rib_wait.go -- awaitEndOfRIB, endOfRIBWaitDefault -->

<!-- source: internal/component/bgp/config/update_delay.go -- ParseUpdateDelay -->
<!-- source: internal/component/bgp/reactor/update_delay.go -- updateDelayHold -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container update-delay -->

## Stop Drain (`bgp drain-on-shutdown`)

`bgp { drain-on-shutdown <seconds>; }` (default `0`, `uint32` seconds) enables
RFC 8326 `GRACEFUL_SHUTDOWN` (`65535:0`) re-advertisement before daemon stop.
When non-zero, before tearing down sessions and sending Cease 6/2, Ze tags
covered eBGP, originated, and eBGP-to-iBGP paths with `65535:0` (and sets
`LOCAL_PREF 0` on tagged iBGP copies), replays `bgp-rib`'s Adj-RIB-Out, and
waits up to the configured seconds (bounded by the 60 s daemon drain ceiling;
values above the BGP drain budget are refused at commit). Reflected paths
(RFC 4456 Section 10) and learned paths sent to route-server clients (RFC 7947
Section 2.2.4) stay untagged, and Ze honors the peer's `session community send` setting.
For example, `session { community { send [ none ]; } }` suppresses all communities. On `request restart`, `request reboot`, or SSH `restart`/`reboot`,
BGP stays silent to preserve RFC 4724 graceful restart.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- leaf drain-on-shutdown -->
<!-- source: internal/component/bgp/plugin/drain.go -- handleBGPDrain, verifyBGPDrainOnShutdown -->

## AS Number Notation

RFC 5396 Section 2 names three ways to write an AS number. Ze accepts all three
wherever an AS number is configured, whatever `as-notation` says:

```ze
bgp {
    router-id 192.0.2.1;
    session { asn { local 1.10; } }     # asdot, the same AS as 65546
    peer transit-a {
        connection { local { ip 198.51.100.1; } remote { ip 198.51.100.2; } }
        session { asn { remote 65546; } }   # asplain
        filter {
            import { final accept; }
            export { final accept; }
        }
    }
}
```

The tree stores the decimal value, so a config written in one notation and read
back in another names the same AS.

`bgp { as-notation }` selects how Ze WRITES an AS number:

| Value | AS 100 | AS 65546 |
|-------|--------|----------|
| `asplain` (default) | `100` | `65546` |
| `asdot` | `100` | `1.10` |
| `asdot+` | `0.100` | `1.10` |

The leaf changes the text alone. The wire value is the same 4-octet number
(RFC 6793). asplain is the default, because RFC 5396 Section 3 recommends it.

The notation reaches every AS number an operator reads:

- `show rib bgp`
- `show bgp peer`
- `show bgp rpki | roas` and `show bgp rpki | aspas`
- `show bgp irr`
- the CLI dashboard
- the looking glass
- the web BGP pages

Under `asdot` or `asdot+` those values are JSON strings. They are not JSON
numbers, because `1.10` is not one.

Five surfaces stay asplain whatever the leaf says:

- the `as-path` field a filter plugin reads
- the `update text` command Ze replays to itself
- the AS path of the plugin event stream
- the text form of the plugin process protocol
- the `as_path` of the birdwatcher-compatible looking glass API

Their spelling is a contract rather than a display preference. The ExaBGP
bridge writes ExaBGP's own text format, and that program fixes its spelling.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- as-notation leaf -->
<!-- source: internal/core/bgp/asn/asn.go -- Parse, Append -->

## AS Migration (`local-as`)

A router that moves into a new AS keeps its old AS on the sessions that are not
renumbered yet. `session { asn { local } }` sets that legacy AS for one peer,
and the router's own AS stays in the global `bgp { session { asn { local } } }`.
RFC 7705 Section 3.3 calls the two values the "Local AS" and the globally
configured ASN.

```ze
bgp {
    router-id 192.0.2.1;
    session {
        asn { local 65000; }        # the router's own AS
    }
    peer legacy-customer {
        connection { local { ip 198.51.100.1; } remote { ip 198.51.100.2; } }
        session {
            asn {
                local 65010          # the AS this customer still peers with
                remote 65001
                local-options [ replace-as ]
            }
        }
        filter {
            import {
                final accept
            }
            export {
                final accept
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- peer-fields, filter-policy -->

The explicit policies permit both directions for this external customer.
Use these finals only when that exchange is intended.
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->

With no `local-options`, this customer receives `AS_PATH 65010 65000 ...`: the
globally configured ASN first, then the legacy AS, so the legacy AS is the one
the customer sees adjacent to itself.

The two options act in different directions, so each one answers a different
question.

| Option | Direction | Effect |
|--------|-----------|--------|
| `replace-as` | outbound, toward this peer | The globally configured ASN is not prepended. The peer receives `AS_PATH 65010 ...` |
| `no-prepend` | inbound, from this peer | The legacy AS is not added to a route received from this peer. Ze never adds an AS to a received AS_PATH, so this is already what Ze does, and the option states it. It does not change what this peer receives. Pairing `no-prepend` with an active import `policy { statement }` carrying `as-path-prepend` is refused at config load (export `as-path-prepend` remains allowed) |

Set both and the outbound result is `replace-as`.

The table holds for every route this peer receives, whether Ze learned it from
another neighbor or originated it itself. The two paths build the AS_PATH in
different places and both read the same rule.

<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- secondaryPrependAS, localASPrependFor -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- announceASPathASNs, buildBatchASPathAttr -->
<!-- source: internal/component/bgp/reactor/config.go -- parsePeerSettings, local-options -->
<!-- source: test/plugin/bgp-local-as-options.ci -- the AS_PATH each option puts on the wire -->

## Internal AS Migration (RFC 7705 Section 4.2)

The leaves above move an EXTERNAL session onto a legacy AS. `migration` does the
same job for an INTERNAL one, and it works differently: it does not change the
AS_PATH at all. It lets one iBGP session run under either of two AS numbers
while a router is renumbered, so the sessions to that router do not all have to
be reconfigured in one maintenance window.

```ze
bgp {
    router-id 192.0.2.1;
    session {
        asn { local 64500; }         # the ASN the router keeps
    }
    group route-reflector-clients {
        session {
            asn {
                migration 64510      # the ASN being retired
            }
        }
        peer already-renumbered {
            connection { local { ip 198.51.100.1; } remote { ip 198.51.100.2; } }
            session { asn { remote 64500; } }
        }
        peer still-on-the-legacy-asn {
            connection { local { ip 198.51.100.1; } remote { ip 198.51.100.3; } }
            session { asn { remote 64510; } }
        }
    }
}
```

The leaf sits in the same container as `local` and `remote`, so a group states
it once and every peer in the group inherits it. A peer that states its own
`migration` replaces the group's value rather than adding to it.

Three behaviors follow, and each is the RFC's:

| Question | Answer |
|----------|--------|
| Which OPEN does Ze accept? | One whose My Autonomous System carries the local ASN or the `migration` ASN. Any other AS is refused with OPEN Message Error subcode 2, Bad Peer AS |
| Which OPEN does Ze send? | The local ASN first. Ze opens with the `migration` ASN only after the peer answers Bad Peer AS, which is what stops two speakers that both run the mechanism from deadlocking on each other |
| How is the session treated? | As native iBGP whichever ASN won: no eBGP AS_PATH prepend, the RFC 4456 reflection rules, and the RFC 7606 internal branch |

`remote` must name the local ASN or the `migration` ASN. Ze refuses a config
where it names a third AS, because RFC 7705 Section 4.2 describes an internal
session and a third AS describes an external peer. Ze also refuses a `migration`
equal to `local`, which reads as the mechanism being on while widening nothing.

Remove the leaf when the migration ends. RFC 7705 Section 5 asks for exactly
that: the mechanism is meant for days to months, not indefinitely.

**Setting `migration` tightens one behavior for every peer, not just this one.**
Ze now compares the AS a peer advertises against the AS it is configured for, on
every session. A peer whose `remote` was mistyped used to establish anyway and
now receives Bad Peer AS. That is what makes "accept either ASN" mean something,
and it is a change an operator with a wrong `remote` will notice. A dynamic
group states no `remote`, so its members are exempt until they configure
`migration`, which supplies two ASNs to check against.

<!-- source: internal/component/bgp/reactor/session_as_migration.go -- peerASAccepted, isIBGPWith, openLocalAS, setMigrationAS -->
<!-- source: internal/component/bgp/reactor/session_open_as.go -- validateOpenPeerAS -->
<!-- source: internal/component/bgp/reactor/config.go -- parsePeerSettings, migration -->

## Blackhole Honoring (RFC 7999)

A peer can ask Ze to discard the traffic for a prefix. It does this by tagging
the announcement with the BLACKHOLE community, 65535:666. Ze installs a discard
route for that prefix, and the traffic is dropped in the kernel FIB or in VPP.

Ze installs the discard route itself; the discard action needs no separate
blackhole next hop or static discard route. The received BGP path must still
pass ordinary admission and best-path selection, including resolution of its
advertised NEXT_HOP.

Honoring is off by default and is configured per session. Each leaf-list is a
separate condition from RFC 7999 Section 3.3.

| Leaf-list | Meaning |
|-----------|---------|
| `communities` | The communities this session agreed to honor. `blackhole` and `65535:666` are the same well-known value; any `ASN:VAL` works. Unset means the well-known value when `prefixes` is set, and nothing otherwise |
| `prefixes` | The prefixes this peer is authorized to advertise. Accepts canonical CIDR prefixes, bare host addresses (normalized to `/32` or `/128`), `@<address-group>` references, and literal `none`. Each level resolves before cumulative merging. A received blackhole is honored only when an authorized prefix covers it and is equal or shorter, which is RFC 7999 Section 3.3's first condition. Prefixes with host bits set are refused, and an empty list or explicit `none` authorizes nothing |

The following examples deliberately accept imports from the peer. The blackhole
agreement does not replace RFC 8212 import policy. Naming the prefixes a peer
can blackhole satisfies RFC 7999's separate agreement requirement:
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->

```ze
bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    peer transit-a {
        connection { local { ip 203.0.113.1; } remote { ip 203.0.113.2; } }
        session { asn { remote 65001; } }
        blackhole {
            prefixes [ 192.0.2.0/24 198.51.100.0/24 ];
        }
        filter {
            import {
                final accept
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->

Most operators run RTBH on their own community rather than on the well-known
one. Name it, and name both when a peer sends either:

```ze
bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    peer transit-a {
        connection { local { ip 203.0.113.1; } remote { ip 203.0.113.2; } }
        session { asn { remote 65001; } }
        blackhole {
            communities [ blackhole 65001:666 ];
            prefixes    [ 192.0.2.0/24 198.51.100.0/24 ];
        }
        filter {
            import {
                final accept
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->

A stated list is taken exactly: the well-known value is NOT added to it. An
operator who names `65001:666` alone honors that community and not 65535:666.

The four combinations:

| `prefixes` | `communities` | Behavior |
|------------|---------------|----------|
| set | unset | The well-known 65535:666 only |
| set | set | Exactly the stated set |
| unset | set | Nothing is honored: a community with no authorized prefix covers nothing |
| unset | unset | Nothing, which is RFC 7999 Section 4's default |

With the second configuration above, a BLACKHOLE-tagged announcement of
192.0.2.1/32 installs a discard route. The same announcement for 203.0.113.1/32
installs an ordinary route, because no listed prefix covers it.

`prefixes` asks a different question from a prefix list. A
prefix list bounds the LENGTH of an announcement, so a `192.0.2.0/24 le 24`
entry rejects the /32 inside it. This leaf-list asks whether the peer is authorized to
advertise a prefix that CONTAINS the announcement. The listed prefix must be equal to or
shorter than the announced one. So `192.0.2.0/24` covers every host route inside
192.0.2.0/24, and it covers no part of 198.51.100.0/24.

The container is available at the `bgp`, `group` and `peer` levels. Both
leaf-lists ACCUMULATE across the levels, so a peer that names one community
keeps the ones its group named. A peer cannot drop a community its group agreed:
where one session must be excluded, name the community on the peers rather than
on the group.

A listen-range group states the agreement for every session it accepts. Such a
session has no `peer` block, so the group is where an IXP route server writes
one `blackhole` container for all of its members:

```ze
bgp {
    router-id 192.0.2.1;
    session {
        asn {
            local 65000;
        }
    }
    group ix {
        connection {
            local { ip auto; }
            remote {
                ip    dynamic;
                range 192.0.2.0/24;
                connect false;
            }
        }
        blackhole {
            prefixes 192.0.2.0/24;
        }
        filter {
            import {
                final accept;
            }
            export {
                final accept;
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- peer-fields, filter-policy -->
<!-- source: internal/component/bgp/config/resolve.go -- resolveDynamicGroup -->

The route-server group explicitly permits both directions. Its blackhole
agreement and policy are inherited by each member.
<!-- source: internal/component/policy/chain.go -- ConcatChains -->

### Announcing a blackhole to a peer

The same `communities` list decides which peers Ze may ADVERTISE the well-known
BLACKHOLE community to. RFC 7999 Section 3.1 requires the two networks to agree
on use of the community before it is advertised, and naming it on the peer is
Ze's half of that agreement.

An EBGP destination also needs an explicit export policy. The community
agreement does not bypass that policy.
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->

`send bgp <sel> blackhole <prefix>` reaches only the sessions whose resolved list holds
65535:666, under either spelling, which includes a session configured with
`prefixes` alone. A peer with no `blackhole` block, or one that named only
its own value such as `65001:666`, is left OUT of the announcement. It is not
sent the prefix untagged: an ordinary announcement of a host route under attack
attracts the traffic the operator asked to have discarded. When no selected peer
has agreed, the command fails and names the peers that have not.

`send bgp <sel> unicast <prefix> community 65535:666` meets the same gate, because the
obligation is about the community rather than the verb. Any other community is
untouched.

To advertise your own RTBH value to a peer, name that value on the announcement:

```
send bgp * unicast 192.0.2.1/32 community 65001:666
```

### A blackhole on a community Ze does not read

The knob above answers the standard case. For anything else, a `policy { statement }`
rule conditioned on a community rewrites whatever attribute the operator chooses,
and a next-hop rewrite toward an address routed to a discard is the vendor
two-step form of the same idea:

```ze
policy {
    prefix-list AUTHORIZED {
        entry customer { prefix 198.51.100.0/24; le 32; }
    }
    statement RTBH-IN {
        rule allow-authorized {
            when { prefix-list AUTHORIZED; community [ 65001:666 ]; }
            set { next-hop 192.0.2.1; }
            action accept;
        }
        rule allow-normal {
            when { prefix-list AUTHORIZED; }
            action accept;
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
    peer transit-a {
        connection { local { ip 203.0.113.1; } remote { ip 203.0.113.2; } }
        session { asn { remote 65001; } }
        filter { import { filters [ RTBH-IN ]; final deny; } }
    }
}
```

The peer can announce `198.51.100.0/24` and its more specific prefixes. Ze rewrites
the next hop only when the route also carries `65001:666`. The final `deny` rejects
prefixes outside that range. On Linux the rewritten next hop must resolve through a
device. To discard that traffic, route it to a dummy interface. A kernel `blackhole` route for that
address makes the gateway unresolvable and the route is never installed.

### Blackhole with origin validation

An operator who runs origin validation with `rpki { action { invalid reject } }`
must also set `blackhole-exempt`, or no blackhole announcement is honored.

A blackhole prefix is as long as possible, usually a /32 or a /128. A ROA for
the covering block carries its maxLength at the aggregate, often a /24. RFC 6811
then makes the /32 Invalid on length alone, and a session that rejects Invalid
routes drops the announcement before the blackhole logic sees it. The symptom is
a peer that reports the announcement as sent and a Ze that installs nothing.

```ze
bgp {
    router-id 192.0.2.1;
    session {
        asn {
            local 65000;
        }
    }
    peer transit-a {
        connection { local { ip 203.0.113.1; } remote { ip 203.0.113.2; } }
        session { asn { remote 65001; } }
        rpki {
            action { invalid reject; }
            blackhole-exempt true;
        }
        blackhole {
            communities blackhole;
            prefixes    192.0.2.0/24;
        }
        filter {
            import {
                final accept;
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->

The exemption is narrow. It keeps the route only when a covering VRP names the
route's own origin AS and disagrees on nothing but prefix length. A wrong origin
AS stays Invalid, which is the hijack RFC 6811 exists to catch. A prefix with no
covering VRP is NotFound rather than Invalid, so the exemption never reaches it.

Set `blackhole-exempt` on the same session that names a blackhole community. The
exemption reads the communities THAT SESSION agreed to, so a peer running RTBH on
`65001:666` gets it for `65001:666`. On a session that names no community at all
the exemption does nothing, and Ze logs that at configure time naming the peer.
<!-- source: internal/component/bgp/plugins/rib/yang/ze-rib.yang -- blackhole-honor-fields; internal/component/bgp/blackholecfg/blackholecfg.go -- Rule, Parse, Carries, Agreed; internal/component/bgp/plugins/rib/rib_blackhole.go -- coveredByAuthorized, blackholeRouteType; internal/component/bgp/plugins/cmd/announce/blackhole_agreement.go -- agreedSelector; internal/component/bgp/yang/ze-bgp-conf.yang -- leaf-list community; internal/component/bgp/policychain/statement_ops.go -- parseInlineCommunities; internal/component/bgp/plugins/rpki/yang/ze-rpki.yang -- blackhole-exempt; internal/component/bgp/plugins/rpki/blackhole.go -- invalidByLengthOnly, carriesAgreedBlackhole -->

## Holding a peer administratively down

The peer `shutdown` container holds the peer down while it is present. Ze opens
no session, answers an inbound connection with Cease subcode 5 (Connection
Rejected, RFC 4486 Section 4), and reports `state: idle` and
`peer-state: idle-hold`. A commit that adds the container to a peer whose
session is up closes it with Cease subcode 2 (Administrative Shutdown)
carrying `message` as the RFC 9003 Shutdown Communication. A commit that
removes it lets the peer connect.

```ze-peer
peer transit-a {
    shutdown {
        message "planned maintenance"
    }
}
```

`request peer <selector> enable` releases the hold without a commit, and
`request peer <selector> disable [<message>]` sets it again; a runtime change
lasts until a commit adds or removes the container. ExaBGP's `shutdown true`
migrates to this container.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- shutdown; internal/component/bgp/reactor/peer_admin.go -- holdAdminDown, rejectInboundConnection; internal/component/bgp/reactor/peer_settings_apply.go -- applyAdminShutdownChange -->

## Capabilities

Configure capabilities under `session { capability { } }` on a peer or group.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- peer-fields, session capability -->

| Capability | Config | Values |
|------------|--------|--------|
| 4-byte ASN | `asn4` | `enable` (default), `disable`, `require`, `refuse` |
| Route Refresh | `route-refresh` | `enable`, `disable`, `require`, `refuse`; absent means not advertised |
| Extended Message | `extended-message` | `enable`, `disable`, `require`, `refuse`; absent means not advertised |
| Link-Local Next Hop | `link-local-nexthop` | `enable`, `disable` |
| Graceful Restart | `graceful-restart { short-lived { restart-time 120; } }` | See [Graceful Restart guide](../graceful-restart/index.md) |
| ADD-PATH | `add-path { direction send/receive; limit { receive 10; } }` | See [ADD-PATH guide](../add-path/index.md) |
| Extended Next Hop | `nexthop { ipv4/unicast ipv6; }` | Per-family NH mapping |
| Software Version | `software-version { encoding legacy; }` | presence; `mode`, and `encoding` `draft` (default) or `legacy` |
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- capability definitions -->

Set the local BGP role directly on the peer or group, outside `session`.
For example, `role { import provider; }` advertises the provider role.
The other roles are `customer`, `rs`, `rs-client` and `peer`.
<!-- source: internal/component/bgp/plugins/role/yang/ze-role.yang -- role-config, peer and group augments -->

### Software Version toward FRR and ExaBGP

A peer running FRR or ExaBGP needs `encoding legacy`. Ze's default, `draft`,
sends the version string alone, as draft-abraitis-bgp-version-capability
defines it. FRR and ExaBGP send one length octet before the string instead,
and FRR 10.3.1 reads the first octet it receives as that length. For Ze's
draft form that length runs past the capability, so FRR sends an OPEN Message
Error NOTIFICATION and the session never comes up. `legacy` sends the form FRR
expects, and is a deviation from the draft kept for those peers. Ze reads
either form it receives.

```ze-routing-capability
capability {
    software-version {
        encoding legacy;
    }
}
```

`ze exabgp migrate` writes `encoding legacy` for every migrated peer that
enables software-version, since that is the form ExaBGP sent. A peer whose
ExaBGP config has no software-version capability gets none.
<!-- source: internal/component/bgp/plugins/softver/yang/ze-softver.yang -- software-version encoding leaf -->
<!-- source: internal/exabgp/migration/migrate.go -- keepExaBGPSoftwareVersionFraming -->

## Address Families

Configure families under `session { family { } }` on a peer or group.
Each family requires a `prefix { maximum N; }` block.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- peer-fields, session family -->

```ze-routing-family
family {
    ipv4/unicast { prefix { maximum 1300000; } }
    ipv6/unicast { prefix { maximum 300000; } }
    ipv4/mpls-vpn { prefix { maximum 500; } }
    l2vpn/evpn { prefix { maximum 10000; } }
}
```

Use `ze show plugin list` to see available families from registered plugins.
<!-- source: internal/component/bgp/plugins/nlri/ -- NLRI plugin Families registration -->

### A Peer That Declares No Family

The `family { }` block can be omitted. The session then negotiates
ipv4/unicast, which RFC 4271 carries with no capability at all. The OPEN
message carries no Multiprotocol capability in that case. That OPEN is correct,
and a peer daemon that follows RFC 4271 reads it as IPv4 unicast.

Ze sends the End-of-RIB marker for ipv4/unicast once it completes the initial
routing update, as RFC 4724 Section 4 requires. That update holds Ze's own routes
(static routes, `default-originate` and the peer's `update {}` block) and the
routes that `bgp-rib`, `bgp-rs` or `bgp-rr` had for the peer when the session came
up. A process that only creates routes does not hold the marker back, and routes
it pushes after the marker are delivered as ordinary updates. See
[what the marker follows, and when Ze stops waiting](https://github.com/ze-software/ze/blob/main/docs/architecture/behavior/peer-lifecycle.md#what-the-end-of-rib-marker-orders-and-what-it-does-not).
<!-- source: internal/component/bgp/reactor/initial_sync_marker.go -- awaitFirstRoutes -->

A decode plugin attached to the peer changes what Ze advertises. When the
config declares no family, Ze advertises the families decoded by plugins
attached to that peer, and the session negotiates those; if no decode plugin
is attached to that peer, Ze sends no Multiprotocol capability and falls back
to implicit `ipv4/unicast`.

Declare the block for any other family. The block replaces the implicit family,
so it must name IPv4 unicast too when the peer carries it:

```ze-peer
peer transit-a {
    session {
        family {
            ipv4/unicast {
                prefix {
                    maximum 1300000;
                }
            }
            ipv6/unicast {
                prefix {
                    maximum 300000;
                }
            }
        }
    }
    filter {
        import {
            final accept;
        }
        export {
            final accept;
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- peer-fields, filter-policy -->
<!-- source: internal/core/bgp/capability/negotiated.go -- Negotiate treats a side with no Multiprotocol capability as advertising ipv4/unicast -->
<!-- source: internal/component/bgp/reactor/session_negotiate.go -- buildOpenFromSnapshot, peer-attached plugin decode families when the config declares none -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- sendInitialRoutes, one End-of-RIB marker per negotiated family -->

### Prefix Limits

Every configured family must have a prefix maximum. Ze refuses to start without
one. The first example goes inside `session`. The following peer examples show
alternative limits for an existing `peer transit-a` under `bgp`. Keep its
connection settings and AS numbers when you change the limits.

A peer keeps its configured prefix limits when the plugin that registered a
family restarts. Ze remembers the family's numeric AFI and SAFI when it accepts
the configuration, so a new session can enforce its maximum while the plugin's
family name is unavailable.
<!-- source: internal/component/bgp/reactor/config.go -- parseFamiliesFromTree -->
<!-- source: internal/component/bgp/reactor/session_prefix.go -- prefixFamilyKey, prefixFamilyName -->
<!-- test: internal/component/bgp/reactor/config_test.go TestPrefixLimitUnknownFamilyRefusedAtParse -->

```ze-routing-family
family {
    ipv4/unicast {
        prefix {
            maximum 1300000
            warning 1170000
        }
    }
}
```

These limits sit above a full table. On 10 October 2026 the weekly routing
table reports counted
[1,083,585 IPv4 entries](https://seclists.org/nanog/2026/Oct/13) and
[253,727 IPv6 entries](https://thyme.apnic.net/ipv6/au/2026/10/10/weekly).
Both tables grow, so check the current size before you set a limit for a
full-table peer.

Warning defaults to 90% of maximum when not set. Enforcement behavior is set in
the same per-family `prefix` block, so each family gets its own policy:

```ze-peer
peer transit-a {
    session {
        family {
            ipv4/unicast {
                prefix {
                    maximum 1300000
                    teardown false
                    idle-timeout 30
                }
            }
            ipv6/unicast {
                prefix {
                    maximum 300000
                    teardown true
                }
            }
        }
    }
}
```

This peer warns on an IPv4 overflow and keeps the session, and stops the session
on an IPv6 overflow. Each family reads its own leaves. A family that sets no
value uses the default.

| Setting | Scope | Default | Description |
|---------|-------|---------|-------------|
| `teardown` | Per family | `true` | Send NOTIFICATION and close on exceed. `false` = warn only, and the UPDATE that crossed the maximum is dropped whole, not NLRI by NLRI. |
| `idle-timeout` | Per family | `0` | Seconds to wait before reconnect after this family stopped the session. 0 keeps the peer down. |
| `reconnect` | Per family | derived | `never`, `backoff` or `timer`. No value means `timer` when `idle-timeout` is above 0, and `never` when it is 0. |
| `count` | Per family | `offered` | Which prefixes the count compared against `maximum` holds. See below. |

#### What the count holds: `offered` or `installed`

The two values count different things. `offered` counts wire events, and
`installed` counts prefixes. RFC 4271 Section 6.7 does not say whether a prefix
limit governs what the peer offered or what the receiver kept, so this is an
operator choice rather than a fixed answer.

```ze-peer
peer transit-a {
    session {
        family {
            ipv4/unicast {
                prefix {
                    maximum 1300000
                    teardown false
                    count installed
                }
            }
        }
    }
}
```

| Value | What the count holds | What a re-announced prefix does |
|-------|---------------------|--------------------------------|
| `offered` | Every announcement the peer sends, the announcements of a dropped UPDATE included. It rises on an announcement and falls on a withdrawal, whatever prefix each one names | Raises the count again. The peer holds the same route, and the count says it holds two |
| `installed` | The set of prefixes this family currently holds. The count is that set's size | Nothing. The prefix is already in the set |

The difference shows up on a peer with route churn, which is every transit
session. BGP has no way to refresh one route: a peer changing an attribute sends
the same prefix again, and that replaces the path it sent before (RFC 4271
Section 3.1). `offered` reads that second announcement as a second prefix.
`installed` reads it as the prefix it already has.

For `installed`, identity comes from the family's registered route key, not the
whole NLRI encoding. Changing an MPLS label does not consume another slot.
A labeled withdrawal ignores its three Compatibility octets and releases the
matching route's slot. VPN Route Distinguishers remain part of the key, and
negotiated ADD-PATH identifiers, including zero, distinguish paths. A withdrawal
for another family, RD or Path Identifier cannot release that slot.
Both modes use the family's withdrawal framing; `offered` still subtracts each
withdrawal event rather than checking whether its route was held.
<!-- source: internal/component/bgp/reactor/session_prefix.go -- forEachPrefixEntry -->
<!-- source: internal/component/bgp/reactor/session_prefix_set.go -- prefixSetWalk.identity, prefixSetWalk.visit -->

Pick `offered` to bound how much a peer may SEND you, announcement by
announcement, and accept that a peer which re-announces will reach the bound
without ever holding that many routes. Pick `installed` to bound how many
distinct prefixes a peer may advertise to you at once, which is the number that
stops moving when the peer only churns attributes.

Neither value is the size of the RIB. Both counts are taken before import
policy runs. `show bgp peer` reports `routes-accepted`, the Adj-RIB-In size
AFTER that policy, because Ze stores no route the policy rejected, so a peer
whose prefixes the policy rejects reads lower there than in either count. It
also reports `routes-received`, the routes the peer holds before that policy,
each counted once: the number `installed` judges, which the session now keeps
for every family whatever its `count` setting. Neither value changes enforcement, either: both drop the
same UPDATE whole, and both send the same NOTIFICATION under `teardown true`.

`installed` keeps one entry per prefix for that family, so it costs memory in
proportion to what the peer sends, bounded by `maximum` when one is configured.
`offered` keeps a number.

The configured `count` mode (`offered` or `installed`) is exported as the `mode`
label on the four count-derived Prometheus metrics (`ze_bgp_prefix_count`,
`ze_bgp_prefix_ratio`, `ze_bgp_prefix_warning_exceeded`, and
`ze_bgp_prefix_maximum_exceeded_total`). Changing `count` across a reload
restarts the peer and retires the obsolete `(peer, family, mode)` series so
scrapes never mix modes. See the [Monitoring Guide](../monitoring/index.md#prefix-limits-rfc-4486)
for the full metric table and PromQL notes.

An UPDATE refused by any family's maximum leaves every `installed` set
unchanged, including withdrawals in that message. Its announcements and
withdrawals never reach consumers, so neither may change the installed count.
<!-- source: internal/component/bgp/reactor/session_prefix.go -- checkPrefixLimits, rollbackPrefixSets -->

> **`offered` counts announcements minus withdrawals, not what the peer holds.**
> A withdrawal for a prefix the peer never announced still lowers the count, so a
> peer sending N of them frees N slots Ze is still using, and the Adj-RIB-In can
> then pass the maximum. Ze accepts this: RFC 4271 Section 9 scopes the receiver's
> obligation to previously advertised routes, so a withdrawal naming anything else
> removes nothing and the RFC prescribes no counting rule for it.
> State `count installed` for the
> family when the maximum must bound the RIB against a peer that breaks that rule:
> it counts a set, so a withdrawal of something the set does not hold moves
> nothing.

#### After a prefix teardown, the peer stays down

A session stopped by a prefix limit does not come back on its own. Peer
commands report `state: idle` and `peer-state: idle-hold`. `ze show warnings`
names the family that stopped it, and the log says `peer held down`. If the
neighbor connects meanwhile, Ze answers with a Cease / Connection Rejected
NOTIFICATION and closes the connection. To recreate the peer, raise that
family's `maximum` and commit, or delete and add the peer.

This is the default because a peer that reconnects into the same limit exceeds
it again and flaps. To ask for the reconnect anyway:

```ze-peer
peer transit-a {
    session {
        family {
            ipv4/unicast {
                prefix {
                    maximum 1300000
                    reconnect backoff
                }
            }
            ipv6/unicast {
                prefix {
                    maximum 300000
                    idle-timeout 30
                }
            }
        }
    }
}
```

IPv4 comes back on the usual connect backoff, 5 to 60 seconds. IPv6 waits 30
seconds, and the wait doubles on each repeat teardown up to one hour. Ze refuses
a `reconnect` value that contradicts `idle-timeout` in the same block, for
example `reconnect never` beside `idle-timeout 30`.

### Protocol Event Capture

Ze can write every message a peer sends to a file, together with the config
operations applied while the capture runs. Replay the file on a developer
machine with `le test replay <file>` to drive the same state machine over the
same input. Capture is off by default. Turn it on for one peer when you need to
reproduce a session bug, and turn it off again.

```ze-peer
peer transit-a {
    capture {
        enabled true
        directory /var/lib/ze/capture
        maximum-size 100
        on-limit rotate
    }
}
```

| Setting | Default | Description |
|---------|---------|-------------|
| `enabled` | `false` | Capture this peer's inbound protocol events. |
| `directory` | `/var/lib/ze/capture` | Holds one file per peer, named `bgp-<peer-address>.jsonl`. Created if absent. |
| `maximum-size` | `100` | Hard cap on one file, in megabytes, range 1 to 1024. The writer refuses a record that would cross the cap, so a file never exceeds this value. |
| `on-limit` | `rotate` | `rotate` renames the full file to `<file>.1` and starts a fresh one, so the newest events are kept and the peer uses at most twice `maximum-size` on disk. `stop` closes the file, so the oldest events are kept. |

`ze doctor` reports a capture directory the daemon cannot write. When the writer
queue fills, Ze sheds events rather than stopping the BGP read loop, counts them
in `ze_bgp_capture_dropped_events_total`, and writes the gap into the file.

The file holds the peer's routing data: prefixes, AS paths, communities and
next-hops. It holds no local secret. TCP-MD5 keys never travel on the wire, and
captured config payloads are redacted. Handle the file like a routing-table
dump.

<!-- source: internal/component/bgp/reactor/capture_replay.go -- sessionCapture, startCapture -->
<!-- source: internal/component/bgp/reactor/config.go -- parseCaptureSettings -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container capture -->

### PeeringDB Prefix Data

Ze can query PeeringDB to suggest prefix maximums and resolve bare AS numbers to IRR AS-SETs. Ze has no built-in PeeringDB URL; configure `url` and `source-address` explicitly under `system peeringdb` (tab completion on `url` suggests `https://www.peeringdb.com` with a comment):

```ze
system {
    peeringdb {
        url "https://www.peeringdb.com"
        source-address auto
        margin 10
    }
}
```

| Setting | Default | Description |
|---------|---------|-------------|
| `url` | (none) | PeeringDB-compatible API base URL. Required (with `source-address`) when an IRR filter resolves a bare AS number, or before running `resolve peeringdb` or `update bgp peer <selector> prefix`. Tab completion offers `https://www.peeringdb.com`. |
| `source-address` | (none) | Outbound source IP address or `auto`. Required whenever `url` is set; setting `source-address` without `url` is also refused at validate, commit, and reload. |
| `margin` | `10` | Percentage added above PeeringDB prefix count (0-100). |

Use `resolve peeringdb max-prefix <asn>` to look up prefix limits, then apply them via the config editor.
<!-- source: internal/component/bgp/reactor/session_prefix.go -- prefix limit enforcement; internal/component/bgp/yang/ze-bgp-conf.yang -- prefix config -->
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- peeringdb config -->
<!-- source: internal/component/config/system/peeringdb_validate.go -- validatePeeringDBURLTree -->

### RIR Delegation Sources

`update resolve rir` and `country`-sourced `policy address-group` definitions
share the five Regional Internet Registry delegated-extended statistics files
configured under `system rir`. Ze contacts no registry that the configuration
does not name: a `country` address group requires all five registries
(`ripencc`, `arin`, `apnic`, `afrinic`, and `lacnic`), each configured with
either `url` and `source-address` or a local `file`, and `update resolve rir`
requires all five registries with `url` and `source-address`. Tab completion on
`url` offers each registry's published HTTPS URL with a comment:

```ze
system {
    rir {
        delegation-source ripencc {
            url "https://ftp.ripe.net/pub/stats/ripencc/delegated-ripencc-extended-latest";
            source-address auto;
            verify-md5 true;
        }
        delegation-source arin {
            file "delegated-arin-extended-latest";
            verify-md5 false;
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
}
```

| Setting | Default | Description |
|---------|---------|-------------|
| `delegation-source <registry>` | (none) | One block per registry, keyed by `ripencc`, `arin`, `apnic`, `afrinic` or `lacnic`. |
| `url` | (none) | Where that registry's delegation file is read from. HTTPS, or plain HTTP when the host is loopback. Mutually exclusive with `file`. Tab completion suggests the five published registry HTTPS URLs. |
| `source-address` | (none) | Outbound source IP address or `auto`. Required when `url` is set; refused when `file` is set or `url` is absent. |
| `file` | (none) | Single clean relative filename inside `<config-dir>/rir-import/` for local or air-gapped import (`address-group` plugin). Refuses path separators, `..`, leading `.`, and symlinks. Mutually exclusive with `url` and needs no `source-address`. |
| `verify-md5` | `true` | Verify companion `.md5` checksum (`<url>.md5` or `<file>.md5`, 4 KiB cap) before Ze accepts the file (`address-group` plugin). Set `false` only for a trusted mirror or local import without `.md5` files. |

A `country` address group missing any of the five registries is refused at
validate, commit, and reload with the `set` lines for each missing registry. At
`ze start`, the group stays defined, any previously stored list matching the
written registries stays enforced without contacting any registry, and the
missing registries are reported under `config-plugin-verify`. The sources are
read when `update resolve rir` runs and on every `address-group` config reload,
so a block committed after startup needs no restart. The stored ASN delegation
table records the URLs that run read.
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system/rir/delegation-source -->
<!-- source: internal/component/config/system/rir_validate.go -- validateRIRDelegationSourceURL -->
<!-- source: internal/plugins/addressgroup/yang/ze-address-group-conf.yang -- augment system rir delegation-source file, verify-md5 -->
<!-- source: internal/plugins/addressgroup/config.go -- resolveRIRSources, parseOneRIRSourceEntry -->
<!-- source: internal/plugins/addressgroup/rir_fetch.go -- fetchRIRSource, fetchRIRLocal, readRootRegularFile -->
<!-- source: internal/component/config/validators.go -- ValidateFetchURL -->

### AS Name Lookup

Ze looks up AS organization names and IP origin ASNs only when `system asn-lookup zone` is configured. Tab completion offers `asn.cymru.com` with a comment:

```ze
system {
    asn-lookup {
        zone asn.cymru.com;
    }
}
```

| Setting | Default | Description |
|---------|---------|-------------|
| `zone` | (none) | DNS domain zone (1-181 characters) queried as `AS<n>.<zone>`, `<reversed-v4>.origin.<zone>`, and `<reversed-v6>.origin6.<zone>` through the router's configured DNS servers. No `source-address` is needed because queries leave through the router's DNS servers. |

When `zone` is absent, web UI and looking glass pages display bare AS numbers with no warning and send no DNS queries, while `resolve cymru` and the `| origin` pipe refuse with `fix: set system asn-lookup zone asn.cymru.com`. Committing or removing `zone` takes effect on live lookups without a daemon restart.
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- container asn-lookup, leaf zone -->
<!-- source: internal/component/resolve/cymru/known_servers.go -- KnownZone -->
<!-- source: internal/component/lg/as_names.go -- ASNameNotConfigured, isASNameNotConfigured -->

## Hardware Tuning

Ze can apply hardware tuning at startup and on config commit. Tuning operations are Linux-only and require root or `CAP_SYS_ADMIN`.

```ze
system {
    tuning {
        cpu {
            governor performance;
        }
        irq-affinity eth0 {
            cpus 0,2,4-7;
        }
        ethtool eth0 {
            ring {
                rx 4096;
                tx 4096;
            }
        }
    }
}
```

`irq-affinity` and `ethtool` take the name that Linux gives the card, here `eth0`.
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- device-interface -->

| Path | Description |
|------|-------------|
| `tuning/cpu/governor` | CPU scaling governor: `performance`, `powersave`, `ondemand`, `conservative`, `schedutil` |
| `tuning/irq-affinity` | Per-interface IRQ CPU affinity (CPU list format: `0,2,4-7`) |
| `tuning/ethtool/ring/rx` | Receive ring buffer size (1-65535) |
| `tuning/ethtool/ring/tx` | Transmit ring buffer size (1-65535) |

Tuning is idempotent: only changed parameters are written. Write failures are reported but do not block the config commit. On non-Linux platforms the tuning block is accepted but no operations are applied.
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- tuning config -->
<!-- source: internal/component/host/tuning.go -- ApplyTuning engine -->

## Kernel Crash Capture

A Go panic is already captured and listed by `show crashes`. A kernel panic is
the uncovered case: the running kernel is gone, the appliance root is read-only
SquashFS, and there is no shell to run a post-mortem from. The operator gets a
reboot and no evidence.

This block asks the kernel to write its own panic message and backtrace into a
reserved memory region that a warm reboot does not clear. Ze reads the record on
the next healthy boot and stores it as an ordinary crash report.

```ze
system {
    crash-dump {
        enabled true;
        reserve 16;
        memory-image {
            enabled false;
            reserve 256;
        }
    }
}
```

| Path | Description |
|------|-------------|
| `crash-dump/enabled` | Store the kernel panic record as a crash report at the next boot (default `false`) |
| `crash-dump/reserve` | Memory the kernel reserves for the record, in megabytes, 4 to 256 (default 16) |
| `crash-dump/memory-image/enabled` | Also capture a full memory image (default `false`, amd64 only) |
| `crash-dump/memory-image/reserve` | Memory reserved for the capture kernel, in megabytes, 64 to 1024 (default 256) |

**The commit records intent. The next boot arms it.** The reservation is a kernel
boot argument, so this block on its own changes nothing about the running
kernel. Build the appliance image with `image.crash-dump` set (see
`docs/guide/appliance.md`) and reboot. Until then `show crashes` reports
`configured: true` and `armed: false` with the reason, and `ze doctor` raises
`doctor-crash-capture-unarmed`.

`memory-image` is refused at commit on any architecture other than amd64,
because the image is written by a kexec-staged capture kernel that Ze stages
nowhere else. Where the architecture allows it, the readiness block reports it
as unarmed with the shortfall in bytes until the crash directory has room for an
image sized to the target's RAM.
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- crash-dump config -->
<!-- source: internal/component/config/system/crashdump.go -- extraction and the intent it produces -->
<!-- source: internal/component/config/validators.go -- crashMemoryImageValidator, the architecture refusal -->

## Background Drift Checks

Ze compares what it programmed with what the dataplane holds while it serves
traffic, and raises the warning `doctor-dataplane-drift` when they differ.

```ze
system {
    diagnostics {
        drift-interval 60;
    }
}
```

| Path | Description |
|------|-------------|
| `diagnostics/drift-interval` | Seconds between two checks, 0 to 86400 (default 300). 0 turns the background checks off, and `show system drift` still checks when you run it |

`ze.system.diagnostics.drift-interval` overrides this leaf, and
`--system-diagnostics-drift-interval` overrides both. A commit applies a new value
without a restart. What the checks report is in
[Dataplane Drift](../production-diagnostics/index.md#dataplane-drift).
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- leaf drift-interval -->
<!-- source: internal/component/config/system/diagnostics.go -- extractDriftInterval -->
<!-- source: cmd/ze/hub/main_system.go -- applyDriftInterval -->

## SSH Heartbeat

[`commit monitored`](../config-editor/index.md#commit-monitored) uses these settings. It rolls a
change back when too many heartbeats in a row get no answer from the operator's client.

```ze
system {
    ssh {
        heartbeat {
            interval 2;
            loss-limit 10;
        }
    }
}
```

| Path | Description |
|------|-------------|
| `ssh/heartbeat/interval` | Seconds between two heartbeats, 1 to 60 (default 1) |
| `ssh/heartbeat/loss-limit` | Losses in a row that roll a change back, 1 to 60 (default 3) |

Raise them on a router behind a slow or unreliable line. An operator can set the
same two values on their own machine ([SSH heartbeat](../cli/index.md#ssh-heartbeat)).
Ze uses the two values of one side and never mixes them: it takes the side whose
interval times loss limit is longer, and the router's when both are equal.

Ze reads these leaves again for each monitored commit, so a change needs no
restart. The interval times the loss limit must be shorter than the
[SSH idle timeout](../cli/index.md#ssh-idle-timeout), or Ze refuses the monitored commit.
An idle timeout of 0 sets no such limit. It must also be shorter than the period of
the commit: with 2 and 10, Ze refuses `commit monitored 20`, and 21 is the shortest
that it accepts ([How long the period must be](../config-editor/index.md#how-long-the-period-must-be)).

`ze.system.ssh.heartbeat.interval` and `ze.system.ssh.heartbeat.loss-limit`
override these leaves, and the options `--system-ssh-heartbeat-interval` and
`--system-ssh-heartbeat-loss-limit` override both. The other SSH settings are in
the [environment block](#environment-block).
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- container heartbeat -->
<!-- source: cmd/ze/hub/ssh_heartbeat.go -- routerHeartbeat -->
<!-- source: internal/component/ssh/heartbeat_admit.go -- agreeHeartbeat, refuseLossTime -->

## Message Bus Delivery

Every participant on Ze's message bus — BGP peers and groups, bus endpoints
(`bus { endpoint <name> { ... } }`), and plugins with their own configuration
section — declares which messages it sends and receives. With nothing written
by the operator, every configured participant sends and receives what it
registered for, and `show config running | implied` displays those defaults
beside what you wrote.

Write a `bus { ... }` block on a peer, a group, a plugin's configuration
section, or centrally under `bus { participant <path> { ... } }` only when you
need to narrow allowed messages, restrict destinations (`to`) or senders
(`from`), or filter by message tags.
This excerpt assumes the endpoints `bgp-rib` and `rpki` already exist.
Use `bgp:update` in the peer's `send` list. Include `bgp:refresh` so the
RIB receives route refresh requests.

```ze-peer
peer transit-a {
    # Keep the existing connection and session settings.
    bus {
        receive {
            allow [ bgp:update ];
            from  [ /bus/endpoint/bgp-rib ];
        }
        send {
            allow [ bgp:update bgp:state bgp:refresh ];
            to    [ /bus/endpoint/bgp-rib /bus/endpoint/rpki ];
        }
    }
}
```

`send > to` replaces the registered destination set whole (there is no add
form); writing `none` sends to nobody. `receive > from` defaults to everybody;
writing `none` accepts from nobody. A `message` entry can override the destination or sender for one message.
To receive only the UPDATEs a peer sent, add
`message bgp:update { tag direction { value [ received ]; } }` under `receive`.
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- receive and send message tag filters -->

On a route-server client, a `send > to` list that names `bgp-rs` has to name
`bgp-adj-rib-in` too, under the name its endpoint has in your config. The same
holds for a list that names `bgp-rr` on any peer that feeds a route reflector,
iBGP or eBGP. A new client is sent the routes `bgp-adj-rib-in` holds, so Ze
refuses the commit when a peer's routes reach the route server or the reflector
and not that store. For example, the refusal can suggest this editor command
for a peer named `transit-a` when the endpoint already exists.

```console
set bgp peer transit-a bus send to /bus/endpoint/bgp-adj-rib-in
```
<!-- source: internal/component/bgp/config/bus_requirement_replay.go -- checkReplayStoreRequirements -->

The `direction` tag on `bgp:update` distinguishes `received` and `sent` UPDATEs.
Other BGP messages include `bgp:update-filtered`, `bgp:open`, `bgp:notification`,
`bgp:keepalive`, `bgp:refresh`, `bgp:state`, `bgp:negotiated`, `bgp:eor`,
`bgp:raw`, and `bgp:rpki`. `bgp:update-filtered` carries ingress-denied UPDATEs
for route-server clients (`rs-client true`) so `bgp-adj-rib-in` retains the
pre-policy population (RFC 7947 Section 2.1). Plugins may register more (for
example `bgp:update-rpki` from `bgp-rpki-decorator`). Command messages use the
`cli:<command path>` namespace.
<!-- source: internal/component/bgp/plugins/rpki_decorator/register.go -- rpkiDecoratorSends -->

Write a `bus` block on a group and every peer of that group inherits it item by
item, dynamic members included. A member that writes a field replaces only that
field from its group. `show event delivery` prints the edges the running config
produces, peer by peer.

Control whether a bus participant exchanges routes with the RIB using the `rib`
block (`to enable|disable;` and `from enable|disable;`, both `enable` by
default) on `bus { endpoint <name> { ... } }` or centrally on
`bus { participant <path> { ... } }`. This example adds a `rib` block to an
existing endpoint and assumes `transit-a` is already configured.

```ze-rib
bus {
    endpoint script-a {
        # Keep the endpoint's internal or external declaration.
        rib { to disable; from enable; }
    }
    participant /bgp/peer/transit-a {
        rib { to disable; from enable; }
    }
}
```

The `rib` block is a bus setting and is refused inside a `bgp` peer or group
block (the error points to `bus { participant <path> { rib { ... } } }`). On an
endpoint, `rib { to disable; }` sends originated routes straight to the direct
rail (bypassing RIB best-path election, carrying caller withdrawal attributes
and batch packing as written) and `rib { from disable; }` blocks messages from
the RIB. On a BGP peer, `rib { to disable; }` keeps received routes out of both
`bgp-rib` and `bgp-adj-rib-in` (while scripts subscribed to the peer still
receive them), and `rib { from disable; }` stops `bgp-rib` and `bgp-adj-rib-in`
from sending or replaying learned routes to that peer while the reactor answers
its `ROUTE-REFRESH` and `clear bgp rib out` from configured routes and the
direct record. Changing a peer's `rib` lines on reload re-establishes that
peer; changing a running endpoint's `rib to` is refused and requires restarting
`ze`.
<!-- source: internal/core/bgp/events/events.go -- EventUpdateFiltered -->
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- grouping participant-bus -->
<!-- source: internal/component/plugin/busgraph/delivery_graph.go -- DeliveryGraph -->
<!-- source: internal/component/plugin/busgraph/bus_filter_rib.go -- SenderRIBToDisabled, PeerRIBToDisabled, PeerRIBFromDisabled -->

### Opt-in Pre-Policy Adj-RIB-In (`pre-policy-rib`)

Configure `bgp { pre-policy-rib { ... } }` to keep an independent read-only copy of received routes before inbound import filters change or reject them. The pool shares `maximum-paths` (`1..262144`, default `32768`) and `maximum-wire-bytes` (`1024..268435456`, default `33554432`) across the listed peers and families.

```ze
bgp {
    pre-policy-rib {
        maximum-paths 32768;
        maximum-wire-bytes 33554432;
        peer transit-a {
            family [ ipv4/unicast ipv6/unicast ];
        }
    }
}
```

Inspect retained routes with `show rib bgp | pre-policy` (`| limit peer` with any peer selector, `| limit asn`, `| limit family`, `| limit exact`). The view requires `bgp-adj-rib-in` in-daemon and reports `coverage` and `selection-totals` alongside the retained routes.
<!-- source: internal/component/bgp/plugins/adj_rib_in/yang/ze-bgp-adj-rib-in-conf.yang -- container pre-policy-rib -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go -- show -->

## Route Filters

Route filtering is configured via `filter` blocks at bgp, group, or peer level.
Each direction is a presence container with an ordered `filters` list and a
required `final accept` or `final deny`. References name instances from
the top-level `policy` block or explicit `<plugin>:<filter>` plugin filters.
A reference to a plugin that is not configured rejects every route in that
direction, so name only filters you have. RPKI origin validation is not a chain
member: configure it under `bgp { rpki { } }` ([RPKI](../rpki/index.md)).
<!-- source: internal/component/plugin/server/server.go -- FilterOnError -->

```ze
policy {
    prefix-list BOGONS {
        entry ten { prefix 10.0.0.0/8; le 32; }
    }
    prefix-list CUSTOMERS {
        entry customer-a { prefix 198.51.100.0/24; }
    }
    statement REJECT-BOGONS {
        rule drop { when { prefix-list BOGONS; } action deny; }
    }
    statement CUSTOMERS-IN {
        rule allow { when { prefix-list CUSTOMERS; } action accept; }
    }
    statement PREPEND-2 {
        rule prepend { set { as-path-prepend 2; } action continue; }
    }
}

bgp {
    router-id 192.0.2.1;
    session { asn { local 65000; } }
    filter {
        import { filters [ REJECT-BOGONS ]; final accept; }
    }
    group customers {
        filter {
            import { filters [ CUSTOMERS-IN ]; final deny; }
        }
        peer customer-a {
            connection {
                local { ip 10.0.0.2; }
                remote {
                    ip 10.0.0.1;
                }
            }
            session {
                asn {
                    remote 65001;
                }
            }
            filter {
                export { filters [ PREPEND-2 ]; final accept; }
            }
        }
    }
}
```

Filters accumulate in order: bgp, then group, then peer. The most-specific
present direction supplies the effective final; an absent child inherits.
Every explicitly configured layer needs its own final, even if a child sets
one or the layer has no peers. Old list-only direction syntax is refused.

In a `statement` rule, `action accept` and `action deny` end the chain
immediately, `action next` steps to the next rule (or `default`), and
`action continue` moves to the next chain member; an external plugin filter's
accept continues the chain and reject stops it. A route that continues past
all filters receives the final decision. An empty policy such as
`export { final deny; }` rejects without calling a filter.
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->

Without a configured policy at any level, EBGP rejects announcements in that
direction under RFC 8212. The session can still establish. An example below that
configures one direction leaves the other one closed. IBGP accepts received
routes when policy is absent, but Ze sends a learned route to an IBGP peer only
under an export policy or through a route-server or reflector role.
Automatic `loop-detection` import
filters, auto-appended trailing `next-hop:auto` export steps, and inactive
references do not establish operator policy.
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd, Policy.Append, InternalPolicy -->

An inherited global or group policy supplies explicit operator intent.
Configure `final accept` only where route exchange is intended, with any filters
that the routing agreement requires. Loop-detection entries are prepended on
import unless the chain already names them, and built-in `next-hop:auto` is
appended at the export tail unless an unconditional `next-hop:self`,
`next-hop:unchanged`, or `next-hop:auto` is already present (`inactive:next-hop:auto`
is refused; write `next-hop:unchanged` explicitly to preserve received next hops
on eBGP). `inactive: filters NAME;` retains a reference but disables its
execution without changing an explicitly configured final.
A plugin can also insert a member of its own on the peers whose config asks
for it, ahead of yours; an inserted member does not establish operator policy
either ([Route Policy](../route-policy/index.md), "Members a plugin inserts for you").
<!-- source: internal/component/bgp/config/peers.go -- prependDefaultFilters, appendDefaultExportFilters -->
<!-- source: internal/component/bgp/config/filter_insertion.go -- insertDeclaredFiltersInInstance -->
<!-- source: internal/component/policy/chain.go -- ExtractChain, ConcatChains -->

See [Route Filters](../redistribution/index.md) for details.
<!-- source: internal/component/policy/chain.go -- ExtractChain, ConcatChains, CanonicalName -->
<!-- source: internal/component/bgp/config/redistribution.go -- canonicalizeFilterRefs -->

## Cross-Protocol Redistribute

Each `destination` names the protocol that receives the routes. Write an
`import` for each source. To restrict a source to one address family, match
`family` in a policy statement and name it in that import's `filters` list.

Here BGP imports IPv4 unicast routes from connected interfaces and all routes
from L2TP and IS-IS. IS-IS imports connected, static and BGP routes. The
`final deny` on the connected import into BGP applies only to that import.
<!-- source: internal/component/config/redistribute/yang/ze-redistribute-conf.yang -- destination, import, filters and final -->

```ze
bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
}
isis {
    net 49.0001.0000.0000.0001.00
}
policy {
    statement connected-v4 {
        rule allow-v4 {
            when {
                family [ ipv4/unicast ]
            }
            action accept
        }
    }
}
redistribute {
    destination bgp {
        import l2tp
        import connected {
            filters [ connected-v4 ]
            final deny
        }
        import isis
    }
    destination isis {
        import connected
        import static
        import bgp
    }
}
```

To select both IPv4 unicast and VPNv4 routes in a policy, use
`when { family [ ipv4/unicast ipv4/mpls-vpn ]; }`. The source must supply
the families the policy selects.
<!-- source: internal/component/bgp/plugins/nlri/vpn/types.go -- IPv4VPN -->
<!-- source: internal/component/policy/match_route.go -- compileRouteFamily -->

`import isis` pulls IS-IS SPF routes (both levels, single source `isis`) into BGP.
`destination isis` injects connected/static/BGP prefixes into the IS-IS link-state
database as Extended IP Reachability (TLV 135); `destination isis { import isis }`
is accepted by the schema but is a runtime no-op (loop prevention rejects
redistributing IS-IS into itself).

Ze loads `redistribute-orchestrator` automatically. The `bgp` source selects
best paths from the Loc-RIB. Use `ibgp` or `ebgp` to select only the paths
learned from that class of peer. To filter UPDATEs as they arrive, use a BGP
import policy. Redistribution applies after route selection.

A rule at the top level moves routes of the default network instance only. For a
`redistribute` block in a named instance, see
[Rules in a network instance](../redistribution/index.md#rules-in-a-network-instance).
<!-- source: internal/component/config/loader_redistribute.go -- redistributeBlocks -->
<!-- source: internal/component/config/redistribute/evaluator.go -- shared Global evaluator -->
<!-- source: internal/component/config/redistribute/consumer.go -- consumer registry -->
<!-- source: internal/component/plugin/all/ingress_redistribution_test.go -- no registered ingress filter drops an UPDATE for the redistribute block -->
<!-- source: internal/plugins/redistribute/redistribute.go -- orchestrator -->

### Prefix-List (Pure Data)

Named pure-data prefix sets live under `policy { prefix-list NAME { ... } }`
and are referenced from `policy { statement }` rules via `when { prefix-list NAME; }`.
Each list holds ordered named `entry` blocks carrying a `prefix` (canonical
CIDR prefix, bare host address normalized to `/32` or `/128`,
`@<address-group>`, or `none`) and optional `ge`/`le` bounds. Entries carry no
`action`: a route prefix belongs to the list when any entry matches it, and the
referencing `statement` rule decides whether to `accept`, `deny`, `next`, or
`continue`. When an entry names `@<address-group>`, every expanded member
across both address families (including complemented prefixes from
`invert yes`) must satisfy that entry's `ge` and `le` bounds, and prefixes with
host bits set are refused.
<!-- source: internal/component/bgp/plugins/filter_prefix/config.go -- parsePrefixLists, parseOneEntry -->
<!-- source: internal/component/policy/match_prefix.go -- ExpandPrefixBounds, ParsePrefixBounds -->

```ze
policy {
    prefix-list CUSTOMERS {
        entry block-a {
            prefix 10.0.0.0/8;
            ge 16;
            le 24;
        }
    }
    prefix-list BAD-LENGTH-V4 {
        entry too-big   { prefix 0.0.0.0/0; le 7; }
        entry too-small { prefix 0.0.0.0/0; ge 25; }
    }
    statement CUSTOMERS-IN {
        rule drop-bad-len {
            when { prefix-list BAD-LENGTH-V4; }
            action deny;
        }
        rule allow-customers {
            when { prefix-list CUSTOMERS; }
            action accept;
        }
    }
}

bgp {
    router-id 192.0.2.1;
    session { asn { local 65000; } }
    peer customer-a {
        connection {
            local { ip 10.0.0.2; }
            remote {
                ip 10.0.0.1;
            }
        }
        session {
            asn {
                remote 65001;
            }
        }
        filter {
            import { filters [ CUSTOMERS-IN ]; final deny; }
        }
    }
}
```

Keying `entry` by name lets multiple length ranges on the same base CIDR (such
as `0.0.0.0/0 le 7` and `0.0.0.0/0 ge 25`) coexist in one `prefix-list`. For
single-prefix or single-range rules, you can also write
`when { prefix 0.0.0.0/0 { le 7; } }` inline inside a statement rule without a
`prefix-list` wrapper.

Each `entry` has:

| Field | Type | Purpose |
|-------|------|---------|
| `prefix` | IPv4 or IPv6 CIDR (mandatory) | Base network prefix to match. |
| `ge` | uint8 | Minimum prefix length (inclusive). Must be at least the entry's prefix length and at most `le` (or 32/128). |
| `le` | uint8 | Maximum prefix length (inclusive). Must be at least `ge` (or the entry's prefix length) and at most 32 (IPv4) / 128 (IPv6). |

Length-bound defaults:

- **Neither `ge` nor `le` set:** exact match (`prefix-length..prefix-length`).
- **`ge` set alone:** `ge..32` (IPv4) or `ge..128` (IPv6).
- **`le` set alone:** `prefix-length..le`.
- **Both `ge` and `le` set:** `ge..le`.

**Multi-prefix UPDATEs.** When a BGP UPDATE carries several prefixes that hit
different rules in a `statement`, denied prefixes are dropped and accepted
prefixes are partitioned by identical folded attribute edits, emitting one
rewritten UPDATE per distinct group. A denied prefix in a section that cannot
be rewritten, such as a FlowSpec destination component, rejects the whole UPDATE.

Pure-data `prefix-list` instances are never placed directly in `filters [ ... ]`:
reference them inside a `statement` rule's `when { prefix-list NAME; }` block
on BGP, Loc-RIB, IGP export, and `redistribute` chains alike.

<!-- source: internal/component/bgp/plugins/filter_prefix/yang/ze-filter-prefix.yang -- prefix-list YANG container -->
<!-- source: internal/component/bgp/plugins/filter_prefix/config.go -- parsePrefixLists -->
<!-- source: internal/component/bgp/plugins/filter_prefix/condition.go -- compileBGPCondition -->
<!-- source: internal/component/bgp/policychain/statement.go -- compileBGPStatement -->

### IRR Prefix-List Filter

The `bgp-filter-irr` plugin generates prefix-list filters from IRR (Internet
Routing Registry) data and applies them as import filters, replacing the
external bgpq4 workflow. The `irr` plugin queries the configured whois server
for each AS-SET's prefixes and stores them; the filter enforces what it stored.
Ze carries no built-in whois or PeeringDB default: configure `system irr server`
and `source-address` explicitly (and `system peeringdb url` and `source-address`
when resolving bare AS numbers). Tab completion suggests `whois.radb.net`,
`rr.ntt.net`, and `rr.arin.net` for `system irr server` and
`https://www.peeringdb.com` for `system peeringdb url`, each with a comment.

```ze
system {
    irr {
        server whois.radb.net    # IRR whois server (required for IRR filters)
        source-address auto      # outbound source IP or auto (required with server)
        refresh-interval 3600    # seconds between re-queries: 0 (manual only) or 60-86400
    }
    peeringdb {
        url https://www.peeringdb.com  # PeeringDB API base URL (required for bare ASNs)
        source-address auto            # outbound source IP or auto (required with url)
    }
}

bgp {
    router-id 192.0.2.1;
    peer customer-a {
        connection { local { ip 198.51.100.1; } remote { ip 198.51.100.2; } }
        session {
            asn { local 65000; remote 65001; }
            irr {
                as-set AS-CUSTOMER    # omit it to let Ze find the AS-SET
            }
        }
        filter {
            import { filters [ bgp-filter-irr ]; final accept; }
        }
    }
}
```

Write `bgp-filter-irr` once, in a peer, a group or the `bgp` block. Each session
then accepts the prefixes of its own AS-SET and rejects all others. Ze takes the
first of these that exists:

1. the `as-set` of the peer's `session irr`
2. the `as-set` of its group's `session irr`
3. the AS-SET PeeringDB registers for the remote ASN
4. the prefixes registered to the AS itself (`AS65001`)

To name the AS-SET in the filter instead, write `bgp-filter-irr:AS-CUSTOMER`. It
wins over the four choices above. Two sessions of one AS can use two AS-SETs, and
the members of a dynamic group are filtered too.

If the IRR server does not answer, the stored prefix-list stays in force and
`show irr` reports the set as `failing`. With nothing stored yet, `show bgp irr`
reports `pending` and the session's announcements are rejected.
With `session { irr { enabled false; } }`, `bgp-filter-irr` passes all routes of
that peer to the rest of the chain.

For a complete configuration, verification workflow, troubleshooting table,
and local recording, see [Filter BGP Imports with IRR](../irr-filtering/index.md).

The `irr` plugin fetches the prefix-lists, refreshes each when
`system irr refresh-interval` says it is due, and on demand via `update irr all`.
It stores them as operational data in zefs (not in the config tree), so they
survive restarts and the filter enforces the stored lists with no query at start.

| Command | Purpose |
|---------|---------|
| `show bgp irr` | The AS-SET each session enforces, how it was chosen, its status, prefix counts and stored copy |
| `show bgp irr \| prefixes \| limit peer <peer>` | List all prefixes for a peer |
| `show bgp irr check <peer> <prefix>` | Test if a prefix would be accepted, and why not |
| `update irr all` | Fetch and store every AS-SET a consumer names, now |
| `update irr asn <asn>` | Fetch and store the AS-SET of one AS number |
| `update irr as-set <as-set>` | Fetch and store one AS-SET |

A route that the filter rejected before its list arrived, or that the old list did not hold, is evaluated again when a new list authorizes it. The filter asks the peer for the route with a ROUTE-REFRESH, which `bgp-filter-irr` registers on the message bus by default — no per-peer attachment is required (if you narrow a peer's `bus` block, keep `bgp:refresh` admitted from `/bus/endpoint/bgp-filter-irr`).

The page [IRR filtering](../irr-filtering/index.md) describes how this works.

<!-- source: internal/component/bgp/plugins/filter_irr/yang/ze-filter-irr.yang -- IRR filter YANG schema -->
<!-- source: internal/component/bgp/plugins/filter_irr/config.go -- parseIRRConfig -->
<!-- source: internal/component/bgp/plugins/filter_irr/filter_irr.go -- runFilterIRR, handleFilterUpdate, handleConfigure -->

### AS-Path List (Pure Data)

Named pure-data AS-path regex sets live under `policy { as-path-list NAME { ... } }`.
Each list holds ordered regex entries with no per-entry `action`: a route
matches `when { as-path NAME; }` in a `statement` rule when any entry's regex
matches its space-separated decimal AS path. Matching uses Go RE2 (linear time,
inherently ReDoS-safe). Use `[0-9]` instead of `\d` in regex strings (ze's
config parser interprets backslash as escape).

```ze
policy {
    as-path-list ALLOW-PEER {
        entry "^65001";
    }
    statement ALLOW-PEER-IN {
        rule allow-direct {
            when { as-path ALLOW-PEER; }
            action accept;
        }
    }
    as-path-list TRANSIT {
        entry "^[0-9]+( [0-9]+)+";
    }
}

bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    peer customer-a {
        connection { local { ip 203.0.113.1; } remote { ip 203.0.113.2; } }
        session { asn { remote 65001; } }
        filter { import { filters [ ALLOW-PEER-IN ]; final deny; } }
    }
}
```

<!-- source: internal/component/bgp/plugins/filter_aspath/yang/ze-filter-aspath.yang -- as-path-list YANG container -->
<!-- source: internal/component/bgp/plugins/filter_aspath/config.go -- parseAsPathLists -->

### Reject-ASN Filter

Named reject-asn lists live under `policy { reject-asn NAME { ... } }`.
A list names the ASNs that must not appear in the AS_PATH of a route exchanged
with a peer, and the keyword each ASN is written under says where in the path it
is unacceptable. A route matching any of them is rejected and the session stays
up.

```ze
policy {
    reject-asn NO-TRANSIT {
        indirect [ 174 3356 ];
        origin [ 65535 ];
    }
    statement reject-asn-NO-TRANSIT {
        rule allow-clean {
            when { reject-asn NO-TRANSIT; }
            action continue;
        }
        default deny;
    }
    reject-asn SHAPES {
        regex [ "^3356 174 " ];
    }
}

bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    peer peer-a {
        connection { local { ip 203.0.113.1; } remote { ip 203.0.113.2; } }
        session { asn { remote 65001; } }
        filter {
            import { filters [ reject-asn-NO-TRANSIT ]; final accept; }
            export { filters [ reject-asn-NO-TRANSIT ]; final accept; }
        }
    }
}
```

A list carries seven keywords.

| Keyword | Rejects the ASN where it is |
|---------|-----------------------------|
| `direct` | the peer you are talking to, prepends collapsed |
| `indirect` | anywhere it is NOT that peer: transit plus origin |
| `transit` | past the peer and not the last |
| `origin` | the last: it announced the route |
| `anywhere` | at any position |
| `nth <n>` | at collapsed position n, counted from you, 1-based |
| `regex` | matched by a Go RE2 pattern over the whole space-separated AS-path string |

Six of them are plain leaf-lists. `nth` takes a number, so it is written
`nth 2 [ 3491 ];`. The ASN leaf-lists are `uint32` and an `nth` index is bounded
1..255, so a word written where a number belongs and an index outside the range
are both refused by the schema. Also refused at load: a list that names nothing
at all, an `nth` entry with no ASN, a pattern that does not compile, and a
pattern longer than 512 characters.

`nth` counts RUNS, not tokens: a run of consecutive identical ASNs advances the
count once, wherever it sits. Otherwise a peer could move your rule by
prepending.

`direct` means the peer that SENT the route, prepends collapsed, and not the
first ASN in the path. `nth 1` is the positional question instead: in
`[3356 65001]` from AS65001, 3356 is at `nth 1` and is not `direct`. `indirect`
is the everyday choice: reject a route you reached THROUGH one of these ASNs,
while peering with one of them directly stays fine. An export chain is told the
destination peer rather than the sender, so nothing is `direct` there and
`indirect` covers the whole path.

The same ASN under two keywords unions rather than replacing, so `indirect` plus
`direct` is `anywhere`. A BGP chain reaches a list through a `statement` rule
whose `when { reject-asn NO-TRANSIT; }` condition names it (the condition holds
for clean routes that the list does not reject, so pair `action continue;` with
`default deny;`); a chain naming the list itself is refused at commit.

In the config editor, Tab inside a `reject-asn` list offers all seven keywords
with what each one covers, and Tab on any ASN leaf-list offers the well-known
transit-free ASNs with their network names. **Both are suggestions and neither is a constraint:** every
uint32 is accepted, including an ASN Ze has never heard of. Ze ships no ASN set
that any filter reads, so a network dropped from that list keeps working and a
network added to it changes nothing until you type the number.

To get the well-known set into a config without typing 15 numbers, run
`show bgp reject-asn known transit-free`. It prints one `indirect [ ... ];` line to
paste inside a `reject-asn` list, with the sources and the curated date as
comments. `show bgp reject-asn` then lists what each configured list holds, with
the network name for each ASN it recognizes.

<!-- source: internal/component/bgp/plugins/filter_path_asn/yang/ze-filter-path-asn.yang -- reject-asn YANG container -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/config.go -- parseRejectASNLists, positionsByKey -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/curated.go -- curatedTransitFree -->

### Community Match List (Pure Data)

Named pure-data community sets live under `policy { community-match NAME { ... } }`.
Each entry names a community value (`type` `standard`, `large`, or `extended`,
defaulting to `standard`) with no per-entry `action`: a route matches
`when { community-match NAME; }` in a `statement` rule when any listed community
is present in its matching attribute.

```ze
policy {
    community-match BLOCK-NO-EXPORT {
        entry no-export { type standard; }
    }
    statement BLOCK-NO-EXPORT-IN {
        rule drop-no-export {
            when { community-match BLOCK-NO-EXPORT; }
            action deny;
        }
    }
    community-match ALLOW-CUSTOMER {
        entry 65001:100 { type standard; }
        entry 65001:100:200 { type large; }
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
        connection { local { ip 203.0.113.1; } remote { ip 203.0.113.2; } }
        session { asn { remote 65001; } }
        filter { import { filters [ BLOCK-NO-EXPORT-IN ]; final accept; } }
    }
}
```

<!-- source: internal/component/bgp/plugins/filter_community_match/yang/ze-filter-community-match.yang -- community-match YANG container -->
<!-- source: internal/component/bgp/plugins/filter_community_match/config.go -- parseCommunityLists -->

### Policy Statements

Named composable policy statements live under `policy { statement NAME { ... } }`
and run in process across BGP, Loc-RIB, IGP export, and `redistribute` chains.
Each statement holds ordered `rule <name>` entries evaluated top to bottom, and
an optional `default` (`continue` when omitted, or `accept` / `deny`).

Each rule has:

- optional `when { ... }` conditions (every named condition must hold; values
  within one condition are alternatives; omitted `when` matches every route).
  On BGP chains, `when` accepts inline `prefix <member> { ge; le; }` (where
  `<member>` is a canonical CIDR prefix, bare host, or `@<address-group>` with
  per-key `ge`/`le` bounds validated across every expanded member including
  `invert yes` complements), `prefix-list`, `as-path`, `as-path-length`,
  `reject-asn`, `community-match`, inline `community`, `large-community`,
  `extended-community`, `rpki-validation-state`, `family`, `protocol`, and
  `next-hop` (canonical prefixes, bare hosts, `@<address-group>`, or `none`).
  Literal prefixes with host bits set are refused.
- optional `set`, `del`, `increment`, or `decrement` operations. Only present
  leaves are applied; undeclared attributes pass through unchanged.
- mandatory `action`:
  - `accept` — apply edits and accept immediately across the chain (post-policy
    RFC egress guards and trailing `next-hop:auto` still run on BGP export).
  - `deny` — drop immediately across the chain.
  - `next` — apply edits (visible to later rules in the same statement) and step
    to the next rule, or into `default` after the last rule.
  - `continue` — apply edits, exit the statement past `default`, and advance to
    the next member in `filters [ ... ]`.

`ze config validate` and `ze doctor` warn (`doctor-policy-next-into-default-deny`)
when the last rule of a `default deny` statement uses `action next`, because
matching routes would fall into `default deny`.

```ze
policy {
    prefix-list CUSTOMERS {
        entry block-a { prefix 10.0.0.0/8; ge 16; le 24; }
    }
    statement CUSTOMERS-IN {
        rule allow-customers {
            when { prefix-list CUSTOMERS; }
            set {
                local-preference 200;
            }
            action accept;
        }
    }
    statement PREPEND-3 {
        rule prepend {
            set {
                as-path-prepend 3;
            }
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
    peer transit-a {
        connection { local { ip 203.0.113.1; } remote { ip 203.0.113.2; } }
        session { asn { remote 65001; } }
        filter {
            import { filters [ CUSTOMERS-IN ]; final deny; }
            export { filters [ PREPEND-3 ]; final accept; }
        }
    }
}
```

| Leaf | Type | Range | Purpose |
|------|------|-------|---------|
| `set/local-preference` | uint32 | 0-4294967295 | Set LOCAL_PREF |
| `set/med` | uint32 | 0-4294967295 | Set MED |
| `del/med` | empty | present | Remove MULTI_EXIT_DISC from the route (import chains only; refused on export) |
| `set/origin` | enum | igp, egp, incomplete | Set ORIGIN |
| `set/next-hop` | union (`self`, `unchanged`, `auto`, IPv4, or global IPv6) | IPv4, global IPv6, or egress-only mode | Set NEXT_HOP (attr 3) or MP_REACH_NLRI next hop; `self`, `unchanged`, and `auto` are allowed on export chains only (refused on import at config load) |
| `set/as-path-prepend` | uint8 | 1-32 | Prepend local AS N times. On an import filter chain, attaching a statement with `as-path-prepend` to a route-server client (`session { rs-client true; }`, RFC 7947 Section 2.2.2.1) or to a peer with `session { asn { local-options [ no-prepend ]; } }` is refused at config load (export chains remain allowed). In an export filter it is not applied toward an internal peer (peer AS equals local AS, or the configured migration AS, RFC 7705 Section 4.2): RFC 4271 Section 5.1.2 forbids modifying the AS_PATH of a route advertised to one, so the route leaves with its AS_PATH unchanged and the rest of the rule still applies |
| `set/community-add`, `community-remove` | leaf-list (string) | `ASN:VAL` or well-known names | Add or remove standard communities (RFC 1997) |
| `set/large-community-add`, `large-community-remove` | leaf-list (string) | `GA:LD1:LD2` | Add or remove large communities (RFC 8092) |
| `set/extended-community-add`, `extended-community-remove` | leaf-list (string) | `target:ASN:NN`, `origin:ASN:NN`, or 16-hex-digit | Add or remove extended communities (RFC 4360). An export filter can add a non-transitive community (first octet with bit `0x40` set) for an external peer, except `0x43/0x00`, which needs `send-origin-validation-state true`. One that a received route already carried is still removed there, even when the filter adds the same value (RFC 4360 Section 6), except between two route-server clients (`rs-client true`, RFC 7947 Section 2.2.4) |
| `increment`/`decrement` | `local-preference`, `med`, `aigp` | 1-4294967295 | Saturating add or 0-floored subtract (mutually exclusive with `set` on the same attribute in the same rule) |

`increment` and `decrement` compute from the value the route carries. When the
route carries none, they start from `bgp { defaults { attribute { } } }`:

```ze
bgp {
    router-id 192.0.2.1;
    session {
        asn {
            local 65000;
        }
    }
    defaults {
        attribute {
            med              0;
            local-preference 100;
        }
    }
}
```

Those are the values without the block, and each leaf takes 0 to 4294967295.
They govern this arithmetic alone. A changed `med` does not move the Decision
Process, which compares an absent MULTI_EXIT_DISC as 0 whatever the leaf holds.
There is no `aigp` leaf, because RFC 7311 Section 4.1 removes a route with no
AIGP TLV from consideration rather than scoring it.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container defaults -->

`del { med; }` is the mechanism RFC 4271 Section 5.1.4 requires a speaker to
implement. It applies on an `import` chain only: that section requires the
removal before Decision Process phases 1 and 2, and the import chain is the only
chain that runs there. Attaching a statement carrying `del { med; }` to an
`export` chain is refused at config load (and reported by `ze doctor` under
`doctor-bgp-modify-med-ignored`). It is mutually exclusive with `set med`,
`increment med`, and `decrement med` in the same rule.

A metric received from one neighboring AS is already kept off a session toward
another with no configuration at all, which is the same section's propagation
rule. `del { med; }` is for the operator who wants the metric gone from the route
itself.

Inline community conditions inside `when` (`community`, `large-community`, and
`extended-community`) are leaf-lists: within one leaf-list, values are
alternatives; across different conditions in the same `when` block, every named
condition must hold.

<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list statement -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- augment /policy:policy/policy:statement/policy:rule/policy:set -->
<!-- source: internal/component/bgp/policychain/statement.go -- compileBGPStatement, runStatementMember -->
<!-- source: internal/component/bgp/policychain/statement_ops.go -- compileStatementRuleOps, parseInlineCommunities -->
<!-- source: internal/component/bgp/config/statement_checks.go -- checkExportStatementMEDDelete, checkImportStatementNextHop -->
<!-- source: internal/component/bgp/reactor/forward_med.go -- applyFactsMED -->

## FIB Programming

The system RIB selects one route for each prefix of each route table, then
publishes it to the FIB.
The `fib-withhold` leaf-list names the protocols whose selected routes ze does
NOT write:

```ze
rib {
    distance {
        ebgp 20;
    }
    fib-withhold [ bgp isis ];
}
```

The list is empty by default, so it withholds no protocol. When the operating
system already installs the winning route, as it does for a directly connected
prefix, Ze leaves that entry to the operating system.
<!-- source: internal/component/sysrib/sysrib.go -- recordOSInstalledWinner -->
It takes protocol names, and it accepts a name only when a protocol registered
it. A commit that names anything else is refused, and the message lists the
names ze accepts. A protocol that registers later needs no schema edit: it is
permitted, and the CLI completes it.

The accepted names are the protocols the running build contains. A build that
compiles out a protocol does not accept its name, because that build carries no
routes from it to withhold. The shipped daemon contains all of them. A config
written for the shipped daemon can therefore be refused by a reduced build, and
the error names what that build accepts.

**A withheld route is not a dropped route.** Ze declines the FIB write and
changes nothing else. The route stays in the Loc-RIB, whichever protocol
produced it, and `show rib | best` and `show rib | ecmp` still report it with
the equal-cost paths that competed for the prefix. It still competes on
administrative distance, and it still wins when its distance is the lower one.
`redistribute` still moves it into another protocol, and every reader of the
Loc-RIB still sees it. Only `system-rib/best-change`, the stream the FIB writers
read, drops it. Selection and programming are two stages, and `fib-withhold`
acts on the second one.

**The setting covers every FIB writer.** Ze can run more than one writer at the
same time. They all read one publish stream, so a withheld protocol reaches none
of them. `fib-withhold` cannot write BGP into VPP and withhold it from the
kernel.

The deployment this exists for is a controller or a route collector. Such a box
holds every peer's routes in the RIB and serves them on the plugin API. It
forwards no traffic, so a kernel route for each prefix is work with no reader.
`fib-withhold [ bgp ]` programs none of them. The RIB is untouched, and so is
`bgp-rib/best-change`, the stream the plugin API serves those routes on.
Withholding refuses the write outright. Ze reaches the same install decision
by four doors, a route arriving live, the permission sweep, a next-hop cascade
and a replay, and besides withholding only an SRv6 Service SID that no route
reaches (RFC 9252) makes any of them decline. Whether the resolver proved the
next-hop decides what the install RECORDS rather than whether it happens, so a
route whose next-hop the resolver cannot reach is still programmed: the
Loc-RIB is not the router's whole picture of reachability, and an IGP next-hop
on a link whose connected route no plugin inserted is on-link all the same.

<!-- source: internal/component/sysrib/yang/ze-rib-conf.yang -- fib-withhold leaf-list -->
<!-- source: internal/component/sysrib/fibimport.go -- recordWithheldWinner, applyFIBImport, fibStateChange -->
<!-- source: internal/component/sysrib/sysrib.go -- recomputeForwarding, cascadeRecompute, replayChanges, fibEntry, fibInstall -->

### Dummy FIB Backend (`fib dummy`)

Use `fib dummy` when Ze must select routes in the system RIB and write none of
them to any forwarding table:

```ze
fib {
    dummy { }
}
```

The `fib-dummy` plugin subscribes to `system-rib/best-change` and holds each selected route in memory.
It counts installs, replaces, removals, and invalid changes, and writes nowhere.
Because `fib dummy` is the operator's FIB choice, Ze adds no data-plane writer beside it.
Ze commits it under `interface backend kernel` or `interface backend vpp`.
The BGP Graceful Restart Forwarding State bit is clear, except for an address family under [`forwarding-state-always`](../graceful-restart/index.md#always-claim-preserved-forwarding), which a route reflector with `fib dummy` can set.
The container carries no leaf.

<!-- source: internal/plugins/fib/dummy/yang/ze-fib-dummy-conf.yang -- dummy container -->
<!-- source: internal/plugins/fib/dummy/register.go -- init, commandDecls -->
<!-- source: internal/plugins/fib/dummy/fibdummy.go -- dummyFIB, applyBatch -->

Choose between `fib dummy` and `rib { fib-withhold [ ... ] }` by whether any
protocol needs a forwarding table on the box:

- Use `fib dummy` on a control-plane-only node (such as a route reflector or route server) where no selected route belongs in the kernel or VPP.
  Use it also to test and benchmark the route path (BGP, protocol RIB, system RIB, and best-change consumer) without kernel programming cost.
- Use `rib { fib-withhold [ bgp ] }` when the box needs some protocols (such as IGP routes) in the forwarding table and you want to keep BGP routes out.

Ze refuses `fib dummy` at commit, reload, startup, and `ze config validate` beside any other FIB plugin.
That check covers config blocks (`fib kernel`, `fib vpp`, `fib p4`), `bus { endpoint ... { internal ...; } }` declarations, and `--plugin`.
The refusal and `ze doctor` report `doctor-dataplane-mismatch` with the line that fixes the conflict.

<!-- source: internal/component/config/dataplane_verdict.go -- evaluateNoPlaneFIBChoice, noPlaneFIBChoiceFinding -->

**Scope of `fib dummy`.** `fib dummy` covers routes selected by the system RIB only.
Features that write forwarding state by their own paths stay untouched: named-table static routes, policy routing, the IPsec tunnel-source guard, and interface addresses with their connected routes.
`fib-dummy` refuses MPLS label entries from LDP, RSVP-TE, OSPF Segment Routing, and BGP EPE so those protocols never advertise unforwarded labels (`doctor-fib-mpls-no-writer`).
`ze doctor` reports `doctor-fib-dummy-holds-routes` as a warning when any `NeedsDataPlane` producer is selected, and as info otherwise.

<!-- source: internal/plugins/fib/dummy/labels.go -- handleMPLSEntry -->
<!-- source: internal/plugins/fib/dummy/doctor.go -- checkFIBDummyHoldsRoutes -->

**Converting a running box from `fib kernel`.** `fib-kernel` leaves its
installed routes in the Linux kernel when it stops if `flush-on-stop` is `false`
(the default). To switch a running router to `fib dummy` and clear its
Ze-installed kernel routes without a restart:

1. Set `fib kernel flush-on-stop true` and commit so the running `fib-kernel`
   removes its owned routes when stopped.
2. Replace `fib kernel` with `fib dummy` (or add `fib dummy` when the engine
   added `fib-kernel` automatically) and commit.

If routes from an earlier `fib-kernel` run stay in the kernel because
`flush-on-stop` was `false`, flush them with
`ip route flush proto 250 table all` and
`ip -6 route flush proto 250 table all`.

<!-- source: internal/plugins/fib/kernel/yang/ze-fib-conf.yang -- flush-on-stop leaf -->
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- flushRoutes -->

Inspect held routes with `show fib dummy` (every row carries `programmed` set to
`no`) and cumulative totals with `show fib dummy | counters` (`forwarding` is
always `none`).

<!-- source: internal/plugins/fib/dummy/show.go -- routeRows, counters -->

## Segment Routing (`routing segment`)

Configure local SRv6 locator prefixes under `routing { segment { ... } }`:

```ze
routing {
    segment {
        srv6 {
            locator local {
                prefix 2001:db8:96::/64;
            }
        }
    }
}
```

Each `locator` entry requires a canonical masked IPv6 CIDR `prefix` from `/16`
to `/126` with no host bits set. Prefixes overlapping `::/96`,
`::ffff:0:0/96`, `fe80::/10`, `ff00::/8`, or another configured locator are
refused at validation and commit. Host offset `0` is reserved, and `/127` or
`/128` prefixes are refused because make-before-break binding SID replacement
holds two local binding SIDs simultaneously.

On VPP deployments (built with `ze_vpp`), `fib { vpp { srv6 { locator <name>; } } }`
optionally selects which configured locator `fib-vpp` uses when more than one
locator is defined:

```ze
interface {
    backend vpp;
}
routing {
    segment {
        srv6 {
            locator local {
                prefix 2001:db8:96::/64;
            }
        }
    }
}
fib {
    vpp {
        srv6 {
            locator local;
        }
    }
}
```

Configuring `routing { segment { srv6 { locator ... } } }` alone does not load
`fib-vpp` on kernel-dataplane routers.

<!-- source: internal/component/config/segmentrouting/yang/ze-segment-routing-conf.yang -- augment /rt:routing, container segment, container srv6, list locator -->
<!-- source: internal/component/config/segmentrouting/locator.go -- ParseCandidate, ParseSRv6Section, ValidateLocatorPrefix -->
<!-- source: internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang -- container srv6, leaf locator -->
<!-- source: internal/plugins/fib/vpp/register.go -- ConfigReads -->

## Static Routes

Routes can be configured directly per peer:

```ze-peer
peer transit-a {
    filter {
        export {
            final accept
        }
    }
    update {
        attribute {
            origin igp
            next-hop 10.0.0.2
            local-preference 100
            community [ no-export ]
        }
        nlri {
            ipv4/unicast add 10.0.0.0/24
            ipv4/unicast add 10.0.1.0/24
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- update-block, filter-policy -->

This excerpt deliberately permits export of the configured routes. An EBGP
peer without explicit export policy receives no announcements, including locally
configured routes. Import remains a separate decision.
<!-- source: internal/component/bgp/reactor/egress_inject_filter.go -- egressGate -->

A configured route is sent only when the session negotiated its address
family. A route whose family the peer did not advertise, an `ipv6/mpls-vpn`
route to a peer without the AFI 2 / SAFI 128 Multiprotocol capability for
example, is not sent on that session, and Ze logs a warning naming the peer,
the prefix and the family (RFC 4659 Section 3.4, RFC 4760). A VPN route also
needs at least one `label`: config load refuses one without. Config load also
refuses a `bgp-prefix-sid-srv6` whose SID structure declares a transposition the
route's family cannot carry: any transposition on a family without a label
field, such as `ipv6/unicast`, and a transposition length above 20 bits on a VPN
family (RFC 9252 Sections 5 and 7).

<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- static route config, update/attribute/nlri blocks -->
<!-- source: internal/component/bgp/reactor/peer_static_wire.go -- negotiatedStaticRoutes, the negotiated-family filter -->
<!-- source: internal/component/bgp/config/peers.go -- patchStaticRoutes, a VPN route requires at least one label, and the SRv6 transposition must fit the route family -->

## MPLS

Enable MPLS label processing on an interface (Linux LSR). This sets
`net.mpls.conf.<iface>.input=1`; the global label-table size is set via
the `net.mpls.platform_labels` sysctl.

```ze
interface ethernet core {
    mac { match 00:00:5e:00:53:01; }
    unit 0 {
        mpls { enabled true }
    }
}
```

BGP labeled-unicast routes are then programmed into the kernel MPLS FIB
(label push). Inspect installed entries with `show mpls forwarding`.

### RSVP-TE (traffic-engineered LSPs)

The `rsvp-te {}` container configures explicitly-routed MPLS tunnels with
bandwidth admission control. RSVP runs directly on IP (protocol 46, requires
`CAP_NET_RAW`).

```ze
rsvp-te {
    router-id 10.0.0.1
    interface eth0 {
        max-bandwidth 10e9
        max-reservable-bandwidth 8e9
    }
    tunnel to-egress {
        destination 10.0.0.9
        tunnel-id 1
        bandwidth 1e9
        explicit-route 1 {
            address 10.0.0.5/32
        }
        explicit-route 2 {
            address 10.0.0.9/32
        }
        fast-reroute {
            backup          facility
            node-protection false
        }
    }
    bypass around-eth0 {
        merge-point 10.0.0.5
        explicit-route 1 {
            address 10.1.0.5/32
        }
    }
}
```

`fast-reroute` on a tunnel requests RFC 4090 local protection (facility backup);
`bypass` defines a facility-backup LSP from this Point of Local Repair to a
`merge-point`, explicitly routed around the protected resource (ze has no CSPF).

Inspect LSP, interface, tunnel, and protection state with the component's
`show rsvp-te lsp`, `show rsvp-te interface`, `show rsvp-te tunnel`, and
`show rsvp-te fast-reroute` commands. See [RSVP-TE](../rsvp-te/index.md) for details and
current status.

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- unit/mpls/enabled -->
<!-- source: internal/plugins/rsvpte/yang/ze-rsvp-te-conf.yang -- rsvp-te -->

## IS-IS

The `isis {}` top-level container configures the native IS-IS link-state IGP
(ISO/IEC 10589, RFC 1195 / 5305 / 5301). IS-IS runs directly over Layer 2 and
requires `CAP_NET_RAW`. At least one Network Entity Title (`net`) is required;
the System ID is derived from the 6 octets before the NSEL of the first NET
unless an explicit `system-id` is given.

```ze
isis {
    net 49.0001.0000.0000.0001.00
    level l1-l2
    lsp-lifetime 1200
    hostname r1
    interfaces {
        interface core {
            circuit-type point-to-point
            metric 10
            hello-interval 10
            hold-multiplier 3
            priority 64
            address-family ipv4-unicast { }
        }
        interface branch {
            passive true
        }
    }
}
```

Per-interface `level-1 {}` / `level-2 {}` containers override metric, timers, and
DIS priority per level.

**Authentication** is configured as named `key-chains {}`. Each key has a
`key-id`, an `algorithm` (`cleartext`, `hmac-md5`, or `hmac-sha-1`/`224`/`256`/
`384`/`512`), a `secret` (stored `$9$`-encoded, like PPPoE/WireGuard keys), and
optional `send-lifetime` / `accept-lifetime` windows for hitless rotation. Chains
are referenced by per-interface (IIH Hellos) and per-level (LSP/CSNP/PSNP)
`key-chain` leaves: the *area* key for Level 1 and the *domain* key for
Level 2. Replace both redacted secrets with the keys agreed with your neighbors.

```ze
isis {
    net 49.0001.0000.0000.0001.00
    key-chains area-key {
        key 1 {
            algorithm hmac-sha-256
            secret <replace-with-secret>   # entered plaintext, $9$-encoded on commit
        }
    }
    key-chains iih-key {
        key 1 {
            algorithm hmac-sha-256
            secret <replace-with-secret>
        }
    }
    level-1 {
        key-chain area-key      # L1 LSP/CSNP/PSNP
    }
    interfaces {
        interface core {
            level-1 {
                key-chain iih-key    # L1 Hellos on this circuit
            }
        }
    }
}
```
<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- key-chains, circuit-level, instance-level -->

Under configured auth, a PDU with no, wrong, or misordered Authentication TLV is
rejected (no adjacency, not stored) and `ze_isis_auth_failures_total` increments.
A chain with no valid key sends and accepts nothing, so its adjacencies go down.

A commit, a SIGHUP reload, `ze config validate` and a start refuse a lifetime that is not in
RFC 3339 format, an `end` that is not after its `start`, a `cleartext` password longer
than 254 octets and an algorithm that is not in the list. For a chain in use, they also
refuse a chain with no key, a key with no secret and a secret that cannot be decoded. A
commit, a reload and `ze config validate` refuse a gap in a chain in use too: a time between two
`send-lifetime` windows in which no key can sign, unless that time is over. A window
includes the whole second it ends in, so an `end` at 23:59:59 and a `start` at 00:00:00
leave no gap. IS-IS still starts with a gap in its saved configuration: Ze logs it, `ze
doctor` reports it, and nothing that needs the chain is sent while the gap lasts. A SIGHUP
reload that adds `isis` starts IS-IS, so it logs a gap too and does not refuse it. A chain on a
level that the instance or the interface never forms has no effect.
<!-- source: internal/plugins/isis/auth_keystore.go -- validateKeyChainWithPrefix, refuseSendGapWithPrefix, lifetime.contains, withFormedChains -->
<!-- source: internal/plugins/isis/config_tx.go -- configParser -->

See [`docs/guide/isis.md`](../isis/index.md) for the full authentication behavior.
Adjacency, LSDB, SPF, and route install are delivered by the runtime IS-IS
feature set; this release wires the component, config, and circuits.

`isis { drain-on-shutdown <seconds>; }` (default `0`, `uint32` seconds) enables
IS-IS pre-stop drain on both `stop` and `restart`. Before teardown, IS-IS sets
the RFC 3787 overload bit in LSP 0, raises advertised IP reachability metrics in
originated LSPs (`0x7f000000` for wide TLV 135/236 and `63` for narrow TLV
128/130 so prefixes stay routable while preferring alternates), floods the
updated LSPs, and waits up to the configured seconds (bounded by the 60 s daemon
drain ceiling). A commit, a reload, `ze config validate` and a start refuse a value
above the IS-IS drain budget of 60 seconds.

On Linux with the kernel backend, you can also configure `isis {}` inside a
named network instance (`network { instance <name> { isis { ... } } }`) using
the same settings, per-instance `key-chains`, and per-instance `filter { export { ... } }`.
When several instances configure `drain-on-shutdown`, Ze drains every active
instance concurrently within the shared stop deadline. See
[IS-IS in a network instance](../isis/index.md#is-is-in-a-network-instance)
and [Network instances](../network-instances/index.md).

<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- isis config root, grouping isis-instance-config, leaf drain-on-shutdown -->
<!-- source: internal/plugins/isis/drain.go -- engine.drain, drainEngines -->

## PKI Certificate Store

The `pki {}` top-level container holds CA and device certificates for IPsec,
TLS, and other certificate-based features.

```ze-guide-pki
pki {
    ca <name> {
        certificate "<PEM or base64-DER>"
    }
    certificate <name> {
        certificate  "<PEM or base64-DER>"
        intermediate "<PEM or base64-DER>"   # optional intermediate CA
        private-key  $9$...                       # auto-encoded via ze:sensitive
    }
}
```

Each value is a PEM document, quoted so its line breaks are kept, or the same
material as base64-encoded DER on one line. Paste what a tool prints: a value
that opens `-----BEGIN` is read as PEM.

CA certificates are trusted roots for chain validation. Device certificates
include the certificate itself and optionally a private key (PKCS8, SEC1/ECDSA,
or PKCS1/RSA). Private keys use `$9$` sensitive encoding and are never shown in
CLI output.

Chain validation runs at config load: device certificates must chain to a loaded
CA. Expired certificates are rejected with a descriptive error.

<!-- source: internal/component/pki/yang/ze-pki-conf.yang -- PKI YANG schema -->
<!-- source: internal/component/pki/config.go -- PKI config parser -->

## IPsec VPN Configuration

The `vpn { ipsec {} }` container configures site-to-site IPsec VPN tunnels. The data model
defines ESP groups, IKE groups, and peers. Ze validates the configuration at load
time and negotiates IKEv2 directly. This example assumes interfaces `pppoe0` and
`vti0`, a `pki ca exa-vpn-ca` entry and a `pki certificate EXAFO000000400`
entry with its private key. See [Native IKEv2 and IPsec](../ipsec/index.md).

```ze-guide-ipsec
vpn {
    ipsec {
        interface pppoe0

        esp-group ESP-RW {
            lifetime 86400
            life-bytes 1073741824
            life-packets 1000000
            pfs disable
            proposal 10 {
                encryption aes128gcm
            }
        }

        ike-group IKE-RW {
            key-exchange ikev2
            lifetime 0
            close-action start
            dead-peer-detection {
                action restart
                interval 10
                timeout 30
            }
            proposal 10 {
                encryption aes128gcm
                hash sha256
                dh-group 14
            }
        }

        site-to-site {
            peer management-bridge {
                ike-group IKE-RW
                esp-group ESP-RW
                connection-type initiate
                local-address auto
                remote-address mgmt.example.com
                authentication {
                    mode x509
                    local-id EXAFO000000400
                    remote-id management-bridge
                    ca-certificate exa-vpn-ca
                    certificate EXAFO000000400
                }
                vti {
                    bind vti0
                }
            }
        }
    }
}
```

<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- site-to-site authentication -->
<!-- source: internal/component/ike/ipsec/config.go -- parseESPProposal -->

IKE and ESP accept `aes128`, `aes256`, `aes128gcm` and `aes256gcm`. IKE also accepts
`aes128ccm8`, `aes256ccm8`, `aes128ccm12`, `aes256ccm12`, `aes128ccm16` and `aes256ccm16`.
The number after `ccm` is the ICV size in octets, which RFC 5282 Section 7.2 gives its own
Transform ID. Section 7.2 recommends the 16 octet ICV for IKE.

ESP group lifetimes support simultaneous time and volume limits (RFC 4301 Section 4.4.2.1):
`lifetime` (0..86400 seconds, default `3600`), `life-bytes` (`0` or
`65536..18446744073709551615` bytes, default `0`), and `life-packets` (`0` or
`100..18446744073709551615` packets, default `0`). Setting a leaf to `0` disables that
limit. When multiple limits are active, whichever soft threshold hits first triggers a
`CREATE_CHILD_SA` rekey with a randomized 5% to 10% volume lead. Whichever hard ceiling
hits first stops the Child SA unconditionally. Commit refuses non-zero `life-bytes` or
`life-packets` on dataplane backends without SA counter readback (such as VPP).

The AES CCM set is for an `ike-group` only. An `esp-group` proposal that names one is
refused at commit, because no dataplane backend installs an AES CCM Security Association.

`null` is the reverse: it is for an `esp-group` only. It selects integrity-only ESP, the
ENCR_NULL transform, which RFC 4303 Section 1 requires to be negotiable. Ze offers it in
IKE_AUTH and CREATE_CHILD_SA and accepts it from a peer that offers it, and the Child SA is
installed with the null cipher and the proposal's integrity algorithm. A `null` proposal
needs `hash`, because RFC 4303 Section 3.2 forbids ESP with neither confidentiality nor
integrity. An `ike-group` proposal that names `null` is refused at commit, because RFC 7296
Section 5 forbids ENCR_NULL for the IKE SA.

ESP also accepts `chacha20poly1305` and `3des`. Both IKE and ESP accept
`sha256`, `sha384` and `sha512`. Only ESP accepts `sha1` for integrity.
Check that your data plane can install the ESP transforms you select.
<!-- source: internal/component/ike/crypto/transform.go -- espOnlyEncryptionRegistry, espOnlyIntegrityRegistry, prfRegistry -->
<!-- source: internal/component/ike/ipsec/algorithm_support.go -- EncryptionImplementedESP, HashImplementedESP -->

An IKE proposal requires `hash` beside every cipher, because it names the PRF that
RFC 7296 Section 3.3.3 makes mandatory. An ESP proposal requires `hash` beside a non-AEAD
cipher and refuses it beside an AEAD cipher, because an AEAD cipher carries its own
integrity.
DH groups: the schema accepts 1-31, and Ze implements 14 (MODP-2048), 19 (ECP-256) and
20 (ECP-384); a proposal naming any other group is refused at commit.
Authentication modes: `pre-shared-secret` (with a `$9$`-encoded key), `x509` (PKI store
references), `eap-tls`, `eap-mschapv2`, or `eap-md5`. RFC 7296 Section 2.16 discourages
`eap-md5`, which establishes no shared key, and the daemon warns once when a configuration
adopts it. See [IPsec VPN](../ipsec/index.md) for what it costs.

Cross-reference validation runs at config load: peer IKE/ESP group references must name
defined groups, `ca-certificate` and `certificate` names must exist in the PKI store,
and `local-id` must match the certificate's subject CN.

A `ca-certificate` is mandatory for `x509` and for every EAP mode. It is the trust anchor
the remote certificate must chain to, and without one any self-signed certificate would
authenticate. Every EAP mode also needs a `certificate`, which the responder signs its
AUTH with (RFC 7296 Section 2.16). Set `remote-id` as well whenever the authority issues
to more than one client: it is what binds the certificate to this peer. See
[IPsec VPN](../ipsec/index.md) for the identity rules.

This validation runs at commit and at reload. It does not run under
`ze config validate`, which reads the schema and does not run a plugin's config verifier.

<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- IPsec YANG schema -->
<!-- source: internal/component/ike/ipsec/config.go -- IPsec config parser -->
<!-- source: internal/component/ike/ipsec/validate.go -- cross-reference validation -->
<!-- source: internal/component/ike/engine/config.go -- validateIPsecSections is the ike plugin's OnConfigVerify body -->

## Interface Configuration

Use an existing Ethernet device for a physical link. To give a service
an address independent of a physical link, create a dummy interface.
Ze can select an Ethernet device by name or hardware MAC address. It
creates a dummy device under its configured name.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- ethernet, dummy, interface-l2 -->
<!-- source: internal/component/iface/config_apply.go -- bindDevices, applyConfig -->

### Add a service address

Use a Linux lab host where Ze has permission to manage network devices
(`CAP_NET_ADMIN`). Check `ze show interface` first. Choose an unused
name and address. Avoid changing the interface that carries your
management connection. Ze can remove addresses from a managed interface
when they are absent from its configuration.
<!-- source: test/plugin/iface-verbs.ci -- Linux netlink permissions -->
<!-- source: internal/component/iface/config_apply.go -- desiredState, applyConfig -->

Merge this entry into the router's configuration. A unit without
`vlan-id` places the address directly on the device.

```ze
interface {
    dummy service0 {
        unit 0 {
            ipv4 {
                address [ 192.0.2.10/32 ]
            }
        }
    }
}
```
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- dummy, unit, ipv4 address -->
<!-- source: internal/component/iface/config_apply.go -- unitOSName -->

For a daemon started from `ze.conf`, validate the file and
[reload it](../config-reload/index.md) if validation succeeds. Then inspect the
device on the router.

```bash
ze config validate ze.conf && ze signal reload
ze show interface service0
```
<!-- source: cmd/ze/hub/main_reload.go -- signalReload -->
<!-- source: internal/component/iface/cmd/show_interface.go -- handleShowInterface -->

Look for type `dummy` and address `192.0.2.10/32`. If creation fails
with `operation not permitted`, check the daemon's network privileges.
To remove this lab device, remove the `dummy service0` entry, validate
and reload. Confirm that `service0` is absent from `ze show interface`.
<!-- source: internal/component/iface/config_apply.go -- applyConfig, removedManagedNames -->
<!-- source: test/plugin/iface-verbs.ci -- dummy creation, address and removal -->

### Interface Types

| Type | Use |
|------|-----|
| `ethernet` | Manage an existing Ethernet device by name, `os-name` or hardware MAC. |
| `veth` | Create a virtual Ethernet pair. |
| `bridge` | Connect member ports at layer 2. |
| `bond` | Aggregate links, optionally with [LACP](#bond-interfaces-link-aggregation-and-lacp). |
| `dummy` | Host service addresses on a virtual device. |
| `loopback` | Configure the loopback interface without a list key. |
| `cross-connect` | Connect two ports inside the router, to [join two network instances](#join-two-network-instances). |

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- ethernet, veth, bridge, bond, dummy, loopback, cross-connect definitions -->

### Join two network instances

A `cross-connect` is a cable inside the router: a packet that enters one port leaves the
other. Each port is an interface with its own units. Put one port in each of two network
instances, and the two instances have a link between them. It works on Linux with the
`kernel` backend (`veth` pair) and on `vpp` (`ze_vpp`, via `pipe_create`/`pipe_delete`);
on `vpp`, `vlan-id` units lower to dedicated per-VLAN `pipe` pairs, ports from distinct
`cross-connect` entries can join a VPP `bridge` (with MAC learning), and unbridged ports and
VLAN units receive BVI-wrapped LCP TAPs for BGP and host listeners when `vpp lcp enabled true`
mirrors to the host namespace (`qos-map` on `cross-connect` VLAN units, bridging both ports of the
same `cross-connect`, and `bridge stp true` remain refused on `vpp`).

```ze
interface {
    backend kernel
    cross-connect red-blue {
        mtu 1500
        port rb-red {
            unit 0 {
                ipv4 {
                    address [ 192.0.2.1/30 ]
                }
            }
        }
        port rb-blue {
            unit 0 {
                ipv4 {
                    address [ 192.0.2.2/30 ]
                }
            }
        }
    }
}
network {
    instance red {
        table 1001
        interface [ rb-red ]
    }
    instance blue {
        table 1002
        interface [ rb-blue ]
    }
}
```

After the commit, `ze show interface rb-red` shows the port. Other settings name a port as
they name any interface, and a VLAN unit on it is `rb-red.<vlan-id>`. No setting can name
the entry `red-blue`. A port that no instance lists is in the default instance, and both
ports can be in the same one.

- Each instance reaches the addresses of the link. To reach a network behind the other
  instance, add a [static route](../static-routes/index.md#routes-in-a-network-instance) in each
  instance, or run BGP, OSPF or IS-IS [in the instances](../network-instances/index.md) over the link.
- `mtu` belongs to the pair and applies to both ports.
- A cross-connect has exactly two ports. When you give one of them another name, Ze deletes
  the pair and makes a new one, so both ports are down for a moment.
- On `backend kernel`, Ze takes over a veth pair that already has both names; on `backend vpp`,
  Ze adopts an existing `pipe` pair via `pipe_dump`. When some other device has the name
  of a port, Ze refuses the commit and prints the command that removes the device.
- If you change the name of a port in the file while Ze is stopped, the old pair is still
  there at the next start. Ze leaves it alone and reports the same command.
<!-- source: internal/component/iface/register_kind_cross_connect.go -- parseCrossConnect -->
<!-- source: internal/component/iface/cross_connect_apply.go -- applyCrossConnects, refuseHeldPorts -->
<!-- source: internal/component/iface/cross_connect_vpp.go -- verifyCrossConnectVPP -->
<!-- source: internal/component/bgp/config/vpp_cross_connect.go -- validateBGPVPPCrossConnect -->
<!-- source: internal/plugins/iface/vpp/pipe.go -- CreateVeth, deletePipeLocked, dumpPipes -->
<!-- test: internal/component/iface/cross_connect_apply_test.go TestCrossConnectJoinsInstances, TestCrossConnectPortsAreMadeAgain, TestVerifyRefusesHalfACrossConnect, TestStartRefusesHalfAPair -->

### Logical Name and the `os-name` Selector

An interface `name` is a logical, human-readable handle chosen by the operator. By
default the logical name is also used as the OS/kernel device name, so every interface
whose name already matches its kernel device resolves unchanged. To alias a logical name
to a *different* kernel device, set the `os-name` selector on an ethernet interface:

```ze
interface {
    ethernet uplink {
        os-name eth0;   # logical "uplink" binds to kernel device eth0
    }
}
```

Every subsystem that takes an interface (IS-IS, routing, and others) refers to the
logical name. A shared resolver in the `iface` component maps the logical name to its
kernel device via the `os-name` selector (defaulting to the name itself) and serves the
ifindex, MAC, MTU, and addresses, so operator-facing names are decoupled from kernel
device names. IS-IS, for example, resolves `isis { interfaces { interface uplink { } } }` to kernel
device `eth0` through this resolver. The device can also be selected by its hardware MAC
instead of by name (see [Binding by Hardware MAC](#binding-by-hardware-mac-macmatch)).

The `os-name` selector applies to **ethernet** interfaces, the kind Ze matches against
pre-existing kernel devices. Created kinds (dummy, veth, bridge, tunnels, wireguard,
xfrm) are made by Ze under their logical name, so `os-name` is ignored on them and the
logical name is always the kernel device name.

The config apply path follows the selector too. Addresses, MTU, the MAC override,
offloads, per-interface sysctl settings, admin state and mirrors are all applied to the
kernel device the selector names, and a VLAN unit is created on it. A VLAN device is
therefore named after the KERNEL device: `unit 100` on the `uplink` entry above makes
`eth0.100`, because the kernel composes the sub-interface name from its parent.

<!-- source: internal/component/iface/config_apply.go -- bindDevices, deviceFor, unitOSName -->
<!-- source: internal/component/iface/resolve.go -- Resolve, Addresses, osDeviceFor -->
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- leaf os-name -->

### Binding by Hardware MAC (`mac/match`)

Names and OS device names can change between boots (NIC reordering, slot moves). To pin a
logical interface to a physical NIC regardless of the name the kernel gives it, select the
device by its hardware MAC with `mac { match }`:

```ze
interface {
    ethernet uplink {
        mac {
            match a0:36:9f:12:34:56;   # bind "uplink" to the NIC with this MAC
        }
    }
}
```

The resolver scans every interface and binds `uplink` to the one carrying that MAC. It
matches the device's **permanent (factory) address** (`IFLA_PERM_ADDRESS`) when the NIC
reports one, so the binding **survives an operational MAC override** (`mac { address }`) on
the very same interface; for virtual devices that report no permanent address it matches
the current address instead. A device is a candidate only when the address it is matched
on is its **own**: a VLAN sub-interface inherits its parent's address, and a bridge or a
bond wears the address of a port it holds, so neither is ever a candidate. Without those
two exclusions, putting the selected port in a bridge, or adding a VLAN on it, made the
port's own selector ambiguous. `mac/match` **takes precedence over `os-name`** and, like
`os-name`, applies to **ethernet** only.

#### What happens when a selector does not name one device

| The selector names | Ze does |
|--------------------|---------|
| Exactly one device | Binds to it. Every setting on the entry is applied to that device |
| No device | **Defers** the binding. The commit succeeds, the entry is left unconfigured, and a warning names it. Nothing is applied to a device that merely shares the entry's logical name |
| More than one device | **Refuses the commit**, naming the entry and the candidates. Nothing distinguishes them, so binding to one would be a guess about which physical port the entry's addresses reach |

`ze doctor` reports the same two conditions before you start the daemon:
`doctor-iface-selector-unmatched` is a warning, `doctor-iface-selector-ambiguous` is an
error.

<!-- source: internal/component/iface/config_apply.go -- bindDevices, validateSelectors, devicesWithMAC -->
<!-- source: internal/component/iface/resolve.go -- matchByMACFrom, deviceMatchMAC -->
<!-- source: internal/component/iface/doctor_linux.go -- checkEthernetInterfaces -->
<!-- source: internal/component/iface/doctor_selector.go -- SelectedNetDevice, selectedNetDevice -->
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- leaf match (container mac) -->

### MAC Address Binding

For ethernet, veth, and bridge interfaces, the MAC container carries two independent
leaves. `mac { address }` **overrides** the operational MAC (omit it to keep the
hardware-assigned one); when set it must be unique within each type. `mac { match }`
**selects** the kernel device by its hardware MAC (see above). The two are independent: a
NIC can be matched by its permanent MAC and have its operational MAC overridden at the same
time. Names are descriptive labels chosen by the operator; `mac { address }` ties the named
config entry to a specific operational hardware address.

An override is applied to whichever device the entry resolves to, on every apply. So an
entry that carries `mac { address }` and reaches its device **by name** writes that address
onto a different NIC the first time the kernel gives the name to another port. `ze doctor`
reports that shape as `doctor-iface-mac-override-by-name`, at warning severity. Adding
`mac { match }` against the NIC's permanent address clears it: the override then follows
the NIC it was written for. Discovery writes no override on an ethernet for this reason.

<!-- source: internal/component/iface/doctor_linux.go -- macOverrideBoundByName -->
<!-- source: internal/component/iface/config_apply.go -- applyConfig, SetMACAddress -->
<!-- source: internal/component/iface/mac_restore.go -- restoreRemovedMACAddresses, macSnapshotTracker -->

Deleting `mac { address }`, removing the `ethernet` entry, or releasing a bond member
restores the device's permanent hardware MAC (`IFLA_PERM_ADDRESS`). On virtual interfaces
(and VPP interfaces) that report no permanent address, Ze records the
pre-override MAC in ZeFS under `meta/iface/original-mac` scoped to the current kernel boot ID
(`/proc/sys/kernel/random/boot_id`), and restores it on removal (including across daemon
restarts within the same boot). Snapshots from a previous kernel boot are discarded without
modifying device addresses. Changing `mac { address }` directly from one value to another
writes the new address without flashing through the permanent or recorded MAC, and a failed
commit rolls back the restored MAC while keeping the snapshot intact.

Deleting `mtu` works the same way: the device and its VLANs return to the MTU they had
before Ze first changed it, including when `mtu` was deleted while Ze was stopped. See
[Restoring the original MTU](../../features/interfaces/index.md#restoring-the-original-mtu).

<!-- source: internal/component/iface/mtu_restore.go -- restoreRemovedMTUs -->

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- unique "mac/address", container mac -->

### Discovery During Init

Running `ze init` discovers OS interfaces via netlink (Linux) or stdlib (other platforms)
and writes initial config to `<name>.conf`, named after the instance name it asked for, which
is the file a bare `ze start` on that store reads. An instance name that is not a valid file
stem (letters, digits and hyphens, up to 64) falls back to `ze.conf`, as `ze start` does.

The config opens with the SSH listener on the host and port `ze init` asked for, the
endpoint it also saves for `ze cli`, so the CLI reaches the daemon a bare `ze start`
runs. With the defaults:

```ze
environment {
    ssh {
        enabled true;
        server local {
            ip 127.0.0.1;
            port 2222;
        }
    }
}
```

The discovered interfaces follow it: every one discovery finds, including the ones another
program owns, such as `docker0` or a container's veth. A root ze then manages each of them.
When discovery fails, `ze init` warns and still writes the listener.

To choose, run `ze init --confirm`. After the instance name it asks about each discovered
interface the config can hold, the loopback included, and writes only the ones answered
yes. Each question names the kind and the device, then its MAC address, the bridge or bond
it is a member of, and its kernel alias, the hints that say which program owns it:

```
veth veth1a2b (mac 0e:00:00:00:00:02, member of docker0, alias "container web"): write it into the config? yes/no:
```

Only an explicit answer decides: `yes` or `y` writes the device, and `no` or `n` leaves it
out, in any case. There is no default. An empty line, or any other answer, is not
accepted: `ze init` prints one line on stderr naming the answers it takes and asks about
the same device again, until it gets one of the four. Piped input gives one line per
answer in `ze interface scan` order, after the five credential lines, and a line that is
not accepted is read the same way: the notice is printed and the next line answers the
same device. Input that ends before every device is answered is refused and no store is
written. The status line then reads `discovered <n> interface(s), wrote the <m>
confirmed into the initial config`. `--confirm` is refused with `--seed`, `--managed` and
`--from`, which write no discovered interface.

Each discovered interface gets an entry named
after its OS name, carrying one selector that binds it back to the device:

| Discovered kind | Selector written |
|-----------------|------------------|
| Ethernet reporting a factory address | `mac { match <permanent MAC> }` |
| Ethernet reporting none | `os-name <OS device name>` |
| Bridge, veth, dummy | `mac { address <MAC> }` and `os-name <OS device name>` |

Loopback appears as an empty `loopback { }` container.

A discovered ethernet gets **no** `mac { address }` override. That leaf imposes an address
on whatever device the entry resolves to, so an entry that binds by name and carries one
writes this NIC's address onto a different NIC the first time the kernel gives the name to
another port. Writing the factory address back also does nothing in the healthy case,
because it is the address the NIC already has. The created kinds keep the override: there
it is an instruction, and it pins the kernel's random choice across a recreate.

The same selectors are written by the appliance's first boot, which merges the config
template with its own on-device discovery.

The `--seed` flag skips this discovery and writes no initial config at all, listener
included: an appliance-image seed database must not bake the build host's interfaces into
the active config (they belong to the wrong machine and would shadow the appliance's
first-boot template). The appliance discovers its own interfaces at first boot instead.
`--managed` writes none either: a managed client's first config comes from its hub.

<!-- source: internal/plugins/init/main.go -- writeInitialConfig, writeSSHListener, discoverInterfaces, confirmInterfaces, readAnswer, profileFromFlags, seedFlag -->
<!-- source: internal/component/iface/discover.go -- DiscoverInterfaces -->
<!-- source: internal/component/iface/emit.go -- matchMACFor, emitSelectorBlock, emitSelectorSet -->
<!-- source: cmd/ze/ze_core_start.go -- bootstrapConfigFromTemplate, bootstrapFromDiscovery -->

### Example

```ze
interface {
    ethernet uplink {
        mac {
            address 00:1a:2b:3c:4d:5e;
        }
    }
    ethernet mgmt {
        mac {
            address 00:1a:2b:3c:4d:5f;
        }
        mtu 1500;
    }
    bridge fabric {
        mac {
            address 00:1a:2b:3c:4d:60;
        }
        stp true;
    }
    dummy blackhole {
    }
    loopback {
    }
}
```

The MAC address validator provides format checking and live autocomplete from currently
discovered OS interfaces when editing config interactively.

<!-- source: internal/component/config/validators.go -- MACAddressValidator -->

### Interface Offload and Steering

L2 interfaces (ethernet, dummy, veth, bridge, bond) support an `offload` container with
boolean leaves for hardware offload and software packet steering features. Each leaf
uses three-state semantics: `true` enables, `false` disables, absent preserves the OS
default (no kernel call is made).

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- offload container in interface-l2 grouping -->

| Feature | Mechanism | Description |
|---------|-----------|-------------|
| `gro` | kernel ioctl | Generic Receive Offload: aggregates incoming packets |
| `gso` | kernel ioctl | Generic Segmentation Offload: delays outgoing segmentation |
| `sg` | kernel ioctl | Scatter-Gather I/O: multi-buffer frame assembly |
| `tso` | kernel ioctl | TCP Segmentation Offload: hardware TCP segmentation |
| `lro` | kernel ioctl | Large Receive Offload: hardware RX coalescing (disable on routers) |
| `hw-tc-offload` | kernel ioctl | Hardware TC offload: NIC executes TC rules in hardware |
| `rps` | sysfs | Receive Packet Steering: distribute RX across CPUs |
| `rfs` | sysfs | Receive Flow Steering: steer RX to application CPU |

Ze talks to the kernel directly via ethtool ioctls and sysfs writes. The `ethtool(8)`
CLI program is not required.

```ze
interface {
    ethernet uplink {
        mac {
            address 00:1a:2b:3c:4d:5e;
        }
        offload {
            gro true;
            tso true;
            lro false;
            rps true;
        }
    }
}
```

Tunnel, wireguard, and PPPoE interfaces do not support offloads (the `offload` container
is part of the `interface-l2` YANG grouping, not `interface-common`).

### Bond Interfaces (Link Aggregation and LACP)

Define link aggregation interfaces under `interface bond <name>`. The Linux
kernel backend, verification rules, reload logic, doctor checks, and Prometheus
gauges are implemented, and QEMU tests prove them on Ze's runtime kernel. Bonds
on VPP (`backend vpp`) work too.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- list bond -->
<!-- source: internal/plugins/iface/netlink/bond_linux.go -- CreateBond, UpdateBond, BondAddMember, BondDelMember -->

```ze
interface {
    ethernet uplink-a {
        mac {
            match 02:00:5e:10:00:01;
        }
    }
    ethernet uplink-b {
        mac {
            match 02:00:5e:10:00:02;
        }
    }
    bond bond0 {
        member [ uplink-a uplink-b ];
        mode 802.3ad;
        hash-policy layer2+3;
        min-links 1;
        miimon 100;
        up-delay 0;
        down-delay 0;
        lacp {
            rate fast;
            mode active;
            system-priority 32768;
            select stable;
        }
        unit 0 {
            ipv4 {
                address [ 192.0.2.1/24 ];
            }
        }
    }
}
```
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- list bond, container lacp -->

Available modes are `802.3ad` (default), `active-backup`, `balance-xor`,
`broadcast`, and `balance-rr`. Use `hash-policy` only with `802.3ad` or
`balance-xor`. Use the `lacp` container only with `802.3ad`. Use `primary` and
`primary-reselect` only with `active-backup`, and list the `primary` interface
in `member`. The kernel-only `fail-over-mac` leaf accepts `none` (default),
`active`, or `follow`. The `miimon` interval defaults to `100` milliseconds,
and `up-delay` and `down-delay` must be multiples of `miimon` when `miimon` is
greater than `0`.
<!-- source: internal/component/iface/config_bond_verify.go -- verifyBondModeLeaves, verifyBondNumericBounds -->

Configure VLAN units, bridge membership, VRRP groups, class-of-service
profiles, QoS maps, and DHCP on the bond rather than on its enslaved members.
Ze creates bonds before bridges during apply so a bridge can list a bond in
`member`. On an enslaved Ethernet entry, Ze refuses `mtu`, `mac address`, and
any `unit` configuration, while allowing `mac match` and `os-name` hardware
selectors. Each member must be an Ethernet interface and can belong to only one
bond or bridge at a time.
<!-- source: internal/component/iface/config_bond_verify.go -- verifyBondMembers, verifyBondMemberOptions -->
<!-- source: internal/plugins/cos/yang/ze-cos-conf.yang -- bond and bond/unit augments -->
<!-- source: internal/plugins/vrrp/yang/ze-vrrp-conf.yang -- bond/unit/ipv4 and bond/unit/ipv6 augments -->
<!-- source: internal/component/iface/config_apply.go -- applyConfigPass bond creation before bridges -->

On the Linux kernel backend, changing `hash-policy`, `min-links`,
`lacp system-priority`, `primary`, `primary-reselect`, `miimon`, `up-delay`, or
`down-delay` updates the bond live. Changing `lacp rate`, `lacp mode`, or
`lacp select` sets the bond admin-down and back up while keeping members
enslaved. Changing `mode` or `fail-over-mac` releases members, sets the bond
admin-down, updates the bond, and re-enslaves members. Moving a member between
two bonds or between a bridge and a bond in one commit releases the old
membership before enslaving the member to the new aggregator.
<!-- source: internal/component/iface/config_bond_apply.go -- classifyBondSpecReload, releaseRemovedAggregatorMembers, runBondIfDownReload, runBondNoSlavesReload -->

Inspect live bond state and health with:

```
ze show interface bond0
ze cli -c "show interface | limit type bond"
ze doctor
```
<!-- source: internal/component/iface/show_interface.go -- ShowInterfaceCommand, NewShowInterfaceQuery -->
<!-- source: internal/component/iface/doctor_bond.go -- bondDoctorCheck -->

### Backend Capability Errors

The `interface`, `traffic/control`, and `firewall` components carry a `backend`
leaf. The YANG schema annotates feature nodes
with a list of supporting backends via the `ze:backend` extension. When the
config selects a backend that does not implement a used feature, commit and
`ze config validate` reject the config before any Apply call runs.

For `traffic/control` the gate enforces the "no backend configured" case
(non-Linux startup, or an explicit empty `backend` leaf) and one annotation, the
`rate` leaf of a root qdisc, which only `kernel` supports.

Example: the `veth` node (and `wireguard` `fwmark`) are annotated `ze:backend "kernel"`.
Selecting `backend vpp` while using them produces a diagnostic naming the YANG
path, the active backend, and the list of backends that DO implement the
feature. The `bridge`, `wireguard`, `cross-connect`, and `mirror` nodes, and the `gre`,
`gretap`, `ipip`, and `vxlan` tunnel encapsulations, are accepted on both backends
(`bridge stp true`, same-`cross-connect` bridge loops, and `cross-connect` VLAN `qos-map`
remain refused on VPP):

```
/interface/veth: feature not supported by backend "vpp" (supported: kernel)
```

Fix: change `backend` back to `kernel` (the default on Linux), or remove the
unsupported entries. The same gate runs at daemon reload (`SIGHUP`) and on
first-apply at startup, so the daemon cannot boot into an unworkable state.

<!-- source: internal/component/config/backend_gate.go -- validateBackendFeatures, walkBackendNode -->
<!-- source: internal/component/config/yang/coreyang/ze-extensions.yang -- extension backend -->
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- ze:backend annotations on bridge/tunnel/wireguard/veth/mirror -->

### PPPoE Client

An `interface pppoe-client` uses `source-interface` for Ethernet discovery and
`authentication` for the subscriber credentials. The client answers an LCP
renegotiation from the access network on the existing PPP session and the same
`pppN` device: it discards IPv4, and IPv6 when the client runs it, while it repeats LCP,
authentication and IPCP, the interface worker then applies any changed
address, MTU or default gateway, and forwarding resumes only once that is
done, so no packet leaves with the replaced address. This works behind a
wholesale LAC whose retail LNS (accel-ppp, for one) ignores the proxied LCP
and negotiates again.
<!-- source: internal/component/l2tp/pppoeclient/connected_session.go -- restart, awaitApplied -->
<!-- source: internal/component/iface/pppoe_client.go -- runSession -->

`source-interface` must name an interface the config declares: an entry of
any interface kind (an `ethernet` entry for a physical port), the peer end of a
veth, or a VLAN unit written `<interface>.<vlan-id>`. `ze config validate`, boot,
reload and commit refuse any other name, and name the command that declares it:
`set interface ethernet <name>`, or for a VLAN unit
`set interface ethernet <parent> unit <vlan-id> vlan-id <vlan-id>`. An `ethernet fiber { mac { match 00:00:5e:00:53:01; } }` entry is enough: with no unit and no
`mtu`, Ze sets the port administratively up and leaves its addresses and MTU
alone.
<!-- source: internal/component/iface/interface_reference.go -- configuredInterfaceReference, checkConfiguredInterface -->
<!-- source: internal/component/iface/config_apply.go -- desiredState, applyConfigPass -->

`source-interface` names an interface as you configured it, so an `ethernet`
entry with an `os-name` or `mac match` selector works: discovery and the PPPoE
session both run on the kernel device that selector picks.
<!-- source: internal/component/l2tp/pppoeclient/dialer.go -- Dialer.Dial -->

The client key is the name of the kernel device: Ze creates the session device
as `pppoe0` for `pppoe-client pppoe0`, on every session and every reconnect, so a
static route, a firewall match or NAT names the WAN by the key the operator wrote.
The kernel limits that name to 15 octets, so `ze config validate` refuses a
longer key, a key outside the interface-name pattern, and a key that another
configured interface (ethernet, bridge, dummy and the rest) already uses.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- pppoe-client -->
<!-- source: internal/component/iface/config.go -- refuseDuplicateInterfaceNames -->

The counter `ze_pppoe_client_renegotiations_total` uses the configured client
`name` as its label. It counts network-phase restart attempts, including failures,
so repeated access-network renegotiation remains visible when IPCP cannot finish.
<!-- source: internal/component/l2tp/pppoeclient/metrics.go -- bindClientMetrics, countRenegotiation -->

The `lcp` block sets the Configure-Request Restart timer and request budget.
`restart-timer` accepts 100 to 60000 milliseconds (default 3000), and
`max-configure` accepts 1 to 255 requests (default 10). The first request
counts toward the budget. A valid negotiation reply renews the budget where
the LCP state machine requires it. A convergence deadline of twice the timer
times the request budget bounds a peer that repeatedly refuses negotiation.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- pppoe-client lcp -->
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateLCP -->

`max-failure` accepts 1 to 255 consecutive Configure-Naks (default 5). After
that limit, further unacceptable peer options are rejected with their original
bytes. A sent Configure-Ack renews the Nak budget. A change applies to the next
session and its later LCP renegotiations.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- pppoe-client lcp -->
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateLCP -->

The `ipv6cp restart-timer` leaf controls IPv6CP retries separately from IPCP.
It accepts 100 to 60000 milliseconds and defaults to 3000. IPv6CP stops after
ten unanswered requests, while IPv4 can continue. From the tenth Configure-Nak
in one negotiation, a Configure-Nak no longer renews that count, and the timer
sends each next request. Changes apply to the next session, including later renegotiations
on that session.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- pppoe-client ipv6cp -->
<!-- source: internal/component/l2tp/pppoeclient/ipv6cp_client.go -- newClientIPv6CP, tick, receiveNak -->

Two more blocks tune dead-peer detection and the redial hold-off of each client.
`keepalive interval` (1 to 3600 seconds, default 10) is the time between two
LCP Echo-Requests, and `keepalive failures` (1 to 255, default 3) ends the
session one interval after that many unanswered requests in a row; an Echo-Reply
with the access concentrator's Magic-Number resets the count. `reconnect delay-min` (1 to 3600 seconds, default 1) is the wait before
the first redial, doubled for each further failure up to `reconnect delay-max`
(1 to 3600 seconds, default 60). A session that comes up resets the wait.
`ze config validate` refuses a value outside its range, and a `delay-max`
below `delay-min`. A change to these leaves alone keeps the running session:
the next session and the next wait use the new values. Any other change to the
client restarts it.

```ze
interface {
    ethernet fiber {
        mac { match 00:00:5e:00:53:01; }
    }
    pppoe-client pppoe0 {
        source-interface fiber;
        authentication { username user; password secret; }
        lcp {
            restart-timer 500;
            max-configure 3;
            max-failure 2;
        }
        ipv6cp {
            restart-timer 500;
        }
        keepalive { interval 5; failures 4; }
        reconnect { delay-min 5; delay-max 120; }
    }
}
```
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- pppoe-client lcp, keepalive, reconnect -->
<!-- source: internal/component/iface/pppoe_client_timing.go -- PPPoEClientTiming, parsePPPoEClientTiming, reconnectDelay -->

The `ipv6` container of a `pppoe-client` takes `enabled` (boolean, default
false: negotiate IPv6CP and install the link-local address), the shared IPv6
host leaves `autoconf`, `accept-ra` (0 to 2) and `forwarding`, and the
`dhcpv6` block with `enabled`, `pd length` (48 to 64) and `duid`, the same
leaves a unit's `ipv6` carries. Ze refuses them while `enabled` is not true.
On a unit and on a pppoe-client session alike, `accept-ra` above 0 also feeds
the router's DNS: the RDNSS servers of each accepted Router Advertisement
become an `ra` record of the `received` class (RFC 8106, see
[DNS resolver](../../features/dns-resolver/index.md)), and setting it back to 0
withdraws them.
The full example is in [PPPoE](../pppoe/index.md), "PPPoE client IPv6".
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- grouping ipv6-host, pppoe-client ipv6 -->
<!-- source: internal/component/iface/pppoe_client.go -- reconcilePPPoEClients, pppoeClientConfigChanged, setTiming -->
<!-- source: internal/component/iface/ra_rdnss.go -- raRDNSS.setTargets -->

### Route Priority

The `route-priority` leaf on a unit sets the Linux route metric for default routes
on that interface, or on the VLAN when the unit has a `vlan-id`. Lower values are preferred by the kernel. When a link goes down,
the metric is increased by 1024 to deprioritize the interface, allowing traffic to
shift to an alternative uplink. When the link comes back up, the original metric is
restored.

The leaf defaults to 254. A default route ze learns from the network (a DHCP lease,
a PPPoE session) is installed at that metric, so it ranks below a static route and
below every route a routing protocol produces. The number matches the order
`rib distance` uses for protocols: connected 5, static 10, ebgp 20, rsvp-te 100,
ospf 110, isis 115, ibgp 200. Those seven are declared in one place and every
protocol reads its own from there:
<!-- source: internal/component/sysrib/yang/ze-rib-conf.yang -- distance -->

```ze
rib {
    distance {
        connected 5;
        static 10;
        ebgp 20;
        rsvp-te 100;
        ospf 110;
        isis 115;
        ibgp 200;
    }
}
```

The block is optional and the values above apply whether or not you write it.
Administrative distance ranks one protocol against another for the same prefix,
and the lower value wins; it is not an IGP metric and not the IGP distance to a
next hop. `connected` defaults to 5 so an explicit static route or import filter
at distance 1..4 can override an interface route when needed; only `connected`
accepts 0 in this container. On Linux, `fib-kernel` also writes each programmed
route's resolved administrative distance as its kernel metric (`RTA_PRIORITY`),
so Ze routes rank above `route-priority 254` and Linux RA/DHCPv6 defaults (1024)
and coexist with them instead of colliding. `admin-distance` was
the former spelling, and a config still using it is refused with a message
naming the replacement. It is also the administrative distance a Cisco IOS DHCP client
gives the default route it learns, which is the same ranking decision on another
vendor. That distance is not a Linux metric, and ze does not read it: 254 is the
metric ze writes to the kernel.

These distances also apply to routes installed through plugin RPCs. The engine
selects `ebgp` or `ibgp` from the BGP path's session flags before choosing the
Loc-RIB winner; both retain `bgp` as their route owner.
<!-- source: internal/component/plugin/server/dispatch_route.go -- applyRouteInstall -->

Beside `distance`, the `rib` block takes a `fib-withhold` leaf-list. It names
the protocols ze withholds from the FIB, which is a later stage. See
[FIB Programming](#fib-programming).
The `pppoe-client` list carries its own `route-priority` leaf with the same default,
which ranks the route a PPPoE session installs when IPCP completes.

A carrier transition reaches the route metric through a queue that keeps one
entry per interface, so the metric always follows the state the link ENDED in. A
config commit stops and starts DHCP clients under the same lock the queue's
worker takes, so a link that flaps during a commit produces more transitions
than the worker can consume while the commit runs. The intermediate transitions
are superseded, and the final one is always applied. The Prometheus counter
`ze_interface_events_total` with `about="link"` counts both for each interface:
`result="coalesced"` is a transition that was superseded, and
`result="route-metric-repaired"` is a metric that ze had to move because the
recorded one contradicted the live carrier. See
[Interface Link Metrics](../monitoring/index.md#interface-link-metrics).
<!-- source: internal/component/iface/link_queue.go -- linkEventQueue.push, resyncCarrierState -->
<!-- source: internal/component/iface/metric_link.go -- linkSubject -->

The metric decides ownership, not only preference. ze installs a learned default
route with `RTM_NEWROUTE` in replace mode, and the kernel matches such a route on
destination, metric and table. It does not match on the protocol that installed it.
Two default routes at different metrics are two kernel routes, and the lower metric
forwards. Two default routes at the SAME metric are one kernel route, owned by
whoever wrote it last: a learned route at metric 0 replaces an operator's static
default at metric 0, gateway included.

Give each uplink its own `route-priority`. Two uplinks with the same value share one
kernel route, that of the uplink that wrote it last. When that uplink loses its carrier,
the other one does not take over.

For IPv4, ze installs the default route with that metric when a DHCP lease provides
a gateway. For IPv6, ze leaves the router advertisement default routes to the kernel
until the unit WRITES both `route-priority` above 0 and `ipv6 accept-ra 2`. Ze then
installs a `::/0` route with the configured metric for the routers on the link. The kernel
keeps a default route of its own for each router, at metric 4278198271 (`ra_defrtr_metric`),
so the route of Ze always wins. `ip -6 route` shows both. Keep `route-priority` below that
number. When Ze stops, or the configuration no longer asks for it, `ra_defrtr_metric` and
`accept_ra_defrtr` go back to the values from before Ze.

`accept-ra` is part of the test because any host on the link can send a Router
Advertisement. Without it Ze installs no IPv6 default route for one. With `accept-ra 1`
the kernel keeps the default route at its own metric, and accepts no advertisement once the
interface forwards, so write 2 on a router. A
unit that writes `route-priority` and no `accept-ra` is valid, and Ze says nothing about
it: the value ranks the default route of its DHCPv4 lease.

Several routers on one link share that metric, so the kernel holds one default route for
them, through the router whose route Ze wrote last. When that router is lost, Ze writes
the route through another one.

Ze removes the route of a router when the router advertises a Router Lifetime of 0, at most
about one second after its lifetime ends, when the router says that it is a host, when the
kernel cannot resolve its address while the link is up, or when the interface is deleted. When
the link goes down the route moves by 1024, as for IPv4, and it comes back with the link, but
never for longer than the last lifetime that Ze read. If another router is there after that,
its first Router Advertisement gives the route to it.

A commit that changes `route-priority` moves the IPv6 default routes of the interface to the
new metric at once. A commit that gives the unit its second leaf, `route-priority` or
`accept-ra`, writes the route of a router that Ze already knows at once. A commit that
removes either leaf, or sets it to 0, removes the routes that Ze installed.

The two written leaves are the whole test, and DHCP is no part of it. A unit that takes its
IPv6 address from SLAAC or from a static address, with no DHCP of either family, hands
ze the same ownership: ze moves the kernel's RA default route out of the way AND installs its
own at the written metric. The two go together on every unit, because one map answers
for both.

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- route-priority leaf, unit and pppoe-client -->
<!-- source: internal/component/iface/config.go -- defaultLearnedRouteMetric, parseUnits, parsePPPoEClientEntry -->
<!-- source: internal/component/iface/register.go -- handleLinkDown, handleLinkUp, handleLinkDownIPv6, handleLinkUpIPv6 -->
<!-- source: internal/component/iface/register.go -- writtenRoutePriorities, suppressRAForConfig, demoteKernelDefault, restoreKernelDefault, handleRouterDiscovered, handleRouterLost, writeRemainingRouter -->
<!-- source: internal/component/iface/instance_route.go -- refreshRouterRoutes, settleRouter -->
<!-- source: internal/component/iface/router_lifetime.go -- followRouters, followDueRouters -->
<!-- source: internal/plugins/iface/netlink/monitor_router_linux.go -- routeDeleted, handleNeighUpdate, routerFailed -->

```ze
interface {
    ethernet uplink {
        mac {
            address 00:1a:2b:3c:4d:5e;
        }
        unit default {
            route-priority 1;
            ipv4 {
                dhcp {
                    enabled true;
                }
            }
        }
    }
    ethernet backup {
        mac {
            address 00:1a:2b:3c:4d:5f;
        }
        unit default {
            route-priority 5;
            ipv4 {
                dhcp {
                    enabled true;
                }
            }
        }
    }
}
```

With this config, uplink (metric 1) is preferred over backup (metric 5). If uplink
goes down, its metric becomes 1025 (1 + 1024), so backup (metric 5) takes over. When
uplink recovers, its metric returns to 1 and traffic shifts back.

This example ranks the IPv4 default routes only. For IPv6 routers on the same uplinks, add
`ipv6 { accept-ra 2; }` to each unit: Ze then installs their default routes at the same
metrics, and the failover is the same. A unit that writes
no `route-priority` installs its learned default routes at 254 and leaves the IPv6
RA default routes to the kernel.

#### Upgrading from a release that installed learned routes at metric 0

**A DHCP, PPPoE or dhcp-auto default route now lands at metric 254.** Before this
release ze installed it at metric 0, where a plain static default route also lands.
The kernel holds one route per destination and metric, so the learned route replaced
the operator's static default, took its gateway, and re-stamped it `proto 253`. The
operator saw one route where they configured two. Both routes now exist and the
static one forwards.

**What changes on the box.** Read the routes with `show route | limit prefix default`. A learned
default that read `metric 0` yesterday reads `metric 254` today. Any policy that
matches on that metric (a `ip rule`, a firewall mark, a monitoring check) must name
254. A static default route that ze had silently taken over reappears with its own
gateway after the next lease, because ze no longer writes over it.

**To keep the old metric, write `route-priority 0` on the unit.** An explicit 0 is
not the same as an absent leaf: it puts learned routes back on metric 0, with the
takeover that metric carries. The `pppoe-client` list takes the same leaf with the
same meaning.

**A unit that writes no `route-priority` still leaves IPv6 to the kernel.** The
non-zero default did not hand ze the RA default routes of every interface. Writing
the leaf above 0 is what moves the kernel's route behind that of ze and installs `::/0`, and the unit
must also write `ipv6 accept-ra 2`. A unit that relied on `route-priority` alone
for its IPv6 default route must add `ipv6 { accept-ra 2; }`.

### VLAN 802.1p QoS Maps

VLAN units (units with `vlan-id`) accept two QoS maps that translate between
the 3-bit 802.1p PCP field of the 802.1Q tag header and the kernel's internal
packet priority. `ingress-qos-map` (keyed by PCP) classifies received tagged
frames: a frame arriving with the listed PCP gets the mapped internal priority,
which tc filters and nftables can then act on. `egress-qos-map` (keyed by
priority) stamps outgoing frames: a packet leaving with the listed internal
priority gets the mapped PCP on the wire, so downstream L2 switches honor the
class of service without inspecting IP headers. Both sides of every entry are
0-7; unmapped values fall back to 0. The maps require `vlan-id` and are
applied when the VLAN sub-interface is created. A reload that changes the maps
an existing VLAN resolves to, through an inline map edit or an edit to the
profile the unit uses, reprograms that VLAN in place, and a commit that fails
afterwards writes the previous maps back.

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- ingress-qos-map, egress-qos-map lists (qos-maps grouping) -->
<!-- source: internal/plugins/iface/netlink/manage_linux.go -- CreateVLAN IngressQosMap/EgressQosMap, UpdateVLANQoSMap -->
<!-- source: internal/component/iface/config_apply.go -- applyConfig, indexUnitQoS -->

```ze
interface {
    ethernet access {
        mac { match 00:00:5e:00:53:01; }
        unit v100 {
            vlan-id 100;
            ingress-qos-map 6 {
                priority 6;
            }
            egress-qos-map 6 {
                pcp 6;
            }
            ipv4 {
                address [10.0.0.1/30]
            }
        }
    }
}
```

This mirrors a BNG-style CoS setup: traffic classified to internal priority 6
(for example by a tc class matching DSCP CS6) leaves VLAN 100 of `access` with PCP 6 in
the 802.1Q header, and tagged frames arriving with PCP 6 are classified to
internal priority 6 for upstream scheduling. The configured maps are visible
in `show interface` output as `ingress-qos-map` / `egress-qos-map`.

**VPP backend limitation:** VPP's `qos record` copies the VLAN PCP value
verbatim into internal QoS bits, so ingress maps must be identity
(pcp == priority for every entry, e.g. `pcp 6 { priority 6; }`). Non-identity
ingress maps (e.g. `pcp 6 { priority 3; }`) are rejected at config validation.
An egress map on VPP translates only the priority of a packet that arrived on a
VLAN that has a QoS map itself: a packet from an untagged port, or from a VLAN
with no map, leaves with its priority unmarked. Use the kernel backend if
remapped ingress is required.

<!-- source: internal/plugins/iface/vpp/qos_vlan.go -- installVLANQoS -->
<!-- source: internal/component/iface/config.go -- validateVPPQoSMaps identity check -->

### Class-of-Service Profiles

Named 802.1p profiles define PCP-to-priority mappings that can be referenced
from interfaces instead of repeating inline `ingress-qos-map` / `egress-qos-map`
lists on every unit. The `class-of-service` section is provided by the cos
plugin. Profiles are inherited by all VLAN units on the interface; individual
units can override with a different profile or opt out with `none`. A unit
resolves its profile against the `class-of-service` section of the same
commit, so one commit can add a profile and the unit that uses it.

<!-- source: internal/plugins/cos/yang/ze-cos-conf.yang -- ieee-802.1p profile definitions -->
<!-- source: internal/component/iface/config.go -- parseUnits class-of-service resolution -->
<!-- source: internal/component/iface/config.go -- parseResolvedIfaceSections, candidateCoSProfiles -->

```ze
class-of-service {
    ieee-802.1p residential {
        ingress {
            pcp 0 { priority 0; }
            pcp 5 { priority 5; }
            pcp 6 { priority 6; }
        }
        egress {
            priority 0 { pcp 0; }
            priority 5 { pcp 5; }
            priority 6 { pcp 6; }
        }
    }
}

interface {
    ethernet access {
        mac { match 00:00:5e:00:53:01; }
        class-of-service residential;
        unit v100 { vlan-id 100; }
        unit v200 { vlan-id 200; class-of-service none; }
    }
}
```

The profile `residential` is applied to unit `v100` (inherited from the
parent interface). Unit `v200` opts out with `class-of-service none` and
gets no QoS maps. A unit cannot have both a class-of-service reference and
inline qos maps; the two are mutually exclusive.

Use `show class-of-service` to list the registered profiles and their
ingress/egress map entries.

<!-- source: internal/plugins/cos/register.go -- showProfiles, OnExecuteCommand "show class-of-service" -->

When Ze could not finish the cleanup of the maps a subscriber session changed,
correct the cause, then run [`request class-of-service
cleanup`](../command-reference/index.md#request-class-of-service-cleanup).
<!-- source: internal/plugins/cos/cleanup.go -- executeCoSCleanup -->

### Reverse Path Filtering (rpf-check)

The `rpf-check` leaf in the `ipv4` and `ipv6` unit containers controls unicast
Reverse Path Forwarding verification. Three modes are available:

| Value | Linux sysctl | Behavior |
|-------|-------------|----------|
| `disable` | `rp_filter=0` | No source address validation |
| `strict` | `rp_filter=1` | Packet must arrive on the interface the kernel would use to reach the source |
| `loose` | `rp_filter=2` | Source address must be reachable via any interface |

```ze
interface {
    ethernet uplink {
        mac {
            match 00:00:5e:00:53:01;
            address 02:00:00:00:00:01;
        }
        unit default {
            ipv4 {
                rpf-check strict;
            }
        }
    }
}
```

Linux has no IPv6 `rp_filter` sysctl, so IPv6 `rpf-check` is an nftables fib
lookup in prerouting instead. Ze owns one table for it, `ip6 ze_iface_rpf`, and
rebuilds it whole on every interface commit: each checked interface is a member
of the `strict` or `loose` set, and a unit whose leaf, unit or interface leaves
the config leaves the set with it. With no IPv6 `rpf-check` left, the table is
deleted. nftables refuses that deletion to a ze running without CAP_NET_ADMIN:
the interfaces still apply, and ze logs a warning that names the
`nft delete table ip6 ze_iface_rpf` command to remove a table a privileged run
left behind. A configured IPv6 check still fails to apply without the
capability.

| Value | nftables rule | Behavior |
|-------|---------------|----------|
| `disable` | none | No source address validation |
| `strict` | `iifname @strict fib saddr . iif oif missing counter drop` | Drop a packet whose source does not route back through the arrival interface |
| `loose` | `iifname @loose fib saddr oif missing counter drop` | Drop a packet whose source has no route at all; a default route counts |

Two sources are accepted before either check: link-local (`fe80::/10`) and the
unspecified address (`::`). Neighbor discovery, duplicate address detection
and DHCPv6 send from them, and a router never forwards them. `nft list table
ip6 ze_iface_rpf` shows the sets and the drop counters.

With `backend vpp`, VPP forwards outside the Linux kernel, so the `rp_filter`
sysctl alone would judge only what VPP hands the host. Ze therefore also turns
on VPP's uRPF for IPv4 on the interface's receive path, in the same mode:
`strict` drops a packet whose source does not route back through the arrival
interface, `loose` one whose source has no route with a real path (a default
route counts). Removing the leaf or the interface turns the check off. Packets
to a multicast address or to 255.255.255.255 always pass, so DHCP works.
`vppctl show interface features <vpp-name>` lists `ip4-rx-urpf-strict` or
`ip4-rx-urpf-loose`, and `vppctl show errors` counts the drops as `uRPF Drop`.

IPv6 `rpf-check` is implemented on the kernel backend only. With `backend vpp`
a commit that sets it is refused, naming the leaf, because VPP's uRPF drops
every unicast packet from a link-local source, which would break neighbor
discovery.

The legacy `rp-filter 0|1|2` integer syntax is still accepted for backward
compatibility but emits a deprecation warning. Use `rpf-check` in new configs.

<!-- source: internal/component/iface/config.go -- parseIPv4Settings, parseIPv6Settings, rpfMode -->
<!-- source: internal/component/iface/config_sysctl.go -- applySysctl -->
<!-- source: internal/component/iface/rpf6.go -- desiredIPv6RPF -->
<!-- source: internal/plugins/iface/vpp/rpf.go -- ReplaceIPv4RPF, errIPv6RPFUnsupported -->
<!-- source: internal/plugins/iface/netlink/rpf_linux.go -- ReplaceIPv6RPF, rpfDropExprs, rpfExemptRules -->

### IPv6 Router Advertisements

The `router-advertisement` container in a unit's `ipv6` container makes Ze send
IPv6 Router Advertisements on that unit (RFC 4861). Hosts on the link build
addresses by stateless address autoconfiguration (SLAAC), learn a default
router, and learn DNS resolvers. This is the job radvd does on other systems.

The container is Linux only and kernel backend only. A tree with `backend vpp` rejects
it at config verify with `feature not supported by backend "vpp"`.

```ze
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
                    reachable-time 30000;
                    retransmit-timer 1000;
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

| Leaf | Range | Unit | Default | Meaning |
|------|-------|------|---------|---------|
| `enabled` | boolean | | `false` | Send advertisements on this unit |
| `maximum-interval` | 4..1800 | seconds | 600 | Longest wait between unsolicited advertisements |
| `minimum-interval` | 3..1350 | seconds | 200 | Shortest wait between unsolicited advertisements |
| `router-lifetime` | 0..9000 | seconds | 1800 | How long hosts keep Ze in their default router list |
| `hop-limit` | 0..255 | | 64 | Hop Limit hosts put in their outgoing packets. 0 states no value |
| `managed` | boolean | | `false` | The M flag: hosts get their addresses from DHCPv6 |
| `other-config` | boolean | | `false` | The O flag: hosts get other configuration from DHCPv6 |
| `reachable-time` | 0..3600000 | milliseconds | 0 | Neighbor reachable time for hosts. 0 states no value |
| `retransmit-timer` | uint32 | milliseconds | 0 | Neighbor Solicitation retransmit time. 0 states no value |
| `prefix <cidr>` | list | | | One Prefix Information option for each entry |
| `prefix <cidr> on-link` | boolean | | `true` | The L flag |
| `prefix <cidr> autonomous` | boolean | | `true` | The A flag, which turns SLAAC on for this prefix |
| `prefix <cidr> valid-lifetime` | uint32 | seconds | 2592000 | How long the prefix stays valid |
| `prefix <cidr> preferred-lifetime` | uint32 | seconds | 604800 | How long addresses from the prefix stay preferred |
| `rdnss server` | up to 8 | | | Resolver addresses advertised to hosts (RFC 8106) |
| `rdnss lifetime` | uint32 | seconds | none | How long hosts use these resolvers |

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- container router-advertisement -->

Set `ipv6 forwarding true` on an advertising unit. Hosts send Ze their off-link
traffic. Linux forwards an IPv6 packet only while
`net.ipv6.conf.all.forwarding` is 1, or while the receiving device's
`force_forwarding` is 1. The per-device `net.ipv6.conf.<device>.forwarding`
alone forwards nothing: it makes the device act as a router, so it stops
accepting Router Advertisements unless `accept-ra` is 2. While any unit sets
`ipv6 forwarding true`, Ze holds `net.ipv6.conf.all.forwarding` at 1. The
kernel copies that value into every device's `forwarding`, so every device
then forwards and acts as a router. Ze writes back the `forwarding` of each
unit that sets it, so a unit with `ipv6 forwarding false` stays a host; a
device whose unit says nothing keeps the kernel's copy, as on FRR and VyOS.
When no unit forwards any more, Ze
gives the switch back to its earlier value, unless another part of Ze (the
kernel FIB writer) still needs it on. A sysctl setting of
`net.ipv6.conf.all.forwarding` overrides this, as any config value overrides a
default. Turning the switch on flushes the default routes the kernel learnt
from Router Advertisements on a device whose `accept-ra` is not 2; the next
advertisement installs them again.

`ze doctor` reports `doctor-iface-ra-forwarding` for each advertising interface
whose device `forwarding` is 0, and for each one whose kernel forwards no IPv6
(`all.forwarding` 0 and the device's `force_forwarding` not 1). Leave
`accept-ra` at 0 unless the same interface also learns from another router:
`accept-ra` above 0 also takes the RDNSS servers of that router's
advertisements into the router's `received` DNS servers, and with a written
`route-priority` it takes that router as an IPv6 default router
([Route Priority](#route-priority)).

<!-- source: internal/component/iface/config_sysctl.go -- applyIPv6ForwardingSwitch -->
<!-- source: internal/component/sysctl/sysctl.go -- write, reapplyManaged -->
<!-- source: internal/plugins/iface/ra/doctor.go -- checkRAForwarding -->

Two zero values are legal input and each one carries its own meaning.
`router-lifetime 0` says that Ze advertises its prefixes and its resolvers while
it is not a default router (RFC 4861 Section 4.2). `rdnss lifetime 0` tells hosts
to stop using the resolvers (RFC 8106 Section 5.1). `rdnss lifetime` has no
default: leave the leaf out and Ze sends 3 x `maximum-interval` instead, which
keeps "retire the resolvers" apart from "say nothing about a lifetime".

Config verify applies four cross-leaf rules and rejects the commit on each one:

| Rule | Rejected input |
|------|----------------|
| `minimum-interval` is at most 0.75 x `maximum-interval` | `minimum-interval 500` with `maximum-interval 600` |
| `router-lifetime` is 0, or at least `maximum-interval` | `router-lifetime 300` with `maximum-interval 600` |
| `preferred-lifetime` is at most `valid-lifetime` | `valid-lifetime 3600` with the default `preferred-lifetime 604800` |
| A prefix carries no host bits, and is not link-local | `prefix 2001:db8:1::1/64`, `prefix fe80::/64` |

The third row is the common trap. `preferred-lifetime` defaults to 604800, so
lowering only `valid-lifetime` below that number is rejected. Set both leaves
together.

<!-- source: internal/component/iface/config_ra.go -- raValidate, raParsePrefixEntry -->

A unit with `ipv6 delegated-prefix <pppoe-client> { subnet-id <id>; }` numbers
itself from that client's DHCPv6 delegated prefix and advertises the /64 with
lifetimes bounded by the delegation. Its Router Lifetime then follows the WAN
default route (RFC 7084 G-4). The PPPoE guide has the example
([PPPoE client IPv6](../pppoe/index.md#pppoe-client-ipv6)).

<!-- source: internal/component/iface/delegated_prefix.go -- parseDelegatedPrefixes, verifyDelegatedPrefixes -->

See [Interface Management](../../features/interfaces/index.md#ipv6-router-advertisements)
for the send loop, the counters, and the RFC references.

## Network instances

A network instance, also called a VRF, is a set of interfaces with a routing table of its
own. It runs on Linux with the `kernel` backend, and on `vpp` (`ze_vpp`):

```ze
interface {
    ethernet site-a {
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
        interface [ site-a ]
    }
}
```

`table` is a number from 1000 to 1999 that no other instance uses. Each interface has to be in
this configuration, and can be in one instance only. An instance can hold static routes, BGP
(`ipv4/unicast` and `ipv6/unicast`), IS-IS, and OSPF (each with per-instance redistribution and
`filter export`), policy routing, and BFD sessions. SSH, the web interface, the looking glass,
gRPC, gNMI, MCP and Prometheus can also [listen in an instance](#network-instance-of-a-listener).
An external plugin or ExaBGP script can be pinned to a declared instance with
`bus { endpoint <name> { network-instance <vrf>; external { ... } } }` (refused
on `internal` endpoints and undeclared VRFs), and `network { instance <vrf> {
bgp { ... } } }` shares BGP's YANG schema (`grouping bgp-instance-config` plus
per-VRF sub-plugin settings) inside the single multi-VRF BGP engine and its
built-in plugins (sharing one RPKI RTR cache and IRR datasets), while
router-global settings (`as-notation`, `drain-on-shutdown`, RPKI RTR servers,
BMP, `ls-export`, `epe`, `healthcheck`, and `route-server`) stay under top-level
`bgp`.

One top-level `firewall` block covers every instance. A rule selects an instance with
`input-network-instance` or `output-network-instance`
([Firewall](../firewall/index.md#network-instances-and-enslaved-interfaces)). Some services run
[in the default instance only](../network-instances/index.md#what-runs-in-the-default-instance-only).
<!-- source: internal/component/firewall/config.go -- the input-network-instance match -->
<!-- source: internal/component/firewall/validate.go -- validateNetworkInstanceMatch -->

[Network instances](../network-instances/index.md) has a full example, what a commit does to the traffic
of an interface that moves, what runs in the default instance only, and what Ze refuses.

When BGP is present (`ze_bgp`), each named instance also accepts optional
`route-distinguisher <rd>` and `route-target { import [...]; export [...]; both [...]; allow-ce [...]; }`
settings (`<asn>:<n>`, `<asdot>:<n>`, `<ipv4>:<n>`, or `target:`/`rt:` prefix).
`both` is a write-time shorthand (`ze:ephemeral`): on configuration load, `ze config fmt`,
and `ze config migrate`, `both` expands deterministically into deduplicated `import` and
`export` lists and disappears from saved output so later single-direction edits keep the
other direction intact. `export` requires a `route-distinguisher`, and each VRF's
`route-distinguisher` must be unique across instances. `allow-ce` lists CE Route Targets
preserved when exporting routes learned from CE BGP peers; omitting `allow-ce` strips
inbound CE Route Targets before attaching the instance's `export` Route Targets.
<!-- source: internal/plugins/networkinstance/yang/ze-network-instance-conf.yang -- container network, list instance -->
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- leaf network-instance -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- grouping bgp-instance-config -->
<!-- source: internal/component/bgp/plugins/rib/yang/ze-rib.yang -- augment /network-instance:network/network-instance:instance -->
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- typedef route-target, grouping route-target-policy -->
<!-- source: internal/component/config/route_target_both.go -- ExpandRouteTargetBoth -->
<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- augment /network-instance:network/network-instance:instance -->
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- augment /network-instance:network/network-instance:instance -->
<!-- source: internal/core/networkinstance/validate.go -- ValidateTableID -->
<!-- source: internal/core/networkinstance/l3vpn.go -- ParseL3VPNMap, ParseInstanceL3VPN -->

## Storage SMART Management

Ze can monitor disk health via direct ATA/NVMe ioctls (no `smartctl` binary needed).

```ze
storage {
    smart {
        enabled true;
        check-interval 1800;
        temperature {
            informational 45;
            critical 55;
            difference 4;
        }
        self-test {
            short {
                interval 24h;
                time 02:00;
            }
            long {
                interval 7d;
                time 03:00;
                day sunday;
            }
        }
    }
}
```

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `enabled` | boolean | `false` | Enable SMART monitoring |
| `check-interval` | uint32 (60-86400) | `1800` | Health poll interval in seconds |
| `temperature/informational` | uint8 (1-100) | `45` | Informational warning threshold (Celsius) |
| `temperature/critical` | uint8 (1-100) | `55` | Critical error threshold (Celsius) |
| `temperature/difference` | uint8 (1-50) | `4` | Rate-of-change warning threshold (Celsius per interval) |
| `self-test/short/interval` | duration | `24h` | Short self-test interval |
| `self-test/short/time` | HH:MM | `02:00` | Preferred time of day for short tests |
| `self-test/long/interval` | duration | `7d` | Extended self-test interval |
| `self-test/long/time` | HH:MM | `03:00` | Preferred time of day for extended tests |
| `self-test/long/day` | weekday | `sunday` | Preferred day for extended tests |

Temperature alerts are emitted to the report bus: `temp-high` (above informational),
`temp-rising` (rate of change exceeds difference), `temp-critical` (above critical),
`smart-failing` (SMART health status failed). Live status via `show storage smart`.

<!-- source: internal/component/storage/yang/ze-storage-conf.yang -->
<!-- source: internal/component/storage/manager.go -- Manager -->

## Authentication Users

Local operator users are declared under
`system.authentication.user`. The list key is the username; the base user
fields are a one-way bcrypt-hashed password and optional authorization profile
names. Builds with SSH add the optional `public-keys` list to each user.

At boot, the daemon merges configured users over the zefs bootstrap users and
publishes them with their authorization policy as one accepted generation.
SSH, web, REST, and gRPC read that live generation. Reload publishes a new
generation only after the candidate succeeds.
<!-- source: cmd/ze/hub/main_servers.go -- liveLocalUsers candidate assembly -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- publishAcceptedLocalIdentity, liveAcceptedLocalUsers -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig boot publication -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext reload publication -->

```ze-guide-password
system {
    authentication {
        user alice {
            plaintext-password "secret"     # write-only; hashed at commit and at load
            profile [ admin ]
        }
        user bob {
            password "$2a$10$..."           # canonical form, paste from `ze passwd`
            profile [ read-only ]
        }
    }
}
```

| Leaf | Stored on disk | Notes |
|------|---------------|-------|
| `password` | bcrypt hash (`$2a$10$...`) | Canonical, displayed in `show config`. Hand-editing a literal plaintext here triggers a `ze config validate` warning. |
| `plaintext-password` | only in a file you wrote | Junos-style write-only input. Ze bcrypt-hashes the value into `password` and removes this leaf. Ze never writes this leaf itself. |

Both leaves are inputs and only `password` reaches the running tree. Ze applies the
same transform on two paths:

| Path | What happens to the file |
|------|--------------------------|
| Editor `commit`, `ze config set`, `ze config import` | The file Ze writes carries the hash. It never carries the plaintext |
| A config file loaded at daemon start or at SIGHUP | Ze hashes the leaf in memory and leaves your file as you wrote it. It warns once, naming the file, because the plaintext is still in it |

For end-to-end usage (login, hashing, multi-user setup) see
[authentication.md](../authentication/index.md).
<!-- source: internal/component/authz/yang/ze-authz-conf.yang -- system.authentication.user base fields -->
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- public-keys augmentation -->
<!-- source: internal/component/config/password_hash.go -- ApplyPasswordHashing -->
<!-- source: internal/component/config/loader.go -- LoadConfig, warnPlaintextOnDisk -->

Remote AAA backends authenticate operators against a central server, with local
users as the fallback: `system.authentication.tacacs` (RFC 8907, see
[tacacs.md](../tacacs/index.md)) and `system.authentication.radius` (RFC 2865 operator
login, see [radius.md](../radius/index.md)). Both store their shared secret as a
`ze:sensitive` leaf and fall through to local bcrypt when the server is
unreachable.
<!-- source: internal/component/radius/yang/ze-radius-conf.yang -- system.authentication.radius -->
<!-- source: internal/component/tacacs/yang/ze-tacacs-conf.yang -- system.authentication.tacacs -->

### Authorization and web/API effects

Authorization profiles apply to command dispatch and web config mutation.
The web config editor checks the user's profile before `set`, `add`,
`delete`, `rename`, `commit`, or `discard`. Read-only users can still load
`/show/` pages. Terminal-mode web config commands use the same checks before
they mutate a draft.

REST and gRPC serve only callers that logged in, reads included. With no user
and no token, Ze opens neither API, on loopback either. Configure
`environment.api-server.token`, or create a user, before you enable them.
<!-- source: internal/component/api/types.go -- RequireCredential, CredentialFix -->

Config commits, discards, daemon reloads, and failed logins are recorded in
the local audit log. See [audit.md](../audit/index.md) for storage and query details.

<!-- source: internal/component/web/handler_config.go -- web config RBAC -->
<!-- source: internal/component/api/engine.go -- read-only API caller enforcement -->
<!-- source: internal/core/audit/audit.go -- audit Entry and actions -->

### Login-service authorization

Named `login-service` sets under `system authorization` restrict which doors (`ssh`, `web`, `looking-glass`, `rest`, `grpc`, `gnmi`, `mcp`) an account can log in through. Local users (`system authentication user`), TACACS+ privilege mappings (`system authentication tacacs-profile`), and RADIUS admin config (`system authentication radius`) each take an optional `login-service` leafref pointing at a declared set.

```ze-guide-password
system {
    authorization {
        login-service api-only {
            service [ rest grpc ]
        }
    }
    authentication {
        user monitor {
            password "$2a$10$..."
            profile [ read-only ]
            login-service api-only
        }
    }
}
```

Omitting `login-service` admits all doors. A set with no `service` entries denies all checked doors. Each service name validates against the surfaces registered in this build. Refer to [Authorization](../authorization/index.md#login-service-sets) and [Authentication](../authentication/index.md#login-service-authorization) for full rules.
<!-- source: internal/component/authz/yang/ze-authz-conf.yang -- system.authorization.login-service -->
<!-- source: internal/component/config/validators.go -- LoginServiceValidator -->
<!-- source: internal/component/aaa/login_profiles.go -- CheckLoginService -->

### TACACS+ AAA

`system.authentication.tacacs` adds RFC 8907 TACACS+ as the first backend
in the AAA chain; local bcrypt remains the fallback. Servers are tried in
declaration order on connection failure. Explicit FAIL replies stop the
chain (no fallthrough to local). See [tacacs.md](../tacacs/index.md) for the full
flow and operational notes.

```ze-guide-tacacs
system {
    authentication {
        tacacs {
            server 10.0.0.1 { port 49; key "$9$encrypted-key"; source-address auto; }
            server 10.0.0.2 { port 49; key "$9$encrypted-key"; source-address auto; }
            timeout 5
            accounting true
        }
        tacacs-profile 15 { profile [ admin ]; }
        tacacs-profile 1  { profile [ read-only ]; }
    }
}
```

| Leaf | Type | Default | Notes |
|------|------|---------|-------|
| `tacacs.server <ip>` | list, ordered-by-user | - | Failover order |
| `tacacs.server <ip>.port` | uint16 | 49 | TCP |
| `tacacs.server <ip>.key` | string (`ze:sensitive`) | required | Stored as `$9$` ciphertext |
| `tacacs.timeout` | uint16 (1-300) | 5 | Per-server connect timeout (s) |
| `tacacs.server <ip>.source-address` | ip-address or `auto` | required | Local source IP for outbound TCP to this server, or `auto` (`0.0.0.0` and `::` are refused) |
| `tacacs.authorization` | boolean | false | Per-command TACACS+ authorization |
| `tacacs.accounting` | boolean | false | START/STOP records on every CLI command |
| `tacacs-profile <N>.profile` | leaf-list | required | Map priv-lvl 0-15 to local authz profile name(s) |
| `tacacs-profile <N>.login-service` | leafref | none | Optional `system authorization login-service` set for this privilege level |

<!-- source: internal/component/tacacs/yang/ze-tacacs-conf.yang -- system.authentication.tacacs -->
<!-- source: internal/component/tacacs/config.go -- ExtractConfig -->

## Sysctl Configuration

Kernel tunables are managed by the `sysctl` plugin via a generic key/value list:

```ze
sysctl {
    setting net.ipv4.conf.all.forwarding {
        value 1
    }
    setting net.core.somaxconn {
        value 4096
    }
}
```

Keys use kernel-native names (e.g., the `/proc/sys/` path with `/` replaced by `.`
on Linux, or MIB names on Darwin). Known keys get type and range validation on
commit; unknown keys are validated by attempting the write. A few known keys
also refuse a value Ze cannot run with: `net.mpls.ip_ttl_propagate 0` is
refused, because with it Linux writes `net.mpls.default_ttl` into every MPLS
label Ze pushes instead of the packet's IP TTL, which RFC 3032 Section 2.4.3
forbids. Leave the key unset (the kernel default is 1) or set it to 1.
<!-- source: internal/core/sysctl/known_linux.go -- refuseMPLSTTLNoPropagate -->

The sysctl plugin uses three-layer precedence: config values (above) are authoritative
and override both transient values (`set sysctl` from CLI) and plugin defaults
(e.g., fib-kernel declaring forwarding=1). See the
[command reference](../command-reference/index.md#sysctl-kernel-tunables) for CLI usage.

When you remove a setting and commit, the key goes back to its transient value,
then to the plugin default, then to the value the kernel had before Ze wrote it.
Once that last value is back, Ze no longer manages the key: a value you set by hand
later stays when Ze stops. A commit writes only the keys whose value changes.

A setting uses the Linux name of an interface, and can name one that is not there, for example
`net.ipv4.conf.eth5.rp_filter` with no `eth5`. The commit is accepted, the router boots, and
every other setting is applied. Ze logs one warning that names the key, and `ze doctor`
reports `doctor-sysctl-not-applied` for as long as the setting waits. Ze writes the value when
the interface comes, and again when it goes away and comes back. Ze hears of a new interface
through its `interface` section. In a config without that section, the value is written at the
next start, or at the next commit that changes `sysctl`.

A commit is refused when it adds or changes a setting whose key no interface has, such as
`net.ipv4.conf.eth5.rp_fitler`, or whose key is missing from the kernel itself, or whose value
Ze or the kernel refuses. At a start none of these stops the router: Ze reports the setting in
the same way, does not write it, and applies the others. When a later commit without that
setting is rolled back, the setting comes back and waits again.

An integer can be written in the ways Linux reads it, for example `0x1`. Linux takes any
integer for `net.ipv4.ip_forward`, so `2` is accepted there, and any value but 0 means on. A
value with more than one number for a key that has one, such as `net.ipv4.ip_forward "1 2"`, is
refused at a commit and waits at a start, although Linux takes its first number.

Linux has some values under two names. A layer that holds one name holds the other too.

| Name | The same value |
|------|----------------|
| `net.ipv4.ip_forward` | `net.ipv4.conf.all.forwarding` |
| `net.ipv4.neigh.<iface>.retrans_time` | `net.ipv4.neigh.<iface>.retrans_time_ms` |
| `net.ipv4.neigh.<iface>.base_reachable_time` | `net.ipv4.neigh.<iface>.base_reachable_time_ms` |
| `net.ipv4.neigh.<iface>.unres_qlen` | `net.ipv4.neigh.<iface>.unres_qlen_bytes` |
| `net.ipv6.route.gc_min_interval` | `net.ipv6.route.gc_min_interval_ms` |

The neighbor names exist under `net.ipv6.neigh` too. A commit with two values for one of these is
refused, and the refusal gives the command that removes one. Except for the first row, the two
names count in different units, so a commit cannot have both. A router that starts with such a saved config takes
one setting, by the first of these rules that decides, and reports the other under
`doctor-sysctl-not-applied`:

1. a value that Ze accepts, before one that it refuses;
2. a value that is not 0, before 0;
3. the name in the second column of the table.

Ze writes nothing when the kernel has the value already, so a restart of Ze does not stop
forwarding. When you change `net.ipv6.conf.all.forwarding` from 1 to 0 beside
`net.ipv6.conf.all.force_forwarding 1`, Linux clears the forced forwarding of every interface,
and Ze turns it on again at once. IPv6 packets can be lost in that moment.

A setting under `net.ipv4.conf.default` is also the value of each interface whose own key was
never written, because Linux copies it there. The same holds for `net.ipv4.neigh.default` and
`net.ipv6.neigh.default`. An interface that has a setting of its own keeps it.
<!-- source: internal/component/sysctl/sysctl.go -- parseSysctlConfig, applyConfig, settle -->
<!-- source: internal/component/sysctl/absent_settings.go -- refusal -->
<!-- source: internal/component/sysctl/names.go -- goesBefore, refuseTwoNames -->
<!-- source: internal/component/sysctl/write.go -- put, clearedDevices -->
<!-- source: internal/component/sysctl/waiting.go -- startWaiting, allStarted, deviceCreated -->
<!-- source: internal/component/sysctl/operation.go -- decomposeSysctl -->
<!-- source: internal/component/sysctl/yang/ze-sysctl-conf.yang -- sysctl container -->

### Sysctl Profiles

Named profiles group co-dependent kernel tunables applied per interface unit.
Five built-in profiles cover common network operator use cases:

| Profile | Purpose | Keys set |
|---------|---------|----------|
| `dsr` | Direct Server Return ARP tuning | arp_announce=2, arp_ignore=1 |
| `router` | Enable IPv4/IPv6 forwarding | forwarding=1 (both) |
| `hardened` | Anti-spoofing | rp_filter=1, log_martians=1, arp_filter=1 |
| `multihomed` | Prevent ARP flux | arp_filter=1 |
| `proxy` | Proxy ARP | proxy_arp=1, arp_accept=1 |

Apply profiles to an interface unit:

```ze
interface {
    ethernet uplink {
        mac { match 00:00:5e:00:53:01; }
        unit default {
            sysctl-profile [ dsr hardened ]
        }
    }
}
```

Profiles emit as defaults: explicit `sysctl { setting ... }` config overrides them.
Multiple profiles per unit are composable; last wins on key overlap. A leaf of the unit wins over
its profiles: a unit with `ipv4 forwarding false` and the `router` profile does not forward IPv4.
Units with no `vlan-id` share one interface. When two of them set one value, the unit whose name
sorts last wins.

A commit that keeps a profile or a leaf leaves its value in the kernel. When you remove it, or the
unit, the kernel gets back the value from before Ze, unless something else in the config sets it.

User-defined profiles are declared in the `sysctl` config block:

```ze
sysctl {
    profile my-edge {
        setting net.ipv4.conf.<iface>.forwarding {
            value 1
        }
        setting net.ipv4.conf.<iface>.rp_filter {
            value 2
        }
    }
}
```

The `<iface>` placeholder is substituted with the actual interface name at apply time.
<!-- source: internal/core/sysctl/profiles.go -- ProfileDef, builtinProfiles, ResolveProfileSettings -->
<!-- source: internal/component/iface/config_sysctl.go -- applySysctlProfiles, applyDeviceSysctls, unitsByDevice -->
<!-- test: internal/component/iface/config_sysctl_apply_test.go -- TestCommitWithdrawsWhatTheConfigNoLongerNames -->

## Connection Tracking (Conntrack)

Declarative connection tracking management under `system { conntrack {} }`. Covers helper module loading, table sizing, protocol timeouts, and TCP behavior flags:

```ze
system {
    conntrack {
        module ftp
        module sip
        module tftp

        table-size 262144
        hash-size 65536
        expect-max 1024

        accounting
        timestamp
        log-invalid tcp

        timeout {
            generic 600
            tcp {
                established 432000
                close-wait 60
            }
            udp {
                timeout 30
                stream 120
            }
        }

        tcp {
            be-liberal false
            loose true
            max-retrans 3
        }
    }
}
```

**Helper modules:** Each `module` names a conntrack helper (an ALG) that Ze assigns to new connections. Valid modules: amanda, ftp, h323, irc, netbios-ns, pptp, sane, sip, snmp, tftp. `nfs` and `sqlnet` are not accepted: they need user-space helpers that no kernel module provides. The list is empty by default, so no helper runs unless you list it (RFC 4787 Section 7 REQ-10).

Since Linux 6.0 the kernel never assigns a helper on its own, so loading a module is not enough. Ze groups the listed helpers into shared nftables tables by address family. Each table holds one `ct helper` object per kernel helper and transport, and one rule per port that assigns it, in the `prerouting` and `output` hooks at priority -5 (before your own filter chains at priority 0). A helper the kernel registers for both IPv4 and IPv6 is assigned from the `inet` table `ze_conntrack_helpers`; one the kernel registers for IPv4 only is assigned from the `ip` table `ze_conntrack_helpers_ip`, so no IPv6 connection is ever given it. Removing a module removes its assignment on the next commit, and deleting the whole `system conntrack` block does the same.

The helper tables belong to the firewall's config transaction, with or without a `firewall {}` block. `ze config validate` and the commit refuse a helper the firewall backend cannot hold, a failed commit or a rollback puts the previous helpers back, and a clean daemon stop removes them unless `firewall { flush-on-shutdown false; }` is set. When the kernel refuses a helper, the commit error names the `modprobe` command that loads it and the `delete system conntrack module` command that stops assigning it.

The `lan-services` topology scenario proves the `ftp` helper through NAT: an active-mode FTP transfer from a LAN host through the masquerading CPE completes its data connection.
<!-- source: internal/le/interoplab/topology/check_lan.go -- checkActiveFTP -->

| Module | Kernel helper | Assigned on | Families |
|--------|---------------|-------------|----------|
| amanda | `amanda` | udp 10080 | IPv4, IPv6 |
| ftp | `ftp` | tcp 21 | IPv4, IPv6 |
| h323 | `RAS`, `Q.931` | udp 1719, tcp 1720 | IPv4, IPv6 |
| irc | `irc` | tcp 6667 | IPv4 |
| netbios-ns | `netbios-ns` | udp 137 | IPv4 |
| pptp | `pptp` | tcp 1723 | IPv4 |
| sane | `sane` | tcp 6566 | IPv4, IPv6 |
| sip | `sip` | udp and tcp 5060, 5061 | IPv4, IPv6 |
| snmp | `snmp` | udp 161 | IPv4 |
| tftp | `tftp` | udp 69 | IPv4, IPv6 |

Ze's own kernel builds in every helper above, with its NAT companion where the kernel has one (sane and netbios-ns have none). Built in and unassigned, a helper sees no connection. On a distribution kernel the helper's `nf_conntrack_<name>` module must be loaded. The VPP firewall backend has no conntrack helper and refuses any listed module at commit.

**Dual-setting prevention:** Sysctl keys managed by conntrack (e.g., `nf_conntrack_max`) are rejected if also set in `sysctl { setting { ... } }`. The error message names the friendly conntrack config option to use instead.

**Monitoring:** Use `show system conntrack` to view current entry count, configured max, loaded modules, the assigned helpers (kernel helper, protocol, ports and families of each), per-protocol timeouts, and TCP behavior flags.
<!-- source: internal/component/config/system/conntrack.go -- ConntrackConfig, sysctl key mapping -->
<!-- source: internal/component/config/system/conntrack_helpers.go -- conntrackHelpers -->
<!-- source: internal/component/firewall/conntrack_helpers.go -- ConntrackHelperTables, conntrackSectionModules, conntrackHelperApplyError, assignedConntrackHelpers -->
<!-- source: internal/component/firewall/engine.go -- parseConfigSections, parseAndVerifyFirewallSections, flushOnStop -->
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- conntrack container -->

## Flow Export

Export interface counters and per-flow records to external collectors over UDP
via sFlow v5, NetFlow v9 (RFC 3954), or IPFIX (RFC 7011). Configured under a
single `flow-export { }` section. The component loads only when this section is
present. See the [Flow Export guide](../flow-export/index.md) for the full reference.

```ze
flow-export {
    collector edge-sflow {
        address 192.0.2.10;
        port 6343;             # default 6343
        protocol sflow;        # sflow | netflow9 | ipfix
        polling-interval 20;   # counter polling seconds, default 20
        agent-address 198.51.100.1;
        source-address 198.51.100.1;  # required: bind UDP datagrams to this local IP, or auto
    }
    collector ipfix {
        address 192.0.2.21;
        port 4739;
        source-address auto;
        protocol ipfix;
        template-refresh 600;  # NetFlow v9 / IPFIX, default 600
        observation-domain 1;
    }
    sampling {
        interface uplink {
            rate 1024;         # 1-in-N packets
            trunc-size 128;    # header bytes, default 128
            group 1;           # psample group, default 1
        }
    }
    conntrack {
        enabled true;
        active-timeout 60;     # seconds between table dumps, default 60
    }
    enrichment {
        bgp true;              # attach BGP next-hop to flow records
    }
}
```

**Operational:** `show flow export [<collector>]` reports per-collector
datagrams-sent, bytes-sent, errors, sequence, and last-export-time. Prometheus
metrics use the `ze_flowexport_*` prefix.

**Note:** these protocols are unencrypted UDP. Run flow export over a dedicated
management VLAN. Per-flow records are IPv4-only; sampling requires Linux with
`CAP_NET_ADMIN` and the kernel `psample` module.
<!-- source: internal/plugins/flowexport/yang/ze-flowexport-conf.yang -- flow-export container -->
<!-- source: internal/plugins/flowexport/cmd_show.go -- ze-flowexport:show-flow-export RPC -->

## Traffic Usage

Account per-(port, protocol) and, optionally, per-IP byte totals on selected
interfaces using eBPF programs attached via TCX. Configured under a single
`traffic { usage { } }` section. The plugin loads only when this section is present
and is Linux only (no-op elsewhere). See the
[Traffic Usage guide](../traffic-usage/index.md) for the full reference.

```ze
traffic {
    usage {
        enabled true
        interfaces {             # Use the interface names configured in Ze.
            interface lan {
            }
            interface wan {
                track-ip false   # per-interface override of the global default
                max-entries 65536 # larger top-talker map for the WAN
            }
        }
        interval 1000            # map poll interval ms (global), default 1000, 100..3600000
        track-ip true            # global default, inherited per interface
        max-entries 10240        # global default per-map LRU capacity
    }
}
```

`stale-timeout` (default 300000 ms; 0 disables) removes metric series unseen for
that long, bounding `/metrics` cardinality. `track-ip`, `stale-timeout`, and
`max-entries` are global defaults; any interface may override them under its own
`interface { }` block, inheriting the global value when unset. See the
[Traffic Usage guide](../traffic-usage/index.md) for the full reference.

**Operational:** `show traffic usage [name <interface>]` reports per-interface
ingress/egress port totals (and per-IP totals when `track-ip` is on) plus map
fill levels. Prometheus metrics use the `ze_traffic_usage_*` prefix.

**Note:** accounting covers IPv4 and IPv6 and is monitoring only (never drops or modifies
traffic). TCX requires Linux >= 6.6 with `CAP_BPF` and `CAP_NET_ADMIN`; `show doctor` reports each configured interface the daemon could not attach
(`doctor-traffic-usage-attach-refused`, `doctor-traffic-usage-tcx-absent`).
<!-- source: internal/plugins/trafficusage/yang/ze-traffic-usage-conf.yang -- traffic-usage -->
<!-- source: internal/plugins/trafficusage/show.go -- ze-trafficusage:show-traffic-usage RPC -->

## Environment Block

Global settings outside BGP:

```ze
environment {
    daemon {
        load-kernel-modules true;  # load missing kernel modules on vendor kernels
    }
    hide-version true;     # keep X-Ze-Version off every HTTP response
    cli {
        format {
            default text;  # default output format: text, table, json, yaml, ndjson
        }
        transcript enabled;  # record session commands and output to local file
    }
    mtu {
        reference-address 198.51.100.1;  # the address show mtu measures beside the peers
    }
}
```

Log levels and destinations are under `system { log { ... } }`. See
[Logging](../logging/index.md).

The `daemon { load-kernel-modules }` leaf controls whether Ze runs `modprobe` at
startup on a standard distribution kernel to load missing kernel modules
declared by configured features. The default is `true`. On Ze's own `-ze` kernel
Ze builds networking features in and loads nothing regardless of this leaf. Set
it to `false` (or export `ze.daemon.load-kernel-modules=false`) on hosts that
manage kernel modules externally: Ze executes no `modprobe`, starts normally
when required modules are already loaded or built in, and refuses absent
non-degrading capabilities with the exact `sudo modprobe -- <module>` commands.
Ze reads the leaf at startup, so a new value applies at the next daemon start.
<!-- source: internal/component/hub/yang/ze-hub-conf.yang -- environment daemon load-kernel-modules -->
<!-- source: internal/component/config/apply_env.go -- EnvKeyLoadKernelModules, envPlumbingTable -->

The `hide-version` leaf keeps the `X-Ze-Version` response header off the web
interface and the looking glass together. The header names the release, the git
commit, the Go version and the OS, so it tells a client the exact build it
speaks to. The default is `false`: the banner stays until you hide it, and a
tool that reads it continues to operate. Ze reads the leaf at startup, so a new
value applies at the next daemon start. No other header changes, and Ze sends no
`Server` header at all.

The `cli { format { default } }` leaf controls the output format when no explicit
pipe operator is specified. The default is `text`. Override per-session with
`set cli format <value>` in operational mode; explicit pipe operators always win.

The `cli { transcript }` leaf enables transcript recording. When set to
`enabled`, sessions write all commands and their output to
`$XDG_DATA_HOME/ze/transcripts/` (defaults to `~/.local/share/ze/transcripts/`).
The process that draws the session writes the file: the daemon, for a session
opened with `ssh <router>` or `ze ssh`, so the file is on the
daemon host, one per session, named `transcript-<stamp>-<pid>-<n>.log`; the
client, for `ze cli -c <command>` and for a loose-file `ze config edit`, named
`transcript-<stamp>-<pid>.log`. Transcripts include a header with timestamp,
username, and remote host. A locally served `ze cli -c` command also records its
command with its pipe operators and the rendered answer, without loading SSH
credentials or contacting a daemon. Its transcript host is `local`.

An interactive `ze cli`, or a `ze config edit` of a stored configuration, is drawn
on your own machine and is not recorded yet. The commands it runs are still judged and
accounted on the router ([audit](../audit/index.md)). To keep a transcript, open the session
with `ssh <router>`.
<!-- source: internal/component/cli/client/main.go -- runBGP, openOneShotTranscript, emitLocalResult -->

A transcript write error does not fail the command. The default is
`disabled`.

A credential typed at the prompt is not written. The command line goes through
the same redaction the SSH command log uses, so a bcrypt-shaped token, the
value after a password-family keyword and the value after `content` (the
base64 bytes a daemon data command carries) are each replaced with
`<redacted>` before the line reaches the file. The answer needs no pass of its own: a
command that echoes a config value masks it where it is written.

The `mtu { reference-address }` leaf names the address `show mtu` measures
beside the IPsec peers. A reference outside the tunnels is what tells a clamped
access circuit from a clamped peer path. The value is one IPv4 or IPv6 address.
The leaf has no fixed default: when it is not set, the first `system {
name-server }` entry with a usable `source-address` is the reference, because the host must already reach it. When
neither is set, `show mtu` refuses to run and names both leaves; `show mtu host
<address>` measures one host and needs no reference. The environment variable
`ze.mtu.reference-address` overrides the leaf. The command is described in
`docs/architecture/diagnostics/path-mtu.md`.

<!-- source: internal/component/config/environment.go -- environment block parsing; internal/core/slogutil/slogutil.go -- log level config -->
<!-- source: internal/component/mtu/cmd/mtu.go -- referenceAddress, the reader of the reference-address leaf -->
<!-- source: internal/component/config/system/nameservers.go -- NameServers, the published system name-server list -->
<!-- source: internal/core/version/version.go -- HTTPHeaderHidden, the leaf both HTTP servers read -->
<!-- source: internal/component/command/pipe.go -- configuredDefault -->
<!-- source: internal/component/cli/transcript.go -- TranscriptWriter, OpenTranscriptFile -->

### Local certificate authority

Ze normally keeps its local CA in the daemon store. To choose an existing
pair or preserve the CA outside the store, set an absolute directory path.

```ze
pki {
    local-ca {
        type location;
        location "/etc/ze/local-ca";
    }
}
```

Use a directory with mode `0700`, owned by the daemon's startup account. Put the
certificate in `ca-cert.pem` and the matching ECDSA PKCS#8 private key in
`ca-key.pem`, with mode `0600` on both. A secure empty directory is eligible for
initial generation. If one file is missing, restore its matching half from a
verified backup before starting. Keep the surviving file.

`type blob` takes the same two PEM blocks in the `blob` leaf. Treat every copy
of this configuration as private because it carries the signing key, including
copies serialized with `$9$`.

Run `ze config validate <config-file>` and `ze doctor config <config-file>` on
the target as its startup user to check directory readiness. The checks do not
create files. `show doctor` on the running daemon reports the authority it
accepted at start. If a remote request names a different directory, host
readiness is unverified. To change the CA selection, start Ze explicitly with
the validated file and distribute the new public CA from `show pki local-ca pem`
to clients that trust this router.

<!-- source: internal/component/pki/local_ca_config.go -- ParseLocalCASource -->
<!-- source: internal/component/pki/local_ca_validation.go -- validateLocalCATarget -->
<!-- source: internal/component/pki/doctor.go -- checkCARoot -->
<!-- source: internal/component/pki/local_ca_observation.go -- checkRuntimeCARoot -->

### TLS Certificates From the PKI Store

Four TLS listeners can serve a certificate held in the `pki {}` store instead
of a self-signed one: the web/API HTTPS listener, the looking glass, and the
DoT/DoH listeners of the as112 and geodns services. Each has a `certificate`
leaf that names a `pki { certificate <name> }` entry. The web listener and the
looking glass have one leaf each, so each serves the certificate that matches
its own hostname.

```ze-guide-tls
pki {
    ca corp-ca {
        certificate "<PEM or base64-DER>";
    }
    certificate lan {
        certificate  "<PEM or base64-DER>";
        intermediate "<PEM or base64-DER>";
        private-key  "<PEM or base64-DER>";
    }
}

environment {
    web {
        enabled true;
        certificate lan;
    }
    looking-glass {
        enabled true;
        auth-mode open;
        certificate lan;
    }
}

service {
    as112 {
        enabled true;
        tls {
            enabled true;
            certificate lan;
        }
    }
}
```

The listener sends the leaf certificate and every intermediate the store entry
holds, so a client can build the chain to the trust anchor. A store entry with
no intermediate serves the leaf alone.

| Rule | Detail |
|------|--------|
| Default | No `certificate` leaf means ze generates and serves a self-signed certificate, which is the behavior of every release before this leaf existed. |
| Fail closed | A `certificate` that names no store entry, or names one with no `private-key`, stops the listener. ze never falls back to a self-signed certificate for a name the operator configured. Web: ze starts without the web server, reports it in the log and in `ze doctor` under `doctor-tls-reference` with the fix, and keeps its other services running. Looking glass: ze starts, each `server` entry that asks for TLS stays down and is reported, and the `tls false` entries serve. A reload naming a bad certificate is rejected, and the running listeners keep what they serve. A name that no `pki certificate` entry defines is refused earlier, when the configuration is validated. DoT/DoH: the secure listeners do not start, the error is logged, and cleartext DNS is unaffected. |
| Plain HTTP | Each looking-glass `server` entry chooses HTTPS or plain HTTP in its own `tls` leaf (default true), so one `auth-mode open` looking glass serves both at once. An entry with `tls false` presents no certificate. In `auth-mode secret` or `auth-mode user`, non-loopback entries require TLS (`tls false` and storeless HTTP fallback are refused off loopback; loopback plaintext remains allowed). When every entry says `tls false` the `certificate` leaf is inert: the daemon starts and reloads with the name unread, rather than failing over a name nothing serves. |
| Mutually exclusive | In a `tls {}` container, `certificate` and `cert-file`/`key-file` are two sources of the same material. Setting both is rejected at commit. |
| Name | 1 to 255 characters, `A-Z a-z 0-9 . _ -`. It is a store key, never a file path. |
| Rotation | Changing the referenced certificate's material and reloading rotates it live. The web listener and the looking glass serve the new chain from the next handshake without rebinding, so an open SSE stream and a viewer's open connection both survive. DoT/DoH rebind, because their listener signature folds in the certificate fingerprint. |
| One commit | A single commit can add a certificate AND reference it. The reload installs the store before any consumer applies its config. |
| Removal | Removing the web or looking-glass `certificate` leaf and reloading makes the listener serve its self-signed certificate from the next handshake, without rebinding, as a restart would. A looking glass running without the `database/` store has no self-signed certificate: an entry that left `tls` unset then serves plain HTTP from its next connection, with a warning, and an entry that says `tls true` refuses that reload. |
| Env override | `ze.web.certificate` and `ze.looking-glass.certificate` set their listener's certificate and take precedence over the config file. |
| Store | A named certificate comes from the `pki {}` container, so the looking glass serves one on a deployment that never ran `ze init`. The `database/` store holds the self-signed certificate only. The web server needs the store whatever it serves, because its credentials and config live there. |
| Pre-flight | `ze doctor` reports a reference that is missing, keyless, expired, whose intermediate does not reach a configured CA, or whose chain holds a CA certificate that may not issue it, as `doctor-tls-reference` or `doctor-tls-expired`. Run it before deploying. |

An external geodns plugin process cannot read the in-process store: a
`certificate` reference there fails loudly and the secure listeners stay down.

<!-- source: internal/component/pki/tls.go -- ServerTLSMaterial, CheckCertReference -->
<!-- source: cmd/ze/hub/service_tls.go -- listenerTLSMaterial (fail-closed selection, both listeners) -->
<!-- source: internal/component/lg/yang/ze-lg-conf.yang -- leaf certificate -->
<!-- source: cmd/ze/hub/listener_migrate.go -- updateWebCertificate, updateLGCertificate (one rotation seam per listener) -->
<!-- source: internal/core/dnsserver/secure.go -- SecureConfig.Certificate, buildSecureTLS resolver branch -->

### Named next-hop ranges of the looking glass

`environment looking-glass next-hop-range <prefix> { name <name> }` gives a
name to one range of next-hop addresses. The looking glass shows the name
beside a next hop inside the range, in its route tables and in its next-hop
graph.

```ze
environment {
    looking-glass {
        enabled true;
        auth-mode open;
        next-hop-range 198.51.100.0/24 {
            name ams-ix-lan
        }
    }
}
```

| Rule | Behavior |
|------|----------|
| Key | A canonical IPv4 or IPv6 prefix, bare host address (normalized to `/32` or `/128`), or `@<address-group>` reference. Literal keys with host bits set (such as `198.51.100.1/24`) are refused with a `rename` repair command that keeps `name`. Literal `none` is refused as a key. Two distinct entries whose literal or expanded ranges share one canonical prefix are refused at commit, naming both entries and ending with the line that removes the second |
| Name | Mandatory, 1 to 64 characters from `A-Z a-z 0-9 . _ -`, starting with a letter or a digit |
| Count | At most 256 written entries and at most 256 expanded ranges, enforced independently |
| Lookup | The longest prefix that holds a next hop names it. A next hop in no range has no name |
| Reload | The list is replaced whole on the running looking glass, including on policy-only reloads, with no rebind |
| `enabled` | Read whether or not the block says `enabled true`. No environment variable |

The guide to the pages is [Looking Glass](../looking-glass/index.md), "Names for next
hops and peers".

<!-- source: internal/component/lg/yang/ze-lg-conf.yang -- list next-hop-range -->
<!-- source: internal/component/config/lg_next_hop_ranges.go -- ExtractLGNextHopRanges, ValidateLGNextHopRanges, LGNextHopRangesMax -->
<!-- source: cmd/ze/hub/listener_migrate.go -- updateLGNextHopRanges (the reload seam) -->

### Management Service Authentication Modes (`gnmi`, `looking-glass`, `mcp`)

gNMI, the looking glass, and MCP each declare an explicit `auth-mode` enumeration leaf and a `secret` leaf (marked `ze:sensitive`) under `environment`:

| Surface | Path | `auth-mode` values | Default | Shared secret leaf |
|---------|------|--------------------|---------|--------------------|
| gNMI | `environment gnmi` | `user`, `secret` | `user` | `environment gnmi secret` (`ze.gnmi.secret`); required in `secret`, forbidden in `user` |
| Looking glass | `environment looking-glass` | `open`, `secret`, `user` | *(required when enabled)* | `environment looking-glass secret` (`ze.looking-glass.secret`); required in `secret`, forbidden in `open`/`user` |
| MCP | `environment mcp` | `secret`, `secret-list`, `oauth` | `secret` if a secret is set, else none: MCP does not start | `environment mcp secret` (`ze.mcp.secret`) for `secret`, or `identity <name> secret` for `secret-list` |

- **gNMI (`environment gnmi`)**: `auth-mode user` (default) authenticates `username`/`password` gRPC metadata via the live AAA chain (`Service: "gnmi"`). `auth-mode secret` verifies `authorization: Bearer <secret>` in constant time. Both apply on loopback too. Non-loopback listeners also require TLS (`environment gnmi tls cert` and `key`).
- **Looking glass (`environment looking-glass`)**: `auth-mode` has no default when enabled; omitting it fails validation (`config-lg-invalid`) and leaves the looking glass unstarted at `ze start`. `open` serves public read-only pages and APIs; `secret` requires `Authorization: Bearer <secret>`; `user` authenticates AAA users via browser login form (`ze-lg-session` cookie) or HTTP Basic Auth and enforces per-command RBAC. Non-loopback endpoints in `secret` or `user` mode require TLS.
- **MCP (`environment mcp`)**: uses `secret` (one shared secret in `environment mcp secret`) or `secret-list` (per-identity `identity <name> secret` entries) alongside `oauth`. Every listener needs one of these modes, on loopback too. Non-loopback binds (`bind-remote true`) also require TLS (`environment mcp tls cert` and `key`).

The example uses PEM files on disk for gNMI. For the looking glass, configure
`pki certificate lan` with its private key before referring to it here.

```ze-guide-lan
environment {
    gnmi {
        enabled true;
        auth-mode user;
        tls {
            cert /etc/ze/gnmi.pem;
            key /etc/ze/gnmi.key;
        }
        server main {
            ip 0.0.0.0;
            port 9339;
        }
    }
    looking-glass {
        enabled true;
        auth-mode user;
        certificate lan;
        server main {
            ip 0.0.0.0;
            port 8443;
        }
    }
}
```
<!-- source: internal/component/gnmi/yang/ze-gnmi-conf.yang -- leaf auth-mode, leaf secret -->
<!-- source: internal/component/lg/yang/ze-lg-conf.yang -- leaf auth-mode, leaf secret -->
<!-- source: internal/component/mcp/yang/ze-mcp-conf.yang -- leaf auth-mode, leaf secret, list identity -->

### Named Listeners

Every service that accepts inbound connections models its listen endpoints
as a named YANG list:

```ze
environment {
    web {
        enabled true;
        server primary {
            ip 0.0.0.0;
            port 3443;
        }
        server admin {
            ip 127.0.0.1;
            port 13443;
        }
    }
}
```

Each `server <name> { ... }` block becomes a bound TCP listener on the same
service. The same pattern applies to `environment.ssh`, `environment.mcp`,
`environment.looking-glass`, `telemetry.prometheus`, `environment.api-server.rest`,
`environment.api-server.grpc`, and `plugin.hub`.

<!-- source: internal/component/config/yang/coreyang/ze-types.yang — grouping listener -->
<!-- source: internal/component/config/yang/coreyang/ze-extensions.yang — extension listener -->
<!-- source: internal/component/config/loader_extract.go — ExtractWebConfig, ExtractLGConfig, ExtractMCPConfig, ExtractAPIConfig -->

Binder lifetime rules are uniform across every service:

| Rule | Detail |
|------|--------|
| Minimum | At least one entry is required when a service is enabled. An enabled block with no `server {}` uses the YANG `refine` default (e.g. `0.0.0.0:3443` for web). |
| Bind order | Entries are bound in config declaration order for live trees; in `map[string]any` roundtrips (after `ToMap()`) the ordering falls back to alphabetical key order. |
| Failure mode | Bind is all-or-nothing: if any listener fails to bind, the already-bound listeners are closed and the service fails to start. Partial binding is never accepted. An SSH listener in a named network instance whose device does not exist is no failure: it [waits](#network-instance-of-a-listener). |
| Shutdown | Every listener closes when the service is stopped; there is no "primary plus extras" asymmetry. |
| Insecure web | `insecure true` forces every entry's ip to `127.0.0.1` with a warning logged per rewrite. |
| MCP | Without `bind-remote true`, Ze rewrites every entry's ip to `127.0.0.1` and logs an error per rewrite. With it, Ze binds the configured address, and a non-loopback one requires TLS. Every entry requires authentication. <!-- source: internal/component/config/loader_extract.go -- extractMCPBlock, MCPExposure --> |
| Prometheus | The implicit telemetry listener defaults to `127.0.0.1:9273`. Configure `server <name> { ip 0.0.0.0; ... }` explicitly when a remote scraper must connect. |

<!-- source: internal/component/web/server.go — WebServer.ListenAndServe multi-listener bind-and-rollback -->
<!-- source: internal/component/lg/server.go — LGServer.ListenAndServe multi-listener bind-and-rollback -->
<!-- source: internal/component/telemetry/exporter/server.go — exporter.Server.Start multi-listener bind-and-rollback (ze_telemetry) -->
<!-- source: internal/component/api/rest/server.go — RESTServer.ListenAndServe multi-listener bind-and-rollback -->
<!-- source: internal/component/api/grpc/server.go — GRPCServer.Serve multi-listener bind-and-rollback -->
<!-- source: cmd/ze/hub/service_mcp.go — startMCPServer multi-listener bind-and-rollback (ze_mcp) -->

#### Network Instance of a Listener

Each listener entry has the setting `network-instance`. It names the
[network instance](../network-instances/index.md) in which the listener accepts connections. The
default value is `default`, the main router.

SSH can listen in a named instance. This example has one listener in the main router and one
in the instance `mgmt`, on the same port:

```ze
interface {
    backend kernel
    ethernet management {
        mac { match 00:00:5e:00:53:01; }
        unit 0 {
            ipv4 {
                address [ 192.0.2.1/24 ]
            }
        }
    }
}
network {
    instance mgmt {
        table 1000
        interface [ management ]
    }
}
environment {
    ssh {
        enabled true;
        server main {
            ip 0.0.0.0;
            port 22;
        }
        server oob {
            ip 0.0.0.0;
            port 22;
            network-instance mgmt;
        }
    }
}
```

The listener `oob` accepts connections through the interfaces of `mgmt` only, and never moves
to another instance. It needs the Linux VRF device of `mgmt`:

| When the device does not exist | What Ze does |
|--------------------------------|--------------|
| At a start, or when Ze returns to the earlier configuration | The listener waits, and the other listeners serve. It opens when the device is there |
| At a commit that adds the listener or moves it into the instance | Ze refuses the commit and keeps the listeners it had. The refusal names the entry, the address, the instance and the device |
| While Ze runs, because somebody deleted the device | The listener waits, and opens again when the device is back |

A listener that waits gives a warning in the log.
<!-- source: internal/component/ssh/listener_open.go -- openListener, refuseAbsentDevice, noteWaiting -->
<!-- source: internal/core/vrffollow/listener.go -- Listen, WithWait -->

The web interface, the looking glass, gRPC, gNMI, MCP and Prometheus can listen in a named
instance too, with the same setting. REST and the other services cannot yet. Ze refuses each
of their entries that names an instance, also when the service is disabled. The refusal names
the entry and says why the service cannot listen there. To correct the entry, delete the setting:

```
delete environment rest server oob network-instance
```

If no instance has the name that you wrote, the refusal lists the instances of the
configuration. Correct the name, or add the instance.

If the configuration has a named instance, Ze also checks the `ip` of each entry against the
addresses of the interfaces in the instance of that entry:

| Address of the entry | What Ze does |
|----------------------|--------------|
| `0.0.0.0` or `::` | Ze accepts it. The listener answers in its own instance only |
| An interface of the same instance has the address | Ze accepts it |
| Only an interface of another instance has the address | Ze refuses the entry. The refusal names the interface and its instance. For a service that can listen there, the fix is the `network-instance` that has the address. For a service that listens in the main router only, the fix takes the interface out of the named instance |
| No interface in the configuration has the address | Ze accepts it, because the address can come from DHCP |

For example, `management` belongs to the instance `mgmt` and has `192.0.2.1`. The SSH entry `oob` is
in the main router and listens on `192.0.2.1`. Ze refuses it:

```
environment ssh server oob ip: address 192.0.2.1 is only on interface "management", which belongs to network instance mgmt
```

To correct it, enter `set environment ssh server oob network-instance mgmt`.

Two more rules apply to an entry in a named instance. It cannot listen on a loopback address,
because a named instance has none. On `interface backend vpp`, a named-instance listener is
accepted only when `vpp lcp enabled` is `true`, `vpp lcp netns` is empty (host namespace),
`fib kernel` is configured, and the named instance owns at least one enabled LCP-shadowed
interface (`ethernet`, `dummy`, `tunnel`, `wireguard`, `bond`, or unbridged `cross-connect`
port/VLAN unit); otherwise Ze refuses the listener with the exact `set` or `delete` fix.
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- grouping listener, leaf network-instance -->
<!-- source: internal/component/config/listener_instance_refusal.go -- refuseListenerInstances, ListenerEntries -->
<!-- source: internal/plugins/networkinstance/validate.go -- refuseUnknownListenerInstance -->
<!-- source: internal/plugins/networkinstance/listener_address.go -- refuseListenerAddresses, listenerJudge.refuse, refuseVPPListener, refuseNonLCPAddressListener -->

#### A Listener Entry That Ze Refuses

A commit, a reload and `ze config validate` refuse a configuration with a bad listener entry.
`ze start` reads the same configuration and does this:

| Problem | What `ze start` does |
|---------|----------------------|
| One entry has a bad value, for example a bad address, an address of another network instance, or an instance in which the service cannot listen | Ze does not start this listener. The service listens on its other entries |
| Every entry of the service has a bad value | Ze does not start the service. It does not use the default address |
| An entry names an instance that the configuration does not have | Ze refuses the whole configuration, and runs the last configuration that ran on this router. If there is none, Ze does not start |

For a listener or a service that did not start, `ze show doctor` reports
`doctor-service-not-started` with the reason and the fix. Correct the entry and commit. The
listener then starts for SSH, the web interface, the looking glass, MCP, REST, gRPC, gNMI and
the Prometheus exporter, if the service runs with its other entries. The report of any other listener, and of a whole
service that did not start, stays until you restart Ze.
<!-- source: internal/component/config/listener_start_exclusion.go -- settleListenerEntries -->
<!-- source: cmd/ze/hub/listener_not_started.go -- listenerFollowsReload -->
<!-- source: cmd/ze/hub/listener_migrate.go -- migratedServices -->

#### Port Conflict Detection

`ze config validate`, commit, and reload run `CollectListenersWithDefaults` over
every enabled service — including the default endpoint of every service that
listens with an empty `server` list (`ssh`, `web`, `looking-glass`, `gnmi`,
`mcp`, `api-server.rest`, `api-server.grpc`, `prometheus`, `as112`, and
`geodns`) — and reject the config with `config-listener-conflict` if two
listeners would bind overlapping `ip:port` pairs in the same network instance.
When an address comes from an empty `server` list, the error states that fact
explicitly. Wildcard addresses (`0.0.0.0`, `::`) conflict with any address in
the same family, and `::` also conflicts with any IPv4 address unless the service
binds it for IPv6 alone; other cross-family entries (`0.0.0.0` vs `::1`) never conflict.

At daemon start, Ze does not refuse to start on an empty-list default conflict:
the service that binds second stays down and reports the collision under
`doctor-service-not-started` naming both listeners, noting which address came
from an empty server list, and giving the fix, while the other service keeps
serving. Subsequent commits and reloads are refused until the conflict is
resolved.

When a listen environment variable (`ze.web.listen`, `ze.looking-glass.listen`,
`ze.mcp.listen`, `ze.api-server.rest.listen`, `ze.api-server.grpc.listen`,
`ze.gnmi.listen`) or `ze.mcp.enabled` is set alongside configured `server`
entries:

- If all configured entries belong to one `network-instance`, the variable
  replaces only the address/port and keeps that `network-instance` (logging an
  `INFO` line). If that produces a loopback address in a named instance, Ze
  refuses the commit/reload (and keeps the listener down at start) naming the
  variable and the fix.
- If configured entries span two or more network instances, Ze ignores the
  variable, keeps the configured entries, and logs a warning under
  `doctor-listen-variable-ignored` (also surfaced in `ze show doctor`).
<!-- source: internal/component/config/listener.go -- CollectListenersWithDefaults, FindListenerConflict, CodeConfigListenerConflict -->
<!-- source: internal/component/config/listener_defaults.go -- RegisterBuiltinListenerDefaults -->
<!-- source: cmd/ze/hub/listener_resolve.go -- resolveServiceListeners, syncIgnoredListenVariable, reportStartBindFailure -->
<!-- source: internal/component/config/mgmt_listener_resolve.go -- ResolveManagementServiceListeners -->

Listeners in two different network instances never conflict.

An entry that omits `ip` or `port` is checked with the default the service
binds. Two entries of one service that both omit `ip` and `port` therefore name
one endpoint and are refused: give one of them its own address or port.

<!-- source: internal/component/config/listener.go — DiscoverListenerServices, CollectListeners, parseListenerEntry, ValidateListenerConflicts -->

#### Environment Variable Override

Web, looking glass and MCP accept a comma-separated address list in their
listen variables. REST and gRPC each accept one address. Use brackets around
an IPv6 address.

| Variable | Example | Effect |
|----------|---------|--------|
| `ze.web.listen` | `0.0.0.0:3443,[::1]:3443` | Replaces the web server list unless the command line specifies the address |
| `ze.looking-glass.listen` | `0.0.0.0:8443` | Replaces the looking-glass server list |
| `ze.mcp.listen` | `127.0.0.1:8080,127.0.0.1:18080` | Replaces the MCP server list unless the command line specifies the address. Every listener requires authentication, and a non-loopback one also requires TLS |
| `ze.api-server.rest.listen` | `127.0.0.1:8081` | Replaces the enabled REST transport’s server list with one loopback endpoint. It requires authentication |
| `ze.api-server.grpc.listen` | `127.0.0.1:50051` | Replaces the enabled gRPC transport’s server list with one endpoint. It requires authentication, and off loopback also TLS |

<!-- source: internal/component/config/environment.go — ParseCompoundListen -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/lg_transport.go -- resolveLGListeners -->
<!-- source: cmd/ze/hub/api_infra.go -- planAPIListeners -->
<!-- source: internal/component/config/loader_extract.go -- MCPExposure -->

#### `::` beside an IPv4 address

On most services `::` is dual-stack: one socket accepts IPv6 clients and IPv4
clients, so `::` alone serves both families. Because that socket also holds the
IPv4 port, `0.0.0.0` (or any IPv4 address) on the same protocol and port can
never bind beside it. `ze config validate` and a commit refuse the pair, naming
both entries and the fix:

```
listener conflict: ssh v6 (tcp [::]:22) and ssh v4 (tcp 0.0.0.0:22) cannot both bind: `::` on ssh v6 is dual-stack and already accepts IPv4 on port 22, ...; remove `0.0.0.0` from ssh v4, or replace `::` with the IPv6 addresses to serve
```

List `::` alone to serve both families, or list specific addresses of each
family (`192.0.2.1` and `2001:db8::1` on one port both bind). L2TP and the web
server bind IPv6 sockets IPv6-only, so for them `0.0.0.0` and `::` on one port
are accepted and both bind.
<!-- source: internal/component/config/listener.go -- dualStackPair, isDualStackWildcard, conflictError, RegisterListenerV6Only -->

#### SSH listeners: all or none, and on reload

SSH binds every `server` entry or none. When one address cannot bind (it is not
on the host, or another process holds the port), SSH does not start, every
address it had bound is released, and one warn line names the address and the
bind error; `ze doctor`'s listener check reports the address. The daemon runs
on without SSH, as it does when the first entry fails.

A commit that changes the SSH `server` list moves the running SSH server
without a restart. Every new address binds before any removed one closes; if
one cannot bind, the reload is refused naming it, SSH keeps serving its
previous addresses, and any other listener the same reload already moved goes
back. Moving one port between families (`127.0.0.1:22` to `0.0.0.0:22`) cannot
bind while the old listener holds the port, so make that change in two commits:
add the new address on another port first, or remove the old one first.
<!-- source: internal/component/ssh/ssh.go -- Server.Start, Server.Reconfigure -->
<!-- source: cmd/ze/hub/listener_migrate.go -- listenerMigrator.setSSH, attachSSH -->

### System Host Name

`system host` names the router. Ze uses it as its own identity everywhere (the
prompt, BMP `sysName`, archives), and it supports `$ENV_VAR` expansion:

```ze
system {
    host cpe-lab;
}
```

The value, after expansion, must be a valid host name (RFC 1123 Section 2.1,
RFC 952): letters, digits and hyphens in dot-separated labels, no label starting
or ending with a hyphen, at most 63 bytes per label and 64 in all (the kernel's
limit). `ze config validate` and a commit refuse anything else, naming the value
and the rule. A `$ENV_VAR` that is not set when the config is validated is left
for the daemon, which keeps the literal value as Ze's identity.
<!-- source: internal/component/config/system/hostname.go -- ValidateHostName, validateSystemHostTree -->

On the appliance build, Ze also sets the kernel host name (what `uname -n`,
syslog and the shell prompt show) from `system host` at start and on every
reload that changes it. If you remove `system host`, Ze leaves the current
kernel name in place. If setting it fails (ze lacks `CAP_SYS_ADMIN`), the kernel keeps its name,
one warn line names the value, the error and the fix, and `ze doctor` reports
`doctor-system-host-not-applied`; the commit is not refused.
<!-- source: cmd/ze/hub/main_system_hostname.go -- reconcileKernelHostname -->
<!-- source: internal/component/config/system/doctor_hostname.go -- checkKernelHostname -->

On a distro install (any build without the appliance tag), the operating system
owns the host name: Ze never calls `sethostname`, and `system host` changes
only Ze's own identity.
<!-- source: cmd/ze/hub/main_system_nonappliance.go -- kernelHostnameOwned -->

### DNS Name Servers

Configure static DNS name servers and resolver tuning under `system {}`. No DNS
server is built in as a default; tab completion on `system name-server`,
`service dns-resolver forward server`, and `container instance name-server`
offers 40 known public DNS servers (Google, Cloudflare, Quad9, Cisco OpenDNS,
AdGuard, and DNS4EU) with comments describing who runs each and whether it
filters:

```ze
system {
    name-server 8.8.8.8 { source-address auto; }
    name-server 1.1.1.1 { source-address auto; }
    dns {
        resolv-conf-path /etc/resolv.conf
        timeout 5
        cache-size 10000
        cache-ttl 86400
    }
}
```

| Setting | Type | Default | Description |
|---------|------|---------|-------------|
| `name-server <address>` | ordered list (`source-address` required) | (none) | Static DNS servers, in the order written. Each entry requires `source-address` (an IP address of the server's family, or `auto`; `0.0.0.0` and `::` are refused). Off the appliance all addresses are written to `resolv-conf-path` when configured. The first entry with a usable `source-address` is measured by `show mtu` as its reference address when `environment { mtu { reference-address } }` is not set. |
| `dns-source { source [...] mode ... received-interface [...] }` | container | `source [ configured received ]`, `mode first-usable` | Where the router's servers come from, in order: `configured` is `name-server`, `received` is every resolver learned by DHCPv4, DHCPv6, IPCP or router advertisement RDNSS. `mode first-usable` takes the first source that holds a server, `mode merge` takes them all in order. Two sources with no `mode`, `received-interface` without `received`, and `self` or `radius` are refused at validate, commit, boot and reload. See [the DNS resolver page](../../features/dns-resolver/index.md#where-the-routers-servers-come-from). |
| `resolv-conf-path` | string | `""` (disabled) | Path for `resolv.conf` output written for other programs on non-appliance Linux hosts. Empty disables writing (the default). Set `/etc/resolv.conf` on standard Linux when Ze should manage it for other programs. Ze itself never reads or uses `resolv.conf`, and writing is compiled out on the appliance. Any non-empty value must be an absolute path in clean form (no `..` or repeated `/`); validation and commit refuse it otherwise. |
| `timeout` | uint16 | `5` | Query timeout in seconds, for each server asked. Range: 1-60. |
| `cache-size` | uint32 | `10000` | Maximum cached entries. 0 disables caching entirely. |
| `cache-ttl` | uint32 | `86400` | Maximum cache entry TTL in seconds. 0 means use only the response TTL. |

The cache respects DNS response TTLs: entries expire at `min(response TTL, cache-ttl)`.
Records with TTL=0 from the server are not cached (per RFC 1035).

The router's servers come from one selection, which both the internal
resolver and `resolv-conf-path` (when configured for other programs off the
appliance) follow. When static name servers are configured, they are the
router's servers, and a learned server never overrides them. When none are
configured, the router's servers are those of every DHCP lease, every PPPoE
client session, and every RA RDNSS option, DHCPv4 first, then DHCPv6, then the
servers a PPPoE client learned from IPCP (RFC 1877, primary first), then RA
RDNSS. Ze itself never reads or uses `/etc/resolv.conf` on any platform, and
writing `resolv.conf` is compiled out on the appliance build. A lease whose
renewal omits DNS, a PPPoE renegotiation whose access concentrator offers none,
or a lease or session that ends takes only its own servers out
(`docs/features/dns-resolver.md`, "Where the router's servers come from").

The internal resolver asks the servers in order, and passes a query to the
next server when one gives no answer. Every Ze name lookup routes through this
client (never `/etc/resolv.conf` at runtime), after answering IP literals,
`localhost`, and `/etc/hosts` directly. It never falls back to a public
recursive resolver: when no source supplies a usable server, DNS queries fail
closed (and the daemon raises `doctor-dns-no-server`) until a lease or the
config provides one. Offline CLI commands read `system name-server` from
standard local `ze.conf` under `--system-name-server` > `ze.system.name-server`
/ `ZE_SYSTEM_NAME_SERVER` > `ze.conf`; run `ze config import-host-dns [--dry-run]`
when you want to import host `/etc/resolv.conf` servers into local `ze.conf`
once on demand.

<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system DNS config -->
<!-- source: internal/component/resolve/dns/resolver.go -- NewResolver, Resolver.query -->
<!-- source: internal/component/config/system/resolv.go -- routerDefault, Resolvers.refresh -->
<!-- source: internal/core/network/source/lookup.go -- LookupHost, RegisterDNSClient -->
<!-- source: internal/component/config/cli/import_host_dns.go -- cmdImportHostDNS -->
<!-- source: cmd/ze/hub/main_system.go -- newResolvers -->

### Firmware Update Check and Self-Update

Configure periodic version checks and optional automated self-update under `system { update-check {} }`:

**Check-only (default, existing behavior):**

```ze
system {
    update-check {
        url https://update.example.com/version.json
        source-address auto
    }
}
```

Daily check, report only. No download, no staging, no restart.

**Fully automated (fleet):**

```ze
system {
    update-check {
        url https://update.example.com/version.json
        source-address auto
        interval 3600
        auto-apply true
        spread 1800
        maintenance-window {
            start 02:00
            end 06:00
        }
        restart {
            time 03:00
        }
    }
}
```

Check every hour, auto-download with up to 30 minutes random spread,
replace binary only between 2 AM and 6 AM, restart at 3 AM.

**Immediate restart (lab/single device):**

```ze
system {
    update-check {
        url https://update.example.com/version.json
        source-address auto
        interval 300
        auto-apply true
        spread 0
        restart {
            immediate
        }
    }
}
```

Check every 5 minutes, no spread, no maintenance window, restart as soon as staged.

| Setting | Type | Default | Description |
|---------|------|---------|-------------|
| `url` | string | (none) | HTTPS URL serving a signed binary update manifest JSON envelope. HTTP allowed only for localhost. |
| `source-address` | `auto` or IP address | (required when `url` is set) | Outbound source address for manifest and binary requests. |
| `trusted-key` | leaf-list string | (none) | Up to 16 plain OpenSSH `ecdsa-sha2-nistp384` or `ssh-mldsa-87` public key lines used to verify update statements. Configure at least one: current builds contain no Ze release key, so Ze refuses every update without it. When configured, replaces compiled-in Ze release keys. |
| `interval` | uint32 | `86400` | Check interval in seconds. Range: 60-604800. |
| `auto-apply` | boolean | `false` | When true, automatically download, verify, and stage updates. When false, only check and report. |
| `spread` | uint32 | `3600` | Maximum random delay in seconds before downloading after a new version is detected. Prevents thundering herd. 0 disables. Range: 0-86400. |
| `maintenance-window start` | string | (none) | Start time HH:MM in local time. Binary replacement only occurs during the window. Download and verification proceed at any time. |
| `maintenance-window end` | string | (none) | End time HH:MM in local time. Windows crossing midnight are valid (e.g., 22:00-06:00). |
| `restart immediate` | empty | (none) | Restart automatically after staging (5s drain delay). Mutually exclusive with `restart time`. |
| `restart time` | string | (none) | Daily restart time HH:MM in local time. Mutually exclusive with `restart immediate`. |

When `auto-apply` is false (default), ze only verifies signed manifests for new versions and reports via `show system update` (including `signing-key-fingerprint`) and `show warnings`. No binary is downloaded.

Every update path — passive checks, `auto-apply`, and manual `update system firmware download` / `apply` — verifies an OpenSSH SSHSIG signature (`ecdsa-sha2-nistp384` or `ssh-mldsa-87`) over the signed statement before accepting or downloading a binary. Unsigned or untrusted manifests are refused and reported under `doctor-update-signature-invalid`.

See the [Self-Update Guide](../self-update/index.md) for server setup and fleet deployment details.

<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- update-check config -->
<!-- source: internal/component/config/system/selfupdate.go -- selfUpdater -->
<!-- source: cmd/ze/hub/main_system.go -- startUpdateChecker lifecycle -->

### LAN DNS Resolver

`service { dns-resolver { } }` runs a caching DNS resolver for the hosts behind
Ze. It is separate from `system { name-server }` above, which only Ze's own
lookups use. It answers recursive queries on the `listener` addresses, from
clients the [source access lists](../source-access-lists/index.md) admit. It forwards
queries to the upstream servers that `forward dns-source` selects. It does not recurse from the root and does not validate
DNSSEC.

```ze
service {
	dns-resolver {
		enabled true
		listener lan {
			ip 192.168.1.1
		}
		allow-from [ 192.168.1.0/24 ]
		forward {
			server 192.0.2.53 { source-address auto; }
			server 198.51.100.53 { source-address auto; }
		}
	}
}
```

| Leaf | Default | Description |
|------|---------|-------------|
| `enabled` | `false` | true needs a listener, at least one allowed address and configured or learned upstreams |
| `listener <name> ip`, `port` | port `53` | UDP and TCP endpoint; a wildcard address is refused |
| `allow-from` | (none) | client hosts, prefixes and `@group` references |
| `deny-from` | (none) | refused sources. The longest match wins and a tie denies access |
| `mode` | `forward` | the only mode |
| `forward server <ip>`, `port`, `network-instance`, `source-address`, `source-listener` | port `53`, `network-instance default` | upstream resolvers, at most 8, tried in order; each binds via `network-instance` and requires `source-address` (`<ip>`, `auto`, or `listener`) or mutually exclusive `source-listener <name>` scoped to that same `network-instance` |
| `cache size`, `max-ttl`, `max-negative-ttl` | `100000`, `86400`, `3600` | entries per cache, and TTL caps in seconds |
| `timeout` | `10` | seconds for one whole resolution, 1-60 |
| `limit outstanding`, `per-client-rate` | `2048`, `0` | resolutions in flight, and queries per second per source (0 for none) |

Every leaf, refusal and command is in the [LAN DNS Resolver guide](../dns-resolver/index.md).

<!-- source: internal/plugins/dnsresolver/yang/ze-dns-resolver-conf.yang -- service dns-resolver -->
<!-- source: internal/plugins/dnsresolver/config.go -- parseConfig, checkEnabled -->

### NTP Client

Configure NTP under `environment { ntp { } }`:

```ze
environment {
    ntp {
        enabled true
        interval 300
        max-step 3600
        server pool0 {
            address 0.pool.ntp.org
            source-address auto
        }
    }
}
```

| Setting | Type | Default | Description |
|---------|------|---------|-------------|
| `enabled` | boolean | `false` | Enable NTP time synchronization. |
| `interval` | uint32 | `3600` | Sync interval in seconds. Range: 60-86400. |
| `max-step` | uint32 | `3600` | Maximum accepted NTP clock step in seconds. `0` explicitly allows unlimited steps. |
| `slew-threshold` | uint32 | `128` | Largest offset, in milliseconds, that Ze corrects gradually. Ze steps the clock for a larger one. Range: 0-1000. `0` always steps. |
| `server <name>.address` | string | (none) | NTP server hostname or IP address. No built-in NTP server is contacted by default; tab completion offers `pool.ntp.org` with a comment. Configured servers take priority over DHCP option 42 servers, and `ze doctor`'s `doctor-clock-skew` check queries only configured `environment ntp server` entries (even when `enabled false`), contacting nobody when none is configured. |
| `server <name>.source-address` | `auto` or IP address | (required) | Outbound source address for NTP queries to this server. |
| `server <name>.network-instance` | string | `default` | Network instance whose VRF device sends NTP queries to this server (`SO_BINDTODEVICE` without falling back to `default`). Determines which instance owns `source-address` and any link-local `%<iface>` zone in `address`. |

NTP responses are validated and timestamps outside years 2020-2100 are
rejected. `max-step` is checked before `settimeofday`; responses whose clock
offset exceeds the cap are rejected and logged.

Each round uses only the servers that answered in that round, and prefers the
lowest stratum, then the smallest offset. After a round that corrected the
clock, Ze waits `interval`. When no server replies, at startup or later, Ze asks
again sooner:

1. A burst: eight queries to each silent server, 2 seconds apart plus the time
   the queries take.
2. Then 24 rounds, one every 16 seconds, the shortest poll interval RFC 5905
   allows.
3. Then each wait is twice the one before, up to `interval`. Until the first
   synchronization the longest wait is 256 seconds, or `interval` when that is
   shorter, so a router that starts before its uplink does not keep a wrong
   clock for long.

A server that replies with something Ze cannot use, such as a server with no
time of its own, gets no burst. When every server does so, each wait is twice
the one before, at least 16 seconds and at most the longest wait above. After a
synchronization, that wait is `interval`.

A server can ask for fewer queries with the kiss code RATE. Each RATE makes Ze
wait twice as long before it asks that server again, at least 16 seconds and at
most about 36 hours. It doubles the interval of that server, or the last wait
between two rounds when that was longer. The interval of a server that has given a
usable time is `interval`. The other servers keep their waits. A usable reply sets
the wait back to `interval`. Neither a silent server, a new lease nor a
configuration reload shortens this wait, and `show system ntp peers` keeps the
refusal as the last error of the server.

The wait also lasts when a commit removes the `ntp` block and a later one adds it
again. A restart of Ze ends it. When NTP runs as a separate process, so does the
removal of the block.

A server given by name is looked up before each query, through the DNS servers of
`system name-server` or those the router learned, in the order `dns-source` sets.
Ze never reads `/etc/resolv.conf`. It uses the first IPv4 address, or the first
IPv6 address when the name has no IPv4 one or the router has no route to it.
`localhost` is this machine. While the name does not resolve, Ze sends the
server nothing, keeps the lookup error as the last error of the server, and tries
again as it does for a server that does not reply.
<!-- source: internal/plugins/ntp/lookup.go -- addressOf, firstAddress -->

Ze waits at most 4 seconds for the name of a server to resolve, and then at most
4 seconds for its reply.
<!-- source: internal/plugins/ntp/pace.go -- serverPace, rateExceeded -->
<!-- source: internal/plugins/ntp/session.go -- clientSession.resume -->
<!-- source: internal/plugins/ntp/query.go -- queryWithin -->

When somebody changes the system clock while Ze waits for a reply, Ze does not use
that reply and asks again.
<!-- source: internal/plugins/ntp/query.go -- steppedBetween -->

A reply whose receive and transmit times cannot both be right is refused, such
as one that leaves the receive time empty. Ze does not read these times in a
packet that carries a kiss code.
<!-- source: internal/plugins/ntp/reply.go -- serverTimesAgree -->
<!-- source: internal/plugins/ntp/query.go -- kissTimes -->

Two `server` entries with the same address count as one server.
<!-- source: internal/plugins/ntp/ntp.go -- parseNTPConfig -->

One lost reply does not change the status. `show system ntp` keeps `synced`
true, with the last source, while Ze repeats the query. It reports false when
the burst ends with no answer, about one minute after the first lost reply when
there is one server. It reports false at once in three cases:

- That last source sent a reply Ze could not use, and no other server helped.
- The offset of the server Ze selected is larger than `max-step`.
- Ze could not set the clock.

Ze leaves the clock alone in all these cases.
<!-- source: internal/plugins/ntp/poll.go -- pollSchedule -->
<!-- source: internal/plugins/ntp/ntp.go -- run, doSync, publishUnanswered -->

Each interface unit has its own list of the NTP servers its DHCP lease named,
and Ze asks the servers of all the lists. When a new or renewed lease names other
servers, they replace the list of that unit, and Ze asks the servers that are new
at once. A renewal that names the same servers changes nothing. A lease that
names none, or one that ends, leaves the list of its unit in place until Ze
restarts or a commit removes the `ntp` block.

When NTP starts, at boot or because a commit adds the `ntp` block, it asks the DHCP
clients for the leases they already hold. A lease obtained before NTP started thus
names its servers too.
<!-- source: internal/plugins/iface/dhcp/dhcp_replay_linux.go -- replayLeases -->

When NTP runs as a separate process, it does not learn servers from DHCP. Name
them with `server`. Ze logs a warning when there is none.

Before the first synchronization a new lease also makes Ze start again with a
burst, to configured servers too, because the uplink has just come up. A change of
the DNS servers the router uses does the same, because a server given by name can
resolve now. NTP as a separate process does not hear of either.

A configuration reload keeps the lists, and so does a commit that disables NTP
and a later one that enables it. Ze also reads the leases that arrive in between.
After a reload or a new lease, Ze still leaves 16 seconds between two queries to
one server, so `show system ntp` can report `synced` false for that time after a
reload.
<!-- source: internal/plugins/ntp/learned.go -- learnedServers -->
<!-- source: internal/plugins/ntp/ntp.go -- waitForRound, roundOwed -->
<!-- source: internal/plugins/ntp/session.go -- clientSession -->

For a gradual correction, Ze reads the remaining adjustment back from the
kernel. When the kernel is not applying it, Ze logs that and steps the clock.
<!-- source: internal/plugins/ntp/clock_linux.go -- slewClock, setClock -->

Ze saves the time after each synchronization, and once more when it stops. A
commit that disables NTP saves no time, and neither does a later stop. At a
stop it does not save what the system clock reads, because somebody can have set
that clock wrong. It takes the time of the last synchronization, or the saved time
it read at its start when no server has corrected the clock since, and adds the
time it has run since then. When it has neither, it saves nothing. Time that the
machine spent suspended is not counted, so the saved time is then too early by
that much. Ze writes the time under `meta/ntp/last-time` in the selected
`database/` tree.

When Ze starts with NTP enabled, it sets the system clock to that value before it
queries a server, but only when the clock is behind it. Ze never moves the clock back to
a saved time, and it does this once: a later change of the `ntp` block does not
repeat it. When Ze started with no `ntp` block, the commit that adds one with NTP
enabled is that first start. When NTP runs as a separate process, each start of that
process is one. When the saved time cannot be read, Ze logs a warning with the code
`doctor-ntp-time-persist-failed`. Explicit-file startup uses the tree beside the
file, with no `ze.config.dir` pin.
<!-- source: internal/plugins/ntp/ntp.go -- restoreSavedTime -->
<!-- source: internal/plugins/ntp/session.go -- takeRestore, trustedNow -->
<!-- source: internal/plugins/ntp/register.go -- saveFinalTime -->

`max-step` also limits the first synchronization. A router with no hardware
clock starts from its saved time, so if it was off for longer than `max-step`,
Ze refuses every answer, logs "offset exceeds max-step" and does not
synchronize. Set `max-step 0` on such a router; it removes the limit for every
round, not only the first.
<!-- source: internal/plugins/ntp/ntp.go -- doSync, decideClockAction -->

The native restart fixture performs an NTP exchange with its own loopback UDP
server, sets the clock back, then restarts Ze without a server and checks the
restored system clock.
It changes the clock and therefore belongs in a disposable QEMU guest. With
the guest's `ze` and `le test` binaries on `PATH`, its explicit action from a
scratch directory is:

```sh
ZE_STORAGE_CLOCK_TEST=1 le test fixture storage/consumer-restart ntp
```

The fixture refuses to run without that opt-in. Its suite carrier,
`test/plugin/storage-ntp-restart.ci`, passes the opt-in and is gated
`option=needs-linux:caps=sys-time`: a process without `CAP_SYS_TIME` skips it,
so an unprivileged developer host keeps its clock and the QEMU guest
(`./le test qemu all`) runs it.
<!-- source: internal/test/fixture/storage_consumer_restart.go -- storageNTPRestart, storageNTPServer -->

<!-- source: internal/plugins/ntp/yang/ze-ntp-conf.yang -- NTP config schema -->
<!-- source: internal/plugins/ntp/ntp.go -- parseNTPConfig, doSync -->
<!-- source: internal/plugins/ntp/register_server_zone.go -- serverZoneUses, serverZoneInInstanceUses -->

For servers in a named `network-instance`, `vrffollow` cancels in-flight queries
when the VRF device disappears, raises `doctor-listener-instance-device` while
the device is absent, and wakes the sync worker immediately when the device
appears or is recreated.
<!-- source: internal/plugins/ntp/vrf_follow.go -- syncWorker.vrfQueryContext, vrfFollowEntry.waitingReport -->

To check the client, use `show system ntp` for the synchronization state and
`show system ntp peers` for each server. See
[show system ntp](../command-reference/index.md#show-system-ntp).
<!-- source: internal/plugins/ntp/register.go -- handleShowSystemNTP, handleShowSystemNTPPeers -->

### DHCP Server

Ze includes a built-in DHCP server plugin (RFC 2131/2132) for CPE deployments.

```ze
service {
    dhcp-server {
        enabled true;
        listen-interface br0;
        shared-network LAN {
            subnet 192.168.1.0/24 {
                range pool1 {
                    start 192.168.1.100;
                    stop  192.168.1.150;
                }
                range pool2 {
                    start 192.168.1.200;
                    stop  192.168.1.250;
                }
                lease-time 3600;
                default-router 192.168.1.1;
                dns-server 8.8.8.8;
                dns-server 8.8.4.4;
                domain-name home.lan;
                static-mapping printer {
                    mac-address aa:bb:cc:dd:ee:ff;
                    ip-address 192.168.1.10;
                }
            }
        }
    }
}
```

| Setting | Type | Default | Description |
|---------|------|---------|-------------|
| `enabled` | boolean | `false` | Enable DHCP server. `listen-interface` is then required. |
| `listen-interface` | leaf-list | (none) | Interfaces to serve DHCP on, one or several. An enabled server that names none is refused. If Ze starts with such a config, only the DHCP server stays stopped. |
| `shared-network <name>` | list | (none) | The subnets of one physical segment (see "Several subnets on one interface"). |
| `subnet <prefix>` | IPv4 prefix | (none) | Subnet with address pool and options. |
| `range <name>` | list | (none) | Named dynamic address pool. Multiple ranges per subnet for disjoint pools. |
| `range <name>.start` | IPv4 address | (none) | First allocatable address. |
| `range <name>.stop` | IPv4 address | (none) | Last allocatable address. |
| `lease-time` | uint32 | `86400` | Lease duration in seconds (60-604800). While the subnet's `dns-source` list reaches `received` and no learned resolver is usable, replies carry a 60-second lease instead, so a client that leased with the WAN down renews within a minute of it coming up (RFC 5625 Section 5.3). |
| `default-router` | IPv4 address | (none) | Default gateway (option 3). |
| `server-identifier` | IPv4 address | (none) | Address the server identifies itself with in this subnet's replies (option 54). Unset: the listen interface's address in the subnet (see "Several subnets on one interface"). |
| `dns-server` | leaf-list of IPv4 address | (none) | DNS servers (option 6): the `configured` class of `dns-source`. |
| `dns-source` | container | `source configured received`, `mode first-usable` | Where option 6 comes from, in order: `configured` (`dns-server`), `received` (the IPv4 resolvers Ze learned on its WAN), `self` (Ze's own address in the subnet on the interface the request arrived on; none for a relayed request). `radius` is refused. A loopback address is never handed out and each one dropped is logged. With the container absent, a subnet with no `dns-server` hands out the learned resolvers, where before it sent no option 6; write `dns-source { source configured; }` to keep it sending none. |
| `domain-name` | string | (none) | Domain name for clients (option 15). |
| `static-mapping <name>` | list | (none) | Static MAC-to-IP binding (excluded from dynamic allocation). |

This server speaks DHCPv4. Every address and prefix above must be IPv4, and an
IPv6 value is refused when the config is validated.

Multiple named ranges allow disjoint address pools within a single subnet.
Ranges must not overlap and are allocated in order (first range fills before
the second is used). Up to 10 ranges per subnet are supported.

#### Several subnets on one interface

A `shared-network` holds the subnets of one physical segment, as in ISC dhcpd
and Kea. A LAN bridge addressed 192.168.50.1/24 and 10.99.0.1/24 serves both
subnets when they sit in one shared network. A listen interface serves only
the shared networks it holds an address in, so a second LAN interface never
hands out the first LAN's addresses. An interface that holds no IPv4 address in
any configured subnet answers only relayed clients: the server logs a warning
and `ze doctor` reports `doctor-dhcp-segment-address`. Add an address in a
configured subnet to the interface, or remove it from `listen-interface`. A
relayed request (non-zero `giaddr`) is served from the shared network holding
the relay's address.

For each client the server chooses, in this order:

1. A `static-mapping` for the client's MAC in any subnet of the segment, so a
   reservation in the second subnet wins over the first subnet's pool.
2. The address the server already holds for the client.
3. For a DHCPDISCOVER, the requested address when it is free in a pool of the
   segment.
4. A new address from the pool of the subnet holding the interface's primary
   address (relayed: the relay's address), then the other subnets' pools in
   the order Ze sorts them: shared networks by name, subnets by prefix text.

A client renewing or rebooting with an address that differs from its
reservation, or that lies in no subnet of the segment, is sent a DHCPNAK and
starts again, so a reservation added later takes effect at its next renewal.

Every reply names the server with an address the client can reach (option 54,
the server identifier):

1. The subnet's `server-identifier`, when the listen interface holds that
   address. When it does not, the server does not answer and logs a warning
   naming the subnet, the address and the fix: add the address to the
   interface, or delete the leaf.
2. Otherwise the interface's own address in the subnet, 10.99.0.1 for a client
   served from 10.99.0.0/24 in the example above.
3. For a subnet reached only through a relay, which the interface holds no
   address in, the interface's primary address.

`default-router` does not choose it. A client's REQUEST that names any of the
server's addresses on the segment is accepted. A commit refuses a
`server-identifier` that is not a unicast host address, or that is the network
or broadcast address of its subnet. Set it when the interface holds several
addresses in one subnet and clients must use one of them, such as a VRRP
virtual address:

```ze
service {
    dhcp-server {
        listen-interface br0;
        shared-network lan {
            subnet 10.99.0.0/24 {
                server-identifier 10.99.0.2;
            }
        }
    }
}
```

#### PXE Boot Support

The DHCP server supports PXE boot provisioning (RFC 4578). When enabled, the
server detects PXE clients via option 60 (`PXEClient:` prefix), reads client
architecture from option 93, and responds with the appropriate bootfile.

```ze
service {
    dhcp-server {
        enabled true;
        listen-interface provisioning;
        pxe {
            enabled true;
            tftp-server 192.168.1.1;
            bootfile-bios ipxe.pxe;
            bootfile-uefi ipxe.efi;
        }
        shared-network install {
            subnet 192.168.1.0/24 {
                range pool1 {
                    start 192.168.1.100;
                    stop 192.168.1.200;
                }
                default-router 192.168.1.1;
            }
        }
    }
}
```

| Setting | Type | Default | Description |
|---------|------|---------|-------------|
| `pxe.enabled` | boolean | `false` | Enable PXE boot option injection. |
| `pxe.tftp-server` | IPv4 address | (none) | TFTP server IP for PXE boot (option 66, siaddr). Required when enabled. |
| `pxe.bootfile-bios` | string | (none) | Boot file path for BIOS clients (option 67). Required when enabled. |
| `pxe.bootfile-uefi` | string | (none) | Boot file path for UEFI clients (option 67). Required when enabled. |

Non-PXE clients receive standard DHCP responses regardless of PXE configuration.
When a PXE client has no option 93 (architecture), the server defaults to the
BIOS bootfile.

<!-- source: internal/plugins/dhcpserver/yang/ze-dhcp-server-conf.yang -- DHCP server config schema -->
<!-- source: internal/plugins/dhcpserver/config.go -- parseConfig, parseRanges, parsePXEConfig -->
<!-- source: internal/plugins/dhcpserver/config.go -- parseServerIdentifier -->
<!-- source: internal/plugins/dhcpserver/segment.go -- segment.serverID, segment.serverIDOwner -->

### TFTP Server

The TFTP server serves files read-only, for PXE boot and for
`ze init --from tftp://`. It refuses every write request.

```ze
service {
    tftp-server {
        enabled true;
        listen-interface provisioning;
        root-directory /var/lib/tftp;
        max-transfers 10;
        max-windowsize 64;
        timeout 5;
    }
}
```

| Setting | Type | Default | Description |
|---------|------|---------|-------------|
| `enabled` | boolean | `false` | Serve TFTP. `listen-interface` and `root-directory` are then required. |
| `listen-interface` | list of interfaces | (none) | Interfaces to serve TFTP on, one or several: one UDP socket each, bound with `SO_BINDTODEVICE`. An enabled server that names none is refused. If Ze starts with such a config, only the TFTP server stays stopped. |
| `root-directory` | string | (none) | The directory files are served from. A path that leaves it is refused. |
| `max-transfers` | 1-1000 | `10` | Transfers at once, across every listener. Over the limit a request gets the error "service unavailable". |
| `max-windowsize` | 1-65535 blocks | `64` | The largest RFC 7440 window granted. A client gets the smaller of its request and this value; `1` turns windowed sending off. |
| `timeout` | 1-255 seconds | `5` | How long Ze waits for an ACK before it sends again, for a client that asks for no timeout. A client's own RFC 2349 timeout from 1 to 255 seconds is used instead. |

A value outside its range is refused when the config is validated or
committed, and the error names the range to use. A reload that changes only
`max-windowsize` or `timeout` cuts no transfer: a transfer in flight keeps the
values it started with, and the next request gets the new ones. A reload that
changes any other leaf, or that finds an interface the server could not bind
at boot, binds the listeners again and cuts the transfers in flight; the
client fetches the file again. Such a reload binds every interface or none, so
while an interface it names is still missing it is refused and rolled back, a
`timeout` or `max-windowsize` change included, and the running server goes on
as it was.

You can tie an interface name to one card with `os-name` or `mac match`. When
that names no present card, or several, the TFTP server does not serve the
interface and never uses another card in its place. The same holds for an
interface the host does not have, and for one whose device name is longer than
15 characters, the most Linux allows: a VLAN such as `enp129s0f0np0.1000` is too
long. If this happens when Ze starts, the other interfaces are served, and
`ze show warnings` names the interface and the fix, and `ze doctor` names the
interface. Correct the interface, then restart Ze. No restart is needed when the correction is a change to
`service tftp-server`. A reload of the TFTP settings is refused until every
interface it names is correct.

<!-- source: internal/component/iface/listen_device.go -- ListenDevice -->
<!-- source: internal/plugins/tftpserver/config_tx.go -- listenInterface, warnUnresolved -->
<!-- source: internal/plugins/tftpserver/yang/ze-tftp-server-conf.yang -- TFTP server config schema -->
<!-- source: internal/plugins/tftpserver/config.go -- parseConfig, rangedLeaf -->
<!-- source: internal/plugins/tftpserver/config_tx.go -- tftpServer.install, tftpServer.onlyLimitsChange -->

### Reactor Settings

Configure reactor behavior under `environment { reactor { } }`:

```ze
environment {
    reactor {
        update-groups true;           # cross-peer UPDATE grouping (default: true)
        forward-queue-size 256;       # per-destination forward channel capacity
        forward-batch-limit 1024;     # max items per drain batch (0=unlimited)
        forward-pool-max-bytes 0;     # buffer pool byte budget (0=unlimited/auto)
        forward-pool-headroom 0;      # extra bytes beyond auto-sized baseline
        forward-teardown-grace 5s;    # congestion teardown grace period
        read-buffer-size 65536;       # TCP read buffer (bytes)
        write-buffer-size 16384;      # TCP write buffer (bytes)
    }
}
```

| Setting | Type | Default | Description |
|---------|------|---------|-------------|
| `update-groups` | boolean | `true` | Enable cross-peer UPDATE grouping. When enabled, peers with identical encoding contexts share a single UPDATE build. |
| `forward-queue-size` | uint32 | `256` | Per-destination forward channel capacity (range: 1-1000000). |
| `forward-batch-limit` | uint32 | `1024` | Max items per drain batch, bounds write lock hold time (range: 0-1000000, 0=unlimited). |
| `forward-pool-max-bytes` | uint32 | `0` | Combined byte budget for 4K+64K buffer pools (0=unlimited, auto-sized from peer prefix maximums). |
| `forward-pool-headroom` | uint32 | `0` | Extra bytes beyond auto-sized pool baseline. Ignored when forward-pool-max-bytes is set. |
| `forward-teardown-grace` | string | `5s` | Grace period before forced teardown on congestion (duration, e.g. 5s, 1m). |
| `read-buffer-size` | uint32 | `65536` | Per-session TCP read buffer size in bytes (range: 4096-16777216). |
| `write-buffer-size` | uint32 | `16384` | Per-session TCP write buffer size in bytes (range: 4096-16777216). |

When `update-groups` is true (the default), the reactor groups established peers by their outbound encoding context (ContextID + policy). UPDATEs are built once per group and the wire bytes are fanned out to all group members. This reduces CPU usage proportionally to group size -- for a route server with 100 peers sharing the same capabilities, UPDATE building work is reduced by approximately 100x.

Disable update groups when:

- **ExaBGP compatibility:** migrated configs need per-peer UPDATE behavior matching ExaBGP's model. The `ze exabgp migrate` command automatically injects `update-groups false` into migrated configs.
- **Debugging:** isolating per-peer UPDATE building to diagnose encoding issues.

When disabled (or when all peers have unique encoding contexts), behavior is identical to per-peer building with negligible overhead.

#### Environment Variable Override

| Variable | Type | Description |
|----------|------|-------------|
| `ze.bgp.reactor.update-groups` | bool | Cross-peer UPDATE grouping (default: true) |

<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- reactor container, leaf update-groups -->
<!-- source: internal/component/config/environment.go -- ze.bgp.reactor.update-groups registration -->
<!-- source: internal/component/bgp/reactor/update_group.go -- NewUpdateGroupIndexFromEnv -->
<!-- source: internal/exabgp/migration/migrate.go -- injectUpdateGroupsDisabled -->

### L2TP Tunnels

L2TPv2 (RFC 2661) tunnel support uses two config blocks. Protocol settings
live under the root-level `l2tp {}` block. Listener endpoints follow the
standard named-server pattern under `environment { l2tp { } }`.

```ze
l2tp {
    enabled true;
    shared-secret "my-tunnel-secret";
    auth-method chap-md5;
    allow-no-auth false;
    hello-interval 60;
    max-tunnels 1000;
    max-sessions 100;
}

environment {
    l2tp {
        server main {
            ip 0.0.0.0;
            port 1701;
        }
    }
}
```
<!-- source: internal/component/l2tp/yang/ze-l2tp-conf.yang -- L2TP YANG schema -->

Protocol settings (root `l2tp {}`):

| Setting | Type | Default | Description |
|---------|------|---------|-------------|
| `enabled` | boolean | `true` | Presence of `l2tp {}` implies enabled. Use `enabled false` to disable. Use `enabled true` as a filler when no other settings are needed. |
| `shared-secret` | string | (unset) | CHAP-MD5 challenge/response secret (RFC 2661 S4.2). If unset and a peer sends a Challenge AVP, the tunnel is rejected with StopCCN Result Code 4. |
| `auth-method` | enum | `chap-md5` | PPP Auth-Protocol first advertised in LCP. Values: `chap-md5`, `ms-chap-v2`, `pap`, `none`. `none` requires `allow-no-auth true`. |
| `allow-no-auth` | boolean | `false` | Allows PPP LCP to proceed without an Auth-Protocol after explicit operator opt-in. Default false disconnects peers that reject all configured authentication methods. |
| `mru` | uint16 | 1500 | Requested PPP Information-field octets, 64..1500. Does not lower receive capacity. Hot-applies to new sessions. |
| `authentication/allow` | ordered enum set | method-dependent | Permitted methods, including `auth-method`, never `none`. Defaults: CHAP-MD5 only, MS-CHAPv2 only, CHAP-MD5 then PAP for `pap`, empty for `none`. Cannot accompany `auth-method none`. Hot-applies to new sessions. |
| `hello-interval` | uint16 | (unset) | Seconds of peer silence before sending HELLO (1-3600). RFC 2661 recommends 60. |
| `max-tunnels` | uint16 | 1024 | Maximum concurrent tunnels. `0` explicitly requests unbounded admission by this knob. New SCCRQs beyond a positive limit receive StopCCN Result Code 2. |
| `max-sessions` | uint16 | 8192 | Maximum concurrent sessions per tunnel. `0` explicitly requests unbounded admission on each tunnel. New ICRQs/OCRQs beyond a positive limit receive CDN Result Code 4 (no resources). |

Listener endpoints (`environment { l2tp { } }`):

| Setting | Type | Default | Description |
|---------|------|---------|-------------|
| `server <name>` | list | `0.0.0.0:1701` | Named UDP listen endpoints, same pattern as other services. |

PPP authentication phase timing is configured under `l2tp authentication`:

| Setting | Type | Default | Description |
|---------|------|---------|-------------|
| `timeout` | uint16 | 30 | Authentication timeout in seconds (1..3600). Hot-applies to new sessions. |
| `reauth-interval` | uint32 | 0 | Reauthentication interval in seconds, 0 or 5..86400. Hot-applies to new sessions. |

<!-- source: internal/component/l2tp/config.go -- ExtractParameters -->
<!-- source: internal/component/l2tp/subsystem.go -- L2TPSubsystem lifecycle -->
<!-- source: internal/component/l2tp/reactor.go -- handleKernelSuccess auth-timeout read -->

### PPPoE Access

PPPoE (RFC 2516) access concentrator configuration. PPPoE uses raw Ethernet
sockets on configured access interfaces, with no UDP listener needed.
Sessions use the same PPP Driver, auth, pool, and shaper plugins as L2TP.

Each access `interface` must name an interface the config declares: an entry
of any interface kind (an `ethernet` entry for a physical port), the peer end
of a veth, or a VLAN unit written `<interface>.<vlan-id>`. `ze config validate`,
boot, reload and commit refuse any other name, and name the command that
declares it: `set interface ethernet <name>`, or for a VLAN unit
`set interface ethernet <parent> unit <vlan-id> vlan-id <vlan-id>`. Below,
`access` is an `ethernet` entry and `access.100` is its VLAN 100 unit.
<!-- source: internal/component/iface/interface_reference.go -- configuredInterfaceReference, checkConfiguredInterface -->

```ze
interface {
    ethernet access {
        mac { match 00:00:5e:00:53:01; }
        unit 100 {
            vlan-id 100;
        }
    }
}
pppoe {
    enabled true;
    ac-name "ze";
    service-name "internet";
    auth-method chap-md5;
    cookie-timeout 5;
    max-sessions 65535;
    max-sessions-per-mac 8;
    padi-rate-limit 100;
    interface access {
    }
    interface access.100 {
        service-name "vlan100-service";
        max-sessions 1000;
        max-sessions-per-mac 2;
    }
}
```
<!-- source: internal/component/l2tp/pppoe/yang/ze-pppoe-conf.yang -- PPPoE YANG schema -->

| Setting | Type | Default | Description |
|---------|------|---------|-------------|
| `enabled` | boolean | `true` | Presence of `pppoe {}` implies enabled. Use `enabled false` to disable. |
| `ac-name` | string | `ze` | Access Concentrator Name advertised in PADO (RFC 2516 S5.2). |
| `service-name` | leaf-list | (empty) | Accepted Service-Name values. Empty list means accept any Service-Name. |
| `auth-method` | enumeration | `chap-md5` | PPP Auth-Protocol the AC advertises in its own LCP Configure-Request: `none`, `pap`, `chap-md5`, `ms-chap-v2`. The credential is verified by `l2tp-auth-local` or `l2tp-auth-radius`. |
| `authentication-allow` | ordered leaf-list | derived | Flat ordered set of `chap-md5`, `ms-chap-v2`, `pap`; must contain `auth-method`. Cannot contain `none` or accompany `auth-method none`. |
| `allow-no-auth` | boolean | `false` | Accept a subscriber whose LCP ends with no Auth-Protocol. Required beside `auth-method none`, which is otherwise refused at startup. |
| `cookie-timeout` | uint16 | 5 | AC-Cookie validity in seconds (1-300). Older cookies rejected in PADR. |
| `max-sessions` | uint16 | 65535 | Maximum concurrent PPPoE sessions per interface. |
| `max-sessions-per-mac` | uint16 | 8 | Maximum concurrent PPPoE sessions one subscriber MAC address may hold (1-65535). A PADR over the cap is refused with a PADS AC-System-Error and SESSION_ID `0x0000`; no session is allocated. |
| `padi-rate-limit` | uint16 | 100 | Maximum PADI packets per second per source MAC (1-10000). |
| `interface <name>` | list | (none) | Access interfaces for PPPoE discovery. Each gets independent SID space. The name must be an interface the config declares (`set interface ethernet <name>` for a physical port). |
| `interface / service-name` | leaf-list | (global) | Per-interface Service-Name filter, overrides global list. |
| `interface / max-sessions` | uint16 | (global) | Per-interface session limit, defaults to global max-sessions. |
| `interface / max-sessions-per-mac` | uint16 | (global) | Per-interface override for max-sessions-per-mac. |
| `lcp / restart-timer` | uint16 | 3000 | Wait in milliseconds after each LCP request, 100..60000. |
| `lcp / max-terminate` | uint8 | 2 | Terminate-Requests without a Terminate-Ack, 1..255, including the first. |
| `lcp / max-configure` | uint8 | 10 | Configure-Requests without a valid Configure-Ack, Nak or Reject, 1..255. |
| `lcp / max-failure` | uint8 | 5 | Configure-Naks without a sent Configure-Ack, 1..255. Further unacceptable options receive Reject. |

The same four `lcp` leaves are available under `l2tp`. Their defaults are
declared once in the shared PPP schema. Both transports copy the values into a
new session. Reload changes the next admission and preserves existing sessions.
The Restart timer applies to Configure-Request, Terminate-Request and the
Zero-Restart-Count action. The default silent-peer negotiation budget is 30 seconds.

<!-- source: internal/component/l2tp/ppp/yang/ze-ppp-lcp.yang -- shared server LCP defaults -->
<!-- source: internal/component/l2tp/ppp/lcp_config.go -- LCPConfig -->

Without `authentication-allow`, the effective policy is `[chap-md5]` for
`chap-md5`, `[ms-chap-v2]` for `ms-chap-v2`, `[chap-md5 pap]` for `pap`,
and empty for `none`. Write, for example,
`authentication-allow [chap-md5 pap];` beside `auth-method chap-md5;` to
explicitly permit PAP fallback. CHAP variants are offered before PAP, with
the configured CHAP variant first and remaining CHAP variants in written
order. Reload applies the policy to new sessions only; existing sessions keep
their original policy. Migrating configurations that relied on implicit
fallback must explicitly name every permitted method. PPPoE retains its fixed
1492-octet MRU ceiling.

<!-- source: internal/component/l2tp/pppoe/config.go -- ExtractParameters -->
<!-- source: internal/component/l2tp/pppoe/subsystem.go -- PPPoE subsystem lifecycle -->

### L2TP Address Pool

The `l2tp-pool` plugin provides IPv4 address allocation for PPP sessions.
A default pool and optional named pools are configured under `l2tp { pool { } }`.
Named pools are selected per-session via the RADIUS `Framed-Pool` attribute.
The default pool can be absent when every subscriber selects a named pool.
Without either selection or a default pool, the address request is refused.
<!-- source: internal/component/l2tp/plugins/pool/register.go -- handle -->

The pool loads automatically inside the daemon. An explicit declaration uses
an internal plugin block. External pool processes are refused before
configuration, and `ze doctor` names the internal replacement under
`doctor-plugin-external-unsupported`.
<!-- source: internal/component/l2tp/plugins/pool/register.go -- init, runPlugin -->
<!-- source: internal/component/plugin/doctor/check_external.go -- checkExternalInProcess, externalInProcessRow -->

When `Framed-IP-Address` is present in Access-Accept, the RADIUS-assigned address
is used directly with the selected pool's gateway and DNS. An address inside
any configured range is reserved in that pool until the session ends. An
address another subscriber holds is refused, even outside the current ranges.
<!-- source: internal/component/l2tp/plugins/pool/register.go -- handle -->
<!-- source: internal/component/l2tp/plugins/pool/radius.go -- reserveRADIUSAddressLocked -->

```ze
l2tp {
    pool {
        ipv4 {
            gateway 10.255.0.1
            start 10.255.0.10
            end 10.255.0.254
            dns-primary 8.8.8.8
            dns-secondary 8.8.4.4
        }
        named-pool gold {
            gateway 10.255.1.1
            start 10.255.1.10
            end 10.255.1.254
            dns-primary 1.1.1.1
            dns-secondary 1.0.0.1
        }
    }
}
```

| Setting | Type | Description |
|---------|------|-------------|
| `gateway` | IPv4 address | NAS-side IP sent to the subscriber as the PPP peer address |
| `start` | IPv4 address | First allocatable address in the pool range |
| `end` | IPv4 address | Last allocatable address in the pool range |
| `dns-primary` | IPv4 address | The pool's first server, the `configured` source of its IPCP DNS |
| `dns-secondary` | IPv4 address | The pool's second server, the `configured` source of its IPCP DNS |
| `dns-source` | container | Where a subscriber's IPCP Primary and Secondary DNS come from: `source` (`radius`, `configured`, `received`, `self`), `mode`, `received-interface` |

Named pools use the same settings nested under `named-pool <name> { }`.
A named pool's `configured` source is its own `dns-primary` and
`dns-secondary`, never the `ipv4` pool's.

With no `dns-source`, a subscriber gets the MS-Primary-DNS-Server and
MS-Secondary-DNS-Server of its Access-Accept when RADIUS sends either, the
pool's `dns-primary` and `dns-secondary` otherwise, and the IPv4 resolvers Ze
learned through DHCPv4 or IPCP when the pool names none. The default is
`dns-source { source [ radius configured received ]; mode first-usable; }`.
Use `dns-source { source [ configured ]; }` to offer only the pool's servers. `self` offers the pool's `gateway`. The selection fills the
primary slot, then the secondary, so a pool naming only `dns-secondary`
offers it as the primary. A loopback address is never offered, and each one
dropped is logged.
The gateway must not overlap the pool range.

Pool changes apply on a committed reload. Existing subscribers retain their
assignments, and the new pools reserve them until those sessions end. Removing
a range does not disconnect its subscribers. Their assignments remain outside
the replacement pools until release. Gateway and DNS changes apply to new
sessions.
<!-- source: internal/component/l2tp/plugins/pool/reload.go -- installPoolConfiguration -->

Each IPv4 range is limited to 1,048,576 addresses and excludes `0.0.0.0` and
`255.255.255.255`. IPv4 ranges cannot overlap another pool's range, and IPv6
pool blocks cannot overlap another pool's block. Startup and reload verification
refuse these configurations before building allocation bitmaps. A DNS leaf set
on an IPv4 pool must contain an IPv4 address.
<!-- source: internal/component/l2tp/plugins/pool/config_validation.go -- validateIPv4Description, validatePoolConfiguration -->

<!-- source: internal/component/l2tp/plugins/pool/config.go -- parsePoolDescription, parseIPv4Description -->
<!-- source: internal/component/l2tp/plugins/pool/dns_source.go -- poolDNSDefault, selectSubscriberDNS -->
<!-- source: internal/component/l2tp/plugins/pool/yang/ze-l2tp-pool-conf.yang -- YANG schema -->

## Hub Configuration

The bus hub provides TLS transport for plugin communication and fleet management.
Named `server` blocks declare listeners; hub-level `client` blocks declare outbound
connections to a remote hub (managed mode).

```ze-guide-hub
bus {
    hub {
        server local {
            ip 127.0.0.1;
            port 1790;
            secret "local-secret-minimum-32-characters";
        }
        server central {
            ip 0.0.0.0;
            port 1791;
            secret "central-secret-min-32-characters!";
            client edge-01 { secret "per-client-token-min-32-chars!!!"; }
        }
        client edge-01 {
            address 10.0.0.1;
            port 1791;
            secret "per-client-token-min-32-chars!!!";
            source-address 198.51.100.1;  # required: bind outbound hub TLS to this local IP, or auto
            ca central-hub-root;          # optional: pki ca entry holding the hub's issuing root
            relay-profile read-only;      # optional: authorization profile for commands the hub runs here
        }
    }
}
```

Every ze instance has at least one `server` block (for local plugins and SSH).
Secrets must be at least 32 characters. See [Fleet Configuration](../fleet-config/index.md) for details.

`ca` names a `pki ca` entry, and that entry holds the certificate authority root
of the hub this client connects to. The client validates the hub's certificate
chain against that root and refuses any other chain, so it sends its secret to
no hub it did not authenticate. Run `ze show pki local-ca pem` on the hub, paste
what it prints into a `pki { ca <name> { certificate "..."; } }` block here, and
name that block from `ca`. The `certificate` leaf takes the PEM document as it
stands, headers and line breaks included, so nothing is edited by hand. Base64
DER is read too, so a config written before this is unchanged.
Leave `ca` unset when a public CA issued the hub certificate:
the system CA pool is the default. A hub that presents a new certificate after a
restart still validates, because the anchor is the issuer.

The `certificate-fingerprint` leaf this replaces is retired. A config still
carrying it is refused, and the error names `ca <pki-ca-name>` as the spelling
to write instead.

<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- hub YANG schema -->
<!-- source: internal/component/config/loader_extract.go -- ExtractHubConfig -->
<!-- source: internal/component/managed/tls.go -- clientTLSConfig -->
<!-- source: internal/component/config/retired.go -- retiredKeywords -->

## Outbound Source Address

Every service that initiates a connection to a configured server requires an
explicit `source-address` on that server entry (or block): an IP address assigned
to the router, or `auto` to let the operating system choose per its routing
table. Unspecified addresses (`0.0.0.0`, `::`, `::0`, and `::ffff:0:0`) are
refused as a second spelling of `auto`, and an IPv4 source with an IPv6 target
(or the reverse) is refused at commit. A configured address must be assigned to a
local interface when Ze connects, or the connection fails with
`cannot assign requested address`; addresses held only by an interface of a
named [network instance](../network-instances/index.md) are refused at commit.

Services that bind their own listeners (`service dns-resolver`,
`environment mcp`, and `l2tp auth radius`) also accept `source-address listener`
to send from their single non-wildcard listener binding address of the target
family, or a mutually exclusive `source-listener <name>` when multiple listeners
match. Outbound-only services accept `<ip | auto>` only. Nine outbound
management clients (`RADIUS login`, `TACACS+`, `Router DNS`, `LAN DNS resolver`,
`NTP`, `RPKI/RTR`, `BMP`, `Syslog`, and `IRR (whois)`) also accept
`network-instance <name>` (default `"default"`) to bind outbound sockets to that
VRF's device (`SO_BINDTODEVICE`) without falling back to `default`, validating
`source-address` (`SupportsNetworkInstance`), any link-local target zone, and
(`service dns-resolver forward server` only) `source-address listener` /
`source-listener` strictly within that instance.

At `ze start`, a server entry with a missing or unusable source stays in the
configuration closed and is not contacted (reported in logs and `ze doctor`
under `doctor-service-not-started`), so the daemon keeps starting and local
accounts still log in; `system update-check` and `environment mcp` are left out
whole. At validate, commit, and reload, the configuration is refused with the
exact `set` line to fix it.

| Service | Config location | Leaf(s) | Transport |
|---------|-----------------|---------|-----------|
| RADIUS login | `system authentication radius server <addr>` | `source-address` (IPv4 or `auto`) | UDP |
| L2TP RADIUS | `l2tp auth radius server <name>` | `source-address` (IPv4, `auto`, or `listener`) / `source-listener` | UDP |
| TACACS+ | `system authentication tacacs server <addr>` | `source-address` (`<ip>` or `auto`) | TCP |
| Router DNS | `system name-server <addr>` | `source-address` (`<ip>` or `auto`) | UDP/TCP |
| LAN DNS resolver | `service dns-resolver forward server <ip>` | `source-address` (`<ip>`, `auto`, or `listener`) / `source-listener` | UDP/TCP |
| NTP | `environment ntp server <name>` | `source-address` (`<ip>` or `auto`) | UDP |
| RPKI/RTR | `bgp rpki cache-server <addr>` | `source-address` (`<ip>` or `auto`) | Mutual TLS or trusted TCP |
| BMP | `bgp bmp sender collector <name>` | `source-address` (`<ip>` or `auto`) | TCP |
| Flow Export | `flow-export collector <name>` | `source-address` (`<ip>` or `auto`) | UDP |
| Managed hub | `bus hub client <name>` | `source-address` (`<ip>` or `auto`) | TLS |
| Config archive | `system archive <name>` (non-`file://`) | `source-address` (`<ip>` or `auto`) | HTTP/HTTPS |
| Update check | `system update-check` (when `url` set) | `source-address` (`<ip>` or `auto`) | HTTP/HTTPS |
| MCP OAuth | `environment mcp oauth` (when `authorization-server` set) | `source-address` (`<ip>`, `auto`, or `listener`) / `source-listener` | HTTP/HTTPS |
| Address-group URL | `policy address-group <name>` (with `url`) | `source-address` (`<ip>` or `auto`) | HTTP/HTTPS |
| Syslog / crashlog | `system log syslog host <addr>` (and bootstrap `ze.log.destination`) | `source-address` (`<ip>` or `auto`) / `ze.log.source-address` | UDP |
| IRR (whois) | `system irr` | `source-address` (`<ip>` or `auto`, required when `server` is set) | TCP |
| PeeringDB | `system peeringdb` | `source-address` (`<ip>` or `auto`, required when `url` is set) | HTTP/HTTPS |
| RIR delegation files | `system rir delegation-source <registry>` (with `url`) | `source-address` (`<ip>` or `auto`) | HTTP/HTTPS |
| Flowtriq (DDoS) | `ddos flowtriq` (when `enabled true` or `api-base` set) | `source-address` (`<ip>` or `auto`) | HTTPS |
| Container registry | `container registry <host>` (and `mirror`) | `source-address` (`<ip>` or `auto`) | HTTP/HTTPS |
| LDP | `ldp` | `transport-address` | TCP |

LDP reuses its existing `transport-address` leaf: RFC 5036 defines the transport
address as the endpoint of the LDP TCP session, so Ze binds the outbound session
to it (rather than adding a separate `source-address`). When `transport-address`
is unset, the OS selects the source.

BGP peers keep their inherited `connection local ip` (`<ip>` or `auto`);
`0.0.0.0` and `::` remain accepted only when `accept true` (wildcard listener),
and are refused when `accept false`. The `create bgp peer` command requires
`local-address <ip|auto>`.

<!-- source: internal/core/network/source/source.go -- SourceAddress, ParseSourceAddress, DialUDP -->
<!-- source: internal/core/network/network.go -- RealDialer.LocalAddr source binding -->
<!-- source: internal/component/config/source_address.go -- RegisterSourceAddress, ResolveListenerSource -->
<!-- source: internal/component/bgp/plugins/bmp/sender.go -- BMP collector source-address -->
<!-- source: internal/component/bgp/plugins/rpki/rtr_session.go -- RTR source-address -->
<!-- source: internal/plugins/flowexport/sender.go -- flow-export UDP source bind -->
<!-- source: internal/component/resolve/irr/client.go -- IRR whois source-address -->
<!-- source: internal/component/managed/client.go -- managed hub TLS source-address -->
<!-- source: internal/plugins/ldp/register.go -- LDP transport-address binding -->

## Validation

Validate a configuration file without starting ze:

```
ze config validate myconfig.conf
```

Unknown keys are rejected with a suggestion for the closest valid key, or with the keys the block accepts when none is close.

A value the schema does not accept is refused the same way wherever it is
written: a config file, `ze start`, a reload, the editor, the web, REST, gRPC
and gNMI. The refusal names the setting's full path and the value, lists what
the leaf accepts, proposes the closest value when one is close, and ends with
the exact line that fixes it:

```text
line 18: bgp peer peer1 session capability route-refresh: "requre" is not an accepted value (did you mean require?)
route-refresh accepts only these values:
  enable   Advertise the capability; no enforcement
  disable  Do not advertise the capability; no enforcement
  require  Advertise the capability; refuse the session when the peer does not offer it
  refuse   Do not advertise the capability; refuse the session when the peer offers it
fix: route-refresh require;
```

A range gives its bounds and a pattern the format in words, never a regular
expression. The forms each surface prints are in
[Value refusals](https://github.com/ze-software/ze/blob/main/docs/architecture/config/yang-config-design.md#value-refusals).

### Upgrading from a release that validated only on demand

The daemon now applies the same value rules at startup that `ze config validate`
applies, so a config that started a daemon yesterday can be refused today. Run
`ze config validate <file>` with the new release before restarting.

**A value a registered validator refuses is refused at startup.** Until this
release the rules ran in `ze config validate`, in the API commit hook and in the
web editor, and nowhere else. A file edited by hand and loaded with `ze start`
or `ze -` reached the protocol encoders unchecked. It no longer does: Ze prints
each refused value on a line of its own below the header, naming the section,
the leaf, and the rule. If an earlier configuration version has run on this
router and still passes startup validation, Ze executes itself once in place and
runs that earlier configuration instead, reporting `doctor-config-rescue` on the
terminal, in the log, in `ze show doctor`, and at each SSH login. Only when no
earlier version is recorded, on `ze -`, or when that earlier version is refused
too does Ze exit with status 1 and bind nothing. Some refusals add the reason and
the fix on the lines below it:

```
error: load config: config validation failed:
isis: isis/hostname: "café.example" is not a valid IS-IS hostname for isis/hostname: octet 4 is 0xc3. RFC 5301 section 3 encodes the value in 7-bit ASCII, so each character must be a printable ASCII character from space (0x20) to tilde (0x7e)
```

The rules cover `interface`, `sysctl`, `fib`, `bus`, `telemetry`, `vpp`, `vpn`,
`pki`, `l2tp`, `isis`, `ospf`, `service`, `system`, `rib`, `rsvp-te` and
`routing`. A BGP value is unaffected here because BGP has always had its
own deeper check at startup.

**A missing mandatory field is refused at startup too.** A leaf the YANG schema marks
`mandatory true` is required whenever its closest ancestor that is not a plain
(non-presence) container exists, as RFC 7950 Section 7.6.5 says, even when every
container between them is absent from the file. As with validator refusals,
Ze runs the last accepted configuration recorded on this router when one exists
and passes validation, and exits with status 1 otherwise. This holds in every section
the config writes, not only the ones the rules above cover: a `bfd` profile
with an `auth` block needs its `type`, `key-id` and `secret`. A section the file
leaves out entirely is not checked. So a `bgp` block needs
`router-id` and `session asn local`. The value can come from the peers instead:
when every peer carries it, or inherits it from its group, the global leaf is
not needed. A dynamic group (`connection remote ip dynamic`) must carry the
value itself, even when it lists static peers, because the sessions it accepts
are built from the group and never from a member. The refusal names the leaf
and the command that supplies it:

```
error: load config: config validation failed:
bgp: bgp/router-id: mandatory field "router-id" is missing: the YANG schema marks bgp/router-id mandatory (RFC 7950 Section 7.6.5); add it with `set bgp router-id <value>`
```

A mandatory choice, such as a static route's action, has no name of its own
in the file, so the refusal lists one command for each of its cases instead,
and any one of them satisfies it:

```
error: load config: config validation failed:
static: static/table[default]/route[10.0.0.0/8]/action: mandatory choice "action" is missing: the YANG schema requires one of its cases under static/table[default]/route[10.0.0.0/8] (RFC 7950 Section 7.9.4); add one with `set static table default route 10.0.0.0/8 blackhole`, `set static table default route 10.0.0.0/8 next ...`, `set static table default route 10.0.0.0/8 reject`
```

**A reload refuses the same way, and the daemon keeps running.** Send SIGHUP
with a config a validator refuses and the reload fails, the staged candidate is
cleared, and the daemon keeps serving the config it already runs. The listeners
do not rebind and open sessions are not disturbed. The refusal is on stderr:

```
reload error: reload: config validation failed:
isis: isis/net: "49.0001.00" is not a valid IS-IS NET for isis/net: length 4 octets, want 8..20
```

There is no override and no force flag. Fix the value and send SIGHUP again.

**Check before you upgrade.** Run `ze config validate` over the config first.
It runs the same walk over the same sections, so what it refuses is what the
daemon will refuse. It reports every refusal in one run, each starting on a line
of its own, and it starts nothing:

```
ze config validate /etc/ze/ze.conf
```

When validating with a newly installed or staged release while an older daemon
is still running, add `--local` so the invoked binary never forwards the check
to the running daemon over SSH:

```
ZE_VERSION=<release> ze config validate --local /etc/ze/ze.conf
```

`--local` forces validation inside the invoked binary using its own compiled
schema and local external-plugin declare mode. Self-update passes `--local`
automatically before publishing a staged release. Omitting `--local` keeps the
default behavior of asking the running daemon first for configurations that
declare external plugins.

`ze doctor` loads the config the same way the daemon does, so a config a
validator refuses now stops doctor at `doctor-config-parse` with that same
message, and doctor's other checks do not run. That tells you the daemon will
not start. It does not tell you what else is wrong with the machine, so run
`ze config validate` first and `ze doctor` after the config is clean.

<!-- source: internal/component/config/validate_sections.go -- ValidateCustomSections, the one walk -->
<!-- source: internal/component/config/cli/register_inspection_flags.go -- --local flag on config validate -->
<!-- source: internal/component/config/cli/validate_route.go -- judgeConfigWithLocal -->
<!-- source: internal/component/config/loader.go -- LoadConfig refusal -->
<!-- source: cmd/ze/hub/main_reload.go -- runReload keeps the running config on a load error -->
<!-- source: internal/component/doctor/doctor.go -- runChecks reports a load failure as doctor-config-parse and returns -->

## Containers

A build with the `ze_container` tag has a `container` root. One `instance`
entry is one container that Ze itself runs from an OCI image. For the full
walkthrough, commands, states, doctor checks, metrics, and secret handling, see
[Containers](../containers/index.md):

```ze
container {
    instance web {
        image redis:7
        enabled false
    }
}
```

| Statement | Meaning |
|-----------|---------|
| `instance <name>` | One container. The name is 1 to 63 lowercase letters, digits and hyphens, and it neither starts nor ends with a hyphen |
| `image <reference>` | The image the container runs, mandatory. A short name is a repository on Docker Hub (one word is under `library`), a name with a registry host is taken as written, and `@sha256:` pins a digest. No tag means `latest`. A reference that cannot be completed is refused at the commit |
| `enabled` | Whether the container runs. The default is `true`. `false` keeps the container's statements and keeps it stopped |
| `restart <policy>` | Restart policy after exit: `never`, `on-failure` (default), or `always`. Automatic retries use exponential backoff (1s to 30s, reset after 60s running) and stop in `failed` after 5 consecutive failed starts |
| `log <mode>` | Output destination for sanitized stdout/stderr lines: `buffer` (default, 1 MiB in-memory ring buffer), `system` (buffer plus Ze's system log), or `none` (drain without keeping output) |
| `stop-timeout <seconds>` | Time between the stop signal and the kill, 1 to 30. The default is 10. A container still running then is killed, and `ze doctor` reports `doctor-container-stop-killed` |
| `stop-signal <signal>` | The signal a stop sends: `term`, `int`, `quit`, `hup`, `usr1` or `usr2`. Absent, the signal the image declares is sent, or `term` when it declares none |
| `memory <mebibytes>` | Hard memory limit with no swap, 64 to 1048576. The default is 512 |
| `shared-memory <mebibytes>` | Size of `/dev/shm` inside the container, 1 to 1048576. The default is 64. Counted with all `tmpfs` sizes against `memory` |
| `cpu <percent>` | Hard CPU bandwidth limit in percent of one core (`cpu.max` on a 100 ms period), 1 to 102400. The default is 100. Must not exceed 100 times the host's processors |
| `process-limit <count>` | Maximum processes and threads (`pids.max`), 1 to 32768. The default is 256 |
| `entrypoint <word>` | Ordered list of words replacing the image's entrypoint when non-empty |
| `argument <word>` | Ordered list of words replacing the image's default command when non-empty |
| `environment <name>` | Environment variable overriding the image value by name, with either `value <text>` or masked `secret <text>` |
| `hostname <name>` | Host name inside the container's UTS namespace; defaults to the instance name |
| `capability <name>` | Linux capability added to the default set (`chown`, `mknod`, `net-admin`, `net-bind-service`, `net-raw`, `setpcap`, `sys-admin`, `sys-nice`, `sys-rawio`, `sys-time`) |
| `capability-drop <name>` | Linux capability dropped from the default set (`all` clears the defaults before `capability` adds back) |
| `host-namespace <ns>` | Host namespace shared with the container: `network`, `pid`, or `cgroup` |
| `user <uid>` / `group <gid>` | Numeric user or group ID (0 to 65535) overriding the image user/group |
| `sysctl <name> { value <v> }` | Per-namespace kernel setting inside the container (`kernel.shm*`, `kernel.msg*`, `kernel.sem`, `kernel.hostname`, `kernel.domainname`, `fs.mqueue.*`, `net.*`) |
| `device <name>` | Host device grant (`host-path /dev/...`, optional `container-path /...`) created in the container and allowed by its cgroup v2 eBPF device filter |
| `tmpfs <name>` | Memory-backed mount (`destination /...`, `size <mebibytes>`) mounted `nosuid,nodev,noexec,mode=1777`; counted against `memory` |
| `volume <name>` | Persistent volume (`destination /...`, optional `size <mebibytes>` default 64, optional `read-only` default `false`) resolved by the image store |

An enabled container is accepted, and the daemon tries to start it once the
configuration is applied: the commit never waits for the start. On reload,
unchanged running containers keep running undisturbed, changed containers
restart, added containers start, and removed containers stop. Any enabled
container requires effective UID 0. A container runs an image the store holds.
`ze create container image reference <reference>` fetches one, and a container
whose image is not in the store yet waits for it and starts when the fetch ends.
A container keeps the digest of its first start: fetching the same tag again
does not change what it runs until `ze update container image name <name>`
runs. Declared `volume` entries are created under
`volumes/<instance>/<volume>/` (mode `0700`). Ze caps each volume at its `size`,
64 MiB by default, and the container's writable layer at `storage`, 256 MiB by
default. The caps need an ext4 data directory with project quotas enabled.
Without them the container still runs with no cap, and `ze doctor` reports
`doctor-container-storage-quota-unavailable`. The
networks and the published ports of a container are described in
`docs/architecture/container/network.md`.
<!-- source: internal/plugins/container/config.go -- parseImage -->
<!-- source: internal/plugins/container/imagestore/resolve.go -- Resolve, makeVolumeFolder -->
<!-- source: internal/plugins/container/supervise.go -- ImagePresent -->

Downloading an image requires an explicit `container registry <host>` entry
with `source-address` (`<ip>` or `auto`), including `docker.io` for short image
names. Ze contacts no registry that the configuration does not name; naming an
image in `container instance` contacts nobody, and containers whose images are
already stored keep running without a registry entry. Tab completion on
`container registry` offers `docker.io` with a comment:

```ze
container {
    registry docker.io {
        source-address auto
        mirror {
            address mirror.example.net
            port 5000
            source-address auto
        }
        authentication {
            username operator
            password hub-secret
        }
    }
    registry registry.lab.example:5000 {
        transport http
        source-address auto
    }
}
```

| Statement | Meaning |
|-----------|---------|
| `registry <host>` | Settings for one image registry. The name is the registry host, with its port when it has one, exactly as the image references write it. Docker Hub is `docker.io`, the registry a short name such as `redis` completes to (tab completion suggests `docker.io`). A name no reference can name is refused at the commit |
| `source-address <ip \| auto>` | Mandatory outbound source IP address or `auto` for requests to this registry (including bearer token and download redirects) |
| `transport <protocol>` | Protocol Ze speaks to the registry and to its mirror: `https` or `http`. The default is `https`. Over `https` the certificate is always checked |
| `trust-anchor <ca>` | Optional name of a `pki ca` entry (`ze:reference "pki-ca"`, 1 to 255 characters matching `[A-Za-z0-9._-]+`). Trusted exclusively in place of the system roots when verifying the registry's TLS certificate |
| `mirror` | Server Ze asks first; the registry is asked when it fails. `address` and `source-address` (`<ip>` or `auto`) are mandatory: `address` is an IP address or a host name in lower case, and a loopback address is accepted. `port` is 1 to 65535 and defaults to 443 whatever the transport. `path` starts with one slash, never two, holds no backslash, query, fragment or space, defaults to `/`, and is placed before the `/v2/` path of every request to the mirror. The mirror is asked from its own `source-address` with no credentials, and what it serves passes the same digest and size checks |
| `authentication` | Credentials Ze presents to the registry: `username` (1 to 255 characters) and `password` (1 to 4096 characters), both mandatory. They are sent to the registry or to the token service it names, never to the mirror. `show config` masks the password as `/* SECRET-DATA */` |
| `description <text>` | Free text shown with the registry, 1 to 255 characters |

A change to a registry entry applies to the next fetch; nothing is restarted
and a fetch in flight is not interrupted. The store-wide `store` container
caps the expanded bytes of any single fetched image:

| Statement | Meaning |
|-----------|---------|
| `store largest-image <mib>` | Maximum decompressed bytes applied for one image (`uint32` `1..65536` MiB, default `1024` MiB). The `size` of a volume and the `storage` of a container cap what a running container writes |

The `shell` container sets timeouts and concurrency caps for interactive shell
sessions and bounded command runs inside running containers. Changing these
values does not restart running containers or end open sessions:

| Statement | Type and range | Default | Meaning |
|-----------|----------------|---------|---------|
| `shell idle-timeout <seconds>` | `uint32` `30..86400` | `900` | Ends a shell session after this long with no input and no output. Must not exceed `absolute-timeout` |
| `shell absolute-timeout <seconds>` | `uint32` `60..86400` | `28800` | Ends a shell session after this total duration regardless of activity. Must be greater than or equal to `idle-timeout` |
| `shell session-limit <count>` | `uint8` `1..16` | `4` | Maximum concurrent shell sessions per container. The daemon also enforces a global cap of `16` open sessions across all containers |
<!-- source: internal/plugins/container/yang/ze-container-conf.yang -- list registry, leaf trust-anchor, container store, leaf largest-image, container shell, leaf idle-timeout, leaf absolute-timeout, leaf session-limit -->
<!-- source: internal/plugins/container/config.go -- shellIdleTimeoutSecondsDefault, shellAbsoluteTimeoutSecondsDefault, shellSessionLimitDefault, shellDaemonSessionCap -->
<!-- source: internal/plugins/container/imagestore/registry_list.go -- parseRegistrySections, resolveTrustAnchors, checkRegistryName, parseMirror, parseAuthentication, listedClientConfig -->
<!-- source: internal/plugins/container/imagestore/config_snapshot.go -- parseLargestImageMiB, largestImageBytes -->
<!-- source: internal/plugins/container/registry/client.go -- New, mirrorPrefix -->
<!-- test: internal/plugins/container/imagestore/registry_list_test.go TestRegistryListIsParsed, TestRegistryListRefusals, TestSchemaAcceptsRegistryEntry -->

When the daemon stops, it stops every container together: each gets its stop
signal, and each still running after its `stop-timeout` is killed. A daemon
that was killed leaves its containers running; the next start removes them
before it starts anything, and starts the configured containers again as new
processes.

When the configuration holds a container to run, the kernel must be built with
`CONFIG_CFS_BANDWIDTH`, which a container's hard CPU limit needs. On a kernel
without it the configuration is refused the same way, and `ze doctor` reports
`doctor-container-kernel-cpu-limit-unavailable`.
<!-- source: internal/plugins/container/yang/ze-container-conf.yang -- YANG schema -->
<!-- source: internal/plugins/container/config.go -- parseContainerSections, checkInstanceName -->
<!-- source: internal/plugins/container/supervise.go -- supervisor.apply, noImageStore -->
<!-- source: internal/plugins/container/kernelcap_linux.go -- containerKernelCapabilities, containerInUse -->

## Healthcheck

Service healthcheck probes monitor availability and control BGP route announcement via watchdog groups:

```ze
bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    healthcheck {
        probe dns {
            command "dig @127.0.0.1 example.com +short"
            group hc-dns
            interval 5
            rise 3
            fall 3
            withdraw-on-down false
            up-metric 100
            down-metric 1000
        }
    }
}
```

Each probe runs a shell command periodically. When the service is UP, routes in the watchdog group are announced with `up-metric` as MED. When DOWN, routes are either withdrawn (`withdraw-on-down true`) or re-announced with `down-metric` as MED (default). See [Healthcheck Guide](../bgp-healthcheck/index.md) for full configuration reference.
<!-- source: internal/component/bgp/plugins/healthcheck/yang/ze-healthcheck-conf.yang -- YANG schema -->

## Static Routes

Static routes reach the kernel or VPP. The plugin auto-loads when the config
contains a `static { }` block, at the top level, in a routing table or in a
[network instance](../static-routes/index.md#routes-in-a-network-instance). Routes are
grouped under named tables for policy-based routing support.

```ze
static {
    table default {
        route 0.0.0.0/0 {
            next {
                hop 10.0.0.1 { weight 3; }
                hop 10.0.0.2 { weight 1; }
            }
        }
        route 192.0.2.0/24 {
            blackhole { }
        }
    }
}
```

Named tables are defined under top-level `routing { table <name> { id <n>; static { ... } } }`
blocks mapping names to kernel table IDs and holding their static routes. Interface-only next-hops (no gateway) are supported for
point-to-point links. Multiple next-hops create an ECMP multipath route.
Weight controls traffic distribution (higher = more). BFD failover
removes a next-hop from the ECMP group on session DOWN and re-adds on UP.

See [Static Routes Guide](../static-routes/index.md) for named tables,
interface-only next-hops, mixed ECMP, BFD failover, blackhole/reject,
IPv6, and redistribute examples.
<!-- source: internal/plugins/static/yang/ze-static-conf.yang -- YANG schema -->
<!-- source: internal/plugins/static/register.go -- plugin registration -->

## Policy Routing

Policy-based routing steers traffic to alternate routing tables or
next-hops based on L3/L4 match criteria. Configured under `policy { route <name> { ... } }`.

See [Policy Routing Guide](../policy-routing/index.md) for configuration syntax,
match criteria, actions, reserved ranges, and CLI usage.
<!-- source: internal/plugins/policyroute/yang/ze-policyroute-conf.yang -- YANG schema -->
<!-- source: internal/plugins/policyroute/register.go -- plugin registration -->

## ExaBGP Migration

Use a Ze binary that includes `ze_exabgp`. Work in a private directory
with copies of the original files. Keep the original configuration
available for rollback. Start with a preview. It reports warnings and
process commands without printing the converted configuration.

```bash
ze exabgp migrate --dry-run exabgp.conf
```
<!-- source: feature-gates.txt -- ze_exabgp -->
<!-- source: internal/plugins/exabgp/main.go -- cmdMigrate -->
<!-- source: internal/plugins/exabgp/migration_bytes.go -- formatMigrationConfig -->

Resolve any conversion errors before you continue. Write the result to
a new file. Keep the diagnostics on standard error separate from the
configuration on standard output.

```bash
ze exabgp migrate exabgp.conf > migrated.conf
```
<!-- source: internal/plugins/exabgp/migration_bytes.go -- printMigrationFile, migrationConfigBytes, formatMigrationConfig -->

If you have an ExaBGP INI environment file, convert it separately and
merge the settings you need into `migrated.conf`. The `--env` option
prints its output even if you also pass `--dry-run`. See
[environment variables](../environment-variables/index.md).

```bash
ze exabgp migrate --env exabgp.env > migrated-env.conf
```
<!-- source: internal/plugins/exabgp/main.go -- cmdMigrate, cmdMigrateEnv -->
<!-- source: internal/plugins/exabgp/migration_bytes.go -- migrationEnvironmentBytes -->

Before applying the file, review the following settings.

| Check | What to expect |
|-------|----------------|
| Peers | Each neighbor becomes a peer. Check the local and remote addresses, AS numbers and router ID against the original. |
| Families | An omitted or empty family block selects every family registered in this binary. Restrict the list to the intended families and review each [prefix limit](../bgp-peering/index.md#prefix-limits-are-per-family). |
| Scripts | A process can become an external bus endpoint running `ze exabgp plugin`. Check the program path, permissions and event filters before starting it. |
| Route exchange | Review the [import and export policies](../bgp-peering/index.md#minimal-peer) for each EBGP peer. A session can establish without exchanging routes. |
<!-- source: internal/exabgp/migration/migrate.go -- MigrateFromExaBGPWithOptions, migrateProcesses -->
<!-- source: internal/exabgp/migration/migrate_family.go -- effectiveNeighborFamilies -->
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->

Validate the merged file. In an isolated lab with a test peer, start Ze
from the file if validation succeeds. Keep the lab separate from the
live ExaBGP sessions.

```bash
ze config validate migrated.conf && ze start ./migrated.conf
```
<!-- source: test/parse/cli-exabgp-migrate-md5-ip.ci -- converted peer validation -->
<!-- source: cmd/ze/ze_core_start.go -- cmdStart -->

In another terminal, [verify the session](../bgp-peering/index.md#verify-the-session).
Check the negotiated families, then compare the received and advertised
prefixes with the expected routes. If a script supplies routes, check
that the test peer receives an announcement and its withdrawal. Review
[ExaBGP compatibility](../../features/exabgp-compatibility/index.md) before
switching the live sessions.
<!-- source: internal/plugins/help/help_ai.go -- printRIBPipeline -->
<!-- source: test/plugin/exabgp-bridge-bare-form-reaches-the-wire.ci -- script announcements -->


## Related features

### PKI Store

- [Jump to PKI Store](https://ze-software.net/release/master/guides/configuration-model/#pki-certificate-store)
- [PKI Store overview and evidence](https://ze-software.net/release/master/features/#feature-pki-store)
- [Inspect certificates](https://ze-software.net/release/master/guides/command-reference/#show-pki)
- [Choose a TLS certificate](https://ze-software.net/release/master/guides/configuration-model/#tls-certificates-from-the-pki-store)
- [Build an IPsec tunnel](https://ze-software.net/release/master/guides/ipsec/)


### Interface Management

- [Jump to Interface Management](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration)
- [Interface Management overview and evidence](https://ze-software.net/release/master/features/#feature-interfaces)
- [Aggregate links](https://ze-software.net/release/master/guides/configuration-model/#bond-interfaces-link-aggregation-and-lacp)
- [Advertise IPv6 prefixes](https://ze-software.net/release/master/guides/configuration-model/#ipv6-router-advertisements)
- [Interface types](https://ze-software.net/release/master/features/interfaces/)


### Kernel Tunables

- [Jump to Kernel Tunables](https://ze-software.net/release/master/guides/configuration-model/#sysctl-configuration)
- [Kernel Tunables overview and evidence](https://ze-software.net/release/master/features/#feature-kernel-tunables)
- [Connection tracking](https://ze-software.net/release/master/guides/configuration-model/#connection-tracking-conntrack)
- [Check before startup](https://ze-software.net/release/master/guides/system-readiness/#offline-ze-doctor)


### YANG Configuration

- [YANG Configuration overview and evidence](https://ze-software.net/release/master/features/#feature-yang-configuration)
- [Edit configuration](https://ze-software.net/release/master/guides/config-editor/)
- [Reload configuration](https://ze-software.net/release/master/guides/config-reload/)
- [Confirm a commit](https://ze-software.net/release/master/guides/config-editor/#commit-confirmed)
- [Configuration commands](https://ze-software.net/release/master/guides/command-reference/#ze-config)
- [Migrate from VyOS](https://ze-software.net/release/master/guides/migrating-from-vyos/)


### Router DNS Resolver

- [Jump to Router DNS Resolver](https://ze-software.net/release/master/guides/configuration-model/#dns-name-servers)
- [Router DNS Resolver overview and evidence](https://ze-software.net/release/master/features/#feature-dns-resolver)
- [Inspect the DNS cache](https://ze-software.net/release/master/guides/command-reference/#show-dns-cache-list-record)
- [Provide LAN DNS](https://ze-software.net/release/master/guides/dns-resolver/)
- [Select a source address](https://ze-software.net/release/master/guides/configuration-model/#outbound-source-address)
- [DNS resolution in Ze](https://ze-software.net/release/master/features/dns-resolver/)


### ExaBGP Compatibility

- [Jump to ExaBGP Compatibility](https://ze-software.net/release/master/guides/configuration-model/#exabgp-migration)
- [ExaBGP Compatibility overview and evidence](https://ze-software.net/release/master/features/#feature-exabgp)
- [Establish a session](https://ze-software.net/release/master/guides/bgp-peering/)
- [Configure plugins](https://ze-software.net/release/master/guides/plugins/)
- [Environment settings](https://ze-software.net/release/master/guides/environment-variables/)
- [Compatibility limits](https://ze-software.net/release/master/features/exabgp-compatibility/)


### GeoDNS

- [Jump to GeoDNS](https://ze-software.net/release/master/guides/configuration-model/#serve-different-dns-answers-by-client-address)
- [GeoDNS overview and evidence](https://ze-software.net/release/master/features/#feature-geodns)
- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/)


### DHCP Server

- [Jump to DHCP Server](https://ze-software.net/release/master/guides/configuration-model/#dhcp-server)
- [DHCP Server overview and evidence](https://ze-software.net/release/master/features/#feature-dhcp)


### Service Listeners

- [Jump to Service Listeners](https://ze-software.net/release/master/guides/configuration-model/#named-listeners)
- [Service Listeners overview and evidence](https://ze-software.net/release/master/features/#feature-listeners)
- [Check listener exposure](https://ze-software.net/release/master/guides/authentication/#remote-management-listener-guard)


### Route Installation

- [Jump to Route Installation](https://ze-software.net/release/master/guides/configuration-model/#fib-programming)
- [Route Installation overview and evidence](https://ze-software.net/release/master/features/#feature-fib)
- [Inspect the system RIB](https://ze-software.net/release/master/guides/cli/#system-rib-commands)
- [Apply route policy](https://ze-software.net/release/master/guides/route-policy/)
- [Add a static route](https://ze-software.net/release/master/guides/static-routes/)


### BGP Event Capture

- [Jump to BGP Event Capture](https://ze-software.net/release/master/guides/configuration-model/#protocol-event-capture)
- [BGP Event Capture overview and evidence](https://ze-software.net/release/master/features/#feature-events)
- [Narrow a trace](https://ze-software.net/release/master/guides/debugging-tools/#5-granular-debug-runtime)
- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session)


### Address Groups

- [Jump to Address Groups](https://ze-software.net/release/master/guides/configuration-model/#address-groups)
- [Address Groups overview and evidence](https://ze-software.net/release/master/features/#feature-address-groups)
- [Apply firewall rules](https://ze-software.net/release/master/guides/firewall/)
- [Registry data](https://ze-software.net/release/master/guides/configuration-model/#rir-delegation-sources)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
