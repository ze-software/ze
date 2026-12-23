# Interoperability Testing

<!-- source: internal/le/interoplab/bgp/run.go -- native interop runner -->
<!-- source: internal/le/interoplab/lab.go -- scenario lifecycle -->

Ze ships a Docker-based interoperability test suite that verifies protocol correctness
against real third-party BGP implementations. Tests are not mocks -- they launch actual
daemon instances in containers and exchange real BGP messages.

| Feature | Description |
|---------|-------------|
| Target daemons | FRR, BIRD, GoBGP, Teraplane (tested); freeRtr for OSPFv3 Segment Routing labels (`ospfv3-sr-labels-freertr`) and for the RSVP-TE suite (`test/interop-rsvpte/`); rustbgpd, RustyBGP (Dockerfiles ready); dnsmasq as a DHCPv4 server for Ze's DHCP client (`dhcpv4-renew-nak-dnsmasq`, `dhcpv4-rebind-two-servers-dnsmasq`, `dhcpv4-ntp-servers-late-dnsmasq`); Kea (`kea-dhcp6`) as a DHCPv6 server for Ze's DHCPv6 client (`dhcpv6-client-renew-kea`) |
| Scenario count | {{ze:interop.suites.interop}} shared-suite scenarios covering BGP, other routing protocols and network services; {{ze:interop.protocols.bgp}} have BGP as their primary area |
| Runner | `./le test integration interop` (all) or `INTEROP_SCENARIO=<name> ./le test integration interop` (single) |
| Container images | Customizable via env vars (e.g., `FRR_IMAGE=quay.io/frrouting/frr:10.3`) |
<!-- source: internal/le/site/facts/sitefacts.go -- countInterop, interopProtocol -->
<!-- source: internal/le/interoplab/bgp/run.go -- native interop runner -->

## Scenarios

The table below is a representative subset covering the core BGP protocol and
extensions. The shared suite has {{ze:interop.suites.interop}} scenarios, including
RPKI, BMP, IS-IS, OSPF/OSPFv3 and network-service cases. Across all
{{ze:interop.suite_count}} lab suites, the inventory has {{ze:interop.scenarios_display}}
scenarios covering routing, VPNs, access and multi-node topologies. Each scenario
is counted once by its primary protocol or test area.
<!-- source: internal/le/site/facts/sitefacts.go -- countInterop, interopProtocol -->

| # | Scenario | Target |
|---|----------|--------|
| 01 | eBGP IPv4 | FRR |
| 02 | eBGP IPv4 | BIRD |
| 03 | iBGP | FRR |
| 04 | 4-byte ASN | FRR |
| 05 | Routes from | FRR |
| 06 | Routes from | BIRD |
| 07 | Routes to | FRR |
| 08 | Triangle topology | multi |
| 09 | Route withdrawal | FRR |
| 10 | IPv6 eBGP | FRR |
| 11 | Add-Path | FRR |
| 12 | Route Refresh | FRR |
| 13 | Graceful Restart | FRR |
| 14 | Route Server | FRR |
| 15 | Standard communities | FRR |
| 16 | Extended communities | FRR |
| 17 | MD5 authentication | FRR |
| 18 | eBGP | GoBGP |
| 19 | Routes | GoBGP |
| 20 | BGP Roles | FRR |
| 21 | BGP Roles | GoBGP |
| 22 | EVPN | FRR |
| 23 | VPN | FRR |
| 24 | FlowSpec | FRR |
| 25 | IPv6 eBGP | BIRD |
| 26 | IPv6 eBGP | GoBGP |
| 27 | Multihop eBGP | FRR |
| 28 | EVPN | GoBGP |
| 29 | VPN | GoBGP |
| 30 | FlowSpec | GoBGP |
| 31 | Multihop eBGP | BIRD |
| 32 | Multihop eBGP | GoBGP |
| 33 | BFD failover | FRR |
| 34 | ECMP | FRR + GoBGP |
| 35 | SRv6 VPNv6 | FRR |
| 36 | Remove private AS | FRR |
| 37 | Remove private AS via AS4_PATH | FRR + BIRD |

The scenario counts on this page are scenarios written, not scenarios that passed
in a recent run. The topology, RSVP-TE and RADIUS subscriber suites have no
scheduled run in GitHub Actions, so they run only when somebody starts them.

Other projects also test against other implementations. GoBGP's
[scenario tests](https://github.com/osrg/gobgp/tree/master/test/scenario_test)
run it against Quagga, BIRD, ExaBGP and YABGP.
