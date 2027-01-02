# Command Equivalents

Vendor map last reviewed 21 December 2026. Check the family and session scope before a reset.

566 live Ze commands. 153 have vendor CLI today. 187 have been reviewed for migration intent. Vendor commands are curated migration hints, not exhaustive vendor CLI catalogs.

## Commands with vendor CLI

Each row covers one task.

| Task | Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Send all routes to a BGP peer again | `clear bgp rib out <selector>` | Daemon | `clear bgp neighbor <peer> soft` | - | `clear router bgp neighbor <peer> soft` | - | [details](clear-bgp-rib-out/) |
| Resend routes to a peer for one address family | `clear bgp rib out <selector> family <family>` | Daemon | - | `clear bgp ipv4 unicast <peer> soft out` IPv4 unicast example. | - | `reset bgp ipv4 <peer> soft out` IPv4 example. | [details](clear-bgp-rib-out/) |
| Clear the router's own DNS cache | `clear dns cache all` | Daemon | - | `clear host *` | - | - | [details](clear-dns-cache-all/) |
| Remove one name from the router's own DNS cache | `clear dns cache record <hostname>` | Daemon | - | `clear host <name>` | - | - | [details](clear-dns-cache-record/) |
| Clear the cache of the DNS resolver that serves the LAN | `clear dns resolver cache all` | Daemon | - | - | - | `reset dns forwarding all` | [details](clear-dns-resolver-cache-all/) |
| Clear the counters of every interface | `clear interface counters all` | Daemon | `clear interfaces statistics all` | `clear counters all` | - | `clear interfaces counters` | [details](clear-interface-counters-all/) |
| Clear the counters of one interface | `clear interface name <name> counters` | Daemon | `clear interfaces statistics <interface>` | `clear counters <interface>` | `clear port <port> statistics`<br>`clear router interface <name> statistics` | `clear interfaces ethernet <name> counters` VyOS 1.4 and 1.5. The rolling release uses clear interfaces counters ethernet <name>. | [details](clear-interface-name-counters/) |
| Clear IS-IS adjacencies | `clear isis adjacency all` | Daemon | `clear isis adjacency all` | - | `clear router isis adjacency` | - | [details](clear-isis-adjacency-all/) |
| Clear the IS-IS SPF run history | `clear isis counters` | Daemon | - | - | `clear router isis spf-log` | - | [details](clear-isis-counters/) |
| Disconnect every L2TP session | `clear l2tp session all` | Daemon | `clear services l2tp session all` | - | - | `reset vpn l2tp all` | [details](clear-l2tp-session-all/) |
| Close one L2TP session | `clear l2tp session id <session-id>` | Daemon | `clear services l2tp session local-session-id <session-id>` | - | - | - | [details](clear-l2tp-session-id/) |
| Disconnect the L2TP session of one user | `clear l2tp session user <username>` | Daemon | - | - | - | `reset vpn l2tp user <username>` | [details](clear-l2tp-session-user/) |
| Tear down every L2TP tunnel | `clear l2tp tunnel all` | Daemon | `clear services l2tp tunnel all` | - | - | - | [details](clear-l2tp-tunnel-all/) |
| Close one L2TP tunnel and its sessions | `clear l2tp tunnel id <tunnel-id>` | Daemon | `clear services l2tp tunnel local-tunnel-id <tunnel-id>` | - | `clear router l2tp tunnel <connection-id>` | - | [details](clear-l2tp-tunnel-id/) |
| Drop every OSPF adjacency and let it form again | `clear ospf neighbor all` | Daemon | `clear ospf neighbor all` | - | `clear router ospf neighbor` | - | [details](clear-ospf-neighbor-all/) |
| Reset OSPF: drop every adjacency and run SPF again | `clear ospf process all` | Daemon | - | `clear ospf process` | - | - | [details](clear-ospf-process-all/) |
| Tear down the IPsec security associations of every peer | `clear vpn ipsec sa all` | Daemon | `clear services ipsec-vpn ipsec security-associations`<br>`clear services ipsec-vpn ike security-associations` | `clear crypto ipsec sa all` | - | `reset vpn ipsec site-to-site all` | [details](clear-vpn-ipsec-sa-all/) |
| Tear down the IPsec security associations of one peer | `clear vpn ipsec sa peer <name>` | Daemon | `clear services ipsec-vpn ipsec security-associations remote-gateway <address>`<br>`clear services ipsec-vpn ike security-associations <peer-address>` | - | `clear ipsec tunnel <tunnel>` | `reset vpn ipsec site-to-site peer <peer>` | [details](clear-vpn-ipsec-sa-peer/) |
| Clear VRRP counters | `clear vrrp statistics all` | Daemon | `clear vrrp all` | `clear vrrp statistics` | `clear router vrrp statistics` | - | [details](clear-vrrp-statistics-all/) |
| Download a container image | `create container image reference <reference>` | Daemon | - | - | - | `add container image <image>` | [details](create-container-image-reference/) |
| Delete the stored container images | `delete container image all` | Daemon | - | - | - | `delete container image all` | [details](delete-container-image-all/) |
| Delete one container image | `delete container image digest <digest>` | Daemon | - | - | - | `delete container image <image-id>` | [details](delete-container-image-digest/) |
| Watch live traffic rates of every interface | `monitor interface rate` | Read-only | `monitor interface traffic` | `monitor interface` | - | `monitor bandwidth` | [details](monitor-interface-rate/) |
| Watch live traffic rates of one interface | `monitor interface rate \| limit name <name>` | Read-only | `monitor interface <interface>` | `monitor interface <interface>` | `monitor port <port> rate` | `monitor bandwidth interface <interface>` | [details](monitor-interface-rate/) |
| Ping until stopped | `monitor ping <destination>` | read-only, offline | `ping <host>` | - | - | `ping <host>` | [details](monitor-ping/) |
| Live traceroute with statistics per hop | `monitor traceroute <destination>` | read-only, offline | `traceroute monitor <host>` | - | - | `monitor traceroute <destination>` | [details](monitor-traceroute/) |
| Hard reset every BGP session | `request bgp reset all` | Daemon | `clear bgp neighbor all` | `clear bgp *` | `clear router bgp neighbor all` | `reset ip bgp all` | [details](request-bgp-reset-all/) |
| Reset whole external BGP sessions selected by address family. All families on each selected session disconnect. | `request bgp reset external <afi> <safi>` | Daemon | - | `clear bgp ipv4 unicast external` IPv4 unicast example. | - | `reset bgp ipv4 external` IPv4 peers. A hard reset drops the whole session. | [details](request-bgp-reset-external/) |
| Reset whole BGP sessions in a group for peers configured for the chosen family. All families on those sessions disconnect. | `request bgp reset peer-group hard <group> <afi> <safi>` | Daemon | - | - | - | `reset bgp ipv4 peer-group <group>` IPv4 example. | [details](request-bgp-reset-peer-group-hard/) |
| Soft reset the members of a BGP peer group in both directions | `request bgp reset peer-group soft both <group> <afi> <safi>` | Daemon | - | - | - | `reset bgp ipv4 peer-group <group> soft` IPv4 example. | [details](request-bgp-reset-peer-group-soft-both/) |
| Ask the members of a BGP peer group to send their routes again | `request bgp reset peer-group soft in <group> <afi> <safi>` | Daemon | - | - | - | `reset bgp ipv4 peer-group <group> soft in` IPv4 example. | [details](request-bgp-reset-peer-group-soft-in/) |
| Send routes again to the members of a BGP peer group | `request bgp reset peer-group soft out <group> <afi> <safi>` | Daemon | - | - | - | `reset bgp ipv4 peer-group <group> soft out` IPv4 example. | [details](request-bgp-reset-peer-group-soft-out/) |
| Copy the running configuration to another location | `request config archive <name>` | Daemon | - | `save configuration running <device:path>` (configuration mode) | `admin save <url>` | `save <url>` (configuration mode) | [details](request-config-archive/) |
| Restart a container | `request container restart name <name>` | Daemon | - | `appmgr application stop name <name>`<br>`appmgr application start name <name>` | - | `restart container <name>` | [details](request-container-restart-name/) |
| Ask one BGP peer to send all its routes again | `request peer <selector> clear soft` | Daemon | `clear bgp neighbor <peer> soft-inbound` | - | `clear router bgp neighbor <peer> soft-route-refresh` | - | [details](request-peer-clear-soft/) |
| Ask a BGP peer to send the routes of one address family again | `request peer <selector> refresh <family>` | Daemon | - | `clear bgp ipv4 unicast <peer> soft in` IPv4 unicast example. | `clear router bgp neighbor <peer> soft-route-refresh <family>` | `reset bgp ipv4 <peer> soft in` IPv4 example. | [details](request-peer-refresh/) |
| Close the session with one BGP peer so that it starts again | `request peer <selector> teardown <cease-subcode>` | Daemon | `clear bgp neighbor <peer>` | `clear bgp <peer>` | `clear router bgp neighbor <peer>` | `reset bgp ipv4 <peer>` | [details](request-peer-teardown/) |
| Reboot the system | `request reboot` | Daemon | `request system reboot` | `hw-module location all reload` | `admin reboot` | `reboot` | [details](request-reboot/) |
| Collect the data a support team asks for | `request support archive` | daemon, offline | `request support information` | `show tech-support` | `admin tech-support <file-url>` | `generate tech-support archive <archive>` | [details](request-support-archive/) |
| Generate a WireGuard key pair | `request wireguard keypair` | daemon, offline | - | - | - | `generate pki wireguard key-pair` | [details](request-wireguard-keypair/) |
| IPv4 addresses of a name | `resolve dns a <hostname>` | Read-only | `show host <hostname>` | - | - | `show host lookup <hostname>` | [details](resolve-dns-a/) |
| IPv6 addresses of a name | `resolve dns aaaa <hostname>` | Read-only | - | - | - | `show host lookup <hostname>` Also prints the IPv4 addresses and mail servers. | [details](resolve-dns-aaaa/) |
| Name of an IP address | `resolve dns ptr <ip-address>` | Read-only | `show host <address>` | - | - | `show host lookup <address>` | [details](resolve-dns-ptr/) |
| Ping a host from a chosen source address | `resolve ping <destination> source <source>` | Read-only | `ping <host> source <address> count <count>` | `ping <host> source <address>` | `ping <host> source <address>` | - | [details](resolve-ping/) |
| Trace the path to a host from a chosen source address | `resolve traceroute <destination> source <source>` | Read-only | `traceroute <host> source <address>` | `traceroute <host> source <address>` | `traceroute <host> source <address>` | - | [details](resolve-traceroute/) |
| Check whether TACACS+ accounting records are being lost | `show aaa accounting` | Read-only | - | `show tacacs counters` | - | - | [details](show-aaa-accounting/) |
| Show the IPv4 ARP table | `show arp` | Read-only | `show arp` | `show arp` | `show router arp` | `show arp` | [details](show-arp/) |
| BFD sessions and their state | `show bfd` | Read-only | `show bfd session` | `show bfd session` | `show router bfd session` | `show bfd peers` | [details](show-bfd/) |
| BFD session with one peer | `show bfd \| limit address <peer>` | Read-only | `show bfd session address <peer>` | - | `show router bfd session src <local-address> dest <peer>` | `show bfd peer <peer>` | [details](show-bfd/) |
| BFD timer profiles | `show bfd profile` | Read-only | - | - | `show router bfd bfd-template` | - | [details](show-bfd-profile/) |
| Show the BGP router ID, local AS and peer summary | `show bgp \| summary` | Read-only | `show bgp summary` | `show bgp summary` | `show router bgp summary` | `show bgp ipv4 summary` | [details](show-bgp/) |
| List BGP peers and their session states | `show bgp peer` | Read-only | `show bgp summary` | `show bgp summary` | `show router bgp summary` | `show bgp ipv4 summary` | [details](show-bgp-peer/) |
| Show everything about one BGP peer | `show bgp peer \| limit ip <peer>` | Read-only | `show bgp neighbor <peer>` | `show bgp neighbors <peer>` | `show router bgp neighbor <peer>` | `show bgp ipv4 neighbors <peer>` | [details](show-bgp-peer/) |
| Show the capabilities negotiated with one BGP peer | `show bgp peer \| limit ip <peer> \| capabilities` | Read-only | `show bgp neighbor <peer>` | `show bgp neighbors <peer>` | `show router bgp neighbor <peer>` | `show bgp ipv4 neighbors <peer>` | [details](show-bgp-peer/) |
| Show the RPKI validation counters | `show bgp rpki \| summary` | Read-only | `show validation statistics` | - | - | - | [details](show-bgp-rpki/) |
| Show the sessions with the RPKI cache servers | `show bgp rpki \| cache` | Read-only | `show validation session` | `show bgp rpki server summary` | `show router origin-validation rpki-session` | `show rpki cache-connection` | [details](show-bgp-rpki/) |
| List the ROAs received from the RPKI cache servers | `show bgp rpki \| roas` | Read-only | `show validation database` | `show bgp rpki table ipv4` | `show router origin-validation database` | `show rpki prefix-table` | [details](show-bgp-rpki/) |
| ROA records for one prefix | `show bgp rpki \| roas \| limit prefix <prefix>` | Read-only | `show validation database record <prefix>` | `show bgp rpki table <prefix> max <length>` | `show router origin-validation database <prefix>` | - | [details](show-bgp-rpki/) |
| Show the BMP collectors this router sends to | `show bmp \| collectors` | Read-only | `show bgp bmp` | `show bgp bmp summary` | `show router bmp station` | - | [details](show-bmp/) |
| Capture packets on an interface | `show capture interface <iface>` | Read-only | `monitor traffic interface <interface>` | - | - | `monitor traffic interface <interface>` | [details](show-capture-interface/) |
| Show the class-of-service marking maps | `show class-of-service` | Read-only | `show class-of-service classifier`<br>`show class-of-service rewrite-rule` | - | `show qos network <policy-id> detail` | - | [details](show-class-of-service/) |
| Print a stored configuration revision | `show config cat \| limit id <id>` | read-only, offline | `show system rollback <number>` | - | - | `show system commit file <number>` | [details](show-config-cat/) |
| Compare a stored revision or a file with another configuration | `show config diff <from> <to>` | read-only, offline | `show system rollback <number> compare <number>`<br>`file compare files <file> <file>` | - | `admin compare <source> to <source>` | `show system commit diff <number>` | [details](show-config-diff/) |
| List the stored revisions of the configuration | `show config history <file>` | read-only, offline | `show system commit` | `show configuration commit list` | `show system management-interface commit-history` | `show system commit` | [details](show-config-history/) |
| Show the running configuration | `show config running` | Read-only | `show configuration` | `show running-config` | `admin show configuration` | `show configuration` | [details](show-config-running/) |
| Check a configuration file without applying it | `show config validation <file>` | read-only, offline | `test configuration <file>` | - | - | - | [details](show-config-validation/) |
| Check the configuration being edited before you commit it | `show config validation <file> pending` | read-only, offline | `commit check` (configuration mode) | - | `validate` (configuration mode) | - | [details](show-config-validation/) |
| List the stored container images | `show container image list` | Read-only | - | - | - | `show container image` | [details](show-container-image-list/) |
| List the containers and their state | `show container list` | Read-only | - | `show appmgr application-table` | - | `show container` | [details](show-container-list/) |
| Show the output of a container | `show container log \| limit name <name>` | Read-only | - | `show appmgr application name <name> logs` | - | `show container log <name>` | [details](show-container-log/) |
| List the container networks | `show container network list` | Read-only | - | - | - | `show container network` | [details](show-container-network-list/) |
| List crash reports | `show crashes` | Read-only | `show system core-dumps` | `show context` | - | - | [details](show-crashes/) |
| Names in the router's own DNS cache | `show dns cache list` | Read-only | - | `show hosts` | - | - | [details](show-dns-cache-list/) |
| One name in the router's own DNS cache | `show dns cache record \| limit name <name>` | Read-only | - | `show hosts <name>` | - | - | [details](show-dns-cache-record/) |
| Look up a name in the DNS | `show dns lookup <hostname>` | Read-only | `show host <hostname>` | - | - | `show host lookup <hostname>` | [details](show-dns-lookup/) |
| Show the cache counters of the DNS resolver that serves the LAN | `show dns resolver` | Read-only | - | - | - | `show dns forwarding statistics` | [details](show-dns-resolver/) |
| Show the address and port groups firewall rules use | `show firewall group` | Read-only | - | `show object-group network ipv4 <name>`<br>`show object-group port <name>` | `show filter match-list ip-prefix-list`<br>`show filter match-list port-list` | `show firewall group` | [details](show-firewall-group/) |
| Show the firewall rules and their counters | `show firewall ruleset` | Read-only | `show firewall` | `show access-lists ipv4` | `show filter ip <filter-id>` | `show firewall` | [details](show-firewall-ruleset/) |
| Check that flow records are being exported | `show flow export` | Read-only | `show services accounting flow` | `show flow exporter <exporter> location <node>` | `show cflowd collector` | - | [details](show-flow-export/) |
| Show recent traffic flow records | `show flow recent` | Read-only | `show services accounting flow-detail` | `show flow monitor <monitor> cache location <node>` | - | `show flow-accounting` | [details](show-flow-recent/) |
| Show the state of the gNMI server | `show gnmi` | Read-only | - | - | `show system grpc` | - | [details](show-gnmi/) |
| Time since the machine booted | `show host \| get host` | Read-only | `show system uptime` | `show version` | `show uptime` | `show system uptime` | [details](show-host/) |
| Processor model, cores and features | `show host \| cpu` | Read-only | - | - | - | `show hardware cpu` | [details](show-host/) |
| Memory of the machine, total and free | `show host \| memory` | Read-only | `show system memory` | `show memory summary` | `show system memory-pools` | `show system memory` | [details](show-host/) |
| List the interfaces, one line each | `show interface \| summary` | read-only, offline | `show interfaces terse` | `show interfaces brief` | `show port`<br>`show router interface` | `show interfaces` | [details](show-interface/) |
| Show every interface with its state and addresses | `show interface` | read-only, offline | `show interfaces` | `show interfaces` | `show port detail` | `show interfaces detail` | [details](show-interface/) |
| Show everything about one interface | `show interface \| limit name <name> \| extensive` | read-only, offline | `show interfaces <interface> extensive` | `show interfaces <interface>` | `show port <port> detail`<br>`show router interface <name> detail` | `show interfaces ethernet <name>` | [details](show-interface/) |
| Show the traffic counters of the interfaces | `show interface \| counters` | read-only, offline | `show interfaces statistics <interface>` | - | `show port statistics` | `show interfaces counters` | [details](show-interface/) |
| Find the interfaces with errors or drops | `show interface \| errors` | read-only, offline | `show interfaces statistics <interface>` | - | - | - | [details](show-interface/) |
| PPPoE client session state | `show interface pppoe-client` | Read-only | `show pppoe interfaces` | - | - | `show interfaces pppoe <interface>` | [details](show-interface-pppoe-client/) |
| IS-IS overview | `show isis` | Read-only | `show isis overview` | `show isis protocol` | `show router isis status` | `show isis summary` | [details](show-isis/) |
| IS-IS link-state database, one line for each LSP | `show isis database` | Read-only | `show isis database` | `show isis database` | `show router isis database` | `show isis database` | [details](show-isis-database/) |
| IS-IS link-state database with the content of each LSP | `show isis database \| recursive` | Read-only | `show isis database extensive` | `show isis database detail` | `show router isis database detail` | `show isis database detail` | [details](show-isis-database/) |
| IS-IS system ID to hostname mapping | `show isis hostname` | Read-only | `show isis hostname` | `show isis hostname` | `show router isis hostname` | `show isis hostname` | [details](show-isis-hostname/) |
| Interfaces that run IS-IS | `show isis interface` | Read-only | `show isis interface` | `show isis interface` | `show router isis interface` | `show isis interface detail` | [details](show-isis-interface/) |
| IS-IS neighbors and their state | `show isis neighbor` | Read-only | `show isis adjacency` | `show isis neighbors` | `show router isis adjacency` | `show isis neighbor` | [details](show-isis-neighbor/) |
| IS-IS SPF run history | `show isis spf-log` | Read-only | `show isis spf log` | `show isis spf-log` | `show router isis spf-log` | - | [details](show-isis-spf-log/) |
| L2TP tunnel and session totals | `show l2tp` | Read-only | `show services l2tp summary` | - | `show router l2tp statistics` | `show l2tp-server statistics` | [details](show-l2tp/) |
| L2TP protocol counters | `show l2tp \| statistics` | Read-only | `show services l2tp summary statistics` | `show l2tpv2 statistics` | - | - | [details](show-l2tp/) |
| Show the subscriber address pools and how much of them is in use | `show l2tp pool` | Read-only | `show network-access aaa statistics address-assignment pool <pool>` | `show pool ipv4 name <pool>`<br>`show pool ipv6 name <pool>` | - | - | [details](show-l2tp-pool/) |
| List the L2TP sessions | `show l2tp session` | Read-only | `show services l2tp session` | `show l2tpv2 session` | `show router l2tp session` | `show l2tp-server sessions` | [details](show-l2tp-session/) |
| List the L2TP tunnels | `show l2tp tunnel` | Read-only | `show services l2tp tunnel` | `show l2tpv2 tunnel` | `show router l2tp tunnel` | - | [details](show-l2tp-tunnel/) |
| LDP label bindings for each prefix | `show ldp binding` | Read-only | `show ldp database` | `show mpls ldp bindings` | `show router ldp bindings` | `show mpls ldp binding` | [details](show-ldp-binding/) |
| LDP neighbors and the state of their sessions | `show ldp neighbor` | Read-only | `show ldp session` | `show mpls ldp neighbor` | `show router ldp session` | `show mpls ldp neighbor` | [details](show-ldp-neighbor/) |
| Recent log messages | `show log recent` | Read-only | `show log messages` | `show logging` | `show log log-id <log-id>` | `show log` | [details](show-log-recent/) |
| MPLS label forwarding table | `show mpls forwarding` | Read-only | `show route forwarding-table family mpls` | `show mpls forwarding` | - | `show mpls table` | [details](show-mpls-forwarding/) |
| Show the IPv6 neighbor cache | `show neighbor \| limit family ipv6` | Read-only | `show ipv6 neighbors` | `show ipv6 neighbors` | `show router neighbor` | `show ipv6 neighbors` | [details](show-neighbor/) |
| OSPFv2 overview: router ID, areas and router role | `show ospf` | Read-only | `show ospf overview` | `show ospf` | `show router ospf status` | `show ip ospf` | [details](show-ospf/) |
| Routes to OSPF area border and AS boundary routers | `show ospf border-routers` | Read-only | `show ospf route abr`<br>`show ospf route asbr` | `show ospf border-routers` | - | `show ip ospf border-routers` | [details](show-ospf-border-routers/) |
| OSPFv2 link-state database | `show ospf database` | Read-only | `show ospf database` | `show ospf database` | `show router ospf database` | `show ip ospf database` | [details](show-ospf-database/) |
| OSPF opaque LSAs of an area | `show ospf database \| limit type opaque-area` | Read-only | `show ospf database opaque-area` | `show ospf database opaque-area` | `show router ospf opaque-database area <area>` | `show ip ospf database opaque-area` | [details](show-ospf-database/) |
| OSPFv2 graceful restart in progress | `show ospf graceful-restart` | Read-only | - | - | - | `show ip ospf graceful-restart helper` | [details](show-ospf-graceful-restart/) |
| OSPFv2 interface state | `show ospf interface` | Read-only | `show ospf interface` | `show ospf interface` | `show router ospf interface` | `show ip ospf interface` | [details](show-ospf-interface/) |
| OSPFv3 overview: running instances and their router IDs | `show ospf ipv6` | Read-only | `show ospf3 overview` | `show ospfv3` | `show router ospf3 status` | `show ipv6 ospfv3` | [details](show-ospf-ipv6/) |
| OSPFv3 link-state database | `show ospf ipv6 database` | Read-only | `show ospf3 database` | `show ospfv3 database` | `show router ospf3 database` | `show ipv6 ospfv3 database` | [details](show-ospf-ipv6-database/) |
| OSPFv3 graceful restart in progress | `show ospf ipv6 graceful-restart` | Read-only | - | - | - | `show ipv6 ospfv3 graceful-restart helper` | [details](show-ospf-ipv6-graceful-restart/) |
| OSPFv3 interface state | `show ospf ipv6 interface \| recursive` | Read-only | `show ospf3 interface` | `show ospfv3 interface` | `show router ospf3 interface` | `show ipv6 ospfv3 interface` | [details](show-ospf-ipv6-interface/) |
| OSPFv3 neighbors and their state | `show ospf ipv6 neighbor` | Read-only | `show ospf3 neighbor` | `show ospfv3 neighbor` | `show router ospf3 neighbor` | `show ipv6 ospfv3 neighbor` | [details](show-ospf-ipv6-neighbor/) |
| OSPFv3 segment routing labels of this router | `show ospf ipv6 segment-routing` | Read-only | - | - | `show router ospf3 prefix-sids adv-router <router-id>` | - | [details](show-ospf-ipv6-segment-routing/) |
| Recent OSPFv3 SPF runs | `show ospf ipv6 spf` | Read-only | `show ospf3 log` | - | `show router ospf3 spf` | - | [details](show-ospf-ipv6-spf/) |
| OSPF and LDP synchronization state | `show ospf ldp-sync` | Read-only | `show ospf interface extensive` | `show mpls ldp igp sync` | `show router ospf interface detail` | `show ip ospf mpls ldp-sync` | [details](show-ospf-ldp-sync/) |
| OSPFv2 neighbors and their state | `show ospf neighbor` | Read-only | `show ospf neighbor` | `show ospf neighbor` | `show router ospf neighbor` | `show ip ospf neighbor` | [details](show-ospf-neighbor/) |
| OSPFv2 segment routing labels of this router | `show ospf segment-routing` | Read-only | - | - | `show router ospf prefix-sids adv-router <router-id>` | - | [details](show-ospf-segment-routing/) |
| Recent OSPFv2 SPF runs | `show ospf spf` | Read-only | `show ospf log` | - | `show router ospf spf` | - | [details](show-ospf-spf/) |
| Traffic engineering database learned from OSPF | `show ospf te-database` | Read-only | `show ted database` | `show mpls traffic-eng topology` | `tools dump router te-database ospf` | - | [details](show-ospf-te-database/) |
| OSPF virtual links | `show ospf virtual-links` | Read-only | `show ospf interface detail` | `show ospf virtual-links` | `show router ospf virtual-link` | - | [details](show-ospf-virtual-links/) |
| Ping a host a few times | `show ping <destination>` | read-only, offline | `ping <host> count <count>` | `ping <host>` | `ping <host>` | `ping <host> count <count>` | [details](show-ping/) |
| Details of one certificate | `show pki certificate \| limit name <name>` | Read-only | `show security pki local-certificate certificate-id <name> detail` | - | - | `show pki certificate <name>` | [details](show-pki-certificate/) |
| Show the fingerprint of a certificate | `show pki certificate fingerprint \| limit name <name>` | Read-only | `show security pki local-certificate detail certificate-id <certificate>` | - | - | `show pki certificate <name> fingerprint sha256` | [details](show-pki-certificate-fingerprint/) |
| List the certificates | `show pki certificates` | Read-only | `show security pki local-certificate`<br>`show security pki ca-certificate` | `show crypto ca certificates` | - | `show pki certificate`<br>`show pki ca` | [details](show-pki-certificates/) |
| Import and export policies applied to a BGP peer | `show policy chain \| limit peer <peer>` | Read-only | `show bgp neighbor <peer>` | `show bgp neighbors <peer>` | `show router bgp neighbor <peer>` | `show bgp ipv4 neighbors <peer>` | [details](show-policy-chain/) |
| List the configured routing policies | `show policy list` | Read-only | `show policy` | `show rpl route-policy brief` | `show router policy` | `show route-map` | [details](show-policy-list/) |
| Show the policy-based routing rules | `show policy routes` | Read-only | - | - | - | `show policy route` | [details](show-policy-routes/) |
| Dry-run a BGP routing policy | `show policy test <import\|export> update <hex> \| limit peer <peer>` | Read-only | `test policy <policy> <prefix>` | `show bgp policy route-policy <policy>` | `show router bgp policy-test <policy> family ipv4 prefix <prefix>` | - | [details](show-policy-test/) |
| PPPoE protocol message counters | `show pppoe \| statistics` | Read-only | `show pppoe statistics` | `show pppoe statistics location <node-id>` | `show service id <service-id> pppoe statistics` | `show pppoe-server statistics` | [details](show-pppoe/) |
| Interfaces that accept PPPoE subscribers | `show pppoe interfaces` | Read-only | `show pppoe underlying-interfaces detail` | `show pppoe summary per-access-interface location <node>` | - | `show pppoe-server interfaces` | [details](show-pppoe-interfaces/) |
| List the PPPoE subscriber sessions | `show pppoe session` | Read-only | `show pppoe sessions` | `show pppoe interfaces all` | `show service id <service-id> pppoe session` | `show pppoe-server sessions` | [details](show-pppoe-session/) |
| Routes one BGP peer sent, before import policy | `show rib \| limit protocol bgp \| limit peer <peer> \| pre-policy` | Read-only | `show route receive-protocol bgp <peer>` | `show bgp neighbors <peer> received routes` | - | `show bgp ipv4 neighbors <peer> received-routes` | [details](show-rib/) |
| Routes accepted from one BGP peer | `show rib \| limit protocol bgp \| limit peer <peer> \| received` | Read-only | - | `show bgp neighbors <peer> routes` | - | `show bgp ipv4 neighbors <peer> routes` | [details](show-rib/) |
| Routes advertised to one BGP peer | `show rib \| limit protocol bgp \| limit peer <peer> \| advertised` | Read-only | `show route advertising-protocol bgp <peer>` | `show bgp neighbors <peer> advertised-routes` | `show router bgp neighbor <peer> advertised-routes` | `show bgp ipv4 neighbors <peer> advertised-routes` | [details](show-rib/) |
| List every BGP path, the best ones and the others | `show rib \| limit protocol bgp \| candidates` | Read-only | `show route protocol bgp` | `show bgp ipv4 unicast` | `show router bgp routes` | `show bgp ipv4` | [details](show-rib/) |
| List BGP routes selected in the system routing table | `show rib \| best \| where protocol == bgp` | Read-only | - | `show route bgp` | `show router route-table protocol bgp` | `show ip route bgp` IPv4 routing table. | [details](show-rib/) |
| Show the BGP paths for one prefix | `show rib \| limit protocol bgp \| limit exact <prefix> \| candidates` | Read-only | `show route protocol bgp <prefix>` | `show bgp ipv4 unicast <prefix>` | `show router bgp routes <prefix>` | `show bgp ipv4 <prefix>` | [details](show-rib/) |
| Show the routing table | `show rib \| best` | Read-only | `show route` | `show route` | `show router route-table` | `show ip route` | [details](show-rib/) |
| Find the route for an address in the routing table | `show rib \| limit longest-match <address>` | Read-only | `show route best <address>`<br>`show route <address>` | `show route <address>` | `show router route-table <address>` | `show ip route <address>` | [details](show-rib/) |
| List the static routes | `show rib \| limit protocol static` | Read-only | `show route protocol static` | `show route static` | `show router static-route` | `show ip route static` | [details](show-rib/) |
| Routes computed by IS-IS | `show rib \| limit protocol isis` | Read-only | `show isis route` | `show isis route` | `show router isis routes` | `show isis route` | [details](show-rib/) |
| Route counts by protocol | `show rib \| totals` | Read-only | `show route summary` | `show route summary` | `show router route-table summary` | `show ip route summary` | [details](show-rib/) |
| Connected routes | `show rib \| limit protocol connected` | Read-only | `show route protocol direct` | `show route connected` | `show router route-table protocol local` | `show ip route connected` | [details](show-rib/) |
| IPv4 routes computed by OSPF | `show rib \| limit protocol ospf \| limit family ipv4/unicast` | Read-only | `show ospf route` | `show ospf routes` | `show router ospf routes` | `show ip ospf route` | [details](show-rib/) |
| IPv6 routes computed by OSPFv3 | `show rib \| limit protocol ospf \| limit family ipv6/unicast` | Read-only | `show ospf3 route` | `show ospfv3 routes` | `show router ospf3 routes` | `show ipv6 ospfv3 route` | [details](show-rib/) |
| Next hops and how they resolve | `show rib nexthop` | Read-only | `show route resolution` | `show rib next-hop` | `show router bgp next-hop` | `show ip nht` | [details](show-rib-nexthop/) |
| Show the system forwarding table | `show route` | Read-only | `show route forwarding-table` | `show cef` | `show router fib <slot>` | `show ip route forward` | [details](show-route/) |
| Ask which installed route a packet to an address takes | `show route lookup <ip>` | Read-only | `show route forwarding-table destination <address>` | `show cef <address>` | - | - | [details](show-route-lookup/) |
| RSVP-TE fast reroute protection | `show rsvp-te fast-reroute` | Read-only | `show rsvp session bypass` | `show mpls traffic-eng fast-reroute database` | `show router mpls bypass-tunnel` | - | [details](show-rsvp-te-fast-reroute/) |
| RSVP-TE bandwidth per interface | `show rsvp-te interface` | Read-only | `show rsvp interface` | `show rsvp interface` | `show router rsvp interface` | - | [details](show-rsvp-te-interface/) |
| RSVP-TE LSPs that start at, cross or end at this router | `show rsvp-te lsp` | Read-only | `show rsvp session` | `show rsvp session` | `show router rsvp session` | - | [details](show-rsvp-te-lsp/) |
| RSVP-TE tunnels that start at this router | `show rsvp-te tunnel` | Read-only | `show mpls lsp` | `show mpls traffic-eng tunnels` | `show router mpls lsp` | - | [details](show-rsvp-te-tunnel/) |
| Show disk health from SMART data | `show storage smart` | Read-only | - | - | - | `show hardware storage smart <disk>` | [details](show-storage-smart/) |
| Active subscriber sessions of every access type | `show subscriber` | Read-only | `show subscribers` | `show subscriber session all` | `show service active-subscribers` | `show pppoe-server sessions`<br>`show l2tp-server sessions`<br>`show ipoe-server sessions` | [details](show-subscriber/) |
| Show how full the connection tracking table is | `show system conntrack` | Read-only | `show services stateful-firewall flows count` | - | - | - | [details](show-system-conntrack/) |
| Current date and time of the system | `show system date` | Read-only | `show system uptime` | `show clock` | `show system time` | `show date` | [details](show-system-date/) |
| Show the DNS servers the router uses | `show system dns` | Read-only | - | `show hosts` | `show router dns` | - | [details](show-system-dns/) |
| Show the kernel log | `show system kernel log` | Read-only | - | - | - | `show log kernel` | [details](show-system-kernel-log/) |
| NTP synchronization state of the system clock | `show system ntp` | Read-only | `show ntp status` | `show ntp status` | `show system ntp` | `show ntp system` | [details](show-system-ntp/) |
| NTP servers and the clock offset to each | `show system ntp peers` | Read-only | `show ntp associations` | `show ntp associations` | `show system ntp servers` | `show ntp` | [details](show-system-ntp-peers/) |
| List the open TCP and UDP sockets | `show system sockets` | Read-only | `show system connections` | `show tcp brief`<br>`show udp brief` | `show system connections` | `show system connections` | [details](show-system-sockets/) |
| Show whether a newer software version is available | `show system update` | Read-only | - | - | - | `show system updates` | [details](show-system-update/) |
| Show the history of software updates | `show system update history` | Read-only | - | `show install log` | - | - | [details](show-system-update-history/) |
| Check that a remote TCP port answers | `show tcp-check <host> <port>` | Read-only | `telnet <host> port <port>` | `telnet <host> <port>` | `telnet <host> <port>` | `telnet to <host> port <port>` VyOS 1.4 and 1.5. The rolling release uses execute telnet to <host> port <port>. | [details](show-tcp-check/) |
| Trace the path to a host | `show traceroute <destination>` | read-only, offline | `traceroute <host>` | `traceroute <host>` | `traceroute <host>` | `traceroute <host>` | [details](show-traceroute/) |
| Show the shaping and queue counters of one interface | `show traffic control \| limit name <interface>` | Read-only | `show class-of-service interface <interface>`<br>`show interfaces queue <interface>` | `show policy-map interface <interface>` | `show qos scheduler-hierarchy port <port>` | - | [details](show-traffic-control/) |
| Time since the routing software started | `show uptime` | Read-only | `show system uptime` | - | - | - | [details](show-uptime/) |
| Software version | `show version` | read-only, offline | `show version` | `show version` | `show version` | `show version` | [details](show-version/) |
| List the software versions installed on the router | `show version list` | read-only, offline | - | `show install active`<br>`show install inactive` | - | `show system image` | [details](show-version-list/) |
| Show the IKE and IPsec security associations | `show vpn ipsec` | Read-only | `show services ipsec-vpn ike security-associations`<br>`show services ipsec-vpn ipsec security-associations` | `show crypto ipsec sa` | `show ipsec tunnel` | `show vpn ike sa`<br>`show vpn ipsec sa` | [details](show-vpn-ipsec/) |
| Check that the IPsec service is running | `show vpn ipsec \| status` | Read-only | - | - | - | `show vpn ipsec status` | [details](show-vpn-ipsec/) |
| Show the IPsec policies installed in the kernel | `show vpn ipsec dataplane policy` | Read-only | - | - | - | `show vpn ipsec policy` | [details](show-vpn-ipsec-dataplane-policy/) |
| Show the IPsec SAs installed in the kernel | `show vpn ipsec dataplane sa` | Read-only | - | - | - | `show vpn ipsec state` | [details](show-vpn-ipsec-dataplane-sa/) |
| VRRP virtual router state | `show vrrp` | Read-only | `show vrrp` | `show vrrp` | `show router vrrp instance` | `show vrrp` | [details](show-vrrp/) |
| VRRP advertisement and error counters | `show vrrp \| statistics` | Read-only | `show vrrp extensive` | `show vrrp statistics` | `show router vrrp statistics` | `show vrrp statistics` | [details](show-vrrp/) |
| Fetch the image of a container again | `update container image name <name>` | Daemon | - | - | - | `update container image <name>` | [details](update-container-image-name/) |
| Install a software update and restart into it | `update system firmware apply` | Daemon | `request system software add <package> reboot` | `install add source <path> <file> activate`<br>`install commit` | - | `add system image <url>`<br>`reboot` | [details](update-system-firmware-apply/) |
| Ask the update server for a newer software version now | `update system firmware check` | Daemon | - | - | - | `show system updates` | [details](update-system-firmware-check/) |
| Prepare a software update without restarting | `update system firmware download` | Daemon | `request system software add <package>` | `install add source <path> <file>` | - | `add system image <url>` | [details](update-system-firmware-download/) |
| Switch to a software update that is already downloaded | `update system firmware restart` | Daemon | - | `install activate <package>`<br>`install commit` | - | - | [details](update-system-firmware-restart/) |

