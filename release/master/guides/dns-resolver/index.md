# LAN DNS Resolver

Ze's `dnsresolver` plugin is a caching DNS resolver for the hosts behind Ze.
It answers recursive queries from the LAN and subscriber prefixes you name, on
the addresses you name, and it resolves a name by forwarding the query to the
upstream resolvers you name. Hosts learn its address from DHCPv4 option 6, the
router advertisement RDNSS option or IPCP.

<!-- source: internal/plugins/dnsresolver/register.go -- dnsresolver registration -->
<!-- source: internal/plugins/dnsresolver/yang/ze-dns-resolver-conf.yang -- service dns-resolver -->

## What it does not do

| Not done | Consequence |
|----------|-------------|
| Full recursion from the root | `mode forward` is the only mode: without a `forward server` the resolver has nowhere to resolve |
| DNSSEC validation | the resolver asks upstream with DO clear, clears AD on every reply it builds, and adds no DNSSEC records the client did not ask for. A query signed with TSIG, or a TKEY query, is forwarded and answered unchanged |
| DNS over TLS or HTTPS | the listeners serve plain UDP and TCP only |

<!-- source: internal/plugins/dnsresolver/config.go -- parseConfig mode -->
<!-- source: internal/plugins/dnsresolver/forward.go -- upstreamQuery -->
<!-- source: internal/plugins/dnsresolver/server.go -- resolverServer.reconcile -->

This resolver is not the resolver Ze uses for its own lookups
(`system { name-server }`, [DNS Resolver](../../features/dns-resolver/index.md)). The
two share no configuration and no cache.

## Quick start

```ze
service {
	dns-resolver {
		enabled true
		listener lan {
			ip 192.168.1.1
		}
		listener loopback {
			ip 127.0.0.1
		}
		allow-from [ 192.168.1.0/24 127.0.0.0/8 ]
		forward {
			server 192.0.2.53 {
				source-address auto
			}
			server 198.51.100.53 {
				port 53
				source-address 192.168.1.1
			}
		}
	}
}
```

To share a client range across services and block one compromised host inside
it, reference a `policy address-group` in `allow-from` and list the excluded
host in `deny-from`:

```ze
policy {
	address-group lan {
		cidr [ 192.168.1.0/24 2001:db8:1::/64 ]
	}
}
service {
	dns-resolver {
		enabled true
		listener lan { ip 192.168.1.1 }
		allow-from [ @lan ]
		deny-from [ 192.168.1.66 ]
		forward {
			server 192.0.2.53 {
				source-address listener
			}
		}
	}
}
```
<!-- source: internal/plugins/dnsresolver/yang/ze-dns-resolver-conf.yang -- uses policy:source-access -->
<!-- source: internal/plugins/dnsresolver/source_access.go -- buildResolverAccess -->

`ze config validate` accepts this config. Each listener binds UDP and TCP on
port 53 of its address. The address does not have to be up yet: on Linux the
resolver listens on it before the host holds it, and answers once it does, so
a listener on an L2TP pool gateway works before the first subscriber connects.
A host in 192.168.1.0/24 that asks 192.168.1.1 gets an
answer from the cache, or from 192.0.2.53, or from 198.51.100.53 when the first
server does not answer.

<!-- source: internal/plugins/dnsresolver/config.go -- parseListener, parseForward -->
<!-- source: internal/plugins/dnsresolver/server.go -- newResolverServer -->

## Configuration reference

