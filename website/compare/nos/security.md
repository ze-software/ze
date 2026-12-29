# Firewall, security, VPN and AAA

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
8. **freeRtr IPv6 translation.** Upstream [records a NAT64 case](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.csv#L964) and four IPv6 [prefix translation cases](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.csv#L965-L968), all passing. The prefix translation keeps an entry for each flow, so it is not the stateless translation of RFC 6296, which defines NPTv6.
9. **freeRtr L2TP/IPsec coupling.** The [L2TPv2 server](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servL2tp2.java#L132) accepts a dialler template and password. Its service settings have no IPsec profile binding.
10. **Control-plane protection.** Ze protects BGP TCP ports. freeRtr has [per-VRF policies](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgVrf.java#L806) for IPv4 and IPv6 in both directions. VyOS filters traffic destined for the router with [input rules](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions/firewall.xml.in#L397) and [local-zone rules](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/firewall/nftables-zone.j2#L25).

</details>