## Configuration statements and editor commands

In the Ze editor, use set to edit the candidate configuration, show | compare to review it and commit now to apply it. Outside the editor, create interface and set sysctl act immediately. Use request commit start <name> to queue BGP updates and request commit end <name> to send them.

| Task | Ze | Junos MX | IOS XR | SR OS | VyOS |
| --- | --- | --- | --- | --- | --- |
| Shut a BGP peer down | `set bgp peer <name> shutdown` | `set protocols bgp group <group> neighbor <peer> shutdown` | `router bgp <as-number> neighbor <peer> shutdown` | `configure router bgp neighbor <peer> admin-state disable` MD-CLI. | `set protocols bgp neighbor <peer> shutdown` |
| Add a VLAN subinterface | `set interface ethernet <interface> unit <vlan-id> vlan-id <vlan-id>` | `set interfaces <interface> unit <unit> vlan-id <vlan-id>` | `interface <interface>.<subinterface>`<br>`encapsulation dot1q <vlan-id>` | `configure router interface <name> port <port>:<vlan-id>` Classic CLI. | `set interfaces ethernet <interface> vif <vlan-id>` |
| Add an IPv4 address to an interface | `set interface ethernet <interface> unit <unit> ipv4 address <prefix>` | `set interfaces <interface> unit <unit> family inet address <prefix>` | `ipv4 address <address> <mask>` | `configure router interface <name> address <prefix>` Classic CLI. | `set interfaces ethernet <interface> address <prefix>` |
| Add an IPv6 address to an interface | `set interface ethernet <interface> unit <unit> ipv6 address <prefix>` | `set interfaces <interface> unit <unit> family inet6 address <prefix>` | `ipv6 address <prefix>` | `configure router interface <name> ipv6 address <prefix>` Classic CLI. | `set interfaces ethernet <interface> address <prefix>` |
| Add a member interface to a bridge | `set interface bridge <bridge> member <interface>` | `set bridge-domains <bridge> interface <interface>` | - | - | `set interfaces bridge <bridge> member interface <interface>` |
| Create a dummy interface with an IPv4 address | `set interface dummy <interface> unit 0 ipv4 address <prefix>` | - | - | - | `set interfaces dummy <interface> address <address>` |
| Set a kernel parameter | `set sysctl setting <key> value <value>` | - | - | - | `set system sysctl parameter <parameter> value <value>` |
| Compare the candidate configuration with the committed one | `show \| compare` | `show \| compare` | `show commit changes diff` | `compare` MD-CLI. | `compare` |
| Commit the candidate configuration | `commit now` | `commit` | `commit` | `commit` MD-CLI. | `commit` |

