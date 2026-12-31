# LAN DNS Resolver

## Meta

| Field | Value |
|-------|-------|
| Name | LAN DNS Resolver |
| Page | docs/guide/dns-resolver.md |
| Kind | protocol |
| Subsystem | services |
| Scope | partial |
| Scope gaps | forwarding only: no recursion from the root (spec-dns-resolver-recursion), no DNSSEC validation (spec-dns-resolver-dnssec-validation), no DoT or DoH listener, no EDNS0 Client Subnet option (RFC 7871) sent or relayed upstream |
| Level | experimental |
| Components | internal/plugins/dnsresolver |
| Real-path tests | test/plugin/dns-resolver-config-refused.ci, test/plugin/dns-resolver-listener-conflict.ci, test/plugin/dns-resolver-forward.ci, test/plugin/dns-resolver-acl-refused.ci, test/plugin/dns-resolver-deny-from.ci, test/plugin/dns-resolver-timeout.ci, test/plugin/dns-resolver-timeout-recovers.ci, test/plugin/dns-resolver-failover.ci, test/plugin/dns-resolver-show.ci, test/reload/dns-resolver-reload.ci, test/plugin/dns-resolver-forward-default.ci, test/plugin/dns-resolver-forward-dhcpv4-default.ci, test/plugin/dns-resolver-forward-received.ci, test/pppoe/dns-resolver-forward-ppp-lease.ci |
| Interop | bgp/dns-resolver-forward-unbound, bgp/dns-resolver-dhcp-lan, l2tp/dns-resolver-l2tp-subscriber |
| RFCs | rfc1035, rfc2181, rfc4035 |
| Docs | docs/guide/dns-resolver.md, docs/architecture/dns/lan-resolver.md |
| Doc review | 2026-12-31: `forwardDefault`, `forwardRefusals`, the two doctor codes, the commands and the metric names match the description, and the design page follows the source access lists. Earlier, 2026-11-28: `forwardDefault` and `forwardRefusals` govern configured and learned upstream sources. `resolver.forward` and `resolver.absorb` handle upstream replies and cache admission as described in the LAN resolver guide. |
| Defect review | 2026-11-27: `spec-dropped-error-4-system-plugins` closed 2026-11-27 (annotated `probeBindable` post-bind `Close()` calls); 2026-11-09: `spec-home-cpe-23b-dns-source-consumers` closed 2026-11-09 |

## Description

Caching LAN DNS resolver (`service dns-resolver`) for the hosts behind Ze. It answers recursive queries on the listener addresses the operator names (UDP and TCP, wildcard addresses refused), only from sources admitted by `allow-from` and `deny-from`, and resolves by forwarding, with failover, TCP retry on truncation and RFC 5452 reply matching, to the upstreams its `forward dns-source` list selects. In that list `configured` is the ordered `forward server` list and `received` the resolvers Ze learned from DHCPv4, DHCPv6, IPCP and RA RDNSS, narrowed by `received-interface`; two sources combine `first-usable` or `merge`, and `self` and `radius` are refused. With no list written it asks `forward server` when one is set, else the learned resolvers, and it follows each lease change without rebinding its listeners or emptying its caches. Answer and negative caches with TTL caps, trust ranking and bailiwick checks; bounds on outstanding resolutions, per-client rate and per-query work. `show dns resolver`, `clear dns resolver cache all`, its selection in `show system dns`, two `ze doctor` checks of its own and the `doctor-dns-source-*` warnings over its list, and `ze_dns_resolver_*` metrics. It does not recurse from the root and does not validate DNSSEC. <!-- source: internal/plugins/dnsresolver/register.go -- dnsresolver registration --> <!-- source: internal/plugins/dnsresolver/resolve.go -- resolver.forward, resolver.absorb --> <!-- source: internal/plugins/dnsresolver/config.go -- forwardDefault, forwardRefusals, parseForwardSources --> <!-- source: internal/plugins/dnsresolver/state.go -- forwardUpstreams, resolver.relearn --> <!-- source: internal/component/config/system/doctor_dns_source.go -- doctor-dns-source warnings -->
