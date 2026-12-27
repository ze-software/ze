# Architecture and extensibility

## Architecture and extensibility matrix

<!-- comparison:architecture -->

<!-- source: internal/component/plugin/registry/registry.go -- Registration, Register -->
<!-- source: internal/component/plugin/dispatch/command_registry.go -- CommandRegistry -->
<!-- source: internal/component/plugin/process/manager.go -- ProcessManager -->
<!-- source: internal/component/config/yang/validator.go -- Validator -->
<!-- source: pkg/plugin/sdk/sdk.go -- NewFromEnv -->

## The software VyOS configures

VyOS brings these programs together under one configuration. Each row links the
VyOS file that shows it. A version is given where the VyOS build selects one.

<details>
<summary>Show all 75 programs</summary>

<!-- table-columns: off -->
| Software | What it does in VyOS | Version |
| --- | --- | --- |
| [VyOS](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/README.md#L1) | Commands, commit and rollback, HTTP API, image builder and installer, failover routes, uplink tests | Not pinned |
| [FRR](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/frr/package.toml#L14) | BGP, OSPF, IS-IS, RIP, Babel, OpenFabric, LDP, BFD, PIM, NHRP, EVPN, static routes | 9d7b378b80fed (stable/10.7) |
| [Linux kernel](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/data/defaults.toml#L17) | Forwarding, interfaces, bridges, VLANs, tunnels, WireGuard, VRF, MPLS, traffic shaping | 6.18.68 |
| [VPP](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/vpp/package.toml#L10) | Optional faster forwarding outside the kernel | stable/2510 |
| [DPDK](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L350) | Network card drivers for VPP | Not pinned |
| [nftables](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/netfilter/package.toml#L8) | Firewall, NAT, address groups, packet marking | 1.0.9 |
| [conntrack-tools](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L162) | Shows, clears and synchronises connection state | Not pinned |
| [Jool](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L318) | NAT64 | Not pinned |
| [strongSwan](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/strongswan/package.toml#L3) | IPsec and IKE | 6.0.7 |
| [OpenVPN](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/openvpn/package.toml#L3) | OpenVPN tunnels | 2.7.10 |
| [accel-ppp](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/linux-kernel/package.toml#L21) | PPPoE, IPoE, L2TP, PPTP and SSTP servers | accel-ppp-ng d7ea740 |
| [ocserv](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L327) | OpenConnect VPN server | Not pinned |
| [pppd](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/systemd/ppp@.service#L6) | PPPoE client | Not pinned |
| [Kea](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/isc-kea/package.toml#L3) | DHCP servers for IPv4 and IPv6 | 3.0.3 |
| [ISC DHCP](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/isc-dhcp/package.toml#L3) | DHCPv4 client, DHCPv4 and DHCPv6 relay | 4.4.3-P1 |
| [WIDE-DHCPv6](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/wide-dhcpv6/package.toml#L3) | DHCPv6 client and prefix delegation | 20080615-23 |
| [radvd](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/radvd/package.toml#L3) | IPv6 router advertisements | 2.20 |
| [ndppd](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/ndppd/package.toml#L3) | IPv6 neighbor discovery proxy | 0.2.5 |
| [igmpproxy](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L199) | IGMP proxy | Not pinned |
| [keepalived](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/keepalived/package.toml#L3) | VRRP and virtual servers | 2.3.3 |
| [HAProxy](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/haproxy/package.toml#L3) | Load balancing | 3.0.29 |
| [PowerDNS Recursor](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/pdns-recursor/package.toml#L3) | DNS resolver and local zones | 4.8.8 |
| [ddclient](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/ddclient/package.toml#L3) | Dynamic DNS updates | ae21b1deee |
| [Avahi](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L160) | mDNS repeater | Not pinned |
| [udp-broadcast-relay](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/udp-broadcast-relay/package.toml#L3) | UDP broadcast relay | 9a0f13b4b593 |
| [chrony](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L324) | NTP client and server | Not pinned |
| [Net-SNMP](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/net-snmp/package.toml#L3) | SNMP agent | 5.9.4 |
| [lldpd](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L235) | LLDP | Not pinned |
| [tftpd-hpa](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L269) | TFTP server | Not pinned |
| [nginx](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L238) | HTTPS in front of the API | Not pinned |
| [Squid](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/squid/package.toml#L3) | Web proxy and its LDAP login | 7.6 |
| [stunnel](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L399) | TLS proxy | Not pinned |
| [conserver](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L206) | Serial console server | Not pinned |
| [Dropbear](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/dropbear/package.toml#L3) | SSH access to a serial console | 2022.83 |
| [rsyslog](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L330) | Local and remote logs | Not pinned |
| [ipt-netflow](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/linux-kernel/package.toml#L99) | NetFlow and IPFIX export | 3cc6a62 |
| [Host sFlow](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/hsflowd/package.toml#L3) | sFlow export | 2.1.21-1 |
| [OpenSSH](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L241) | SSH server | Not pinned |
| [Linux PAM](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L52) | Local login | Not pinned |
| [pam_radius](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/libpam-radius-auth/package.toml#L3) | RADIUS login | vyos/libpam-radius-auth, rolling branch |
| [pam_tacplus](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/tacacs/package.toml#L8) | TACACS+ login | vyos/libpam-tacplus, rolling branch |
| [Certbot](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L202) | Certificates from a public authority | Not pinned |
| [OpenSSL](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/openssl/package.toml#L3) | Cryptography, FIPS module | 3.0.22 |
| [Intel QAT driver](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/linux-kernel/package.toml#L32) | Hardware encryption | Not pinned |
| [Suricata](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L214) | Intrusion detection | Not pinned |
| [wpa_supplicant](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/hostap/package.toml#L9) | 802.1X login, MACsec keys, wireless client | 525bbfca3 |
| [hostapd](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/hostap/package.toml#L9) | Wireless access point | 525bbfca3 |
| [ModemManager](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L172) | Mobile network modems | Not pinned |
| [Podman](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/podman/package.toml#L174) | Guest containers | 5.8.8 |
| [Docker](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/iso-to-oci#L142) | Runs the VyOS image as a container on another host | Not pinned |
| [cloud-init](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/tools/cloud-init/AWS/cloud-init.list.chroot#L1) | First configuration on cloud images | Not pinned |
| [systemd](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L103) | Service manager and hardware watchdog | Not pinned |
| [cron](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L292) | Scheduled scripts | Not pinned |
| [GRUB](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L140) | Boot menu | Not pinned |
| [shim](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/shim-signed/package.toml#L3) | Secure Boot loader | vyos/shim-signed, rolling branch |
| [mdadm](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L136) | Software RAID | Not pinned |
| [Minisign](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L146) | Checks image signatures | Not pinned |
| [tpm2-tools](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L392) | Keeps the encryption key in the TPM | Not pinned |
| [cryptsetup](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L391) | Encrypts the configuration volume | Not pinned |
| [live-build](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/image-build/build-vyos-image#L18) | Debian tool that assembles the image | Not pinned |
| [QEMU](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/check-qemu-install#L145) | Boots test images | Not pinned |
| [node_exporter](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/node_exporter/package.toml#L3) | System metrics for Prometheus | 1.9.1 |
| [frr_exporter](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/frr_exporter/package.toml#L3) | FRR metrics for Prometheus | 1.12.0 |
| [Telegraf](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/telegraf/package.toml#L3) | Collects and sends metrics | 1.28.3 |
| [Zabbix agent](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L266) | Zabbix monitoring | Not pinned |
| [bmon](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L386) | Live bandwidth display | Not pinned |
| [kdump-tools](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L114) | Kernel crash dumps | Not pinned |
| [smartmontools](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L366) | Disk health | Not pinned |
| [Nmap](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L463) | Path MTU test | Not pinned |
| [iputils](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L155) | Ping | Not pinned |
| [traceroute](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L357) | Traceroute | Not pinned |
| [MTR](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L397) | MTR | Not pinned |
| [tcpdump](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L359) | Packet capture | Not pinned |
| [iperf](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/debian/control#L376) | Bandwidth test | Not pinned |
| [perfSONAR OWAMP](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/owamp/package.toml#L3) | One-way and two-way delay measurement | 4.4.6 |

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