## Full live command catalog

Only direct matches appear here. For filtered views, see the tasks above.


### clear

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `clear bgp healthcheck <name>` | Daemon | - | - | - | - | [details](clear-bgp-healthcheck/) |
| `clear bgp rib advertised <selector>` | Daemon | - | - | - | - | [details](clear-bgp-rib-advertised/) |
| `clear bgp rib in <selector>` | Daemon | - | - | - | - | [details](clear-bgp-rib-in/) |
| `clear bgp rib out <selector>` | Daemon | `clear bgp neighbor <peer> soft` | - | `clear router bgp neighbor <peer> soft` | - | [details](clear-bgp-rib-out/) |
| `clear bgp rib out-excluding-owner owner <owner>` | Daemon | - | - | - | - | [details](clear-bgp-rib-out-excluding-owner/) |
| `clear container layer name <name>` | Daemon | - | - | - | - | [details](clear-container-layer-name/) |
| `clear cymru cache address <ip-address>` | Daemon | - | - | - | - | [details](clear-cymru-cache-address/) |
| `clear cymru cache all` | Daemon | - | - | - | - | [details](clear-cymru-cache-all/) |
| `clear debug` | daemon, offline | - | - | - | - | [details](clear-debug/) |
| `clear dns cache all` | Daemon | - | `clear host *` | - | - | [details](clear-dns-cache-all/) |
| `clear dns cache record <hostname>` | Daemon | - | `clear host <name>` | - | - | [details](clear-dns-cache-record/) |
| `clear dns cache stats` | Daemon | - | - | - | - | [details](clear-dns-cache-stats/) |
| `clear dns resolver cache all` | Daemon | - | - | - | `reset dns forwarding all` | [details](clear-dns-resolver-cache-all/) |
| `clear interface counters all` | Daemon | `clear interfaces statistics all` | `clear counters all` | - | `clear interfaces counters` | [details](clear-interface-counters-all/) |
| `clear interface name <name> counters` | Daemon | `clear interfaces statistics <interface>` | `clear counters <interface>` | `clear port <port> statistics`<br>`clear router interface <name> statistics` | `clear interfaces ethernet <name> counters` VyOS 1.4 and 1.5. The rolling release uses clear interfaces counters ethernet <name>. | [details](clear-interface-name-counters/) |
| `clear irr as-set <as-set>` | Daemon | - | - | - | - | [details](clear-irr-as-set/) |
| `clear irr asn <asn>` | Daemon | - | - | - | - | [details](clear-irr-asn/) |
| `clear irr cache all` | Daemon | - | - | - | - | [details](clear-irr-cache-all/) |
| `clear irr cache as-set <as-set>` | Daemon | - | - | - | - | [details](clear-irr-cache-as-set/) |
| `clear isis adjacency all` | Daemon | `clear isis adjacency all` | - | `clear router isis adjacency` | - | [details](clear-isis-adjacency-all/) |
| `clear isis counters` | Daemon | - | - | `clear router isis spf-log` | - | [details](clear-isis-counters/) |
| `clear l2tp session address <assigned-address>` | Daemon | - | - | - | - | [details](clear-l2tp-session-address/) |
| `clear l2tp session all` | Daemon | `clear services l2tp session all` | - | - | `reset vpn l2tp all` | [details](clear-l2tp-session-all/) |
| `clear l2tp session id <session-id>` | Daemon | `clear services l2tp session local-session-id <session-id>` | - | - | - | [details](clear-l2tp-session-id/) |
| `clear l2tp session user <username>` | Daemon | - | - | - | `reset vpn l2tp user <username>` | [details](clear-l2tp-session-user/) |
| `clear l2tp tunnel all` | Daemon | `clear services l2tp tunnel all` | - | - | - | [details](clear-l2tp-tunnel-all/) |
| `clear l2tp tunnel id <tunnel-id>` | Daemon | `clear services l2tp tunnel local-tunnel-id <tunnel-id>` | - | `clear router l2tp tunnel <connection-id>` | - | [details](clear-l2tp-tunnel-id/) |
| `clear ospf counters` | Daemon | - | - | - | - | [details](clear-ospf-counters/) |
| `clear ospf neighbor all` | Daemon | `clear ospf neighbor all` | - | `clear router ospf neighbor` | - | [details](clear-ospf-neighbor-all/) |
| `clear ospf process all` | Daemon | - | `clear ospf process` | - | - | [details](clear-ospf-process-all/) |
| `clear peeringdb cache all` | Daemon | - | - | - | - | [details](clear-peeringdb-cache-all/) |
| `clear peeringdb cache asn <as-number>` | Daemon | - | - | - | - | [details](clear-peeringdb-cache-asn/) |
| `clear policy address-group <name>` | Daemon | - | - | - | - | [details](clear-policy-address-group/) |
| `clear pppoe session address <assigned-address>` | Daemon | - | - | - | - | [details](clear-pppoe-session-address/) |
| `clear pppoe session id <session-id>` | Daemon | - | - | - | - | [details](clear-pppoe-session-id/) |
| `clear pppoe session user <username>` | Daemon | - | - | - | - | [details](clear-pppoe-session-user/) |
| `clear vpn ipsec sa all` | Daemon | `clear services ipsec-vpn ipsec security-associations`<br>`clear services ipsec-vpn ike security-associations` | `clear crypto ipsec sa all` | - | `reset vpn ipsec site-to-site all` | [details](clear-vpn-ipsec-sa-all/) |
| `clear vpn ipsec sa peer <name>` | Daemon | `clear services ipsec-vpn ipsec security-associations remote-gateway <address>`<br>`clear services ipsec-vpn ike security-associations <peer-address>` | - | `clear ipsec tunnel <tunnel>` | `reset vpn ipsec site-to-site peer <peer>` | [details](clear-vpn-ipsec-sa-peer/) |
| `clear vrrp statistics all` | Daemon | `clear vrrp all` | `clear vrrp statistics` | `clear router vrrp statistics` | - | [details](clear-vrrp-statistics-all/) |

