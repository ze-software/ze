# Routing and control plane

## Routing and control plane matrix

<!-- comparison:routing -->

<!-- source: internal/plugins/static/yang/ze-static-conf.yang -- list route -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container multipath -->
<!-- source: internal/plugins/ospf/register.go -- registerOSPF -->
<!-- source: internal/plugins/isis/register.go -- registerISIS -->
<!-- source: internal/plugins/ldp/register.go -- runLDPEngine -->
<!-- source: internal/plugins/rsvpte/engine.go -- newEngine -->
<!-- source: internal/component/bfd/yang/ze-bfd-conf.yang -- container bfd -->
<!-- source: internal/plugins/vrrp/yang/ze-vrrp-conf.yang -- container vrrp -->
<!-- source: internal/plugins/policyroute/yang/ze-policyroute-conf.yang -- list route -->
<!-- source: internal/component/config/redistribute/yang/ze-redistribute-conf.yang -- list destination -->

## Evidence appendix: routing and control plane

<details>
<summary>Show evidence tables and source citations</summary>

### Feature inventory

<!-- comparison:routing-evidence -->

<!-- source: internal/core/family/registry.go -- newEmptyState -->
<!-- source: internal/plugins/policyroute/translate.go -- translatePolicy -->
<!-- source: internal/plugins/policyroute/rules_linux.go -- applyIPRules -->
<!-- source: internal/plugins/redistribute/instance_import.go -- leakManager.applyBatch, leakManager.reconcile -->
<!-- source: internal/component/bgp/plugins/rib/rib_leak.go -- ribPlugin.projectLeakChange, RIBManager.applyLeakToTarget -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_pe.go -- l3vpnPEController -->
<!-- source: internal/component/sysrib/nhresolver.go -- unmapNextHop, ResolveWithTransport -->

### Gaps and unclear items

- The [Ze plugin inventory](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/plugin/all/all.go#L86-L133) and [optional plugins](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/plugin/registry/gated_plugins_gen.go#L8-L88) include no RIP, RIPng, EIGRP, Babel, OpenFabric or OLSR speaker. A protocol name in route output can identify a route installed by another program.
- The [Ze family registry](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/core/family/registry.go#L127-L130) includes BGP multicast NLRI. Ze does not include a PIM, PIM6, IGMP or MSDP routing plugin.
- Ze EVPN and VXLAN: the EVPN NLRI plugin and point-to-point VXLAN tunnel interfaces are present. Code that programs VXLAN from EVPN routes was not found.
- Ze routing protocols in a VRF and cross-VRF route leaking: IS-IS, OSPF, unicast BGP (`ipv4/unicast` and `ipv6/unicast`), cross-instance route leaking (`import { from <instance> }` and static `next-table`), and L3VPN PE (`route-distinguisher` and `route-target` over `ipv4/mpls-vpn`, `ipv6/mpls-vpn`, and MPLS `[transport, vpn]` label stacking across CE BGP and non-BGP VRFs) run inside network instances alongside connected and static routes. EVPN/FlowSpec inside a VRF and L3VPN inter-AS Option A/B/C ASBR paths are not present yet.
- The [VyOS traffic engineering template](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/frr/zebra.traffic_engineering.frr.j2#L10-L34) sets link attributes in Zebra. Its [routing daemon configuration](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/frr/daemons.frr.tmpl#L17-L42) has no RSVP signalling process.
- VyOS EIGRP: the CLI schema is present ([interface-definitions/protocols_eigrp.xml.in](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions/protocols_eigrp.xml.in)), but the build removes the generated EIGRP templates ([Makefile](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/Makefile), T2472 and T2773).
- VyOS policy routing: present in local `vyos-1x` source via `policy route`/`policy route6`, nftables policy rendering, and `ip rule` fwmark table steering.
- freeRtr route server: source-visible per-neighbor `route-server-client` mode ([src/org/freertr/rtr/rtrBgpParam.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrBgpParam.java)) and a dedicated `peerServr`→`routeServerClient` peer type ([src/org/freertr/rtr/rtrBgpUtil.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrBgpUtil.java)), distinct from route-reflector-client. Both route-reflector and route-server are Present.
- freeRtr IS-IS L1/L2 route leaking: Present via the `inter-level` command "advertise inter-level routes" ([src/org/freertr/rtr/rtrIsis.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrIsis.java)) with `interLevels` handling ([src/org/freertr/rtr/rtrIsisLevel.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrIsisLevel.java)) and RFC 2966 up/down-bit processing in LSP parse ([src/org/freertr/rtr/rtrIsis.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrIsis.java)); the [cfg/rout-isis017.tst](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/cfg/rout-isis017.tst) inter-level test corroborates it.
- freeRtr graceful restart is a capability exchange: it clears the routes learned from a neighbour when the session closes. BGP defaults show graceful restart and long-lived graceful ([src/org/freertr/cfg/cfgRtr.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgRtr.java)), and the capability encode with restart/long-lived timers is source-visible ([src/org/freertr/rtr/rtrBgpSpeak.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrBgpSpeak.java)).

</details>
