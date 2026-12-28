# Interfaces, L2, L3 and dataplane

## Interfaces, L2, L3, and dataplane matrix

<!-- comparison:interfaces -->

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- list bridge, list bond, list veth, list wireguard, list pppoe-client, leaf mtu -->
<!-- source: internal/component/iface/tunnel.go -- TunnelKind -->
<!-- source: internal/plugins/iface/netlink/tunnel_linux.go -- buildTunnelLink -->
<!-- source: internal/plugins/iface/netlink/bond_linux.go -- CreateBond -->
<!-- source: internal/plugins/fib/p4/backend.go -- newBackend -->
<!-- source: internal/plugins/container/network/attach.go -- participant -->

## Evidence appendix: interfaces, L2, L3, and dataplane

<details>
<summary>Show evidence tables and source citations</summary>

### Architecture summary

| Project | Interface & dataplane architecture | Representative source files |
|---|---|---|
| Ze | Typed Go interface backend abstraction. The `iface` component parses configuration into typed entries, then dispatches lifecycle, addressing, routes, link state, tunnels, VLANs, bridge operations, MAC, MTU, and route queries through the active `Backend`. `kernel` is the default backend, `vpp` is also registered, and `OnConfigure` loads the configured backend. Some interface leaves and kinds are still explicitly Linux/kernel-gated, including DHCP client, veth, bridge STP, tunnel sub-options, WireGuard `fwmark`, XFRM, and PPPoE, so Ze is narrower than VyOS/freeRtr in appliance breadth, but its interface control plane is not kernel-only. VPP works, but the first release does not support it. VXLAN is a `tunnel` encapsulation (`buildVxlan`). Bonding/LACP (`interface bond`) works on both kernel (`CreateBond`, `enslaveBondMembers`, proven on `7.3.0-ze` in QEMU) and VPP (`BondEthernet` + `lacp_plugin.so`, post-release, proven on VPP v26.06). | [internal/plugins/iface/netlink/tunnel_linux.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/iface/netlink/tunnel_linux.go), [internal/plugins/iface/netlink/bond_linux.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/iface/netlink/bond_linux.go), [internal/plugins/iface/vpp/bond.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/iface/vpp/bond.go), [internal/component/iface/config_bond_apply.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/iface/config_bond_apply.go), [internal/component/iface/backend.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/iface/backend.go), [internal/component/iface/register.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/iface/register.go), [internal/plugins/iface/netlink/register.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/iface/netlink/register.go), [internal/plugins/iface/vpp/register.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/iface/vpp/register.go), [internal/plugins/iface/vpp/ifacevpp.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/iface/vpp/ifacevpp.go) |
| <span class="concept-software">VyOS</span> | Schema-first around interface-definitions XML and Python `conf_mode` owners. Feature breadth is high in the inspected source: many discrete interface kinds are first-class CLI nodes, with includes for common addressing, DHCP, VRF, MTU, IPv6 ND, mirror, VLAN, QoS, and containers. VPP has parallel interface definitions for selected kinds. | [interface-definitions/interfaces_\*.xml.in](https://github.com/vyos/vyos-1x/tree/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions), [interface-definitions/include/interface/vif-s.xml.i](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions/include/interface/vif-s.xml.i) |
| <span class="concept-software">freeRtr</span> | Centralizes a very large router-native interface model in [cfgIfc.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgIfc.java) and related configuration classes, with broad protocol handlers and custom dataplane backends. It exposes many interface and tunnel functions through `cfgIfc` commands, VPDN types, service daemons, and native/P4/XDP dataplane code. It is broad and router-specific, but feature evidence often lives in large Java configuration classes rather than small per-feature files. | [src/org/freertr/cfg/cfgIfc.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgIfc.java), [src/org/freertr/cfg/cfgVpdn.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgVpdn.java), [src/org/freertr/cfg/cfgInit.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgInit.java), [misc/native/p4emu_\*.h](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/native), [misc/native/p4xdp_\*.c](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/native) |
<!-- source: internal/component/iface/backend.go -- Backend, RegisterBackend, LoadBackend -->
<!-- source: internal/component/iface/config.go -- ifaceConfig, parseTunnelEntry -->

### IPv6 customer edge router

The [Ze PPPoE client](../../../guides/pppoe/#pppoe-client-ipv6) negotiates IPv6CP
and learns the default route from Router Advertisements. Its DHCPv6 client
requests a prefix. Ze assigns a /64 from that prefix to a LAN interface and
advertises the /64, a route to the whole delegated prefix and the DNS servers.
When the uplink loses its default route, Ze advertises a router lifetime of zero.

Ze meets only part of RFC 7084. It can forward traffic before prefix delegation
finishes. It lacks a LAN DHCPv6 server, the DNS Search List option, handling for
unique local addresses and the required ICMPv6 response to an invalidated
source prefix. Router Advertisement flags do not start DHCPv6 automatically.
On a point-to-point uplink, Ze sends a packet for an unused address in the
link's own subnet back to the provider instead of rejecting it with an ICMPv6
error.
<!-- source: docs/architecture/linux-limitations.md -- LL-IPV6-POINT-TO-POINT-RETURN, RFC7084-4.1-1, RFC7084-4.1-2 -->
<!-- source: internal/component/l2tp/pppoeclient/ipv6cp_client.go -- receiveNak, applyIPv6CP -->
<!-- source: internal/component/iface/delegated_prefix.go -- deriveDelegatedAddress -->
<!-- source: internal/plugins/iface/ra/advertiser.go -- build, routerLifetime, urgent -->
<!-- source: internal/plugins/iface/ra/sender_linux.go -- Router Advertisement send loop -->
<!-- source: standards/rfc/short/rfc7084.md -- RFC7084-4.1-3, RFC7084-4.3-10, RFC7084-4.3-11, RFC7084-4.3-12, RFC7084-4.3-2, RFC7084-4.3-3, RFC7084-4.2-15, RFC7084-4.2-22, RFC7084-4.3-14 -->

The [VyOS PPPoE example](https://docs.vyos.io/en/rolling/configuration/interfaces/pppoe.html)
requests a /56 and advertises a /64 on the LAN. The
[freeRtr feature report](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.ftr)
lists PPPoE client and SLAAC tests separately. Those results leave prefix
delegation over PPPoE and subsequent LAN advertisements unconfirmed.

</details>