### create

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `create agent <claude\|codex\|opencode\|pi> skill` | daemon, offline | - | - | - | - | [details](create-agent-skill/) |
| `create bgp peer <selector> <asn> local-address <local-address\|auto>` | Daemon | - | - | - | - | [details](create-bgp-peer/) |
| `create container image reference <reference>` | Daemon | - | - | - | `add container image <image>` | [details](create-container-image-reference/) |
| `create interface bridge name <name>` | Daemon | - | - | - | - | [details](create-interface-bridge-name/) |
| `create interface bridge name <name> address <prefix>` | Daemon | - | - | - | - | [details](create-interface-bridge-name-address/) |
| `create interface bridge name <name> unit <vid>` | Daemon | - | - | - | - | [details](create-interface-bridge-name-unit/) |
| `create interface dummy name <name>` | Daemon | - | - | - | - | [details](create-interface-dummy-name/) |
| `create interface dummy name <name> address <prefix>` | Daemon | - | - | - | - | [details](create-interface-dummy-name-address/) |
| `create interface dummy name <name> unit <vid>` | Daemon | - | - | - | - | [details](create-interface-dummy-name-unit/) |
| `create interface name <name> address <prefix>` | Daemon | - | - | - | - | [details](create-interface-name-address/) |
| `create interface name <name> unit <vid>` | Daemon | - | - | - | - | [details](create-interface-name-unit/) |
| `create interface veth name <name> <peer>` | Daemon | - | - | - | - | [details](create-interface-veth-name/) |

### debug

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `debug ip ospf inject opaque scope <link\|area\|as> id <opaque-id>` | Daemon | - | - | - | - | [details](debug-ip-ospf-inject-opaque/) |
| `debug ipv6 ospf inject lsa type <ls-type> id <link-state-id>` | Daemon | - | - | - | - | [details](debug-ipv6-ospf-inject-lsa/) |
| `debug ospf inject disable` | Daemon | - | - | - | - | [details](debug-ospf-inject-disable/) |
| `debug ospf inject enable` | Daemon | - | - | - | - | [details](debug-ospf-inject-enable/) |

### delete

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `delete agent <claude\|codex\|opencode\|pi\|all> skill` | daemon, offline | - | - | - | - | [details](delete-agent-skill/) |
| `delete bgp peer <selector>` | Daemon | - | - | - | - | [details](delete-bgp-peer/) |
| `delete config artifact <artifact>` | Daemon | - | - | - | - | [details](delete-config-artifact/) |
| `delete container image all` | Daemon | - | - | - | `delete container image all` | [details](delete-container-image-all/) |
| `delete container image digest <digest>` | Daemon | - | - | - | `delete container image <image-id>` | [details](delete-container-image-digest/) |
| `delete container session id <id>` | Daemon | - | - | - | - | [details](delete-container-session-id/) |
| `delete container volume name <name> instance <instance>` | Daemon | - | - | - | - | [details](delete-container-volume-name/) |
| `delete data key <key>` | Daemon | - | - | - | - | [details](delete-data-key/) |
| `delete debug module <module-name>` | daemon, offline | - | - | - | - | [details](delete-debug-module/) |
| `delete debug profile name <profile-name>` | daemon, offline | - | - | - | - | [details](delete-debug-profile-name/) |
| `delete interface name <name>` | Daemon | - | - | - | - | [details](delete-interface-name/) |
| `delete interface name <name> address <prefix>` | Daemon | - | - | - | - | [details](delete-interface-name-address/) |
| `delete interface name <name> unit <vid>` | Daemon | - | - | - | - | [details](delete-interface-name-unit/) |

### doctor

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `doctor` | Offline | - | - | - | - | [details](doctor/) |

### help

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `help` | Read-only | - | - | - | - | [details](help/) |
| `help ai` | Offline | - | - | - | - | [details](help-ai/) |
| `help command` | Offline | - | - | - | - | [details](help-command/) |

### monitor

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `monitor bgp` | Read-only | - | - | - | - | [details](monitor-bgp/) |
| `monitor container log` | Read-only | - | - | - | - | [details](monitor-container-log/) |
| `monitor event` | Read-only | - | - | - | - | [details](monitor-event/) |
| `monitor fleet command device <name> run <line>` | Read-only | - | - | - | - | [details](monitor-fleet-command-device-run/) |
| `monitor interface rate` | Read-only | `monitor interface traffic` | `monitor interface` | - | `monitor bandwidth` | [details](monitor-interface-rate/) |
| `monitor ping <destination>` | read-only, offline | `ping <host>` | - | - | `ping <host>` | [details](monitor-ping/) |
| `monitor system netlink` | Read-only | - | - | - | - | [details](monitor-system-netlink/) |
| `monitor traceroute <destination>` | read-only, offline | `traceroute monitor <host>` | - | - | `monitor traceroute <destination>` | [details](monitor-traceroute/) |
| `monitor traffic stat` | Read-only | - | - | - | - | [details](monitor-traffic-stat/) |
| `monitor vpn ipsec` | Read-only | - | - | - | - | [details](monitor-vpn-ipsec/) |

### plugin

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `plugin ack` | Read-only | - | - | - | - | [details](plugin-ack/) |
| `plugin command complete <partial>` | Read-only | - | - | - | - | [details](plugin-command-complete/) |
| `plugin command help <name>` | Read-only | - | - | - | - | [details](plugin-command-help/) |
| `plugin encoding` | Read-only | - | - | - | - | [details](plugin-encoding/) |
| `plugin format` | Read-only | - | - | - | - | [details](plugin-format/) |
| `plugin help` | Read-only | - | - | - | - | [details](plugin-help/) |
| `plugin session bye` | Read-only | - | - | - | - | [details](plugin-session-bye/) |
| `plugin session ping` | Read-only | - | - | - | - | [details](plugin-session-ping/) |
| `plugin session ready` | Read-only | - | - | - | - | [details](plugin-session-ready/) |

