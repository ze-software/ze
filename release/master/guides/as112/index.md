# AS112

Ze's `as112` plugin runs an AS112 anycast DNS node: an authoritative sink for misdirected RFC 1918 and link-local reverse-DNS queries (RFC 7534), plus the EMPTY.AS112.ARPA DNAME-redirection sink (RFC 7535). It answers on four fixed anycast host addresses, so the plugin config never needs an operator-supplied service IP.
<!-- source: internal/plugins/as112/register.go -- as112 registration -->

## Quick Start

```ze
service {
    as112 {
        enabled true
        hostname "node1.example.net"
    }
}
```

For a local-use mirror restricted to known client ranges with an explicit
denial for one source, reference a `policy address-group` in `allow-from` and
exclude hosts in `deny-from` (loopback and the four anycast addresses remain
always admitted for `request as112 healthcheck`):

```ze
policy {
    address-group lan {
        cidr [ 192.0.2.0/24 2001:db8:1::/64 ]
    }
    address-group blocked {
        cidr [ 192.0.2.66 ]
    }
}
service {
    as112 {
        enabled true
        hostname "node1.example.net"
        allow-from [ @lan ]
        deny-from [ @blocked ]
    }
}
```
<!-- source: internal/plugins/as112/yang/ze-as112-conf.yang -- uses policy:source-access -->
<!-- source: internal/plugins/as112/source_access.go -- buildAS112Access -->

This is the full config for the DNS node. The four canonical addresses (192.175.48.1, 192.31.196.1, 2620:4f:8000::1, 2001:4:112::1) are Go constants, registered against the interface address-ownership registry and bound on `lo` automatically, so they are not typed into config.

`as112` must run as an **internal** in-daemon plugin (the default auto-load path, or an explicit `bus { endpoint as112 { internal as112; } }`). It must not run as `process separate;` or as an `external` endpoint (`bus { endpoint as112 { external { ... } } }`). The address-ownership registration is a same-process call into the `iface` engine; as a forked subprocess, it would register against its own copy of that state and never reach the kernel. `as112` refuses to start and logs an error if it detects it is not running in-process.

## Configuration Reference

All leaves go under `service { as112 { ... } }`.

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `enabled` | boolean | false | Enable the AS112 anycast DNS node. |
| `address-family` | enumeration | `both` | `both`, `ipv4-only`, or `ipv6-only`. Restricts the service to one address family (RFC 7534 §3.4 / RFC 7535 §3.1 single-stack option). |
| `hostname` | string (0-63) | (empty) | Node-identification string surfaced in HOSTNAME.AS112.NET/ARPA TXT answers, so operators can tell which anycast instance answered a query. Empty omits the TXT string. |
| `facility` | string (0-100) | (empty) | Facility/site name surfaced alongside `location` in the HOSTNAME TXT answer. |
| `location` | string (0-100) | (empty) | City/country surfaced alongside `facility`. |
| `allow-from` | leaf-list (`address-member`) | (absent = answer all unless denied) | Optional client-source allow list (`policy:source-access`): bare hosts, canonical CIDR prefixes, `@group` references to `policy address-group`, or lone `none`. When set, only admitted sources are answered; refused queries are silently dropped (HTTP 403 on DoH). The longest matching prefix across `allow-from` and `deny-from` wins, and a tie denies access. Loopback and the node's own four anycast addresses are always admitted, so `request as112 healthcheck` is never blocked. Setting this makes the node non-public, which is correct for a local-use mirror and wrong for a globally-reachable AS112 contributor. |
| `deny-from` | leaf-list (`address-member`) | (absent = deny none) | Optional client-source deny list (`policy:source-access`): bare hosts, canonical CIDR prefixes, `@group` references to `policy address-group`, or lone `none`. Refused queries are silently dropped (HTTP 403 on DoH). A more specific `allow-from` prefix wins, and a tie denies access. Loopback and the node's own four anycast addresses are always admitted, even under `deny-from [ 0.0.0.0/0 ::/0 ]`. |
| `asn` | asn (1-4294967295) | 112 | Origin AS the covering prefixes carry when redistributed into BGP (`import as112`). Defaults to the well-known AS112 number 112, since the source models an AS112 virtual router. Set an operator or RFC 6996 private ASN to originate under a coordinated or local-use AS. Ignored unless `import as112` is configured. |
| `community` | leaf-list (string) | (empty) | Optional BGP communities on the redistributed covering prefixes. Accepts AA:NN and well-known names (`no-export`, `nopeer`; RFC 1997/3765), the values RFC 7534 §3.4 recommends for restricting AS112 route propagation. Ignored unless `import as112` is configured. |
| `watchdog` | boolean | true | Health-gate the BGP announcement on DNS serving state (RFC 7534 §3.3). true (default) announces only while the node is serving and withdraws on serving loss, `enabled false`, or shutdown; false announces as soon as enabled and imported. Ignored unless `import as112` is configured. |
<!-- source: internal/plugins/as112/yang/ze-as112-conf.yang -- YANG leaves -->

