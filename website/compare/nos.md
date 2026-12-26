# Open Source Network OS comparison

A source-backed comparison of Ze, VyOS, and freeRtr as router operating systems rather than only BGP implementations.

> **AI-generated comparison.** We apologise for any inaccuracies. We welcome reports of errors or misrepresentations and will correct confirmed mistakes. Please include the affected claim and a source if you have one. [Report a correction on GitHub](https://github.com/ze-software/ze/issues).

Start with [routing](#routing-and-control-plane-matrix),
[interfaces](#interfaces-l2-l3-and-dataplane-matrix) or
[security](#firewall-security-vpn-and-aaa-matrix).

<div class="compare-tools" data-compare-filter>
  <label class="compare-field">Find in this page
    <input type="search" data-compare-search autocomplete="off" placeholder="protocol, VPN, RPKI, DHCP, commit, QEMU..." />
  </label>
  <label class="compare-field">Section
    <select data-compare-section>
      <option value="">All sections</option>
    </select>
  </label>
  <p class="compare-status" data-compare-status aria-live="polite"></p>
</div>

<!-- comparison:review --> The snapshots vary in age. A later release
may add or change a feature. We reviewed sources and documentation without
running the routers for this comparison.

<details>
<summary>Source snapshots and scope of the comparison</summary>

| Project | Source snapshot | What we checked |
| --- | --- | --- |
| Ze | [3451913435](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/) · 21 December 2026 | Configuration, protocol implementations and appliance tools |
| VyOS | [vyos-1x db29bdc8](https://github.com/vyos/vyos-1x/tree/db29bdc899e4b4c27569d3c5705839b924393fe6/) · 17 October 2026 and [vyos-build 92fd6f15](https://github.com/vyos/vyos-build/tree/92fd6f152629c8f0708c56c7de5529dbb8af80dd) | Commands, templates, services and image builds |
| freeRtr | [ceb9f05b](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/) · 25 March 2026 | Router classes, configuration, image recipes and test cases |

For VyOS, a configuration entry shows what operators can request. The
[BGP schema](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions/protocols_bgp.xml.in) and
[FRR template](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/frr/bgpd.frr.j2) describe the settings. The [package recipe](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/frr/package.toml#L12-L20) selects [FRR 9d7b378b80fe](https://github.com/FRRouting/frr/blob/9d7b378b80fed4e5f8cb9107a3c806e367379383/bgpd/bgp_open.c#L1759-L1799).
The FRR findings here apply to that source revision. We did not examine the packages in a running image.
The [BGP comparison](../bgp/) examines FRR 10.7.1 separately. Links to
the VyOS rolling manual describe the online documentation at review time.

</details>

## Status legend

**Yes** means the documentation or implementation shows the named operation. **Partial** identifies a limited implementation.
**No** applies to the operation, version and scope shown in the cell. A missing manual entry alone is inconclusive.
**Unclear** means the evidence is incomplete. **Not checked** means the review did not cover that combination.
**N/A** means the operation does not apply to the product's role. In the evidence tables, “Present” means we found the named mechanism. “Not found” records an inconclusive search.

Ze is pre-release. A **Yes** for Ze means the feature is implemented. Unless the [feature status page](../../reference/feature-status/) lists it as Supported, it is experimental, including where a cell does not say so. The first release excludes the VPP data plane and guest containers. A documented implementation alone does not establish production readiness.

## How the routers are managed

- **VyOS** translates configuration into changes to Linux, FRR and other services. Its image builder packages the system and can run tests in a virtual machine.
- **freeRtr** implements routing and services in Java. It exposes a CLI and NETCONF, generates YANG from command help and can export forwarding tables to other data planes.
- **Ze** uses YANG for configuration and registered commands for the CLI, web and API clients. The Linux kernel is the forwarding target for the first release.
<!-- source: internal/component/config/yang_schema.go -- YANGSchema -->
<!-- source: internal/component/plugin/dispatch/command_registry.go -- CommandRegistry.Register -->
<!-- source: internal/plugins/fib/kernel/backend_linux.go -- netlinkBackend.addRoute -->

The matrices summarize each task. Open the evidence tables below for configuration names, source files and limitations.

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

## Interfaces, L2, L3, and dataplane matrix

<!-- comparison:interfaces -->

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- list bridge, list bond, list veth, list wireguard, list pppoe-client, leaf mtu -->
<!-- source: internal/component/iface/tunnel.go -- TunnelKind -->
<!-- source: internal/plugins/iface/netlink/tunnel_linux.go -- buildTunnelLink -->
<!-- source: internal/plugins/iface/netlink/bond_linux.go -- CreateBond -->
<!-- source: internal/plugins/fib/p4/backend.go -- newBackend -->
<!-- source: internal/plugins/container/network/attach.go -- participant -->

## Firewall, security, VPN, and AAA matrix

<!-- comparison:security -->

<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- list table, list chain, leaf flowtable -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerNAT -->
<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- container ipsec -->
<!-- source: internal/plugins/iface/netlink/wireguard_linux.go -- ConfigureWireguardDevice -->
<!-- source: internal/plugins/copp/yang/ze-copp-conf.yang -- container control-plane-protection -->
<!-- source: internal/component/authz/register.go -- localBackend -->
<!-- source: internal/component/radius/authenticator.go -- radiusAuthenticator.Authenticate -->
<!-- source: internal/component/tacacs/authenticator.go -- tacacsAuthenticator.Authenticate -->
<!-- source: internal/component/pki/yang/ze-pki-conf.yang -- container pki -->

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

## Management, automation, UI, and API matrix

<!-- comparison:management -->

<!-- source: internal/component/config/cli/cmd_edit.go -- cmdEditWithStorage -->
<!-- source: internal/component/config/confirm/confirm.go -- Window -->
<!-- source: internal/component/config/cli/cmd_rollback.go -- cmdRollback -->
<!-- source: internal/component/config/cli/cmd_diff.go -- cmdDiffImpl -->
<!-- source: internal/component/api/rest/server.go -- registerRoutes -->
<!-- source: internal/component/gnmi/server.go -- NewServer -->
<!-- source: internal/component/mcp/tools.go -- generateTools -->
<!-- source: cmd/ze/hub/service_web.go -- startWebServer -->

## Platform, packaging, and appliance matrix

<!-- comparison:platform -->

<!-- source: internal/le/build/release/packages.go -- WriteDebPackage -->
<!-- source: internal/appliance/cmd_build.go -- buildOne -->
<!-- source: internal/appliance/cmd_iso.go -- runIso -->
<!-- source: internal/install/disk/run.go -- runHTTP, runISO -->
<!-- source: internal/component/config/system/update_verify.go -- fetchAndVerifyManifest, verifyManifestResponse -->
<!-- source: internal/plugins/container/supervise.go -- supervisor.startLocked -->

## Observability, diagnostics, and testing matrix

<!-- comparison:observability -->

<!-- source: internal/component/telemetry/exporter/server.go -- server.start -->
<!-- source: internal/component/gnmi/subscribe.go -- handleSubscribeStream -->
<!-- source: internal/component/cmd/show/show.go -- handleShowHealth -->
<!-- source: internal/core/diagnostic/doctor_registry.go -- RegisterDoctorCheck -->
<!-- source: internal/core/crashlog/crashlog.go -- HandlePanic -->
<!-- source: internal/component/support/support.go -- Answer -->

## Architecture and extensibility matrix

<!-- comparison:architecture -->

<!-- source: internal/component/plugin/registry/registry.go -- Registration, Register -->
<!-- source: internal/component/plugin/dispatch/command_registry.go -- CommandRegistry -->
<!-- source: internal/component/plugin/process/manager.go -- ProcessManager -->
<!-- source: internal/component/config/yang/validator.go -- Validator -->
<!-- source: pkg/plugin/sdk/sdk.go -- NewFromEnv -->

## Scope FAQ

**Which limitations matter when choosing a router?**

In a VRF, which Ze calls a network instance, Ze supports connected routes,
static routes, IS-IS, and OSPF, while BGP and cross-VRF route leaking are not
available yet.
VyOS and freeRtr both expose VRF configuration. For remote changes, Ze and
VyOS support a timer that reverts an unconfirmed change. The freeRtr
session-drop safeguard uses a different trigger.

For a deployment decision, check the release, platform, protocol role and
forwarding path you need. For example, Ze can exchange EVPN routes and
configure a VXLAN tunnel separately. It cannot program the tunnel from
those routes.
<!-- source: internal/plugins/isis/instance.go -- isisRuntime -->
<!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/register.go -- init -->
<!-- source: internal/plugins/iface/netlink/tunnel_linux.go -- buildVxlan -->
<!-- source: internal/component/config/confirm/confirm.go -- Window -->

## Product model snapshot

<!-- comparison:snapshot -->

<!-- source: internal/component/config/yang_schema.go -- YANGSchema -->
<!-- source: internal/component/plugin/registry/registry.go -- Registration -->

## Source roots inspected

| Product | Inspected root | <span class="concept-evidence">Primary sources of evidence</span> |
|---|---|---|
| Ze | `ze/` checkout | Go components, plugins, YANG modules, command/RPC declarations, docs, tests, appliance tooling. |
| <span class="concept-software">VyOS</span> | `vyos-1x/` checkout and [vyos-build](https://github.com/vyos/vyos-build/tree/92fd6f152629c8f0708c56c7de5529dbb8af80dd) | XML config/op definitions, Python `conf_mode` and `op_mode`, API services, tests, Debian metadata. |
| <span class="concept-software">freeRtr</span> | `freeRtr/` checkout | Java router, config, routing, service, interface, auth, packet and user packages, plus [cfg/](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/cfg) tests and [misc/](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc) platform files. |

## Evidence appendix: routing and control plane

<details>
<summary>Show evidence tables and source citations</summary>

### Feature inventory

<!-- comparison:routing-evidence -->

<!-- source: internal/core/family/registry.go -- newEmptyState -->
<!-- source: internal/plugins/policyroute/translate.go -- translatePolicy -->
<!-- source: internal/plugins/policyroute/rules_linux.go -- applyIPRules -->

### Gaps and unclear items

- The [Ze plugin inventory](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/plugin/all/all.go#L86-L133) and [optional plugins](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/plugin/registry/gated_plugins_gen.go#L8-L88) include no RIP, RIPng, EIGRP, Babel, OpenFabric or OLSR speaker. A protocol name in route output can identify a route installed by another program.
- The [Ze family registry](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/core/family/registry.go#L127-L130) includes BGP multicast NLRI. Ze does not include a PIM, PIM6, IGMP or MSDP routing plugin.
- Ze EVPN and VXLAN: the EVPN NLRI plugin and point-to-point VXLAN tunnel interfaces are present. Code that programs VXLAN from EVPN routes was not found.
- Ze routing protocols in a VRF and cross-VRF route leaking: IS-IS and OSPF run inside a network instance on Linux with the kernel data plane alongside connected and static routes. BGP and cross-VRF route leaking are not present yet.
- The [VyOS traffic engineering template](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/frr/zebra.traffic_engineering.frr.j2#L10-L34) sets link attributes in Zebra. Its [routing daemon configuration](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/frr/daemons.frr.tmpl#L17-L42) has no RSVP signalling process.
- VyOS EIGRP: the CLI schema is present ([interface-definitions/protocols_eigrp.xml.in](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions/protocols_eigrp.xml.in)), but the build removes the generated EIGRP templates ([Makefile](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/Makefile), T2472 and T2773).
- VyOS policy routing: present in local `vyos-1x` source via `policy route`/`policy route6`, nftables policy rendering, and `ip rule` fwmark table steering.
- freeRtr route server: source-visible per-neighbor `route-server-client` mode ([src/org/freertr/rtr/rtrBgpParam.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrBgpParam.java)) and a dedicated `peerServr`→`routeServerClient` peer type ([src/org/freertr/rtr/rtrBgpUtil.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrBgpUtil.java)), distinct from route-reflector-client. Both route-reflector and route-server are Present.
- freeRtr IS-IS L1/L2 route leaking: Present via the `inter-level` command "advertise inter-level routes" ([src/org/freertr/rtr/rtrIsis.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrIsis.java)) with `interLevels` handling ([src/org/freertr/rtr/rtrIsisLevel.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrIsisLevel.java)) and RFC 2966 up/down-bit processing in LSP parse ([src/org/freertr/rtr/rtrIsis.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrIsis.java)); the [cfg/rout-isis017.tst](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/cfg/rout-isis017.tst) inter-level test corroborates it.
- freeRtr graceful restart: BGP defaults show graceful restart and long-lived graceful ([src/org/freertr/cfg/cfgRtr.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgRtr.java)), and the capability encode with restart/long-lived timers is source-visible ([src/org/freertr/rtr/rtrBgpSpeak.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrBgpSpeak.java)).

</details>

## Evidence appendix: interfaces, L2, L3, and dataplane

<details>
<summary>Show evidence tables and source citations</summary>

### Architecture summary

| Project | Interface & dataplane architecture | Representative source files |
|---|---|---|
| Ze | Typed Go interface backend abstraction. The `iface` component parses configuration into typed entries, then dispatches lifecycle, addressing, routes, link state, tunnels, VLANs, bridge operations, MAC, MTU, and route queries through the active `Backend`. `kernel` is the default backend, `vpp` is also registered, and `OnConfigure` loads the configured backend. Some interface leaves and kinds are still explicitly Linux/kernel-gated, including DHCP client, mirror, veth, bridge, tunnel, WireGuard, XFRM, and PPPoE, so Ze is narrower than VyOS/freeRtr in appliance breadth, but its interface control plane is not kernel-only. VPP works, but the first release does not support it. VXLAN is a `tunnel` encapsulation (`buildVxlan`). Bonding/LACP (`interface bond`) works on both kernel (`CreateBond`, `enslaveBondMembers`, proven on `7.3.0-ze` in QEMU) and VPP (`BondEthernet` + `lacp_plugin.so`, post-release, proven on VPP v26.06). | [internal/plugins/iface/netlink/tunnel_linux.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/iface/netlink/tunnel_linux.go), [internal/plugins/iface/netlink/bond_linux.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/iface/netlink/bond_linux.go), [internal/plugins/iface/vpp/bond.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/iface/vpp/bond.go), [internal/component/iface/config_bond_apply.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/iface/config_bond_apply.go), [internal/component/iface/backend.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/iface/backend.go), [internal/component/iface/register.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/iface/register.go), [internal/plugins/iface/netlink/register.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/iface/netlink/register.go), [internal/plugins/iface/vpp/register.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/iface/vpp/register.go), [internal/plugins/iface/vpp/ifacevpp.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/iface/vpp/ifacevpp.go) |
| <span class="concept-software">VyOS</span> | Schema-first around interface-definitions XML and Python `conf_mode` owners. Feature breadth is high in the inspected source: many discrete interface kinds are first-class CLI nodes, with includes for common addressing, DHCP, VRF, MTU, IPv6 ND, mirror, VLAN, QoS, and containers. VPP has parallel interface definitions for selected kinds. | [interface-definitions/interfaces_\*.xml.in](https://github.com/vyos/vyos-1x/tree/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions), [interface-definitions/include/interface/vif-s.xml.i](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions/include/interface/vif-s.xml.i) |
| <span class="concept-software">freeRtr</span> | Centralizes a very large router-native interface model in [cfgIfc.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgIfc.java) and related configuration classes, with broad protocol handlers and custom dataplane backends. It exposes many interface and tunnel functions through `cfgIfc` commands, VPDN types, service daemons, and native/P4/XDP dataplane code. It is broad and router-specific, but feature evidence often lives in large Java configuration classes rather than small per-feature files. | [src/org/freertr/cfg/cfgIfc.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgIfc.java), [src/org/freertr/cfg/cfgVpdn.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgVpdn.java), [src/org/freertr/cfg/cfgInit.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgInit.java), [misc/native/p4emu_\*.h](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/native), [misc/native/p4xdp_\*.c](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/native) |
<!-- source: internal/component/iface/backend.go -- Backend, RegisterBackend, LoadBackend -->
<!-- source: internal/component/iface/config.go -- ifaceConfig, parseTunnelEntry -->

### IPv6 customer edge router

The [Ze PPPoE client](../../guides/pppoe/#pppoe-client-ipv6) negotiates IPv6CP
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

## Evidence appendix: security, firewall, NAT, VPN, and AAA

<details>
<summary>Show evidence tables and source citations</summary>

### Feature inventory

<!-- comparison:security-evidence -->

<!-- source: internal/component/firewall/config.go -- parseWhenBlock -->
<!-- source: internal/component/firewall/cmd_show_conntrack.go -- handleShowSystemConntrack -->
<!-- source: internal/component/authz/authz.go -- Profile.Authorize -->
<!-- source: cmd/ze/hub/service_ssh.go -- sshBuildImpl -->
<!-- source: internal/core/sourceaccess/policy.go -- Policy.Allows -->

### Gaps and unclear items

The scope of the evidence matters for these features.

1. **Ze VPNs.** Ze supports WireGuard and experimental IKEv2 IPsec. The [IKE setting](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/ike/ipsec/yang/ze-ipsec-conf.yang#L612-L623) accepts the IKEv1 spelling but still negotiates IKEv2. Ze has no built-in [OpenVPN tunnel type](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/iface/config.go#L50-L65).
2. **Ze firewall zones.** A rule can match [incoming and outgoing interface groups](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/firewall/yang/ze-firewall-conf.yang#L315-L326). Ze has no dedicated zone-pair object.
3. **Ze IPv6 translation.** The Linux backend supports [same-family IPv6 translation](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/firewall/nft/lower_linux.go#L2681-L2710) with 16-byte addresses. The [DNAT example](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/firewall/policy_group_test.go#L490-L499) shows NAT66. Ze has no NPTv6 or NAT64.
4. **Ze system RADIUS AAA**: RADIUS is present for L2TP PPP sessions and for management login. RADIUS accounting of management sessions was not found.
5. **freeRtr stateful firewall**: interface `inspect` builds a bidirectional `tabSession` ([src/org/freertr/ip/ipFwdIface.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/ip/ipFwdIface.java); [src/org/freertr/tab/tabSession.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/tab/tabSession.java)) giving CBAC/reflexive-style state; there is no rule-level `established/related` match keyword.
6. **freeRtr firewall zones.** The [forwarding path](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/ip/ipFwd.java#L1305) selects filters by interface and direction without a zone-pair lookup.
7. **freeRtr dynamic groups**: ACL reflect with timeout was found, but named dynamic firewall groups were not found.
8. **freeRtr IPv6 translation.** Upstream [records a NAT64 case](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.csv#L964) and four IPv6 [prefix translation cases](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.csv#L965-L968), all passing. Conformance to RFC 6296, which defines NPTv6, is unverified.
9. **freeRtr L2TP/IPsec coupling.** The [L2TPv2 server](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servL2tp2.java#L132) accepts a dialler template and password. Its service settings have no IPsec profile binding.
10. **Control-plane protection.** Ze protects BGP TCP ports. freeRtr has [per-VRF policies](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgVrf.java#L806) for IPv4 and IPv6 in both directions. VyOS filters traffic destined for the router with [input rules](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions/firewall.xml.in#L397) and [local-zone rules](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/firewall/nftables-zone.j2#L25).

</details>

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

- Ze DHCPv6 server: source evidence confirms DHCPv6-PD server for PPP/L2TP sessions, not a general LAN DHCPv6 server. General `service dhcpv6-server` was not found in inspected Ze sources.
- The [Ze plugin inventory](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/plugin/all/all.go#L86-L133) and [optional plugins](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/plugin/registry/gated_plugins_gen.go#L8-L88) include no SNMP agent, LLDP agent, PTP service, forward proxy or application load balancer. The [management portal](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/cmd/ze/hub/service_web.go#L729-L760) does not gate network access. The [clock service](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/ntp/register.go#L69-L82) is an NTP client.
- Ze DNS resolver: it forwards only. Recursion from the root and DNSSEC validation were not found.
- VyOS captive portal: only DHCP/RA option advertisement of a captive portal API endpoint was found, not an implementation of portal enforcement.
- VyOS can forward client subnets. Its [local zone template](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/dns-forwarding/recursor.zone.conf.j2#L1-L6) uses the same records for all locations. The [authenticated API](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/services/api/rest/routers.py#L852-L871) supports route queries. [hyperglass](https://github.com/thatmattlove/hyperglass#features) and [Looking Glass](https://github.com/gmazoyer/looking-glass/blob/main/docs/configuration.md) support VyOS as separate applications. VyOS bundles no viewer: its HTTPS service forwards a [fixed list of API paths](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/https/nginx.default.j2#L57-L76) and its [package dependencies](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L49-L401) name none.
- VyOS traffic generation: an iperf bandwidth generator exists (`execute bandwidth-test initiate`), but no generic packet-crafting generator.
- freeRtr sFlow/IPFIX: NetFlow client/server found, but sFlow and IPFIX were not found in inspected sources.
- freeRtr includes a [web looking glass](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/readme.md#L67) for [IPv4](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/lookingglass/det4.tcl#L6) and [IPv6](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/lookingglass/det6.tcl#L6). A login on the [built-in HTTP server](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servHttpHost.java#L843-L849) authorizes that web request only, so it is not a captive portal. The [archive command](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/user/userFlash.java#L298) packages a directory the operator chooses. No built-in command gathers a support archive.
- The freeRtr [NAT path](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/ip/ipFwd.java#L2186-L2238) updates [addresses and ports](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/tab/tabNatTraN.java#L236-L243) and rewrites [packet headers](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/tab/tabListing.java#L440-L467). We could not confirm which application protocols have helpers.

</details>

## Evidence appendix: management, automation, UI, and API

<details>
<summary>Show evidence tables and source citations</summary>

### Feature inventory

<!-- comparison:management-evidence -->

<!-- source: internal/component/cli/contract/commit.go -- commitSubcommands -->
<!-- source: internal/component/cli/commit_window.go -- errCommitConfirmedNeedsDaemon, WindowCommit.Run -->
<!-- source: internal/component/config/cli/cmd_history.go -- cmdHistoryImpl -->
<!-- source: cmd/ze/hub/config_upload_ssh.go -- registerSSHConfigUpload -->
<!-- source: internal/component/web/handler_config_commit.go -- HandleConfigChanges -->

### Gaps and unclear items

- **Ze refused configuration at start:** After snapshot `3451913435`, Ze starts the last configuration version that ran on the router (`recovery` pointer), leaves the refused text untouched, refuses commits, and reports `doctor-config-rescue` (`cmd/ze/hub/rescue.go`, `cmd/ze/hub/rescue_report.go`, `cmd/ze/ze_core_start_recovery.go`). VyOS and freeRtr were not checked for this row. Outside this matrix, Junos activates an operator-saved rescue configuration when boot cannot activate the current configuration (`UI_DEVICE_IN_RECOVERY_MODE`, `docs/architecture/core-design.md` Facts).
- The [Ze SSH server](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/cmd/ze/hub/service_ssh.go#L190-L204) registers a configuration upload subsystem and has no NETCONF handler.
- **Ze commit-confirm without a daemon:** `commit confirmed` works in daemon sessions and in file mode. A session editor refuses it when no daemon runs that configuration ([commit_window.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/cli/commit_window.go) `errCommitConfirmedNeedsDaemon`).
- VyOS generates commands from its [service definitions](https://github.com/vyos/vyos-1x/tree/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions). These provide no gNMI or NETCONF server option.
- The [VyOS SSH template](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/ssh/sshd_config.j2#L20-L40) registers SFTP as its only subsystem. Linux network events named NETCONF refer to Netlink messages.
- VyOS documents editing and saving the configuration in the [GraphQL playground](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/services/api/graphql/README.graphql#L2-L56). Users send API requests in a browser. A dedicated router editor remains unconfirmed. The [HTTP application](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/services/vyos-http-api-server#L248-L264) has no built-in MCP endpoint.
- freeRtr exposes [command operations over HTTP](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servHttpHost.java#L1086) and a [web terminal](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/lookingglass/term.js#L1). The [command handler](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servHttpHost.java#L1068) treats POST as GET. The reviewed source tree contains no mention of OpenAPI or Swagger. The CLI offers a `json` table mode ([userFormat.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/user/userFormat.java)).
- **freeRtr rollback:** `configure revert` restores running to startup ([userExec.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/user/userExec.java)) and a session-drop auto-revert exists ([userLine.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/user/userLine.java)), but we could not confirm numbered revisions.
- The freeRtr [looking glass](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/lookingglass/rou4.tcl#L1-L7) uses a Tcl script to run CLI commands. Its [Java module](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/module-info.java#L6-L14) exports no packages. A separate public plugin SDK remains unconfirmed.
- The freeRtr [service registry](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servGenList.java#L304) and [management endpoints](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servHttpUtil.java#L1327) include neither a gNMI nor an MCP server.

</details>

## Evidence appendix: platform, packaging, and appliance

<details>
<summary>Show evidence tables and source citations</summary>

### Feature inventory

<!-- comparison:platform-evidence -->

<!-- source: internal/le/repo/featuretags/daemontags.go -- DaemonTags -->
<!-- source: internal/appliance/cmd_push.go -- runPush -->
<!-- source: internal/component/config/system/selfupdate.go -- selfUpdater.Rollback -->
<!-- source: internal/component/config/system/backend_gokrazy.go -- newGokrazyBackend -->
<!-- source: internal/component/sysctl/backend_linux.go -- linuxBackend -->
<!-- source: internal/component/host/inventory.go -- PlatformType -->
<!-- source: internal/plugins/systemd/unit.go -- BuildUnitFile -->

### Gaps and unclear items

| Item | Status |
|---|---|
| Ze self-update and gokrazy A/B implementation | Present. [selfupdate.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/config/system/selfupdate.go) and [update_verify.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/config/system/update_verify.go) in [internal/component/config/system](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/internal/component/config/system) check, verify and stage a Linux self-update. On an appliance [backend_gokrazy.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/config/system/backend_gokrazy.go) reports status only, and `ze appliance push` ([internal/appliance/cmd_push.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/appliance/cmd_push.go)) writes the inactive A/B system partition. |
| Ze sysctl implementation | Present. Runtime sysctl component at [internal/component/sysctl](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/internal/component/sysctl) with `register.go`, [backend_linux.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/sysctl/backend_linux.go)/[backend_darwin.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/sysctl/backend_darwin.go), and [sysctl.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/sysctl/sysctl.go). |
| Ze crash reporting implementation | Present. Crash capture, persistence and listing in [internal/core/crashlog](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/internal/core/crashlog) ([crashlog.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/core/crashlog/crashlog.go), [persist.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/core/crashlog/persist.go), [list.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/core/crashlog/list.go), [stderr.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/core/crashlog/stderr.go)). Kernel panics are captured only on an [appliance image built with `image.crash-dump`](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/appliance.md#L494-L508). |
| VyOS image generation | The official [vyos-build repository](https://github.com/vyos/vyos-build/tree/92fd6f152629c8f0708c56c7de5529dbb8af80dd) builds images from packages including `vyos-1x`. |
| VyOS upgrade rollback | Present. Automatic revert to the previous image on a failed upgrade boot at [src/init/vyos-router](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/init/vyos-router) (driven by `system option reboot-on-upgrade-failure`). |
| VyOS crash diagnostics | Present. [`system option kdump`](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions/system_option.xml.in#L416-L453) captures kernel dumps and [`show system kdump dumps`](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/op-mode-definitions/show-system.xml.in#L100-L113) lists them. It needs an installed system, because VyOS [refuses it on a live boot image](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/conf_mode/system_option.py#L345-L349). Support archives can include core dumps. |
| freeRtr package build metadata | Full Debian package sources present at [misc/debian1/{control,rules,changelog,\*.install}](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/debian1) and [misc/debian2](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/debian2), though not wired into the in-tree shell build. |
| freeRtr installer partitioning | Image-build disk partitioning + filesystem + bootloader exist ([misc/image/image.dsk](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/image/image.dsk), [native.sfdsk](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/image/native.sfdsk), [burn2usb.sh](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/image/burn2usb.sh)). Interactive target-disk installation remains unclear. |
| freeRtr systemd and init | The [appliance image](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/image/image.jvm#L17) uses a [shell init script](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/image/init.lin#L1) to start the [JVM](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/image/init.jvm#L1). The separate [service installer](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/service/c.sh) supports SysV init and systemd. |
| freeRtr crash diagnostics | Java exception logs are available. We did not establish whether there is a dedicated crash archive. |
| freeRtr guest containers | The [virtual device launcher](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgVdc.java#L1013) runs another router JVM or a QEMU guest. It has no guest container image manager. The Docker image packages the router itself. |

</details>

## Evidence appendix: observability, diagnostics, and testing

<details>
<summary>Show evidence tables and source citations</summary>

### Feature inventory

<!-- comparison:observability-evidence -->

<!-- source: internal/core/slogutil/slogutil.go -- Logger -->
<!-- source: internal/analyze/export_bmp.go -- newExportDispatcher -->
<!-- source: internal/component/support/sanitize.go -- sanitizeConfig -->
<!-- source: internal/le/test/functional/suites.go -- Suites -->
<!-- source: internal/le/test/integration/gates.go -- Table -->

### Path MTU measurements

Ze can send a fixed-size probe with `show ping` or `show traceroute` and
`do-not-fragment`. To find a suitable tunnel MTU, [show mtu](../../guides/command-reference/#show-mtu)
probes the path, subtracts the tunnel overhead and suggests a setting. For
IPsec it can measure the path with padded IKE INFORMATIONAL exchanges over
an established security association.
<!-- source: internal/component/mtu/cmd/run.go -- runMTU, measureByIKE -->

[VyOS ping](https://docs.vyos.io/en/1.6/troubleshooting/connectivity.html)
accepts a packet size and `do-not-fragment`. The
[VyOS tunnel guide](https://docs.vyos.io/en/rolling/configuration/interfaces/tunnel.html)
documents how to set the MTU. The
[freeRtr feature report](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.ftr)
lists path MTU discovery tests. The [freeRtr probe](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/clnt/clntPmtud.java#L125) reports the path size. The [VyOS command](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/op_mode/force_mtu_host.sh#L17-L48) takes a host and optional interface.
Neither probe selects a live IKE association or calculates a tunnel setting from the encapsulation overhead.

### Gaps and unclear items

- Ze support bundle: present ([internal/component/support](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/internal/component/support)). No upload to a remote server and no core-dump collection was found.
- [Ze gNMI STREAM](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/gnmi/subscribe.go#L78-L108) sends configuration changes to subscribers. The service carries no operational metrics and [refuses POLL](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/gnmi/subscribe.go#L142-L149) subscriptions.
- VyOS collects [system diagnostics](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/op_mode/tech_support.py#L29). The [IPsec guide](https://docs.vyos.io/en/rolling/configuration/vpn/ipsec/troubleshooting_ipsec.html#viewing-logs-for-debugging) recommends `show log ipsec` when a security association is down. The operator chooses the check.
- VyOS benchmark framework: not found in inspected sources beyond `iperf` operational bandwidth test and VPP/smoketest jobs.
- The [FRR version selected by VyOS](https://github.com/FRRouting/frr/blob/9d7b378b80fed4e5f8cb9107a3c806e367379383/bgpd/bgp_dump.c#L729-L772) can dump the BGP table to an MRT file. We could not verify a VyOS command for this operation or for MRT replay.
- freeRtr provides [platform reports](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgInit.java#L420). No built-in command collects a support archive with logs and configuration.
- [freeRtr CodeQL](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/.github/workflows/codeql.yml#L4) runs on a schedule and for pull requests. The [standard scenario runner](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/t.sh#L1) tests a single build. Required merge checks remain unconfirmed.
- The [freeRtr HTTP command API](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servHttpUtil.java#L1287) can run a [named check](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/user/userShow.java#L1403). Inspect the body for mismatches. A successful HTTP response alone does not indicate that the check passed.
- At the reviewed commit, freeRtr has 27 top-level `src/t*.sh` scripts and 4,288 [scenario files](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/cfg) matching `cfg/*.tst`. File counts tell us which scenarios exist. The [results](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.csv) record upstream outcomes.
- VyOS documents [BGP peering with Azure](https://docs.vyos.io/en/rolling/configexamples/azure-vpn-dual-bgp.html). The [migration test](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/smoketest/bin/vyos-configtest#L84-L100) checks [configuration commands](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/smoketest/configs/assert/bgp-azure-ipsec-gateway#L46-L49). In a separate netlab run, [three peers](https://release.netlab.tools/vyos/clab/bgp/04-originate.yml-validate.log) received the expected BGP prefix. The [lab](https://release.netlab.tools/vyos/clab/bgp/04-originate.yml-up.log) used FRR peers and [VyOS uses FRR](https://docs.vyos.io/en/rolling/configuration/system/frr.html) too. VyOS smoke tests check the generated configuration on a single image. We could not verify a [VyOS CI scenario](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/.github/workflows/package-smoketest.yml#L472-L504) that checks route exchange with a different implementation.

</details>

## Evidence appendix: architecture, extensibility, and implementation model

<details>
<summary>Show evidence tables and source citations</summary>

### Feature inventory

<!-- comparison:architecture-evidence -->

<!-- source: internal/component/plugin/process/manager_shutdown.go -- startProcess -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdPool, peerPool -->
<!-- source: cmd/ze/ze_core_start.go -- cmdStart -->

### Adding a command

Ze uses command registration and YANG metadata. VyOS binds XML definitions
to scripts and templates. freeRtr uses Java command handlers and registries.
The evidence here describes where contributors make changes. We did not
measure the effort or performance of these approaches.

### Gaps and unclear items

- VyOS generic plugin model: not found in inspected sources. I found XML owner/script extensibility and dynamic Python module loading, not a general third-party plugin process SDK.
- freeRtr external SDK or plugin model: not found in inspected sources. I found in-process Java class registries and service/router lists.
- The freeRtr [Debian manifest](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/debian1/control#L1) lists build and runtime dependencies. We could not establish a separate per-module dependency graph.
- VyOS zero-copy: no application-level zero-copy buffer management in VyOS Python; the only reference is a VPP memif mode toggle ([python/vyos/vpp/control_vpp.py](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/python/vyos/vpp/control_vpp.py)). C helpers and external daemons are out of scope here.
- freeRtr schema generation: freeRtr generates YANG from its embedded help/CLI schema (`userHelp.getYang` [user/userHelp.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/user/userHelp.java), `userNetconf.makeYang` [user/userNetconf.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/user/userNetconf.java)); the help/defaults themselves are Java-embedded.
- Ze full generated-protobuf outputs: proto schema is at [api/proto/ze.proto](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/api/proto/ze.proto) (defines `ZeService` and `ZeConfigService`); generated `.pb.go` outputs are out of scope here.
- Runtime behavior of VyOS configd itself is only indirectly evidenced here through generated include JSON and guards such as `is_systemd_service_running('vyos-configd.service')` in [protocols_bgp.py](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/conf_mode/protocols_bgp.py); the configd daemon implementation itself is out of scope here.

</details>