### request

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `request ai chat` | Daemon | - | - | - | - | [details](request-ai-chat/) |
| `request ai prompt <text>` | Daemon | - | - | - | - | [details](request-ai-prompt/) |
| `request as112 healthcheck` | Daemon | - | - | - | - | [details](request-as112-healthcheck/) |
| `request bgp adj-rib-in accept-routes <peer> <family> <prefix> <path-id> <state>` | Daemon | - | - | - | - | [details](request-bgp-adj-rib-in-accept-routes/) |
| `request bgp adj-rib-in batch-validate` | Daemon | - | - | - | - | [details](request-bgp-adj-rib-in-batch-validate/) |
| `request bgp adj-rib-in disable-validation` | Daemon | - | - | - | - | [details](request-bgp-adj-rib-in-disable-validation/) |
| `request bgp adj-rib-in enable-validation` | Daemon | - | - | - | - | [details](request-bgp-adj-rib-in-enable-validation/) |
| `request bgp adj-rib-in reject-routes <peer> <family> <prefix> <path-id>` | Daemon | - | - | - | - | [details](request-bgp-adj-rib-in-reject-routes/) |
| `request bgp adj-rib-in replay peer <peer>` | Daemon | - | - | - | - | [details](request-bgp-adj-rib-in-replay-peer/) |
| `request bgp adj-rib-in revalidate <family> <prefix>` | Daemon | - | - | - | - | [details](request-bgp-adj-rib-in-revalidate/) |
| `request bgp reset all` | Daemon | `clear bgp neighbor all` | `clear bgp *` | `clear router bgp neighbor all` | `reset ip bgp all` | [details](request-bgp-reset-all/) |
| `request bgp reset external <afi> <safi>` | Daemon | - | `clear bgp ipv4 unicast external` IPv4 unicast example. | - | `reset bgp ipv4 external` IPv4 peers. A hard reset drops the whole session. | [details](request-bgp-reset-external/) |
| `request bgp reset peer-group hard <group> <afi> <safi>` | Daemon | - | - | - | `reset bgp ipv4 peer-group <group>` IPv4 example. | [details](request-bgp-reset-peer-group-hard/) |
| `request bgp reset peer-group soft both <group> <afi> <safi>` | Daemon | - | - | - | `reset bgp ipv4 peer-group <group> soft` IPv4 example. | [details](request-bgp-reset-peer-group-soft-both/) |
| `request bgp reset peer-group soft in <group> <afi> <safi>` | Daemon | - | - | - | `reset bgp ipv4 peer-group <group> soft in` IPv4 example. | [details](request-bgp-reset-peer-group-soft-in/) |
| `request bgp reset peer-group soft out <group> <afi> <safi>` | Daemon | - | - | - | `reset bgp ipv4 peer-group <group> soft out` IPv4 example. | [details](request-bgp-reset-peer-group-soft-out/) |
| `request bgp rib attach-community <peer> <family> <community>` | Daemon | - | - | - | - | [details](request-bgp-rib-attach-community/) |
| `request bgp rib delete-with-community <peer> <family> <community>` | Daemon | - | - | - | - | [details](request-bgp-rib-delete-with-community/) |
| `request bgp rib fastpath <enable\|disable\|status>` | Daemon | - | - | - | - | [details](request-bgp-rib-fastpath/) |
| `request bgp rib inject <peer> <family> <prefix>` | Daemon | - | - | - | - | [details](request-bgp-rib-inject/) |
| `request bgp rib mark-stale <peer> <restart-time>` | Daemon | - | - | - | - | [details](request-bgp-rib-mark-stale/) |
| `request bgp rib purge-stale <peer>` | Daemon | - | - | - | - | [details](request-bgp-rib-purge-stale/) |
| `request bgp rib release-routes <selector>` | Daemon | - | - | - | - | [details](request-bgp-rib-release-routes/) |
| `request bgp rib retain-routes <selector>` | Daemon | - | - | - | - | [details](request-bgp-rib-retain-routes/) |
| `request bgp rib withdraw peer <peer> <family> <prefix>` | Daemon | - | - | - | - | [details](request-bgp-rib-withdraw-peer/) |
| `request bgp rib withdraw protocol <protocol> <peer-key>` | Daemon | - | - | - | - | [details](request-bgp-rib-withdraw-protocol/) |
| `request bgp rib withdraw router <protocol> <router-prefix>` | Daemon | - | - | - | - | [details](request-bgp-rib-withdraw-router/) |
| `request bgp rpki validate <prefix> <origin-asn>` | Daemon | - | - | - | - | [details](request-bgp-rpki-validate/) |
| `request bgp watchdog announce <name>` | Daemon | - | - | - | - | [details](request-bgp-watchdog-announce/) |
| `request bgp watchdog forget <owner>` | Daemon | - | - | - | - | [details](request-bgp-watchdog-forget/) |
| `request bgp watchdog give <name> <owner>` | Daemon | - | - | - | - | [details](request-bgp-watchdog-give/) |
| `request bgp watchdog withdraw <name>` | Daemon | - | - | - | - | [details](request-bgp-watchdog-withdraw/) |
| `request cache expire <id>` | Daemon | - | - | - | - | [details](request-cache-expire/) |
| `request cache release <id>` | Daemon | - | - | - | - | [details](request-cache-release/) |
| `request cache retain <id>` | Daemon | - | - | - | - | [details](request-cache-retain/) |
| `request class-of-service cleanup` | Daemon | - | - | - | - | [details](request-class-of-service-cleanup/) |
| `request commit <list\|start\|end\|eor\|rollback\|show\|withdraw\|announce>` | Daemon | - | - | - | - | [details](request-commit/) |
| `request config archive <name>` | Daemon | - | `save configuration running <device:path>` (configuration mode) | `admin save <url>` | `save <url>` (configuration mode) | [details](request-config-archive/) |
| `request config artifact <artifact> activate name <name> text <text>` | Daemon | - | - | - | - | [details](request-config-artifact-activate/) |
| `request config artifact bytes begin name <name>` | Daemon | - | - | - | - | [details](request-config-artifact-bytes-begin/) |
| `request config artifact <artifact> deactivate name <name> text <text>` | Daemon | - | - | - | - | [details](request-config-artifact-deactivate/) |
| `request config artifact <artifact> download begin` | Daemon | - | - | - | - | [details](request-config-artifact-download-begin/) |
| `request config artifact <artifact> import name <name> transfer <transfer>` | Daemon | - | - | - | - | [details](request-config-artifact-import/) |
| `request config artifact <artifact> key <key> delete` | Daemon | - | - | - | - | [details](request-config-artifact-key-delete/) |
| `request config artifact <artifact> key <key> read` | Daemon | - | - | - | - | [details](request-config-artifact-key-read/) |
| `request config artifact <artifact> key <key> write transfer <transfer>` | Daemon | - | - | - | - | [details](request-config-artifact-key-write/) |
| `request config artifact repair transfer <transfer>` | Daemon | - | - | - | - | [details](request-config-artifact-repair/) |
| `request config artifact <artifact> replace name <name> text <text>` | Daemon | - | - | - | - | [details](request-config-artifact-replace/) |
| `request config artifact <artifact> restore config` | Daemon | - | - | - | - | [details](request-config-artifact-restore-config/) |
| `request config artifact <artifact> restore full` | Daemon | - | - | - | - | [details](request-config-artifact-restore-full/) |
| `request config artifact <artifact> review name <name> text <text> base <base>` | Daemon | - | - | - | - | [details](request-config-artifact-review/) |
| `request config artifact <artifact> rollback name <name> revision <revision>` | Daemon | - | - | - | - | [details](request-config-artifact-rollback/) |
| `request config artifact <artifact> save name <name> text <text> base <base> review <review>` | Daemon | - | - | - | - | [details](request-config-artifact-save/) |
| `request config artifact <artifact> session activate name <name> text <text>` | Daemon | - | - | - | - | [details](request-config-artifact-session-activate/) |
| `request config artifact <artifact> session changes name <name>` | Daemon | - | - | - | - | [details](request-config-artifact-session-changes/) |
| `request config artifact <artifact> session commit name <name>` | Daemon | - | - | - | - | [details](request-config-artifact-session-commit/) |
| `request config artifact <artifact> session deactivate name <name> text <text>` | Daemon | - | - | - | - | [details](request-config-artifact-session-deactivate/) |
| `request config artifact <artifact> session delete name <name> text <text>` | Daemon | - | - | - | - | [details](request-config-artifact-session-delete/) |
| `request config artifact <artifact> session diff name <name>` | Daemon | - | - | - | - | [details](request-config-artifact-session-diff/) |
| `request config artifact <artifact> session discard name <name>` | Daemon | - | - | - | - | [details](request-config-artifact-session-discard/) |
| `request config artifact <artifact> session history name <name>` | Daemon | - | - | - | - | [details](request-config-artifact-session-history/) |
| `request config artifact <artifact> session merge name <name> text <text>` | Daemon | - | - | - | - | [details](request-config-artifact-session-merge/) |
| `request config artifact <artifact> session replace name <name> text <text>` | Daemon | - | - | - | - | [details](request-config-artifact-session-replace/) |
| `request config artifact <artifact> session resume name <name>` | Daemon | - | - | - | - | [details](request-config-artifact-session-resume/) |
| `request config artifact <artifact> session save name <name>` | Daemon | - | - | - | - | [details](request-config-artifact-session-save/) |
| `request config artifact <artifact> session set name <name> text <text>` | Daemon | - | - | - | - | [details](request-config-artifact-session-set/) |
| `request config artifact <artifact> set name <name> text <text>` | Daemon | - | - | - | - | [details](request-config-artifact-set/) |
| `request config artifact <artifact> source begin name <name>` | Daemon | - | - | - | - | [details](request-config-artifact-source-begin/) |
| `request config artifact system snapshot` | Daemon | - | - | - | - | [details](request-config-artifact-system-snapshot/) |
| `request config artifact text begin` | Daemon | - | - | - | - | [details](request-config-artifact-text-begin/) |
| `request config artifact upload abort transfer <transfer>` | Daemon | - | - | - | - | [details](request-config-artifact-upload-abort/) |
| `request config artifact upload append transfer <transfer> offset <offset> content <content>` | Daemon | - | - | - | - | [details](request-config-artifact-upload-append/) |
| `request config artifact upload begin name <name>` | Daemon | - | - | - | - | [details](request-config-artifact-upload-begin/) |
| `request config artifact upload finish transfer <transfer>` | Daemon | - | - | - | - | [details](request-config-artifact-upload-finish/) |
| `request config artifact <artifact> validate name <name> text <text> base <base>` | Daemon | - | - | - | - | [details](request-config-artifact-validate/) |
| `request container restart name <name>` | Daemon | - | `appmgr application stop name <name>`<br>`appmgr application start name <name>` | - | `restart container <name>` | [details](request-container-restart-name/) |
| `request container shell name <name>` | Daemon | - | - | - | - | [details](request-container-shell-name/) |
| `request data backup <path>` | Daemon | - | - | - | - | [details](request-data-backup/) |
| `request data config rename <old> <new>` | Daemon | - | - | - | - | [details](request-data-config-rename/) |
| `request data config rollback <name> <revision>` | Daemon | - | - | - | - | [details](request-data-config-rollback/) |
| `request data repair <path>` | Daemon | - | - | - | - | [details](request-data-repair/) |
| `request data restore <path>` | Daemon | - | - | - | - | [details](request-data-restore/) |
| `request fleet command device <name> help` | Daemon | - | - | - | - | [details](request-fleet-command-device-help/) |
| `request fleet command device <name> operate <line>` | Daemon | - | - | - | - | [details](request-fleet-command-device-operate/) |
| `request fleet command device <name> run <line>` | Daemon | - | - | - | - | [details](request-fleet-command-device-run/) |
| `request fleet command label <label> run <line>` | Daemon | - | - | - | - | [details](request-fleet-command-label-run/) |
| `request fleet disable` | daemon, offline | - | - | - | - | [details](request-fleet-disable/) |
| `request fleet divergence name <name> revert <version> <hub-version>` | daemon, offline | - | - | - | - | [details](request-fleet-divergence-name-revert/) |
| `request fleet enable` | daemon, offline | - | - | - | - | [details](request-fleet-enable/) |
| `request fleet task id <id> cancel` | Daemon | - | - | - | - | [details](request-fleet-task-id-cancel/) |
| `request fleet task id <id> retry` | Daemon | - | - | - | - | [details](request-fleet-task-id-retry/) |
| `request fleet tool id <id> run <devices>` | Daemon | - | - | - | - | [details](request-fleet-tool-id-run/) |
| `request halt` | Daemon | - | - | - | - | [details](request-halt/) |
| `request l2tp outgoing-call remote <remote> called <called>` | Daemon | - | - | - | - | [details](request-l2tp-outgoing-call-remote-called/) |
| `request log level <logger> <disabled\|debug\|info\|warn\|err>` | Daemon | - | - | - | - | [details](request-log-level/) |
| `request mrt dump-rib` | Daemon | - | - | - | - | [details](request-mrt-dump-rib/) |
| `request ospf graceful-restart` | Daemon | - | - | - | - | [details](request-ospf-graceful-restart/) |
| `request peer <selector> borr <family>` | Daemon | - | - | - | - | [details](request-peer-borr/) |
| `request peer <selector> clear soft` | Daemon | `clear bgp neighbor <peer> soft-inbound` | - | `clear router bgp neighbor <peer> soft-route-refresh` | - | [details](request-peer-clear-soft/) |
| `request peer <selector> disable` | Daemon | - | - | - | - | [details](request-peer-disable/) |
| `request peer <selector> enable` | Daemon | - | - | - | - | [details](request-peer-enable/) |
| `request peer <selector> eorr <family>` | Daemon | - | - | - | - | [details](request-peer-eorr/) |
| `request peer <selector> flush` | Daemon | - | - | - | - | [details](request-peer-flush/) |
| `request peer <selector> notify <code> <subcode>` | Daemon | - | - | - | - | [details](request-peer-notify/) |
| `request peer <selector> pause` | Daemon | - | - | - | - | [details](request-peer-pause/) |
| `request peer <selector> plugin session <session> ready` | Daemon | - | - | - | - | [details](request-peer-plugin-session-ready/) |
| `request peer <selector> refresh <family>` | Daemon | - | `clear bgp ipv4 unicast <peer> soft in` IPv4 unicast example. | `clear router bgp neighbor <peer> soft-route-refresh <family>` | `reset bgp ipv4 <peer> soft in` IPv4 example. | [details](request-peer-refresh/) |
| `request peer <selector> resume` | Daemon | - | - | - | - | [details](request-peer-resume/) |
| `request peer <selector> teardown <cease-subcode>` | Daemon | `clear bgp neighbor <peer>` | `clear bgp <peer>` | `clear router bgp neighbor <peer>` | `reset bgp ipv4 <peer>` | [details](request-peer-teardown/) |
| `request plugin conformance <name>` | Daemon | - | - | - | - | [details](request-plugin-conformance/) |
| `request plugin restart <name>` | Daemon | - | - | - | - | [details](request-plugin-restart/) |
| `request quiesce` | Daemon | - | - | - | - | [details](request-quiesce/) |
| `request reboot` | Daemon | `request system reboot` | `hw-module location all reload` | `admin reboot` | `reboot` | [details](request-reboot/) |
| `request reload` | Daemon | - | - | - | - | [details](request-reload/) |
| `request restart` | Daemon | - | - | - | - | [details](request-restart/) |
| `request shutdown` | Daemon | - | - | - | - | [details](request-shutdown/) |
| `request subscribe event <event>` | Daemon | - | - | - | - | [details](request-subscribe/) |
| `request support archive` | daemon, offline | `request support information` | `show tech-support` | `admin tech-support <file-url>` | `generate tech-support archive <archive>` | [details](request-support-archive/) |
| `request system storage grow` | Daemon | - | - | - | - | [details](request-system-storage-grow/) |
| `request system trace snapshot` | Daemon | - | - | - | - | [details](request-system-trace-snapshot/) |
| `request unsubscribe event <event>` | Daemon | - | - | - | - | [details](request-unsubscribe/) |
| `request wireguard keypair` | daemon, offline | - | - | - | `generate pki wireguard key-pair` | [details](request-wireguard-keypair/) |