All leaves are under `service { dns-resolver { ... } }`.

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `enabled` | boolean | false | Binds the listeners and answers queries. true needs at least one `listener`, an `allow-from` list containing at least one address before `deny-from` applies, and either a `forward server` or a `forward dns-source` that can take learned servers (the default can). |
| `listener <name> ip` | IP address | (none) | A LAN or loopback address to answer on. A wildcard (0.0.0.0, ::, or its IPv4-mapped form ::ffff:0:0) is refused, because the resolver would also answer on the WAN side. |
| `listener <name> port` | port | 53 | The port to answer on, UDP and TCP. 0 is refused. 853 is refused, because the resolver answers cleartext DNS and RFC 7858 Section 3.1 reserves 853 for DNS over TLS. <!-- source: internal/plugins/dnsresolver/config.go -- parseListener --> |
| `allow-from` | address list | (none) | Clients that can query the resolver. See [Service source access lists](../source-access-lists/index.md). |
| `deny-from` | address list | (none) | Clients to refuse. The longest match across both lists wins. A tie denies access. |
| `mode` | enumeration | `forward` | `forward` is the only value. |
| `forward server <ip>` | IP address | (none) | One upstream resolver, at most 8. They are tried in the order you write them. |
| `forward server <ip> port` | port | 53 | The upstream's port. 0 is refused. 853 is refused, because Ze forwards cleartext DNS and RFC 7858 Section 3.1 forbids sending it to the DNS over TLS port. <!-- source: internal/plugins/dnsresolver/config.go -- parseUpstream --> |
| `forward server <ip> network-instance` | string | `default` | Network instance whose VRF device dials forwarded UDP and TCP queries to this upstream (`SO_BINDTODEVICE` without falling back to `default`). Determines which instance owns `source-address` and scopes `source-address listener` / `source-listener` matching to listeners in that same instance. <!-- source: internal/plugins/dnsresolver/forward.go -- exchangeInDevice, exchangeWireInDevice --> |
| `forward server <ip> source-address` | IP address, `auto`, or `listener` | (none; required unless `source-listener` is set) | Outbound source address for queries to this upstream: an explicit IPv4 or IPv6 address of the same family in this entry's `network-instance`, `auto` to let the OS choose, or `listener` to reuse this resolver's single non-wildcard `listener` binding address of the target family in the same `network-instance`. Unspecified addresses (`0.0.0.0`, `::`, `::0`, `::ffff:0:0`) are refused. <!-- source: internal/plugins/dnsresolver/register_interface_use.go -- dnsResolverListenerSourceSpec --> <!-- source: internal/component/config/source_address.go -- ResolveListenerSourceInInstance --> |
| `forward server <ip> source-listener` | listener name | (none; mutually exclusive with `source-address`) | Name of a declared `service dns-resolver listener` entry in the same `network-instance` whose non-wildcard binding address of the target family is reused as the outbound source address. Use this when more than one non-wildcard listener matches `source-address listener`. <!-- source: internal/plugins/dnsresolver/config.go -- parseUpstream --> |
| `forward dns-source source` | leaf-list: `configured`, `received` | `configured`, `received` | Where the upstreams come from, in fall-through order. `configured` is `forward server`; `received` is every resolver Ze learned by DHCPv4, DHCPv6, IPCP or RA in the default instance, asked on port 53. Ze does not use a server learned on an interface of a named [network instance](../network-instances/index.md): write a `forward server` for it. `self` and `radius` are refused: the resolver cannot be its own upstream, and it is not a subscriber. |
| `forward dns-source mode` | `first-usable` or `merge` | `first-usable` (default list only) | Needed once `source` names two classes. |
| `forward dns-source received-interface` | leaf-list of interfaces | (all) | Takes `received` only from these interfaces, in this order. An interface of a named network instance is refused. |
| `cache size` | uint32, 0-10000000 | 100000 | The most entries the answer cache holds, and the most the negative cache holds. Each cache also uses at most 2 KiB of memory for each entry of this number, so large answers leave room for fewer. 0 disables caching. |
| `cache max-ttl` | seconds | 86400 | The longest time a positive answer stays cached. |
| `cache max-negative-ttl` | seconds | 3600 | The longest time an NXDOMAIN or no-data answer stays cached. |
| `timeout` | seconds, 1-60 | 10 | The longest one resolution may take, every upstream included. After it the client gets SERVFAIL. |
| `limit outstanding` | 1-65535 | 2048 | The most resolutions in progress at once. A query that needs one more is dropped with no reply. |
| `limit per-client-rate` | queries per second | 0 | The most queries per second one source address is answered. Over it queries are dropped, one in ten still answered. 0 sets no limit. |

<!-- source: internal/plugins/dnsresolver/yang/ze-dns-resolver-conf.yang -- YANG leaves -->
<!-- source: internal/plugins/dnsresolver/config.go -- parseConfig, parseBounds, checkEnabled -->