The combined `hostname`+`facility`+`location` TXT payload is bounded so the assembled HOSTNAME.AS112.* response always fits 512 octets with TC=0, even at every field's maximum length (RFC 7534 §3.5).

`allow-from` and `deny-from` (using the shared `policy:source-access` grouping, see [Service source access lists](../source-access-lists/index.md)) are the recommended way to restrict a local-use mirror to known client ranges. Set them directly in `service { as112 { ... } }` rather than hand-authoring `firewall` section rules matching UDP/TCP port 53 across all four anycast addresses (two per family). Keeping access control in the plugin avoids splitting one policy decision across two subsystems, and the loopback/on-box carve-out is never blocked, which a hand-authored firewall rule would have to replicate correctly.

The on-box carve-out recognises both loopback (`127.0.0.0/8`, `::1/128`) and the node's own four anycast addresses as always-admitted sources. The healthcheck probe deliberately queries the real anycast address rather than loopback; see [BGP Integration](#bgp-integration-conditional-origination). Unlike loopback, the anycast addresses are ordinary public IPs that a remote sender could forge as a UDP source, so a query claiming to originate from the node's own address bypasses `allow-from` and `deny-from`. This does not enable data exfiltration because replies go to the real address rather than the spoofed one, but `allow-from` and `deny-from` should not be the only access control against a source willing to spoof the node's own addresses.

## Answer Policy

Every AS112 zone holds its records at the apex and nothing below it (RFC 7534
§3.5), so where the query name sits decides the response code.

| Query | RCODE | AA | Authority section |
|-------|-------|----|-------------------|
| Opcode other than a standard query (inverse query, server status, notify, update) | 4 Not Implemented (RFC 1035 §6.4) | set | empty |
| Name under no served zone | 5 Refused (RFC 1035 §4.1.1) | clear | empty |
| Name inside a served zone, below its apex | 3 Name Error (RFC 1035 §4.1.1) | set | zone SOA |
| Zone apex, query type the zone holds no record for | 0 No Error, empty Answer | set | zone SOA |

Sinking the reverse-DNS query for a private address is exactly the statement
that the name does not exist, which is what RFC 7534 §3.5 has these empty zones
make. A Refused reply carries no authority, because the node holds no zone for
that namespace. The SOA in the Authority section is what RFC 2308 §3 requires so
a resolver can cache the negative answer for the 1W the SOA MINIMUM field gives
it, which is the point of an AS112 node.

The non-query opcode is refused before any zone lookup, so an opcode ze does not
serve costs one header.
<!-- source: internal/plugins/as112/zones.go -- answerQuestions -->
<!-- source: internal/core/dnsserver/handler.go -- Authoritative, shapeAuthoritative -->

### Reply shape and size

The shared authoritative harness owns the reply shape for as112 and geodns
alike. Recursion is never advertised (RA clear), the reserved Z field and the AD
bit go out zero (RFC 1035 §4.1.1, RFC 4035 §3.1.6), and no answer path can
change them.

A reply on a datagram transport is bounded and gets TC when it is shortened. The
bound is 512 octets (RFC 1035 §2.3.4) or the larger reassembly buffer the
requestor advertised in an OPT record (RFC 6891 §6.2.3). An advertisement below
512 does not lower the bound. A reply on TCP, DoT or DoH is written whole and
never carries TC: RFC 1035 §4.2.1 bounds UDP only, and §4.2.2 puts no length
ceiling on a stream.
<!-- source: internal/core/dnsserver/handler.go -- send, udpReplyLimit, isDatagram -->