### resolve

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `resolve cymru asn-name <asn>` | Read-only | - | - | - | - | [details](resolve-cymru-asn-name/) |
| `resolve dns a <hostname>` | Read-only | `show host <hostname>` | - | - | `show host lookup <hostname>` | [details](resolve-dns-a/) |
| `resolve dns aaaa <hostname>` | Read-only | - | - | - | `show host lookup <hostname>` Also prints the IPv4 addresses and mail servers. | [details](resolve-dns-aaaa/) |
| `resolve dns ptr <ip-address>` | Read-only | `show host <address>` | - | - | `show host lookup <address>` | [details](resolve-dns-ptr/) |
| `resolve dns txt <hostname>` | Read-only | - | - | - | - | [details](resolve-dns-txt/) |
| `resolve irr expand <as-set>` | Read-only | - | - | - | - | [details](resolve-irr-expand/) |
| `resolve irr prefix <as-set>` | Read-only | - | - | - | - | [details](resolve-irr-prefix/) |
| `resolve peeringdb as-set <asn>` | Read-only | - | - | - | - | [details](resolve-peeringdb-as-set/) |
| `resolve peeringdb max-prefix <asn>` | Read-only | - | - | - | - | [details](resolve-peeringdb-max-prefix/) |
| `resolve ping <destination>` | Read-only | - | - | - | - | [details](resolve-ping/) |
| `resolve traceroute <destination>` | Read-only | - | - | - | - | [details](resolve-traceroute/) |

### send

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `send bgp <selector> blackhole <prefix>` | Daemon | - | - | - | - | [details](send-bgp-blackhole/) |
| `send bgp <selector> cached <id>` | Daemon | - | - | - | - | [details](send-bgp-cached/) |
| `send bgp <selector> flowspec (community <value>\|rate-limit <bytes-per-second>\|discard)` | Daemon | - | - | - | - | [details](send-bgp-flowspec/) |
| `send bgp <selector> raw <hex\|b64> <data>` | Daemon | - | - | - | - | [details](send-bgp-raw/) |
| `send bgp <selector> unicast <prefix>` | Daemon | - | - | - | - | [details](send-bgp-unicast/) |
| `send bgp <selector> update <text\|hex\|b64\|cursor>` | Daemon | - | - | - | - | [details](send-bgp-update/) |
| `send bgp <selector> withdraw all` | Daemon | - | - | - | - | [details](send-bgp-withdraw-all/) |
| `send bgp <selector> withdraw id <id>` | Daemon | - | - | - | - | [details](send-bgp-withdraw-id/) |
| `send bgp <selector> withdraw tag <key>` | Daemon | - | - | - | - | [details](send-bgp-withdraw-tag/) |

### set

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `set debug active name <profile-name>` | daemon, offline | - | - | - | - | [details](set-debug-active-name/) |
| `set debug module <module-name>` | daemon, offline | - | - | - | - | [details](set-debug-module/) |
| `set debug profile name <profile-name>` | daemon, offline | - | - | - | - | [details](set-debug-profile-name/) |
| `set debug timeout <duration>` | daemon, offline | - | - | - | - | [details](set-debug-timeout/) |
| `set sysctl <key> <value>` | Daemon | - | - | - | - | [details](set-sysctl/) |
| `set system file-descriptors <limit\|max>` | Daemon | - | - | - | - | [details](set-system-file-descriptors/) |