A commit or `ze config validate` refuses a config that the resolver cannot run
safely, and names the fix:

| Refused | Why |
|---------|-----|
| a wildcard listener address | the resolver would answer on every address of the host, the WAN side included |
| `enabled true` with no listener | it would answer on no address |
| `enabled true` with no `allow-from` or with an allow list that matches nobody | it would refuse every client; answering every source would make Ze an open resolver |
| `enabled true` with no `forward server` and a `forward dns-source` that names no `received` | it would have nowhere to resolve |
| `forward server` with neither `source-address` nor `source-listener`, both set, unspecified (`0.0.0.0`, `::`), family mismatch, wrong-instance `source-address` or `source-listener`, ambiguous/zero `listener` match, or dangling `source-listener` | Ze refuses to choose an outbound source address silently, cross network instances, or bind a wildcard listener address |
| `forward dns-source` naming two sources with no `mode` | Ze cannot tell whether the second is a backup or an addition |
| `forward dns-source source self` or `radius` | the resolver would forward to itself, or to a subscriber's servers |
| `timeout 0`, `limit outstanding 0` | every query would get SERVFAIL, or be dropped |

<!-- source: internal/plugins/dnsresolver/config.go -- parseListener, checkEnabled, parseBounds -->

With no `forward dns-source` written, the resolver uses its `forward server`
entries when any are set, and the resolvers Ze learned on the WAN when none
are: this pass-through default is new, since a resolver with no `forward
server` used to have no upstream. Write `forward dns-source source
configured` to keep it that way.

A disabled resolver may be staged incomplete. A listener port that another
service already uses is refused by the config's cross-service listener check.

## How a query is answered

| Query | Answer |
|-------|--------|
| from a source the access lists refuse | REFUSED, unless a check named below the table decides it first |
| from a source over `limit per-client-rate` | no reply |
| with more or less than one question | FORMERR, whatever RD is |
| with RD clear | REFUSED, also for a cached name |
| with more than one OPT RR | FORMERR |
| an EDNS version other than 0 | BADVERS |
| an opcode other than QUERY | Not Implemented |
| cached | the cached records, TTLs aged |
| not cached | forwarded upstream; the answer is cached and returned |
| no upstream answers in time, or the work budget runs out | SERVFAIL, not cached |

<!-- source: internal/plugins/dnsresolver/server.go -- resolver.answer -->
<!-- source: internal/core/dnsserver/recursive.go -- Recursive -->

Three checks run before the source check and the client rate limit: more than one
OPT RR, an EDNS version other than 0, and an opcode other than QUERY. A query
that fails one of them gets FORMERR, BADVERS or Not Implemented from any
source. That reply is never larger than the query, and the query is never
forwarded.

A query with more than 16 questions, more than one answer record, more than
one authority record, or more than two additional records is refused by the
DNS library before the resolver sees it. That FORMERR is not built by the
resolver: it has no question and no OPT, its RA bit is the query's own (clear
for an ordinary query), and the resolver's metrics do not count it.

<!-- source: internal/core/dnsserver/recursive.go -- Recursive, RecursiveAccept -->

