# Network services and operations

## Network services and operations matrix

<!-- comparison:services -->

<!-- source: internal/plugins/dhcpserver/yang/ze-dhcp-server-conf.yang -- container dhcp-server -->
<!-- source: internal/plugins/dnsresolver/resolve.go -- resolver.forward -->
<!-- source: internal/plugins/geodns/yang/ze-geodns-conf.yang -- container geodns -->
<!-- source: internal/plugins/ntp/ntp.go -- doSync -->
<!-- source: internal/plugins/tftpserver/yang/ze-tftp-server-conf.yang -- container tftp-server -->
<!-- source: internal/core/slogutil/syslog.go -- newSyslogHandler -->
<!-- source: internal/plugins/flowexport/yang/ze-flowexport-conf.yang -- container flow-export -->
<!-- source: cmd/ze/hub/service_lg.go -- buildLGService -->

## Evidence appendix: network services and operations

<details>
<summary>Show evidence tables and source citations</summary>

### Feature inventory

<!-- comparison:services-evidence -->

<!-- source: internal/component/l2tp/ppp/ipv6_service.go -- handleDHCPv6 -->
<!-- source: internal/plugins/iface/dhcp/dhcp_v4_linux.go -- runV4 -->
<!-- source: internal/plugins/iface/dhcp/dhcp_v6_linux.go -- runV6 -->
<!-- source: internal/plugins/dnsresolver/yang/ze-dns-resolver-conf.yang -- container dns-resolver -->
<!-- source: cmd/ze/hub/service_rest.go -- restBuildImpl -->
<!-- source: internal/component/traceroute/yang/ze-traceroute-cmd.yang -- container traceroute -->

### Gaps and unclear items

- Ze DHCPv6 server: not available. The source holds a DHCPv6-PD server for PPP/L2TP sessions, but the [address pool](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/l2tp/plugins/pool/register.go#L301) refuses IPv6, so no session reaches it. General `service dhcpv6-server` was not found in inspected Ze sources.
- The [Ze plugin inventory](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/plugin/all/all.go#L86-L133) and [optional plugins](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/plugin/registry/gated_plugins_gen.go#L8-L88) include no SNMP agent, LLDP agent, PTP service, forward proxy or application load balancer. The [management portal](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/cmd/ze/hub/service_web.go#L729-L760) does not gate network access. The [clock service](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/ntp/register.go#L69-L82) is an NTP client.
- Ze DNS resolver: it forwards only. Recursion from the root and DNSSEC validation were not found.
- VyOS captive portal: DHCP and router advertisements can announce a portal address. VyOS has no portal page and enforces nothing.
- VyOS can forward client subnets. Its [local zone template](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/dns-forwarding/recursor.zone.conf.j2#L1-L6) uses the same records for all locations. The [authenticated API](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/services/api/rest/routers.py#L852-L871) supports route queries. [hyperglass](https://github.com/thatmattlove/hyperglass#features) and [Looking Glass](https://github.com/gmazoyer/looking-glass/blob/main/docs/configuration.md) support VyOS as separate applications. VyOS bundles no viewer: its HTTPS service forwards a [fixed list of API paths](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/https/nginx.default.j2#L57-L76) and its [package dependencies](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L49-L401) name none.
- VyOS traffic generation: an iperf bandwidth generator exists (`execute bandwidth-test initiate`), but no generic packet-crafting generator.
- freeRtr exports and collects [NetFlow version 9](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/pack/packNetflow.java). We found neither sFlow nor IPFIX.
- freeRtr includes a [web looking glass](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/readme.md#L67) for [IPv4](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/lookingglass/det4.tcl#L6) and [IPv6](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/lookingglass/det6.tcl#L6). A login on the [built-in HTTP server](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servHttpHost.java#L843-L849) authorizes that web request only, so it is not a captive portal. The [archive command](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/user/userFlash.java#L298) packages a directory the operator chooses. No built-in command gathers a support archive.
- The freeRtr [NAT path](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/ip/ipFwd.java#L2186-L2238) updates [addresses and ports](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/tab/tabNatTraN.java#L236-L243) and rewrites [packet headers](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/tab/tabListing.java#L440-L467). It does not change the payload, so there are no application helpers.

</details>