### show

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `show aaa accounting` | Read-only | - | `show tacacs counters` | - | - | [details](show-aaa-accounting/) |
| `show aaa servers` | Read-only | - | - | - | - | [details](show-aaa-servers/) |
| `show agent context` | read-only, offline | - | - | - | - | [details](show-agent-context/) |
| `show agent <claude\|codex\|opencode\|pi> skill` | read-only, offline | - | - | - | - | [details](show-agent-skill/) |
| `show announcements` | Read-only | - | - | - | - | [details](show-announcements/) |
| `show anomaly detect` | Read-only | - | - | - | - | [details](show-anomaly-detect/) |
| `show anomaly observe` | Read-only | - | - | - | - | [details](show-anomaly-observe/) |
| `show anomaly shape` | Read-only | - | - | - | - | [details](show-anomaly-shape/) |
| `show arp` | Read-only | `show arp` | `show arp` | `show router arp` | `show arp` | [details](show-arp/) |
| `show as112` | Read-only | - | - | - | - | [details](show-as112/) |
| `show audit` | Read-only | - | - | - | - | [details](show-audit/) |
| `show bfd` | Read-only | `show bfd session` | `show bfd session` | `show router bfd session` | `show bfd peers` | [details](show-bfd/) |
| `show bfd profile` | Read-only | - | - | `show router bfd bfd-template` | - | [details](show-bfd-profile/) |
| `show bgp` | Read-only | - | - | - | - | [details](show-bgp/) |
| `show bgp decode` | read-only, offline | - | - | - | - | [details](show-bgp-decode/) |
| `show bgp encode` | read-only, offline | - | - | - | - | [details](show-bgp-encode/) |
| `show bgp healthcheck` | Read-only | - | - | - | - | [details](show-bgp-healthcheck/) |
| `show bgp irr` | Read-only | - | - | - | - | [details](show-bgp-irr/) |
| `show bgp irr check <peer> <prefix>` | Read-only | - | - | - | - | [details](show-bgp-irr-check/) |
| `show bgp peer` | Read-only | `show bgp summary` | `show bgp summary` | `show router bgp summary` | `show bgp ipv4 summary` | [details](show-bgp-peer/) |
| `show bgp reject-asn` | Read-only | - | - | - | - | [details](show-bgp-reject-asn/) |
| `show bgp reject-asn known transit-free` | Read-only | - | - | - | - | [details](show-bgp-reject-asn-known-transit-free/) |
| `show bgp rpki` | Read-only | - | - | - | - | [details](show-bgp-rpki/) |
| `show bgp rs` | Read-only | - | - | - | - | [details](show-bgp-rs/) |
| `show bgp update-delay` | Read-only | - | - | - | - | [details](show-bgp-update-delay/) |
| `show bmp` | Read-only | - | - | - | - | [details](show-bmp/) |
| `show cache` | Read-only | - | - | - | - | [details](show-cache/) |
| `show capture` | Read-only | - | - | - | - | [details](show-capture/) |
| `show capture interface <iface>` | Read-only | `monitor traffic interface <interface>` | - | - | `monitor traffic interface <interface>` | [details](show-capture-interface/) |
| `show capture raw <start\|stop\|dump>` | Read-only | - | - | - | - | [details](show-capture-raw/) |
| `show class-of-service` | Read-only | `show class-of-service classifier`<br>`show class-of-service rewrite-rule` | - | `show qos network <policy-id> detail` | - | [details](show-class-of-service/) |
| `show command catalog` | Read-only | - | - | - | - | [details](show-command-catalog/) |
| `show command complete <partial>` | Read-only | - | - | - | - | [details](show-command-complete/) |
| `show command help <path>` | Read-only | - | - | - | - | [details](show-command-help/) |
| `show command reference` | Read-only | - | - | - | - | [details](show-command-reference/) |
| `show config activate <file> <content>` | read-only, offline | - | - | - | - | [details](show-config-activate/) |
| `show config artifact <artifact> check` | Read-only | - | - | - | - | [details](show-config-artifact-check/) |
| `show config artifact <artifact> config list` | Read-only | - | - | - | - | [details](show-config-artifact-config-list/) |
| `show config artifact <artifact> diff name <name>` | Read-only | - | - | - | - | [details](show-config-artifact-diff/) |
| `show config artifact <artifact> history name <name>` | Read-only | - | - | - | - | [details](show-config-artifact-history/) |
| `show config artifact <artifact> info` | Read-only | - | - | - | - | [details](show-config-artifact-info/) |
| `show config artifact <artifact> key list` | Read-only | - | - | - | - | [details](show-config-artifact-key-list/) |
| `show config artifact list` | Read-only | - | - | - | - | [details](show-config-artifact-list/) |
| `show config artifact <artifact> source name <name>` | Read-only | - | - | - | - | [details](show-config-artifact-source/) |
| `show config artifact transfer <transfer> read offset <offset>` | Read-only | - | - | - | - | [details](show-config-artifact-transfer-read/) |
| `show config cat` | read-only, offline | - | - | - | - | [details](show-config-cat/) |
| `show config deactivate <file> <content>` | read-only, offline | - | - | - | - | [details](show-config-deactivate/) |
| `show config diff <from> <to>` | read-only, offline | `show system rollback <number> compare <number>`<br>`file compare files <file> <file>` | - | `admin compare <source> to <source>` | `show system commit diff <number>` | [details](show-config-diff/) |
| `show config dump <file>` | read-only, offline | - | - | - | - | [details](show-config-dump/) |
| `show config environment-validation` | read-only, offline | - | - | - | - | [details](show-config-environment-validation/) |
| `show config fix-plan <file>` | read-only, offline | - | - | - | - | [details](show-config-fix-plan/) |
| `show config fmt <file>` | read-only, offline | - | - | - | - | [details](show-config-fmt/) |
| `show config graph <file>` | read-only, offline | - | - | - | - | [details](show-config-graph/) |
| `show config history <file>` | read-only, offline | `show system commit` | `show configuration commit list` | `show system management-interface commit-history` | `show system commit` | [details](show-config-history/) |
| `show config list` | read-only, offline | - | - | - | - | [details](show-config-list/) |
| `show config migrate <file>` | read-only, offline | - | - | - | - | [details](show-config-migrate/) |
| `show config replace <file> <content>` | read-only, offline | - | - | - | - | [details](show-config-replace/) |
| `show config running` | Read-only | `show configuration` | `show running-config` | `admin show configuration` | `show configuration` | [details](show-config-running/) |
| `show config set <file> <content>` | read-only, offline | - | - | - | - | [details](show-config-set/) |
| `show config source <file>` | read-only, offline | - | - | - | - | [details](show-config-source/) |
| `show config supplied activate <content>` | read-only, offline | - | - | - | - | [details](show-config-supplied-activate/) |
| `show config supplied completion content <content>` | read-only, offline | - | - | - | - | [details](show-config-supplied-completion/) |
| `show config supplied deactivate <content>` | read-only, offline | - | - | - | - | [details](show-config-supplied-deactivate/) |
| `show config supplied diff <content>` | read-only, offline | - | - | - | - | [details](show-config-supplied-diff/) |
| `show config supplied dump <content>` | read-only, offline | - | - | - | - | [details](show-config-supplied-dump/) |
| `show config supplied fix-plan <content>` | read-only, offline | - | - | - | - | [details](show-config-supplied-fix-plan/) |
| `show config supplied fmt <content>` | read-only, offline | - | - | - | - | [details](show-config-supplied-fmt/) |
| `show config supplied graph <content>` | read-only, offline | - | - | - | - | [details](show-config-supplied-graph/) |
| `show config supplied migrate <content>` | read-only, offline | - | - | - | - | [details](show-config-supplied-migrate/) |
| `show config supplied replace <content>` | read-only, offline | - | - | - | - | [details](show-config-supplied-replace/) |
| `show config supplied set <content>` | read-only, offline | - | - | - | - | [details](show-config-supplied-set/) |
| `show config supplied source <content>` | read-only, offline | - | - | - | - | [details](show-config-supplied-source/) |
| `show config supplied validation <content>` | read-only, offline | - | - | - | - | [details](show-config-supplied-validation/) |
| `show config validation <file>` | read-only, offline | `test configuration <file>` | - | - | - | [details](show-config-validation/) |
| `show container image list` | Read-only | - | - | - | `show container image` | [details](show-container-image-list/) |
| `show container interface list` | Read-only | - | - | - | - | [details](show-container-interface-list/) |
| `show container list` | Read-only | - | `show appmgr application-table` | - | `show container` | [details](show-container-list/) |
| `show container log` | Read-only | - | - | - | - | [details](show-container-log/) |
| `show container network list` | Read-only | - | - | - | `show container network` | [details](show-container-network-list/) |
| `show container session list` | Read-only | - | - | - | - | [details](show-container-session-list/) |
| `show container store` | Read-only | - | - | - | - | [details](show-container-store/) |
| `show container volume list` | Read-only | - | - | - | - | [details](show-container-volume-list/) |
| `show crashes` | Read-only | `show system core-dumps` | `show context` | - | - | [details](show-crashes/) |
| `show data cat` | read-only, offline | - | - | - | - | [details](show-data-cat/) |
| `show data check` | read-only, offline | - | - | - | - | [details](show-data-check/) |
| `show data encode <content>` | read-only, offline | - | - | - | - | [details](show-data-encode/) |
| `show data list` | read-only, offline | - | - | - | - | [details](show-data-list/) |
| `show data registered` | read-only, offline | - | - | - | - | [details](show-data-registered/) |
| `show ddos` | Read-only | - | - | - | - | [details](show-ddos/) |
| `show ddos flowspec` | Read-only | - | - | - | - | [details](show-ddos-flowspec/) |
| `show ddos local` | Read-only | - | - | - | - | [details](show-ddos-local/) |
| `show debug` | Read-only | - | - | - | - | [details](show-debug/) |
| `show debug profile` | read-only, offline | - | - | - | - | [details](show-debug-profile/) |
| `show diagnostic <code>` | read-only, offline | - | - | - | - | [details](show-diagnostic/) |
| `show dns cache list` | Read-only | - | `show hosts` | - | - | [details](show-dns-cache-list/) |
| `show dns cache record` | Read-only | - | - | - | - | [details](show-dns-cache-record/) |
| `show dns lookup <hostname>` | Read-only | `show host <hostname>` | - | - | `show host lookup <hostname>` | [details](show-dns-lookup/) |
| `show dns resolver` | Read-only | - | - | - | `show dns forwarding statistics` | [details](show-dns-resolver/) |
| `show doctor` | Read-only | - | - | - | - | [details](show-doctor/) |
| `show env get` | read-only, offline | - | - | - | - | [details](show-env-get/) |
| `show env list` | read-only, offline | - | - | - | - | [details](show-env-list/) |
| `show env registered` | read-only, offline | - | - | - | - | [details](show-env-registered/) |
| `show errors` | Read-only | - | - | - | - | [details](show-errors/) |
| `show event delivery` | Read-only | - | - | - | - | [details](show-event-delivery/) |
| `show event list` | Read-only | - | - | - | - | [details](show-event-list/) |
| `show event namespaces` | Read-only | - | - | - | - | [details](show-event-namespaces/) |
| `show event recent` | Read-only | - | - | - | - | [details](show-event-recent/) |
| `show exabgp migration config <content>` | read-only, offline | - | - | - | - | [details](show-exabgp-migration-config/) |
| `show exabgp migration environment <content>` | read-only, offline | - | - | - | - | [details](show-exabgp-migration-environment/) |
| `show fib dummy` | Read-only | - | - | - | - | [details](show-fib-dummy/) |
| `show fib kernel` | Read-only | - | - | - | - | [details](show-fib-kernel/) |
| `show fib p4` | Read-only | - | - | - | - | [details](show-fib-p4/) |
| `show fib vpp` | Read-only | - | - | - | - | [details](show-fib-vpp/) |
| `show firewall group` | Read-only | - | `show object-group network ipv4 <name>`<br>`show object-group port <name>` | `show filter match-list ip-prefix-list`<br>`show filter match-list port-list` | `show firewall group` | [details](show-firewall-group/) |
| `show firewall irr` | Read-only | - | - | - | - | [details](show-firewall-irr/) |
| `show firewall irr prefix` | Read-only | - | - | - | - | [details](show-firewall-irr-prefix/) |
| `show firewall ruleset` | Read-only | `show firewall` | `show access-lists ipv4` | `show filter ip <filter-id>` | `show firewall` | [details](show-firewall-ruleset/) |
| `show firewall trace <table>` | Read-only | - | - | - | - | [details](show-firewall-trace/) |
| `show fleet` | read-only, offline | - | - | - | - | [details](show-fleet/) |
| `show fleet alarm` | Read-only | - | - | - | - | [details](show-fleet-alarm/) |
| `show fleet alarm history` | Read-only | - | - | - | - | [details](show-fleet-alarm-history/) |
| `show fleet audit` | Read-only | - | - | - | - | [details](show-fleet-audit/) |
| `show fleet device` | Read-only | - | - | - | - | [details](show-fleet-device/) |
| `show fleet device health` | Read-only | - | - | - | - | [details](show-fleet-device-health/) |
| `show fleet device inventory` | Read-only | - | - | - | - | [details](show-fleet-device-inventory/) |
| `show fleet devices` | Read-only | - | - | - | - | [details](show-fleet-devices/) |
| `show fleet divergence` | read-only, offline | - | - | - | - | [details](show-fleet-divergence/) |
| `show fleet divergence list` | read-only, offline | - | - | - | - | [details](show-fleet-divergence-list/) |
| `show fleet health` | Read-only | - | - | - | - | [details](show-fleet-health/) |
| `show fleet sample latest` | Read-only | - | - | - | - | [details](show-fleet-sample-latest/) |
| `show fleet sample series` | Read-only | - | - | - | - | [details](show-fleet-sample-series/) |
| `show fleet sample storage` | Read-only | - | - | - | - | [details](show-fleet-sample-storage/) |
| `show fleet task` | Read-only | - | - | - | - | [details](show-fleet-task/) |
| `show flow export` | Read-only | `show services accounting flow` | `show flow exporter <exporter> location <node>` | `show cflowd collector` | - | [details](show-flow-export/) |
| `show flow recent` | Read-only | `show services accounting flow-detail` | `show flow monitor <monitor> cache location <node>` | - | `show flow-accounting` | [details](show-flow-recent/) |
| `show geodns` | Read-only | - | - | - | - | [details](show-geodns/) |
| `show gnmi` | Read-only | - | - | `show system grpc` | - | [details](show-gnmi/) |
| `show health` | Read-only | - | - | - | - | [details](show-health/) |
| `show host` | Read-only | - | - | - | - | [details](show-host/) |
| `show host trend` | Read-only | - | - | - | - | [details](show-host-trend/) |
| `show interface` | read-only, offline | `show interfaces` | `show interfaces` | `show port detail` | `show interfaces detail` | [details](show-interface/) |
| `show interface delegated-prefix` | Read-only | - | - | - | - | [details](show-interface-delegated-prefix/) |
| `show interface pppoe-client` | Read-only | `show pppoe interfaces` | - | - | `show interfaces pppoe <interface>` | [details](show-interface-pppoe-client/) |
| `show interface rate` | Read-only | - | - | - | - | [details](show-interface-rate/) |
| `show interface scan` | Read-only | - | - | - | - | [details](show-interface-scan/) |
| `show irr` | Read-only | - | - | - | - | [details](show-irr/) |
| `show isis` | Read-only | `show isis overview` | `show isis protocol` | `show router isis status` | `show isis summary` | [details](show-isis/) |
| `show isis database` | Read-only | `show isis database` | `show isis database` | `show router isis database` | `show isis database` | [details](show-isis-database/) |
| `show isis hostname` | Read-only | `show isis hostname` | `show isis hostname` | `show router isis hostname` | `show isis hostname` | [details](show-isis-hostname/) |
| `show isis interface` | Read-only | `show isis interface` | `show isis interface` | `show router isis interface` | `show isis interface detail` | [details](show-isis-interface/) |
| `show isis neighbor` | Read-only | `show isis adjacency` | `show isis neighbors` | `show router isis adjacency` | `show isis neighbor` | [details](show-isis-neighbor/) |
| `show isis spf-log` | Read-only | `show isis spf log` | `show isis spf-log` | `show router isis spf-log` | - | [details](show-isis-spf-log/) |
| `show l2tp` | Read-only | `show services l2tp summary` | - | `show router l2tp statistics` | `show l2tp-server statistics` | [details](show-l2tp/) |
| `show l2tp config` | Read-only | - | - | - | - | [details](show-l2tp-config/) |
| `show l2tp cqm` | Read-only | - | - | - | - | [details](show-l2tp-cqm/) |
| `show l2tp echo` | Read-only | - | - | - | - | [details](show-l2tp-echo/) |
| `show l2tp health` | Read-only | - | - | - | - | [details](show-l2tp-health/) |
| `show l2tp listeners` | Read-only | - | - | - | - | [details](show-l2tp-listeners/) |
| `show l2tp observer` | Read-only | - | - | - | - | [details](show-l2tp-observer/) |
| `show l2tp pool` | Read-only | `show network-access aaa statistics address-assignment pool <pool>` | `show pool ipv4 name <pool>`<br>`show pool ipv6 name <pool>` | - | - | [details](show-l2tp-pool/) |
| `show l2tp reliable` | Read-only | - | - | - | - | [details](show-l2tp-reliable/) |
| `show l2tp session` | Read-only | `show services l2tp session` | `show l2tpv2 session` | `show router l2tp session` | `show l2tp-server sessions` | [details](show-l2tp-session/) |
| `show l2tp session history` | Read-only | - | - | - | - | [details](show-l2tp-session-history/) |
| `show l2tp session traffic` | Read-only | - | - | - | - | [details](show-l2tp-session-traffic/) |
| `show l2tp shaper` | Read-only | - | - | - | - | [details](show-l2tp-shaper/) |
| `show l2tp tunnel` | Read-only | `show services l2tp tunnel` | `show l2tpv2 tunnel` | `show router l2tp tunnel` | - | [details](show-l2tp-tunnel/) |
| `show l2tp tunnel history` | Read-only | - | - | - | - | [details](show-l2tp-tunnel-history/) |
| `show ldp binding` | Read-only | `show ldp database` | `show mpls ldp bindings` | `show router ldp bindings` | `show mpls ldp binding` | [details](show-ldp-binding/) |
| `show ldp neighbor` | Read-only | `show ldp session` | `show mpls ldp neighbor` | `show router ldp session` | `show mpls ldp neighbor` | [details](show-ldp-neighbor/) |
| `show log levels` | Read-only | - | - | - | - | [details](show-log-levels/) |
| `show log recent` | Read-only | `show log messages` | `show logging` | `show log log-id <log-id>` | `show log` | [details](show-log-recent/) |
| `show metrics` | Read-only | - | - | - | - | [details](show-metrics/) |
| `show metrics list` | Read-only | - | - | - | - | [details](show-metrics-list/) |
| `show metrics pool` | Read-only | - | - | - | - | [details](show-metrics-pool/) |
| `show metrics values` | Read-only | - | - | - | - | [details](show-metrics-values/) |
| `show mpls forwarding` | Read-only | `show route forwarding-table family mpls` | `show mpls forwarding` | - | `show mpls table` | [details](show-mpls-forwarding/) |
| `show mtu` | Read-only | - | - | - | - | [details](show-mtu/) |
| `show neighbor` | Read-only | - | - | - | - | [details](show-neighbor/) |
| `show network instance` | Read-only | - | - | - | - | [details](show-network-instance/) |
| `show ospf` | Read-only | `show ospf overview` | `show ospf` | `show router ospf status` | `show ip ospf` | [details](show-ospf/) |
| `show ospf border-routers` | Read-only | `show ospf route abr`<br>`show ospf route asbr` | `show ospf border-routers` | - | `show ip ospf border-routers` | [details](show-ospf-border-routers/) |
| `show ospf database` | Read-only | `show ospf database` | `show ospf database` | `show router ospf database` | `show ip ospf database` | [details](show-ospf-database/) |
| `show ospf database router-information` | Read-only | - | - | - | - | [details](show-ospf-database-router-information/) |
| `show ospf graceful-restart` | Read-only | - | - | - | `show ip ospf graceful-restart helper` | [details](show-ospf-graceful-restart/) |
| `show ospf instance` | Read-only | - | - | - | - | [details](show-ospf-instance/) |
| `show ospf interface` | Read-only | `show ospf interface` | `show ospf interface` | `show router ospf interface` | `show ip ospf interface` | [details](show-ospf-interface/) |
| `show ospf ipv6` | Read-only | `show ospf3 overview` | `show ospfv3` | `show router ospf3 status` | `show ipv6 ospfv3` | [details](show-ospf-ipv6/) |
| `show ospf ipv6 database` | Read-only | `show ospf3 database` | `show ospfv3 database` | `show router ospf3 database` | `show ipv6 ospfv3 database` | [details](show-ospf-ipv6-database/) |
| `show ospf ipv6 database router-information` | Read-only | - | - | - | - | [details](show-ospf-ipv6-database-router-information/) |
| `show ospf ipv6 graceful-restart` | Read-only | - | - | - | `show ipv6 ospfv3 graceful-restart helper` | [details](show-ospf-ipv6-graceful-restart/) |
| `show ospf ipv6 instance` | Read-only | - | - | - | - | [details](show-ospf-ipv6-instance/) |
| `show ospf ipv6 interface` | Read-only | - | - | - | - | [details](show-ospf-ipv6-interface/) |
| `show ospf ipv6 neighbor` | Read-only | `show ospf3 neighbor` | `show ospfv3 neighbor` | `show router ospf3 neighbor` | `show ipv6 ospfv3 neighbor` | [details](show-ospf-ipv6-neighbor/) |
| `show ospf ipv6 segment-routing` | Read-only | - | - | `show router ospf3 prefix-sids adv-router <router-id>` | - | [details](show-ospf-ipv6-segment-routing/) |
| `show ospf ipv6 spf` | Read-only | `show ospf3 log` | - | `show router ospf3 spf` | - | [details](show-ospf-ipv6-spf/) |
| `show ospf ldp-sync` | Read-only | `show ospf interface extensive` | `show mpls ldp igp sync` | `show router ospf interface detail` | `show ip ospf mpls ldp-sync` | [details](show-ospf-ldp-sync/) |
| `show ospf neighbor` | Read-only | `show ospf neighbor` | `show ospf neighbor` | `show router ospf neighbor` | `show ip ospf neighbor` | [details](show-ospf-neighbor/) |
| `show ospf segment-routing` | Read-only | - | - | `show router ospf prefix-sids adv-router <router-id>` | - | [details](show-ospf-segment-routing/) |
| `show ospf spf` | Read-only | `show ospf log` | - | `show router ospf spf` | - | [details](show-ospf-spf/) |
| `show ospf te-database` | Read-only | `show ted database` | `show mpls traffic-eng topology` | `tools dump router te-database ospf` | - | [details](show-ospf-te-database/) |
| `show ospf virtual-links` | Read-only | `show ospf interface detail` | `show ospf virtual-links` | `show router ospf virtual-link` | - | [details](show-ospf-virtual-links/) |
| `show ping <destination>` | read-only, offline | `ping <host> count <count>` | `ping <host>` | `ping <host>` | `ping <host> count <count>` | [details](show-ping/) |
| `show pki certificate` | Read-only | - | - | - | - | [details](show-pki-certificate/) |
| `show pki certificate bundle pem confirm` | Read-only | - | - | - | - | [details](show-pki-certificate-bundle-pem/) |
| `show pki certificate fingerprint` | Read-only | - | - | - | - | [details](show-pki-certificate-fingerprint/) |
| `show pki certificate pem` | Read-only | - | - | - | - | [details](show-pki-certificate-pem/) |
| `show pki certificates` | Read-only | `show security pki local-certificate`<br>`show security pki ca-certificate` | `show crypto ca certificates` | - | `show pki certificate`<br>`show pki ca` | [details](show-pki-certificates/) |
| `show pki local-ca pem` | Read-only | - | - | - | - | [details](show-pki-local-ca-pem/) |
| `show plugin conformance run <command>` | read-only, offline | - | - | - | - | [details](show-plugin-conformance-run/) |
| `show plugin declarations` | read-only, offline | - | - | - | - | [details](show-plugin-declarations/) |
| `show plugin declarations config <path>` | read-only, offline | - | - | - | - | [details](show-plugin-declarations-config/) |
| `show plugin list` | read-only, offline | - | - | - | - | [details](show-plugin-list/) |
| `show policy address-group` | Read-only | - | - | - | - | [details](show-policy-address-group/) |
| `show policy chain` | Read-only | - | - | - | - | [details](show-policy-chain/) |
| `show policy list` | Read-only | `show policy` | `show rpl route-policy brief` | `show router policy` | `show route-map` | [details](show-policy-list/) |
| `show policy routes` | Read-only | - | - | - | `show policy route` | [details](show-policy-routes/) |
| `show policy test <import\|export> update <hex>` | Read-only | - | - | - | - | [details](show-policy-test/) |
| `show pppoe` | Read-only | - | - | - | - | [details](show-pppoe/) |
| `show pppoe interfaces` | Read-only | `show pppoe underlying-interfaces detail` | `show pppoe summary per-access-interface location <node>` | - | `show pppoe-server interfaces` | [details](show-pppoe-interfaces/) |
| `show pppoe session` | Read-only | `show pppoe sessions` | `show pppoe interfaces all` | `show service id <service-id> pppoe session` | `show pppoe-server sessions` | [details](show-pppoe-session/) |
| `show probe-round <destination>` | Read-only | - | - | - | - | [details](show-probe-round/) |
| `show resolve rir <asn>` | Read-only | - | - | - | - | [details](show-resolve-rir/) |
| `show rib` | Read-only | - | - | - | - | [details](show-rib/) |
| `show rib nexthop` | Read-only | `show route resolution` | `show rib next-hop` | `show router bgp next-hop` | `show ip nht` | [details](show-rib-nexthop/) |
| `show rib rpf family <family> address <address>` | Read-only | - | - | - | - | [details](show-rib-rpf/) |
| `show route` | Read-only | `show route forwarding-table` | `show cef` | `show router fib <slot>` | `show ip route forward` | [details](show-route/) |
| `show route lookup <ip>` | Read-only | `show route forwarding-table destination <address>` | `show cef <address>` | - | - | [details](show-route-lookup/) |
| `show routing rule` | Read-only | - | - | - | - | [details](show-routing-rule/) |
| `show rr` | Read-only | - | - | - | - | [details](show-rr/) |
| `show rr peers` | Read-only | - | - | - | - | [details](show-rr-peers/) |
| `show rsvp-te fast-reroute` | Read-only | `show rsvp session bypass` | `show mpls traffic-eng fast-reroute database` | `show router mpls bypass-tunnel` | - | [details](show-rsvp-te-fast-reroute/) |
| `show rsvp-te interface` | Read-only | `show rsvp interface` | `show rsvp interface` | `show router rsvp interface` | - | [details](show-rsvp-te-interface/) |
| `show rsvp-te lsp` | Read-only | `show rsvp session` | `show rsvp session` | `show router rsvp session` | - | [details](show-rsvp-te-lsp/) |
| `show rsvp-te tunnel` | Read-only | `show mpls lsp` | `show mpls traffic-eng tunnels` | `show router mpls lsp` | - | [details](show-rsvp-te-tunnel/) |
| `show runtime memory` | Read-only | - | - | - | - | [details](show-runtime-memory/) |
| `show schema events` | read-only, offline | - | - | - | - | [details](show-schema-events/) |
| `show schema handlers` | read-only, offline | - | - | - | - | [details](show-schema-handlers/) |
| `show schema list` | read-only, offline | - | - | - | - | [details](show-schema-list/) |
| `show schema methods` | read-only, offline | - | - | - | - | [details](show-schema-methods/) |
| `show schema protocol` | read-only, offline | - | - | - | - | [details](show-schema-protocol/) |
| `show secret decode content <content>` | read-only, offline | - | - | - | - | [details](show-secret-decode/) |
| `show secret encode content <content>` | read-only, offline | - | - | - | - | [details](show-secret-encode/) |
| `show skill` | read-only, offline | - | - | - | - | [details](show-skill/) |
| `show skills` | read-only, offline | - | - | - | - | [details](show-skills/) |
| `show status` | Read-only | - | - | - | - | [details](show-status/) |
| `show storage smart` | Read-only | - | - | - | `show hardware storage smart <disk>` | [details](show-storage-smart/) |
| `show subscriber` | Read-only | `show subscribers` | `show subscriber session all` | `show service active-subscribers` | `show pppoe-server sessions`<br>`show l2tp-server sessions`<br>`show ipoe-server sessions` | [details](show-subscriber/) |
| `show sysctl` | Read-only | - | - | - | - | [details](show-sysctl/) |
| `show sysctl keys` | Read-only | - | - | - | - | [details](show-sysctl-keys/) |
| `show sysctl profiles` | Read-only | - | - | - | - | [details](show-sysctl-profiles/) |
| `show system bad-packets` | Read-only | - | - | - | - | [details](show-system-bad-packets/) |
| `show system conntrack` | Read-only | `show services stateful-firewall flows count` | - | - | - | [details](show-system-conntrack/) |
| `show system cpu` | Read-only | - | - | - | - | [details](show-system-cpu/) |
| `show system date` | Read-only | `show system uptime` | `show clock` | `show system time` | `show date` | [details](show-system-date/) |
| `show system diagnostics` | Read-only | - | - | - | - | [details](show-system-diagnostics/) |
| `show system dns` | Read-only | - | `show hosts` | `show router dns` | - | [details](show-system-dns/) |
| `show system drift` | Read-only | - | - | - | - | [details](show-system-drift/) |
| `show system file-descriptors` | Read-only | - | - | - | - | [details](show-system-file-descriptors/) |
| `show system goroutines` | Read-only | - | - | - | - | [details](show-system-goroutines/) |
| `show system kernel` | Read-only | - | - | - | - | [details](show-system-kernel/) |
| `show system kernel log` | Read-only | - | - | - | `show log kernel` | [details](show-system-kernel-log/) |
| `show system memory` | Read-only | - | - | - | - | [details](show-system-memory/) |
| `show system ntp` | Read-only | `show ntp status` | `show ntp status` | `show system ntp` | `show ntp system` | [details](show-system-ntp/) |
| `show system ntp peers` | Read-only | `show ntp associations` | `show ntp associations` | `show system ntp servers` | `show ntp` | [details](show-system-ntp-peers/) |
| `show system profile` | Read-only | - | - | - | - | [details](show-system-profile/) |
| `show system reload` | Read-only | - | - | - | - | [details](show-system-reload/) |
| `show system sockets` | Read-only | `show system connections` | `show tcp brief`<br>`show udp brief` | `show system connections` | `show system connections` | [details](show-system-sockets/) |
| `show system subsystem list` | Read-only | - | - | - | - | [details](show-system-subsystem-list/) |
| `show system trace` | Read-only | - | - | - | - | [details](show-system-trace/) |
| `show system update` | Read-only | - | - | - | `show system updates` | [details](show-system-update/) |
| `show system update history` | Read-only | - | `show install log` | - | - | [details](show-system-update-history/) |
| `show system watchdog` | Read-only | - | - | - | - | [details](show-system-watchdog/) |
| `show tcp-check <host> <port>` | Read-only | `telnet <host> port <port>` | `telnet <host> <port>` | `telnet <host> <port>` | `telnet to <host> port <port>` VyOS 1.4 and 1.5. The rolling release uses execute telnet to <host> port <port>. | [details](show-tcp-check/) |
| `show thanks licence` | Read-only | - | - | - | - | [details](show-thanks-licence/) |
| `show thanks list` | Read-only | - | - | - | - | [details](show-thanks-list/) |
| `show traceroute <destination>` | read-only, offline | `traceroute <host>` | `traceroute <host>` | `traceroute <host>` | `traceroute <host>` | [details](show-traceroute/) |
| `show traffic control` | Read-only | - | - | - | - | [details](show-traffic-control/) |
| `show traffic feature` | Read-only | - | - | - | - | [details](show-traffic-feature/) |
| `show traffic stat` | Read-only | - | - | - | - | [details](show-traffic-stat/) |
| `show traffic usage` | Read-only | - | - | - | - | [details](show-traffic-usage/) |
| `show uptime` | Read-only | `show system uptime` | - | - | - | [details](show-uptime/) |
| `show version` | read-only, offline | `show version` | `show version` | `show version` | `show version` | [details](show-version/) |
| `show version list` | read-only, offline | - | `show install active`<br>`show install inactive` | - | `show system image` | [details](show-version-list/) |
| `show vpn ipsec` | Read-only | `show services ipsec-vpn ike security-associations`<br>`show services ipsec-vpn ipsec security-associations` | `show crypto ipsec sa` | `show ipsec tunnel` | `show vpn ike sa`<br>`show vpn ipsec sa` | [details](show-vpn-ipsec/) |
| `show vpn ipsec dataplane drift` | Read-only | - | - | - | - | [details](show-vpn-ipsec-dataplane-drift/) |
| `show vpn ipsec dataplane policy` | Read-only | - | - | - | `show vpn ipsec policy` | [details](show-vpn-ipsec-dataplane-policy/) |
| `show vpn ipsec dataplane sa` | Read-only | - | - | - | `show vpn ipsec state` | [details](show-vpn-ipsec-dataplane-sa/) |
| `show vpp` | Read-only | - | - | - | - | [details](show-vpp/) |
| `show vpp runtime` | Read-only | - | - | - | - | [details](show-vpp-runtime/) |
| `show vpp trace clear` | Read-only | - | - | - | - | [details](show-vpp-trace-clear/) |
| `show vpp trace show` | Read-only | - | - | - | - | [details](show-vpp-trace-show/) |
| `show vpp trace start` | Read-only | - | - | - | - | [details](show-vpp-trace-start/) |
| `show vrrp` | Read-only | `show vrrp` | `show vrrp` | `show router vrrp instance` | `show vrrp` | [details](show-vrrp/) |
| `show warnings` | Read-only | - | - | - | - | [details](show-warnings/) |
| `show yang completion` | read-only, offline | - | - | - | - | [details](show-yang-completion/) |
| `show yang doc` | read-only, offline | - | - | - | - | [details](show-yang-doc/) |
| `show yang tree` | read-only, offline | - | - | - | - | [details](show-yang-tree/) |