Every reply the resolver builds has RA set and AA and AD clear, and copies the
query's CD bit. An upstream that does not answer in its share of the timeout,
that fails, or that answers with an RCODE other than NOERROR or NXDOMAIN is passed over for the
next one. An upstream that did not answer is asked again once every other
upstream has been tried, at most every 2 seconds, until the timeout ends, so a
single lost query to a single upstream is still answered. A truncated upstream
reply is asked again over TCP. A reply that does
not match the query (identifier, name, class and type) is ignored. The details
are in [the LAN resolver design](https://github.com/ze-software/ze/blob/main/docs/architecture/dns/lan-resolver.md).

<!-- source: internal/plugins/dnsresolver/resolve.go -- resolver.forward -->
<!-- source: internal/plugins/dnsresolver/forward.go -- exchange, replyMatches -->

A reload that changes only the source lists, their address groups, `forward`, `cache`, `timeout` or
`limit` keeps the listeners bound and keeps the cache. The next query uses the
new values.

<!-- source: internal/plugins/dnsresolver/config_tx.go -- resolverInstaller.install -->

## Show and clear

```
ze show dns resolver                   # Config in force, cache sizes and hit rate, counters
ze clear dns resolver cache all        # Empty the answer and the negative cache
```

`show dns resolver` reports `enabled`, `mode`, `listeners` (each with its
`state`: `udp` and `tcp`, each `up`, `down`, or `unknown` until the listener
has been bound once), the member counts of `allow-from` and `deny-from`, `upstreams`, `timeout-seconds`, the limits, `outstanding`, the
cache bounds and entry counts, `cache-hits`, `cache-misses`,
`cache-hit-rate`, `queries`, `coalesced`, `refused-acl`, `refused-rd-clear`,
`rate-limited`, `dropped`, and `upstream-queries` by result. With the plugin
not running it reports `running false`.

Each group counts as one list member. The `refused-acl` total includes
`refused-denied` for a winning deny prefix and `refused-not-allowed` for a
source without an allow match.

<!-- source: internal/plugins/dnsresolver/show.go -- resolver.show -->
<!-- source: internal/plugins/dnsresolver/source_access.go -- buildResolverAccess -->

`clear dns resolver cache all` reports how many entries it removed from each
cache and keeps the counters. `clear dns resolver cache` alone does nothing:
it exits 1 and lists `all`, the word you must type.

<!-- source: internal/plugins/dnsresolver/show.go -- resolver.show, handleClearDNSResolverCache -->
<!-- source: internal/plugins/dnsresolver/yang/ze-dns-resolver-cmd.yang -- show and clear command tree -->

## Doctor

`ze doctor` runs two checks for an enabled resolver:

| Code | Means | Fix |
|------|-------|-----|
| `doctor-dns-resolver-port-unavailable` | the system refuses to let ze bind a listener: a port below 1024 needs `CAP_NET_BIND_SERVICE` or root | run ze with that capability, or set the listener port to 1024 or above |
| `doctor-dns-resolver-upstream-unreachable` | no usable `forward server` answered a probe query; each server tried is named with its error | check the `forward server` addresses and the route and firewall to each upstream |
| `doctor-service-not-started` | a `forward server` entry lacks a usable `source-address` or `source-listener`, so no probe was sent and the entry is kept uncontacted | `set service dns-resolver forward server <ip> source-address auto` |

A port that another program holds is reported by the general listener check,
`doctor-listen-unavailable`. A listen address that is not on the host yet is
not a finding: the resolver binds it anyway, so a listener on a PPP pool
gateway is ready before the first subscriber connects. Both checks probe such
an address the way the resolver binds it, so a port another program holds, or
a port below 1024 without the capability, is still reported for it.

<!-- source: internal/plugins/dnsresolver/doctor.go -- listenerDiagnostics, upstreamDiagnostics, probeBindable -->

## Metrics

The `ze_dns_resolver_*` series count queries by transport and RCODE,
refusals by reason, rate-limited and dropped queries, cache hits and entries,
resolutions in progress and upstream exchanges by result.
`ze_dns_resolver_listener_up` is 1 while a listener socket is bound, by protocol
and address with port. The list is in
[Plugin Metrics](../../developers/plugins/metrics/index.md#full-inventory).

<!-- source: internal/plugins/dnsresolver/metrics.go -- buildMetrics -->
<!-- source: internal/plugins/dnsresolver/listener_state.go -- listenerStates.change, listenerStates.show -->


## Related tasks

- [Choose DNS servers](https://ze-software.net/release/master/guides/configuration-model/#dns-name-servers) — Control which resolvers Ze queries.
- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/) — Allow or deny connections by source address.
- [Inspect the DNS cache](https://ze-software.net/release/master/guides/command-reference/#show-dns-cache-list-record) — Look up a cached name and its expiry.


## Feature overview

- [LAN DNS Resolver](https://ze-software.net/release/master/features/#feature-lan-dns) — Provide a caching DNS service for devices behind the router.


## Implementation evidence

- [LAN DNS Resolver](https://ze-software.net/release/master/reference/feature-status/#feature-lan-dns-resolver) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