## CLI Commands

| Command | Description |
|---------|-------------|
| `show as112` | Node status: enabled, address-family, hostname/facility/location, `allow-from` and `deny-from` member counts, source refusal counts (`refused-denied`, `refused-not-allowed`), served zone count, current SOA serial, and the address-registry's health (`address-registry-ok`; when false, `address-registry-error`/`address-registry-error-at` explain the most recent failure to apply the anycast addresses to a kernel interface). |
| `request as112 healthcheck [target <ip>]` | One-shot authoritative query against an anycast service address (or the given target; defaults to the address-family-appropriate loopback). Exit 0 when the expected AS112 answer comes back. This is the tool a healthcheck probe or monitoring script calls, since `dig` is not on the gokrazy appliance and `ze resolve dns` cannot target a specific server. |
<!-- source: internal/plugins/as112/health.go -- handleAS112Health -->
<!-- source: internal/plugins/as112/show.go -- handleShowAS112 -->

## BGP Integration (Conditional Origination)

AS112 covering prefixes (the /24s and /48s per RFC 7534 §3.4 / RFC 7535 §3.1, NOT the /32,/128 host addresses bound on `lo`) can be originated into BGP two ways. Both preserve the layering rule: `as112` never reads `bgp {}` config and BGP hardcodes no AS112 knowledge.

| Path | When to use | Origin-AS / community control | Health gate |
|------|-------------|-------------------------------|-------------|
| **Redistribute** | Use when the same ASN, community, and service-state gate should apply to every BGP peer. One `import as112` line plus source-level `asn`/`community` in the `as112` block. | Source-level (`asn`, `community` leaves), identical on every peer. | Process serving-state (`watchdog` leaf, default true): announce while the DNS node serves. |
| **Hand-authored** | Use when per-peer origin-AS/community, dedicated peer-group policy, or end-to-end anycast-path liveness matters. | Per-peer, per-`update`-block (`as-path`, `community`, `replace-as`). | `healthcheck` probe gating a `watchdog` `update` block, which can probe the real anycast path as well as loopback. |

### Redistribute origination (same settings for every peer)

Model the AS112 node as a virtual router with its own ASN and let the four covering prefixes enter the BGP RIB like `static`/`connected` redistribution, triggered by one `import as112` line. The routes are announced only while the DNS node is serving (`watchdog` default true, RFC 7534 §3.3) and withdrawn on serving loss, `enabled false`, or shutdown.

```ze
service {
    as112 {
        enabled true
        asn 112              # origin AS on the wire (default 112); an operator/private ASN overrides
        community [ nopeer ] # optional; RFC 7534 §3.4 propagation restriction (RFC 1997/3765)
        # watchdog true      # default: announce only while serving
    }
}
redistribute {
    destination bgp {
        import as112         # the trigger; without this line nothing is announced
    }
}
bgp {
    # ordinary peer/group config. The covering prefixes are announced to all BGP
    # peers (including a peer that establishes later). Use egress community/prefix
    # filters, or the hand-authored path below, for per-peer scope.
}
```

To an iBGP peer the AS_PATH is `[asn]` (e.g. `[112]`); to an eBGP peer the local AS is prepended, giving `[localAS, asn]`. `ze doctor` warns (`doctor-as112-redistribute-origin-uncoordinated`) when `asn 112` reaches an eBGP session to a public ASN, an uncoordinated global AS112 origin (RFC 7534 §3.2/§5): coordinate first, restrict with an egress filter, or set a private/operator `asn`.

Choose the hand-authored path when these redistribute limits matter: the covering prefixes go to *all* BGP peers because the redistribute block has no dedicated peer-group restriction, the same `asn`/`community` applies to every peer, and the `watchdog` gate checks process serving state rather than the full anycast path.
<!-- source: internal/plugins/as112/redistribute.go -- as112 redistribute producer -->
<!-- source: internal/component/bgp/redistribute/consumer.go -- origin-ASN/community wire emission -->

### Hand-authored origination (per-peer settings)