### system

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `system command complete <partial>` | Read-only | - | - | - | - | [details](system-command-complete/) |
| `system command help <name>` | Read-only | - | - | - | - | [details](system-command-help/) |
| `system command list` | Read-only | - | - | - | - | [details](system-command-list/) |
| `system dispatch` | Read-only | - | - | - | - | [details](system-dispatch/) |
| `system help` | Read-only | - | - | - | - | [details](system-help/) |
| `system version api` | Read-only | - | - | - | - | [details](system-version-api/) |
| `system version software` | Read-only | - | - | - | - | [details](system-version-software/) |

### thanks

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `thanks` | Offline | - | - | - | - | [details](thanks/) |
| `thanks licence` | Offline | - | - | - | - | [details](thanks-licence/) |

### update

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `update bgp config` | Daemon | - | - | - | - | [details](update-bgp-config/) |
| `update bgp peer <selector> prefix` | Daemon | - | - | - | - | [details](update-bgp-peer-prefix/) |
| `update container image name <name>` | Daemon | - | - | - | `update container image <name>` | [details](update-container-image-name/) |
| `update container image rollback name <name>` | Daemon | - | - | - | - | [details](update-container-image-rollback-name/) |
| `update data config <name> content <content>` | Daemon | - | - | - | - | [details](update-data-config/) |
| `update data key <key> content <content>` | Daemon | - | - | - | - | [details](update-data-key/) |
| `update fleet divergence name <name> adopt <version>` | daemon, offline | - | - | - | - | [details](update-fleet-divergence-name-adopt/) |
| `update irr all` | Daemon | - | - | - | - | [details](update-irr-all/) |
| `update irr as-set <as-set>` | Daemon | - | - | - | - | [details](update-irr-as-set/) |
| `update irr asn <asn>` | Daemon | - | - | - | - | [details](update-irr-asn/) |
| `update policy address-group <name>` | Daemon | - | - | - | - | [details](update-policy-address-group/) |
| `update resolve rir` | Daemon | - | - | - | - | [details](update-resolve-rir/) |
| `update serve` | daemon, offline | - | - | - | - | [details](update-serve/) |
| `update serve pause` | Daemon | - | - | - | - | [details](update-serve-pause/) |
| `update serve start` | Daemon | - | - | - | - | [details](update-serve-start/) |
| `update serve stop` | Daemon | - | - | - | - | [details](update-serve-stop/) |
| `update system firmware apply` | Daemon | `request system software add <package> reboot` | `install add source <path> <file> activate`<br>`install commit` | - | `add system image <url>`<br>`reboot` | [details](update-system-firmware-apply/) |
| `update system firmware check` | Daemon | - | - | - | `show system updates` | [details](update-system-firmware-check/) |
| `update system firmware download` | Daemon | `request system software add <package>` | `install add source <path> <file>` | - | `add system image <url>` | [details](update-system-firmware-download/) |
| `update system firmware restart` | Daemon | - | `install activate <package>`<br>`install commit` | - | - | [details](update-system-firmware-restart/) |
| `update system firmware rollback` | Daemon | - | - | - | - | [details](update-system-firmware-rollback/) |

## Vendor-only gaps

| Intent | Junos MX | IOS XR | SR OS | VyOS | Notes |
| --- | --- | --- | --- | --- | --- |
| Power off the system | `request system power-off` | - | - | `poweroff` | Ze has no command that powers off the machine. request shutdown stops only the Ze daemon. |
| LLDP neighbors | `show lldp neighbors` | `show lldp neighbors` | `show system lldp neighbor` | `show lldp neighbors` | Ze has no LLDP. |
| List the active NAT translations | `show services nat source mappings endpoint-independent` | - | `tools dump nat sessions` | `show nat source translations`<br>`show nat destination translations` | Ze translates addresses with its firewall, but has no command that lists the translations. The Junos command covers endpoint-independent mappings. |
| Use of the NAT address pools | `show services nat pool` | - | `show router nat pool` | - | Ze has no command that reports NAT pools. |
| List the tracked connections | `show services stateful-firewall flows` | - | - | `show conntrack table ipv4`<br>`show conntrack table ipv6` | Ze shows how full the table is with show system conntrack, and does not list its entries. |
| Remove one domain from the cache of the DNS resolver that serves the LAN | - | - | - | `reset dns forwarding domain <domain>` | Ze clears the whole cache with clear dns resolver cache all. |
| List the processes running on the router | `show system processes` | `show processes` | - | `show system processes` | Ze lists its own subsystems with show system subsystem list, not the processes of the operating system. |
| Return to the previous software version | `request system software rollback reboot` | `install rollback to <point-id>`<br>`install commit` | - | `set system image default-boot <image>`<br>`reboot` | Ze has no command that rolls back. update system firmware rollback changes nothing and prints the three shell commands that remove the running release. On IOS XR and VyOS you name the installation point or the image. VyOS has no rollback command: you choose the image to boot, then reboot. |