The `healthcheck` probe plus `watchdog`-controlled `update` block remains available for per-peer origin-AS/community, dedicated peer-group policy, or anycast-path liveness. No AS112-specific BGP code exists; it composes existing mechanisms (see `docs/guide/healthcheck.md`).

### Worked example

These two dedicated peers share a watchdog. The probe checks the IPv4 service
address, so its result controls both families. Use separate probes and watchdog
groups if you need independent IPv6 checks. Configure the [probe credentials](#probe-credentials)
before you start Ze and replace the example interface addresses with your own.
The SSH listener is local to the router.
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- environment ssh server -->
<!-- source: internal/component/bgp/plugins/watchdog/pool.go -- AnnouncePool, withdrawPool -->

Both peers reject imports. Ze adds the local AS before it checks the export
policy for these locally originated routes. The policy therefore matches the
four covering prefixes with a single AS in the path. The IPv4 peer uses AS 65000.
The IPv6 peer uses AS 112 with `replace-as`. Coordinate with other AS112
operators before advertising the service globally (RFC 7534 Sections 3.2 and 5).
<!-- source: internal/component/bgp/plugins/filter_prefix/yang/ze-filter-prefix.yang -- exact prefix-list entries -->
<!-- source: internal/component/bgp/plugins/filter_aspath/condition.go -- compileBGPCondition -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- session asn local-options -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- announceASPathASNs -->
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- secondaryPrependAS -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateGated -->

```ze
environment {
    ssh {
        enabled true
        server local {
            ip 127.0.0.1
            port 2222
        }
    }
}

policy {
    prefix-list AS112-PREFIXES {
        entry direct-v4 { prefix 192.175.48.0/24; }
        entry dname-v4 { prefix 192.31.196.0/24; }
        entry direct-v6 { prefix 2620:4f:8000::/48; }
        entry dname-v6 { prefix 2001:4:112::/48; }
    }
    as-path-list AS112-LOCAL {
        entry "^(65000|112)$"
    }
    statement AS112-OUT {
        rule local-service {
            when {
                prefix-list AS112-PREFIXES
                as-path AS112-LOCAL
            }
            action accept
        }
    }
}

service {
    as112 {
        enabled true
    }
}

bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    filter {
        import {
            final deny
        }
        export {
            filters [ AS112-OUT ]
            final deny
        }
    }

    healthcheck {
        probe as112-anycast {
            command "ze cli -c \"request as112 healthcheck target 192.175.48.1\""
            group as112-anycast
            interval 10
            rise 2
            fall 2
            withdraw-on-down true
        }
    }

    peer as112-ix-peer {
        connection {
            local { ip 192.0.2.1; }
            remote { ip 192.0.2.2; }
        }
        session {
            asn {
                remote 65001
            }
            family ipv4/unicast {
                mode enable
                prefix { maximum 10; }
            }
        }
        update {
            attribute {
                origin igp
                next-hop self
                # RFC 7534's recommended community for routes sent to
                # bilateral peers is NOPEER; NO_EXPORT is the other common
                # choice for a local-use mirror. Pick one.
                community [ nopeer ]
            }
            nlri {
                # Announce the covering prefixes, not the host addresses.
                ipv4/unicast add 192.175.48.0/24
                ipv4/unicast add 192.31.196.0/24
            }
            watchdog {
                name as112-anycast
                # Keep the routes withdrawn until the probe succeeds.
                withdraw true
            }
        }
    }

    peer as112-bilateral-peer {
        connection {
            local { ip 2001:db8::1; }
            remote { ip 2001:db8::2; }
        }
        session {
            asn {
                local 112
                local-options [ replace-as ]
                remote 65002
            }
            family ipv6/unicast {
                mode enable
                prefix { maximum 10; }
            }
        }
        update {
            attribute {
                origin igp
                next-hop self
                community [ nopeer ]
            }
            nlri {
                ipv6/unicast add 2620:4f:8000::/48
                ipv6/unicast add 2001:4:112::/48
            }
            watchdog {
                name as112-anycast
                withdraw true
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- router-id, peer, session family, update -->
<!-- source: internal/component/bgp/plugins/watchdog/config.go -- collectWatchdogRoutes -->
<!-- source: internal/plugins/as112/health.go -- handleAS112Health -->

The probe queries an anycast address because a loopback query could succeed
even when the service address is unavailable. Keep `withdraw true` on both
updates. Without it the routes can go out as soon as a session comes up,
before the first successful probe. `ze doctor` reports this omission as
`doctor-as112-watchdog-missing-withdraw`. It also reports
`doctor-as112-global-origin-uncoordinated` for AS 112 with `replace-as`
and a public remote AS.
<!-- source: internal/component/bgp/plugins/watchdog/config.go -- collectWatchdogRoutes -->
<!-- source: internal/component/doctor/checks_as112_coordination.go -- checkAS112WatchdogWithdraw, checkAS112GlobalOriginCoordination -->

### Probe credentials

The healthcheck probe's `command` is a plain shell command (`/bin/sh -c "..."`), executed as a child of the `ze` daemon process and inheriting its environment. For `ze cli -c "request as112 healthcheck target ..."` to authenticate back into the same daemon over SSH:

1. Start the daemon with `ZE_CONFIG_DIR` and `ZE_SSH_PASSWORD` (or the super-admin credential of your choice) set in its own environment.
2. Ensure `environment { ssh { enabled true; ... } }` is configured, and a `bgp { ... }` block is present (SSH command dispatch for a healthcheck probe requires the BGP-wired executor path; a bare `ssh {}`-only config with no `bgp {}` block routes through a different, standalone SSH path that does not carry this wiring).
3. Run `ze init` once against that same `ZE_CONFIG_DIR` after the daemon starts, so the client-side credential lookup succeeds on the probe's first tick.

### Shared watchdog groups

A single watchdog group name can be referenced by `update` blocks under multiple distinct peer-groups at the same time. Announce/withdraw state is shared, so sending AS112 routes to two peer-groups needs one `healthcheck` probe and one `group` name, not one per peer-group.

## RFC Compliance Mapping

Every SHOULD/MUST from RFC 7534 (AS112 Nameserver Operations) and RFC 7535 (AS112 Redirection Using DNAME) this feature touches, with an explicit verdict.

| # | Source | Requirement | Verdict |
|---|--------|-------------|---------|
| 1 | RFC 7534 §3.5 | MUST answer authoritatively for each delegated zone | Met. SOA parameters (refresh 1W, retry 1M, expire 1W, min-TTL 1W) and canonical NS/MNAME names are RFC-pinned and tested |
| 2 | RFC 7534 §3.5 | MUST NOT include records beyond SOA/NS in Direct Delegation zones | Met |
| 3 | RFC 7534 §3.5 | MUST NOT host the site's own RFC 1918 records on the AS112 nameserver | Met by design: the plugin only ever serves the fixed static empty-zone data |
| 4 | RFC 7534 §3.3 | SHOULD support cloned loopback / multiple loopback addresses | Met (existing `iface` capability) |
| 5 | RFC 7534 §3.3 | SHOULD dedicate the host to AS112 purpose | **Not met.** Not software-enforceable; deployment recommendation only |
| 6 | RFC 7534 §3.3 | SHOULD order startup: loopback to DNS to routing | Met, conditional on two things: (a) the `update` block includes the `watchdog` `withdraw` marker so the route starts withdrawn (its absence defaults to *announced*); (b) the healthcheck probe queries an anycast service address, not loopback |
| 7 | RFC 7534 §3.3 | SHOULD NOT advertise the service prefix while addresses are unconfigured or DNS is not running | Met (healthcheck → watchdog), same two conditions as #6 |
| 8 | RFC 7534 §3.4 | SHOULD restrict outbound advertisement to a prefix filter permitting only the service prefixes + an AS_PATH filter matching only locally-originated routes | The worked example checks both the exact prefixes and the AS path. Apply both checks to each export policy for the service. |
| 9 | RFC 7534 §3.5 | SHOULD run authoritative-only (recursion disabled) | Met by design |
| 10 | RFC 7534 §3.5 | SHOULD keep HOSTNAME.AS112.{NET,ARPA} TXT answers within 512 octets without EDNS0 | Met. The assembled UDP response (all TXT strings + NS + SOA) is boundary-tested, not any single field in isolation |
| 11 | RFC 7534 §4.1 | SHOULD monitor the node as a production service | Met (Prometheus metrics + `show as112`) |
| 12 | RFC 7534 §4.2 | SHOULD withdraw the service prefix before planned downtime | Met (manual `watchdog withdraw`, or automatic via healthcheck) |
| 13 | RFC 7534 §4.3 | SHOULD measure usage for trend/anomaly tracking | Met (Prometheus counters) |
| 14 | RFC 7534 §3.2/§5 | SHOULD notify the local community before installing; coordinate with other AS112 operators for globally-reachable nodes | **Not met.** Not software-enforceable; process/organisational step |
| 15 | RFC 7534 §3.4 | MAY configure only the relevant address family for single-stack nodes | Met. `address-family` toggle |
| 16 | RFC 7535 §6 | MUST NOT require DNAME support on the AS112 node itself | Met. The plugin only answers EMPTY.AS112.ARPA directly, never processes a DNAME |
| 17 | RFC 7535 §3.1 | SHOULD configure 192.31.196.1/2001:4:112::1 and announce covering routes, and host EMPTY.AS112.ARPA | Met |
| 18 | RFC 7535 §3.1 | SHOULD configure only the relevant address for single-stack nodes | Met. Same toggle as #15 |
| 19 | RFC 7535 §4 | SHOULD leave existing Direct Delegation delegation/continuity unchanged | N/A for local-use deployment (routes never reach the global anycast cloud unless the operator explicitly applies the AS112-origin override on a publicly-peered group, which is then their own coordination responsibility) |

Items #5 and #14 are deployment/process recommendations about how the operator runs and announces the service to the human AS112 community, which Ze cannot verify or enforce in software. They are recorded here, not silently dropped, and repeated below.

## Known Limitations

- NSID (RFC 5001) is not implemented; the `hostname` TXT mechanism is the v1 node-identification approach.
- Only one address per service per family (4 total); BLACKHOLE-1/2 secondary IANA addresses are out of scope.
- Requires in-process deployment because it depends on the iface address-ownership registry's Go-level API, not available to out-of-process/forked plugins.
- `allow-from` and `deny-from` drop refused queries silently on cleartext DNS and DoT (no REFUSED response; HTTP 403 on DoH). Loopback and the node's own four anycast addresses are always admitted, so source access lists cannot block `request as112 healthcheck`.
- There is no turnkey `as112 { bgp { ... } }` config block. The plugin originates its covering prefixes only through the redistribute path (`redistribute { destination bgp { import as112 } }`), with one origin AS and community set for every peer; per-peer settings need the hand-authored `healthcheck`/`update` composition from the worked example above.
<!-- source: internal/plugins/as112/redistribute.go -- registerAS112Sources -->
- `import as112` works in the top-level `redistribute` block only. The covering prefixes are routes of the default instance, so Ze refuses the rule in a [network instance](../redistribution/index.md#rules-in-a-network-instance).
<!-- source: internal/component/config/loader_redistribute.go -- refuseSource -->
- Two RFC 7534 SHOULDs cannot be enforced in software (RFC Compliance Mapping #5 and #14 above): dedicating the host to AS112 purpose, and community notification before installing a globally-reachable node. These are deployment/process responsibilities, documented here rather than coded.


## Related tasks

- [Establish a session](https://ze-software.net/release/master/guides/bgp-peering/) — Set the peer addresses, AS numbers and families.
- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session) — Inspect the peer state after configuration.
- [Announce healthy services](https://ze-software.net/release/master/guides/bgp-healthcheck/) — Withdraw a route when a service check fails.
- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/) — Allow or deny connections by source address.


## Feature overview

- [AS112 Anycast DNS](https://ze-software.net/release/master/features/#feature-as112) — Answer queries for special-use reverse DNS zones at an anycast node.


## Implementation evidence

- [AS112 Anycast DNS](https://ze-software.net/release/master/reference/feature-status/#feature-as112-anycast-dns) — Check support, known limits and tests.
- [Authoritative DNS Answer Policy](https://ze-software.net/release/master/reference/feature-status/#feature-authoritative-dns-answer-policy) — This status and test coverage apply to the whole feature.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
